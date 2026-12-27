package analytics_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestPerformanceTopNRetainsWholePopulationStatisticsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	start := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Minute)
	var events []telemetry.Event
	for service := range 12 {
		for endpoint := range 8 {
			event := chtest.ServerSpan(start.Add(time.Second), fmt.Sprintf("top-%d-%d", service, endpoint), fmt.Sprintf("service-%02d", service), time.Millisecond, "OK")
			event.RecordAttributes = map[string]any{"http.request.method": "GET", "http.route": fmt.Sprintf("/route-%02d", endpoint)}
			events = append(events, event)
		}
	}
	if err := store.StoreSpans(ctx, chtest.Project, chtest.Environment, events); err != nil {
		t.Fatal(err)
	}
	result, err := store.RequestPerformance(ctx, chtest.Project, query.PerformanceFilter{EnvironmentID: chtest.Environment, From: start, To: start.Add(5 * time.Minute), Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary.Requests != 96 || len(result.Services) != 3 || len(result.Endpoints) != 3 {
		t.Fatalf("top-N lost the population or bounds: %+v", result)
	}
	if result.Services[0].Service != "service-00" || result.Services[2].Service != "service-02" {
		t.Fatalf("ties were not stable: %+v", result.Services)
	}
	var bucketRequests int64
	for _, bucket := range result.Series {
		bucketRequests += bucket.Requests
	}
	if bucketRequests != 96 {
		t.Fatalf("top-N truncated chart buckets: %d", bucketRequests)
	}
}
