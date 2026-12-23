SELECT occurred_at, toString(event_id) AS id
FROM tracepilot_log_records
WHERE %s
ORDER BY occurred_at DESC, event_id DESC
LIMIT {limit:UInt32}