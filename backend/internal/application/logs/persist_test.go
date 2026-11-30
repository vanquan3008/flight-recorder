package logs

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestPersistRoutesAndWaitsForEveryStore(t *testing.T) {
	info := telemetry.Event{ID: "info", Signal: telemetry.SignalLog}
	failure := telemetry.Event{ID: "error", Signal: telemetry.SignalLog, SeverityNumber: 17}
	span := telemetry.Event{ID: "span", Signal: telemetry.SignalTrace, Status: "OK"}
	failedSpan := telemetry.Event{ID: "failed-span", Signal: telemetry.SignalTrace, Status: "ERROR"}
	routed := map[string][]string{"logs": {"info", "error"}, "spans": {"span", "failed-span"}, "failures": {"failed-span", "error"}}
	for _, failAt := range []string{"", "logs", "spans", "failures"} {
		t.Run(failAt, func(t *testing.T) {
			var mu sync.Mutex
			calls := map[string][]string{}
			problem := errors.New("store unavailable")
			writer := func(name string) WriteEvents {
				return func(_ context.Context, events []telemetry.Event) error {
					mu.Lock()
					defer mu.Unlock()
					for _, event := range events {
						calls[name] = append(calls[name], event.ID)
					}
					if name == failAt {
						return problem
					}
					return nil
				}
			}
			err := Persist(context.Background(), []telemetry.Event{info, span, failedSpan, failure}, writer("logs"), writer("spans"), writer("failures"))
			if (failAt != "") != errors.Is(err, problem) || (failAt == "" && err != nil) {
				t.Fatalf("failing %q returned %v", failAt, err)
			}
			// Logs and spans are both attempted; failures only after both are stored.
			want := map[string][]string{"logs": routed["logs"], "spans": routed["spans"]}
			if failAt == "" || failAt == "failures" {
				want["failures"] = routed["failures"]
			}
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("calls %v, want %v", calls, want)
			}
		})
	}
}

// One write keeps going while the other is slow, and a failure of either reports both.
func TestPersistWritesLogsAndSpansConcurrently(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	invalid := fmt.Errorf("bad record: %w", telemetry.ErrInvalidEvent)
	telemetryWriter := func(result error) WriteEvents {
		return func(context.Context, []telemetry.Event) error {
			started <- struct{}{}
			<-release
			return result
		}
	}
	done := make(chan error, 1)
	go func() {
		done <- Persist(context.Background(), []telemetry.Event{{ID: "l", Signal: telemetry.SignalLog}, {ID: "s", Signal: telemetry.SignalTrace}},
			telemetryWriter(invalid), telemetryWriter(errors.New("timeout")), func(context.Context, []telemetry.Event) error { return nil })
	}()
	for range 2 {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("the second write waited for the first")
		}
	}
	close(release)
	if err := <-done; !errors.Is(err, telemetry.ErrInvalidEvent) || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("error = %v, want both failures", err)
	}
}

func TestHealthyTelemetryNeverReachesTheIncidentStore(t *testing.T) {
	incidents := func(context.Context, []telemetry.Event) error {
		t.Fatal("healthy telemetry reached PostgreSQL")
		return nil
	}
	telemetryStore := func(context.Context, []telemetry.Event) error { return nil }
	events := []telemetry.Event{{Signal: telemetry.SignalLog, SeverityNumber: 9}, {Signal: telemetry.SignalTrace, Status: "OK"}}
	if err := Persist(context.Background(), events, telemetryStore, telemetryStore, incidents); err != nil {
		t.Fatal(err)
	}
}
