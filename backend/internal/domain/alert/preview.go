package alert

import (
	"cmp"
	"slices"
	"time"
)

const (
	// maxPreviewServices bounds the services a preview details; the totals still cover all of them.
	maxPreviewServices = 5
	// previewBucket is the width of one point of a preview's chart.
	previewBucket = 5 * time.Minute
)

// Firing is one period in which a rule would have fired. To is nil while it lasts.
type Firing struct {
	From time.Time  `json:"from"`
	To   *time.Time `json:"to,omitempty"`
	Peak float64    `json:"peak"`
}

// Point is the highest value in one chart bucket, or nil without enough data.
type Point struct {
	At    time.Time `json:"at"`
	Value *float64  `json:"value"`
}

type ServicePreview struct {
	Service string `json:"service"`
	// Judged and Skipped count evaluations with enough data and with too little.
	Judged  int      `json:"judged"`
	Skipped int      `json:"skipped"`
	Peak    float64  `json:"peak"`
	Firings []Firing `json:"firings"`
	Series  []Point  `json:"series"`
}

// Preview is what a rule would have done between From and To.
type Preview struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Services counts every service evaluated, Firings the alerts of all of them.
	Services int              `json:"services"`
	Firings  int              `json:"firings"`
	Details  []ServicePreview `json:"details"`
}

// Replay runs the definition over past samples with the rules live evaluation uses. samples returns
// one service's samples, oldest first, one per step from first to last.
func (definition Definition) Replay(first, last time.Time, services []string, samples func(service string) []Sample) Preview {
	preview := Preview{From: first, To: last, Services: len(services), Details: []ServicePreview{}}
	for _, service := range services {
		detail := definition.replayService(service, first, samples(service))
		preview.Firings += len(detail.Firings)
		preview.Details = append(preview.Details, detail)
	}
	slices.SortStableFunc(preview.Details, func(a, b ServicePreview) int {
		return cmp.Or(cmp.Compare(len(b.Firings), len(a.Firings)), cmp.Compare(b.Peak, a.Peak), cmp.Compare(a.Service, b.Service))
	})
	preview.Details = preview.Details[:min(len(preview.Details), maxPreviewServices)]
	return preview
}

func (definition Definition) replayService(service string, first time.Time, samples []Sample) ServicePreview {
	detail := ServicePreview{Service: service, Firings: []Firing{}, Series: []Point{}}
	var state *State
	for _, sample := range samples {
		value, known := definition.Measure(sample)
		if known {
			detail.Judged++
			detail.Peak = max(detail.Peak, value)
		} else {
			detail.Skipped++
		}
		detail.addPoint(first, sample.End, value, known)

		wasFiring := state != nil && state.Status == StatusFiring
		step := definition.Advance(state, sample)
		state = step.State
		switch {
		case step.Breached && !wasFiring:
			detail.Firings = append(detail.Firings, Firing{From: sample.End, Peak: value})
		case step.Breached:
			current := &detail.Firings[len(detail.Firings)-1]
			current.Peak = max(current.Peak, value)
		case step.Recovered:
			ended := sample.End
			detail.Firings[len(detail.Firings)-1].To = &ended
		}
	}
	return detail
}

func (detail *ServicePreview) addPoint(first, at time.Time, value float64, known bool) {
	bucket := first.Add(at.Sub(first).Truncate(previewBucket))
	if last := len(detail.Series) - 1; last < 0 || !detail.Series[last].At.Equal(bucket) {
		detail.Series = append(detail.Series, Point{At: bucket})
	}
	point := &detail.Series[len(detail.Series)-1]
	if known && (point.Value == nil || value > *point.Value) {
		point.Value = &value
	}
}
