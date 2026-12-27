-- The backup job reports each successful run here, so /metrics can tell when backups stop.
CREATE TABLE backup_heartbeats (
    store       text NOT NULL,
    kind        text NOT NULL,
    finished_at timestamptz NOT NULL DEFAULT now(),
    size_bytes  bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (store, kind),
    CONSTRAINT backup_heartbeats_store_check CHECK (store IN ('postgres', 'clickhouse')),
    CONSTRAINT backup_heartbeats_kind_check CHECK (kind IN ('wal', 'base', 'full', 'increment')),
    CONSTRAINT backup_heartbeats_size_check CHECK (size_bytes >= 0)
);
