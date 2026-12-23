-- Step 1 of 4. Re-keys logs by time. The first layout ordered by service before time, so the newest
-- logs of an environment were spread over every service and each page read the whole time window. With
-- time first, a page is read from the end of the key and stops once it is full.
-- One index over key=value pairs replaces the four over keys and values: a value that other attributes
-- share, such as a small number, no longer makes a filter read almost everything.
-- Partitions follow TRACEPILOT_CLICKHOUSE_LOG_PARTITION as it is set when this step runs.
CREATE TABLE IF NOT EXISTS tracepilot_log_records_previous (
    project_id UUID,
    environment_id UUID,
    event_id UUID,
    occurred_at DateTime64(9, 'UTC') CODEC(Delta, ZSTD(1)),
    observed_at Nullable(DateTime64(9, 'UTC')),
    trace_id String CODEC(ZSTD(1)),
    span_id String CODEC(ZSTD(1)),
    trace_flags UInt32,
    severity_number UInt8,
    severity_text LowCardinality(String),
    body String CODEC(ZSTD(1)),
    body_is_json Bool,
    event_name LowCardinality(String),
    service_name LowCardinality(String),
    service_version LowCardinality(String),
    resource_schema_url LowCardinality(String),
    resource_attributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
    scope_name LowCardinality(String),
    scope_version LowCardinality(String),
    scope_schema_url LowCardinality(String),
    scope_attributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
    attributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
    dropped_attributes_count UInt32,
    INDEX service_lookup service_name TYPE set(100) GRANULARITY 1,
    INDEX trace_lookup trace_id TYPE bloom_filter(0.001) GRANULARITY 1,
    INDEX event_lookup event_id TYPE bloom_filter(0.01) GRANULARITY 1,
    INDEX attribute_pairs arrayMap((k, v) -> concat(k, '=', v), arrayConcat(mapKeys(attributes), mapKeys(resource_attributes)), arrayConcat(mapValues(attributes), mapValues(resource_attributes))) TYPE bloom_filter(0.01) GRANULARITY 1,
    INDEX body_search_lower lowerUTF8(body) TYPE ngrambf_v1(3, 32768, 3, 0) GRANULARITY 4
)
ENGINE = ReplacingMergeTree
PARTITION BY __PARTITION__
ORDER BY (project_id, environment_id, occurred_at, event_id)
