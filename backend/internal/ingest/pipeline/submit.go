package pipeline

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// Submit waits until accepted events have committed. This is the Phase 2
// durability boundary: returning success never means "only queued in memory".
// It reports committed events, events storage rejected as invalid (retrying
// them cannot help), and an error for temporary failures that must be retried.
//
// Requests within the project budgets reserve slots and bytes together. Larger
// requests progress in bounded parts; after the first part, admission waits for
// storage within the continuation deadline instead of the initial overload window.
func (pipeline *Pipeline) Submit(ctx context.Context, events []telemetry.Event) (persisted, rejected int, err error) {
	if len(events) == 0 {
		return 0, 0, nil
	}
	admissionContext, cancelAdmission := context.WithTimeout(ctx, pipeline.enqueueTimeout)
	defer cancelAdmission()
	continuationContext, cancelContinuation := context.WithTimeout(ctx, 3*pipeline.batchTimeout+pipeline.flushInterval)
	defer cancelContinuation()
	stopShutdownWatch := context.AfterFunc(pipeline.admissionContext, func() { cancelAdmission(); cancelContinuation() })
	defer stopShutdownWatch()

	ack := make(chan error, len(events))
	accepted := 0
	// Events that can never fit the byte budget are rejected like events storage
	// refuses: retrying the request cannot help, so it must not fail with 503.
	oversized := 0
	wait := func(admissionError error) (int, int, error) {
		persisted, rejected, err := pipeline.waitForAcks(ctx, ack, accepted, admissionError)
		return persisted, rejected + oversized, err
	}
	pipeline.submitMutex.RLock()
	if !pipeline.accepting {
		pipeline.submitMutex.RUnlock()
		return 0, 0, ErrUnavailable
	}
	pipeline.submitMutex.RUnlock()
	part := make([]item, 0, min(len(events), int(pipeline.slotCapacity)))
	var partBytes int64
	admit := func() error {
		if len(part) == 0 {
			return nil
		}
		reservationContext := admissionContext
		if accepted > 0 {
			reservationContext = continuationContext
		}
		releaseSlots, err := pipeline.projectSlots.Acquire(reservationContext, part[0].event.ProjectID, int64(len(part)))
		if err != nil {
			pipeline.observeReserveFailure(err)
			return err
		}
		release, err := pipeline.projectBytes.Acquire(reservationContext, part[0].event.ProjectID, partBytes)
		if err != nil {
			releaseSlots()
			pipeline.observeReserveFailure(err)
			return err
		}
		if reserveError := pipeline.reserve(reservationContext, int64(len(part)), partBytes); reserveError != nil {
			release()
			releaseSlots()
			return reserveError
		}
		pipeline.submitMutex.RLock()
		if !pipeline.accepting {
			pipeline.submitMutex.RUnlock()
			for _, queued := range part {
				pipeline.releaseBytes(queued.bytes)
			}
			release()
			releaseSlots()
			return ErrUnavailable
		}
		var remaining atomic.Int64
		remaining.Store(int64(len(part)))
		for _, queued := range part {
			queued.releaseProject = func() {
				if remaining.Add(-1) == 0 {
					release()
					releaseSlots()
				}
			}
			pipeline.queue <- queued
		}
		pipeline.submitMutex.RUnlock()
		accepted += len(part)
		pipeline.setQueueDepth(len(pipeline.queue))
		part, partBytes = part[:0], 0
		return nil
	}
	for _, event := range events {
		eventBytes := estimateBytes(event)
		if eventBytes > pipeline.projectBytes.Limit(event.ProjectID) {
			oversized++
			continue
		}
		if int64(len(part)) == pipeline.projectSlots.Limit(event.ProjectID) || partBytes+eventBytes > pipeline.projectBytes.Limit(event.ProjectID) || (len(part) > 0 && part[0].event.ProjectID != event.ProjectID) {
			if admitError := admit(); admitError != nil {
				return wait(admissionFailure(admitError))
			}
		}
		part = append(part, item{event: event, ack: ack, bytes: eventBytes})
		partBytes += eventBytes
	}
	admitError := admit()
	if admitError != nil {
		return wait(admissionFailure(admitError))
	}
	return wait(nil)
}

// admissionFailure keeps ErrUnavailable for every failed admission and adds ErrOverloaded when
// capacity stayed full until the admission or continuation deadline. Shutdown and cancellation
// end admission with context.Canceled instead.
func admissionFailure(reason error) error {
	if errors.Is(reason, context.DeadlineExceeded) {
		return errors.Join(ErrUnavailable, ErrOverloaded, reason)
	}
	return errors.Join(ErrUnavailable, reason)
}

// reserve takes queue slots and bytes for a whole part of a request, or
// neither. Slots are always taken before bytes, so two requests cannot each
// hold what the other is waiting for.
func (pipeline *Pipeline) reserve(ctx context.Context, events, bytes int64) error {
	if acquireError := pipeline.slotBudget.Acquire(ctx, events); acquireError != nil {
		pipeline.observeReserveFailure(acquireError)
		return acquireError
	}
	if acquireError := pipeline.byteBudget.Acquire(ctx, bytes); acquireError != nil {
		pipeline.slotBudget.Release(events)
		pipeline.observeReserveFailure(acquireError)
		return acquireError
	}
	pipeline.setIngestionBytes(pipeline.inflightBytes.Add(bytes))
	pipeline.setIngestionInflight(pipeline.inflightEvents.Add(events))
	return nil
}

func (pipeline *Pipeline) observeReserveFailure(reason error) {
	if errors.Is(reason, context.DeadlineExceeded) {
		pipeline.observeAdmissionTimeout()
	}
}

func (pipeline *Pipeline) waitForAcks(ctx context.Context, ack <-chan error, accepted int, admissionError error) (persisted, rejected int, err error) {
	err = admissionError
	for range accepted {
		select {
		case persistError := <-ack:
			switch {
			case persistError == nil:
				persisted++
			case errors.Is(persistError, telemetry.ErrInvalidEvent):
				rejected++
			default:
				err = errors.Join(err, persistError)
			}
		case <-ctx.Done():
			return persisted, rejected, errors.Join(err, ctx.Err())
		}
	}
	return persisted, rejected, err
}
