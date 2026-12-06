-- An issue is one failure, identified by its fingerprint, for as long as it keeps happening.
-- Incidents still open per burst of occurrences and point at their issue. Issues start empty:
-- incidents recorded before this migration keep no issue.
BEGIN;

CREATE TABLE issues (
    id                uuid PRIMARY KEY,
    project_id        uuid NOT NULL,
    environment_id    uuid NOT NULL,
    fingerprint       text NOT NULL,
    primary_service   text NOT NULL,
    title             text NOT NULL,
    error_type        text,
    error_message     text,
    status            text NOT NULL,
    first_seen_at     timestamptz NOT NULL,
    last_seen_at      timestamptz NOT NULL,
    occurrence_count  bigint NOT NULL CHECK (occurrence_count > 0),
    first_release     text,
    last_release      text,
    resolved_at       timestamptz,
    regressed_at      timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, environment_id) REFERENCES environments(project_id, id),
    UNIQUE (project_id, environment_id, fingerprint),
    UNIQUE (project_id, id),
    CONSTRAINT issues_time_order CHECK (last_seen_at >= first_seen_at),
    CONSTRAINT issues_status_check CHECK (status IN ('UNRESOLVED', 'RESOLVED', 'IGNORED', 'REGRESSED'))
);

CREATE INDEX issues_browse_idx
    ON issues (project_id, environment_id, last_seen_at DESC, id DESC);

ALTER TABLE incidents
    ADD COLUMN issue_id uuid,
    ADD FOREIGN KEY (project_id, issue_id) REFERENCES issues(project_id, id);

CREATE INDEX incidents_issue_idx
    ON incidents (project_id, issue_id) WHERE issue_id IS NOT NULL;

COMMIT;
