package normalize

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"math"
	"strings"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
)

// unknownService names records that arrive without a service, as OpenTelemetry SDKs do.
const unknownService = "unknown_service"

// essentialKeys are kept even when a resource or record already holds the most attributes it may:
// they name the service and the request.
var essentialKeys = func() map[string]struct{} {
	keys := map[string]struct{}{"service.name": {}, "service.version": {}}
	for _, key := range requestIDKeys {
		keys[key] = struct{}{}
	}
	return keys
}()

// repairs makes one log or span fit the limits instead of rejecting it, as OpenTelemetry SDKs do: long
// texts are cut, attributes over the count are dropped and counted, and values nested too deep become
// JSON text. A shortened record can still be found and read; a rejected one is lost.
type repairs struct {
	lost hash.Hash
}

// repairing returns a normalizer for one log or span, or for the source of a group of them.
func (normalizer *Normalizer) repairing() *Normalizer {
	copied := *normalizer
	copied.repairs = &repairs{}
	return &copied
}

// cut limits text by its JSON-encoded length and remembers the whole of what it shortened. The text
// must already be scrubbed: cutting first could leave half a credential that no pattern matches.
func (repairs *repairs) cut(text string, limit int) string {
	short := truncateEncoded(text, limit)
	if short != text {
		repairs.remember(text)
	}
	return short
}

func (repairs *repairs) remember(texts ...string) {
	if repairs.lost == nil {
		repairs.lost = sha256.New()
	}
	for _, text := range texts {
		_, _ = repairs.lost.Write([]byte(text))
		_, _ = repairs.lost.Write([]byte{0})
	}
}

// identity tells apart logs that became equal only because a repair shortened them. It is empty for a
// log stored whole.
func (repairs *repairs) identity() []string {
	if repairs.lost == nil {
		return nil
	}
	return []string{hex.EncodeToString(repairs.lost.Sum(nil))}
}

// withoutNUL drops NUL characters from a repaired record's text and refuses them in any other. They
// are dropped rather than replaced so that redaction still recognizes the words around them.
func (normalizer *Normalizer) withoutNUL(value string) (string, error) {
	if !containsNUL(value) {
		return value, nil
	}
	if normalizer.repairs == nil {
		return "", errNULText
	}
	return strings.ReplaceAll(value, "\x00", ""), nil
}

// label repairs a short text that describes a record, such as its severity or event name.
func (normalizer *Normalizer) label(value string) string {
	return normalizer.repairs.cut(strings.ReplaceAll(value, "\x00", ""), normalizer.configuration.MaxAttributeValueBytes)
}

// message repairs a text that may carry a secret, such as a span's name or status message.
func (normalizer *Normalizer) message(value string) string {
	return normalizer.label(normalizer.scrub(strings.ReplaceAll(value, "\x00", "")))
}

// repairedScope copies the scope only when its name or version needs a repair.
func (normalizer *Normalizer) repairedScope(scope *commonpb.InstrumentationScope) *commonpb.InstrumentationScope {
	name, version := normalizer.label(scope.GetName()), normalizer.label(scope.GetVersion())
	if name == scope.GetName() && version == scope.GetVersion() {
		return scope
	}
	return &commonpb.InstrumentationScope{
		Name: name, Version: version, Attributes: scope.GetAttributes(), DroppedAttributesCount: scope.GetDroppedAttributesCount(),
	}
}

// putRepaired stores a value cut to its limit, or drops and counts the attribute when its key is
// unusable or there are too many. Keys inside a value do not count: storage keeps it as one text.
func (builder *attributeBuilder) putRepaired(key string, value any) error {
	if _, exists := builder.values[key]; exists {
		return nil
	}
	limits, repairs := builder.normalizer.configuration, builder.normalizer.repairs
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, essential := essentialKeys[key]
	full := len(builder.values) >= limits.MaxAttributesPerRecord && !essential
	if full || key == "" || len(key) > limits.MaxAttributeValueBytes {
		builder.dropped++
		repairs.remember(key, string(encoded))
		return nil
	}
	if len(encoded) > limits.MaxAttributeValueBytes {
		text, isText := value.(string)
		if !isText {
			text = string(encoded) // Storage keeps structured values as JSON text too.
		}
		value = repairs.cut(text, limits.MaxAttributeValueBytes)
	}
	builder.values[key] = value
	return nil
}

// limitDepth turns a list or map at the deepest allowed level into JSON text, so nothing nests below
// it. Only a repaired record gets here with a value that has more levels.
func (builder *attributeBuilder) limitDepth(value any, size, depth int) (any, error) {
	if size == 0 || depth != builder.normalizer.configuration.MaxAttributeDepth {
		return value, nil
	}
	encoded, err := json.Marshal(value)
	return string(encoded), err
}

// nonFiniteText spells a number that JSON cannot hold the way OTLP/JSON does.
func nonFiniteText(value float64) string {
	switch {
	case math.IsInf(value, 1):
		return "Infinity"
	case math.IsInf(value, -1):
		return "-Infinity"
	default:
		return "NaN"
	}
}
