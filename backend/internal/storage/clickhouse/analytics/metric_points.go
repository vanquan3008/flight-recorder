package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

type metricPointRow struct {
	ID         string            `ch:"id"`
	SeriesID   string            `ch:"series_id"`
	Name       string            `ch:"metric_name"`
	Unit       string            `ch:"metric_unit"`
	Type       string            `ch:"metric_type"`
	Service    string            `ch:"service_name"`
	OccurredAt time.Time         `ch:"occurred_at"`
	Value      *float64          `ch:"value"`
	Count      *int64            `ch:"hist_count"`
	Sum        *float64          `ch:"hist_sum"`
	Attributes map[string]string `ch:"attributes"`
	Exemplars  string            `ch:"exemplars"`
}

func (store *Analytics) ListMetricPoints(ctx context.Context, projectID string, filter analysis.Filter) ([]analysis.MetricPoint, error) {
	if filter.Limit < 1 {
		return []analysis.MetricPoint{}, nil
	}
	where, parameters, err := client.Scope(projectID, filter.EnvironmentID)
	if err != nil {
		return nil, err
	}
	where = client.AddTime(where, parameters, "occurred_at", "from", ">=", filter.From)
	where = client.AddTime(where, parameters, "occurred_at", "to", "<=", filter.To)
	where = client.AddHourRange(where, parameters, "occurred_at", filter.From, filter.To)
	where = client.AddEquals(where, parameters, [3]string{"service_name", "service", filter.Service}, [3]string{"metric_name", "metric", filter.Metric})
	parameters["limit"] = strconv.Itoa(filter.Limit)
	rows, err := client.QueryRows[metricPointRow](ctx, store.client, fmt.Sprintf(listMetricPointsSQL, strings.Join(where, " AND "), client.FinalSettings), parameters)
	if err != nil {
		return nil, err
	}
	points := make([]analysis.MetricPoint, 0, len(rows))
	for _, row := range rows {
		point := analysis.MetricPoint{ID: row.ID, SeriesID: row.SeriesID, Name: row.Name, Unit: row.Unit, Type: row.Type, Service: row.Service,
			OccurredAt: row.OccurredAt, Value: row.Value, Count: row.Count, Sum: row.Sum, Attributes: make(map[string]any, len(row.Attributes))}
		for key, value := range row.Attributes {
			point.Attributes[key] = value
		}
		if err := json.Unmarshal([]byte(row.Exemplars), &point.Exemplars); err != nil {
			return nil, fmt.Errorf("decode metric exemplars: %w", err)
		}
		points = append(points, point)
	}
	return points, nil
}

type signalQualityRow struct {
	Spans        int64 `ch:"spans"`
	OrphanSpans  int64 `ch:"orphan_spans"`
	MetricPoints int64 `ch:"metric_points"`
}

func (store *Analytics) SignalQuality(ctx context.Context, projectID string, filter analysis.Filter) (spans, orphans, points int64, err error) {
	where, parameters, err := client.Scope(projectID, filter.EnvironmentID)
	if err != nil {
		return 0, 0, 0, err
	}
	filter.From = client.MaxTime(filter.From, filter.Since)
	spanWindow := client.AddTime(append([]string{}, where...), parameters, "started_at", "from", ">=", filter.From)
	spanWindow = client.AddTime(spanWindow, parameters, "started_at", "to", "<=", filter.To)
	spanWindow = client.AddEquals(spanWindow, parameters, [3]string{"service_name", "service", filter.Service})
	parents := client.AddTime(append([]string{}, where...), parameters, "started_at", "parent_from", ">=", client.MaxTime(parentStart(filter.From), filter.Since))
	parents = client.AddTime(parents, parameters, "started_at", "to", "<=", filter.To)
	metricWindow := client.AddTime(append([]string{}, where...), parameters, "occurred_at", "from", ">=", filter.From)
	metricWindow = client.AddTime(metricWindow, parameters, "occurred_at", "to", "<=", filter.To)
	metricWindow = client.AddHourRange(metricWindow, parameters, "occurred_at", filter.From, filter.To)
	metricWindow = client.AddEquals(metricWindow, parameters, [3]string{"service_name", "service", filter.Service})
	statement := fmt.Sprintf(signalQualitySQL,
		strings.Join(spanWindow, " AND "), strings.Join(spanWindow, " AND "),
		strings.Join(parents, " AND "), strings.Join(metricWindow, " AND "), client.FinalSettings,
	)
	rows, err := client.QueryRows[signalQualityRow](ctx, store.client, statement, parameters)
	if err != nil || len(rows) == 0 {
		return 0, 0, 0, err
	}
	return rows[0].Spans, rows[0].OrphanSpans, rows[0].MetricPoints, nil
}
