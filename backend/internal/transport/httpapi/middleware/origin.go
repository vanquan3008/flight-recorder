package middleware

import (
	"net/http"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

// unknownClient is what config.ClientAddress reports for a peer it cannot parse.
const unknownClient = "unknown"

// Origin attaches where the request came from to its context, so every audit entry the request
// causes records the same request ID, client address and user agent. It runs after RequestID.
func Origin(clientAddress func(*http.Request) string) func(http.Handler) http.Handler {
	return func(nextHandler http.Handler) http.Handler {
		return http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
			client := clientAddress(request)
			if client == unknownClient {
				client = ""
			}
			ctx := auth.WithOrigin(request.Context(), auth.Origin{
				RequestID: request.Header.Get(RequestIDHeader), ClientIP: client, UserAgent: request.UserAgent(),
			})
			nextHandler.ServeHTTP(responseWriter, request.WithContext(ctx))
		})
	}
}
