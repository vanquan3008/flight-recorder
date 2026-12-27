package webhooks

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
)

type stubBackend struct {
	gotStatus string
	record    notificationdomain.WebhookRecord
	recordErr error

	redeliverErr error
}

func (s *stubBackend) ListWebhooks(context.Context, string, notificationdomain.WebhookFilter) ([]notificationdomain.Webhook, error) {
	return nil, nil
}
func (s *stubBackend) GetWebhook(context.Context, string, string) (notificationdomain.Webhook, error) {
	return notificationdomain.Webhook{}, nil
}
func (s *stubBackend) GetWebhookRecord(context.Context, string, string) (notificationdomain.WebhookRecord, error) {
	return s.record, s.recordErr
}
func (s *stubBackend) CreateWebhook(context.Context, string, auth.Actor, notificationdomain.CreateWebhookParams) (notificationdomain.IssuedWebhook, error) {
	return notificationdomain.IssuedWebhook{}, nil
}
func (s *stubBackend) UpdateWebhook(context.Context, string, string, auth.Actor, notificationdomain.UpdateWebhookParams) (notificationdomain.Webhook, error) {
	return notificationdomain.Webhook{}, nil
}
func (s *stubBackend) DeleteWebhook(context.Context, string, string, auth.Actor) (bool, error) {
	return false, nil
}
func (s *stubBackend) RotateWebhookSecret(context.Context, string, string, auth.Actor) (string, error) {
	return "", nil
}
func (s *stubBackend) RedeliverWebhook(_ context.Context, _, _, deliveryID string, _ auth.Actor) (notificationdomain.Delivery, error) {
	return notificationdomain.Delivery{ID: deliveryID, Status: "pending"}, s.redeliverErr
}
func (s *stubBackend) ListWebhookDeliveries(_ context.Context, _ string, filter notificationdomain.DeliveryFilter) ([]notificationdomain.Delivery, error) {
	s.gotStatus = filter.Status
	return []notificationdomain.Delivery{}, nil
}

type stubTester struct {
	called bool
	result notificationdomain.WebhookTestResult
}

func (t *stubTester) SendTest(context.Context, notificationdomain.WebhookRecord) notificationdomain.WebhookTestResult {
	t.called = true
	return t.result
}

func TestWebhookProbeAndDeliveryStatusFilter(t *testing.T) {
	webhookID := "01900000-0000-7000-8000-0000000000aa"
	backend := &stubBackend{record: notificationdomain.WebhookRecord{ID: webhookID, ProjectID: "proj-1", URL: "https://example.com/hook", Secret: "whsec_secret"}}
	code := 204
	tester := &stubTester{result: notificationdomain.WebhookTestResult{WebhookID: webhookID, DeliveryID: "del-1", Succeeded: true, HTTPStatus: &code, DurationMS: 12}}
	handler := New(backend, tester, slog.New(slog.NewTextHandler(io.Discard, nil)))
	principal := auth.Principal{ProjectID: "proj-1", UserID: "user-1"}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/"+webhookID+"/test", nil)
	req.SetPathValue("webhookID", webhookID)
	rec := httptest.NewRecorder()
	handler.testWebhook(rec, req, principal)
	if rec.Code != http.StatusOK || !tester.called {
		t.Fatalf("unexpected testWebhook status %d, called=%t, body=%s", rec.Code, tester.called, rec.Body.String())
	}
	var got notificationdomain.WebhookTestResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !got.Succeeded {
		t.Fatalf("unexpected test result json: %v %+v", err, got)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/"+webhookID+"/deliveries?status=FAILED", nil)
	listReq.SetPathValue("webhookID", webhookID)
	listRec := httptest.NewRecorder()
	handler.listDeliveries(listRec, listReq, principal)
	if listRec.Code != http.StatusOK || backend.gotStatus != "failed" {
		t.Fatalf("unexpected listDeliveries result: code=%d gotStatus=%q", listRec.Code, backend.gotStatus)
	}

	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/"+webhookID+"/deliveries?status=bogus", nil)
	badReq.SetPathValue("webhookID", webhookID)
	badRec := httptest.NewRecorder()
	handler.listDeliveries(badRec, badReq, principal)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid delivery status, got %d", badRec.Code)
	}
}

func TestRedeliverAnswersWhyADeliveryCannotBeSentAgain(t *testing.T) {
	const id = "01900000-0000-7000-8000-0000000000aa"
	for _, test := range []struct {
		err    error
		status int
		code   string
	}{
		{nil, http.StatusAccepted, id},
		{notificationdomain.ErrDeliveryNotFound, http.StatusNotFound, "NOT_FOUND"},
		{notificationdomain.ErrDeliveryActive, http.StatusConflict, "DELIVERY_ACTIVE"},
		{notificationdomain.ErrWebhookDisabled, http.StatusConflict, "WEBHOOK_DISABLED"},
	} {
		request := httptest.NewRequest(http.MethodPost, "/", nil)
		request.SetPathValue("webhookID", id)
		request.SetPathValue("deliveryID", id)
		response := httptest.NewRecorder()
		New(&stubBackend{redeliverErr: test.err}, nil, nil).redeliver(response, request, auth.Principal{ProjectID: "p"})
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.code) {
			t.Errorf("%v: %d %s", test.err, response.Code, response.Body)
		}
	}
}
