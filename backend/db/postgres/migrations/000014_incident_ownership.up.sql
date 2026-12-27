-- An incident can have an owner, and keeps what people wrote while working on it. Assignments and
-- notes share one table because they are read together, as the incident's activity.
BEGIN;

ALTER TABLE incidents ADD COLUMN assignee_user_id uuid REFERENCES users(id) ON DELETE SET NULL;

-- Serves "assigned to me" and the foreign key; most incidents have no assignee and cost nothing here.
CREATE INDEX incidents_assignee_idx
    ON incidents (assignee_user_id, project_id, environment_id, last_seen_at DESC)
    WHERE assignee_user_id IS NOT NULL;

CREATE TABLE incident_activity (
    id                uuid PRIMARY KEY,
    project_id        uuid NOT NULL,
    incident_id       uuid NOT NULL,
    kind              text NOT NULL,
    actor_user_id     uuid REFERENCES users(id) ON DELETE SET NULL,
    assignee_user_id  uuid REFERENCES users(id) ON DELETE SET NULL,  -- NULL on an 'assigned' row: unassigned
    body              text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL,
    FOREIGN KEY (project_id, incident_id) REFERENCES incidents(project_id, id) ON DELETE CASCADE,
    CONSTRAINT incident_activity_kind_check CHECK (kind IN ('note', 'assigned')),
    CONSTRAINT incident_activity_note_body CHECK (kind <> 'note' OR length(body) BETWEEN 1 AND 4000)
);

CREATE INDEX incident_activity_timeline_idx
    ON incident_activity (project_id, incident_id, created_at DESC, id DESC);

COMMIT;
