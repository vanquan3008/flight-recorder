# Configuration

The backend reads all of its settings from environment variables. This page explains where they are
loaded from, which source wins when the same setting appears more than once, and how variable names
map to settings.

## Sources

The backend reads at most one environment file:

- **From the repository root**, it reads `backend/.env`.
- **From the `backend` directory**, it reads `.env`.

The directory must contain `go.mod`. In any other working directory, the backend reads no file.

| Case | Behavior |
| --- | --- |
| The file is missing. | Allowed. Defaults and process variables apply. |
| The file is malformed. | Startup stops. The error names the file but does not show its contents. |

The file never changes the process environment.

## Precedence

Each setting is resolved on its own. The first source that defines it wins:

1. Process environment.
2. Environment file.
3. Built-in default.

A variable that is set counts as configured, even when its value is `false`, `0`, `0s`, or empty. An
empty value clears a string or a list. For a number, boolean, or duration, an empty value is an error.
Setting one variable changes only that setting. For example, `TRACEPILOT_QUEUE_WORKERS=16` leaves the
queue size, batch size, and timeouts at their defaults.

## Names and types

A variable name is `TRACEPILOT_` followed by the setting's path in upper case, joined with
underscores. The backend reads no other names. For example, `storage.retention.max_age` becomes `TRACEPILOT_STORAGE_RETENTION_MAX_AGE`.

| Type | Format |
| --- | --- |
| Duration | Go duration syntax: `250ms`, `30s`, `1h`, `168h` |
| Boolean | `true`, `false`, `1`, `0` |
| Integer | Base 10 |
| Byte size | Integer number of bytes |
| List | Comma-separated values; blank entries are ignored |
| Log level | `debug`, `info`, `warn`, or `error`, in any case |

An invalid value stops startup. The error names the setting and the variable that supplied it, but
not the value, so secrets do not end up in logs.

## Groups

| Group | Prefix | Owns |
| --- | --- | --- |
| `app` | `TRACEPILOT_APP_` | Production mode, shutdown deadline, and listener TLS |
| `http` | `TRACEPILOT_HTTP_` | API listener, CORS, trusted proxies, rate limits, query limits, and timeouts |
| `database` | `TRACEPILOT_DATABASE_` | PostgreSQL URL, pool, session timeouts, migrations, and partitions |
| `clickhouse` | `TRACEPILOT_CLICKHOUSE_` | ClickHouse native addresses, TLS, credentials, pool, timeouts, compression, and log partitioning |
| `auth` | `TRACEPILOT_AUTH_` | JWT secrets, token lifetimes, and cookies |
| `cache` | `TRACEPILOT_CACHE_` | Cache driver, Redis connection, TTLs, and capacities |
| `storage` | `TRACEPILOT_STORAGE_RETENTION_` | Retention ages, check interval, and delete batch size |
| `queue` | `TRACEPILOT_QUEUE_` | Queue capacity, byte budget, batch size, flush interval, timeouts, and workers for both pipelines |
| `ingestion` | `TRACEPILOT_INGESTION_` | OTLP listeners, default scope, payload and attribute limits, redaction, and authentication throttling |
| `observability` | `TRACEPILOT_OBSERVABILITY_` | Log level and log format |
| `replay` | `TRACEPILOT_REPLAY_` | Request replay switch, allowed hosts, and limits |
| `notifications` | `TRACEPILOT_NOTIFICATIONS_` | Webhook delivery switch, encryption key, polling, workers, and request timeout |

[`backend/.env.example`](../backend/.env.example) lists every setting with its default, grouped as
above. Defaults are defined once, in `backend/internal/config/defaults.go`, and a test fails when the
template misses a setting or names one that does not exist.

## Upgrading configuration names

Update stored environment files and process variables before upgrading if they use the previous names.
Copy values to the current names to preserve production checks, listener TLS, retention, and worker settings.

| Previous name or prefix | Current name or prefix |
| --- | --- |
| `TRACEPILOT_PRODUCTION` | `TRACEPILOT_APP_PRODUCTION` |
| `TRACEPILOT_SHUTDOWN_TIMEOUT` | `TRACEPILOT_APP_SHUTDOWN_TIMEOUT` |
| `TRACEPILOT_TLS_` | `TRACEPILOT_APP_TLS_` |
| `TRACEPILOT_LOG_LEVEL` | `TRACEPILOT_OBSERVABILITY_LOG_LEVEL` |
| `TRACEPILOT_RETENTION_` | `TRACEPILOT_STORAGE_RETENTION_` |
| Queue and batch settings under `TRACEPILOT_INGESTION_` | Corresponding `TRACEPILOT_QUEUE_` settings |
| `TRACEPILOT_APP_REPLAY_` | `TRACEPILOT_REPLAY_` |
| `TRACEPILOT_APP_NOTIFICATIONS_ENABLED` | `TRACEPILOT_NOTIFICATIONS_ENABLED` |
| `TRACEPILOT_WEBHOOK_` | `TRACEPILOT_NOTIFICATIONS_` |

## Production requirements

With `TRACEPILOT_APP_PRODUCTION=true`, startup fails unless every item below holds:

- `TRACEPILOT_AUTH_JWT_SECRET` and `TRACEPILOT_AUTH_INGEST_JWT_SECRET` are set and different.
- Each secret has at least 32 characters and is not a sample value from the repository.
- `TRACEPILOT_HTTP_METRICS_TOKEN` is not a sample value.
- The PostgreSQL URL uses `sslmode=require`, `verify-ca`, or `verify-full`, unless it points to a Unix
  socket.
- ClickHouse TLS is enabled (`TRACEPILOT_CLICKHOUSE_TLS_ENABLED=true`). The server certificate is always verified.

`migrate` loads `app.production` and the selected storage groups. `create-admin` loads
`app.production` and the `database` group. Settings outside these scopes do not block the commands.

## Log and workload budgets

- `TRACEPILOT_INGESTION_MAX_LOG_BODY_BYTES` defaults to 65536 and must be positive and no larger than `MAX_REQUEST_BYTES`. It bounds serialized JSON, including quotes and escapes. `MAX_ATTRIBUTE_VALUE_BYTES` independently defaults to 4096. Both HTTP and gRPC use these limits.
- A named project can use half (minimum one slot) of each receiver request pool, API query pool, event queue slot budget, and queue byte budget. Rejected temporary admission returns a retryable overload response. Idle project budget entries are removed.
- The ClickHouse client limits simultaneous reads to `max(1, MAX_CONNECTIONS / 4)`, shared by logs, traces, analytics, detection and retention. This reserves capacity for inserts. Keep the existing minimum `3 * QUEUE_WORKERS + 2`; mixed-scope event batches may schedule two scopes per worker. Budget the total pool across replicas.
- Log API pages end at the requested count or approximately 4 MiB. Always follow `next_cursor`, including when fewer records than `limit` are returned.
- Live Tail retains up to 100 recent matches and reconciles shared storage every five seconds. A gap or reconnect also requests reconciliation. It is a preview; historical pagination is the complete read path.

OTLP log partial-success messages and `tracepilot_rejected_records_total` distinguish `body_limit`, `record_limit`, and `validation`; storage-invalid records retain the `invalid` metric reason. These are fixed labels and do not include telemetry values.
