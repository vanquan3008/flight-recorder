SELECT
    toInt64(count()) AS logs,
    toInt64(countIf(trace_id = '')) AS uncorrelated
FROM tracepilot_log_records FINAL
WHERE %s%s
