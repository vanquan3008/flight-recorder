package metrics

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

const Columns = `id, series_id, metric_name, metric_unit, metric_type, service_name, service_version,
occurred_at, started_at, flags, value, hist_count, hist_sum, hist_min, hist_max, hist_buckets, temporality,
is_monotonic, attributes, resource_attributes, scope_name, scope_version, scope_attributes, exemplars`

type storedMetricPoint struct {
	ProjectID          string            `ch:"project_id"`
	EnvironmentID      string            `ch:"environment_id"`
	ID                 string            `ch:"id"`
	SeriesID           string            `ch:"series_id"`
	MetricName         string            `ch:"metric_name"`
	MetricUnit         string            `ch:"metric_unit"`
	MetricType         string            `ch:"metric_type"`
	ServiceName        string            `ch:"service_name"`
	ServiceVersion     string            `ch:"service_version"`
	OccurredAt         time.Time         `ch:"occurred_at"`
	StartedAt          *time.Time        `ch:"started_at"`
	Flags              uint32            `ch:"flags"`
	Value              *float64          `ch:"value"`
	HistCount          *int64            `ch:"hist_count"`
	HistSum            *float64          `ch:"hist_sum"`
	HistMin            *float64          `ch:"hist_min"`
	HistMax            *float64          `ch:"hist_max"`
	HistBuckets        string            `ch:"hist_buckets"`
	Temporality        string            `ch:"temporality"`
	IsMonotonic        *bool             `ch:"is_monotonic"`
	Attributes         map[string]string `ch:"attributes"`
	ResourceAttributes map[string]string `ch:"resource_attributes"`
	ScopeName          string            `ch:"scope_name"`
	ScopeVersion       string            `ch:"scope_version"`
	ScopeAttributes    map[string]string `ch:"scope_attributes"`
	Exemplars          string            `ch:"exemplars"`
}

func (store *Metrics) StoreMetrics(ctx context.Context, projectID, environmentID string, points []telemetry.MetricDataPoint) error {
	if err := client.ValidateScope(projectID, environmentID); err != nil {
		return err
	}
	rows := make([]storedMetricPoint, 0, len(points))
	for _, point := range points {
		if point.ProjectID != projectID || point.EnvironmentID != environmentID {
			return fmt.Errorf("ClickHouse metric ingestion scope mismatch: %w", telemetry.ErrInvalidEvent)
		}
		row, err := metricPoint(point)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	return client.Insert(ctx, store.client, "tracepilot_metric_points", rows)
}

func metricPoint(point telemetry.MetricDataPoint) (storedMetricPoint, error) {
	if err := point.Validate(); err != nil {
		return storedMetricPoint{}, err
	}
	seriesID, err := point.SeriesID()
	if err != nil {
		return storedMetricPoint{}, err
	}
	row := storedMetricPoint{
		ProjectID: point.ProjectID, EnvironmentID: point.EnvironmentID, ID: point.ID, SeriesID: seriesID,
		MetricName: point.MetricName, MetricUnit: point.MetricUnit, MetricType: string(point.MetricType),
		ServiceName: point.ServiceName, ServiceVersion: point.ServiceVersion, OccurredAt: point.OccurredAt.UTC(), Flags: point.Flags,
		Value: point.Value, HistCount: point.HistCount, HistSum: point.HistSum,
		HistMin: point.HistMin, HistMax: point.HistMax,
		Temporality: point.Temporality, IsMonotonic: point.IsMonotonic, ScopeName: point.ScopeName, ScopeVersion: point.ScopeVersion,
	}
	if !point.StartedAt.IsZero() {
		started := point.StartedAt.UTC()
		row.StartedAt = &started
	}
	if row.HistBuckets, err = histogramBuckets(point.HistBuckets); err != nil {
		return row, err
	}
	if row.Attributes, err = query.AttributeText(point.Attributes); err != nil {
		return row, err
	}
	if row.ResourceAttributes, err = query.AttributeText(point.ResourceAttributes); err != nil {
		return row, err
	}
	if row.ScopeAttributes, err = query.AttributeText(point.ScopeAttributes); err != nil {
		return row, err
	}
	row.Exemplars, err = client.JSONArray(point.Exemplars)
	return row, err
}

// histogramBuckets keeps the API shape: the +Inf bucket has a null bound.
func histogramBuckets(buckets []telemetry.HistogramBucket) (string, error) {
	if len(buckets) == 0 {
		return "", nil
	}
	type bucket struct {
		Bound *float64 `json:"bound"`
		Count uint64   `json:"count"`
	}
	encoded := make([]bucket, len(buckets))
	for index, item := range buckets {
		if math.IsNaN(item.UpperBound) || math.IsInf(item.UpperBound, -1) {
			return "", fmt.Errorf("histogram bound is invalid: %w", telemetry.ErrInvalidEvent)
		}
		encoded[index].Count = item.Count
		if !math.IsInf(item.UpperBound, 1) {
			bound := item.UpperBound
			encoded[index].Bound = &bound
		}
	}
	return client.JSONText(encoded)
}
