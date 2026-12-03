package pgtest

import (
	"context"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
)

func CountRows(t *testing.T, database *Database, query string, args ...any) int {
	t.Helper()
	var count int
	if err := database.Pool.QueryRow(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// CreateWebhook registers an incident.opened webhook and returns its ID.
func CreateWebhook(t *testing.T, database *Database, scope config.IngestionConfig, name string) string {
	t.Helper()
	issued, err := database.CreateWebhook(context.Background(), scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{
		Name: name, URL: "https://example.com/" + name, Events: []string{"incident.opened"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return issued.ID
}
