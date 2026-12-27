package retention

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
	"github.com/vanquan3008/tracepilot/internal/query"
)

// groupTimeout bounds one group's cleanup so a slow delete cannot starve the others.
const groupTimeout = 30 * time.Second

// metadataMaintenance prunes PostgreSQL history and lists the projects whose telemetry expires.
type metadataMaintenance interface {
	ListRetentionProjects(context.Context) ([]string, error)
	DeleteIncidentsBefore(context.Context, time.Time, int) (int64, error)
	DeleteAuditBefore(context.Context, time.Time, int) (int64, error)
	DeleteDeliveriesBefore(context.Context, time.Time, int) (int64, error)
}

type telemetryMaintenance interface {
	DropExpiredPartitions(context.Context, time.Time, time.Duration) error
	PruneProject(context.Context, string, time.Time, time.Duration) error
	ReclaimSpace(context.Context) error
}

// Policy is how long each group is kept. Telemetry is the default for projects without an override.
type Policy struct {
	Telemetry  time.Duration
	Incidents  time.Duration
	Audit      time.Duration
	Deliveries time.Duration
}

type group struct {
	name   string
	maxAge time.Duration
	delete func(context.Context, time.Time, int) (int64, error)
}

// Run cleans up expired data now and then every interval until ctx ends. A
// failing group is logged and counted but never stops the other groups.
func Run(ctx context.Context, logger *slog.Logger, metadata metadataMaintenance, telemetry telemetryMaintenance, selfMetrics *metrics.Registry, policy Policy, interval time.Duration, batchSize int, now func() time.Time) error {
	prune := func() { pruneAll(ctx, logger, metadata, telemetry, selfMetrics, policy, batchSize, now().UTC()) }

	prune()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			prune()
		}
	}
}

func pruneAll(ctx context.Context, logger *slog.Logger, metadata metadataMaintenance, telemetry telemetryMaintenance, selfMetrics *metrics.Registry, policy Policy, batchSize int, now time.Time) {
	startedAt := time.Now()
	var failed bool
	for _, current := range []group{
		{"incidents", policy.Incidents, metadata.DeleteIncidentsBefore},
		{"audit", policy.Audit, metadata.DeleteAuditBefore},
		{"deliveries", policy.Deliveries, metadata.DeleteDeliveriesBefore},
	} {
		if current.maxAge <= 0 {
			continue
		}
		groupContext, cancel := context.WithTimeout(ctx, groupTimeout)
		deleted, pruneError := DeleteExpired(groupContext, now.Add(-current.maxAge), batchSize, current.delete)
		cancel()
		selfMetrics.ObserveRetentionGroup(current.name, deleted)
		if pruneError != nil {
			failed = true
			logger.ErrorContext(ctx, "retention cleanup failed", "group", current.name, "deleted", deleted, "error", pruneError)
		} else if deleted > 0 {
			logger.InfoContext(ctx, "retention cleanup completed", "group", current.name, "deleted", deleted)
		}
	}
	telemetryError := pruneTelemetry(ctx, logger, metadata, telemetry, now, policy.Telemetry)
	if telemetryError != nil && ctx.Err() == nil {
		logger.ErrorContext(ctx, "telemetry retention sweep incomplete", "error", telemetryError)
	}
	if source, ok := telemetry.(interface {
		StorageUsage(context.Context) ([]query.StorageUsage, error)
	}); ok {
		usageContext, cancel := context.WithTimeout(ctx, groupTimeout)
		usage, err := source.StorageUsage(usageContext)
		cancel()
		if err != nil {
			logger.WarnContext(ctx, "ClickHouse storage metrics failed", "error", err)
		} else {
			selfMetrics.ObserveClickHouseStorage(usage)
		}
	}
	selfMetrics.ObserveRetention(time.Since(startedAt), failed || telemetryError != nil)
}

// pruneTelemetry expires ClickHouse telemetry: whole partitions past every project's policy
// first, then each project's shorter policy, then the disk that deleted rows still hold. ClickHouse removes rows in the background, so the
// sweep reports failures but no row counts.
func pruneTelemetry(ctx context.Context, logger *slog.Logger, metadata metadataMaintenance, telemetry telemetryMaintenance, now time.Time, fallback time.Duration) error {
	work, cancel := context.WithTimeout(ctx, groupTimeout)
	dropError := telemetry.DropExpiredPartitions(work, now, fallback)
	cancel()
	work, cancel = context.WithTimeout(ctx, groupTimeout)
	projects, listError := metadata.ListRetentionProjects(work)
	cancel()
	if listError != nil {
		return errors.Join(dropError, listError)
	}
	var projectFailed bool
	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return err
		}
		work, cancel = context.WithTimeout(ctx, groupTimeout)
		err := telemetry.PruneProject(work, project, now, fallback)
		cancel()
		if err != nil {
			projectFailed = true
			logger.ErrorContext(ctx, "project retention cleanup failed", "project_id", project, "error", err)
		}
	}
	if projectFailed {
		dropError = errors.Join(dropError, errors.New("one or more projects could not be pruned"))
	}
	work, cancel = context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	return errors.Join(dropError, telemetry.ReclaimSpace(work))
}

func DeleteExpired(ctx context.Context, before time.Time, batchSize int, deleteBatch func(context.Context, time.Time, int) (int64, error)) (int64, error) {
	if batchSize <= 0 {
		return 0, errors.New("retention batch size must be positive")
	}
	var deleted int64
	for {
		if ctx.Err() != nil {
			return deleted, ctx.Err()
		}
		batchDeleted, deleteError := deleteBatch(ctx, before, batchSize)
		deleted += batchDeleted
		if deleteError != nil {
			return deleted, deleteError
		}
		if batchDeleted < int64(batchSize) {
			return deleted, nil
		}
	}
}
