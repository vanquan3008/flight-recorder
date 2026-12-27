-- Serializes work across replicas until the transaction ends, such as startup provisioning and
-- ClickHouse partition drops, each under its own key.
-- name: AcquireTransactionLock :exec
SELECT pg_advisory_xact_lock(@lock_key::bigint);

-- name: TryTransactionLock :one
SELECT pg_try_advisory_xact_lock(@lock_key::bigint)::boolean;

-- Retention holds this transaction open while ClickHouse deletes; the caller's deadline bounds it,
-- so the session's idle-in-transaction limit must not end it first.
-- name: AllowIdleTransaction :exec
SELECT set_config('idle_in_transaction_session_timeout', '0', true);

-- Retention for operational history. Each statement removes one bounded batch;
-- the caller repeats until a batch comes back short.
--
-- Only incidents nobody is working on expire: an open or investigating incident
-- stays however old it is, and a resolved one keeps its full history for the
-- whole window after its last activity. The three DeleteExpiredIncident*
-- statements share that predicate; change them together.
--
-- An incident can own one occurrence and one evidence row per failing event, so
-- those two tables are drained in bounded batches first. Deleting the incident
-- then cascades only its status history and replay results, which stay small,
-- and ON DELETE CASCADE still guarantees that no orphan remains.

-- name: DeleteExpiredIncidentOccurrences :execrows
DELETE FROM incident_occurrences
WHERE id IN (
    SELECT occurrence.id
    FROM incidents AS expired
    JOIN incident_occurrences AS occurrence
      ON occurrence.project_id = expired.project_id AND occurrence.incident_id = expired.id
    WHERE expired.status IN ('RESOLVED', 'IGNORED')
      AND expired.last_seen_at < @before::timestamptz
      AND expired.updated_at < @before::timestamptz
    LIMIT @batch_size::integer
);

-- name: DeleteExpiredIncidentEvidence :execrows
DELETE FROM incident_evidence
WHERE id IN (
    SELECT evidence.id
    FROM incidents AS expired
    JOIN incident_evidence AS evidence
      ON evidence.project_id = expired.project_id AND evidence.incident_id = expired.id
    WHERE expired.status IN ('RESOLVED', 'IGNORED')
      AND expired.last_seen_at < @before::timestamptz
      AND expired.updated_at < @before::timestamptz
    LIMIT @batch_size::integer
);

-- name: DeleteExpiredIncidents :execrows
DELETE FROM incidents
WHERE id IN (
    SELECT expired.id FROM incidents AS expired
    WHERE expired.status IN ('RESOLVED', 'IGNORED')
      AND expired.last_seen_at < @before::timestamptz
      AND expired.updated_at < @before::timestamptz
    ORDER BY expired.last_seen_at
    LIMIT @batch_size::integer
);

-- Issues expire on the same predicate, once no incident points at them.
-- name: DeleteExpiredIssues :execrows
DELETE FROM issues
WHERE id IN (
    SELECT expired.id FROM issues AS expired
    WHERE expired.status IN ('RESOLVED', 'IGNORED')
      AND expired.last_seen_at < @before::timestamptz
      AND expired.updated_at < @before::timestamptz
      AND NOT EXISTS (
          SELECT 1 FROM incidents
          WHERE incidents.project_id = expired.project_id AND incidents.issue_id = expired.id
      )
    ORDER BY expired.last_seen_at
    LIMIT @batch_size::integer
);

-- name: DeleteExpiredAuditEvents :execrows
DELETE FROM audit_events
WHERE id IN (
    SELECT expired.id FROM audit_events AS expired
    WHERE expired.created_at < @before::timestamptz
    ORDER BY expired.created_at
    LIMIT @batch_size::integer
);

-- Pending and sending deliveries are live work and never expire.
-- name: DeleteExpiredWebhookDeliveries :execrows
DELETE FROM webhook_deliveries
WHERE id IN (
    SELECT expired.id FROM webhook_deliveries AS expired
    WHERE expired.status IN ('succeeded', 'failed')
      AND expired.updated_at < @before::timestamptz
    ORDER BY expired.updated_at
    LIMIT @batch_size::integer
);

-- Telemetry retention policies. ClickHouse cleanup holds these locks so a policy cannot change
-- while the rows it governs are being removed.
-- name: ListProjectRetention :many
SELECT id, telemetry_retention_hours FROM projects ORDER BY id;

-- name: LockProjectRetentionCatalog :exec
LOCK TABLE projects IN SHARE MODE;

-- name: LockProjectRetention :one
SELECT telemetry_retention_hours FROM projects WHERE id = @project_id FOR NO KEY UPDATE;

-- Read at scrape time for the backup freshness gauges. The backup job writes the rows.
-- name: ListBackupHeartbeats :many
SELECT store, kind, finished_at, size_bytes FROM backup_heartbeats ORDER BY store, kind;
