// Package issue tracks one failure, by fingerprint, across all its occurrences.
package issue

import (
	"errors"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const (
	StatusUnresolved = "UNRESOLVED"
	StatusResolved   = "RESOLVED"
	StatusIgnored    = "IGNORED"
	StatusRegressed  = "REGRESSED"
)

var (
	ErrNotFound          = errors.New("issue not found")
	ErrInvalidTransition = errors.New("invalid issue status transition")
)

type Issue struct {
	ID              string     `json:"id"`
	Fingerprint     string     `json:"fingerprint"`
	PrimaryService  string     `json:"primary_service"`
	Title           string     `json:"title"`
	ErrorType       string     `json:"error_type,omitempty"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	Status          string     `json:"status"`
	FirstSeenAt     time.Time  `json:"first_seen_at"`
	LastSeenAt      time.Time  `json:"last_seen_at"`
	OccurrenceCount int64      `json:"occurrence_count"`
	FirstRelease    string     `json:"first_release,omitempty"`
	LastRelease     string     `json:"last_release,omitempty"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	RegressedAt     *time.Time `json:"regressed_at,omitempty"`
}

type Filter struct {
	EnvironmentID string
	Service       string
	Status        string
	Before        time.Time
	CursorID      string
	Limit         int
}

// Event is the latest retained failure of an issue, with its stack trace.
type Event struct {
	EventID      string    `json:"event_id"`
	OccurredAt   time.Time `json:"occurred_at"`
	ServiceName  string    `json:"service_name"`
	TraceID      string    `json:"trace_id,omitempty"`
	Operation    string    `json:"operation,omitempty"`
	ErrorType    string    `json:"error_type,omitempty"`
	ErrorMessage string    `json:"error_message,omitempty"`
	HTTPStatus   *int      `json:"http_status,omitempty"`
	Stacktrace   string    `json:"stacktrace,omitempty"`
}

func NormalizeStatus(value string) (string, bool) {
	status := strings.ToUpper(strings.TrimSpace(value))
	switch status {
	case StatusUnresolved, StatusResolved, StatusIgnored, StatusRegressed:
		return status, true
	default:
		return "", false
	}
}

// CanTransition reports the changes a user may make. Only ingest marks an issue REGRESSED.
func CanTransition(previous, next string) bool {
	switch previous {
	case StatusUnresolved, StatusRegressed:
		return next == StatusResolved || next == StatusIgnored
	case StatusResolved, StatusIgnored:
		return next == StatusUnresolved
	default:
		return false
	}
}

// Tracked reports whether an incident candidate belongs to an issue. Detector
// summaries carry no signal: they describe a trend, not a failure in code.
func Tracked(event telemetry.Event) bool {
	return event.Signal != ""
}
