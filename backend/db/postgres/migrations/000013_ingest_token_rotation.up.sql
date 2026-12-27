-- Rotation issues a new token under the same name while the old one keeps working for an agreed
-- overlap, so exporters can switch without losing telemetry. last_used_at shows whether they have.
BEGIN;

ALTER TABLE ingest_tokens
    ADD COLUMN last_used_at timestamptz,
    -- Deferred: the old row points at its successor before the successor is inserted.
    ADD COLUMN replaced_by  uuid REFERENCES ingest_tokens(id) DEFERRABLE INITIALLY DEFERRED;

-- A name belongs to one token at a time, not counting those already replaced.
ALTER TABLE ingest_tokens DROP CONSTRAINT ingest_tokens_project_id_name_key;
CREATE UNIQUE INDEX ingest_tokens_name_key ON ingest_tokens (project_id, name) WHERE replaced_by IS NULL;

COMMIT;
