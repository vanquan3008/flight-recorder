package retention

import (
	"context"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"
)

// policyLocks keeps retention changes serialized with the cleanup they govern.
type policyLocks interface {
	WithLongestRetention(context.Context, time.Time, time.Duration, func(time.Time) error) error
	WithProjectRetention(context.Context, string, time.Time, time.Duration, func(time.Time) error) error
}

func (maintenance *TelemetryMaintenance) StorageUsage(ctx context.Context) ([]query.StorageUsage, error) {
	if source, ok := maintenance.telemetry.(interface {
		StorageUsage(context.Context) ([]query.StorageUsage, error)
	}); ok {
		return source.StorageUsage(ctx)
	}
	return nil, nil
}

type telemetryExpirer interface {
	DropPartitionsBefore(context.Context, time.Time) error
	ExpireProjectTelemetry(context.Context, string, time.Time) error
	ReclaimDeletedRows(context.Context) error
}

type TelemetryMaintenance struct {
	policies  policyLocks
	telemetry telemetryExpirer
}

func NewTelemetryMaintenance(policies policyLocks, telemetry telemetryExpirer) *TelemetryMaintenance {
	return &TelemetryMaintenance{policies: policies, telemetry: telemetry}
}

func (maintenance *TelemetryMaintenance) DropExpiredPartitions(ctx context.Context, now time.Time, fallback time.Duration) error {
	return maintenance.policies.WithLongestRetention(ctx, now, fallback, func(before time.Time) error {
		return maintenance.telemetry.DropPartitionsBefore(ctx, before)
	})
}

// ReclaimSpace needs no policy lock: it only drops rows that a sweep already deleted.
func (maintenance *TelemetryMaintenance) ReclaimSpace(ctx context.Context) error {
	return maintenance.telemetry.ReclaimDeletedRows(ctx)
}

func (maintenance *TelemetryMaintenance) PruneProject(ctx context.Context, project string, now time.Time, fallback time.Duration) error {
	return maintenance.policies.WithProjectRetention(ctx, project, now, fallback, func(before time.Time) error {
		return maintenance.telemetry.ExpireProjectTelemetry(ctx, project, before)
	})
}
