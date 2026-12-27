-- Deletes every note and assignment.
BEGIN;

DROP TABLE IF EXISTS incident_activity;
DROP INDEX IF EXISTS incidents_assignee_idx;
ALTER TABLE incidents DROP COLUMN IF EXISTS assignee_user_id;

COMMIT;
