package logs_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// The histogram counts exactly the logs the list returns for the same filters, each once even while an
// exporter retry is unmerged, and attribute filters read the log's and the resource's attributes.
func TestHistogramAgreesWithTheListIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	if err := store.Exec(ctx, "SYSTEM STOP MERGES tracepilot_log_records"); err != nil {
		t.Fatal(err)
	}
	from := time.Now().UTC().Add(-time.Hour).Truncate(time.Hour)
	severities := []struct {
		number int32
		text   string
	}{{9, "Info"}, {17, ""}, {21, "FATAL"}, {13, "warn"}, {0, "Warning"}, {0, " error2 "}, {0, "custom"}}
	var events []telemetry.Event
	for index := range 70 {
		event := chtest.Log(from.Add(time.Duration(index)*30*time.Second), fmt.Sprint("histogram-", index))
		event.SeverityNumber, event.Severity = severities[index%7].number, severities[index%7].text
		event.RecordAttributes = map[string]any{"user.id": int64(index % 5), "note": "it's 100% \\ \"odd\""}
		event.ResourceAttributes = map[string]any{"host.name": fmt.Sprint("host-", index%2)}
		if index%10 == 0 {
			event.RecordAttributes = map[string]any{}
		}
		events = append(events, event)
	}
	for range 2 {
		if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, events); err != nil {
			t.Fatal(err)
		}
	}
	equal := func(key, value string) query.AttributeFilter { return query.AttributeFilter{Key: key, Value: value} }
	not := func(key, value string) query.AttributeFilter {
		return query.AttributeFilter{Key: key, Value: value, Exclude: true}
	}
	for name, test := range map[string]struct {
		filter query.LogFilter
		want   int64
	}{
		"everything":             {query.LogFilter{}, 70},
		"number":                 {query.LogFilter{Attributes: []query.AttributeFilter{equal("user.id", "3")}}, 14},
		"odd characters":         {query.LogFilter{Attributes: []query.AttributeFilter{equal("note", "it's 100% \\ \"odd\"")}}, 63},
		"resource":               {query.LogFilter{Attributes: []query.AttributeFilter{equal("host.name", "host-1")}}, 35},
		"both":                   {query.LogFilter{Attributes: []query.AttributeFilter{equal("user.id", "3"), equal("host.name", "host-1")}}, 7},
		"excluded keeps missing": {query.LogFilter{Attributes: []query.AttributeFilter{not("user.id", "3")}}, 56},
		"excluded resource":      {query.LogFilter{Attributes: []query.AttributeFilter{not("host.name", "host-1"), equal("user.id", "3")}}, 7},
		"unknown key":            {query.LogFilter{Attributes: []query.AttributeFilter{equal("missing", "x")}}, 0},
		"severity":               {query.LogFilter{Severity: "ERROR"}, 20},
	} {
		filter := test.filter
		filter.EnvironmentID, filter.From, filter.To, filter.Limit = chtest.Environment, from, from.Add(time.Hour), 100
		rows, _, err := store.ListLogs(ctx, chtest.Project, filter)
		if err != nil {
			t.Fatal(err)
		}
		histogram, err := store.LogHistogram(ctx, chtest.Project, filter)
		if err != nil {
			t.Fatal(err)
		}
		var total, failed, warned int64
		for index, bucket := range histogram.Buckets {
			total, failed, warned = total+bucket.Total, failed+bucket.Errors, warned+bucket.Warnings
			if want := from.Add(time.Duration(index) * time.Minute); !bucket.Start.Equal(want) {
				t.Fatalf("bar %d starts at %v, want %v", index, bucket.Start, want)
			}
		}
		if int64(len(rows)) != test.want || total != test.want {
			t.Errorf("%s: listed %d, counted %d, want %d", name, len(rows), total, test.want)
		}
		if name == "everything" && (failed != 30 || warned != 20 || len(histogram.Buckets) != 61 || histogram.Buckets[0].Total != 2) {
			t.Errorf("errors %d, warnings %d, %d bars, first %+v", failed, warned, len(histogram.Buckets), histogram.Buckets[0])
		}
	}
	past, err := store.LogHistogram(ctx, chtest.Project, query.LogFilter{EnvironmentID: chtest.Environment, From: from.Add(2 * time.Hour), To: from})
	if err != nil || len(past.Buckets) != 0 {
		t.Errorf("a range past retention = %+v, %v", past, err)
	}
}

// The predicate must spell the index expression exactly as the table does, or ClickHouse ignores it.
func TestAttributeFilterUsesItsIndexIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	at := time.Now().UTC().Add(-time.Minute)
	event := chtest.Log(at, "indexed")
	event.RecordAttributes = map[string]any{"user.id": "42", "size": "7"}
	if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{event}); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]int{"42": 1, "7": 0} { // 7 is the value of another attribute.
		filter := query.LogFilter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), Limit: 10, Attributes: []query.AttributeFilter{{Key: "user.id", Value: value}}}
		if rows, _, err := store.ListLogs(ctx, chtest.Project, filter); err != nil || len(rows) != want {
			t.Fatalf("user.id=%s: %d logs, %v", value, len(rows), err)
		}
	}
	if err := store.Exec(ctx, "SYSTEM FLUSH LOGS"); err != nil {
		t.Fatal(err)
	}
	if read := store.Count(t, "SELECT toInt64(max(read_rows)) FROM system.query_log WHERE type = 'QueryFinish' AND current_database = currentDatabase() "+
		"AND query LIKE '%FROM tracepilot_log_records%' AND query LIKE '%indexHint%' AND result_rows = 0"); read != 0 {
		t.Fatalf("the filter read %d rows that its index rules out", read)
	}
}
