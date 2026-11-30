CREATE INDEX webhook_deliveries_pending_idx
    ON webhook_deliveries (project_id, next_attempt_at)
    WHERE status = 'pending';
DROP INDEX IF EXISTS webhook_deliveries_due_idx;
DROP INDEX IF EXISTS sessions_idle_idx;
