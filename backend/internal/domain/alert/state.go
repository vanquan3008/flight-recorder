package alert

import "time"

// Statuses of an alert. A service within its limits has no state.
const (
	StatusPending = "pending" // the condition holds, but not yet for long enough
	StatusFiring  = "firing"
)

const (
	// RecoverAfter is how long a firing alert must stay within its limits before it recovers, so a
	// value that hovers around the threshold does not notify again and again.
	RecoverAfter = 5 * time.Minute
	// maxGap is the longest pause between two evaluations that still counts as continuous. After a
	// longer one nothing is known about the time between, so a running wait starts over.
	maxGap = 5 * time.Minute
)

// Sample is what one service sent in the window that ends at End.
type Sample struct {
	Service    string
	End        time.Time
	Requests   int64
	Errors     int64
	P95Latency time.Duration
	// Received reports any span or log in the window. Only no_data reads it.
	Received bool
}

// State is one service's running alert.
type State struct {
	Service string `json:"service"`
	Status  string `json:"status"`
	// Since is when the condition began for a pending alert and when a firing one fired.
	Since time.Time `json:"since"`
	// ClearSince is when a firing alert came back within its limits, if it has.
	ClearSince  *time.Time `json:"clear_since,omitempty"`
	Value       float64    `json:"value"`
	EvaluatedAt time.Time  `json:"evaluated_at"`
	IncidentID  string     `json:"incident_id,omitempty"`
}

type verdict int

const (
	unknown verdict = iota // too few requests to judge
	within
	breached
)

// Measure returns the sample's value in the threshold's unit. known is false when the window holds
// too few requests to judge.
func (definition Definition) Measure(sample Sample) (value float64, known bool) {
	switch definition.Metric {
	case MetricNoData:
		if sample.Received {
			return 0, true
		}
		return 1, true
	case MetricErrorRate, MetricLatency:
		if sample.Requests == 0 || sample.Requests < int64(definition.MinRequests) {
			return 0, false
		}
		if definition.Metric == MetricErrorRate {
			return 100 * float64(sample.Errors) / float64(sample.Requests), true
		}
		return float64(sample.P95Latency) / float64(time.Millisecond), true
	}
	return 0, false
}

func (definition Definition) judge(sample Sample) (float64, verdict) {
	value, known := definition.Measure(sample)
	switch {
	case !known:
		return value, unknown
	case definition.Metric == MetricNoData && value > 0, definition.Metric != MetricNoData && value > definition.Threshold:
		return value, breached
	}
	return value, within
}

// Step is the outcome of one evaluation of one service.
type Step struct {
	// State is the alert after the evaluation, or nil when the service is within its limits.
	State *State
	// Breached reports that the alert fires and its condition holds right now.
	Breached bool
	// Recovered reports that a firing alert just ended.
	Recovered bool
}

// Advance evaluates one service. Missing data never ends a firing alert: a service that stopped
// receiving requests has not proved that it works again.
func (definition Definition) Advance(previous *State, sample Sample) Step {
	value, outcome := definition.judge(sample)
	if previous == nil {
		if outcome != breached {
			return Step{}
		}
		return definition.wait(State{Service: sample.Service, Since: sample.End}, value, sample.End)
	}

	next := *previous
	resumed := sample.End.Sub(previous.EvaluatedAt) > maxGap
	next.EvaluatedAt = sample.End
	if previous.Status != StatusFiring {
		if outcome != breached {
			return Step{}
		}
		if resumed {
			next.Since = sample.End
		}
		return definition.wait(next, value, sample.End)
	}

	switch outcome {
	case breached:
		next.Value, next.ClearSince = value, nil
		return Step{State: &next, Breached: true}
	case unknown:
		next.ClearSince = nil
		return Step{State: &next}
	}
	next.Value = value
	if next.ClearSince == nil || resumed {
		cleared := sample.End
		next.ClearSince = &cleared
	}
	if sample.End.Sub(*next.ClearSince) >= RecoverAfter {
		return Step{Recovered: true}
	}
	return Step{State: &next}
}

// wait keeps a breached alert pending until its condition has held for long enough, then fires it.
func (definition Definition) wait(state State, value float64, end time.Time) Step {
	state.Value, state.EvaluatedAt, state.Status = value, end, StatusPending
	if end.Sub(state.Since) < time.Duration(definition.ForMinutes)*time.Minute {
		return Step{State: &state}
	}
	state.Status, state.Since = StatusFiring, end
	return Step{State: &state, Breached: true}
}
