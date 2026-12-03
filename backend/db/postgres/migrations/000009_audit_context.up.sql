-- An audit entry answers who changed what, when, and from where. The request ID ties it to the
-- access log and traces; the client address and user agent identify the session's origin.
-- Entries written by commands outside HTTP (create-admin) leave them empty.
BEGIN;

ALTER TABLE audit_events
    ADD COLUMN request_id text,
    ADD COLUMN client_ip  text,
    ADD COLUMN user_agent text;

-- The audit trail is append-only: no statement may rewrite an entry. Retention still deletes
-- expired entries, and deleting a user may still clear actor_user_id through its foreign key.
CREATE FUNCTION audit_events_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.actor_user_id IS NULL
       AND (NEW.id, NEW.project_id, NEW.action, NEW.target_type, NEW.target_id, NEW.detail,
            NEW.created_at, NEW.request_id, NEW.client_ip, NEW.user_agent)
           IS NOT DISTINCT FROM
           (OLD.id, OLD.project_id, OLD.action, OLD.target_type, OLD.target_id, OLD.detail,
            OLD.created_at, OLD.request_id, OLD.client_ip, OLD.user_agent) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'audit_events is append-only' USING ERRCODE = 'insufficient_privilege';
END;
$$;

CREATE TRIGGER audit_events_append_only
    BEFORE UPDATE ON audit_events
    FOR EACH ROW EXECUTE FUNCTION audit_events_append_only();

COMMIT;
