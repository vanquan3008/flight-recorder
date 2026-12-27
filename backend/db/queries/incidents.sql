-- name: ListIncidents :many
SELECT incidents.id, primary_service, COALESCE(trace_id, '')::text AS trace_id, COALESCE(request_id, '')::text AS request_id,
       fingerprint, title, COALESCE(error_type, '')::text AS error_type, COALESCE(error_message, '')::text AS error_message,
       http_status, severity, status, first_seen_at, last_seen_at, occurrence_count,
       assignee_user_id, COALESCE(assignee.display_name, '')::text AS assignee_name
FROM incidents
LEFT JOIN users AS assignee ON assignee.id = incidents.assignee_user_id
WHERE project_id = @project_id
  AND environment_id = @environment_id
  AND (sqlc.narg(service)::text IS NULL OR primary_service = sqlc.narg(service))
  AND (sqlc.narg(severity)::text IS NULL OR severity = sqlc.narg(severity))
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(assignee_user_id)::uuid IS NULL OR assignee_user_id = sqlc.narg(assignee_user_id))
  AND (NOT @unassigned::boolean OR assignee_user_id IS NULL)
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR last_seen_at >= sqlc.narg(from_time))
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR last_seen_at <= sqlc.narg(to_time))
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR last_seen_at < sqlc.narg(before)
       OR (last_seen_at = sqlc.narg(before) AND incidents.id < sqlc.narg(cursor_id)::uuid))
ORDER BY last_seen_at DESC, incidents.id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- name: GetIncident :one
SELECT incidents.id, primary_service, COALESCE(trace_id, '')::text AS trace_id, COALESCE(request_id, '')::text AS request_id,
       fingerprint, title, COALESCE(error_type, '')::text AS error_type, COALESCE(error_message, '')::text AS error_message,
       http_status, severity, status, first_seen_at, last_seen_at, occurrence_count,
       assignee_user_id, COALESCE(assignee.display_name, '')::text AS assignee_name
FROM incidents
LEFT JOIN users AS assignee ON assignee.id = incidents.assignee_user_id
WHERE project_id = @project_id AND environment_id = @environment_id AND incidents.id = @id;

-- name: LockIncidentAssignee :one
SELECT assignee_user_id FROM incidents
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
FOR UPDATE;

-- An active account can own a project's incidents as its member, or as the super administrator.
-- name: CanWorkInProject :one
SELECT EXISTS (
    SELECT 1 FROM users
    WHERE users.id = @user_id AND disabled_at IS NULL
      AND (platform_admin OR EXISTS (
          SELECT 1 FROM project_members AS member
          WHERE member.project_id = @project_id AND member.user_id = users.id
      ))
)::boolean;

-- name: SetIncidentAssignee :exec
UPDATE incidents SET assignee_user_id = sqlc.narg(assignee_user_id), updated_at = @changed_at
WHERE project_id = @project_id AND id = @id;

-- name: TouchIncident :execrows
UPDATE incidents SET updated_at = @changed_at
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id;

-- name: InsertIncidentActivity :one
INSERT INTO incident_activity (id, project_id, incident_id, kind, actor_user_id, assignee_user_id, body, created_at)
VALUES (@id, @project_id, @incident_id, @kind, sqlc.narg(actor_user_id), sqlc.narg(assignee_user_id), @body, @created_at)
RETURNING COALESCE((SELECT display_name FROM users WHERE users.id = actor_user_id), '')::text AS actor_name;

-- name: ListIncidentActivity :many
SELECT activity.id, activity.kind, activity.actor_user_id, COALESCE(actor.display_name, '')::text AS actor_name,
       activity.assignee_user_id, COALESCE(assignee.display_name, '')::text AS assignee_name,
       activity.body, activity.created_at
FROM incident_activity AS activity
JOIN incidents AS scoped_incident
  ON scoped_incident.project_id = activity.project_id
 AND scoped_incident.id = activity.incident_id
 AND scoped_incident.environment_id = @environment_id
LEFT JOIN users AS actor ON actor.id = activity.actor_user_id
LEFT JOIN users AS assignee ON assignee.id = activity.assignee_user_id
WHERE activity.project_id = @project_id
  AND activity.incident_id = @incident_id
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR activity.created_at < sqlc.narg(before)
       OR (activity.created_at = sqlc.narg(before) AND activity.id < sqlc.narg(cursor_id)::uuid))
ORDER BY activity.created_at DESC, activity.id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- The incident's occurrences, newest first. Event details live in ClickHouse. For an event whose
-- telemetry expired or never reached ClickHouse, each row carries the fields that the fingerprint
-- makes identical for every occurrence: the service, error type and HTTP status. The message is
-- left out, because the incident keeps only its latest one.
-- name: ListIncidentOccurrences :many
SELECT occurrence.id, occurrence.event_id, occurrence.occurred_at,
       scoped_incident.primary_service AS service_name,
       COALESCE(scoped_incident.error_type, '')::text AS error_type,
       scoped_incident.http_status
FROM incident_occurrences AS occurrence
JOIN incidents AS scoped_incident
  ON scoped_incident.project_id = occurrence.project_id
 AND scoped_incident.id = occurrence.incident_id
 AND scoped_incident.environment_id = @environment_id
WHERE occurrence.project_id = @project_id
  AND occurrence.incident_id = @incident_id
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR occurrence.occurred_at < sqlc.narg(before)
       OR (occurrence.occurred_at = sqlc.narg(before) AND occurrence.id < sqlc.narg(cursor_id)::uuid))
ORDER BY occurrence.occurred_at DESC, occurrence.id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- The incident's events, oldest first, with the same fallback fields as ListIncidentOccurrences.
-- name: ListIncidentEvents :many
SELECT occurrence.event_id AS id, occurrence.occurred_at,
       scoped_incident.primary_service AS service_name,
       COALESCE(scoped_incident.error_type, '')::text AS error_type,
       scoped_incident.http_status
FROM incident_occurrences AS occurrence
JOIN incidents AS scoped_incident
  ON scoped_incident.project_id = occurrence.project_id
 AND scoped_incident.id = occurrence.incident_id
 AND scoped_incident.environment_id = @environment_id
WHERE occurrence.project_id = @project_id
  AND occurrence.incident_id = @incident_id
  AND (sqlc.narg(after)::timestamptz IS NULL
       OR occurrence.occurred_at > sqlc.narg(after)
       OR (occurrence.occurred_at = sqlc.narg(after) AND occurrence.event_id > sqlc.narg(cursor_id)::uuid))
ORDER BY occurrence.occurred_at ASC, occurrence.event_id ASC
LIMIT sqlc.arg(row_limit)::integer;

-- name: ListIncidentStatusChanges :many
SELECT change.id, change.previous_status, change.status, change.actor_user_id, change.changed_at
FROM incident_status_changes AS change
JOIN incidents AS scoped_incident
  ON scoped_incident.project_id = change.project_id
 AND scoped_incident.id = change.incident_id
 AND scoped_incident.environment_id = @environment_id
WHERE change.project_id = @project_id
  AND change.incident_id = @incident_id
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR change.changed_at < sqlc.narg(before)
       OR (change.changed_at = sqlc.narg(before) AND change.id < sqlc.narg(cursor_id)::uuid))
ORDER BY change.changed_at DESC, change.id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- name: LockIncidentStatus :one
SELECT status FROM incidents
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
FOR UPDATE;

-- name: SetIncidentStatus :exec
UPDATE incidents SET status = @status, updated_at = @changed_at
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id;

-- actor_user_id is NULL for changes made by the system, such as a reopen.
-- name: InsertIncidentStatusChange :exec
INSERT INTO incident_status_changes (id, project_id, incident_id, previous_status, status, actor_user_id, changed_at)
VALUES (@id, @project_id, @incident_id, @previous_status, @status, sqlc.narg(actor_user_id), @changed_at);

-- Reopens each RESOLVED incident whose failure happened after it was resolved, so late events from
-- before the fix never undo it. IGNORED stays ignored. Returns the incidents it reopened, so callers
-- record history once.
-- name: ReopenResolvedIncidents :many
UPDATE incidents SET status = 'OPEN', updated_at = @reopened_at
FROM generate_subscripts(@incident_ids::uuid[], 1) AS candidate(position)
WHERE incidents.project_id = @project_id
  AND incidents.id = (@incident_ids::uuid[])[candidate.position]
  AND incidents.status = 'RESOLVED'
  AND (@latest_event_ats::timestamptz[])[candidate.position] > COALESCE((
      SELECT max(changed_at) FROM incident_status_changes AS change
      WHERE change.project_id = incidents.project_id AND change.incident_id = incidents.id AND change.status = 'RESOLVED'
  ), '-infinity'::timestamptz)
RETURNING incidents.id;

-- Serializes writers of the given fingerprints until the transaction ends. The lock is on each
-- key's hash, so locks are taken once per hash in hash order: two batches always lock in the same
-- order and cannot deadlock, even when different keys share a hash. PostgreSQL evaluates the
-- volatile lock call after the sort, so ORDER BY decides the locking order.
-- name: LockIncidentFingerprints :exec
SELECT pg_advisory_xact_lock(hashed.lock_hash)
FROM (SELECT DISTINCT hashtext(lock_key) AS lock_hash FROM unnest(@lock_keys::text[]) AS lock_key) AS hashed
ORDER BY hashed.lock_hash;

-- name: ListRecordedOccurrenceEventIDs :many
SELECT event_id FROM incident_occurrences
WHERE project_id = @project_id AND event_id = ANY(@event_ids::uuid[]);

-- For each probe, the incident of that fingerprint last seen within its window, if any.
-- name: FindIncidentsInWindows :many
SELECT probe.position::integer AS position, found.id, found.last_seen_at
FROM generate_subscripts(@fingerprints::text[], 1) AS probe(position)
CROSS JOIN LATERAL (
    SELECT id, last_seen_at FROM incidents
    WHERE project_id = @project_id
      AND environment_id = @environment_id
      AND fingerprint = (@fingerprints::text[])[probe.position]
      AND last_seen_at BETWEEN (@window_starts::timestamptz[])[probe.position]
                           AND (@window_ends::timestamptz[])[probe.position]
    ORDER BY last_seen_at DESC, id DESC
    LIMIT 1
) AS found;

-- name: InsertIncident :exec
INSERT INTO incidents (
    id, project_id, environment_id, primary_service, trace_id, request_id, fingerprint,
    title, error_type, error_message, http_status, severity, status,
    first_seen_at, last_seen_at, occurrence_count, issue_id
) VALUES (
    @id, @project_id, @environment_id, @primary_service, sqlc.narg(trace_id), sqlc.narg(request_id), @fingerprint,
    @title, sqlc.narg(error_type), sqlc.narg(error_message), sqlc.narg(http_status), @severity, 'OPEN',
    @first_seen_at, @last_seen_at, @occurrence_count, sqlc.narg(issue_id)
);

-- Late batches still extend the time range and count, but cannot replace newer details.
-- The caller omits optional values from events older than the stored last_seen_at.
-- Incidents opened before issues existed get theirs from the next occurrence.
-- name: AddIncidentOccurrences :exec
UPDATE incidents
SET first_seen_at = LEAST(first_seen_at, @first_seen_at::timestamptz),
    last_seen_at = GREATEST(last_seen_at, @last_seen_at::timestamptz),
    occurrence_count = occurrence_count + @occurrence_count::bigint,
    trace_id = CASE WHEN @last_seen_at::timestamptz >= last_seen_at THEN COALESCE(sqlc.narg(trace_id), trace_id) ELSE trace_id END,
    request_id = CASE WHEN @last_seen_at::timestamptz >= last_seen_at THEN COALESCE(sqlc.narg(request_id), request_id) ELSE request_id END,
    error_type = CASE WHEN @last_seen_at::timestamptz >= last_seen_at THEN COALESCE(sqlc.narg(error_type), error_type) ELSE error_type END,
    error_message = CASE WHEN @last_seen_at::timestamptz >= last_seen_at THEN COALESCE(sqlc.narg(error_message), error_message) ELSE error_message END,
    http_status = CASE WHEN @last_seen_at::timestamptz >= last_seen_at THEN COALESCE(sqlc.narg(http_status), http_status) ELSE http_status END,
    severity = CASE WHEN @last_seen_at::timestamptz >= last_seen_at THEN @severity ELSE severity END,
    issue_id = COALESCE(issue_id, sqlc.narg(issue_id)),
    updated_at = now()
WHERE project_id = @project_id AND id = @id;

-- name: InsertIncidentOccurrence :exec
INSERT INTO incident_occurrences (id, project_id, incident_id, event_id, occurred_at)
VALUES (@id, @project_id, @incident_id, @event_id, @occurred_at);

-- name: InsertEventEvidence :exec
INSERT INTO incident_evidence (
    id, project_id, environment_id, incident_id, signal_type, entity_type, entity_id, metric_name,
    direction, observed_value, baseline_value, change_ratio, window_started_at, window_ended_at,
    trace_ids, summary
) VALUES (
    @id, @project_id, @environment_id, @incident_id, 'event', 'service', @entity_id, 'error_event',
    'event', 1, 0, 1, @occurred_at, @occurred_at,
    @trace_ids, @summary
)
ON CONFLICT DO NOTHING;
