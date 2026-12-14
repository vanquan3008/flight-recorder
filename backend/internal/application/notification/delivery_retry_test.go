package notification

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
)

func TestReceiverCanDeduplicateAfterLostDeliveryResponse(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := r.Header.Get("X-TracePilot-Delivery")
		seen[id]++
		if seen[id] == 1 {
			// Drop the response after the receiver has recorded the delivery.
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()
	service := NewService(deliveryStoreStub{}, slog.Default())
	service.client = sink.Client()
	hook := notificationdomain.WebhookRecord{ID: "hook", URL: sink.URL, Secret: "test"}
	for attempt := 1; attempt <= 2; attempt++ {
		service.dispatchWithAttempt(context.Background(), "delivery-1", attempt, hook, []byte("{}"), "project")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen["delivery-1"] != 2 {
		t.Fatalf("delivery IDs: %v", seen)
	}
}
