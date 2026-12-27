package maintenance_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// ClickHouse cleanup runs inside WithProjectRetention, so its cutoff must come from the project's
// own policy, fall back to the default, and skip a project that keeps telemetry indefinitely.
func TestProjectRetentionChoosesTheProjectCutoffIntegration(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2001, 2, 20, 12, 0, 0, 0, time.UTC)
	const fallback = 7 * 24 * time.Hour
	day, odd := int32(24), int32(30)
	for _, test := range []struct {
		name     string
		hours    *int32
		fallback time.Duration
		want     time.Time
	}{
		{"own policy", &day, fallback, time.Date(2001, 2, 19, 0, 0, 0, 0, time.UTC)},
		{"own policy with odd hours", &odd, fallback, now.Add(-30 * time.Hour)},
		{"inherited policy", nil, fallback, time.Date(2001, 2, 13, 0, 0, 0, 0, time.UTC)},
		{"kept indefinitely", nil, 0, time.Time{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			database := pgtest.OpenDatabase(t)
			id := telemetry.DeterministicID(now, "retention-project", test.name)
			pgtest.EnsureScope(t, database, config.IngestionConfig{ProjectID: id, ProjectSlug: "retention-" + id[:8], ProjectName: test.name,
				EnvironmentID: telemetry.DeterministicID(now, "retention-environment", test.name), EnvironmentName: "test"})
			t.Cleanup(func() { pgtest.CleanupScope(t, database, id) })
			if test.hours != nil {
				if err := database.UpdateProjectRetention(ctx, id, test.hours, auth.Actor{}); err != nil {
					t.Fatal(err)
				}
			}
			var got time.Time
			if err := database.WithProjectRetention(ctx, id, now, test.fallback, func(before time.Time) error {
				got = before
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if !got.Equal(test.want) {
				t.Fatalf("cutoff = %v, want %v", got, test.want)
			}
		})
	}
}

func TestProjectRetentionSkipsAMissingProjectIntegration(t *testing.T) {
	database := pgtest.OpenDatabase(t)
	t.Cleanup(database.Close)
	called := false
	if err := database.WithProjectRetention(context.Background(), "01900000-0000-7000-8000-0000000006ff", time.Now(), time.Hour, func(time.Time) error {
		called = true
		return nil
	}); err != nil || called {
		t.Fatalf("missing project: called=%t err=%v", called, err)
	}
}
