package signals_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestRecordFailuresMarksContentRejectedByPostgreSQL(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	event := pgtest.Span(scope, "api", time.Now().UTC(), "5555555555555555", "")
	event.Status, event.ErrorMessage = "ERROR", "bad\x00message" // text rejects NUL: SQLSTATE class 22
	err := database.RecordFailures(context.Background(), scope, []telemetry.Event{event})
	if !errors.Is(err, telemetry.ErrInvalidEvent) {
		t.Fatalf("error = %v, want telemetry.ErrInvalidEvent", err)
	}
}
