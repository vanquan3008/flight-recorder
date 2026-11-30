-- Every sign-in deletes expired sessions by either lifetime; without this index the idle one scans
-- the whole table.
CREATE INDEX sessions_idle_idx ON sessions (expires_at);

-- The notification worker claims due deliveries in this order every poll. Only pending and sending
-- rows are indexed, so finished deliveries, the bulk of the table, cost nothing.
CREATE INDEX webhook_deliveries_due_idx
    ON webhook_deliveries (next_attempt_at, created_at, id)
    WHERE status IN ('pending', 'sending');

-- No query filters pending deliveries by project; the index above replaces it.
DROP INDEX webhook_deliveries_pending_idx;
