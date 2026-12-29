package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/vanquan3008/tracepilot/internal/application/replay"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	ingestotlp "github.com/vanquan3008/tracepilot/internal/ingest/otlp"
	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres"
)

const staleReplayCleanupTimeout = 5 * time.Second

func buildMetricsPipeline(
	cfg config.Config,
	storeMetrics func(context.Context, config.IngestionConfig, []telemetry.MetricDataPoint) error,
	catalog *scopeCatalog,
	selfMetrics *metrics.Registry,
) *pipeline.MetricsPipeline {
	return pipeline.NewMetricsPipeline(
		pipeline.MetricsPipelineConfig{
			QueueSize:     cfg.Queue.QueueSize,
			QueueMaxBytes: cfg.Queue.QueueMaxBytes,
			BatchSize:     cfg.Queue.BatchSize,
			BatchTimeout:  cfg.Queue.BatchTimeout,
			Workers:       cfg.Queue.Workers,
			MaxRetries:    2,
			Metrics:       selfMetrics,
		},
		storeMetricsByScope(catalog, storeMetrics),
	)
}

func buildIngestionPipeline(
	cfg config.Config,
	writer eventWriter,
	catalog *scopeCatalog,
	selfMetrics *metrics.Registry,
) *pipeline.Pipeline {
	writer.writeSlots = make(chan struct{}, cfg.Queue.EventWriteSlots())
	return pipeline.New(
		pipeline.Config{
			QueueSize:      cfg.Queue.QueueSize,
			QueueMaxBytes:  cfg.Queue.QueueMaxBytes,
			BatchSize:      cfg.Queue.BatchSize,
			Workers:        cfg.Queue.Workers,
			EnqueueTimeout: cfg.Queue.EnqueueTimeout,
			BatchTimeout:   cfg.Queue.BatchTimeout,
			FlushInterval:  cfg.Queue.FlushInterval,
		},
		storeEventsByScope(catalog, writer.StoreEvents),
		selfMetrics,
	)
}

// buildReplaySubsystem returns nil, and no error, when replay is disabled.
func buildReplaySubsystem(
	ctx context.Context,
	cfg config.Config,
	database *postgres.Database,
	logger *slog.Logger,
) (*replay.Service, error) {
	if !cfg.Replay.Enabled {
		return nil, nil
	}
	policy, err := replay.NewPolicy(cfg.Replay.AllowedHosts, cfg.Replay.AllowPrivate)
	if err != nil {
		return nil, fmt.Errorf("replay policy: %w", err)
	}
	executor, err := replay.NewExecutor(policy, cfg.Replay.Timeout, cfg.Replay.MaxResponseBytes, cfg.Replay.MaxConcurrent)
	if err != nil {
		return nil, fmt.Errorf("replay executor: %w", err)
	}

	// Executions a crashed process left running can never finish; a failed cleanup is retried
	// at the next start and does not block this one.
	cleanupCtx, cancel := context.WithTimeout(ctx, staleReplayCleanupTimeout)
	defer cancel()
	if failedCount, err := database.FailStaleReplayExecutions(cleanupCtx, cfg.Replay.Timeout); err != nil {
		logger.WarnContext(ctx, "stale replay execution cleanup failed", "error", err)
	} else if failedCount > 0 {
		logger.InfoContext(ctx, "marked stale replay executions as failed", "count", failedCount)
	}

	return replay.NewService(database, executor), nil
}

// buildOTLPReceiver configures and returns the OTLP ingestion receiver with token authentication.
func buildOTLPReceiver(
	cfg config.Config,
	pipe *pipeline.Pipeline,
	metricsPipe *pipeline.MetricsPipeline,
	selfMetrics *metrics.Registry,
	tokenSource auth.IngestTokenSource,
	catalog *scopeCatalog,
) *ingestotlp.Receiver {
	secrets := cfg.Auth.IngestVerificationSecrets()
	issuer, audience := cfg.Auth.EffectiveIssuer(), cfg.Auth.EffectiveAudience()
	authenticateOTLP := func(ctx context.Context, raw string) (auth.Principal, error) {
		return auth.AuthenticateIngestTokenWithOptions(ctx, secrets, tokenSource, raw, issuer, audience, time.Now())
	}
	return ingestotlp.NewReceiver(cfg.Ingestion, pipe, metricsPipe, selfMetrics, authenticateOTLP).
		WithScopes(catalog.Resolve).
		WithTrustedProxies(cfg.HTTP.TrustedProxyPrefixes())
}

// readyReporter reports whether a component is ready to accept work.
type readyReporter interface {
	Ready() bool
}

// namedReadyComponent pairs a readiness check target with a human-readable identifier.
type namedReadyComponent struct {
	name     string
	reporter readyReporter
}

// databaseProbe checks that the database answers and its schema is current.
type databaseProbe interface {
	Ready(context.Context) error
}

// buildReadinessCheck reports ready only when every component accepts work and both
// databases answer with a current schema.
func buildReadinessCheck(database databaseProbe, components ...namedReadyComponent) func(context.Context) error {
	return func(ctx context.Context) error {
		for _, part := range components {
			if part.reporter == nil || !part.reporter.Ready() {
				return fmt.Errorf("component %q is not ready", part.name)
			}
		}
		if err := database.Ready(ctx); err != nil {
			return fmt.Errorf("database probe failed: %w", err)
		}
		return nil
	}
}
