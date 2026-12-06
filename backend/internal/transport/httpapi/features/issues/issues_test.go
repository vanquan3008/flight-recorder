package issues

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/issue"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const issueID = "01900000-0000-7000-8000-000000000001"

var principal = auth.Principal{UserID: "user", ProjectID: "project", EnvironmentID: "environment"}

type store struct {
	record  issue.Issue
	updated string
	err     error
}

func (store *store) ListIssues(context.Context, string, issue.Filter) ([]issue.Issue, error) {
	return []issue.Issue{store.record}, nil
}

func (store *store) GetIssue(_ context.Context, _, _, id string) (issue.Issue, error) {
	if id != store.record.ID {
		return issue.Issue{}, nil
	}
	return store.record, nil
}

func (store *store) UpdateIssueStatus(_ context.Context, _, _, _ string, status string) (issue.Issue, error) {
	store.updated = status
	return store.record, store.err
}

type events struct{ found bool }

func (events events) LatestIssueEvent(context.Context, string, string, issue.Issue) (issue.Event, bool, error) {
	return issue.Event{EventID: "event", Stacktrace: "at charge"}, events.found, nil
}

func call(handle func(http.ResponseWriter, *http.Request, auth.Principal), method, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/api/v1/issues/"+issueID, strings.NewReader(body))
	request.SetPathValue("issueID", issueID)
	recorder := httptest.NewRecorder()
	handle(recorder, request, principal)
	return recorder
}

func TestParseFilter(t *testing.T) {
	filter, err := parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/issues?service=checkout&status=regressed", nil))
	if err != nil || filter.Service != "checkout" || filter.Status != "REGRESSED" {
		t.Fatalf("filter = %#v, err = %v", filter, err)
	}
	cursor := render.EncodeCursor(render.PageCursor{At: time.Now(), ID: "not-an-id"})
	for _, path := range []string{"/api/v1/issues?status=OPEN", "/api/v1/issues?cursor=" + cursor} {
		if _, err := parseFilter(httptest.NewRequest(http.MethodGet, path, nil)); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}

func TestUpdateMapsStatusErrors(t *testing.T) {
	for name, test := range map[string]struct {
		body string
		err  error
		want int
	}{
		"resolve":            {body: `{"status":"resolved"}`, want: http.StatusOK},
		"unknown status":     {body: `{"status":"closed"}`, want: http.StatusBadRequest},
		"missing issue":      {body: `{"status":"RESOLVED"}`, err: issue.ErrNotFound, want: http.StatusNotFound},
		"invalid transition": {body: `{"status":"REGRESSED"}`, err: issue.ErrInvalidTransition, want: http.StatusConflict},
	} {
		backend := &store{record: issue.Issue{ID: issueID}, err: test.err}
		if recorder := call(New(backend, nil, nil).update, http.MethodPatch, test.body); recorder.Code != test.want {
			t.Fatalf("%s: status = %d, want %d", name, recorder.Code, test.want)
		}
	}
}

func TestLatestEventAnswersForTheIssueOnly(t *testing.T) {
	backend := &store{record: issue.Issue{ID: issueID}}
	if recorder := call(New(backend, events{found: true}, nil).latestEvent, http.MethodGet, ""); recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "at charge") {
		t.Fatalf("status = %d body = %s, want the stack trace", recorder.Code, recorder.Body)
	}
	if recorder := call(New(backend, events{}, nil).latestEvent, http.MethodGet, ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 without a retained event", recorder.Code)
	}
	if recorder := call(New(&store{}, events{found: true}, nil).latestEvent, http.MethodGet, ""); recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for an issue outside the scope", recorder.Code)
	}
	if recorder := call(New(backend, nil, nil).latestEvent, http.MethodGet, ""); recorder.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501 without an events backend", recorder.Code)
	}
}

func TestCanTransition(t *testing.T) {
	for _, test := range []struct {
		from, to string
		allowed  bool
	}{
		{issue.StatusUnresolved, issue.StatusResolved, true}, {issue.StatusRegressed, issue.StatusIgnored, true},
		{issue.StatusResolved, issue.StatusUnresolved, true}, {issue.StatusResolved, issue.StatusRegressed, false},
		{issue.StatusUnresolved, issue.StatusRegressed, false}, {issue.StatusIgnored, issue.StatusResolved, false},
	} {
		if got := issue.CanTransition(test.from, test.to); got != test.allowed {
			t.Errorf("%s -> %s allowed = %t, want %t", test.from, test.to, got, test.allowed)
		}
	}
}
