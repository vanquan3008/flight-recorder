SELECT toString(event_id) AS id, occurred_at, service_name, trace_id, event_type, operation,
       error_type, error_message, http_status
FROM tracepilot_failure_events
WHERE %s
LIMIT 1 BY id
