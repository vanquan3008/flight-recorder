-- Audit trail of control-plane changes. Entries are written in the transaction of the change they
-- record and are never updated; see the audit_events_append_only trigger.

-- name: InsertAuditEvent :exec
INSERT INTO audit_events (id, project_id, actor_user_id, action, target_type, target_id, detail,
                          request_id, client_ip, user_agent)
VALUES (@id, sqlc.narg(project_id), sqlc.narg(actor_user_id), @action, @target_type, @target_id, @detail,
        sqlc.narg(request_id), sqlc.narg(client_ip), sqlc.narg(user_agent));

-- name: ListAuditEvents :many
SELECT id, project_id, actor_user_id, action, target_type, target_id, detail, created_at,
       COALESCE(request_id, '')::text AS request_id, COALESCE(client_ip, '')::text AS client_ip,
       COALESCE(user_agent, '')::text AS user_agent
FROM audit_events
WHERE project_id = @project_id
  AND (sqlc.narg(action)::text IS NULL OR starts_with(action, sqlc.narg(action)))
  AND (sqlc.narg(actor_user_id)::uuid IS NULL OR actor_user_id = sqlc.narg(actor_user_id))
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR created_at >= sqlc.narg(from_time))
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR created_at <= sqlc.narg(to_time))
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR created_at < sqlc.narg(before)
       OR (created_at = sqlc.narg(before) AND id < sqlc.narg(cursor_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- Changes that belong to no project, such as account administration, for the super administrator.
-- The project index serves it: its rows with a NULL project_id are in created_at order.
-- name: ListPlatformAuditEvents :many
SELECT id, actor_user_id, action, target_type, target_id, detail, created_at,
       COALESCE(request_id, '')::text AS request_id, COALESCE(client_ip, '')::text AS client_ip,
       COALESCE(user_agent, '')::text AS user_agent
FROM audit_events
WHERE project_id IS NULL
  AND (sqlc.narg(action)::text IS NULL OR starts_with(action, sqlc.narg(action)))
  AND (sqlc.narg(actor_user_id)::uuid IS NULL OR actor_user_id = sqlc.narg(actor_user_id))
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR created_at >= sqlc.narg(from_time))
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR created_at <= sqlc.narg(to_time))
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR created_at < sqlc.narg(before)
       OR (created_at = sqlc.narg(before) AND id < sqlc.narg(cursor_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::integer;
