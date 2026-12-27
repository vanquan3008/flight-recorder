-- Replaced tokens share their successor's name, which the earlier schema forbids, so they are renamed.
-- They still work until they expire.
BEGIN;

UPDATE ingest_tokens SET name = left(name, 50) || '-' || left(id::text, 13) WHERE replaced_by IS NOT NULL;
DROP INDEX ingest_tokens_name_key;
ALTER TABLE ingest_tokens ADD CONSTRAINT ingest_tokens_project_id_name_key UNIQUE (project_id, name);
ALTER TABLE ingest_tokens DROP COLUMN replaced_by, DROP COLUMN last_used_at;

COMMIT;
