package analytics

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// parentLookback is how far before a window a parent span may have started and
// still be matched to a child inside it.
const parentLookback = time.Hour

// dependencyWindow bounds the service dependency list, which takes no window.
const dependencyWindow = 24 * time.Hour

func parentStart(from time.Time) time.Time { return shift(from, -parentLookback) }

// shift moves the bound of a window, leaving an open one open.
func shift(bound time.Time, by time.Duration) time.Time {
	if bound.IsZero() {
		return bound
	}
	return bound.Add(by)
}

type serviceRow struct {
	Name           string  `ch:"name"`
	TraceCount     int64   `ch:"trace_count"`
	RequestCount   int64   `ch:"request_count"`
	ErrorCount     int64   `ch:"error_count"`
	ErrorRate      float64 `ch:"error_rate"`
	AverageLatency int64   `ch:"average_latency"`
}

type dependencyRow struct {
	ServiceName string `ch:"service_name"`
	CallCount   int64  `ch:"call_count"`
}

func (store *Analytics) ListServices(ctx context.Context, projectID, environmentID string, from, to time.Time) ([]query.ServiceSummary, error) {
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return nil, err
	}
	where = client.AddTime(where, parameters, "started_at", "from", ">=", from)
	where = client.AddTime(where, parameters, "started_at", "to", "<=", to)
	rows, err := client.QueryRows[serviceRow](ctx, store.client, fmt.Sprintf(listServicesSQL, strings.Join(where, " AND "), client.FinalSettings), parameters)
	if err != nil {
		return nil, err
	}
	services := make([]query.ServiceSummary, 0, len(rows))
	for _, row := range rows {
		services = append(services, query.ServiceSummary(row))
	}
	return services, nil
}

// ListServiceDependencies counts calls from a service to other services over the last day.
func (store *Analytics) ListServiceDependencies(ctx context.Context, projectID, environmentID, serviceName string, since time.Time) ([]query.ServiceDependency, error) {
	_, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	from := now.Add(-dependencyWindow)
	parameters["service"], parameters["to"] = serviceName, client.Time(now)
	parameters["from"] = client.Time(client.MaxTime(from, since))
	parameters["parent_from"] = client.Time(client.MaxTime(parentStart(from), since))
	rows, err := client.QueryRows[dependencyRow](ctx, store.client, fmt.Sprintf(listServiceDependenciesSQL, client.FinalSettings), parameters)
	if err != nil {
		return nil, err
	}
	dependencies := make([]query.ServiceDependency, 0, len(rows))
	for _, row := range rows {
		dependencies = append(dependencies, query.ServiceDependency(row))
	}
	return dependencies, nil
}
