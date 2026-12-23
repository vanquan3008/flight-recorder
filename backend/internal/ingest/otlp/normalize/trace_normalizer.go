package normalize

import (
	"encoding/hex"
	"errors"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// span repairs what is over a limit or malformed around the span, and rejects only a span without usable
// IDs or times.
func (normalizer *Normalizer) span(origin *source, span *tracepb.Span) (telemetry.Event, error) {
	normalizer = normalizer.repairing()
	own, ownError := normalizer.repairedAttributes(span.GetAttributes())
	if ownError != nil {
		return telemetry.Event{}, ownError
	}
	spanEvents, droppedEvents, spanEventsError := normalizer.spanEvents(span.GetEvents())
	if spanEventsError != nil {
		return telemetry.Event{}, spanEventsError
	}
	spanLinks, droppedLinks, spanLinksError := normalizer.spanLinks(span.GetLinks())
	if spanLinksError != nil {
		return telemetry.Event{}, spanLinksError
	}
	if !validSpan(span) {
		return telemetry.Event{}, errors.New("span identity or timestamps are invalid")
	}
	// What the span did and how it ended come from its own attributes: the resource, and spans it
	// only links to, describe something else.
	httpStatus := httpStatusAttribute(own.values, "http.response.status_code", "http.status_code")
	failure := normalizer.spanException(span)
	eventType := telemetry.SpanType(own.values, int32(span.GetKind()))
	if failure.described() {
		eventType = telemetry.EventException
	}
	statusMessage := normalizer.message(span.GetStatus().GetMessage())
	errorMessage := failure.message
	if errorMessage == "" && span.GetStatus().GetCode() == tracepb.Status_STATUS_CODE_ERROR {
		errorMessage = statusMessage
	}
	startedAt, endedAt := unixNanos(span.GetStartTimeUnixNano()), unixNanos(span.GetEndTimeUnixNano())
	traceID := hex.EncodeToString(span.GetTraceId())
	spanID := hex.EncodeToString(span.GetSpanId())
	event := telemetry.Event{
		TraceID:           traceID,
		SpanID:            spanID,
		ParentSpanID:      hex.EncodeToString(span.GetParentSpanId()),
		Type:              eventType,
		Timestamp:         startedAt,
		Duration:          endedAt.Sub(startedAt),
		Status:            spanStatus(span),
		HTTPStatus:        httpStatus,
		Operation:         normalizer.message(span.GetName()),
		ErrorType:         failure.errorType,
		ErrorMessage:      errorMessage,
		Stacktrace:        failure.stacktrace,
		Signal:            telemetry.SignalTrace,
		TraceState:        normalizer.label(span.GetTraceState()),
		TraceFlags:        span.GetFlags(),
		SpanKind:          int32(span.GetKind()),
		StatusMessage:     statusMessage,
		DroppedAttributes: span.GetDroppedAttributesCount() + own.dropped + origin.droppedAttributes,
		DroppedEvents:     span.GetDroppedEventsCount() + droppedEvents,
		DroppedLinks:      span.GetDroppedLinksCount() + droppedLinks,
		SpanEvents:        spanEvents,
		SpanLinks:         spanLinks,
	}
	normalizer.stamp(&event, origin, own.values, normalizer.spanAttributes(origin, own.values, spanEvents, spanLinks))
	event.ID = telemetry.DeterministicID(startedAt, normalizer.configuration.ProjectID, normalizer.configuration.EnvironmentID, traceID, spanID)
	if validationError := event.Validate(); validationError != nil {
		return telemetry.Event{}, validationError
	}
	return event, nil
}

// spanAttributes joins everything known about a span under one map; what is closer to its resource wins.
func (normalizer *Normalizer) spanAttributes(origin *source, own map[string]any, events []telemetry.SpanEvent, links []telemetry.SpanLink) map[string]any {
	all := origin.merged(own)
	for _, event := range events {
		addMissing(all, event.Attributes)
	}
	for _, link := range links {
		addMissing(all, link.Attributes)
	}
	scope := make(map[string]any, 2)
	for key, value := range map[string]string{"otel.scope.name": origin.scope.GetName(), "otel.scope.version": origin.scope.GetVersion()} {
		if value != "" && normalizer.redacts(key) {
			value = redacted
		}
		if value != "" {
			scope[key] = value
		}
	}
	addMissing(all, scope)
	return all
}

func addMissing(all, more map[string]any) {
	for key, value := range more {
		if _, exists := all[key]; !exists {
			all[key] = value
		}
	}
}

func validSpan(span *tracepb.Span) bool {
	startedAt, endedAt := span.GetStartTimeUnixNano(), span.GetEndTimeUnixNano()
	return startedAt != 0 && startedAt <= endedAt && endedAt <= maxSignedNanoseconds &&
		validIdentifier(span.GetTraceId(), 16, false) &&
		validIdentifier(span.GetSpanId(), 8, false) &&
		validIdentifier(span.GetParentSpanId(), 8, true)
}
