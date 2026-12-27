SELECT service_name, minute
FROM (
    SELECT service_name, toDateTime(toStartOfMinute(started_at), 'UTC') AS minute
    FROM tracepilot_spans
    WHERE %s
    UNION ALL
    SELECT service_name, toDateTime(toStartOfMinute(occurred_at), 'UTC') AS minute
    FROM tracepilot_log_records
    WHERE %s
)
GROUP BY service_name, minute
ORDER BY service_name, minute
