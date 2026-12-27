SELECT
    toInt64(count()) AS logs,
    toInt64(countIf(trace_id = '')) AS uncorrelated
FROM tracepilot_log_records FINAL
WHERE %s
SETTINGS do_not_merge_across_partitions_select_final = 1