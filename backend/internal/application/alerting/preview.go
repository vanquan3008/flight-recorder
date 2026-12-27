package alerting

import (
	"context"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/alert"
)

const (
	// previewPeriod is how far back a preview looks.
	previewPeriod = 24 * time.Hour
	// maxWindowsPerMinute bounds how many windows each minute is merged into. A longer window is
	// previewed every few minutes instead of every minute.
	maxWindowsPerMinute = 15
)

// Retention tells how far back a project's telemetry may be read.
type Retention interface {
	Cutoff(ctx context.Context, projectID string) (time.Time, error)
}

type Previewer struct {
	telemetry Telemetry
	retention Retention
	now       func() time.Time
}

func NewPreviewer(telemetry Telemetry, retention Retention, now func() time.Time) *Previewer {
	return &Previewer{telemetry: telemetry, retention: retention, now: now}
}

// PreviewAlertRule replays a definition over the last day, or as much of it as retention keeps.
func (previewer *Previewer) PreviewAlertRule(ctx context.Context, projectID, environmentID string, definition alert.Definition) (alert.Preview, error) {
	definition = definition.Normalize()
	if definition.Name == "" {
		definition.Name = "preview" // A rule can be tried before it is named.
	}
	if err := definition.Validate(); err != nil {
		return alert.Preview{}, err
	}
	cutoff, err := previewer.retention.Cutoff(ctx, projectID)
	if err != nil {
		return alert.Preview{}, err
	}
	last := previewer.now().UTC().Truncate(time.Minute)
	first := last.Add(-previewPeriod)
	if kept := cutoff.UTC().Truncate(time.Minute).Add(time.Minute + definition.Window()); kept.After(first) {
		first = kept
	}
	if first.After(last) {
		first = last
	}

	if definition.Metric == alert.MetricNoData {
		minutes, err := previewer.telemetry.TelemetryMinutes(ctx, projectID, environmentID, []string{definition.Service}, first.Add(-definition.Window()), last)
		if err != nil {
			return alert.Preview{}, err
		}
		samples := silenceSamples(definition, minutes[definition.Service], first, last)
		return definition.Replay(first, last, []string{definition.Service}, func(string) []alert.Sample { return samples }), nil
	}

	step := time.Duration(max(1, definition.WindowMinutes/maxWindowsPerMinute)) * time.Minute
	rows, err := previewer.telemetry.RequestWindows(ctx, projectID, environmentID, definition.Service, definition.Window(), step, first, last)
	if err != nil {
		return alert.Preview{}, err
	}
	services, byService := []string{}, map[string]map[time.Time]alert.Sample{}
	for _, row := range rows {
		if byService[row.Service] == nil {
			byService[row.Service] = map[time.Time]alert.Sample{}
			services = append(services, row.Service)
		}
		byService[row.Service][row.End] = row
	}
	if definition.Service != "" && len(services) == 0 {
		services = append(services, definition.Service)
	}
	// Windows without requests have no row, but they still count as evaluations.
	return definition.Replay(first, last, services, func(service string) []alert.Sample {
		samples := []alert.Sample{}
		for end := first; !end.After(last); end = end.Add(step) {
			sample, sampled := byService[service][end]
			if !sampled {
				sample = alert.Sample{Service: service, End: end}
			}
			samples = append(samples, sample)
		}
		return samples
	}), nil
}
