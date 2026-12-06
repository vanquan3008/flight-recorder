package pgtest

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func NewScope(t *testing.T) (*Database, config.IngestionConfig) {
	t.Helper()
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	url := os.Getenv("TRACEPILOT_DATABASE_URL")
	if url == "" {
		t.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	database, err := OpenWithOptions(context.Background(), config.DatabaseConfig{URL: url, MaxConnections: 4, MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute}, Options{WebhookEncryptionKey: hex.EncodeToString([]byte(strings.Repeat("w", 32)))})
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC()
	run := stamp.Format(time.RFC3339Nano) + t.Name()
	project := telemetry.DeterministicID(stamp, "flow-project", run)
	scope := config.IngestionConfig{ProjectID: project, ProjectSlug: "flow-" + project[24:], ProjectName: "Flow regression", EnvironmentID: telemetry.DeterministicID(stamp, "flow-environment", run), EnvironmentName: "test"}
	if err := database.EnsureIngestionScope(context.Background(), scope); err != nil {
		database.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := database.Pool.Exec(context.Background(), "DELETE FROM webhooks WHERE project_id=$1", project); err != nil {
			t.Error(err)
		}
		CleanupScope(t, database, project)
	})
	return database, scope
}

// User creates an account to act as; storage records who changed an incident or a setting.
func User(t testing.TB, database *Database) auth.User {
	t.Helper()
	email := fmt.Sprintf("actor-%d@example.test", time.Now().UnixNano())
	user, err := database.CreateUser(context.Background(), auth.CreateUserParams{Email: email, DisplayName: "Test actor", Password: "a-long-enough-passphrase"}, auth.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = database.Pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", user.ID) })
	return user
}

func OpenDatabase(t *testing.T) *Database {
	t.Helper()
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	databaseURL := os.Getenv("TRACEPILOT_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	database, openError := Open(context.Background(), config.DatabaseConfig{
		URL:                   databaseURL,
		MaxConnections:        4,
		MaxConnectionLifetime: time.Minute,
		MaxConnectionIdleTime: time.Minute,
		HealthCheckPeriod:     time.Minute,
	})
	if openError != nil {
		t.Fatal(openError)
	}
	return database
}

func EnsureScope(t *testing.T, database *Database, ingestion config.IngestionConfig) {
	t.Helper()
	if scopeError := database.EnsureIngestionScope(context.Background(), ingestion); scopeError != nil {
		t.Fatal(scopeError)
	}
}

func CleanupScope(t testing.TB, database *Database, projectID string) {
	t.Helper()
	defer database.Close()
	for _, table := range []string{"incidents", "issues"} {
		if _, deleteError := database.Pool.Exec(context.Background(), "DELETE FROM "+table+" WHERE project_id = $1", projectID); deleteError != nil {
			t.Errorf("delete integration %s: %v", table, deleteError)
			return
		}
	}
	if _, deleteError := database.Pool.Exec(context.Background(), "DELETE FROM projects WHERE id = $1", projectID); deleteError != nil {
		t.Errorf("delete integration project: %v", deleteError)
	}
}
