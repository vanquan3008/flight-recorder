package query

import (
	"encoding/json"
	"time"
)

type TraceFilter struct {
	EnvironmentID string
	Service       string
	Operation     string
	Status        string      // TraceStatusOK or TraceStatusError, a test of the whole trace; empty for any.
	Attributes    []Attribute // Each must be on one matching span, as a span or resource attribute.
	TraceID       string
	From          time.Time
	To            time.Time
	// Since bounds both matching spans and the spans used to summarize a trace.
	Since         time.Time
	MinDurationNs *int64
	MaxDurationNs *int64
	Before        time.Time
	CursorID      string
	Limit         int
}

// A trace is in error when any of its spans failed: an ERROR status or an HTTP 5xx response.
const (
	TraceStatusOK    = "OK"
	TraceStatusError = "ERROR"
)

// Attribute is a key and the exact value it must have.
type Attribute struct {
	Key   string
	Value string
}

// SpanPage selects one page of a trace's spans, oldest first. After* identify
// the last span of the previous page; zero values start from the beginning.
// MaxBytes ends a page early once the spans' serialized JSON passes it.
type SpanPage struct {
	Limit          int
	MaxBytes       int64
	AfterStartedAt time.Time
	AfterEventID   string
	// Since hides spans that started before the project's retention cutoff.
	Since time.Time
}

type TraceSummary struct {
	TraceID       string    `json:"trace_id"`
	StartedAt     time.Time `json:"started_at"`
	EndedAt       time.Time `json:"ended_at"`
	CursorAt      time.Time `json:"-"`
	DurationNanos int64     `json:"duration_nanos"`
	RootService   string    `json:"root_service"`
	RootOperation string    `json:"root_operation"`
	SpanCount     int       `json:"span_count"`
	ErrorCount    int       `json:"error_count"`
}

type SpanRecord struct {
	EventID                string          `json:"event_id"`
	TraceID                string          `json:"trace_id"`
	SpanID                 string          `json:"span_id"`
	ParentSpanID           string          `json:"parent_span_id,omitempty"`
	TraceState             string          `json:"trace_state,omitempty"`
	Name                   string          `json:"name"`
	Kind                   int32           `json:"kind"`
	StartedAt              time.Time       `json:"started_at"`
	EndedAt                time.Time       `json:"ended_at"`
	DurationNanos          int64           `json:"duration_nanos"`
	StatusCode             string          `json:"status_code"`
	StatusMessage          string          `json:"status_message,omitempty"`
	Flags                  int64           `json:"flags"`
	ServiceName            string          `json:"service_name"`
	ServiceVersion         string          `json:"service_version,omitempty"`
	ResourceSchemaURL      string          `json:"resource_schema_url,omitempty"`
	ResourceAttributes     json.RawMessage `json:"resource_attributes"`
	ScopeName              string          `json:"scope_name,omitempty"`
	ScopeVersion           string          `json:"scope_version,omitempty"`
	ScopeSchemaURL         string          `json:"scope_schema_url,omitempty"`
	ScopeAttributes        json.RawMessage `json:"scope_attributes"`
	Attributes             json.RawMessage `json:"attributes"`
	Events                 json.RawMessage `json:"events"`
	Links                  json.RawMessage `json:"links"`
	DroppedAttributesCount uint32          `json:"dropped_attributes_count"`
	DroppedEventsCount     uint32          `json:"dropped_events_count"`
	DroppedLinksCount      uint32          `json:"dropped_links_count"`
}

type LogFilter struct {
	EnvironmentID string
	Service       string
	Severity      string
	TraceID       string
	SpanID        string
	Search        string
	Attributes    []AttributeFilter
	From          time.Time
	To            time.Time
	Before        time.Time
	CursorID      string
	Limit         int
}

// AttributeFilter keeps the logs whose attribute, or whose resource's attribute, has the value as
// text. Exclude keeps the others instead.
type AttributeFilter struct {
	Key, Value string
	Exclude    bool
}

// LogHistogram counts logs over time in bars of equal width, oldest first.
type LogHistogram struct {
	IntervalSeconds int64       `json:"interval_seconds"`
	Buckets         []LogBucket `json:"buckets"`
}

// LogBucket counts the logs of one bar. Errors include fatal logs.
type LogBucket struct {
	Start    time.Time `json:"start"`
	Total    int64     `json:"total"`
	Errors   int64     `json:"errors"`
	Warnings int64     `json:"warnings"`
}

type StorageUsage struct {
	Table string `ch:"table"`
	Rows  uint64 `ch:"rows"`
	Bytes uint64 `ch:"bytes"`
	Parts uint64 `ch:"parts"`
}

// BackupHeartbeat is the last successful backup of one kind: a PostgreSQL base backup or WAL stream,
// or a ClickHouse full or incremental backup.
type BackupHeartbeat struct {
	Store      string
	Kind       string
	FinishedAt time.Time
	Bytes      int64
}

type LogRecord struct {
	EventID                string          `json:"event_id"`
	OccurredAt             time.Time       `json:"occurred_at"`
	ObservedAt             *time.Time      `json:"observed_at,omitempty"`
	TraceID                string          `json:"trace_id,omitempty"`
	SpanID                 string          `json:"span_id,omitempty"`
	TraceFlags             int64           `json:"trace_flags"`
	SeverityNumber         int32           `json:"severity_number"`
	SeverityText           string          `json:"severity_text,omitempty"`
	Body                   json.RawMessage `json:"body"`
	EventName              string          `json:"event_name,omitempty"`
	ServiceName            string          `json:"service_name"`
	ServiceVersion         string          `json:"service_version,omitempty"`
	ResourceSchemaURL      string          `json:"resource_schema_url,omitempty"`
	ResourceAttributes     json.RawMessage `json:"resource_attributes"`
	ScopeName              string          `json:"scope_name,omitempty"`
	ScopeVersion           string          `json:"scope_version,omitempty"`
	ScopeSchemaURL         string          `json:"scope_schema_url,omitempty"`
	ScopeAttributes        json.RawMessage `json:"scope_attributes"`
	Attributes             json.RawMessage `json:"attributes"`
	DroppedAttributesCount uint32          `json:"dropped_attributes_count"`
}

type ServiceSummary struct {
	Name           string  `json:"name"`
	TraceCount     int64   `json:"trace_count"`
	RequestCount   int64   `json:"request_count"`
	ErrorCount     int64   `json:"error_count"`
	ErrorRate      float64 `json:"error_rate"`
	AverageLatency int64   `json:"average_latency_nanos"`
}

type ServiceDependency struct {
	ServiceName string `json:"service_name"`
	CallCount   int64  `json:"call_count"`
}
