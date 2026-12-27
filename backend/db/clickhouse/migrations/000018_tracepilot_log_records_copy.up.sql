-- Step 3 of 4. Copies the old logs. Until it finishes, reads see only logs written since step 2.
-- A rerun after a failure is safe: event IDs identify a log in both layouts, so repeated rows merge.
-- It runs under TRACEPILOT_CLICKHOUSE_MIGRATION_TIMEOUT and needs free disk space for a second copy.
INSERT INTO tracepilot_log_records (
    project_id, environment_id, event_id, occurred_at, observed_at, trace_id, span_id, trace_flags,
    severity_number, severity_text, body, body_is_json, event_name, service_name, service_version,
    resource_schema_url, resource_attributes, scope_name, scope_version, scope_schema_url,
    scope_attributes, attributes, dropped_attributes_count
)
SELECT
    project_id, environment_id, event_id, occurred_at, observed_at, trace_id, span_id, trace_flags,
    severity_number, severity_text, body, body_is_json, event_name, service_name, service_version,
    resource_schema_url, resource_attributes, scope_name, scope_version, scope_schema_url,
    scope_attributes, attributes, dropped_attributes_count
FROM tracepilot_log_records_previous
SETTINGS max_partitions_per_insert_block = 0
