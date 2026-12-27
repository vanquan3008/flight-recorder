package alerting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/alert"
)

var now = time.Date(2026, 12, 24, 10, 0, 30, 0, time.UTC)
var end = now.Truncate(time.Minute)

type saved struct {
	rule, service string
	step          alert.Step
	quiet         bool
}

type fakeStore struct {
	rules   []alert.Rule
	saves   []saved
	marked  []alert.Rule
	saveErr map[string]error
}

func (store *fakeStore) EnabledAlertRules(context.Context, string, string) ([]alert.Rule, error) {
	return store.rules, nil
}
func (store *fakeStore) SaveAlertStep(_ context.Context, _ Scope, rule alert.Rule, _ *alert.State, step alert.Step, sample alert.Sample, quiet bool) error {
	store.saves = append(store.saves, saved{rule.Name, sample.Service, step, quiet})
	return store.saveErr[sample.Service]
}
func (store *fakeStore) MarkAlertRulesEvaluated(_ context.Context, _ string, rules []alert.Rule, _ time.Time) error {
	store.marked = rules
	return nil
}

type windowRead struct {
	service      string
	window, step time.Duration
	first, last  time.Time
}

type fakeTelemetry struct {
	samples map[time.Duration][]alert.Sample
	minutes map[string][]time.Time
	reads   []windowRead
	silent  [][]string
	from    time.Time
	err     map[time.Duration]error
}

func (telemetry *fakeTelemetry) RequestWindows(_ context.Context, _, _, service string, window, step time.Duration, first, last time.Time) ([]alert.Sample, error) {
	telemetry.reads = append(telemetry.reads, windowRead{service, window, step, first, last})
	return telemetry.samples[window], telemetry.err[window]
}
func (telemetry *fakeTelemetry) TelemetryMinutes(_ context.Context, _, _ string, services []string, from, _ time.Time) (map[string][]time.Time, error) {
	telemetry.silent, telemetry.from = append(telemetry.silent, services), from
	return telemetry.minutes, nil
}

func rule(name, service, metric string, threshold float64, window int) alert.Rule {
	return alert.Rule{ID: name, Definition: alert.Definition{Name: name, Service: service, Metric: metric, Threshold: threshold, WindowMinutes: window, MinRequests: 1}}
}

func sample(service string, errorCount int64) alert.Sample {
	return alert.Sample{Service: service, End: end, Requests: 100, Errors: errorCount, P95Latency: time.Second}
}

func TestRunReadsEachWindowOnce(t *testing.T) {
	telemetry := &fakeTelemetry{samples: map[time.Duration][]alert.Sample{
		5 * time.Minute:  {sample("checkout", 9), sample("search", 1)},
		15 * time.Minute: {sample("search", 1)},
	}}
	store := &fakeStore{rules: []alert.Rule{
		rule("errors", "", alert.MetricErrorRate, 5, 5), rule("slow", "search", alert.MetricLatency, 500, 5), rule("slow search", "search", alert.MetricLatency, 2000, 15),
	}}
	breaches, err := NewEvaluator(telemetry, store).Run(context.Background(), Scope{}, now)
	if err != nil || breaches != 2 || len(store.marked) != 3 {
		t.Fatalf("breaches=%d marked=%d err=%v", breaches, len(store.marked), err)
	}
	if len(telemetry.reads) != 2 || telemetry.reads[0].service != "" || telemetry.reads[1].service != "search" || !telemetry.reads[0].first.Equal(end) || !telemetry.reads[0].last.Equal(end) {
		t.Fatalf("reads = %+v", telemetry.reads)
	}
	if len(store.saves) != 2 || store.saves[0].service != "checkout" || store.saves[1].rule != "slow" || store.saves[1].service != "search" {
		t.Fatalf("saves = %+v", store.saves)
	}
}

func TestRunKeepsAnAlertWhoseServiceWentQuiet(t *testing.T) {
	firing := rule("errors", "", alert.MetricErrorRate, 5, 5)
	firing.Alerts = []alert.State{{Service: "checkout", Status: alert.StatusFiring, Since: end.Add(-time.Hour), EvaluatedAt: end.Add(-time.Minute), IncidentID: "incident"}}
	store := &fakeStore{rules: []alert.Rule{firing}}
	breaches, err := NewEvaluator(&fakeTelemetry{}, store).Run(context.Background(), Scope{}, now)
	if err != nil || breaches != 0 || len(store.saves) != 1 || store.saves[0].step.State == nil || store.saves[0].step.State.IncidentID != "incident" {
		t.Fatalf("breaches=%d saves=%+v err=%v", breaches, store.saves, err)
	}
}

func TestRunEvaluatesAMinuteOnce(t *testing.T) {
	done := rule("errors", "", alert.MetricErrorRate, 5, 5)
	done.Alerts = []alert.State{{Service: "checkout", Status: alert.StatusFiring, EvaluatedAt: end}}
	store := &fakeStore{rules: []alert.Rule{done}}
	telemetry := &fakeTelemetry{samples: map[time.Duration][]alert.Sample{5 * time.Minute: {sample("checkout", 9)}}}
	if _, err := NewEvaluator(telemetry, store).Run(context.Background(), Scope{}, now); err != nil || len(store.saves) != 0 {
		t.Fatalf("saves=%+v err=%v", store.saves, err)
	}
}

func TestRunGoesOnAfterAFailure(t *testing.T) {
	unavailable, conflict := errors.New("clickhouse unavailable"), errors.New("conflict")
	telemetry := &fakeTelemetry{
		samples: map[time.Duration][]alert.Sample{5 * time.Minute: {sample("a", 9), sample("b", 9)}},
		err:     map[time.Duration]error{time.Hour: unavailable},
	}
	store := &fakeStore{saveErr: map[string]error{"a": conflict}, rules: []alert.Rule{
		rule("hourly", "", alert.MetricErrorRate, 5, 60), rule("errors", "", alert.MetricErrorRate, 5, 5), rule("only b", "b", alert.MetricErrorRate, 5, 5),
	}}
	breaches, err := NewEvaluator(telemetry, store).Run(context.Background(), Scope{}, now)
	if !errors.Is(err, unavailable) || !errors.Is(err, conflict) || breaches != 3 || len(store.saves) != 3 {
		t.Fatalf("breaches=%d saves=%d err=%v", breaches, len(store.saves), err)
	}
	if len(store.marked) != 1 || store.marked[0].Name != "only b" {
		t.Fatalf("only a rule that was fully evaluated may be marked: %+v", store.marked)
	}
}

func TestRunPassesTheSnooze(t *testing.T) {
	quiet, awake := rule("quiet", "", alert.MetricErrorRate, 5, 5), rule("awake", "", alert.MetricErrorRate, 5, 5)
	later, earlier := end.Add(time.Hour), end
	quiet.SnoozedUntil, awake.SnoozedUntil = &later, &earlier
	store := &fakeStore{rules: []alert.Rule{quiet, awake}}
	telemetry := &fakeTelemetry{samples: map[time.Duration][]alert.Sample{5 * time.Minute: {sample("a", 9)}}}
	if _, err := NewEvaluator(telemetry, store).Run(context.Background(), Scope{}, now); err != nil || !store.saves[0].quiet || store.saves[1].quiet {
		t.Fatalf("saves=%+v err=%v", store.saves, err)
	}
}

func TestRunDetectsSilence(t *testing.T) {
	telemetry := &fakeTelemetry{minutes: map[string][]time.Time{
		"talking": {end.Add(-20 * time.Minute), end.Add(-10 * time.Minute)}, "silent": {end.Add(-11 * time.Minute)},
	}}
	store := &fakeStore{rules: []alert.Rule{
		rule("talking", "talking", alert.MetricNoData, 0, 10), rule("silent", "silent", alert.MetricNoData, 0, 10), rule("never", "never", alert.MetricNoData, 0, 30),
	}}
	if _, err := NewEvaluator(telemetry, store).Run(context.Background(), Scope{}, now); err != nil {
		t.Fatal(err)
	}
	if len(telemetry.silent) != 1 || len(telemetry.silent[0]) != 3 || !telemetry.from.Equal(end.Add(-30*time.Minute)) {
		t.Fatalf("reads = %+v from %v", telemetry.silent, telemetry.from)
	}
	if len(store.saves) != 2 || store.saves[0].service != "silent" || store.saves[1].service != "never" {
		t.Fatalf("saves = %+v", store.saves)
	}
}

type cutoff time.Time

func (at cutoff) Cutoff(context.Context, string) (time.Time, error) { return time.Time(at), nil }

func TestPreviewUsesTheLastDayWithinRetention(t *testing.T) {
	clock := func() time.Time { return now }
	telemetry := &fakeTelemetry{}
	definition := rule("", "checkout", alert.MetricLatency, 500, 60).Definition
	preview, err := NewPreviewer(telemetry, cutoff{}, clock).PreviewAlertRule(context.Background(), "p", "e", definition)
	if err != nil {
		t.Fatal(err)
	}
	if read := telemetry.reads[0]; read.step != 4*time.Minute || !read.first.Equal(end.Add(-24*time.Hour)) || !read.last.Equal(end) {
		t.Fatalf("read = %+v", read)
	}
	if preview.Services != 1 || preview.Details[0].Service != "checkout" || preview.Details[0].Judged != 0 || preview.Details[0].Skipped != 361 {
		t.Fatalf("a service without requests must still be listed: %+v", preview)
	}

	kept := cutoff(end.Add(-2 * time.Hour))
	if _, err := NewPreviewer(telemetry, kept, clock).PreviewAlertRule(context.Background(), "p", "e", definition); err != nil {
		t.Fatal(err)
	}
	if first := telemetry.reads[1].first; !first.Equal(end.Add(-59 * time.Minute)) {
		t.Fatalf("the first window must start after the cutoff: %v", first)
	}
	definition.Threshold = -1
	if _, err := NewPreviewer(telemetry, kept, clock).PreviewAlertRule(context.Background(), "p", "e", definition); !errors.Is(err, alert.ErrInvalidRule) {
		t.Fatalf("err = %v", err)
	}
}

func TestPreviewFindsSilence(t *testing.T) {
	minutes := []time.Time{}
	for at := end.Add(-25 * time.Hour); at.Before(end); at = at.Add(time.Minute) {
		if at.Before(end.Add(-3*time.Hour)) || !at.Before(end.Add(-2*time.Hour)) {
			minutes = append(minutes, at)
		}
	}
	telemetry := &fakeTelemetry{minutes: map[string][]time.Time{"checkout": minutes}}
	preview, err := NewPreviewer(telemetry, cutoff{}, func() time.Time { return now }).
		PreviewAlertRule(context.Background(), "p", "e", rule("quiet", "checkout", alert.MetricNoData, 0, 10).Definition)
	if err != nil || preview.Firings != 1 {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if firing := preview.Details[0].Firings[0]; !firing.From.Equal(end.Add(-170*time.Minute)) || firing.To == nil || !firing.To.Equal(end.Add(-114*time.Minute)) {
		t.Fatalf("firing = %+v", firing)
	}
}
