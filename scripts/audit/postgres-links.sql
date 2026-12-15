-- Use psql -X -qAt -v ON_ERROR_STOP=1 with the same scope and half-open UTC window.
BEGIN READ ONLY;
SET LOCAL statement_timeout = '30s';
SELECT o.event_id::text || chr(9) || count(*)::text
FROM incident_occurrences o
JOIN incidents i ON i.id = o.incident_id AND i.project_id = o.project_id
WHERE o.project_id = :'project'::uuid AND i.environment_id = :'environment'::uuid
    AND o.occurred_at >= to_timestamp(:'start'::bigint)
    AND o.occurred_at < to_timestamp(:'stop'::bigint)
GROUP BY o.event_id
ORDER BY o.event_id;
COMMIT;
