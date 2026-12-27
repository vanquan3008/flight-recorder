// Package alerting evaluates alert rules every minute and previews a rule on past telemetry. Both
// read the same samples and apply the same rules, so a preview shows what would have fired.
package alerting

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/alert"
)

// Scope is the project environment whose rules run.
type Scope struct {
	ProjectID     string
	EnvironmentID string
}

// Telemetry reads what services sent.
type Telemetry interface {
	// RequestWindows returns a sample per service and window ending at first, first+step, up to last.
	RequestWindows(ctx context.Context, projectID, environmentID, service string, window, step time.Duration, first, last time.Time) ([]alert.Sample, error)
	// TelemetryMinutes returns the minutes in which each service sent anything, oldest first.
	TelemetryMinutes(ctx context.Context, projectID, environmentID string, services []string, from, to time.Time) (map[string][]time.Time, error)
}

// Store reads the rules to evaluate and keeps the result.
type Store interface {
	EnabledAlertRules(ctx context.Context, projectID, environmentID string) ([]alert.Rule, error)
	SaveAlertStep(ctx context.Context, scope Scope, rule alert.Rule, previous *alert.State, step alert.Step, sample alert.Sample, quiet bool) error
	MarkAlertRulesEvaluated(ctx context.Context, projectID string, rules []alert.Rule, at time.Time) error
}

type Evaluator struct {
	telemetry Telemetry
	store     Store
}

func NewEvaluator(telemetry Telemetry, store Store) *Evaluator {
	return &Evaluator{telemetry: telemetry, store: store}
}

// Run evaluates the scope's rules for the minute ending at now and returns how many services breach
// one. One rule that cannot be read or saved does not stop the others.
func (evaluator *Evaluator) Run(ctx context.Context, scope Scope, now time.Time) (int, error) {
	end := now.UTC().Truncate(time.Minute)
	rules, err := evaluator.store.EnabledAlertRules(ctx, scope.ProjectID, scope.EnvironmentID)
	if err != nil || len(rules) == 0 {
		return 0, err
	}
	reads := &windowReads{telemetry: evaluator.telemetry, scope: scope, end: end, services: map[int]string{}, samples: map[int]readResult{}}
	for _, rule := range rules {
		reads.plan(rule.Definition)
	}

	var (
		breaches  int
		failures  error
		evaluated []alert.Rule
	)
	for _, rule := range rules {
		samples, err := reads.samplesFor(ctx, rule.Definition)
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		count, err := evaluator.evaluate(ctx, scope, rule, samples, end)
		breaches += count
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		evaluated = append(evaluated, rule)
	}
	if len(evaluated) > 0 {
		failures = errors.Join(failures, evaluator.store.MarkAlertRulesEvaluated(ctx, scope.ProjectID, evaluated, end))
	}
	return breaches, failures
}

func (evaluator *Evaluator) evaluate(ctx context.Context, scope Scope, rule alert.Rule, samples map[string]alert.Sample, end time.Time) (int, error) {
	states := make(map[string]*alert.State, len(rule.Alerts))
	for index, state := range rule.Alerts {
		states[state.Service] = &rule.Alerts[index]
	}
	// A service with an alert is evaluated even when it sent nothing.
	services := make([]string, 0, len(samples)+len(states))
	for service := range samples {
		services = append(services, service)
	}
	for service := range states {
		if _, sampled := samples[service]; !sampled {
			services = append(services, service)
		}
	}
	slices.Sort(services)

	var (
		breaches int
		failures error
	)
	for _, service := range services {
		previous := states[service]
		if previous != nil && !end.After(previous.EvaluatedAt) {
			continue // Another replica already evaluated this minute.
		}
		sample, sampled := samples[service]
		if !sampled {
			sample = alert.Sample{Service: service, End: end}
		}
		step := rule.Advance(previous, sample)
		if step.Breached {
			breaches++
		}
		if previous == nil && step.State == nil {
			continue
		}
		failures = errors.Join(failures, evaluator.store.SaveAlertStep(ctx, scope, rule, previous, step, sample, rule.Snoozed(end)))
	}
	return breaches, failures
}

type readResult struct {
	samples map[string]alert.Sample
	err     error
}

// windowReads reads each window length once per pass, however many rules use it.
type windowReads struct {
	telemetry Telemetry
	scope     Scope
	end       time.Time
	// services holds the one service every rule of a window watches, or "" when they differ.
	services map[int]string
	samples  map[int]readResult

	silent     []string // services with a no_data rule
	silentFrom time.Time
	minutes    map[string][]time.Time
	minutesErr error
	read       bool
}

func (reads *windowReads) plan(definition alert.Definition) {
	if definition.Metric == alert.MetricNoData {
		if !slices.Contains(reads.silent, definition.Service) {
			reads.silent = append(reads.silent, definition.Service)
		}
		if from := reads.end.Add(-definition.Window()); reads.silentFrom.IsZero() || from.Before(reads.silentFrom) {
			reads.silentFrom = from
		}
		return
	}
	if service, planned := reads.services[definition.WindowMinutes]; planned && service != definition.Service {
		reads.services[definition.WindowMinutes] = ""
		return
	}
	reads.services[definition.WindowMinutes] = definition.Service
}

// samplesFor returns the current sample of each service the definition watches.
func (reads *windowReads) samplesFor(ctx context.Context, definition alert.Definition) (map[string]alert.Sample, error) {
	if definition.Metric == alert.MetricNoData {
		if !reads.read {
			reads.minutes, reads.minutesErr = reads.telemetry.TelemetryMinutes(ctx, reads.scope.ProjectID, reads.scope.EnvironmentID, reads.silent, reads.silentFrom, reads.end)
			reads.read = true
		}
		if reads.minutesErr != nil {
			return nil, reads.minutesErr
		}
		silence := silenceSamples(definition, reads.minutes[definition.Service], reads.end, reads.end)
		return map[string]alert.Sample{definition.Service: silence[0]}, nil
	}

	result, done := reads.samples[definition.WindowMinutes]
	if !done {
		rows, err := reads.telemetry.RequestWindows(ctx, reads.scope.ProjectID, reads.scope.EnvironmentID,
			reads.services[definition.WindowMinutes], definition.Window(), time.Minute, reads.end, reads.end)
		result = readResult{samples: make(map[string]alert.Sample, len(rows)), err: err}
		for _, row := range rows {
			result.samples[row.Service] = row
		}
		reads.samples[definition.WindowMinutes] = result
	}
	if result.err != nil || definition.Service == "" {
		return result.samples, result.err
	}
	if sample, sampled := result.samples[definition.Service]; sampled {
		return map[string]alert.Sample{definition.Service: sample}, nil
	}
	return nil, nil
}

// silenceSamples turns the minutes with telemetry into one sample per minute from first to last.
func silenceSamples(definition alert.Definition, minutes []time.Time, first, last time.Time) []alert.Sample {
	samples := []alert.Sample{}
	next := 0
	for end := first; !end.After(last); end = end.Add(time.Minute) {
		for next < len(minutes) && minutes[next].Before(end) {
			next++
		}
		received := next > 0 && !minutes[next-1].Before(end.Add(-definition.Window()))
		samples = append(samples, alert.Sample{Service: definition.Service, End: end, Received: received})
	}
	return samples
}
