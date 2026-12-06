package maintenance_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// seedIncident stores one failing span at `at` under a message no other test
// incident shares, and returns the incident ID it opened.
func seedIncident(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, word string, at time.Time) string {
	t.Helper()
	spanID := hex.EncodeToString([]byte((word + "________")[:8])) // 16 hex characters, unique per word
	event := pgtest.Span(scope, "api", at, spanID, "")
	event.Status, event.ErrorMessage = "ERROR", word+" failure"
	if err := database.RecordFailures(context.Background(), scope, []telemetry.Event{event}); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := database.Pool.QueryRow(context.Background(), "SELECT id::text FROM incidents WHERE project_id = $1 AND error_message = $2", scope.ProjectID, word+" failure").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIncidentRetentionKeepsActiveWorkAndLeavesNoOrphans(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	actor := pgtest.User(t, database)
	old := time.Now().UTC().Add(-120 * 24 * time.Hour).Truncate(time.Second)
	incidents := map[string]string{}
	for _, word := range []string{"alpha", "beta", "gamma"} {
		incidents[word] = seedIncident(t, database, scope, word, old)
	}
	for _, word := range []string{"alpha", "gamma"} {
		if _, err := database.UpdateIncidentStatus(ctx, scope.ProjectID, scope.EnvironmentID, incidents[word], "RESOLVED", auth.Actor{UserID: actor.ID}); err != nil {
			t.Fatal(err)
		}
	}
	// alpha: resolved long ago. beta: still open. gamma: resolved just now.
	if _, err := database.Pool.Exec(ctx, "UPDATE incidents SET updated_at = $2 WHERE id = $1 OR id = $3", incidents["alpha"], old, incidents["beta"]); err != nil {
		t.Fatal(err)
	}

	cutoff := time.Now().UTC().Add(-90 * 24 * time.Hour)
	// One failing event per incident: alpha's occurrence, its evidence row, then alpha itself.
	deleted, err := database.DeleteIncidentsBefore(ctx, cutoff, 100)
	if err != nil || deleted != 3 {
		t.Fatalf("deleted=%d error=%v, want only the long-resolved incident and its history", deleted, err)
	}
	var remaining []string
	rows, err := database.Pool.Query(ctx, "SELECT error_message FROM incidents WHERE project_id = $1 ORDER BY error_message", scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var message string
		if err := rows.Scan(&message); err != nil {
			t.Fatal(err)
		}
		remaining = append(remaining, message)
	}
	rows.Close()
	if strings.Join(remaining, ",") != "beta failure,gamma failure" {
		t.Fatalf("remaining incidents = %v; an open incident and a recently resolved one must survive", remaining)
	}
	for _, table := range []string{"incident_occurrences", "incident_evidence", "incident_status_changes"} {
		orphans := pgtest.CountRows(t, database, "SELECT count(*) FROM "+table+" WHERE project_id = $1 AND incident_id NOT IN (SELECT id FROM incidents WHERE project_id = $1)", scope.ProjectID)
		if orphans != 0 {
			t.Fatalf("%s kept %d rows of a deleted incident", table, orphans)
		}
	}
	if kept := pgtest.CountRows(t, database, "SELECT count(*) FROM incident_evidence WHERE project_id = $1", scope.ProjectID); kept != 2 {
		t.Fatalf("evidence rows = %d, want the 2 that belong to surviving incidents", kept)
	}
}

// TestIncidentRetentionDrainsHistoryLargerThanABatch covers an incident whose history exceeds one
// batch. Each call removes at most a batch per table, and repeating the call until it comes back
// short, as retention.DeleteExpired does, still removes the incident and every row it owned.
func TestIncidentRetentionDrainsHistoryLargerThanABatch(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	old := time.Now().UTC().Add(-120 * 24 * time.Hour).Truncate(time.Second)
	// One fingerprint inside one window: a single incident with three occurrences and three
	// evidence rows.
	batch := []telemetry.Event{
		pgtest.FailingSpan(scope, old, "1111111111111111", "user 1 not found"),
		pgtest.FailingSpan(scope, old.Add(time.Minute), "2222222222222222", "user 2 not found"),
		pgtest.FailingSpan(scope, old.Add(2*time.Minute), "3333333333333333", "user 3 not found"),
	}
	if err := database.RecordFailures(ctx, scope, batch); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"incidents", "issues"} {
		if _, err := database.Pool.Exec(ctx, "UPDATE "+table+" SET status = 'IGNORED', updated_at = $2 WHERE project_id = $1", scope.ProjectID, old); err != nil {
			t.Fatal(err)
		}
	}

	const batchSize = 2
	cutoff := time.Now().UTC().Add(-90 * 24 * time.Hour)
	for calls := 1; ; calls++ {
		deleted, err := database.DeleteIncidentsBefore(ctx, cutoff, batchSize)
		if err != nil {
			t.Fatal(err)
		}
		if deleted < batchSize {
			break
		}
		if calls == 10 {
			t.Fatal("incident retention did not finish; a full batch must always make progress")
		}
	}
	for _, table := range []string{"incidents", "incident_occurrences", "incident_evidence", "incident_status_changes", "issues"} {
		if left := pgtest.CountRows(t, database, "SELECT count(*) FROM "+table+" WHERE project_id = $1", scope.ProjectID); left != 0 {
			t.Fatalf("%s kept %d rows of the expired incident", table, left)
		}
	}
}

func TestAuditAndDeliveryRetentionKeepLiveWork(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	actor := pgtest.User(t, database)
	day := 24 * time.Hour
	for index, age := range []time.Duration{200 * day, 10 * day} {
		if _, err := database.Pool.Exec(ctx, `INSERT INTO audit_events (id, project_id, actor_user_id, action, target_type, target_id, created_at) VALUES ($1, $2, $3, 'member.added', 'user', $5, $4)`,
			telemetry.DeterministicID(time.Now(), "audit", scope.ProjectID, fmt.Sprint(index)), scope.ProjectID, actor.ID, time.Now().UTC().Add(-age), actor.ID); err != nil {
			t.Fatal(err)
		}
	}
	if deleted, err := database.DeleteAuditBefore(ctx, time.Now().UTC().Add(-180*day), 100); err != nil || deleted != 1 {
		t.Fatalf("audit deleted=%d error=%v, want the 200-day-old event only", deleted, err)
	}

	webhook, err := database.CreateWebhook(ctx, scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{Name: "retention", URL: "https://example.com/hook", Events: []string{"incident.opened"}})
	if err != nil {
		t.Fatal(err)
	}
	for index, delivery := range []struct {
		status string
		age    time.Duration
	}{{"succeeded", 40 * day}, {"failed", 40 * day}, {"pending", 40 * day}, {"sending", 40 * day}, {"succeeded", 5 * day}} {
		stamp := time.Now().UTC().Add(-delivery.age)
		if _, err := database.Pool.Exec(ctx, `INSERT INTO webhook_deliveries (id, project_id, webhook_id, event_type, payload, status, attempt, max_attempts, next_attempt_at, created_at, updated_at)
			VALUES ($1, $2, $3, 'incident.opened', '{}', $4, 0, 3, $5, $5, $5)`,
			telemetry.DeterministicID(time.Now(), "delivery", scope.ProjectID, fmt.Sprint(index)), scope.ProjectID, webhook.Webhook.ID, delivery.status, stamp); err != nil {
			t.Fatal(err)
		}
	}
	if deleted, err := database.DeleteDeliveriesBefore(ctx, time.Now().UTC().Add(-30*day), 100); err != nil || deleted != 2 {
		t.Fatalf("deliveries deleted=%d error=%v, want only the two old finished ones", deleted, err)
	}
	if live := pgtest.CountRows(t, database, "SELECT count(*) FROM webhook_deliveries WHERE project_id = $1 AND status IN ('pending', 'sending')", scope.ProjectID); live != 2 {
		t.Fatalf("live deliveries = %d, want 2: unfinished work must never expire", live)
	}
}

func TestConcurrentRetentionRunsDoNotConflict(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	actor := pgtest.User(t, database)
	for index := range 20 {
		if _, err := database.Pool.Exec(ctx, `INSERT INTO audit_events (id, project_id, actor_user_id, action, target_type, target_id, created_at) VALUES ($1, $2, $3, 'member.added', 'user', $5, $4)`,
			telemetry.DeterministicID(time.Now(), "concurrent", scope.ProjectID, fmt.Sprint(index)), scope.ProjectID, actor.ID, time.Now().UTC().Add(-300*24*time.Hour), actor.ID); err != nil {
			t.Fatal(err)
		}
	}
	var (
		wait    sync.WaitGroup
		mutex   sync.Mutex
		total   int64
		failure error
	)
	for range 4 { // four replicas sweeping the same rows in small batches
		wait.Add(1)
		go func() {
			defer wait.Done()
			for {
				deleted, err := database.DeleteAuditBefore(ctx, time.Now().UTC().Add(-180*24*time.Hour), 3)
				mutex.Lock()
				total += deleted
				if err != nil {
					failure = err
				}
				mutex.Unlock()
				if err != nil || deleted == 0 {
					return
				}
			}
		}()
	}
	wait.Wait()
	if failure != nil || total != 20 {
		t.Fatalf("deleted %d rows, error %v; concurrent sweeps must remove each row exactly once", total, failure)
	}
}
