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

// WithOrigin attaches origin to ctx with its user agent made safe to store.
func WithOrigin(ctx context.Context, origin Origin) context.Context {
	origin.UserAgent = CleanUserAgent(origin.UserAgent, maxUserAgentBytes)
	return context.WithValue(ctx, originKey{}, origin)
}

// OriginFrom returns the origin attached to ctx, or a zero Origin for work that did not start
// with a request, such as a command-line tool.
func OriginFrom(ctx context.Context) Origin {
	origin, _ := ctx.Value(originKey{}).(Origin)
	return origin
}

// CleanUserAgent makes a client's user agent safe to store: at most limit bytes of valid UTF-8. HTTP
// allows any byte above 0x7F in a header, while PostgreSQL refuses text that is not valid UTF-8.
func CleanUserAgent(userAgent string, limit int) string {
	userAgent = strings.TrimSpace(strings.ToValidUTF8(userAgent, string(utf8.RuneError)))
	if len(userAgent) <= limit {
		return userAgent
	}
	return strings.ToValidUTF8(userAgent[:limit], "") // drops a character cut in half
}
