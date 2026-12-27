-- Alert rules are conditions people set on a service's requests or on its silence. alert_states holds
-- one row per service that meets a rule's condition now; a service within its limits has none.
BEGIN;

CREATE TABLE alert_rules (
    id              uuid PRIMARY KEY,
    project_id      uuid NOT NULL,
    environment_id  uuid NOT NULL,
    name            text NOT NULL,
    service         text NOT NULL,          -- empty watches every service
    metric          text NOT NULL,
    threshold       double precision NOT NULL,
    window_minutes  integer NOT NULL,
    for_minutes     integer NOT NULL,
    min_requests    integer NOT NULL,
    severity        text NOT NULL,
    enabled         boolean NOT NULL,
    snoozed_until   timestamptz,
    evaluated_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (project_id, environment_id) REFERENCES environments(project_id, id) ON DELETE CASCADE,
    CONSTRAINT alert_rules_name_key UNIQUE (project_id, environment_id, name),
    CONSTRAINT alert_rules_name_length CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    CONSTRAINT alert_rules_metric_check CHECK (metric IN ('error_rate', 'latency_p95', 'no_data')),
    CONSTRAINT alert_rules_severity_check CHECK (severity IN ('ERROR', 'CRITICAL')),
    CONSTRAINT alert_rules_window_check CHECK (window_minutes IN (1, 5, 10, 15, 30, 60)),
    CONSTRAINT alert_rules_for_check CHECK (for_minutes BETWEEN 0 AND 60),
    CONSTRAINT alert_rules_min_requests_check CHECK (min_requests >= 0),
    CONSTRAINT alert_rules_no_data_service CHECK (metric <> 'no_data' OR service <> '')
);

CREATE TABLE alert_states (
    rule_id       uuid NOT NULL REFERENCES alert_rules(id) ON DELETE CASCADE,
    service       text NOT NULL,
    status        text NOT NULL,
    since         timestamptz NOT NULL,
    clear_since   timestamptz,
    value         double precision NOT NULL,
    evaluated_at  timestamptz NOT NULL,
    incident_id   uuid,                     -- the incident it opened; retention may have removed it
    PRIMARY KEY (rule_id, service),
    CONSTRAINT alert_states_status_check CHECK (status IN ('pending', 'firing'))
);

COMMIT;
