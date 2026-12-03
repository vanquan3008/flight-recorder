-- The failing spans and logs that open incidents, with the fields the ingest normalizer derived.
-- PostgreSQL keeps only the incident links (incident_occurrences), and incident timelines read
-- these rows by event ID within the page's time range. A retried batch writes the same row again,
-- which ReplacingMergeTree merges away; readers take one row per event.
CREATE TABLE IF NOT EXISTS tracepilot_failure_events (
    project_id UUID,
    environment_id UUID,
    event_id UUID,
    occurred_at DateTime64(9, 'UTC') CODEC(Delta, ZSTD(1)),
    service_name LowCardinality(String),
    trace_id String CODEC(ZSTD(1)),
    event_type LowCardinality(String),
    operation String CODEC(ZSTD(1)),
    error_type String CODEC(ZSTD(1)),
    error_message String CODEC(ZSTD(1)),
    http_status UInt16
)
ENGINE = ReplacingMergeTree
PARTITION BY toStartOfWeek(occurred_at, 1, 'UTC')
ORDER BY (project_id, environment_id, occurred_at, event_id)
