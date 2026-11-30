-- Step 3 of 4. Copies the old points. Until it finishes, reads see only points written since step 2.
-- A rerun after a failure is safe: both layouts deduplicate on the same key, so repeated rows merge.
-- It runs under TRACEPILOT_CLICKHOUSE_MIGRATION_TIMEOUT.
INSERT INTO tracepilot_metric_points (
    project_id, environment_id, id, series_id, metric_name, metric_unit, metric_type, service_name,
    service_version, occurred_at, started_at, flags, value, hist_count, hist_sum, hist_min, hist_max,
    hist_buckets, temporality, is_monotonic, attributes, resource_attributes, scope_name, scope_version,
    scope_attributes, exemplars
)
SELECT
    project_id, environment_id, id, series_id, metric_name, metric_unit, metric_type, service_name,
    service_version, occurred_at, started_at, flags, value, hist_count, hist_sum, hist_min, hist_max,
    hist_buckets, temporality, is_monotonic, attributes, resource_attributes, scope_name, scope_version,
    scope_attributes, exemplars
FROM tracepilot_metric_points_previous
SETTINGS max_partitions_per_insert_block = 0
