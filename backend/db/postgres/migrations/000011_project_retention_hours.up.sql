-- A project's telemetry retention counts whole hours, so a policy can be shorter than a day or fall
-- between two days. Existing policies keep their length. The limit is the longest whole number of
-- hours a Go duration holds.
BEGIN;

ALTER TABLE projects DROP CONSTRAINT projects_telemetry_retention_days_check;
ALTER TABLE projects RENAME COLUMN telemetry_retention_days TO telemetry_retention_hours;
UPDATE projects SET telemetry_retention_hours = telemetry_retention_hours * 24
WHERE telemetry_retention_hours IS NOT NULL;
ALTER TABLE projects ADD CONSTRAINT projects_telemetry_retention_hours_check
    CHECK (telemetry_retention_hours BETWEEN 1 AND 2562047);

COMMIT;
