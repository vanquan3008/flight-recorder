package alert

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

func errorRule(forMinutes int) Definition {
	return Definition{Name: "Errors", Metric: MetricErrorRate, Threshold: 5, WindowMinutes: 5, ForMinutes: forMinutes, MinRequests: 20, Severity: SeverityError}
}

// at is one minute's sample: errors of 100 requests, or too few requests when errors is negative.
func at(minute, errorCount int) Sample {
	sample := Sample{Service: "checkout", End: start.Add(time.Duration(minute) * time.Minute), Requests: 100, Errors: int64(errorCount)}
	if errorCount < 0 {
		sample.Requests, sample.Errors = 3, 3
	}
	return sample
}

// run advances one state through samples and spells each outcome as one letter: "." within limits,
// "p" pending, "F" firing and breached, "f" firing while clear or unknown, "R" recovered.
func run(definition Definition, samples ...Sample) string {
	var state *State
	var trail strings.Builder
	for _, sample := range samples {
		step := definition.Advance(state, sample)
		state = step.State
		switch {
		case step.Recovered:
			trail.WriteByte('R')
		case state == nil:
			trail.WriteByte('.')
		case state.Status == StatusPending:
			trail.WriteByte('p')
		case step.Breached:
			trail.WriteByte('F')
		default:
			trail.WriteByte('f')
		}
	}
	return trail.String()
}

func minutes(errorCounts ...int) []Sample {
	samples := make([]Sample, len(errorCounts))
	for minute, count := range errorCounts {
		samples[minute] = at(minute, count)
	}
	return samples
}

func TestAdvance(t *testing.T) {
	for name, tc := range map[string]struct {
		rule    Definition
		samples []Sample
		want    string
	}{
		"fires at once without a wait":            {errorRule(0), minutes(4, 6), ".F"},
		"the threshold itself is within limits":   {errorRule(0), minutes(5), "."},
		"waits for the condition to hold":         {errorRule(2), minutes(6, 6, 6), "ppF"},
		"a clear minute restarts the wait":        {errorRule(2), minutes(6, 6, 0, 6, 6, 6), "pp.ppF"},
		"missing data restarts the wait":          {errorRule(2), minutes(6, 6, -1, 6), "pp.p"},
		"too few requests never fire":             {errorRule(0), minutes(-1, -1), ".."},
		"recovers after five clear minutes":       {errorRule(0), minutes(6, 0, 0, 0, 0, 0, 0, 0), "FfffffR."},
		"a new breach cancels the recovery":       {errorRule(0), minutes(6, 0, 0, 0, 0, 6, 0, 0), "FffffFff"},
		"missing data does not end an alert":      {errorRule(0), minutes(6, -1, -1, -1, -1, -1, -1, -1), "Ffffffff"},
		"missing data restarts the recovery":      {errorRule(0), minutes(6, 0, 0, 0, -1, 0, 0, 0), "Ffffffff"},
		"a pause in evaluation restarts the wait": {errorRule(2), []Sample{at(0, 6), at(30, 6), at(31, 6), at(32, 6)}, "pppF"},
		"a pause restarts the recovery":           {errorRule(0), []Sample{at(0, 6), at(1, 0), at(30, 0), at(34, 0), at(35, 0)}, "FfffR"},
	} {
		if got := run(tc.rule, tc.samples...); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestLatencyAndNoData(t *testing.T) {
	latency := Definition{Metric: MetricLatency, Threshold: 500, MinRequests: 1}
	if value, known := latency.Measure(Sample{Requests: 1, P95Latency: 820 * time.Millisecond}); value != 820 || !known {
		t.Fatalf("latency = %v, %t", value, known)
	}
	silent := Definition{Metric: MetricNoData, Service: "checkout", WindowMinutes: 10}
	if got := run(silent, Sample{End: start, Received: true}, Sample{End: start.Add(time.Minute)}); got != ".F" {
		t.Fatalf("no data: %s", got)
	}
}

func TestStateKeepsWhenItFired(t *testing.T) {
	rule := errorRule(1)
	step := rule.Advance(nil, at(0, 6))
	step = rule.Advance(step.State, at(1, 7))
	step.State.IncidentID = "incident"
	step = rule.Advance(step.State, at(2, 9))
	if state := step.State; !state.Since.Equal(start.Add(time.Minute)) || state.Value != 9 || state.IncidentID != "incident" || !state.EvaluatedAt.Equal(start.Add(2*time.Minute)) {
		t.Fatalf("state = %+v", state)
	}
}

func TestValidate(t *testing.T) {
	valid := errorRule(0)
	if err := valid.Normalize().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Definition){
		"empty name":            func(d *Definition) { d.Name = "  " },
		"long name":             func(d *Definition) { d.Name = strings.Repeat("é", 101) },
		"NUL in service":        func(d *Definition) { d.Service = "a\x00" },
		"unlisted window":       func(d *Definition) { d.WindowMinutes = 7 },
		"unknown metric":        func(d *Definition) { d.Metric = "cpu" },
		"error rate over 100":   func(d *Definition) { d.Threshold = 100 },
		"zero latency":          func(d *Definition) { d.Metric, d.Threshold = MetricLatency, 0 },
		"long wait":             func(d *Definition) { d.ForMinutes = 61 },
		"unknown severity":      func(d *Definition) { d.Severity = "INFO" },
		"no data for everyone":  func(d *Definition) { d.Metric = MetricNoData },
		"no data in one minute": func(d *Definition) { d.Metric, d.Service, d.WindowMinutes = MetricNoData, "a", 1 },
	} {
		definition := valid
		change(&definition)
		if err := definition.Normalize().Validate(); !errors.Is(err, ErrInvalidRule) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSameConditionIgnoresNameAndSeverity(t *testing.T) {
	rule, renamed, stricter := errorRule(0), errorRule(0), errorRule(0)
	renamed.Name, renamed.Severity = "Other", SeverityCritical
	stricter.Threshold = 1
	if !rule.SameCondition(renamed) || rule.SameCondition(stricter) {
		t.Fatal("a rename must keep the condition and a new threshold must change it")
	}
}

func TestDescribe(t *testing.T) {
	latency := Definition{Metric: MetricLatency, Threshold: 500, WindowMinutes: 1}
	for want, got := range map[string]string{
		"Error rate 7.23% over 5 minutes, above 5%":          errorRule(0).Describe(7.2349),
		"p95 latency 1200000 ms over 1 minute, above 500 ms": latency.Describe(1_200_000),
		"No spans or logs received for 10 minutes":           Definition{Metric: MetricNoData, WindowMinutes: 10}.Describe(1),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

func TestReplayReportsFiringPeriods(t *testing.T) {
	data := map[string][]Sample{
		"quiet": minutes(0, 0, 0), "sparse": minutes(-1, -1),
		"checkout": minutes(0, 6, 9, 0, 0, 0, 0, 0, 0, 0, 7),
	}
	preview := errorRule(0).Replay(start, start.Add(10*time.Minute), []string{"checkout", "quiet", "sparse"}, func(service string) []Sample { return data[service] })
	if preview.Services != 3 || preview.Firings != 2 || preview.Details[0].Service != "checkout" {
		t.Fatalf("preview = %+v", preview)
	}
	checkout := preview.Details[0]
	first, second := checkout.Firings[0], checkout.Firings[1]
	if !first.From.Equal(start.Add(time.Minute)) || first.To == nil || !first.To.Equal(start.Add(8*time.Minute)) || first.Peak != 9 || second.To != nil {
		t.Fatalf("firings = %+v", checkout.Firings)
	}
	if len(checkout.Series) != 3 || *checkout.Series[0].Value != 9 || *checkout.Series[2].Value != 7 || checkout.Judged != 11 {
		t.Fatalf("series = %+v", checkout.Series)
	}
	for _, detail := range preview.Details {
		if detail.Service == "sparse" && (detail.Skipped != 2 || detail.Series[0].Value != nil) {
			t.Fatalf("sparse = %+v", detail)
		}
	}
}
