-- name: ListAlertRules :many
SELECT * FROM alert_rules
WHERE project_id = @project_id
  AND environment_id = @environment_id
  AND (sqlc.narg(before)::timestamptz IS NULL
       OR created_at < sqlc.narg(before)
       OR (created_at = sqlc.narg(before) AND id < sqlc.narg(cursor_id)::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit)::integer;

-- name: ListEnabledAlertRules :many
SELECT * FROM alert_rules
WHERE project_id = @project_id AND environment_id = @environment_id AND enabled
ORDER BY created_at, id;

-- name: ListAlertStates :many
SELECT * FROM alert_states
WHERE rule_id = ANY(@rule_ids::uuid[])
ORDER BY rule_id, since, service;

-- Serializes adding rules to one environment, so concurrent requests cannot pass the limit together.
-- NO KEY keeps ingestion, which references the row, from waiting.
-- name: LockAlertRuleEnvironment :one
SELECT id FROM environments
WHERE project_id = @project_id AND id = @environment_id
FOR NO KEY UPDATE;

-- name: CountAlertRules :one
SELECT count(*) FROM alert_rules
WHERE project_id = @project_id AND environment_id = @environment_id;

-- name: InsertAlertRule :one
INSERT INTO alert_rules (
    id, project_id, environment_id, name, service, metric, threshold,
    window_minutes, for_minutes, min_requests, severity, enabled
) VALUES (
    @id, @project_id, @environment_id, @name, @service, @metric, @threshold,
    @window_minutes, @for_minutes, @min_requests, @severity, @enabled
)
RETURNING *;

-- Locks a rule for a change and returns the state its audit entry compares against.
-- name: LockAlertRule :one
SELECT * FROM alert_rules
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
FOR UPDATE;

-- restarted forgets the last evaluation, because it belongs to another condition.
-- name: UpdateAlertRule :one
UPDATE alert_rules
SET name = @name, service = @service, metric = @metric, threshold = @threshold,
    window_minutes = @window_minutes, for_minutes = @for_minutes, min_requests = @min_requests,
    severity = @severity, enabled = @enabled,
    evaluated_at = CASE WHEN @restarted::boolean THEN NULL ELSE evaluated_at END,
    updated_at = clock_timestamp()
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
RETURNING *;

-- name: SnoozeAlertRule :one
UPDATE alert_rules
SET snoozed_until = sqlc.narg(snoozed_until), updated_at = clock_timestamp()
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
RETURNING *;

-- name: DeleteAlertRule :execrows
DELETE FROM alert_rules
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id;

-- Confirms the rule is still the one that was evaluated and keeps it so until the transaction ends.
-- name: HoldEvaluatedAlertRule :one
SELECT id FROM alert_rules
WHERE project_id = @project_id AND environment_id = @environment_id AND id = @id
  AND enabled AND updated_at = @updated_at
FOR SHARE;

-- name: MarkAlertRulesEvaluated :exec
UPDATE alert_rules AS rule
SET evaluated_at = @evaluated_at::timestamptz
FROM generate_subscripts(@ids::uuid[], 1) AS evaluated(position)
WHERE rule.project_id = @project_id
  AND rule.id = (@ids::uuid[])[evaluated.position]
  AND rule.updated_at = (@updated_ats::timestamptz[])[evaluated.position];

-- name: UpsertAlertState :exec
INSERT INTO alert_states (rule_id, service, status, since, clear_since, value, evaluated_at, incident_id)
VALUES (@rule_id, @service, @status, @since, sqlc.narg(clear_since), @value, @evaluated_at, sqlc.narg(incident_id))
ON CONFLICT (rule_id, service) DO UPDATE
SET status = EXCLUDED.status, since = EXCLUDED.since, clear_since = EXCLUDED.clear_since,
    value = EXCLUDED.value, evaluated_at = EXCLUDED.evaluated_at, incident_id = EXCLUDED.incident_id;

-- name: DeleteAlertState :exec
DELETE FROM alert_states WHERE rule_id = @rule_id AND service = @service;

-- name: DeleteAlertStates :exec
DELETE FROM alert_states WHERE rule_id = @rule_id;
