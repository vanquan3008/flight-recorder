package normalize

import (
	"encoding/hex"
	"errors"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// span merges resource, scope, span, event and link attributes into one map.
// Limits apply to that map, and resource keys win on collision.
func (normalizer *Normalizer) span(resource *resourcepb.Resource, resourceSchemaURL string, scope *commonpb.InstrumentationScope, scopeSchemaURL string, span *tracepb.Span) (telemetry.Event, error) {
	attributes := newAttributeBuilder(normalizer)
	groups := [][]*commonpb.KeyValue{resource.GetAttributes(), scope.GetAttributes(), span.GetAttributes()}
	for _, spanEvent := range span.GetEvents() {
		groups = append(groups, spanEvent.GetAttributes())
	}
	for _, link := range span.GetLinks() {
		groups = append(groups, link.GetAttributes())
	}
	if addError := attributes.addAll(groups...); addError != nil {
		return telemetry.Event{}, addError
	}
	if textError := normalizer.validateText(resourceSchemaURL, scope.GetName(), scope.GetVersion(), scopeSchemaURL, span.GetName(), span.GetStatus().GetMessage(), span.GetTraceState()); textError != nil {
		return telemetry.Event{}, textError
	}
	if scope.GetName() != "" {
		if addError := attributes.addSynthetic("otel.scope.name", scope.GetName()); addError != nil {
			return telemetry.Event{}, addError
		}
	}
	if scope.GetVersion() != "" {
		if addError := attributes.addSynthetic("otel.scope.version", scope.GetVersion()); addError != nil {
			return telemetry.Event{}, addError
		}
	}
	origin, originError := normalizer.source(resource, resourceSchemaURL, scope, scopeSchemaURL, span.GetAttributes())
	if originError != nil {
		return telemetry.Event{}, originError
	}
	spanEvents, spanEventsError := normalizer.normalizeSpanEvents(span.GetEvents())
	if spanEventsError != nil {
		return telemetry.Event{}, spanEventsError
	}
	spanLinks, spanLinksError := normalizer.normalizeSpanLinks(span.GetLinks())
	if spanLinksError != nil {
		return telemetry.Event{}, spanLinksError
	}

	if !validSpan(span) {
		return telemetry.Event{}, errors.New("span identity or timestamps are invalid")
	}
	// What the span did and how it ended come from its own attributes: the resource, and spans it
	// only links to, describe something else.
	httpStatus, httpStatusError := httpStatusAttribute(origin.recordAttributes, "http.response.status_code", "http.status_code")
	if httpStatusError != nil {
		return telemetry.Event{}, httpStatusError
	}
	failure := normalizer.spanException(span)
	eventType := telemetry.SpanType(origin.recordAttributes, int32(span.GetKind()))
	if failure.described() {
		eventType = telemetry.EventException
	}
	statusMessage := normalizer.scrub(span.GetStatus().GetMessage())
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
		Operation:         normalizer.scrub(span.GetName()),
		ErrorType:         failure.errorType,
		ErrorMessage:      errorMessage,
		Stacktrace:        failure.stacktrace,
		Signal:            telemetry.SignalTrace,
		TraceState:        span.GetTraceState(),
		TraceFlags:        span.GetFlags(),
		SpanKind:          int32(span.GetKind()),
		StatusMessage:     statusMessage,
		DroppedAttributes: span.GetDroppedAttributesCount(),
		DroppedEvents:     span.GetDroppedEventsCount(),
		DroppedLinks:      span.GetDroppedLinksCount(),
		SpanEvents:        spanEvents,
		SpanLinks:         spanLinks,
	}
	normalizer.stamp(&event, origin, attributes.values)
	event.ID = telemetry.DeterministicID(startedAt, normalizer.configuration.ProjectID, normalizer.configuration.EnvironmentID, traceID, spanID)
	if validationError := event.Validate(); validationError != nil {
		return telemetry.Event{}, validationError
	}
	return event, nil
}

func validSpan(span *tracepb.Span) bool {
	startedAt, endedAt := span.GetStartTimeUnixNano(), span.GetEndTimeUnixNano()
	return startedAt != 0 && startedAt <= endedAt && endedAt <= maxSignedNanoseconds &&
		validIdentifier(span.GetTraceId(), 16, false) &&
		validIdentifier(span.GetSpanId(), 8, false) &&
		validIdentifier(span.GetParentSpanId(), 8, true)
}
