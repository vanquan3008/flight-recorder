package notification

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
)

func TestExponentialBackoffAndRetryAfter(t *testing.T) {
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if baseRetryDelay(0) != 30*time.Second || baseRetryDelay(1) != time.Minute || baseRetryDelay(2) != 2*time.Minute {
		t.Fatalf("unexpected base delays: %v %v %v", baseRetryDelay(0), baseRetryDelay(1), baseRetryDelay(2))
	}
	if baseRetryDelay(10) != maxRetryDelay {
		t.Fatalf("expected delay cap %v, got %v", maxRetryDelay, baseRetryDelay(10))
	}
	if delay := retryDelay(0, "120", now); delay != 2*time.Minute {
		t.Fatalf("expected Retry-After 2m, got %v", delay)
	}
	httpDate := now.Add(45 * time.Second).Format(http.TimeFormat)
	if delay := retryDelay(0, httpDate, now); delay != 45*time.Second {
		t.Fatalf("expected HTTP-date Retry-After 45s, got %v", delay)
	}
	if delay := retryDelay(0, "1", now); delay != minRetryDelay {
		t.Fatalf("expected minimum delay clamp %v, got %v", minRetryDelay, delay)
	}
}

func TestPermanentFailureClassification(t *testing.T) {
	if !isPermanentFailure(http.StatusBadRequest, nil) || !isPermanentFailure(http.StatusNotFound, nil) || !isPermanentFailure(http.StatusGone, nil) {
		t.Fatal("4xx client errors except 408/429 must be marked permanent")
	}
	if isPermanentFailure(http.StatusTooManyRequests, nil) || isPermanentFailure(http.StatusRequestTimeout, nil) || isPermanentFailure(http.StatusBadGateway, nil) {
		t.Fatal("408, 429, and 5xx must remain retryable")
	}
	if !isPermanentFailure(0, errBlockedDestination) {
		t.Fatal("SSRF blocked destination must fail permanently")
	}
}

func TestSendTestReturnsOutcomeAndSignsPayload(t *testing.T) {
	var seenEvent, seenTimestamp, seenSignature string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenEvent = r.Header.Get("X-TracePilot-Delivery")
		seenTimestamp = r.Header.Get("X-TracePilot-Timestamp")
		seenSignature = r.Header.Get("X-TracePilot-Signature")
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	service := NewService(nil, slog.Default())
	service.client = server.Client()
	result := service.SendTest(context.Background(), notificationdomain.WebhookRecord{
		ID: "hook-1", ProjectID: "proj-1", URL: server.URL, Secret: "whsec_test_secret_1234",
	})
	if !result.Succeeded || result.HTTPStatus == nil || *result.HTTPStatus != http.StatusAccepted {
		t.Fatalf("unexpected test result: %+v", result)
	}
	if seenEvent == "" || seenTimestamp == "" || seenSignature == "" {
		t.Fatalf("missing delivery headers: id=%q ts=%q sig=%q", seenEvent, seenTimestamp, seenSignature)
	}
}
