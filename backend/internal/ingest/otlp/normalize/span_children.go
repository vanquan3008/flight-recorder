package normalize

import (
	"encoding/hex"

	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// spanEvents counts events without a usable time as dropped.
func (normalizer *Normalizer) spanEvents(events []*tracepb.Span_Event) (kept []telemetry.SpanEvent, dropped uint32, err error) {
	kept = make([]telemetry.SpanEvent, 0, len(events))
	for _, event := range events {
		at := unixNanos(event.GetTimeUnixNano())
		if at.IsZero() {
			dropped++
			continue
		}
		attributes, attributesError := normalizer.repairedAttributes(event.GetAttributes())
		if attributesError != nil {
			return nil, 0, attributesError
		}
		kept = append(kept, telemetry.SpanEvent{
			Timestamp:         at,
			Name:              normalizer.message(event.GetName()),
			Attributes:        attributes.values,
			DroppedAttributes: event.GetDroppedAttributesCount() + attributes.dropped,
		})
	}
	return kept, dropped, nil
}

// spanLinks counts links that point to no span as dropped.
func (normalizer *Normalizer) spanLinks(links []*tracepb.Span_Link) (kept []telemetry.SpanLink, dropped uint32, err error) {
	kept = make([]telemetry.SpanLink, 0, len(links))
	for _, link := range links {
		if !validIdentifier(link.GetTraceId(), 16, false) || !validIdentifier(link.GetSpanId(), 8, false) {
			dropped++
			continue
		}
		attributes, attributesError := normalizer.repairedAttributes(link.GetAttributes())
		if attributesError != nil {
			return nil, 0, attributesError
		}
		kept = append(kept, telemetry.SpanLink{
			TraceID:           hex.EncodeToString(link.GetTraceId()),
			SpanID:            hex.EncodeToString(link.GetSpanId()),
			TraceState:        normalizer.label(link.GetTraceState()),
			Flags:             link.GetFlags(),
			Attributes:        attributes.values,
			DroppedAttributes: link.GetDroppedAttributesCount() + attributes.dropped,
		})
	}
	return kept, dropped, nil
}
