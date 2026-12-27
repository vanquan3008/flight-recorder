-- A project's telemetry retention counts whole hours, so a policy can be shorter than a day or fall
-- between two days. Existing policies keep their length. The limit is the longest whole number of
-- hours a Go duration holds.
BEGIN;

-- The feature branch used version 11 for retention, while develop used it for replay.
-- Complete either upgrade path without converting an hours policy a second time.
ALTER TABLE replay_executions ADD COLUMN IF NOT EXISTS command_hash text NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN IF NOT EXISTS telemetry_retention_hours integer;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = current_schema() AND table_name = 'projects'
                 AND column_name = 'telemetry_retention_days') THEN
        UPDATE projects SET telemetry_retention_hours = telemetry_retention_days * 24
        WHERE telemetry_retention_days IS NOT NULL;
    END IF;
END $$;

ALTER TABLE projects DROP COLUMN IF EXISTS telemetry_retention_days;
ALTER TABLE projects DROP CONSTRAINT IF EXISTS projects_telemetry_retention_hours_check;
ALTER TABLE projects ADD CONSTRAINT projects_telemetry_retention_hours_check
    CHECK (telemetry_retention_hours BETWEEN 1 AND 2562047);

COMMIT;
