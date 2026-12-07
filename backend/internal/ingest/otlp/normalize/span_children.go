package normalize

import (
	"encoding/hex"
	"errors"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func (normalizer *Normalizer) normalizeSpanEvents(events []*tracepb.Span_Event) ([]telemetry.SpanEvent, error) {
	result := make([]telemetry.SpanEvent, 0, len(events))
	for _, event := range events {
		if event.GetTimeUnixNano() > maxSignedNanoseconds {
			return nil, errors.New("span event timestamp is invalid")
		}
		if textError := normalizer.validateText(event.GetName()); textError != nil {
			return nil, textError
		}
		attributes, attributesError := normalizer.attributeValues(event.GetAttributes())
		if attributesError != nil {
			return nil, attributesError
		}
		result = append(result, telemetry.SpanEvent{
			Timestamp:         unixNanos(event.GetTimeUnixNano()),
			Name:              normalizer.scrub(event.GetName()),
			Attributes:        attributes,
			DroppedAttributes: event.GetDroppedAttributesCount(),
		})
	}
	return result, nil
}

func (normalizer *Normalizer) normalizeSpanLinks(links []*tracepb.Span_Link) ([]telemetry.SpanLink, error) {
	result := make([]telemetry.SpanLink, 0, len(links))
	for _, link := range links {
		if !validIdentifier(link.GetTraceId(), 16, false) || !validIdentifier(link.GetSpanId(), 8, false) {
			return nil, errors.New("span link identity is invalid")
		}
		if textError := normalizer.validateText(link.GetTraceState()); textError != nil {
			return nil, textError
		}
		attributes, attributesError := normalizer.attributeValues(link.GetAttributes())
		if attributesError != nil {
			return nil, attributesError
		}
		result = append(result, telemetry.SpanLink{
			TraceID:           hex.EncodeToString(link.GetTraceId()),
			SpanID:            hex.EncodeToString(link.GetSpanId()),
			TraceState:        link.GetTraceState(),
			Flags:             link.GetFlags(),
			Attributes:        attributes,
			DroppedAttributes: link.GetDroppedAttributesCount(),
		})
	}
	return result, nil
}
