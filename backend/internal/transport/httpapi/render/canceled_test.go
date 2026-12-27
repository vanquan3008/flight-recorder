package render

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAClientThatLeftIsNotAServerError(t *testing.T) {
	gone, leave := context.WithCancel(t.Context())
	leave()
	late, stop := context.WithDeadline(t.Context(), time.Unix(1, 0))
	defer stop()
	for name, test := range map[string]struct {
		ctx    context.Context
		cause  error
		status int
	}{
		"client left":           {gone, fmt.Errorf("query: %w", context.Canceled), StatusClientClosedRequest},
		"our deadline":          {late, context.DeadlineExceeded, http.StatusGatewayTimeout},
		"canceled inside":       {t.Context(), context.Canceled, http.StatusInternalServerError},
		"failure with a client": {t.Context(), errors.New("broken"), http.StatusInternalServerError},
	} {
		response := httptest.NewRecorder()
		WriteInternalErrorContext(test.ctx, response, nil, "read", test.cause)
		if response.Code != test.status {
			t.Errorf("%s: status %d, want %d", name, response.Code, test.status)
		}
	}
}
