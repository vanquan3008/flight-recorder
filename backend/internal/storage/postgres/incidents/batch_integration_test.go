package incidents_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// One batch extends several incidents at once: each RESOLVED one reopens once, an IGNORED one stays
// ignored, a new failure opens an incident, and a retry changes nothing.
func TestOneBatchReopensAndExtendsSeveralIncidents(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	actor := auth.Actor{UserID: pgtest.User(t, database).ID}
	failedAt := time.Now().UTC().Truncate(time.Second).Add(-30 * time.Minute)
	messages := []string{"payment declined", "card expired", "fraud suspected"}
	var first []telemetry.Event
	for index, message := range messages {
		first = append(first, pgtest.FailingSpan(scope, failedAt, fmt.Sprintf("%016x", index+1), message))
	}
	if err := database.RecordFailures(ctx, scope, first); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	rows, err := database.Pool.Query(ctx, "SELECT error_message, id FROM incidents WHERE project_id = $1", scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var message, id string
		if err := rows.Scan(&message, &id); err != nil {
			t.Fatal(err)
		}
		ids[message] = id
	}
	rows.Close()
	for message, status := range map[string]string{"payment declined": "RESOLVED", "card expired": "RESOLVED", "fraud suspected": "IGNORED"} {
		if _, err := database.UpdateIncidentStatus(ctx, scope.ProjectID, scope.EnvironmentID, ids[message], status, actor); err != nil {
			t.Fatal(err)
		}
	}

	returnedAt := time.Now().UTC().Add(time.Second) // after the resolve
	batch := []telemetry.Event{pgtest.FailingSpan(scope, returnedAt, "00000000000000a1", "brand new failure")}
	for index, message := range messages {
		batch = append(batch, pgtest.FailingSpan(scope, returnedAt, fmt.Sprintf("%016x", index+11), message))
	}
	for range 2 { // the second attempt models an exporter retry
		if err := database.RecordFailures(ctx, scope, batch); err != nil {
			t.Fatal(err)
		}
	}

	for message, want := range map[string]string{"payment declined": "OPEN", "card expired": "OPEN", "fraud suspected": "IGNORED"} {
		if got := incidentStatus(t, database, ids[message]); got != want {
			t.Errorf("%s is %s, want %s", message, got, want)
		}
	}
	var reopens, incidents, occurrences int
	if err := database.Pool.QueryRow(ctx, `SELECT count(*) FROM incident_status_changes
		WHERE project_id = $1 AND previous_status = 'RESOLVED' AND status = 'OPEN' AND actor_user_id IS NULL`, scope.ProjectID).Scan(&reopens); err != nil {
		t.Fatal(err)
	}
	if err := database.Pool.QueryRow(ctx, "SELECT count(*), sum(occurrence_count) FROM incidents WHERE project_id = $1", scope.ProjectID).Scan(&incidents, &occurrences); err != nil {
		t.Fatal(err)
	}
	if reopens != 2 || incidents != 4 || occurrences != 7 {
		t.Fatalf("reopens=%d incidents=%d occurrences=%d, want 2, 4 and 7", reopens, incidents, occurrences)
	}
}

// Batches that share fingerprints, listed in different orders, run at once without deadlocking,
// and every event is counted exactly once.
func TestConcurrentBatchesSharingFingerprintsDoNotDeadlock(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const writers, rounds, perBatch, distinct = 6, 5, 12, 6
	base := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Minute)
	var group sync.WaitGroup
	failures := make(chan error, writers)
	for writer := range writers {
		group.Go(func() {
			for round := range rounds {
				batch := make([]telemetry.Event, perBatch)
				for index := range batch {
					spanID := fmt.Sprintf("%04x%04x%08x", writer, round, index)
					batch[index] = pgtest.FailingSpan(scope, base.Add(time.Duration(round*perBatch+index)*time.Millisecond), spanID, fmt.Sprintf("failure kind %c", 'a'+index%distinct))
				}
				rand.Shuffle(len(batch), func(i, j int) { batch[i], batch[j] = batch[j], batch[i] })
				if err := database.RecordFailures(ctx, scope, batch); err != nil {
					failures <- err
					return
				}
			}
		})
	}
	group.Wait()
	close(failures)
	for err := range failures {
		t.Fatal(err)
	}
	var incidents, occurrences, rows int
	if err := database.Pool.QueryRow(ctx, "SELECT count(*), sum(occurrence_count) FROM incidents WHERE project_id = $1", scope.ProjectID).Scan(&incidents, &occurrences); err != nil {
		t.Fatal(err)
	}
	if err := database.Pool.QueryRow(ctx, "SELECT count(*) FROM incident_occurrences WHERE project_id = $1", scope.ProjectID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if want := writers * rounds * perBatch; incidents != distinct || occurrences != want || rows != want {
		t.Fatalf("incidents=%d occurrences=%d rows=%d, want %d incidents and %d occurrences", incidents, occurrences, rows, distinct, want)
	}
}
