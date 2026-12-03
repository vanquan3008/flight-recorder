package logs_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/logs"
)

func TestWideLogsPageByBytesWithoutLosingRecordsIntegration(t *testing.T) {
	store := chtest.New(t)
	ctx := context.Background()
	at := time.Now().UTC()
	events := make([]telemetry.Event, 100)
	for index := range events {
		events[index] = chtest.Log(at.Add(time.Duration(index)*time.Nanosecond), fmt.Sprint(index))
		events[index].RecordAttributes = make(map[string]any)
		for attribute := range 100 {
			events[index].RecordAttributes[fmt.Sprintf("wide.%d", attribute)] = strings.Repeat("x", 4000)
		}
	}
	// Each write represents a request within the receiver's 4 MiB limit; the
	// regression is the combined read page exceeding 32 MiB.
	for offset := 0; offset < len(events); offset += 8 {
		if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, events[offset:min(offset+8, len(events))]); err != nil {
			t.Fatal(err)
		}
	}
	filter := query.LogFilter{EnvironmentID: chtest.Environment, From: at, To: at.Add(time.Second), Limit: 100}
	seen := make(map[string]bool)
	for {
		rows, more, err := store.ListLogs(ctx, chtest.Project, filter)
		if err != nil || len(rows) == 0 {
			t.Fatalf("page: %d, %t, %v", len(rows), more, err)
		}
		for _, row := range rows {
			if seen[row.EventID] {
				t.Fatal("cursor repeated a record")
			}
			seen[row.EventID] = true
		}
		if !more {
			break
		}
		last := rows[len(rows)-1]
		filter.Before, filter.CursorID = last.OccurredAt, last.EventID
	}
	if len(seen) != len(events) {
		t.Fatalf("read %d of %d records", len(seen), len(events))
	}
}

func TestWeeklyLogsDeduplicateRetriesPreserveJSONAndPageByNanosecond(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	monday := time.Date(2026, 1, 5, 0, 0, 0, 123456789, time.UTC)
	before := chtest.Log(monday.Add(-time.Second), "sunday")
	one, two := chtest.Log(monday, "monday1"), chtest.Log(monday, "monday2")
	one.TraceID, one.SpanID = "11111111111111111111111111111111", "2222222222222222"
	one.ObservedTimestamp = monday.Add(time.Nanosecond)
	one.ServiceName = "api\t' OR 1=1 --\\line\n"
	batch := []telemetry.Event{before, one, two}
	if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, batch); err != nil {
		t.Fatal(err)
	}
	// Different batch boundaries must not change event-level deduplication.
	for _, event := range []telemetry.Event{two, before, one} {
		if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{event}); err != nil {
			t.Fatal(err)
		}
	}
	filter := query.LogFilter{EnvironmentID: chtest.Environment, Limit: 1}
	var ids []string
	for {
		rows, _, err := store.ListLogs(ctx, chtest.Project, filter)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			break
		}
		// As in the API, the extra row is only a next-page indicator.
		row := rows[0]
		ids = append(ids, row.EventID)
		if len(ids) > 3 {
			t.Fatal("cursor repeated rows")
		}
		filter.Before, filter.CursorID = row.OccurredAt, row.EventID
	}
	if len(ids) != 3 || ids[2] != before.ID || ids[0] == ids[1] {
		t.Fatalf("pagination lost or duplicated logs: %v", ids)
	}
	got, err := store.GetLog(ctx, chtest.Project, chtest.Environment, one.ID)
	if err != nil || !got.OccurredAt.Equal(monday) || got.ObservedAt == nil || !got.ObservedAt.Equal(one.ObservedTimestamp) {
		t.Fatalf("timestamp precision lost: %+v, %v", got, err)
	}
	wantRecord, _ := logs.RecordOf(one)
	liveRecord, _ := query.LogRecordOf(one)
	if !reflect.DeepEqual(liveRecord, wantRecord) {
		t.Fatalf("live and stored log contracts differ: %+v / %+v", liveRecord, wantRecord)
	}
	if !reflect.DeepEqual(got, wantRecord) {
		t.Fatalf("raw log changed: %+v, want %+v", got, wantRecord)
	}
	filter = query.LogFilter{EnvironmentID: chtest.Environment, Service: one.ServiceName, TraceID: one.TraceID, Search: "đặt hàng", Limit: 10}
	if rows, _, err := store.ListLogs(ctx, chtest.Project, filter); err != nil || len(rows) != 1 || rows[0].EventID != one.ID {
		t.Fatalf("typed filters failed: %+v, %v", rows, err)
	}
	logs, uncorrelated, err := store.LogQuality(ctx, chtest.Project, chtest.Environment, "", monday.Add(-time.Minute), monday.Add(time.Minute))
	if err != nil || logs != 3 || uncorrelated != 2 {
		t.Fatalf("counts include retries: %d/%d, %v", logs, uncorrelated, err)
	}
	other := "01900000-0000-7000-8000-000000000099"
	if row, err := store.GetLog(ctx, other, chtest.Environment, one.ID); err != nil || row.EventID != "" {
		t.Fatalf("project leak: %+v, %v", row, err)
	}
	if rows, _, err := store.ListLogs(ctx, chtest.Project, query.LogFilter{EnvironmentID: other, Limit: 10}); err != nil || len(rows) != 0 {
		t.Fatalf("environment leak: %+v, %v", rows, err)
	}
	type partition struct {
		Name string `ch:"partition"`
	}
	partitions, err := client.QueryRows[partition](ctx, store.Raw, "SELECT DISTINCT partition FROM system.parts WHERE database={db:String} AND table='tracepilot_log_records' AND active ORDER BY partition",
		map[string]string{"db": store.Raw.Config().Database})
	if err != nil || len(partitions) != 2 || partitions[0].Name != "2025-12-29" || partitions[1].Name != "2026-01-05" {
		t.Fatalf("expected Monday UTC week partitions: %v, %v", partitions, err)
	}
}

func TestLogSearchIgnoresCaseAndMatchesQuotesAndWildcardsLiterally(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	at := time.Now().UTC().Truncate(time.Millisecond)
	match, other := chtest.Log(at, "search-match"), chtest.Log(at.Add(time.Millisecond), "search-other")
	match.LogBody = "Payment FAILED: \"card_declined\" 50%"
	other.LogBody = "payment failed: card declined 50x"
	if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{match, other}); err != nil {
		t.Fatal(err)
	}
	filter := query.LogFilter{EnvironmentID: chtest.Environment, Search: `failed: "card_declined" 50%`,
		From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 10}
	rows, _, err := store.ListLogs(ctx, chtest.Project, filter)
	if err != nil || len(rows) != 1 || rows[0].EventID != match.ID {
		t.Fatalf("search = %+v, %v; want only the log with the quoted text", rows, err)
	}
}
