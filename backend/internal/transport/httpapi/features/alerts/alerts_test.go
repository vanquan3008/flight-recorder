package alerts

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render/rendertest"
)

const ruleID = "01900000-0000-7000-8000-0000000000aa"

var principal = auth.Principal{ProjectID: "project", EnvironmentID: "environment", UserID: "user"}

type stub struct {
	definition  alert.Definition
	enabled     *bool
	until       time.Time
	environment string
	err         error
}

func (s *stub) ListAlertRules(_ context.Context, _, environment string, _ int, _ time.Time, _ string) ([]alert.Rule, error) {
	s.environment = environment
	return []alert.Rule{{ID: ruleID, Definition: alert.Definition{Name: "Errors"}, Alerts: []alert.State{}}}, s.err
}
func (s *stub) CreateAlertRule(_ context.Context, _, environment string, _ auth.Actor, definition alert.Definition, enabled bool) (alert.Rule, error) {
	s.environment, s.definition, s.enabled = environment, definition, &enabled
	return alert.Rule{ID: ruleID, Definition: definition, Enabled: enabled}, s.err
}
func (s *stub) UpdateAlertRule(_ context.Context, _, _, _ string, _ auth.Actor, definition alert.Definition, enabled *bool) (alert.Rule, error) {
	s.definition, s.enabled = definition, enabled
	return alert.Rule{ID: ruleID, Definition: definition}, s.err
}
func (s *stub) SnoozeAlertRule(_ context.Context, _, _, _ string, _ auth.Actor, until time.Time) (alert.Rule, error) {
	s.until = until
	return alert.Rule{ID: ruleID}, s.err
}
func (s *stub) DeleteAlertRule(context.Context, string, string, string, auth.Actor) error {
	return s.err
}
func (s *stub) PreviewAlertRule(_ context.Context, _, _ string, definition alert.Definition) (alert.Preview, error) {
	s.definition = definition
	return alert.Preview{Details: []alert.ServicePreview{}}, s.err
}

func serve(backend *stub, method, path, body string) *httptest.ResponseRecorder {
	handler := New(backend, backend, slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler.now = func() time.Time { return time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC) }
	router := http.NewServeMux()
	for _, route := range handler.Routes() {
		router.HandleFunc(route.Method+" "+route.Path, func(w http.ResponseWriter, r *http.Request) { route.Handler(w, r, principal) })
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
	return response
}

const body = `{"name":"Errors","service":"checkout","metric":"error_rate","threshold":5,"window_minutes":5,"for_minutes":2,"min_requests":20,"severity":"CRITICAL"}`

func TestRulesAreReadAndWrittenInTheCallersEnvironment(t *testing.T) {
	backend := &stub{}
	response := serve(backend, http.MethodPost, "/api/v1/alert-rules", body)
	if response.Code != http.StatusCreated || backend.environment != "environment" || !*backend.enabled || backend.definition.Threshold != 5 || backend.definition.Severity != "CRITICAL" {
		t.Fatalf("%d %s %+v", response.Code, response.Body, backend)
	}
	if !strings.Contains(response.Body.String(), `"window_minutes":5`) {
		t.Fatalf("a rule must keep its definition at the top level: %s", response.Body)
	}
	if response = serve(backend, http.MethodGet, "/api/v1/alert-rules", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"alerts":[]`) {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	if response = serve(backend, http.MethodPut, "/api/v1/alert-rules/"+ruleID, body); response.Code != http.StatusOK || backend.enabled != nil {
		t.Fatalf("leaving enabled out must keep it: %d %v", response.Code, backend.enabled)
	}
	if response = serve(backend, http.MethodPost, "/api/v1/alert-rules/preview", body); response.Code != http.StatusOK || backend.definition.Service != "checkout" {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
	if response = serve(backend, http.MethodDelete, "/api/v1/alert-rules/"+ruleID, ""); response.Code != http.StatusNoContent {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
}

func TestSnooze(t *testing.T) {
	backend := &stub{}
	path := "/api/v1/alert-rules/" + ruleID + "/snooze"
	if response := serve(backend, http.MethodPost, path, `{"minutes":60}`); response.Code != http.StatusOK || !backend.until.Equal(time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("%d until %v", response.Code, backend.until)
	}
	if response := serve(backend, http.MethodPost, path, `{"minutes":0}`); response.Code != http.StatusOK || !backend.until.IsZero() {
		t.Fatalf("%d until %v", response.Code, backend.until)
	}
	for _, invalid := range []string{`{}`, `{"minutes":-1}`, `{"minutes":10081}`} {
		if response := serve(backend, http.MethodPost, path, invalid); response.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", invalid, response.Code)
		}
	}
}

func TestErrorsMapToStableCodes(t *testing.T) {
	invalid := alert.Definition{}.Validate()
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{invalid, http.StatusBadRequest, "INVALID_REQUEST"},
		{alert.ErrNameExists, http.StatusConflict, "ALERT_RULE_NAME_EXISTS"},
		{alert.ErrTooManyRules, http.StatusConflict, "ALERT_RULE_LIMIT"},
		{alert.ErrRuleNotFound, http.StatusNotFound, "NOT_FOUND"},
		{errors.New("connection refused"), http.StatusInternalServerError, "INTERNAL_ERROR"},
	} {
		response := serve(&stub{err: tc.err}, http.MethodPut, "/api/v1/alert-rules/"+ruleID, body)
		if response.Code != tc.status || rendertest.ErrorCode(t, response) != tc.code {
			t.Errorf("%v: %d %s", tc.err, response.Code, response.Body)
		}
	}
	if response := serve(&stub{err: invalid}, http.MethodPost, "/api/v1/alert-rules", body); !strings.Contains(response.Body.String(), `"message":"name must have`) {
		t.Fatalf("body = %s", response.Body)
	}
	if response := serve(&stub{}, http.MethodPut, "/api/v1/alert-rules/nope", body); response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}
