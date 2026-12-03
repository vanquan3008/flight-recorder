-- Restores the empty envelope table. Envelopes written to ClickHouse are not copied back, and
-- without daily partitions every new row lands in events_default.
BEGIN;

CREATE TABLE events (
    id               uuid NOT NULL,
    project_id       uuid NOT NULL,
    environment_id   uuid NOT NULL,
    service_name     text NOT NULL,
    service_version  text,
    trace_id         text,
    span_id          text,
    parent_span_id   text,
    request_id       text,
    event_type       text NOT NULL,
    occurred_at      timestamptz NOT NULL,
    duration_ns      bigint CHECK (duration_ns IS NULL OR duration_ns >= 0),
    severity         text,
    status           text,
    http_status      integer CHECK (http_status IS NULL OR http_status BETWEEN 100 AND 599),
    operation        text,
    error_type       text,
    error_message    text,
    attributes       jsonb NOT NULL DEFAULT '{}'::jsonb,
    ingested_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id, occurred_at),
    FOREIGN KEY (project_id, environment_id) REFERENCES environments(project_id, id),
    CONSTRAINT events_attributes_object CHECK (jsonb_typeof(attributes) = 'object')
) PARTITION BY RANGE (occurred_at);

CREATE TABLE events_default PARTITION OF events DEFAULT;

COMMIT;
