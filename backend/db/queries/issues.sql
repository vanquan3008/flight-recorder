-- One row per fingerprint of a batch; the caller holds the fingerprint locks. A RESOLVED issue
-- that fails after it was resolved becomes REGRESSED, and IGNORED stays ignored. Late events
-- extend the range and count but cannot replace newer details.
-- name: UpsertIssues :many
INSERT INTO issues AS issue (
    id, project_id, environment_id, fingerprint, primary_service, title, error_type, error_message,
    status, first_seen_at, last_seen_at, occurrence_count, first_release, last_release, updated_at
)
SELECT (@ids::uuid[])[candidate.position], @project_id, @environment_id,
       (@fingerprints::text[])[candidate.position], (@primary_services::text[])[candidate.position],
       (@titles::text[])[candidate.position], NULLIF((@error_types::text[])[candidate.position], ''),
       NULLIF((@error_messages::text[])[candidate.position], ''), 'UNRESOLVED',
       (@first_seen_ats::timestamptz[])[candidate.position], (@last_seen_ats::timestamptz[])[candidate.position],
       (@occurrence_counts::bigint[])[candidate.position],
       NULLIF((@first_releases::text[])[candidate.position], ''),
       NULLIF((@last_releases::text[])[candidate.position], ''), @changed_at
FROM generate_subscripts(@ids::uuid[], 1) AS candidate(position)
ON CONFLICT (project_id, environment_id, fingerprint) DO UPDATE SET
    first_seen_at = LEAST(issue.first_seen_at, EXCLUDED.first_seen_at),
    last_seen_at = GREATEST(issue.last_seen_at, EXCLUDED.last_seen_at),
    occurrence_count = issue.occurrence_count + EXCLUDED.occurrence_count,
    first_release = CASE WHEN EXCLUDED.first_seen_at < issue.first_seen_at
        THEN COALESCE(EXCLUDED.first_release, issue.first_release) ELSE COALESCE(issue.first_release, EXCLUDED.first_release) END,
    last_release = CASE WHEN EXCLUDED.last_seen_at >= issue.last_seen_at
        THEN COALESCE(EXCLUDED.last_release, issue.last_release) ELSE COALESCE(issue.last_release, EXCLUDED.last_release) END,
    title = CASE WHEN EXCLUDED.last_seen_at >= issue.last_seen_at THEN EXCLUDED.title ELSE issue.title END,
    error_type = CASE WHEN EXCLUDED.last_seen_at >= issue.last_seen_at
        THEN COALESCE(EXCLUDED.error_type, issue.error_type) ELSE issue.error_type END,
    error_message = CASE WHEN EXCLUDED.last_seen_at >= issue.last_seen_at
        THEN COALESCE(EXCLUDED.error_message, issue.error_message) ELSE issue.error_message END,
    status = CASE WHEN issue.status = 'RESOLVED' AND EXCLUDED.last_seen_at > issue.resolved_at
        THEN 'REGRESSED' ELSE issue.status END,
    regressed_at = CASE WHEN issue.status = 'RESOLVED' AND EXCLUDED.last_seen_at > issue.resolved_at
        THEN EXCLUDED.updated_at ELSE issue.regressed_at END,
    updated_at = EXCLUDED.updated_at
RETURNING issue.id, issue.fingerprint;

-- name: ListIssues :many
SELECT id, fingerprint, primary_service, title, COALESCE(error_type, '')::text AS error_type,
       COALESCE(error_message, '')::text AS error_message, status, first_seen_at, last_seen_at, occurrence_count,
       COALESCE(first_release, '')::text AS first_release, COALESCE(last_release, '')::text AS last_release,
       resolved_at, regressed_at
FROM issues
WHERE project_id = @project_id
  AND environment_id = @environment_id
  AND (sqlc.narg(service)::text IS NULL OR primary_service = sqlc.narg(service))
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR last_seen_at < sqlc.narg(before)
       OR (last_seen_at = sqlc.narg(before) AND id < sqlc.narg(cursor_id)::uuid))
ORDER BY last_seen_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- name: GetIssue :one
SELECT id, fingerprint, primary_service, title, COALESCE(error_type, '')::text AS error_type,
       COALESCE(error_message, '')::text AS error_message, status, first_seen_at, last_seen_at, occurrence_count,
       COALESCE(first_release, '')::text AS first_release, COALESCE(last_release, '')::text AS last_release,
       resolved_at, regressed_at
FROM issues
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id;

-- name: LockIssueStatus :one
SELECT status FROM issues
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
FOR UPDATE;

-- resolved_at marks when the fix was declared: only failures after it regress the issue.
-- name: SetIssueStatus :exec
UPDATE issues
SET status = @status,
    resolved_at = CASE WHEN @status = 'RESOLVED' THEN @changed_at::timestamptz ELSE NULL END,
    updated_at = @changed_at
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id;
