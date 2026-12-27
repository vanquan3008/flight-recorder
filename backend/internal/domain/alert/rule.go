// Package alert defines the alert rules people write and decides, minute by minute, when one fires.
package alert

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Metrics a rule can watch.
const (
	MetricErrorRate = "error_rate"  // percent of requests that failed
	MetricLatency   = "latency_p95" // 95th percentile request latency, in milliseconds
	MetricNoData    = "no_data"     // no spans and no logs from the service
)

// Severities match the severity of the incident a rule opens.
const (
	SeverityError    = "ERROR"
	SeverityCritical = "CRITICAL"
)

const (
	// MaxRulesPerEnvironment bounds the work of one evaluation pass.
	MaxRulesPerEnvironment = 50
	// MaxSnooze is the longest a rule can stay quiet without being disabled.
	MaxSnooze = 7 * 24 * time.Hour

	maxNameLength    = 100
	maxServiceLength = 255
	maxForMinutes    = 60
	maxLatencyMillis = 3_600_000
	maxMinRequests   = 1_000_000
	// minNoDataWindow leaves room for batched exports and ingestion delay.
	minNoDataWindow = 5
)

// Windows are the evaluation windows, in minutes. A short list keeps one pass to a few queries,
// because rules with the same window share one.
var Windows = []int{1, 5, 10, 15, 30, 60}

var (
	ErrInvalidRule  = errors.New("invalid alert rule")
	ErrRuleNotFound = errors.New("alert rule not found")
	ErrNameExists   = errors.New("alert rule name already exists")
	ErrTooManyRules = errors.New("too many alert rules")
)

// Definition is what a rule watches and when it fires.
type Definition struct {
	Name string `json:"name"`
	// Service is the service to watch. Empty watches every service, each on its own.
	Service string `json:"service"`
	Metric  string `json:"metric"`
	// Threshold is a percentage for error_rate and milliseconds for latency_p95. no_data has none.
	Threshold     float64 `json:"threshold"`
	WindowMinutes int     `json:"window_minutes"`
	// ForMinutes is how long the condition must hold before the rule fires.
	ForMinutes int `json:"for_minutes"`
	// MinRequests is the fewest requests a window needs before its value counts.
	MinRequests int    `json:"min_requests"`
	Severity    string `json:"severity"`
}

// Rule is a stored definition with its state.
type Rule struct {
	ID string `json:"id"`
	Definition
	Enabled      bool       `json:"enabled"`
	SnoozedUntil *time.Time `json:"snoozed_until,omitempty"`
	EvaluatedAt  *time.Time `json:"evaluated_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	// Alerts are the services that meet the condition now. A service within its limits has none.
	Alerts []State `json:"alerts"`
}

// Snoozed reports whether the rule must stay quiet at the given time.
func (rule Rule) Snoozed(at time.Time) bool {
	return rule.SnoozedUntil != nil && rule.SnoozedUntil.After(at)
}

// Normalize trims text and clears the settings the metric does not use, so equal rules compare equal.
func (definition Definition) Normalize() Definition {
	definition.Name = strings.TrimSpace(definition.Name)
	definition.Service = strings.TrimSpace(definition.Service)
	definition.Metric = strings.ToLower(strings.TrimSpace(definition.Metric))
	definition.Severity = strings.ToUpper(strings.TrimSpace(definition.Severity))
	if definition.Severity == "" {
		definition.Severity = SeverityError
	}
	if definition.Metric == MetricNoData {
		// The window already says how long the silence must last.
		definition.Threshold, definition.ForMinutes, definition.MinRequests = 0, 0, 0
	} else if definition.MinRequests == 0 {
		definition.MinRequests = 1
	}
	return definition
}

func invalid(format string, arguments ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRule, fmt.Sprintf(format, arguments...))
}

// Validate checks a normalized definition.
func (definition Definition) Validate() error {
	if length := utf8.RuneCountInString(definition.Name); length < 1 || length > maxNameLength {
		return invalid("name must have 1 to %d characters", maxNameLength)
	}
	if len(definition.Service) > maxServiceLength {
		return invalid("service must have at most %d bytes", maxServiceLength)
	}
	if strings.ContainsRune(definition.Name+definition.Service, 0) {
		return invalid("name and service must not contain NUL")
	}
	if !slices.Contains(Windows, definition.WindowMinutes) {
		return invalid("window_minutes must be one of %s", windowList())
	}
	if definition.Severity != SeverityError && definition.Severity != SeverityCritical {
		return invalid("severity must be ERROR or CRITICAL")
	}
	if definition.ForMinutes < 0 || definition.ForMinutes > maxForMinutes {
		return invalid("for_minutes must be between 0 and %d", maxForMinutes)
	}
	if definition.MinRequests < 0 || definition.MinRequests > maxMinRequests {
		return invalid("min_requests must be between 1 and %d", maxMinRequests)
	}
	if math.IsNaN(definition.Threshold) || math.IsInf(definition.Threshold, 0) {
		return invalid("threshold must be a number")
	}
	switch definition.Metric {
	case MetricErrorRate:
		if definition.Threshold < 0 || definition.Threshold >= 100 {
			return invalid("threshold must be at least 0 and below 100 percent")
		}
	case MetricLatency:
		if definition.Threshold <= 0 || definition.Threshold > maxLatencyMillis {
			return invalid("threshold must be above 0 and at most %d milliseconds", maxLatencyMillis)
		}
	case MetricNoData:
		if definition.Service == "" {
			return invalid("no_data needs a service")
		}
		if definition.WindowMinutes < minNoDataWindow {
			return invalid("no_data needs a window of at least %d minutes", minNoDataWindow)
		}
	default:
		return invalid("metric must be error_rate, latency_p95, or no_data")
	}
	return nil
}

func windowList() string {
	values := make([]string, len(Windows))
	for index, window := range Windows {
		values[index] = strconv.Itoa(window)
	}
	return strings.Join(values, ", ")
}

// Window is the evaluation window as a duration.
func (definition Definition) Window() time.Duration {
	return time.Duration(definition.WindowMinutes) * time.Minute
}

// SameCondition reports whether two definitions fire on the same data. A new name or severity alone
// does not restart an alert.
func (definition Definition) SameCondition(other Definition) bool {
	definition.Name, definition.Severity = other.Name, other.Severity
	return definition == other
}

// Describe says what was measured and which limit it crossed, for incidents and webhooks.
func (definition Definition) Describe(value float64) string {
	period := plural(definition.WindowMinutes, "minute")
	switch definition.Metric {
	case MetricErrorRate:
		return fmt.Sprintf("Error rate %s%% over %s, above %s%%", number(value), period, number(definition.Threshold))
	case MetricLatency:
		return fmt.Sprintf("p95 latency %s ms over %s, above %s ms", number(value), period, number(definition.Threshold))
	default:
		return "No spans or logs received for " + period
	}
}

func plural(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(count) + " " + noun + "s"
}

// number keeps at most two decimals and never uses an exponent.
func number(value float64) string {
	return strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
}
