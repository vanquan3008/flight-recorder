// Package logs coordinates telemetry writes with the incident workflow.
package logs

import (
	"context"
	"errors"
	"sync"

	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

type WriteEvents func(context.Context, []telemetry.Event) error

func Persist(ctx context.Context, events []telemetry.Event, writeLogs, writeSpans, writeFailures WriteEvents) error {
	var logs, spans, failures []telemetry.Event
	for _, event := range events {
		switch event.Signal {
		case telemetry.SignalLog:
			logs = append(logs, event)
		case telemetry.SignalTrace:
			spans = append(spans, event)
		default:
			continue
		}
		if incident.Candidate(event) {
			failures = append(failures, event)
		}
	}
	var group sync.WaitGroup
	var logError, spanError error
	if len(logs) > 0 {
		group.Go(func() { logError = writeLogs(ctx, logs) })
	}
	if len(spans) > 0 {
		group.Go(func() { spanError = writeSpans(ctx, spans) })
	}
	group.Wait()
	// Both errors are kept: one may be invalid content, which the caller isolates by splitting.
	if err := errors.Join(logError, spanError); err != nil {
		return err
	}
	if len(failures) == 0 {
		return nil
	}
	return writeFailures(ctx, failures)
}
