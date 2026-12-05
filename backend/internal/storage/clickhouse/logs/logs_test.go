package logs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const (
	testProjectID     = "01900000-0000-7000-8000-000000000001"
	testEnvironmentID = "01900000-0000-7000-8000-000000000002"
)

func infoLog() telemetry.Event {
	at := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)
	return telemetry.Event{ID: telemetry.DeterministicID(at, "log"), ProjectID: testProjectID, EnvironmentID: testEnvironmentID,
		ServiceName: "api", Signal: telemetry.SignalLog, Type: telemetry.EventLog, Timestamp: at, SeverityNumber: 9, LogBody: "ready"}
}

// The store has no client, so a batch that got as far as writing would panic. One bad event keeps
// the whole batch out.
func TestStoreLogsRejectsABadBatchBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*telemetry.Event){
		"another project":     func(event *telemetry.Event) { event.ProjectID = "01900000-0000-7000-8000-000000000099" },
		"another environment": func(event *telemetry.Event) { event.EnvironmentID = "01900000-0000-7000-8000-000000000099" },
		"a span":              func(event *telemetry.Event) { event.Signal = telemetry.SignalTrace },
		"unencodable body":    func(event *telemetry.Event) { event.LogBody = make(chan int) },
		"severity range":      func(event *telemetry.Event) { event.SeverityNumber = 256 },
		"no identity":         func(event *telemetry.Event) { event.ID = "" },
	} {
		bad := infoLog()
		change(&bad)
		err := New(nil).StoreLogs(context.Background(), testProjectID, testEnvironmentID, []telemetry.Event{infoLog(), bad})
		if !errors.Is(err, telemetry.ErrInvalidEvent) {
			t.Errorf("%s: want a permanent content failure, got %v", name, err)
		}
	}
}
