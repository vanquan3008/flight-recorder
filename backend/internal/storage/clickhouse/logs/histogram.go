package logs

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// maxHistogramBars bounds one histogram. A window that starts inside a bar shows one more.
const maxHistogramBars = 60

type histogramRow struct {
	Start    int64 `ch:"start"`
	Total    int64 `ch:"total"`
	Errors   int64 `ch:"errors"`
	Warnings int64 `ch:"warnings"`
}

// LogHistogram counts the logs ListLogs would return over the filter's whole time range, in bars of
// equal width. Bars without logs are included.
func (store *Logs) LogHistogram(ctx context.Context, projectID string, filter query.LogFilter) (query.LogHistogram, error) {
	if filter.From.IsZero() || filter.To.IsZero() {
		return query.LogHistogram{}, errors.New("log histogram requires a time range")
	}
	step := histogramStep(filter.To.Sub(filter.From))
	result := query.LogHistogram{IntervalSeconds: int64(step / time.Second), Buckets: []query.LogBucket{}}
	if filter.From.After(filter.To) { // The whole range is past the project's retention.
		return result, nil
	}
	filter.Before, filter.CursorID = time.Time{}, ""
	where, parameters, err := store.logFilter(projectID, filter)
	if err != nil {
		return query.LogHistogram{}, err
	}
	parameters["step"] = strconv.FormatInt(result.IntervalSeconds, 10)
	rows, err := client.QueryRows[histogramRow](ctx, store.client, fmt.Sprintf(logHistogramSQL, strings.Join(where, " AND ")), parameters)
	if err != nil {
		return query.LogHistogram{}, err
	}
	counted := make(map[int64]histogramRow, len(rows))
	for _, row := range rows {
		counted[row.Start] = row
	}
	first := filter.From.Unix() / result.IntervalSeconds * result.IntervalSeconds
	for start := first; start <= filter.To.Unix(); start += result.IntervalSeconds {
		row := counted[start]
		result.Buckets = append(result.Buckets, query.LogBucket{Start: time.Unix(start, 0).UTC(), Total: row.Total, Errors: row.Errors, Warnings: row.Warnings})
	}
	return result, nil
}

// histogramStep picks the narrowest round bar width that covers the range in maxHistogramBars.
func histogramStep(length time.Duration) time.Duration {
	for _, step := range []time.Duration{
		time.Second, 5 * time.Second, 10 * time.Second, 15 * time.Second, 30 * time.Second,
		time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
		time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour,
	} {
		if length <= step*maxHistogramBars {
			return step
		}
	}
	const day = 24 * time.Hour
	return ((length-1)/(day*maxHistogramBars) + 1) * day
}
