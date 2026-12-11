package traces_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// filterTraces stores three requests through gateway and worker: one that succeeded with every status
// left unset, one whose worker failed, and one answered with a 503 and no error status.
func filterTraces(t *testing.T, store *chtest.Fixture, at time.Time) query.TraceFilter {
	t.Helper()
	request := func(traceID, route string, attributes map[string]any) (gateway, worker telemetry.Event) {
		gateway = chtest.FlowSpan("gateway", at, traceID[:16], "")
		worker = chtest.FlowSpan("worker", at.Add(time.Millisecond), traceID[16:], gateway.SpanID)
		gateway.TraceID, worker.TraceID = traceID, traceID
		gateway.ID, worker.ID = telemetry.DeterministicID(at, traceID, "gateway"), telemetry.DeterministicID(at, traceID, "worker")
		gateway.Status, worker.Status, gateway.Operation = "UNSET", "UNSET", "GET "+route
		gateway.RecordAttributes = map[string]any{"http.route": route}
		for key, value := range attributes {
			gateway.RecordAttributes[key] = value
		}
		return gateway, worker
	}
	succeeded, succeededWorker := request("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "/checkout", nil)
	succeeded.ResourceAttributes = map[string]any{"k8s.pod.name": "web-1"}
	failed, failedWorker := request("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "/checkout", nil)
	failedWorker.Status = "ERROR"
	unavailable, unavailableWorker := request("cccccccccccccccccccccccccccccccc", "/pay", map[string]any{"http.response.status_code": int64(503)})
	chtest.StoreSpans(t, store, succeeded, succeededWorker, failed, failedWorker, unavailable, unavailableWorker)
	return query.TraceFilter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 10}
}

func traceIDs(t *testing.T, store *chtest.Fixture, filter query.TraceFilter) []string {
	t.Helper()
	traces, err := store.ListTraces(context.Background(), chtest.Project, filter)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(traces))
	for _, trace := range traces {
		ids = append(ids, trace.TraceID[:1])
	}
	slices.Sort(ids)
	return ids
}

func TestTraceStatusTestsEverySpanOfTheTraceIntegration(t *testing.T) {
	store := chtest.New(t)
	window := filterTraces(t, store, time.Now().UTC().Truncate(time.Second).Add(-time.Minute))
	for _, test := range []struct {
		name    string
		status  string
		service string
		want    []string
	}{
		{"unset statuses are OK", query.TraceStatusOK, "", []string{"a"}},
		{"an error status or a 5xx fails the trace", query.TraceStatusError, "", []string{"b", "c"}},
		// The gateway spans of the second trace succeeded, but its worker failed.
		{"a failure in another service", query.TraceStatusOK, "gateway", []string{"a"}},
		{"a failure found through another service", query.TraceStatusError, "gateway", []string{"b", "c"}},
	} {
		filter := window
		filter.Status, filter.Service = test.status, test.service
		if got := traceIDs(t, store, filter); !slices.Equal(got, test.want) {
			t.Errorf("%s: traces %v, want %v", test.name, got, test.want)
		}
	}
}

func TestTraceAttributesMatchOneSpanIntegration(t *testing.T) {
	store := chtest.New(t)
	window := filterTraces(t, store, time.Now().UTC().Truncate(time.Second).Add(-time.Minute))
	route := query.Attribute{Key: "http.route", Value: "/checkout"}
	pod := query.Attribute{Key: "k8s.pod.name", Value: "web-1"}
	for _, test := range []struct {
		name       string
		service    string
		attributes []query.Attribute
		want       []string
	}{
		{"a span attribute", "", []query.Attribute{route}, []string{"a", "b"}},
		{"a resource attribute, with a span attribute", "", []query.Attribute{route, pod}, []string{"a"}},
		{"an attribute of another service's span", "worker", []query.Attribute{route}, []string{}},
		{"a value nobody sent", "", []query.Attribute{{Key: "http.route", Value: "/missing"}}, []string{}},
	} {
		filter := window
		filter.Service, filter.Attributes = test.service, test.attributes
		if got := traceIDs(t, store, filter); !slices.Equal(got, test.want) {
			t.Errorf("%s: traces %v, want %v", test.name, got, test.want)
		}
	}
}

func TestTraceSummaryNamesTheRootOperationAndCountsFailedRequestsIntegration(t *testing.T) {
	store := chtest.New(t)
	window := filterTraces(t, store, time.Now().UTC().Truncate(time.Second).Add(-time.Minute))
	traces, err := store.ListTraces(context.Background(), chtest.Project, window)
	if err != nil || len(traces) != 3 {
		t.Fatalf("traces = %+v, %v", traces, err)
	}
	want := map[string]query.TraceSummary{
		"a": {RootOperation: "GET /checkout", ErrorCount: 0}, "b": {RootOperation: "GET /checkout", ErrorCount: 1}, "c": {RootOperation: "GET /pay", ErrorCount: 1},
	}
	for _, trace := range traces {
		if expected := want[trace.TraceID[:1]]; trace.RootOperation != expected.RootOperation || trace.ErrorCount != expected.ErrorCount {
			t.Errorf("trace %s = %q with %d errors, want %q with %d", trace.TraceID[:1], trace.RootOperation, trace.ErrorCount, expected.RootOperation, expected.ErrorCount)
		}
	}
}
