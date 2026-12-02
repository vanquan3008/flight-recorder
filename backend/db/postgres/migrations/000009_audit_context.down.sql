BEGIN;

DROP TRIGGER IF EXISTS audit_events_append_only ON audit_events;
DROP FUNCTION IF EXISTS audit_events_append_only();

ALTER TABLE audit_events
    DROP COLUMN IF EXISTS request_id,
    DROP COLUMN IF EXISTS client_ip,
    DROP COLUMN IF EXISTS user_agent;

COMMIT;
