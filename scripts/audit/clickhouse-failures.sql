-- Supply UUIDs and UTC epoch seconds via clickhouse-client --param_*.
-- Each row is a logical event. Raw-only flags are a lower bound on incident.Candidate.
SELECT
    toString(event_id) AS id,
    max(raw) AS has_raw,
    max(candidate) AS obvious_candidate,
    max(failure) AS has_failure
FROM (
    SELECT event_id, 1 AS raw,
           (severity_number >= 17 OR positionCaseInsensitive(severity_text, 'error') > 0
                                  OR positionCaseInsensitive(severity_text, 'fatal') > 0) AS candidate,
           0 AS failure
    FROM tracepilot_log_records
    WHERE project_id = {project:UUID} AND environment_id = {environment:UUID}
        AND occurred_at >= toDateTime({start:UInt32}, 'UTC') AND occurred_at < toDateTime({stop:UInt32}, 'UTC')
    UNION ALL
    SELECT event_id, 1, status_code = 'ERROR', 0
    FROM tracepilot_spans
    WHERE project_id = {project:UUID} AND environment_id = {environment:UUID}
        AND started_at >= toDateTime({start:UInt32}, 'UTC') AND started_at < toDateTime({stop:UInt32}, 'UTC')
    UNION ALL
    SELECT event_id, 0, 0, 1
    FROM tracepilot_failure_events
    WHERE project_id = {project:UUID} AND environment_id = {environment:UUID}
        AND occurred_at >= toDateTime({start:UInt32}, 'UTC') AND occurred_at < toDateTime({stop:UInt32}, 'UTC')
)
GROUP BY event_id
HAVING obvious_candidate OR has_failure
ORDER BY id
SETTINGS max_execution_time = 30, max_memory_usage = 268435456, max_bytes_to_read = 1073741824,
    max_rows_to_group_by = 200000, group_by_overflow_mode = 'throw', read_overflow_mode = 'throw'
FORMAT TSV
