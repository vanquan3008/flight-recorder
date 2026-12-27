package replay

import (
	"context"
	"errors"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/application/replay/capture"
	replaydomain "github.com/vanquan3008/tracepilot/internal/domain/replay"
)

func TestReplayLegacyRequestIDOnlyForSafeMethods(t *testing.T) {
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			store, calls := &serviceStore{started: true}, 0
			service := NewService(store, serviceExecutor{calls: &calls, result: replaydomain.Result{Status: "succeeded"}})
			cmd := Command{RequestID: "legacy-request", Request: capture.Request{Method: method, Target: "https://example.test/path"}}
			first, err := service.Run(context.Background(), cmd)
			if method != "GET" && method != "HEAD" {
				if !errors.Is(err, ErrIdempotencyKey) || calls != 0 || store.execution.ID != "" {
					t.Fatalf("legacy mutation accepted: calls=%d err=%v", calls, err)
				}
				return
			}
			if err != nil || first.ID == "" {
				t.Fatalf("safe request: %+v %v", first, err)
			}
			cmd.IdempotencyKey = cmd.RequestID
			cmd.RequestID = "retry"
			second, err := service.Run(context.Background(), cmd)
			if err != nil || second.ID != first.ID || calls != 1 {
				t.Fatalf("legacy retry did not resolve original execution: %+v calls=%d err=%v", second, calls, err)
			}
		})
	}
}
