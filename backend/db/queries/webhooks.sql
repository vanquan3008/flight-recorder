-- name: InsertWebhook :exec
INSERT INTO webhooks (id, project_id, name, url, secret, events, enabled, created_at, updated_at)
VALUES (@id, @project_id, @name, @url, @secret, @events, true, @created_at, @created_at);

-- A NULL enabled keeps the current value, so renaming does not toggle delivery.
-- name: UpdateWebhook :one
UPDATE webhooks
SET name = @name, url = @url, events = @events,
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled), updated_at = now()
WHERE project_id = @project_id AND id = @id
RETURNING id, name, url, events, enabled, created_at, updated_at;

-- Secret material is never selected for management responses.
-- name: ListWebhooks :many
SELECT id, name, url, events, enabled, created_at, updated_at
FROM webhooks
WHERE project_id = @project_id
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR created_at < sqlc.narg(before)
       OR (created_at = sqlc.narg(before) AND id < sqlc.narg(cursor_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- name: GetWebhook :one
SELECT id, name, url, events, enabled, created_at, updated_at
FROM webhooks
WHERE project_id = @project_id AND id = @id;

-- Secret material is read only when preparing an explicit probe delivery.
-- name: GetWebhookRecord :one
SELECT id, project_id, url, secret
FROM webhooks
WHERE project_id = @project_id AND id = @id;

-- Locks a webhook for a change and returns the state its audit entry compares against.
-- name: LockWebhook :one
SELECT id, name, url, events, enabled
FROM webhooks
WHERE project_id = @project_id AND id = @id
FOR UPDATE;

-- Delivery history cascades with the webhook because it holds outbound payloads.
-- name: DeleteWebhook :execrows
DELETE FROM webhooks WHERE project_id = @project_id AND id = @id;

-- name: RotateWebhookSecret :execrows
UPDATE webhooks SET secret = @secret, updated_at = now()
WHERE project_id = @project_id AND id = @id;

-- name: ListWebhookDeliveries :many
SELECT id, webhook_id, event_type, status, attempt, max_attempts, http_status,
       COALESCE(last_error, '')::text AS last_error, next_attempt_at, created_at
FROM webhook_deliveries
WHERE project_id = @project_id
  AND (sqlc.narg(webhook_id)::uuid IS NULL OR webhook_id = sqlc.narg(webhook_id))
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status))
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR created_at < sqlc.narg(before)
       OR (created_at = sqlc.narg(before) AND id < sqlc.narg(cursor_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- name: LockWebhookDelivery :one
SELECT delivery.status, delivery.event_type, webhook.enabled
FROM webhook_deliveries AS delivery
JOIN webhooks AS webhook ON webhook.project_id = delivery.project_id AND webhook.id = delivery.webhook_id
WHERE delivery.project_id = @project_id AND delivery.webhook_id = @webhook_id AND delivery.id = @id
FOR UPDATE OF delivery;

-- Gives a finished delivery another round of attempts. The attempt number keeps growing: it fences
-- leases, so starting over would let a late outcome of an old attempt pass for the new one.
-- name: RequeueWebhookDelivery :one
UPDATE webhook_deliveries
SET status = 'pending', max_attempts = attempt + 3, next_attempt_at = now(), updated_at = now()
WHERE project_id = @project_id AND webhook_id = @webhook_id AND id = @id
RETURNING id, webhook_id, event_type, status, attempt, max_attempts, http_status,
          COALESCE(last_error, '')::text AS last_error, next_attempt_at, created_at;
