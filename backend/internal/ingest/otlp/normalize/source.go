package normalize

import (
	"maps"
	"strings"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// source is what every span or log record of one group inherits from where it came from: its resource
// and its instrumentation scope, converted and limited once for the whole group. Events share its maps,
// so nothing may change them later.
type source struct {
	resourceAttributes map[string]any
	scopeAttributes    map[string]any
	resourceSchemaURL  string
	scope              *commonpb.InstrumentationScope
	scopeSchemaURL     string
	droppedAttributes  uint32   // Counted on every record of the group.
	lost               []string // What the IDs of the group's logs add for texts that were cut or dropped.
}

func (normalizer *Normalizer) source(resource *resourcepb.Resource, resourceSchemaURL string, scope *commonpb.InstrumentationScope, scopeSchemaURL string) (*source, error) {
	normalizer = normalizer.repairing()
	origin := &source{
		resourceSchemaURL: normalizer.label(resourceSchemaURL), scope: normalizer.repairedScope(scope), scopeSchemaURL: normalizer.label(scopeSchemaURL),
	}
	resourceAttributes, resourceError := normalizer.repairedAttributes(resource.GetAttributes())
	if resourceError != nil {
		return nil, resourceError
	}
	scopeAttributes, scopeError := normalizer.repairedAttributes(scope.GetAttributes())
	if scopeError != nil {
		return nil, scopeError
	}
	origin.resourceAttributes, origin.scopeAttributes = resourceAttributes.values, scopeAttributes.values
	origin.droppedAttributes = resourceAttributes.dropped + scopeAttributes.dropped
	origin.lost = normalizer.repairs.identity()
	return origin, nil
}

func (normalizer *Normalizer) repairedAttributes(attributes []*commonpb.KeyValue) (*attributeBuilder, error) {
	builder := newAttributeBuilder(normalizer)
	return builder, builder.addAll(attributes)
}

// merged joins a record's own attributes with those it inherits. The resource wins a shared key, then
// the scope.
func (from *source) merged(own map[string]any) map[string]any {
	all := make(map[string]any, len(own)+len(from.scopeAttributes)+len(from.resourceAttributes))
	maps.Copy(all, own)
	maps.Copy(all, from.scopeAttributes)
	maps.Copy(all, from.resourceAttributes)
	return all
}

// stamp fills the fields every signal shares: the configured project and environment, the service and
// request the attributes name, and the resource and scope the record came from.
func (normalizer *Normalizer) stamp(event *telemetry.Event, from *source, own, attributes map[string]any) {
	event.ProjectID = normalizer.configuration.ProjectID
	event.EnvironmentID = normalizer.configuration.EnvironmentID
	event.Environment = normalizer.configuration.EnvironmentName
	event.ServiceName = stringAttribute(attributes, "service.name")
	if strings.TrimSpace(event.ServiceName) == "" {
		event.ServiceName = unknownService
	}
	event.ServiceVersion = stringAttribute(attributes, "service.version")
	event.RequestID = requestID(attributes)
	event.Attributes = attributes
	event.ResourceAttributes = from.resourceAttributes
	event.ResourceSchemaURL = from.resourceSchemaURL
	event.ScopeName = from.scope.GetName()
	event.ScopeVersion = from.scope.GetVersion()
	event.ScopeSchemaURL = from.scopeSchemaURL
	event.ScopeAttributes = from.scopeAttributes
	event.RecordAttributes = own
}
