-- Rounds up to whole days, so going back never shortens a policy. The longest one is capped.
BEGIN;

ALTER TABLE projects DROP CONSTRAINT projects_telemetry_retention_hours_check;
ALTER TABLE projects RENAME COLUMN telemetry_retention_hours TO telemetry_retention_days;
UPDATE projects SET telemetry_retention_days = LEAST((telemetry_retention_days + 23) / 24, 106751)
WHERE telemetry_retention_days IS NOT NULL;
ALTER TABLE projects ADD CONSTRAINT projects_telemetry_retention_days_check
    CHECK (telemetry_retention_days BETWEEN 1 AND 106751);

COMMIT;
