package pipeline

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// Submit admits events in bounded parts and waits until storage has settled every admitted one.
// rejected counts the events that can never be stored; err means the rest is worth retrying.
func (pipeline *Pipeline) Submit(ctx context.Context, events []telemetry.Event) (persisted, rejected int, err error) {
	if len(events) == 0 {
		return 0, 0, nil
	}
	if !pipeline.Ready() {
		return 0, 0, ErrUnavailable
	}
	ack := make(chan error, len(events))
	accepted, oversized, admissionError := pipeline.admit(ctx, events, ack)
	persisted, rejected, err = waitForAcks(ctx, ack, accepted)
	if admissionError != nil {
		err = errors.Join(ErrUnavailable, admissionError, err)
	}
	return persisted, rejected + oversized, err
}

// admit queues the events, all at once when they fit their project's budget. A larger request goes in
// parts of a batch: parts that fill the budget could only be admitted while the project is idle. An
// event too large to ever fit is counted as oversized instead, because failing the request would only
// make its sender retry it.
func (pipeline *Pipeline) admit(ctx context.Context, events []telemetry.Event, ack chan error) (accepted, oversized int, err error) {
	window, closeWindow := pipeline.admissionWindow(ctx, pipeline.enqueueTimeout)
	defer func() { closeWindow() }()

	part := make([]item, 0, min(len(events), int(pipeline.slotCapacity)))
	var partBytes int64
	flush := func() error {
		if len(part) == 0 {
			return nil
		}
		if admitError := pipeline.admitPart(window, part, partBytes); admitError != nil {
			return admitError
		}
		if accepted == 0 {
			// Giving up now would waste what is already queued, so later parts may wait for the
			// earlier ones to be stored.
			closeWindow()
			window, closeWindow = pipeline.admissionWindow(ctx, storeAttempts*pipeline.batchTimeout+pipeline.flushInterval)
		}
		accepted += len(part)
		part, partBytes = part[:0], 0
		return nil
	}

	for _, event := range events {
		eventBytes := estimateEventBytes(event)
		slotLimit, byteLimit := pipeline.projectSlots.Limit(event.ProjectID), pipeline.projectBytes.Limit(event.ProjectID)
		if eventBytes > byteLimit {
			oversized++
			continue
		}
		if int64(len(events)) > slotLimit {
			slotLimit = min(slotLimit, int64(max(pipeline.batchSize, 1)))
		}
		full := int64(len(part)) == slotLimit || partBytes+eventBytes > byteLimit
		if full || (len(part) > 0 && part[0].event.ProjectID != event.ProjectID) {
			if flushError := flush(); flushError != nil {
				return accepted, oversized, flushError
			}
		}
		part = append(part, item{event: event, ack: ack, bytes: eventBytes})
		partBytes += eventBytes
	}
	err = flush()
	return accepted, oversized, err
}

// admissionWindow bounds how long a request waits for space. Shutdown closes it early.
func (pipeline *Pipeline) admissionWindow(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	window, cancel := context.WithTimeout(ctx, timeout)
	stopWatching := context.AfterFunc(pipeline.admissionContext, cancel)
	return window, func() {
		stopWatching()
		cancel()
	}
}

// admitPart reserves space for one project's events and queues them, or does neither.
func (pipeline *Pipeline) admitPart(ctx context.Context, part []item, partBytes int64) error {
	release, reserveError := pipeline.reserve(ctx, part[0].event.ProjectID, int64(len(part)), partBytes)
	if reserveError != nil {
		if errors.Is(reserveError, context.DeadlineExceeded) {
			pipeline.metrics.ObserveAdmissionTimeout()
			return fmt.Errorf("%w: %w", ErrOverloaded, reserveError)
		}
		return reserveError
	}

	pipeline.submitMutex.RLock()
	defer pipeline.submitMutex.RUnlock()
	if !pipeline.accepting {
		for _, queued := range part {
			pipeline.releaseShared(queued.bytes)
		}
		release()
		return ErrUnavailable
	}
	var remaining atomic.Int64
	remaining.Store(int64(len(part)))
	releaseProject := func() {
		if remaining.Add(-1) == 0 {
			release()
		}
	}
	for _, queued := range part {
		queued.releaseProject = releaseProject
		pipeline.queue <- queued // Never blocks: each event holds a reserved slot.
	}
	pipeline.metrics.SetIngestionQueueDepth(len(pipeline.queue))
	return nil
}

// reserve takes a project's share and then the shared budget, or neither. Everyone takes slots before
// bytes in both, so two requests cannot each hold what the other is waiting for. The returned function
// gives back the project's share; releaseShared gives back the shared budget one event at a time.
func (pipeline *Pipeline) reserve(ctx context.Context, project string, events, bytes int64) (releaseProject func(), err error) {
	releaseSlots, err := pipeline.projectSlots.Acquire(ctx, project, events)
	if err != nil {
		return nil, err
	}
	releaseBytes, err := pipeline.projectBytes.Acquire(ctx, project, bytes)
	if err != nil {
		releaseSlots()
		return nil, err
	}
	releaseProject = func() {
		releaseBytes()
		releaseSlots()
	}
	if err := pipeline.slotBudget.Acquire(ctx, events); err != nil {
		releaseProject()
		return nil, err
	}
	if err := pipeline.byteBudget.Acquire(ctx, bytes); err != nil {
		pipeline.slotBudget.Release(events)
		releaseProject()
		return nil, err
	}
	pipeline.metrics.SetIngestionBytes(pipeline.inflightBytes.Add(bytes))
	pipeline.metrics.SetIngestionInflight(pipeline.inflightEvents.Add(events))
	return releaseProject, nil
}

func (pipeline *Pipeline) releaseShared(bytes int64) {
	pipeline.byteBudget.Release(bytes)
	pipeline.slotBudget.Release(1)
	pipeline.metrics.SetIngestionBytes(pipeline.inflightBytes.Add(-bytes))
	pipeline.metrics.SetIngestionInflight(pipeline.inflightEvents.Add(-1))
}

// waitForAcks reports the first storage failure: during an outage every event carries the same one.
func waitForAcks(ctx context.Context, ack <-chan error, accepted int) (persisted, rejected int, err error) {
	for range accepted {
		select {
		case persistError := <-ack:
			switch {
			case persistError == nil:
				persisted++
			case errors.Is(persistError, telemetry.ErrInvalidEvent):
				rejected++
			case err == nil:
				err = persistError
			}
		case <-ctx.Done():
			return persisted, rejected, errors.Join(err, ctx.Err())
		}
	}
	return persisted, rejected, err
}
