-- The grouping key and stack trace of each failing event. The fingerprint is the one PostgreSQL
-- groups incident occurrences by, computed at ingest, so failure counts per group can be read from
-- ClickHouse alone. Rows written before this migration keep empty values.
ALTER TABLE tracepilot_failure_events
    ADD COLUMN IF NOT EXISTS fingerprint String CODEC(ZSTD(1)) AFTER http_status,
    ADD COLUMN IF NOT EXISTS stacktrace String CODEC(ZSTD(3)) AFTER fingerprint
