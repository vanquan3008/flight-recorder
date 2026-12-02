package webhooks

import (
	"context"
	"errors"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
)

func TestStoreRejectsInvalidInputsBeforeDatabaseCall(t *testing.T) {
	store := &WebhookStore{}
	_, createErr := store.CreateWebhook(context.Background(), "proj-1", auth.Actor{}, notificationdomain.CreateWebhookParams{
		Name:   "   ",
		URL:    "http://insecure.example.com",
		Events: []string{"incident.opened"},
	})
	if !errors.Is(createErr, notificationdomain.ErrInvalidWebhook) {
		t.Fatalf("expected ErrInvalidWebhook from CreateWebhook, got %v", createErr)
	}

	_, updateErr := store.UpdateWebhook(context.Background(), "proj-1", "hook-1", auth.Actor{}, notificationdomain.UpdateWebhookParams{
		Name:   "valid",
		URL:    "https://127.0.0.1/hook",
		Events: []string{"incident.opened"},
	})
	if !errors.Is(updateErr, notificationdomain.ErrInvalidWebhook) {
		t.Fatalf("expected ErrInvalidWebhook from UpdateWebhook, got %v", updateErr)
	}

	_, listErr := store.ListWebhookDeliveries(context.Background(), "proj-1", notificationdomain.DeliveryFilter{
		WebhookID: "hook-1",
		Status:    "bogus",
	})
	if !errors.Is(listErr, notificationdomain.ErrInvalidWebhook) {
		t.Fatalf("expected ErrInvalidWebhook for invalid delivery status, got %v", listErr)
	}
}
