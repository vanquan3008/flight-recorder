package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

func TestOriginRecordsTheRequestForAuditing(t *testing.T) {
	for client, want := range map[string]string{"203.0.113.7": "203.0.113.7", unknownClient: ""} {
		var seen auth.Origin
		handler := RequestID()(Origin(func(*http.Request) string { return client })(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
			seen = auth.OriginFrom(request.Context())
		})))
		request := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks", nil)
		request.Header.Set(RequestIDHeader, "req-42")
		request.Header.Set("User-Agent", "console/1.0")
		handler.ServeHTTP(httptest.NewRecorder(), request)
		if seen != (auth.Origin{RequestID: "req-42", ClientIP: want, UserAgent: "console/1.0"}) {
			t.Fatalf("client %q: origin = %+v", client, seen)
		}
	}
}
