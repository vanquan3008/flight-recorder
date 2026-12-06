SELECT toString(event_id) AS id, occurred_at, service_name, trace_id, operation, error_type,
       error_message, http_status, stacktrace
FROM tracepilot_failure_events
WHERE %s
ORDER BY occurred_at DESC, event_id DESC
LIMIT 1
