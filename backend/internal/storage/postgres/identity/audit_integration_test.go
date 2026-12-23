package identity_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestPlatformAuditListsAccountChangesWithTheirOriginIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	actor := pgtest.User(t, database)
	ctx := auth.WithOrigin(context.Background(), auth.Origin{RequestID: "req-audit", ClientIP: "203.0.113.7", UserAgent: "console/1.0"})

	created, err := database.CreateUser(ctx, auth.CreateUserParams{
		Email: fmt.Sprintf("audited-%d@example.test", time.Now().UnixNano()), DisplayName: "Audited", Password: "a-long-enough-passphrase",
	}, auth.Actor{UserID: actor.ID})
	if err != nil {
		t.Fatal(err)
	}
	hours := int32(84)
	if err := database.UpdateProjectRetention(ctx, scope.ProjectID, &hours, auth.Actor{UserID: actor.ID}); err != nil {
		t.Fatal(err)
	}

	events, err := database.ListPlatformAuditEvents(context.Background(), auth.AuditFilter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	var found *auth.AuditEvent
	for index, event := range events {
		if event.ProjectID != "" {
			t.Fatalf("a project change reached the platform trail: %+v", event)
		}
		if event.TargetID == created.ID && event.Action == "user.created" {
			found = &events[index]
		}
	}
	if found == nil || found.ActorUserID != actor.ID || found.RequestID != "req-audit" || found.ClientIP != "203.0.113.7" || found.UserAgent != "console/1.0" {
		t.Fatalf("account creation entry = %+v", found)
	}

	// The trail is append-only, yet deleting the actor still clears the reference to them.
	if _, err := database.Pool.Exec(context.Background(), "UPDATE audit_events SET action = 'user.deleted' WHERE id = $1", found.ID); err == nil {
		t.Fatal("an audit entry was rewritten")
	}
	if _, err := database.Pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", actor.ID); err != nil {
		t.Fatalf("the append-only trail blocked deleting its actor: %v", err)
	}
	var actorID *string
	if err := database.Pool.QueryRow(context.Background(), "SELECT actor_user_id::text FROM audit_events WHERE id = $1", found.ID).Scan(&actorID); err != nil || actorID != nil {
		t.Fatalf("actor after deletion = %v, %v; want the entry kept without its actor", actorID, err)
	}
	t.Cleanup(func() { _, _ = database.Pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", created.ID) })
}
