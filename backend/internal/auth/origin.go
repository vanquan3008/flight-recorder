package auth

import (
	"context"
	"strings"
	"unicode/utf8"
)

// maxUserAgentBytes bounds the client-controlled user agent kept with an audit entry.
const maxUserAgentBytes = 512

// Origin is where a request came from. The HTTP boundary attaches it to the request context,
// and every audit entry the request causes records it.
type Origin struct {
	RequestID string
	ClientIP  string
	UserAgent string
}

type originKey struct{}

// WithOrigin attaches origin to ctx, trimming the user agent to a bounded, valid UTF-8 prefix.
func WithOrigin(ctx context.Context, origin Origin) context.Context {
	origin.UserAgent = truncateUTF8(strings.TrimSpace(origin.UserAgent), maxUserAgentBytes)
	return context.WithValue(ctx, originKey{}, origin)
}

// OriginFrom returns the origin attached to ctx, or a zero Origin for work that did not start
// with a request, such as a command-line tool.
func OriginFrom(ctx context.Context) Origin {
	origin, _ := ctx.Value(originKey{}).(Origin)
	return origin
}

func truncateUTF8(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	value = value[:limit]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
