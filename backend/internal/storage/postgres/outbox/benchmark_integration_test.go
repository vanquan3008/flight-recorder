package outbox_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/outbox"
)

func BenchmarkWebhookFanoutIntegration(b *testing.B) {
	for _, subscribers := range []int{1, 16} {
		b.Run(fmt.Sprint(subscribers), func(b *testing.B) { benchmarkWebhookFanout(b, subscribers) })
	}
}

func benchmarkWebhookFanout(b *testing.B, subscribers int) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		b.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	ctx := context.Background()
	database, err := pgtest.OpenWithOptions(ctx, config.DatabaseConfig{
		URL: os.Getenv("TRACEPILOT_DATABASE_URL"), MaxConnections: 4,
		MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute,
	}, pgtest.Options{WebhookEncryptionKey: hex.EncodeToString([]byte(strings.Repeat("w", 32)))})
	if err != nil {
		b.Fatal(err)
	}
	at := time.Now().UTC()
	project := telemetry.DeterministicID(at, b.Name())
	scope := config.IngestionConfig{ProjectID: project, ProjectSlug: "fanout-" + project, ProjectName: "Fanout benchmark", EnvironmentID: telemetry.DeterministicID(at, "environment", b.Name()), EnvironmentName: "benchmark"}
	b.Cleanup(func() { pgtest.CleanupScope(b, database, project) })
	if err := database.EnsureIngestionScope(ctx, scope); err != nil {
		b.Fatal(err)
	}
	for index := range subscribers {
		if _, err := database.CreateWebhook(ctx, project, auth.Actor{}, notificationdomain.CreateWebhookParams{
			Name: fmt.Sprint("subscriber-", index), URL: "https://example.com/hook", Events: []string{"incident.opened"},
		}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		if err := pgx.BeginFunc(ctx, database.Pool, func(tx pgx.Tx) error {
			return outbox.EnqueueDeliveries(ctx, tx, project, "incident.opened", fmt.Sprint(iteration), map[string]string{"incident_id": "benchmark"})
		}); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(subscribers*b.N)/b.Elapsed().Seconds(), "deliveries/s")
}
