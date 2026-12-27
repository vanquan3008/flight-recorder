package logs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const (
	testTraceID = "0123456789abcdef0123456789abcdef"
	testSpanID  = "0123456789abcdef"
)

var principal = auth.Principal{UserID: "user", ProjectID: "project", EnvironmentID: "environment"}

type backend struct {
	filter query.LogFilter
	rows   []query.LogRecord
	more   bool
}

func (backend *backend) LogHistogram(_ context.Context, _ string, filter query.LogFilter) (query.LogHistogram, error) {
	backend.filter = filter
	return query.LogHistogram{IntervalSeconds: 60, Buckets: []query.LogBucket{}}, nil
}

func (backend *backend) ListLogs(_ context.Context, _ string, filter query.LogFilter) ([]query.LogRecord, bool, error) {
	backend.filter = filter
	return backend.rows, backend.more, nil
}

func TestByteLimitedPageStillReturnsItsContinuation(t *testing.T) {
	at := time.Now().UTC()
	row := query.LogRecord{EventID: "01900000-0000-7000-8000-000000000001", OccurredAt: at, Body: json.RawMessage(`"wide"`)}
	source := &backend{rows: []query.LogRecord{row}, more: true}
	response := httptest.NewRecorder()
	New(source, nil, nil).list(response, httptest.NewRequest(http.MethodGet, "/api/v1/logs?limit=100", nil), principal)
	var page struct {
		Data   []query.LogRecord `json:"data"`
		Cursor string            `json:"next_cursor"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	cursor, err := render.DecodeCursor(page.Cursor)
	if response.Code != http.StatusOK || len(page.Data) != 1 || err != nil || cursor.ID != row.EventID || !cursor.At.Equal(at) {
		t.Fatalf("page lost continuation: %s, %v", response.Body, err)
	}
}

func (*backend) GetLog(context.Context, string, string, string) (query.LogRecord, error) {
	return query.LogRecord{}, nil
}

func TestLogReadsNormalizeHexIDs(t *testing.T) {
	backend := &backend{}
	handler := New(backend, nil, nil)
	upperTrace, upperSpan := strings.ToUpper(testTraceID), strings.ToUpper(testSpanID)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/traces/"+upperTrace+"/logs?spanId="+upperSpan, nil)
	request.SetPathValue("traceID", upperTrace)
	recorder := httptest.NewRecorder()
	handler.listForTrace(recorder, request, principal)
	if recorder.Code != http.StatusOK || backend.filter.TraceID != testTraceID || backend.filter.SpanID != testSpanID || backend.filter.EnvironmentID != "environment" {
		t.Fatalf("trace logs: %d, filter %+v", recorder.Code, backend.filter)
	}

	recorder = httptest.NewRecorder()
	handler.list(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/logs?traceId="+upperTrace+"&spanId="+upperSpan, nil), principal)
	if recorder.Code != http.StatusOK || backend.filter.TraceID != testTraceID || backend.filter.SpanID != testSpanID {
		t.Fatalf("log search: %d, filter %+v", recorder.Code, backend.filter)
	}
}

func TestMissingLogIsNotFound(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/logs/01900000-0000-7000-8000-000000000001", nil)
	request.SetPathValue("eventID", "01900000-0000-7000-8000-000000000001")
	recorder := httptest.NewRecorder()
	New(&backend{}, nil, nil).get(recorder, request, principal)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d", recorder.Code)
	}
}

func TestSearchRequiresBoundedTimeRange(t *testing.T) {
	if _, _, parseError := parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/logs?search=timeout", nil).URL.Query()); parseError == nil {
		t.Fatal("expected unbounded log search to fail")
	}
	from := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	to := from.Add(maxSearchRange)
	filter, _, parseError := parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/logs?search=timeout&from="+from.Format(time.RFC3339)+"&to="+to.Format(time.RFC3339), nil).URL.Query())
	if parseError != nil || filter.Search != "timeout" {
		t.Fatalf("filter = %#v, error = %v", filter, parseError)
	}
	tooWide := to.Add(time.Nanosecond)
	if _, _, parseError = parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/logs?search=timeout&from="+from.Format(time.RFC3339Nano)+"&to="+tooWide.Format(time.RFC3339Nano), nil).URL.Query()); parseError == nil {
		t.Fatal("expected oversized log search range to fail")
	}
	if _, _, parseError = parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/logs?from="+to.Format(time.RFC3339)+"&to="+from.Format(time.RFC3339), nil).URL.Query()); parseError == nil {
		t.Fatal("expected reversed time range to fail")
	}
}

func TestParseFilterRejectsMalformedIDs(t *testing.T) {
	cursor := render.EncodeCursor(render.PageCursor{At: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC), ID: "not-an-id"})
	for _, path := range []string{"/api/v1/logs?cursor=" + cursor, "/api/v1/logs?traceId=not-hex", "/api/v1/logs?spanId=not-hex"} {
		if _, _, err := parseFilter(httptest.NewRequest(http.MethodGet, path, nil).URL.Query()); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}

func TestOpenEndedListsReadOnlyTheLastHourExceptForOneTrace(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		path    string
		bounded bool
	}{
		{"a log search", "/api/v1/logs", true},
		{"a trace's logs", "/api/v1/logs?traceId=" + testTraceID, false},
	} {
		backend := &backend{}
		recorder := httptest.NewRecorder()
		before := time.Now()
		New(backend, nil, nil).list(recorder, httptest.NewRequest(http.MethodGet, testCase.path, nil), principal)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", testCase.name, recorder.Code)
		}
		earliest, latest := before.Add(-render.DefaultWindow), time.Now().Add(-render.DefaultWindow)
		from := backend.filter.From
		if testCase.bounded && (from.Before(earliest) || from.After(latest)) || !testCase.bounded && !from.IsZero() {
			t.Fatalf("%s: from = %s", testCase.name, from)
		}
	}
}

func TestAttributeFiltersAreParsed(t *testing.T) {
	filter, _, err := parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/logs?attr=http.route%3D%2Fpay&attr=user.id!%3D42&attr=sql%3Da%3Db%20", nil).URL.Query())
	want := []query.AttributeFilter{{Key: "http.route", Value: "/pay"}, {Key: "user.id", Value: "42", Exclude: true}, {Key: "sql", Value: "a=b "}}
	if err != nil || !slices.Equal(filter.Attributes, want) {
		t.Fatalf("attributes = %+v, %v", filter.Attributes, err)
	}
	for _, invalid := range []string{"attr=novalue", "attr=%3Dx", "attr=!%3Dx", "attr=key%3D", "attr=key%3D" + strings.Repeat("x", maxAttributeFilterSize), strings.Repeat("attr=a%3Db&", maxAttributeFilters+1)} {
		if _, _, err := parseFilter(httptest.NewRequest(http.MethodGet, "/api/v1/logs?"+invalid, nil).URL.Query()); err == nil {
			t.Errorf("accepted %.40q", invalid)
		}
	}
}

func TestHistogramNeedsATimeRange(t *testing.T) {
	for path, status := range map[string]int{
		"/api/v1/logs/histogram":                                                              http.StatusBadRequest,
		"/api/v1/logs/histogram?from=2026-08-20T12:00:00Z":                                    http.StatusBadRequest,
		"/api/v1/logs/histogram?from=2026-08-20T12:00:00Z&to=2026-08-20T13:00:00Z&attr=a%3Db": http.StatusOK,
	} {
		source, recorder := &backend{}, httptest.NewRecorder()
		New(source, nil, nil).histogram(recorder, httptest.NewRequest(http.MethodGet, path, nil), principal)
		if recorder.Code != status || (status == http.StatusOK && (source.filter.EnvironmentID != "environment" || len(source.filter.Attributes) != 1)) {
			t.Errorf("%s: status %d, filter %+v", path, recorder.Code, source.filter)
		}
	}
}
