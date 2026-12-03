package identity_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// Replicas started together run the same startup steps against a database that
// may not hold their project or bootstrap key yet.
func TestReplicasStartingTogetherProvisionTheSameScopeAndKey(t *testing.T) {
	database, _ := pgtest.NewScope(t)
	const rounds = 60
	var replicas [4]*pgtest.Database
	for index := range replicas {
		replicas[index] = pgtest.OpenReplica(t)
	}
	for round := range rounds {
		at := time.Now().UTC()
		scope := config.IngestionConfig{
			ProjectID: telemetry.DeterministicID(at, "startup-project", fmt.Sprint(round), t.Name()), ProjectSlug: fmt.Sprintf("startup-%d-%d", round, at.UnixNano()), ProjectName: "Startup race",
			EnvironmentID: telemetry.DeterministicID(at, "startup-environment", fmt.Sprint(round), t.Name()), EnvironmentName: "test",
		}
		t.Cleanup(func() { cleanupStartupScope(t, database, scope.ProjectID) })
		for _, err := range pgtest.RunOnReplicas(replicas[:], func(_ int, replica *pgtest.Database) error {
			return replica.EnsureIngestionScope(context.Background(), scope)
		}) {
			if err != nil {
				t.Fatalf("round %d: %v; replicas starting together must all come up", round, err)
			}
		}
	}
}

func cleanupStartupScope(t *testing.T, database *pgtest.Database, projectID string) {
	t.Helper()
	if _, err := database.Pool.Exec(context.Background(), "DELETE FROM projects WHERE id = $1", projectID); err != nil {
		t.Fatal(err)
	}
}
