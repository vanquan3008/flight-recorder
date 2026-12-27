package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/config"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/alerts"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/analytics"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/client"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/detection"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/identity"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/incidents"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/issues"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/maintenance"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/outbox"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/replays"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/schema"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/signals"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/webhooks"
)

type Database struct {
	pool *pgxpool.Pool
	*detection.DetectionStore
	*schema.SchemaStore
	*signals.SignalStore
	*alerts.AlertStore
	*incidents.IncidentStore
	*issues.IssueStore
	*outbox.OutboxStore
	*webhooks.WebhookStore
	*identity.IdentityStore
	*replays.ReplayStore
	*analytics.AnalyticsStore
	*maintenance.MaintenanceStore
}

type Observer = client.Observer

type Options struct {
	WebhookEncryptionKey string
	Observer             Observer
}

func Open(applicationContext context.Context, configuration config.DatabaseConfig) (*Database, error) {
	return open(applicationContext, configuration, Options{})
}

func OpenWithOptions(applicationContext context.Context, configuration config.DatabaseConfig, options Options) (*Database, error) {
	return open(applicationContext, configuration, options)
}

func open(applicationContext context.Context, configuration config.DatabaseConfig, options Options) (*Database, error) {
	databasePool, openError := client.Open(applicationContext, configuration, options.Observer)
	if openError != nil {
		return nil, openError
	}
	database, err := New(databasePool, options.WebhookEncryptionKey)
	if err != nil {
		databasePool.Close()
		return nil, err
	}
	return database, nil
}

func New(databasePool *pgxpool.Pool, webhookEncryptionKey string) (*Database, error) {
	var webhookKey []byte
	if webhookEncryptionKey != "" {
		var keyError error
		webhookKey, keyError = notificationdomain.DecodeEncryptionKey(webhookEncryptionKey)
		if keyError != nil {
			return nil, fmt.Errorf("parse webhook encryption key: %w", keyError)
		}
	}
	return &Database{
		pool:             databasePool,
		DetectionStore:   detection.New(databasePool),
		SchemaStore:      schema.New(databasePool),
		SignalStore:      signals.New(databasePool),
		AlertStore:       alerts.New(databasePool),
		IncidentStore:    incidents.New(databasePool),
		IssueStore:       issues.New(databasePool),
		OutboxStore:      outbox.New(databasePool, webhookKey),
		WebhookStore:     webhooks.New(databasePool, webhookKey),
		IdentityStore:    identity.New(databasePool),
		ReplayStore:      replays.New(databasePool),
		AnalyticsStore:   analytics.New(databasePool),
		MaintenanceStore: maintenance.New(databasePool),
	}, nil
}

// PoolSnapshot reports how busy the connection pool is, for saturation metrics.
func (database *Database) PoolSnapshot() metrics.PoolSnapshot {
	stats := database.pool.Stat()
	return metrics.PoolSnapshot{
		Acquired: stats.AcquiredConns(), Idle: stats.IdleConns(), Max: stats.MaxConns(),
		EmptyAcquires: stats.EmptyAcquireCount(), AcquireWait: stats.AcquireDuration(),
	}
}

func (database *Database) Close() {
	database.pool.Close()
}
