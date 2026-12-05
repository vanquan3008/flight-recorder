package webhooks_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestWebhookEventConstraintsIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	hook, err := database.CreateWebhook(ctx, scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{
		Name: "event-constraints", URL: "https://example.com/hook", Events: []string{"incident.opened"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, events := range []string{
		`{incident.opened}`, `{incident.resolved}`, `{incident.opened,incident.resolved}`,
	} {
		if _, err := database.Pool.Exec(ctx, "UPDATE webhooks SET events = $1::text[] WHERE id = $2", events, hook.ID); err != nil {
			t.Fatalf("valid events %s: %v", events, err)
		}
	}
	for _, events := range []string{`{}`, `{NULL}`, `{incident.opened,NULL}`, `{unknown.event}`, `{{incident.opened,incident.resolved}}`} {
		t.Run(events, func(t *testing.T) {
			_, err := database.Pool.Exec(ctx, "UPDATE webhooks SET events = $1::text[] WHERE id = $2", events, hook.ID)
			var violation *pgconn.PgError
			if !errors.As(err, &violation) || violation.Code != "23514" {
				t.Fatalf("invalid events %s: got %v, want a check violation", events, err)
			}
		})
	}
}
