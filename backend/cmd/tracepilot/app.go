package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/vanquan3008/tracepilot/internal/application/alerting"
	"github.com/vanquan3008/tracepilot/internal/application/intelligence"
	"github.com/vanquan3008/tracepilot/internal/application/live"
	"github.com/vanquan3008/tracepilot/internal/application/notification"
	"github.com/vanquan3008/tracepilot/internal/application/retention"
	"github.com/vanquan3008/tracepilot/internal/application/telemetryquery"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/cache"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	ingestotlp "github.com/vanquan3008/tracepilot/internal/ingest/otlp"
	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi"
)

type app struct {
	cfg        config.Config
	logger     *slog.Logger
	databases  *databaseConnections
	cache      cache.Cache
	events     *pipeline.Pipeline
	points     *pipeline.MetricsPipeline
	components []component
}

func newApp(ctx context.Context, cfg config.Config, logger *slog.Logger) (*app, error) {
	// 1. Initialize metrics and verify both databases are migrated and reachable.
	selfMetrics := metrics.New(version, commit, buildTime)
	databases, err := openDatabases(ctx, cfg, selfMetrics)
	if err != nil {
		return nil, fmt.Errorf("initialize storage: %w", err)
	}

	// 2. Wire collaborators; release opened connections if any wiring step fails.
	server := &app{cfg: cfg, logger: logger, databases: databases}
	if err := server.wire(ctx, selfMetrics); err != nil {
		server.close()
		return nil, err
	}
	return server, nil
}

func (server *app) wire(ctx context.Context, selfMetrics *metrics.Registry) error {
	cfg, logger := server.cfg, server.logger
	database, telemetryStore := server.databases.postgres, server.databases.clickhouse

	// 1. Export PostgreSQL and ClickHouse pool saturation gauges.
	selfMetrics.WatchPool(database.PoolSnapshot)
	selfMetrics.WatchClickHousePool(telemetryStore.PoolStats)
	selfMetrics.WatchBackups(database.BackupHeartbeats)

	// 2. Initialize optional request replay and shared cache before token/scope consumers.
	replayService, err := buildReplaySubsystem(ctx, cfg, database, logger)
	if err != nil {
		return fmt.Errorf("initialize replay: %w", err)
	}
	if server.cache, err = cache.New(cfg.Cache, logger); err != nil {
		return fmt.Errorf("initialize cache: %w", err)
	}

	// 3. Read path: enforce per-project retention cutoffs across every telemetry query.
	policies := retention.NewPolicyService(database, cfg.Storage.Retention.MaxAge,
		cfg.Cache.EffectiveScopeTTL(), cfg.Cache.EffectiveScopeLimit(), time.Now)
	queries := telemetryquery.New(telemetryStore, telemetryStore, telemetryStore, telemetryStore, database, policies)

	// 4. Write path: resolve OTLP scopes, buffer through bounded pipelines, and stream persisted events over SSE.
	scopes := newScopeCatalog(cfg.Ingestion, database).
		withCache(cfg.Cache.EffectiveScopeTTL(), cfg.Cache.EffectiveScopeLimit())
	server.events = buildIngestionPipeline(cfg, eventWriter{telemetry: telemetryStore, incidents: database}, scopes, selfMetrics)
	server.points = buildMetricsPipeline(cfg, func(ctx context.Context, scope config.IngestionConfig, points []telemetry.MetricDataPoint) error {
		return telemetryStore.StoreMetrics(ctx, scope.ProjectID, scope.EnvironmentID, points)
	}, scopes, selfMetrics)
	tokens := auth.NewCachedTokenSource(database, cfg.Cache.EffectiveTokenTTL(), cfg.Cache.EffectiveTokenLimit()).
		WithByteCache(server.cache).
		WithObserver(selfMetrics).
		WithUsage(database)
	otlpServer := ingestotlp.NewServer(cfg, buildOTLPReceiver(cfg, server.events, server.points, selfMetrics, tokens, scopes))
	streamHub := live.NewHub(selfMetrics.ObserveLiveDropped)
	server.events.SetOnPersist(streamHub.BroadcastEvents)

	// 5. Notifications: start the outbox worker only when webhook delivery is enabled.
	var webhooks *notification.Service
	if cfg.Notifications.Enabled {
		webhooks = notification.NewService(database, logger, notification.Config{
			PollInterval: cfg.Notifications.PollInterval, Workers: cfg.Notifications.Workers,
			Timeout: cfg.Notifications.RequestTimeout, Observer: selfMetrics,
		})
	}

	// 6. Assemble HTTP API backends and readiness dependencies; keep disabled optional services as nil interfaces.
	dependencies := httpapi.Dependencies{
		Logger:  logger,
		Metrics: selfMetrics,
		Readiness: buildReadinessCheck(server.databases.lifecycle,
			namedReadyComponent{name: "event pipeline", reporter: server.events},
			namedReadyComponent{name: "metrics pipeline", reporter: server.points},
			namedReadyComponent{name: "OTLP listener", reporter: otlpServer},
		),
		Backends: httpapi.Backends{
			Access: database, Session: database, Users: database, Audit: database, Projects: database,
			ProjectRetention: policies, Members: database, IngestTokens: database,
			Traces: queries, Logs: queries, Services: queries, Insights: queries, Performance: queries,
			Incidents: database, IncidentTimeline: queries, IncidentAnalysis: queries, Webhooks: database,
			Issues: database, IssueEvents: queries,
			Exports: database,
			Alerts:  database, AlertPreview: alerting.NewPreviewer(telemetryStore, policies, time.Now),
		},
		TokenInvalidator: tokens,
		ScopeInvalidator: scopes,
		StreamHub:        streamHub,
	}
	// Optional services are set only when present: a typed nil would mount their routes.
	if replayService != nil {
		dependencies.Replay = replayService
	}
	if webhooks != nil {
		dependencies.WebhookTester = webhooks
	}
	if counter, shared := server.cache.(cache.Counter); shared {
		dependencies.RateCounter = counter
	}

	// 7. Register critical network listeners and resilient background workers for supervision.
	detect := buildObservabilityDetectionFunc(scopes, telemetryStore, database, selfMetrics, time.Now)
	expiry, retentionSettings := retention.NewTelemetryMaintenance(database, telemetryStore), cfg.Storage.Retention
	server.components = []component{
		{"management-server", true, httpapi.New(cfg, dependencies).Run},
		{"otlp-server", true, otlpServer.Run},
		{"intelligence", false, func(ctx context.Context) error {
			return intelligence.Run(ctx, logger, func(ctx context.Context) (int, error) {
				return database.WithDetectionLease(ctx, detect)
			}, intelligence.DefaultInterval)
		}},
		{"retention", false, func(ctx context.Context) error {
			return retention.Run(ctx, logger, database, expiry, selfMetrics, retentionPolicy(retentionSettings),
				retentionSettings.CheckInterval, retentionSettings.BatchSize, time.Now)
		}},
	}
	if webhooks != nil {
		server.components = append(server.components, component{"webhook-notification", false, webhooks.Run})
	}
	return nil
}

func retentionPolicy(settings config.RetentionConfig) retention.Policy {
	return retention.Policy{
		Telemetry: settings.MaxAge, Incidents: settings.IncidentMaxAge,
		Audit: settings.AuditMaxAge, Deliveries: settings.DeliveryMaxAge,
	}
}

// run starts the pipelines and supervises the components until ctx ends or a critical component
// fails, then drains the pipelines within the shutdown timeout. It returns the exit code.
func (server *app) run(ctx context.Context) int {
	logger, cfg := server.logger, server.cfg

	// 1. Start ingestion worker pools before opening HTTP and OTLP listeners.
	server.events.Start()
	server.points.Start()
	logStartup(logger, cfg)

	// 2. Supervise servers and background workers until shutdown or a critical failure.
	serveError := superviseComponents(ctx, logger, server.components)

	// 3. Treat context cancellation after an OS signal as a normal shutdown.
	if ctx.Err() != nil {
		logger.Info("shutdown signal received")
		// Components stop with context.Canceled on a signal; that is not a failure.
		if errors.Is(serveError, context.Canceled) {
			serveError = nil
		}
	} else if serveError != nil {
		logger.Error("runtime component failed", "error", serveError)
	}

	// 4. Drain buffered batches only after listeners have stopped accepting new traffic.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.App.ShutdownTimeout)
	defer cancel()
	logger.Info("draining processing pipelines", "timeout", cfg.App.ShutdownTimeout)
	if err := errors.Join(serveError, drainPipelines(shutdownCtx, logger, server.events, server.points)); err != nil {
		logger.Error("server stopped with errors", "error", err)
		return 1
	}
	logger.Info("server stopped")
	return 0
}

// close releases the cache and both stores; the pipelines must have drained first.
func (server *app) close() {
	if server.cache != nil {
		_ = server.cache.Close() // A cache that fails to close changes nothing for a stopping process.
	}
	if server.databases != nil && server.databases.lifecycle != nil {
		server.databases.lifecycle.Close()
	}
}

// logStartup reports what the server listens on and warns about a plaintext deployment.
func logStartup(logger *slog.Logger, cfg config.Config) {
	logger.Info("TracePilot started",
		"version", version,
		"http_address", cfg.HTTP.Address,
		"otlp_grpc_address", cfg.Ingestion.GRPCAddress,
		"otlp_http_address", cfg.Ingestion.HTTPAddress,
		"replay_enabled", cfg.Replay.Enabled,
	)
	if cfg.App.TLS.CertificateFile == "" {
		logger.Warn("OTLP listeners are plaintext; use TLS or terminate TLS before TracePilot")
	}
}
