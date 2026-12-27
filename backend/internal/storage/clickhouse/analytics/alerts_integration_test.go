package analytics_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestRequestWindowsMatchBeforeAndAfterRollupsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	from := end.Add(-30 * time.Minute)
	var spans []telemetry.Event
	for index := range 30 { // one request a minute, every fifth one failed
		status := "OK"
		if index%5 == 0 {
			status = "ERROR"
		}
		spans = append(spans, chtest.ServerSpan(from.Add(time.Duration(index)*time.Minute+time.Second), fmt.Sprint("window", index), "api", 100*time.Millisecond, status))
	}
	spans = append(spans, chtest.ServerSpan(end.Add(-time.Second), "other", "web", 20*time.Millisecond, "OK"))
	chtest.StoreSpans(t, store, spans...)

	read := func(service string, step time.Duration, first time.Time) []alert.Sample {
		t.Helper()
		samples, err := store.RequestWindows(ctx, chtest.Project, chtest.Environment, service, 5*time.Minute, step, first, end)
		if err != nil {
			t.Fatal(err)
		}
		return samples
	}
	now := read("", time.Minute, end)
	if len(now) != 2 || now[0].Service != "api" || now[0].Requests != 5 || now[0].Errors != 1 || !now[0].End.Equal(end) || now[1].Service != "web" || now[1].Requests != 1 {
		t.Fatalf("current windows = %+v", now)
	}
	if latency := now[0].P95Latency; latency < 99*time.Millisecond || latency > 101*time.Millisecond {
		t.Fatalf("p95 = %v", latency)
	}
	raw := read("api", time.Minute, end.Add(-20*time.Minute))
	if len(raw) != 21 {
		t.Fatalf("windows = %d, want one per minute", len(raw))
	}
	for _, sample := range raw {
		if sample.Requests != 5 || sample.Errors != 1 {
			t.Fatalf("sample = %+v", sample)
		}
	}
	if every4 := read("api", 4*time.Minute, end.Add(-20*time.Minute)); len(every4) != 6 || !every4[1].End.Equal(end.Add(-16*time.Minute)) {
		t.Fatalf("stepped windows = %+v", every4)
	}
	if _, err := store.RefreshSpanRollups(ctx); err != nil {
		t.Fatal(err)
	}
	if rolled := read("api", time.Minute, end.Add(-20*time.Minute)); !reflect.DeepEqual(rolled, raw) {
		t.Fatalf("rollups changed the windows:\nraw    %+v\nrolled %+v", raw, rolled)
	}
}

func TestTelemetryMinutesReadSpansAndLogsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	chtest.StoreSpans(t, store,
		chtest.ServerSpan(end.Add(-10*time.Minute), "a", "api", time.Millisecond, "OK"), chtest.ServerSpan(end.Add(-10*time.Minute+time.Second), "b", "api", time.Millisecond, "OK"),
		chtest.ServerSpan(end.Add(-5*time.Minute), "c", "web", time.Millisecond, "OK"), chtest.ServerSpan(end, "later", "api", time.Millisecond, "OK"))
	if err := store.Exec(ctx, fmt.Sprintf("INSERT INTO tracepilot_log_records (project_id, environment_id, event_id, service_name, occurred_at) VALUES ('%s', '%s', generateUUIDv4(), 'api', toDateTime64('%s', 9, 'UTC'))",
		chtest.Project, chtest.Environment, end.Add(-3*time.Minute).Format("2006-01-02 15:04:05"))); err != nil {
		t.Fatal(err)
	}
	minutes, err := store.TelemetryMinutes(ctx, chtest.Project, chtest.Environment, []string{"api", "silent"}, end.Add(-30*time.Minute), end)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]time.Time{"api": {end.Add(-10 * time.Minute), end.Add(-3 * time.Minute)}}; !reflect.DeepEqual(minutes, want) {
		t.Fatalf("minutes = %v, want %v", minutes, want)
	}
}
