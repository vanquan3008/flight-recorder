package maintenance_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// Retention holds a transaction open while ClickHouse deletes rows. The session's idle limit must
// not end that transaction and release the policy lock before the work finishes.
func TestRetentionWorkOutlastsTheIdleTransactionLimitIntegration(t *testing.T) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	ctx := context.Background()
	database, err := pgtest.Open(ctx, config.DatabaseConfig{URL: os.Getenv("TRACEPILOT_DATABASE_URL"), MaxConnections: 2,
		MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute,
		IdleInTransactionTimeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	projectID := "01900000-0000-7000-8000-000000000a01"
	if err := database.EnsureIngestionScope(ctx, config.IngestionConfig{ProjectID: projectID, ProjectSlug: "idle-retention", ProjectName: "Idle retention",
		EnvironmentID: "01900000-0000-7000-8000-000000000a02", EnvironmentName: "test"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pgtest.CleanupScope(t, database, projectID) })

	slowWork := func(time.Time) error {
		time.Sleep(time.Second)
		return nil
	}
	if err := database.WithProjectRetention(ctx, projectID, time.Now(), 24*time.Hour, slowWork); err != nil {
		t.Fatalf("project retention: %v", err)
	}
	if err := database.WithLongestRetention(ctx, time.Now(), 24*time.Hour, slowWork); err != nil {
		t.Fatalf("partition retention: %v", err)
	}
	// Other transactions on the same pool keep the configured limit.
	var limit string
	if err := database.Pool.QueryRow(ctx, "SHOW idle_in_transaction_session_timeout").Scan(&limit); err != nil || limit != "300ms" {
		t.Fatalf("session limit after retention = %q, %v", limit, err)
	}
}
