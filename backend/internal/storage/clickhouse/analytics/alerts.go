package analytics

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// alertSpanKinds are the spans that count as a request: a served one or a consumed message.
const alertSpanKinds = "span_kind IN (2, 5)"

type requestWindowRow struct {
	Service   string    `ch:"service_name"`
	End       time.Time `ch:"window_end"`
	Requests  int64     `ch:"requests"`
	Errors    int64     `ch:"errors"`
	Quantiles []float32 `ch:"quantiles"`
}

type telemetryMinuteRow struct {
	Service string    `ch:"service_name"`
	Minute  time.Time `ch:"minute"`
}

// RequestWindows summarizes each service's requests in the windows that end at first, first+step,
// up to last, which must be whole minutes. An empty service reads all of them. A window without
// requests has no sample. Closed minutes come from the rollups.
func (store *Analytics) RequestWindows(ctx context.Context, projectID, environmentID, service string, window, step time.Duration, first, last time.Time) ([]alert.Sample, error) {
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return nil, err
	}
	from := first.Add(-window)
	where = client.AddEquals(append(where, alertSpanKinds), parameters, [3]string{"service_name", "service", service})
	parameters["first"], parameters["last"] = client.Time(first), client.Time(last)
	parameters["window_minutes"] = strconv.Itoa(int(window / time.Minute))
	parameters["step_seconds"] = strconv.Itoa(int(step / time.Second))
	parameters["from_ns"], parameters["bucket_ns"] = strconv.FormatInt(from.UnixNano(), 10), strconv.FormatInt(int64(time.Minute), 10)
	spans := client.AddTime(append([]string{}, where...), parameters, "started_at", "from", ">=", from)
	spans = client.AddTime(spans, parameters, "started_at", "to", "<", last)
	statement := fmt.Sprintf(requestWindowsSQL, cleanMinutes(from, last, parameters), strings.Join(spans, " AND "), strings.Join(where, " AND "), client.FinalSettings)
	rows, err := client.QueryRows[requestWindowRow](ctx, store.client, statement, parameters)
	if err != nil {
		return nil, fmt.Errorf("query request windows: %w", err)
	}
	samples := make([]alert.Sample, len(rows))
	for index, row := range rows {
		samples[index] = alert.Sample{Service: row.Service, End: row.End.UTC(), Requests: row.Requests, Errors: row.Errors}
		if len(row.Quantiles) > 0 {
			samples[index].P95Latency = time.Duration(quantileNanos(row.Quantiles[0]))
		}
	}
	return samples, nil
}

// TelemetryMinutes returns the minutes in which each service sent a span or a log, oldest first.
func (store *Analytics) TelemetryMinutes(ctx context.Context, projectID, environmentID string, services []string, from, to time.Time) (map[string][]time.Time, error) {
	scope, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return nil, err
	}
	if len(services) == 0 {
		return map[string][]time.Time{}, nil
	}
	scope = append(scope, client.InStrings("service_name", "service", services, parameters))
	bounded := func(column string) string {
		where := client.AddTime(append([]string{}, scope...), parameters, column, "from", ">=", from)
		return strings.Join(client.AddTime(where, parameters, column, "to", "<", to), " AND ")
	}
	rows, err := client.QueryRows[telemetryMinuteRow](ctx, store.client, fmt.Sprintf(telemetryMinutesSQL, bounded("started_at"), bounded("occurred_at")), parameters)
	if err != nil {
		return nil, fmt.Errorf("query telemetry minutes: %w", err)
	}
	minutes := make(map[string][]time.Time, len(services))
	for _, row := range rows {
		minutes[row.Service] = append(minutes[row.Service], row.Minute.UTC())
	}
	return minutes, nil
}
