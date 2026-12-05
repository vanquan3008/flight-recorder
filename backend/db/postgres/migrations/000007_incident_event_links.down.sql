BEGIN;

ALTER TABLE incident_occurrences
    ADD CONSTRAINT incident_occurrences_incident_id_event_id_key UNIQUE (incident_id, event_id);

CREATE TABLE incident_events (
    project_id   uuid NOT NULL,
    incident_id  uuid NOT NULL,
    event_id     uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (incident_id, event_id),
    FOREIGN KEY (project_id, incident_id) REFERENCES incidents(project_id, id) ON DELETE CASCADE
);

-- Every occurrence had a matching link before the table was dropped.
INSERT INTO incident_events (project_id, incident_id, event_id, created_at)
SELECT project_id, incident_id, event_id, created_at FROM incident_occurrences;

COMMIT;
