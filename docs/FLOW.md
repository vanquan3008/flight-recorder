# TracePilot application flow and reference

[Quick start](../README.md#quick-start) · [Diagrams and source index](diagrams.html#source-map) · [Postman collection](tracepilot.postman_collection.json) · [Release checklist](ROADMAP.md#release-gates)

Sections 1–10 correspond to the numbered diagrams. Open the HTML file in a browser with network access to load the diagram renderer.

| Task | Sections |
| --- | --- |
| Start the application | [Overview](#1-overview) · [Startup and shutdown](#2-startup-and-shutdown) · [Accounts, sign-in, and refresh](#3-accounts-sign-in-and-refresh) |
| Follow a request | [API authentication and authorization](#4-api-authentication-and-authorization) · [OTLP ingestion](#5-otlp-ingestion) · [Incident lifecycle](#6-incident-lifecycle) |
| Investigate incidents | [Anomaly detection and root cause analysis](#7-anomaly-detection-and-root-cause-analysis) · [Ingest tokens](#8-ingest-tokens) · [Webhooks and the outbox](#9-webhooks-and-the-outbox) |
| Operate the console | [Partitioning and retention](#10-partitioning-and-retention) · [Live telemetry and Trace Waterfall](#11-live-telemetry-and-trace-waterfall) · [Known limits](#12-known-limits) |
| Look up implementation details | [Configuration](#configuration) · [Storage packages](#application-structure) · [HTTP API](#http-api-architecture) |
| Diagnose or extend the service | [Connection budgets](#log-and-workload-budgets) · [OTLP responses](#ingestion-contract) · [Adding an endpoint](#adding-an-endpoint) |

## 1. Overview

### Audit baseline: current write, read and live paths

Reviewed on 2026-12-13 at `d680b84`. Solid arrows below describe implementation. Planned additions are in the separate target diagram; no source behavior changed during this documentation update. Follow the [27-item checklist](audit/MASTER_CHECKLIST.md#checklist-triển-khai), [query plan](audit/QUERY_SCALABILITY.md), and [interactive diagrams](diagrams.html#audit-current).

```mermaid
flowchart TB
  SDK["SDK / Collector"] --> AUTH["OTLP auth, admission, normalize, redact"]
  AUTH --> EQ["Event pipeline: slots + bytes + project budgets"]
  AUTH --> MQ["Separate metrics pipeline"]
  EQ --> WRITE["Logs and spans in parallel; each followed by failure events"]
  WRITE --> CH[("ClickHouse: raw telemetry, failure events, index, rollup")]
  WRITE --> PGWRITE["After CH success: incident / issue / occurrence / outbox transaction"]
  PGWRITE --> PG[("PostgreSQL: identity and application state")]
  MQ --> CH
  EQ -->|"storage callback succeeds"| ACK["Request ACK after all required writes succeed"]
  EQ -->|"persisted events only"| HUB["onPersist: process-local live hub"]
  HUB --> SSE["Scoped SSE on the same replica"]
  UI["React console"] --> GUARD["Account + scope lookup before handler gates"]
  GUARD --> META["Metadata handlers"]
  GUARD --> QUERY["Retention-aware telemetry query service"]
  META --> PG
  QUERY --> CH
  SSE --> UI
  UI --> POLL["Live logs: REST reconciliation every 5s, latest 100 matches"]
  POLL --> QUERY
  CH --> DET["Rollup refresh + heuristic detection under PG lease"]
  DET --> PG
```

Only failure candidates require the PostgreSQL incident transaction; healthy logs/spans and metrics do not. There is no atomic transaction across ClickHouse and PostgreSQL (TP-016). Live logs can recover a bounded preview through shared-store polling; the SSE event itself remains local, and live incident alerts have no equivalent periodic backfill in their provider (TP-013/014). Polling does not guarantee every event between requests.

### Target architecture: planned work, not deployed behavior

```mermaid
flowchart LR
  UI["Console"] -.-> EDGE["TP-004/005: pre-auth gate + separate metadata/analytics budgets"]
  EDGE -.-> PG[("PostgreSQL")]
  EDGE -.-> READ["TP-006–012: budgeted queries, correct series, bounded graphs/top-N"]
  READ -.-> CH[("ClickHouse")]
  CH -.-> RECON["TP-016: bounded reconciliation of missing incident metadata"]
  RECON -.-> PG
  ING["Committed telemetry from any replica"] -.-> BUS["TP-013/014: shared fanout if required; gap/replay contract"]
  BUS -.-> UI
  PG -.-> REV["TP-001–003: session policy and bounded cross-replica revocation"]
  REV -.-> EDGE
  CH -.-> REC["TP-019/020/026: capacity, monitoring, backup and restore evidence"]
  PG -.-> REC
```

Dashed edges are proposed work. Shared fanout is required only for a full cross-replica live-event contract; a documented bounded preview can retain REST reconciliation. Choose the contract before selecting a broker. Keep the modular monolith until measurements justify process separation.

- Your application sends OTLP data over gRPC (`:4317`) or HTTP (`:4318`) with an **ingest token**.
- The receiver authenticates and normalizes the data, then sends it to a bounded pipeline that writes
  batches by scope. ClickHouse stores every log, span, and metric point and serves every telemetry
  read, rollup, and anomaly signal. PostgreSQL keeps only management, authentication, and incident data.
- When a failed span or an error log triggers an incident, ClickHouse also stores its normalized
  failure fields in `tracepilot_failure_events`. PostgreSQL stores only the link (`event_id`,
  `occurred_at`) with the incident, evidence, occurrence, and outbox entries in one transaction.
  Acknowledgment waits for both ClickHouse writes to flush and for that transaction to succeed.
- Background workers detect anomalies every minute, send webhooks, and remove expired data.
- The **console** calls the REST API at `/api/v1` on `:8080` with an access token.
- The console keeps the project and environment in the URL and sends them in `X-Project-ID` and
  `X-Environment`. Both selectors use the same popover. Use the keyboard or pointer to navigate, then
  confirm the new scope. Esc, Tab, and clicking outside close the menu. The menu stays anchored to the
  button and within the viewport.
- On phones (below 768px) the header is one row with a scope chip that opens the project and
  environment choices in a bottom sheet. A bottom bar links Overview, Traces, Logs, and Incidents, and
  its More sheet holds the other sections, the theme, and sign-out. Sheets trap focus and close on Esc
  or the backdrop. Tables become cards, log rows stack their fields, and the log explorer keeps search
  inline while service, trace, and span filters move into a sheet. Phone-only controls render only at
  that width, so screen readers and tests never meet two copies of the navigation.
- Changing scope clears query caches, remounts the page, and discards the previous Live Tail buffer.
  Page links retain the scope and time range. A drill-down with explicit `from/to` keeps that absolute
  range through search and browser Back navigation.

## 2. Startup and shutdown

### Container deployment

`deploy/compose.yaml` runs the application against external PostgreSQL and ClickHouse services. Compose
reads `backend/.env` and `frontend/.env` using paths relative to `deploy/`. Create `certs/` in advance
and use it for public CA certificates. The `migrate-postgres` and `migrate-clickhouse` services run `migrate postgres up` and `migrate clickhouse up` with the backend image
and its health check disabled. Exit code 0 allows the backend to start. The console starts when the
backend is healthy. `up --wait` waits for these conditions before returning successfully.

The stack enforces production validation and disables both auto-migration flags for `serve`, leaving
schema updates to the two migration jobs. Container and network names are scoped to the Compose project,
and service DNS names stay stable. Ports bind to loopback and host nginx terminates HTTPS. The
filesystem is read-only, with tmpfs for rendered nginx configuration and temporary files. Containers
have a 60-second stop grace period.

For an upgrade, pause exporters, stop the backend and let it drain, back up both databases, then run the
new image's migrations before starting the application. Readiness and retries handle database failures
after the initial startup checks.

For each setting, the process environment takes precedence over `backend/.env` and built-in defaults.
`serve` loads and validates all groups. The event and metric pipelines use the same `TRACEPILOT_QUEUE_*`
settings. See [Configuration](#configuration) for names and types.

### Backend lifecycle

Before starting a new version, run `migrate postgres up` and `migrate clickhouse up`. Each upgrades its database under its own advisory lock or journal before starting the application. Because the databases have separate transactions, a failed step leaves the other store untouched. `make start` and `make dev` run `migrate-postgres` and `migrate-clickhouse` before `serve`, including when Make runs in parallel.

`serve` reads two independent flags from `backend/.env`. `TRACEPILOT_DATABASE_AUTO_MIGRATE` applies to
PostgreSQL and `TRACEPILOT_CLICKHOUSE_AUTO_MIGRATE` applies to ClickHouse. Both default to false. An
enabled flag runs that database's migrations before starting listeners or workers. A migration error
stops startup. Runtime requires both databases. Raw log storage depends on ClickHouse.

PostgreSQL limits lock waits to `DATABASE_MIGRATION_LOCK_TIMEOUT` (10 seconds) and each migration
statement to `DATABASE_MIGRATION_STATEMENT_TIMEOUT` (5 minutes). The migration connection uses
`DATABASE_CONNECT_TIMEOUT` by default, with `connect_timeout` in the URL taking precedence. ClickHouse
requests use their configured timeout. PostgreSQL cancellation takes effect between files and an active
statement may run until its timeout.

Individual CLI entry points, `migrate_postgres.go` and `migrate_clickhouse.go`, validate their own
commands, load the settings for their respective database, and enforce its production TLS policy. These
commands use `backend/.env` and can run independently of the other database or application settings.
They call `storage/postgres/migrations.RunWithConfig` and `storage/clickhouse.RunMigration`. Startup
auto-migration in `cmd/tracepilot.openDatabases` calls the same runner when that database's flag is enabled.

`storage/postgres/migrations.Run` holds the advisory lock for every `up` and `down` operation, including
creation of the journal. Callers rely on that lock. `status` and `version` are read-only and skip the
mutation lock. The CLI shares helpers for configuration, shutdown signals, and logging. The status
helper computes the target and pending versions from the selected history. Each storage adapter owns its
migration state and versions, and architecture tests enforce their independence. Cross-database data
transfers are outside the migration CLI.

The two migration managers run independently from `cmd/tracepilot` (`migrate postgres ...` and `migrate clickhouse ...`), each requiring only its own database credentials. All commands log JSON through `log/slog` with
`service.name` and `service.version`. `serve` applies `TRACEPILOT_OBSERVABILITY_LOG_LEVEL`. The `config` package returns errors
for the calling command to log once. [Configuration](#configuration) describes how settings load.

The ClickHouse baseline targets fresh databases. `000001` creates `tracepilot_log_records`, `000002`
`tracepilot_spans`, `000003` the `tracepilot_trace_index` table, `000004` the materialized view that
fills it with each trace's time range, and `000005` `tracepilot_metric_points`. `000006` creates the
`tracepilot_span_minutes` rollups, `000007` and `000008` the `tracepilot_span_minute_marks` table and
the materialized view that stamps each minute when its spans arrive, and `000009` the
`tracepilot_span_minute_done` table that records when each minute's rollup was computed. The tables are
partitioned by week (Monday UTC). Spans store the endpoint, request failure, and dependency type and
name that the span rules in `domain/telemetry` derive at insert; metric points store their series ID.
`000014` creates `tracepilot_failure_events`, the failing spans and logs that incidents link to, with the
service, trace ID, event type, operation, error type and message, and HTTP status the ingest normalizer
derived. It is sorted by scope and time, so an incident timeline page reads it by event ID within the
page's time range.

Logs are sorted by scope, time, and event ID. `000016`–`000019` re-key the table from the first layout, which ordered by service before time and made every page read the whole window. Copying runs under `TRACEPILOT_CLICKHOUSE_MIGRATION_TIMEOUT`; until it finishes, reads see only logs written since the exchange.

The metric point sort key starts with the scope and `toStartOfHour(occurred_at)`. Queries include the corresponding hour bounds so ClickHouse can skip unrelated ranges. Review [schema migrations](../README.md#schema-migrations) for disk requirements and visibility during the table copy.

Every ClickHouse telemetry table follows the OpenTelemetry ClickHouse exporter layout. Resource, scope,
and record attributes are `Map(LowCardinality(String), String)` columns with bloom-filter indexes on
their keys and values. String values are stored as they are, other values as JSON, and null as an
empty string, so API responses return attribute values as strings. A string log body is stored as
plain text, and other bodies as JSON with `body_is_json` set. Log records also keep the resource and
scope schema URLs and the dropped attribute count. Readiness checks the columns of the current log,
span, trace index, and metric tables. It also checks the rollup tables and the materialized views that
populate the trace index and mark minutes for rollup refresh.

The binary embeds SQL from `backend/db/postgres/migrations` and `backend/db/clickhouse/migrations`. Each
database derives its target version from its own migration files and history. The PostgreSQL baseline
`000001_init.up.sql` creates the management, authentication, incident, webhook, and replay tables and
the daily-partitioned `events` table of incident envelopes, which `000008` drops, in a single transaction. Before applying `000002` or `000004`, review the [data loss warning](../README.md#schema-migrations). Migration `000003_project_retention` adds the optional project override. `000005_single_platform_admin`
adds a partial unique index so at most one account can be the super administrator. `000006_query_indexes`
indexes the idle session lifetime that every sign-in cleans up, and replaces the pending-delivery index with
one ordered the way the notification worker claims pending and sending deliveries.
`000007_incident_event_links` drops `incident_events`, which duplicated `incident_occurrences`, after
copying any link that earlier releases wrote without an occurrence, and drops the redundant
`(incident_id, event_id)` unique index. Its down migration refills `incident_events` from the occurrences.
`000008_drop_incident_envelopes` drops `events` with all its daily partitions: incident timelines read
event details from ClickHouse, and PostgreSQL keeps only administration and incident workflow.
Envelopes are not copied, so occurrences recorded before the upgrade show only the incident's shared fields.
`000009_audit_context` adds the request ID, client address, and user agent to `audit_events` and a
trigger that rejects any update, so the trail is append-only.
`000011_replay_idempotency` adds a command hash to replay executions.
`000012_alert_rules` adds `alert_rules` and `alert_states`. Its down migration deletes every rule; incidents stay.
`000013_ingest_token_rotation` adds `last_used_at` and `replaced_by` to `ingest_tokens`, and keeps names unique only
among tokens that have not been replaced. Its down migration renames replaced tokens, which still work until they expire.
`000014_incident_ownership` adds the incident assignee and `incident_activity`. Its down migration deletes every note and assignment.
`000015_backup_heartbeats` adds the table the [backup job](../deploy/backup/README.md) reports to.
`000016_mfa` adds the two-step sign-in columns and recovery codes. Its down migration turns two-step sign-in off for everyone.
`000017_project_retention_hours` converts retention from days to hours. Installations that already used version 11 for hourly retention keep their policies and gain the replay command hash. Rolling back rounds up to whole days.
Review the down SQL before rollback. Recreating a dropped table does not restore its rows. The baseline has no down SQL, so a baseline rollback is
rejected before journal or table changes. Add changes under a new ID and leave applied files intact.

`migrate postgres status` and `migrate clickhouse status` read the current version, target, dirty state,
and pending versions without creating metadata. PostgreSQL uses `schema_migrations`. The ClickHouse
journal, `tracepilot_schema_migrations`, records a dirty entry before DDL and a clean entry after
success. A clean entry takes precedence for the same version. A failure or disconnect can leave a dirty
entry. Inspect and repair the schema before retrying. Dirty-state recovery is a manual operation.

Each ClickHouse migration creates its table only if it is missing, so a rerun after a lost journal
keeps existing rows. Each command (`migrate postgres ...` and `migrate clickhouse ...`) validates only its own database configuration. Coordinate a
single updater for non-idempotent ClickHouse DDL, which runs without a migration lock. The consolidated
PostgreSQL baseline targets fresh databases, and `000002` and `000004` bring databases from earlier
releases to the same tables. Keep the published history append-only. Embedded SQL removes the need for a runtime SQL path
setting.

The database-first workflow is to add a migration, update named queries in `backend/db/queries`,
regenerate sqlc from the same migration history, update storage code, and run integration tests against
a disposable database. `db/external` describes migration-tool metadata for sqlc. PostgreSQL enforces
incident status and severity as well as nonempty, one-dimensional webhook subscriptions with supported
events. The constraints also apply to imports and direct SQL writes. A constraint migration rejects
invalid existing rows and leaves any data repair or dirty-journal recovery to the operator.

The server starts in this order:

1. Load defaults, then `backend/.env`, then environment variables. Invalid configuration returns exit
   code 2. Other startup failures return exit code 1.
2. If `TRACEPILOT_AUTH_JWT_SECRET` is missing, generate a random development key and warn. Production
   validation requires a configured key in step 1.
3. Run enabled auto-migrations, PostgreSQL first and ClickHouse second. Open one shared PostgreSQL pool
   and one shared ClickHouse native protocol connection pool. The PostgreSQL pool defaults to 2–20 connections and a
   5-second connect timeout. A URL `connect_timeout` takes precedence. Connection lifetimes have 10%
   jitter to stagger replacement. The minimum connection budget accounts for event and metric workers,
   plus two connections. Pooled sessions set `jit=off`, because LLVM compilation costs more than the
   short incident and management queries it would speed up. A URL `jit` parameter takes precedence.
4. Check both databases concurrently under the longer of `DATABASE_CONNECT_TIMEOUT` and
   `CLICKHOUSE_REQUEST_TIMEOUT` (10 seconds by default). PostgreSQL checks the embedded target version
   and clean state through the runtime pool. ClickHouse checks the version, dirty state, telemetry
   columns, rollup tables, and both materialized views. A failure cancels the other check and closes
   both clients. Databases with auto-migration disabled must be migrated in advance with an individual
   Databases with auto-migration disabled must be migrated in advance with `migrate postgres up` and `migrate clickhouse up`.
   Projects and environments are created through the console or API. Readiness checks both stores concurrently under a shared 2-second deadline. The PostgreSQL
   version query also verifies connectivity. A ClickHouse outage causes readiness to fail.
5. Set up replay if enabled, metrics, the events and metrics pipelines, the OTLP receiver, and the API.
6. Run the API and OTLP receiver concurrently. The process stops if either core component stops or
   fails. Detection, optional webhook delivery, and configured retention workers
   restart with backoff on failure.

Every ClickHouse statement runs under `CLICKHOUSE_REQUEST_TIMEOUT`. A buffered query result is
limited to 32 MiB by the server and fails instead of being truncated; trace pages and metric
detection stream rows. Errors keep the ClickHouse exception code and drop the server message.
`/metrics` reports Go/process runtime stats, ClickHouse operations, latency, inserted rows, and pool connections, alongside PostgreSQL readiness, operations, latency, and pool saturation.

Shutdown begins on SIGINT, SIGTERM, or failure of a core component. Listeners stop accepting traffic and
wait for requests. The events and metrics pipelines then drain concurrently within `shutdown_timeout`
(15 seconds), followed by the ClickHouse connection pool and PostgreSQL pool closing. Allow a container stop
grace period of at least 35 seconds. Exporters retry unacknowledged data.

## 3. Accounts, sign-in, and refresh

- **Super administrator.** There is exactly one. TracePilot never creates accounts automatically. After
  migration, in development or production, run `create-admin --email ... --name ... --password-stdin`
  once to create it.
  - The command connects only to PostgreSQL and checks production TLS and schema readiness.
  - It reads a single password line from stdin, applies the API's password rules, and keeps the
    password out of arguments and logs.
  - It hashes the password with PBKDF2-SHA256 and writes the account and its `user.created` audit
    entry in one transaction.
  - It succeeds only once. With a super administrator present, it exits with code 1 for any email.
    The `users_single_platform_admin` index refuses a second one even when two commands run at the
    same time.
  - The super administrator cannot be disabled, and the API cannot grant or remove the role. Requests
    that send `platform_admin` to `POST /api/v1/users` or `PATCH /api/v1/users/{id}` are rejected.
- **Accounts.** There is no self registration. The super administrator creates every account in
  **Settings → Accounts** (`POST /api/v1/users`) with a temporary password. Until the person replaces
  it, only `/auth/me` and `/auth/password` answer. Project owners and admins grant access in
  **Settings → Members**. Passwords must be 12–256 characters.
- **Sign-in.** Limits apply per IP and allow ten attempts per email during the configured window, across
  every replica that shares a Redis cache ([rate limits](#rate-limits)).
  Unknown emails and wrong passwords get the same message and take the same time to check. On success,
  the server creates a refresh session, sets the `tp_refresh` cookie (`HttpOnly`, `SameSite=Strict`,
  path `/api/v1/auth`), and returns the project list and an **access token** (HS256 JWT, valid for 15
  minutes). The session and its `session.started` audit entry commit together. A refused sign-in records
  `session.denied` with the account's ID, or `unknown` when the address belongs to no account. The typed
  address is never stored, because people sometimes type a password there. Both cases write one row, so
  the answer takes the same time.
- **Two-step sign-in.** An account can add a second step in **Settings → Security**: after the password, sign-in asks
  for the 6-digit code of an authenticator app (TOTP, RFC 6238). `POST /auth/mfa/setup` takes the password again and
  returns a secret once; `POST /auth/mfa/enable` confirms it with a code and returns eight single-use recovery codes
  once; `POST /auth/mfa/disable` takes the password and a code. Sign-in then answers 401 `MFA_REQUIRED` to a correct
  password without a code, and takes the code in the same request as `code`. A wrong code answers 401
  `INVALID_MFA_CODE` and is audited as a refused sign-in with `reason: second_factor`, which tells a known password
  from a wrong one. A code works once, and the codes of the 30-second steps before and after the current one are
  accepted for clocks that differ; spaces in a code are ignored. Five wrong codes in a row lock the second step of
  that account for 15 minutes (429 `MFA_LOCKED` with `Retry-After`), whichever replica they reach; a right code
  starts the count again. That leaves somebody who has the password about one chance in 700 a day of guessing a
  code, and lets them keep the owner out while they try, which the audit trail shows. A setup key that is not
  confirmed within 15 minutes stops working. The secret is stored encrypted with a key derived from `TRACEPILOT_AUTH_JWT_SECRET`; after
  that secret rotates, a secret is re-encrypted at its account's next sign-in while the previous one is still
  configured. Without the key that sealed it, sign-in with a code answers 409 `MFA_RESET_REQUIRED`; a recovery code
  still works. Recovery codes carry 80 bits and are stored as digests. `TRACEPILOT_AUTH_REQUIRE_MFA` is `off`, `admins`, or `all`: an account
  the policy covers gets 403 `MFA_SETUP_REQUIRED` everywhere except its own password and two-step settings until it
  turns two-step sign-in on, and cannot turn it off. The super administrator resets somebody else's lost device, or
  a setup they never finished, with `DELETE /api/v1/users/{id}/mfa`; their own comes off only with their password
  and a code. Project owners do not see who uses two-step sign-in: only the account itself and the super
  administrator do. Turning it on, off, or resetting it is audited. Sessions opened before it was
  turned on stay signed in. There is no QR code: the console shows the key to type, and a link that opens an
  authenticator on the same device.
- The HTTP handler decodes the request, applies rate limits, and calls
  `application/session.Authenticate` through a credential reader interface. The use case normalizes the
  email, verifies the password, and rejects locked accounts. It returns database errors separately from
  credential failures. The HTTP layer owns JWT issuance, cookies, and the response contract.
- The browser keeps the **access token** in memory. When the API returns `TOKEN_EXPIRED`, the console
  calls `/auth/refresh` with `X-TracePilot-Refresh` and retries the original request. Refresh rotates
  the token and rejects reuse of the old token. Tabs share the cookie, so they refresh one at a time
  under the `tracepilot-refresh` Web Lock and each sends the cookie set by the previous refresh. A
  failed refresh returns 401 without clearing the cookie, because a concurrent request may already have
  replaced it. Only sign-out clears it. Sessions expire after seven days of inactivity or 30 days total.
- **Password changes and account locks.** The transaction advances `tokens_valid_after` by at least one
  microsecond. The access JWT carries this value in `tp_ver`, and REST and SSE require an exact match.
  Revocation works even if issuance and revocation occur in the same second or the application clock
  runs slow. Refresh and sign-in read the current version. A token without `tp_ver` only works until the account’s first revocation. Accounts created by an admin with a temporary
  password can call only `/auth/me` and `/auth/password` until changing it.
- `application/session.ChangePassword` verifies the current password, rejects reuse, and calls storage
  to change the password and revoke sessions and tokens in one transaction. It preserves the current
  browser session if a refresh cookie is present. The handler reloads the account and returns the
  session view and a new JWT.
- The JWT issued after a password change uses the same configured issuer, audience, and TTL as sign-in
  and refresh.

## 4. API authentication and authorization

### Rate limits

A client may send `TRACEPILOT_HTTP_RATE_LIMIT_REQUESTS` reads, `..._AUTH_REQUESTS` sign-in, token, and account
requests, and `..._REPLAY_REQUESTS` replays per `TRACEPILOT_HTTP_RATE_LIMIT_WINDOW`. A refused request gets 429 with
`Retry-After`.

Each process counts first in memory, so a client it already refuses costs nothing more. With a Redis cache, an
allowed request is then counted in Redis as well, and the limit holds across replicas. That adds one round trip,
cut off after 100 ms. If Redis is slow or down, the process uses its own count until the cache's circuit breaker
closes again: the limit then applies per replica, and no request fails because of it. Redis sees only a hash of the
client, never an address or email. The windows are fixed, so a client can send up to two limits around the
boundary of two windows. The limit on failed OTLP authentication stays per process.

### Request steps

In order, the request passes through request ID, security headers, metrics, rate limits for `query`,
`auth`, and `replay`, access logging, CORS, panic recovery, body limits, and the router.

The router enforces the **scope** declared in the route table.

1. Missing or invalid tokens return 401. Expired tokens return `TOKEN_EXPIRED`.
2. The router reads the account from the database. A missing or locked account or a token issued before
   `tokens_valid_after` returns 401.
3. A temporary password on a route that requires a password change returns 403
   `PASSWORD_CHANGE_REQUIRED`.
4. The `session` scope is available to signed-in users. The `platform` scope requires a super admin.
5. Project routes take the project ID or slug from the path or `X-Project-ID` and cache it in memory for
   30 seconds. Missing and inaccessible projects both return 403 to prevent enumerating names.
6. A super admin is an owner on every project. Other roles come from `project_members` on each project request.
   All replicas recheck membership after revocation. The `user` role grants `read, write`. The `owner`
   role also grants `replay, admin`. Insufficient scope returns 403.
7. Resolve the environment from `X-Environment`, defaulting to the first environment and caching for 30
   seconds. An invalid environment returns 400.
8. Wait up to 500 ms for a slot from the route's gate, then run the handler. Log reads (`/logs`,
   `/logs/{eventID}`, and `/traces/{traceID}/logs`) run on ClickHouse and use their own
   `MAX_CONCURRENT_LOG_QUERIES` slots (8 by default), so they never queue behind trace, topology, or
   performance queries. Other routes share `MAX_CONCURRENT_QUERIES` (4 by default). The 20-second deadline starts before
   step 2, so account and environment lookups that wait for a pooled connection also end with 504.
   An exhausted slot wait returns 503. An exceeded query deadline returns 504. Public authentication routes under `/auth/*` use
   16 dedicated slots, so telemetry queries cannot exhaust their budget. Prometheus reports wait times
   and active slots per gate (`query`, `logs`, `auth`, `export`) in `tracepilot_concurrency_gate_*` and authentication cache activity in
   `tracepilot_auth_cache_requests_total`.

## 5. OTLP ingestion

1. Accept an HTTP or gRPC request. Read `Authorization: Bearer <ingest token>` and `X-Environment` (gRPC
   metadata `x-environment`).
2. Check the authentication failure tracker. A client past `AUTH_FAILURE_LIMIT` for the window receives
   429 before any database lookup. gRPC answers `RESOURCE_EXHAUSTED` with a `RetryInfo` delay, so
   exporters retry instead of dropping the data.
3. Verify the token signature, issuer, audience, `ingest` type, and expiration. Look up `ingest_tokens`
   through a 30-second memory cache that is invalidated on revocation. An invalid token returns 401. A
   database error returns 503 so the exporter can retry.
4. Resolve the project and environment through `scopeCatalog`, cached for 30 seconds. An unknown
   environment is rejected.
5. gRPC allows up to `MAX_CONCURRENT_REQUESTS` streams per connection. Additional streams wait on the
   client. It uses a 10-second handshake, keepalive, and a 30-minute connection lifetime to rebalance
   across replicas. A transport tap reserves a shared slot before gRPC protobuf decoding; HTTP reserves before reading the body. Handler admission applies the project quota without taking a second gRPC slot. An exhausted receiver returns 503/Unavailable. Both transports accept gzip. Decode within the compressed and
   decompressed body limits. Normalize records, redact sensitive keys, and scrub secret patterns from
   free text. The top-level `gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` counters keep
   nonnegative integer values unless `TRACEPILOT_INGESTION_REDACTED_KEYS` lists them; other types and
   nested keys are masked. Count invalid records as `rejected` and continue processing the rest.
   Normalized events and metric points pass the pure validation rules in `domain/telemetry`;
   ClickHouse writers apply the same rules before encoding. Trace records require nonzero hexadecimal
   trace/span IDs and a supported kind/status; log severity numbers range from 0 to 24. Span operation
   types use the span's own protocol attributes, including `db.system.name`; SERVER/CLIENT alone do
   not imply HTTP. Exception details still mark exception events. A span's error type, message, and
   stack trace come from its last escaped `exception` event, otherwise its last one; exception keys
   set on the span itself apply only without such an event. Links, other events, and the resource do
   not set a span's error or HTTP status. An error log without `exception.message` uses its body, as
   JSON when structured. An `exception.message` or
   `exception.stacktrace` over the attribute limit is cut to it, ending in `…[truncated]`, instead of
   rejecting the record. The event keeps the stack trace up to `MAX_LOG_BODY_BYTES` for grouping and
   failure storage, and a redacted stack trace is not kept. Logs and spans over a limit are repaired
   rather than lost, as OpenTelemetry SDKs do. A body, attribute, name, or status message is scrubbed,
   then cut the same way (structured values are cut as JSON text). The resource, the scope, the record,
   and each span event and link keep up to `MAX_ATTRIBUTES_PER_RECORD` attributes of their own; the rest,
   and attributes without a usable key, are added to the dropped count. `service.name`,
   `service.version`, and the request ID are always kept. Lists and maps below `MAX_ATTRIBUTE_DEPTH`
   become JSON text. NUL characters are dropped, a missing `service.name` becomes `unknown_service`, and
   a span event without a time or a link without valid IDs counts as dropped. An HTTP status outside
   100–599 stays an attribute only. A log still needs a valid timestamp, IDs, and severity number, and a
   span valid IDs and times. Metric points over a limit are rejected, because their attributes identify
   the series. Numeric metrics require finite
   values and type-specific metadata. Histogram buckets, when present, have increasing bounds, end
   at positive infinity, and sum to the recorded count. Aggregate-only histograms remain supported.
   Invalid content wraps `telemetry.ErrInvalidEvent`, so workers isolate it without transient retries.
   Series identity encoding errors are returned rather than hashed as an empty payload.
6. Reserve slots and bytes for each admitted request part before putting events in the pipeline. A named project may use at most half of the event slots and byte budget. If space stays
   unavailable during `TRACEPILOT_QUEUE_ENQUEUE_TIMEOUT`, return 503 with `Retry-After`. Rejecting before any event is
   written lets exporters retry safely. Requests with more events than the project's slots are admitted in parts of at most `QUEUE_BATCH_SIZE`, so they do not wait for the project to be idle. After the first part, admission may wait up to three batch timeouts plus the flush interval, bounded by the caller deadline; shutdown cancels pending reservations.
   Capacity is `QUEUE_SIZE` + `WORKERS` × `BATCH_SIZE`. Slots remain reserved until events are
   acknowledged. The metrics pipeline never waits for space: a full queue returns 503 at once, and a
   request over its project's byte budget or `QUEUE_BATCH_SIZE` is stored one part after another.
   Merged metric writes also respect the point limit and keep each part's ACK separate.
7. The event dispatcher batches up to `QUEUE_BATCH_SIZE` events (1,024 by default), then groups them by project and environment. It schedules groups round-robin across projects, with up to `QUEUE_WORKERS` active groups per project and twice that many overall. Pending groups keep their admission reservations. Each group receives its own ACK and retry outcome.
   `application/logs.Persist` writes raw logs to `tracepilot_log_records` and spans to
   `tracepilot_spans` at the same time, as one native protocol batch each, LZ4 compressed, with
   `async_insert=1` and `wait_for_async_insert=1`. An insert that fails after the rows were sent is
   unconfirmed: the pipeline retries it, and storage deduplicates by event ID. The storage client
   itself never retries. Logs and spans share a limit of 2 × `QUEUE_WORKERS` concurrent writes across all groups.
   Each metric worker can hold one connection. The shared read gate admits at most a quarter of the pool (minimum one), leaving connections for writes. `CLICKHOUSE_MAX_CONNECTIONS` must be at least 3 × `QUEUE_WORKERS` + 2. Only after both
   telemetry writes succeed does it pass the failed spans and error logs to
   `Database.RecordFailures`, which records the incident occurrences and outbox deliveries in one
   PostgreSQL transaction, in `(id, occurred_at)` order so replicas acquire row locks consistently;
   it stores no event content. Each telemetry write is followed, on the same worker turn, by the
   failing events of that signal in `tracepilot_failure_events`, so failures add no extra round and
   a scope group still holds at most two ClickHouse connections.
   Telemetry never reaches PostgreSQL. The metrics
   pipeline writes each batch to `tracepilot_metric_points` only. Both stores deduplicate by ID, so a
   retry after a partial failure is safe.
8. Acknowledge the batch after all steps succeed. Because the databases use separate transactions, a
   later failure can leave data written by an earlier step. The exporter retries with the same IDs.
   ClickHouse deduplicates with `ReplacingMergeTree`, `FINAL` reads, and log pages that skip repeated
   IDs, and PostgreSQL keeps its
   idempotent writes. A transient storage failure returns 503 or Unavailable. The worker bisects batches
   with unstorable content, events and metric points alike, to isolate the invalid record, commits the
   rest, and returns partial success.
   Each event batch gets up to three write attempts, with backoff only between attempts. Cancellation
   during backoff stops further storage calls. Retry metrics count retries that actually start.

### Ingestion contract

The standard server wires both pipelines. An OTLP success acknowledges the records that passed validation and completed their required writes. Check `partial_success` even on HTTP 200. A retryable failure can follow a partial commit.

| Outcome | OTLP/HTTP | OTLP/gRPC | Exporter action | Observation |
| --- | --- | --- | --- | --- |
| Every record committed | 200 | `OK` | None | `tracepilot_ingested_records_total` by signal |
| Some records rejected | 200 with `partial_success` | `OK` with `partial_success` | Do not resend the batch | Rejected count in the response |
| Invalid body, unknown environment, unsupported content type or encoding | 400 or 415 | `InvalidArgument` for an unknown environment | Do not resend | `tracepilot_otlp_requests_total{outcome}` |
| Body above the request limit | 413 | `ResourceExhausted` from gRPC's message limit | Do not resend | `tracepilot_otlp_requests_total{outcome}` |
| Authentication failed | 401 | `Unauthenticated` | Fix the token | `tracepilot_otlp_requests_total{outcome}` |
| Too many failed authentications | 429 with `Retry-After` | `ResourceExhausted` with a `RetryInfo` delay | Resend after the delay | `tracepilot_otlp_requests_total{outcome}` |
| Receiver request slots full | 503 with `Retry-After: 1` | `Unavailable` | Resend | `tracepilot_otlp_requests_total{outcome}`. Nothing was decoded |
| Pipeline full, storage unavailable or shutdown | 503 with `Retry-After: 1` | `Unavailable` | Retry the whole request with backoff | HTTP outcome `unavailable`, gRPC outcome `Unavailable` |
| Client disconnects before ACK | No confirmed response | No confirmed response | Retry with the original IDs | Check the sender and stored IDs |

Rejection reasons are `validation`, `body_limit`, and `record_limit` for normalizer limits, `invalid` for
content storage refuses or a record larger than the project's queue byte budget, and `unconfigured`
when a receiver has no metrics pipeline. Retryable counts include every normalized record in the
failed request, because the exporter resends all of them. Counters record each attempt: a resent
request counts its records again. A record committed by a request that still failed counts as both
ingested and retryable. A load test therefore expects `ingested + rejected + retryable` to be at least
the records it offered to the pipeline, and checks stored distinct IDs separately.

**Reading the counters.** [Request metrics](../backend/internal/observability/metrics/ingestion.go) use the labels `transport`, `signal` and `outcome`. HTTP reports `overloaded` when the receiver refuses a request before decoding. Failures after submission share the outcome `unavailable`. gRPC reports error status names. A message rejected before reaching the gRPC handler may have no handler metric.

[Receiver settlement](../backend/internal/ingest/otlp/export.go) counts the records reported as persisted by the pipeline. A retry can count the same ID again. The rejection counter includes validation limits (`record_limit`, `validation`) and records that cannot be stored (`invalid`). The metrics pipeline also increments it for temporary failures (`queue_full`, `project_bytes`, `queue_bytes`, `storage`). Use the OTLP response to decide whether to retry. Compare distinct stored IDs with the sender's input to verify delivery.

**Visibility before ACK.** A ClickHouse insert may be readable before the PostgreSQL incident transaction finishes. Admitted events can finish after the client disconnects, so the receiver's counters can miss those completions. A resend uses the same event IDs. The [retry integration test](../backend/cmd/tracepilot/logs_integration_test.go) checks incident handling after a failed write. Live Tail publishes only after the required writes for that scope succeed.

**Metrics differences.** The metrics pipeline does not wait for queue space. A full queue returns 503
immediately. Each batch gets one write attempt, bounded by `TRACEPILOT_QUEUE_BATCH_TIMEOUT`, and no PostgreSQL step. A
request over the byte or point limit is split and stored sequentially, so a failure can leave
earlier parts committed. A single point larger than that budget is rejected with partial success.

`ListLogs`, `GetLog`, and log counts in `TelemetryQuality` read directly from ClickHouse. They preserve
the project, environment, filters, cursor, and trace/span correlation. Log pagination uses ClickHouse
alone. `ListLogs` reads a page in two passes: the first walks the sort key from the newest log and stops once
it has the page's timestamps and IDs. The second reads exactly those keys, without repeating body search. It streams small blocks and stops after 4 MiB of serialized records or the requested row limit. A single record may exceed 4 MiB, up to the 32 MiB record cap. The explicit has-more result preserves next_cursor for short byte-limited pages. Pages do not use `FINAL`, which would merge the whole time window
before returning the first log. Copies stored by an exporter retry share a sort key, so they arrive next to
each other; both passes drop them, and the first reads on until the page is full. Log counts still use `FINAL`.

Logs can be filtered by attribute with `attr=key=value`, or `attr=key!=value` to exclude a value, up to ten
times. A filter reads the log's own attributes and its resource's, and compares the stored text, so numbers
match as written. The `attribute_pairs` index skips blocks without the pair; an excluded value cannot use an
index, and neither can a value almost every log has, so narrow the time range for those.
`GET /api/v1/logs/histogram` takes the same filters with a required `from` and `to`, and counts logs, errors,
and warnings in at most 61 bars of a round width. It uses `FINAL`, so its counts match the list.

Search matches the body text case-insensitively through the `body_search_lower` index, and `%` and
`_` match literally. A log list without `from` or `traceId` reads the hour
before `to`, the page cursor, or the current time, as trace lists do. An outage returns 503 for ingestion
and an error for telemetry reads. `Database.RecordFailures` skips healthy events, so a log or span routed
to it by mistake writes nothing. Migrations `000002` and `000004` drop the PostgreSQL telemetry tables
without copying their rows; spans, metrics, and logs stored only there are lost on upgrade.

### Refund policy demo

Follow the HTTP branch for request execution and the dotted arrow for asynchronous trace export.

```mermaid
flowchart TD
  Client["Client"] -->|POST /ask| Ask["aidemo starts the server span"]
  Ask --> Retrieve["policy.retrieve"]
  Retrieve --> DB[("PostgreSQL SELECT refund_policies")]
  DB --> Model["Generation via the stub or OpenAI Responses API"]
  Model --> Response["response.assemble"]
  Response --> Result["JSON answer and trace_id"]

  Ask -.->|Completed spans| SDK["OpenTelemetry SDK batches spans asynchronously"]
  SDK -->|Direct OTLP/HTTP, metadata only| Ingest["TracePilot OTLP ingest"]
  Retrieve -.->|Policy event| Logs["Go standard-library log worker"]
  Model -.->|Generation event| Logs
  Response -.->|Request event| Logs
  Logs -->|OTLP/HTTP /v1/logs| Ingest
  Ingest --> Store[("ClickHouse spans and logs")]
  Store --> Console["Trace detail and Log explorer"]
```

`cmd/aidemo` runs on loopback as a sample producer for `POST /ask`. Each PostgreSQL connection seeds
its own temporary `refund_policies` table with version `1` (14 days) and version `2` (30 days). The
handler extracts incoming W3C `traceparent` when supplied and creates its own server span. The
`policy.retrieve` span records the selected version and parents the PostgreSQL `SELECT` span. The
`chat refund-demo` span records the model stub identifiers and prompt version. An explicitly
configured OpenAI sandbox model uses a `chat openai` client span that records the requested
model, model reported by the provider, and token usage when supplied. The fixture input and output
follow the same opt-in capture setting as the stub. A provider timeout returns `504`, and other
provider failures return `502`. The generation and HTTP spans carry an error status on both
paths. `response.assemble` records the HTTP status, and the JSON response and stderr request log
carry the same trace ID. The diagram shows execution order. The server span is the parent of
retrieval, generation, and response assembly.

The Go OpenTelemetry SDK exports spans in batches over OTLP/HTTP. The retrieval, generation, and
request completion events write to stderr and use the active span IDs. When the log endpoint is
configured, the Go standard-library worker also exports those events directly to `/v1/logs` through a
bounded queue. Both signals use TracePilot's authenticated ingest and ClickHouse storage. The console
can show correlated logs even when a trace has no stored spans. Direct export carries metadata, and
the HTTP caller receives the refund answer. [Run the demo](../README.md#try-the-refund-policy-ai-tracing-demo)

## 6. Incident lifecycle

- Each direct error records an occurrence. When its stack trace has recognizable frames (Java, Kotlin,
  Scala, .NET, Node.js, Python, Go, Ruby, or PHP), the **fingerprint** combines service, error type,
  and the five frames nearest the crash site of the reported exception, without line numbers,
  directories, addresses, generated lambda indexes, or bundle hashes. Runtime, standard library, and
  dependency frames count only when the trace has no others. The same code path then groups across
  routes, status codes, and message values. Without such a stack trace, the fingerprint combines
  service, operation, error type, HTTP status, and a normalized message. Normalization replaces UUIDs,
  timestamps, emails, IP addresses, and numbers with placeholders. Matching fingerprints are grouped
  into the same incident, and `tracepilot_failure_events` stores each failure's fingerprint and stack
  trace.
- Each fingerprint also has one **issue** per environment, with no time window: first and last seen,
  occurrence count, and the first and last `service.version` (release) that reported it. Incidents
  point at their issue. A new issue is `UNRESOLVED`; a `RESOLVED` issue becomes `REGRESSED` when a
  failure newer than its resolution arrives, and an `IGNORED` issue stays ignored. Detector findings
  open incidents without an issue. Retention removes a resolved or ignored issue after the incidents
  that point at it.
- `GET /api/v1/issues` pages issues by last seen, filtered by service and status. A user with the
  `write` scope changes status with `PATCH /api/v1/issues/{id}`: an unresolved or regressed issue can be
  resolved or ignored, and a resolved or ignored one reopened; only ingest marks an issue regressed.
  `GET /api/v1/issues/{id}/latest-event` reads the newest stored failure of the fingerprint, with its
  stack trace, from `tracepilot_failure_events` in the day before the issue's last seen, within the
  project's retention. The console's Issues page lists issues; the issue page shows the release range,
  the status actions, and the latest stack trace with a link to its trace.
- An ingest batch records its failures in one transaction with a fixed number of round trips, however
  many fingerprints it holds: it locks the hash of every fingerprint at once, each hash once and in
  hash order, so concurrent batches cannot deadlock even when two fingerprints share a hash; reads the
  events already recorded, which a retry skips; upserts the batch's issues in one statement; looks up
  each event's incident within the one-hour window; reopens resolved incidents; and sends every write
  together. Assigning events to incidents
  happens in memory, oldest first. Each event becomes one occurrence and one evidence row.
  Late events still extend the occurrence count and first-seen time, but optional details and severity
  cannot replace values from newer events. Mixed batches also exclude stale optional details before
  updating the incident.
- The occurrence list (newest first) and the event list (oldest first) page `incident_occurrences` in
  PostgreSQL, then `telemetryquery` reads the page's events from `tracepilot_failure_events` in one
  ClickHouse query bounded by the page's time range. Events past the project's retention are not read.
  An occurrence without a stored failure (expired telemetry, an occurrence recorded before the
  upgrade, or a detector finding) shows only what every occurrence of the incident shares through the
  fingerprint: service, error type, and HTTP status. It shows no message, because the incident keeps
  only its latest one. A ClickHouse failure fails the request.
- Incident statuses are `OPEN`, `INVESTIGATING`, `RESOLVED`, and `IGNORED`. A user with the `write`
  scope can change status. Each change records the actor in the history.
- A `RESOLVED` incident reopens if an occurrence newer than the resolution arrives within the one-hour
  deduplication window. The actor is `system` and the webhook event is `incident.opened` with `reopened:
  true`. An `IGNORED` incident stays ignored when new occurrences arrive.
- **Owner and notes.** `PUT /api/v1/incidents/{id}/assignee` with `{"user_id": "..."}` gives an incident to an
  active member of the project, and an empty `user_id` takes the owner away. Anyone with the `write` scope can do
  both. `POST /api/v1/incidents/{id}/notes` adds a note of up to 4,000 characters. `GET /api/v1/incidents/{id}/activity`
  pages notes and changes of owner, newest first. Entries cannot be edited or deleted through the API, and retention removes
  them with the incident. `GET /api/v1/incidents?assignee=` takes `me`, `none`, or a user ID. Someone who leaves the
  project stays the owner on record until the incident is given to somebody else. Assigning sends no
  notification.
- The console loads an incident with two queries, one for incident details and one for analysis. The
  header shows status, severity, service, occurrence count, and first and last seen timestamps.
  Investigation, Occurrences, Linked telemetry, Notes, and Status history support keyboard navigation and store
  the selected tab in the URL. The data tabs query the API when opened. Cursor pagination fetches
  25 records at a time, renders the current page, and caches up to 20 loaded pages.
- Analysis shows up to three hypotheses, eight items of evidence, and eight relationships per page.
  Scores are heuristics for ranking possible causes. Selecting a hypothesis filters evidence by ID.
  Original values, series, IDs, and full trace links are available in the details. A successful status
  change updates the header and refreshes history. A failed change leaves the previous status and keeps
  all tabs usable.

## 7. Anomaly detection and root cause analysis

Every minute, a worker pool processes project and environment pairs concurrently with up to four
goroutines. It compares the most recent five minutes with the previous 30-minute baseline. SQL supplies
the signals and a pure domain policy decides whether they are anomalous. Latency needs at least ten
calls in each window. Throughput needs at least 30 baseline calls. An anomaly creates or updates an
incident with evidence. Evidence inserts are sent as one batch inside the incident transaction;
a failure rolls back the event, incident, evidence, and outbox together. The incident analysis uses
evidence and dependency relationships to rank hypotheses by confidence.

Detection reads deduplicated spans and metric points directly from ClickHouse with `FINAL`, using one
time-bounded query per signal kind and scope. Service signals use SERVER and consumer spans. Dependency
signals use the dependency type and name stored with each span. Metric detection reads five extra minutes
for prior counter values and decodes the ordered result one row at a time. It keeps the first and previous
samples and window totals for the active series, then compares its mean, counter rate, or
observation-weighted histogram mean. A counter's new start time marks a reset.

Before each pass the worker refreshes the minute rollups under a separate 20-second deadline. A
materialized view stamps `tracepilot_span_minute_marks` with the ClickHouse clock for every minute that
receives spans, including retries and late spans. Each refresh pass selects up to 1,000 closed minutes from
the last eight days whose latest mark is newer than their last computation in
`tracepilot_span_minute_done`, rebuilds each one from deduplicated spans into `tracepilot_span_minutes`
(`ReplacingMergeTree` keyed by minute and dimensions, with t-digest latency states), and records the
computation time five seconds before the refresh began. Rebuilding a whole minute never double-counts
retries, and a span that arrives while its minute is being rebuilt marks it dirty again. The worker
repeats passes while a pass returns a full batch, so a backlog from many active environments or a
catch-up after downtime drains within the deadline instead of growing every minute. A failed refresh
leaves detection unaffected and its minutes dirty, so queries read them from raw spans.
`tracepilot_span_rollup_runs_total{outcome}` and `tracepilot_span_rollup_minutes_total` report the refresh.

`RequestPerformance` summarizes SERVER spans for the window, each service, each endpoint, and each
chart bucket in one `GROUPING SETS` query. Windows of an hour or longer read clean minutes fully
inside the retained query range and wholly inside one chart bucket from rollups. A minute cut by the
retention cutoff or a bucket boundary uses raw spans on the retained side, preserving request counts
and latency distributions in each bucket for arbitrary window start times and bucket widths. The query
merges the t-digest states, so p95 and p99 are approximations over individual requests rather than averages
of per-minute percentiles.

Topology joins each child span to the span that caused it in another service, up to one hour before the
window. A parent gives a `service` edge and a span link an `async` edge. It then adds edges from services
to the databases, queues, and external targets they call, under these rules:

- A consumer span points from its queue to the service. When the parent produced to the same queue, the
  direct edge between the two services is left out.
- An external call answered by a stored SERVER span is left out, because the service edge shows it. A call
  to a name that is itself a service becomes a service edge.
- Errors follow the same `request_failed` rule as Performance.
- A service's request count, errors, and latency come from its own SERVER, CONSUMER, and root spans. A
  dependency's come from the calls made to it. The console marks a node red for these errors, not for
  those of the nodes it calls.

Incident analysis also reads the edges these rules leave out, so stored evidence that names them still matches.
The console filters by name and by errors in the browser, without another query.

Topology, service dependency counts, and telemetry quality apply the retention cutoff to both sides
of the parent join.
Services without edges still appear as nodes. Trace lists choose their page from matching spans before
summarizing those traces within an hour of the matching window. Both steps respect the project's
retention cutoff. Service, operation, and `attribute=key=value` filters (span or resource attributes,
up to five) apply to one matching span. Duration and status test the whole trace, so they summarize every
match before choosing the page. A trace is `ERROR` when any span failed: an ERROR status or an HTTP 5xx
response, the rule Performance and topology count errors by. A trace with only unset statuses is `OK`. The
summary names the root span's service and operation. Trace pages use `tracepilot_trace_index` to bound the span read to the trace's own
time range. The backend reads one ClickHouse row at a time and emits a cursor when another span
would cross the page budget. A single large span can still form its own page. Incident analysis reads its
evidence from PostgreSQL and the dependencies ClickHouse observed during that evidence window.

### Alert rules

An owner sets rules per environment in **Alerts** or with `/api/v1/alert-rules`; everyone in the project
can read them. Each change records an audit entry. An environment holds up to 50 rules. A rule watches one
service, or every service on its own:

| Metric | Fires when | Value |
| --- | --- | --- |
| `error_rate` | Failed requests exceed a percentage | Served requests and consumed messages |
| `latency_p95` | p95 latency exceeds a number of milliseconds | The same, from the minute rollups where they are current |
| `no_data` | The service sent no span and no log | Needs one service and a window of at least 5 minutes |

Every minute, the detection worker evaluates an environment's rules before the baseline detectors. Rules
with the same window share one query, so windows are limited to 1, 5, 10, 15, 30, and 60 minutes. The
[domain package](../backend/internal/domain/alert/) decides each step:

- A breach is `pending` until it has held for `for_minutes`, then `firing`. A window with fewer than
  `min_requests` is not judged: it ends a pending alert but never a firing one.
- A firing alert recovers after five minutes within its limit, which keeps a value near the threshold from
  notifying repeatedly. If evaluation stops for more than five minutes, both waits start over.
- `alert_states` keeps only pending and firing services. Saving a step locks the rule and is skipped when
  the rule changed since it was read. A new condition, or turning a rule off, clears its alerts.

Each breached minute of a firing alert adds an occurrence to the rule's incident for that service, in the
same transaction as the alert's state, so incidents and webhooks behave as in [section 6](#6-incident-lifecycle):
one `incident.opened` per alert, and a reopen when someone resolves the incident while the breach goes on.
When the alert recovers, the system resolves an `OPEN` incident and queues `incident.resolved`. An incident
that someone is investigating, or has ignored, keeps its status. A snoozed rule is still evaluated but opens
no incident; one that is still firing afterwards opens it then. Deleting a rule keeps its incidents.

`POST /api/v1/alert-rules/preview` replays a definition over the last 24 hours, within the project's
retention, with the same reads and steps, and stores nothing. It evaluates 30-minute windows every 2 minutes
and 60-minute windows every 4 to bound the query. Telemetry that arrived late counts in a preview, though
live evaluation may have missed it.

## 8. Ingest tokens

A project owner creates tokens with names unique within the project. Tokens expire after one year by
default and can last up to three years. The JWT is displayed **once**. The database stores only its
metadata. Tokens use the separate `INGEST_JWT_SECRET` signing key. Production requires that key to
differ from `JWT_SECRET`. In development, a missing ingest key falls back to `JWT_SECRET` and logs a
warning.

The console's onboarding template adds the selected environment as the percent-encoded `x-environment`
value in `OTEL_EXPORTER_OTLP_HEADERS`. With the default environment selected, it omits that header so
the receiver uses the project's default.

The receiver looks up token metadata in a cache with a configured TTL. When the owner revokes a token
through the API, the replica handling the request clears its local entry and the shared cache entry,
and reads that token only from PostgreSQL for one TTL, so revocation there does not depend on reaching
the shared cache. Other replicas may retain local entries until TTL expiry (30 seconds by default). Separate signing keys let operators rotate
user account keys without interrupting OTLP exporters.

**Rotation.** `POST /api/v1/projects/{projectID}/ingest-tokens/{tokenID}/rotate` with `{"overlap_hours": 24}` issues a
successor with the same name and lifetime, and returns its JWT once. The replaced token keeps working for the
overlap (0 to 168 hours, 24 by default) and never longer than it would have. Its row points at the successor, and the
console shows it as **Retiring**. A token rotates once: two requests at the same moment produce one successor, and the
other gets 409 `TOKEN_INACTIVE`. To rotate: rotate, put the new value in the exporter, check that the new token shows
**Last used** and that the old one stops moving, then revoke the old token or let it expire. After a leak, rotate with an
overlap of 0 and revoke the old token.

**Last used** is written when a replica reads the token from PostgreSQL rather than its cache, at most once every five
minutes. It can lag by that much, and costs the ingestion path nothing. A failed write is counted in
`tracepilot_auth_cache_requests_total{kind="token_usage"}` and never refuses telemetry.

## 9. Webhooks and the outbox

Opening or reopening an incident queues a delivery in the outbox **in the same transaction** as
ingestion, and so does an operator's status change that notifies. Each delivery ID derives from the
webhook and the domain event that caused it (the incident for an opening, the status change for a
reopen or a manual transition), not from the payload. Reprocessing one event therefore queues nothing
new, while a second resolve with an identical payload still notifies. Enqueuing reads the subscribed
webhook IDs once and sends their inserts in one batch, keeping fanout to one read and one write
exchange regardless of subscriber count. The worker claims deliveries with
`FOR UPDATE SKIP LOCKED`. Each claim counts as an attempt, so a delivery that keeps crashing its worker
runs out of attempts instead of retrying forever. The six-minute lease allows another attempt after a
worker crash; a lease that expires on the final attempt fails the delivery instead. The claimed attempt
number fences the lease: a worker whose lease expired and was claimed again cannot overwrite the newer
result. A delivery whose webhook secret the configured key cannot decrypt fails on its own, with the
cause in `last_error`, so it never blocks the deliveries queued behind it. The worker checks the destination URL, requires HTTPS, blocks private and metadata address ranges, skips redirects, and signs the request with HMAC (`X-TracePilot-Signature`, `X-TracePilot-Delivery`, `X-TracePilot-Timestamp`). Failed attempts mark permanent errors (such as SSRF blocks or non-`408`/`429` `4xx` responses) `failed` immediately, honor `Retry-After` on `429`, otherwise apply capped exponential backoff with jitter while the row remains leased in `sending`, until delivery succeeds or reaches `max_attempts`. Administrators can also probe any endpoint immediately via `POST /api/v1/webhooks/{webhookID}/test` and filter history by `status`. Consumers should expect at-least-once delivery.

`POST /api/v1/webhooks/{webhookID}/deliveries/{deliveryID}/redeliver` sends a finished delivery again, whether it failed or
succeeded, and answers 202. It keeps the delivery's ID and payload, so a receiver that already handled it can skip the
repeat, and allows three more attempts. A new signature and timestamp are made for each attempt. A delivery still
pending or being sent answers 409 `DELIVERY_ACTIVE`, and a disabled webhook 409 `WEBHOOK_DISABLED`. The attempt number
keeps rising, so the late result of an earlier worker cannot overwrite the new one. Each request is audited as `webhook.redelivered`.

Each poll claims up to `NOTIFICATIONS_WORKERS` deliveries and waits for the entire batch to send and
record its results before polling again. A slow endpoint therefore cannot cause overlapping polls to
accumulate workers or leases.

Creating, updating, deleting a webhook and rotating its secret each record an audit entry in the same
transaction (`webhook.created`, `webhook.updated`, `webhook.deleted`, `webhook.secret_rotated`); see
[Audit trail](#audit-trail). Entries keep only the URL's scheme and host, because chat and incident
services put their credential in the path or query, and never the secret. An update lists only the
fields it changed, each with its previous and new value, and a URL change is listed even when the host
stays the same.

### Audit trail

`audit_events` answers who changed what, when, and from where for the control plane: projects,
environments, retention, members, accounts, ingest tokens, webhooks, and alert rules. Every store records its entry
through `storage/postgres/audit` in the transaction of the change, so a change and its entry commit or
roll back together. The `Origin` middleware attaches the request ID, the client address (from
`X-Forwarded-For` only behind `TRACEPILOT_HTTP_TRUSTED_PROXIES`), and the user agent (at most 512 bytes) to each
request, and every entry the request causes records them; commands run outside HTTP, such as
`create-admin`, leave them empty. A trigger rejects every update, so entries cannot be rewritten;
retention still deletes entries older than `TRACEPILOT_STORAGE_RETENTION_AUDIT_MAX_AGE`. Owners read a project's trail with
`GET /api/v1/audit-events` and in **Settings → Audit**; the super administrator reaches every project
as an owner. Changes that belong to no project, which today are account changes (`user.created`,
`user.updated`, `user.password_set`, including the `create-admin` entry), form the platform trail:
the super administrator reads it with `GET /api/v1/platform/audit-events` and in
**Settings → Platform audit**, as are changes to two-step sign-in (`user.mfa_enabled`, `user.mfa_disabled`, `user.mfa_reset`). Sign-ins belong to no project either, so `session.started` and `session.denied` are there too.
Both lists page newest first. Detail never holds secrets or passwords.

Both trails filter by `action` (a prefix, such as `member.` or `session.denied`), `actor` (a user ID), `from`, and `to`. Adding
`/export` to either path downloads what the filters match.

### Exports

`GET /api/v1/logs/export`, `GET /api/v1/audit-events/export`, and `GET /api/v1/platform/audit-events/export` take the filters of
their list plus `format` (`ndjson` by default, or `csv`) and `limit` (10,000 rows by default, 50,000 at most). A log export
needs `from` and `to`, or a `traceId`.

- **Memory.** The server reads one page (1,000 logs or 500 audit entries), writes it, then reads the next. It never holds more than a page.
- **Isolation.** Exports have four slots per process and five minutes each, apart from the slots searches use. One project
  takes at most two of them and one person one: a second export by the same person gets 429 `EXPORT_RUNNING`, and one beyond
  the slots 503 after 500 ms. Within ClickHouse, its pages are ordinary log queries. Access is checked when an export starts,
  not again during its five minutes.
- **A partial file never looks complete.** An error after the first row, a panic included, breaks the connection, so the
  client reports a failed download. The console then saves nothing. This needs HTTP/1.1 or later; an HTTP/1.0 request, and a
  `HEAD`, get 405. The access log and the request counter still show 200 for a broken export, because the status went out
  with the first row; the error log line `export stopped early` is the signal.
- **The limit.** An export that reaches `limit` may leave rows out. The API does not mark it; compare the row count with the
  limit, as the console does.
- **Access.** Anyone who can read the project's logs can export them. The `logs.exported` or `audit.exported` entry is written
  first, and an export that cannot be recorded is refused. It names the format, limit, time range, service, severity
  (each cut to 120 characters), and trace ID, and says whether text or attributes were searched, but not their values.
- **Spreadsheets.** A CSV cell that starts with `=`, `+`, `-`, `@`, a tab, or a carriage return gets a leading `'`, because
  log text comes from whoever can reach a monitored service. Every cell is quoted, so a spreadsheet that splits on semicolons
  cannot start a new cell inside log text. Use NDJSON when a program reads the file.

## 10. Partitioning and retention

PostgreSQL holds no telemetry and has no partitions. Telemetry, including the failures incidents link
to, lives in ClickHouse and expires there.

In **Settings → Projects → Data retention**, project owners can enter days and hours, at least one hour in all, or inherit
`TRACEPILOT_STORAGE_RETENTION_MAX_AGE` (seven days by default, or `0s` for indefinite retention). The policy
covers logs, traces, and metrics across every environment of the project. `GET` and `PUT`
`/api/v1/projects/{projectID}/retention` read and update it. The policy is `retention_days` plus
`retention_hours` (0 to 23, 0 when absent). Send `retention_days: null` to restore the default. The write and its `project.retention_updated` audit event commit together.

The worker reads the policies at startup and every `TRACEPILOT_STORAGE_RETENTION_CHECK_INTERVAL` (one hour by default).

Closed incidents and their history default to 90 days, audit entries to 180 days, and completed webhook
deliveries to 30 days. These policies continue to use their own global settings. Open incidents and
in-progress deliveries are excluded. An expired incident's occurrences and evidence are deleted in
batches before the incident itself, so one incident with a long history cannot push a cascading delete
past the statement timeout and stall incident cleanup. Storage rejects non-positive batch sizes and
values above the PostgreSQL integer limit before executing cleanup; a zero limit must not leave the
project prune loop running without progress.

ClickHouse partitions logs according to `TRACEPILOT_CLICKHOUSE_LOG_PARTITION`. The default and the
template use week (`toStartOfWeek`, Monday UTC); day (`toYYYYMMDD`), month (`toYYYYMM`), and year
(`toYear`) are also accepted. Spans, the trace index, and metric points are always partitioned by week, and so are failure events. Each
week is a separate partition, so operators can back it up with `ALTER TABLE … FREEZE PARTITION`, move
it out with `DETACH PARTITION`, or remove it with `DROP PARTITION` without touching other weeks;
`system.parts` lists the partitions of each table.

Reads hide logs the moment they expire, whatever the partition. The partition decides how soon dropping
whole files frees the disk, so choose one no longer than the retention:

| Longest log retention | `TRACEPILOT_CLICKHOUSE_LOG_PARTITION` |
| --- | --- |
| Hours, up to about two weeks | `daily` |
| Two weeks to about six months | `weekly` |
| Six months to several years | `monthly` |
| Longer or indefinite | `monthly` or `yearly` |

There is no hourly partition: a week of them would already be 168 per table, and ClickHouse slows down
with many small parts. A retention of hours deletes rows within the day's partition instead.

`ReplacingMergeTree` deduplicates exporter retries by its sort key. For logs that is the scope,
timestamp, and event ID. The ID hash includes the full nanosecond timestamp, so otherwise identical logs
in the same millisecond can have distinct IDs. Stored timestamps and cursors retain nanosecond
precision.

The query service enforces the project cutoff on telemetry reads. Each replica caches the policy for the
scope cache TTL (30 seconds by default). `PolicyService` invalidates the local cache after a successful
PostgreSQL commit. Other replicas pick up the change within the TTL. Each sweep first drops,
in every ClickHouse telemetry table, the partitions whose whole time range is older than the longest
project policy. It holds the PostgreSQL policy catalog lock while it drops them and skips this step while any project keeps telemetry indefinitely. These PostgreSQL transactions stay open
while ClickHouse works, so they lift `DATABASE_IDLE_IN_TRANSACTION_TIMEOUT` for themselves only; the
30-second group deadline still bounds them. Then, for each project, it checks each
table for rows before the cutoff and submits a lightweight `DELETE`, which marks
rows instead of rewriting parts, when needed. A policy of whole days deletes up to the start of the
cutoff's UTC day, one delete per table and day; one with odd hours deletes up to the start of the
cutoff's hour. The delete runs in the background
(`lightweight_deletes_sync = 0`): marking a large table can outlast the request timeout, and reads already
apply the cutoff, so the sweep does not wait for it. A table that still has an unfinished delete for the
project in `system.mutations` is skipped until that delete finishes, so a slow mutation never gets a
duplicate. The span rollup tables expire with the spans they summarize. Dropped partitions free disk space at once; space under deleted rows is otherwise reclaimed as parts
merge, which may never happen to a large old part. So each sweep ends by rewriting, in the background, at most one
partition per table: the one with the most deleted rows, once they make up a fifth of it. A project with a short
retention therefore frees its disk even when it shares partitions with one that keeps telemetry for a year. The runtime user needs `INSERT` and `SELECT` on every TracePilot table and `ALTER DELETE` and
`ALTER DROP PARTITION` on `tracepilot_log_records`, `tracepilot_spans`, `tracepilot_failure_events`, `tracepilot_trace_index`,
`tracepilot_metric_points`, `tracepilot_span_minutes`, `tracepilot_span_minute_marks`, and
`tracepilot_span_minute_done`, and must be able to read `system.parts` and `system.mutations`. If the runtime role has per-table grants, give it `SHOW TABLES` on
`tracepilot_trace_index_mv` and `tracepilot_span_minute_marks_mv` so readiness can see both views.
Shortening a policy can delete previously stored data at the next sweep.
The partition setting applies when the log table is created. Migrations `000016`–`000019` create it anew, so
an upgrade from before them can choose another partition. Changing it later requires a new table and data
migration. Startup, readiness, and `migrate clickhouse up` compare the setting with the
table and refuse a mismatch, because retention would otherwise misjudge how much time each partition
covers and could drop logs still within the policy. The error names the setting the table needs.

The log explorer and Live Tail filter the same severity groups (TRACE, DEBUG, INFO, WARN, ERROR, and
FATAL). OTLP numbers 1–24 take precedence, with four levels per group. An unspecified number falls back
to case-insensitive text, including WARNING, INFORMATION, and suffixes 1–4. Blank text defaults to INFO.
Custom text can also be filtered case-insensitively. Storage and API responses preserve the exporter
text. SSE also includes `severity_number`.

## 11. Live telemetry and Trace Waterfall

- **Live streaming.** `GET /api/v1/live/stream` (scope `read`) opens a Server-Sent Events (SSE) stream
  for new logs and incidents after all persistence steps for the batch succeed. The pipeline's
  post-persistence callback publishes through the in-memory `application/live.Hub`, which is independent
  of HTTP and storage. The HTTP adapter subscribes, serializes events as JSON, and closes the connection
  when the hub stops. Streams use a separate limit of 256 concurrent connections and a five-second write
  deadline per frame. Each project may open at most 128 of the 256 streams. Streams bypass the bounded query gate. Live log payloads use the complete REST log contract. A full subscriber queue replaces an event with a gap notification and increments tracepilot_live_dropped_events_total.
- **Stream authorization and recovery.** The stream ends when the JWT expires. Every 15 seconds, it
  checks the account and membership directly in PostgreSQL with a two-second deadline.
  A failed check or revoked access closes the stream. The console shares its API client
  between JSON and SSE, including the access JWT, API origin, project and environment scope, and token
  refresh. It displays 4xx access errors and retries transient connection failures with backoff up to 15
  seconds. The [Live Tail buffer](../frontend/src/features/logs/use-live-logs.ts) groups incoming matches by event ID and updates the list at most once per animation frame. It retains up to 100 recent matches. Every five seconds and after gaps or reconnects, the console reconciles with shared storage to pick up writes from other replicas. Stored records take precedence over duplicates. Use historical pagination to investigate the full window.
- **Trace Waterfall.** The [virtual list](../frontend/src/features/traces/use-virtual-list.ts) renders all rows for up to 25 spans. For larger traces it calculates the visible rows from the fixed row height and keeps eight extra rows on each side where available.
  The detail inspector sits outside the list, so long attributes and stack traces stay clear of other
  rows. The console loads up to 5,000 spans per trace and indicates truncation. Closing the inspector
  returns focus to the selected span or to span search if that row is no longer mounted.
- **Trace investigation.** The header shows the operation, status, and four metrics. The request flow
  summarizes self-time by service and opens the service map on demand. The operation, service, and span
  ID search and the error filter cover all loaded spans, including collapsed branches. Selecting a span
  opens the inspector on the right on wide screens and in a bottom sheet on narrower screens. Use clicks,
  arrow keys, Home, or End to switch between Attributes, Resource, Events, and Raw. Attribute values
  use the full inspector width. Related logs span the full card below the waterfall and inspector,
  with full contents and copy controls on each row. Correlated logs can be read while spans load
  or after a trace lookup fails. Check for spans again when they may still be arriving.
  Local log filters search the loaded logs. Log explorer filters server results by trace and, when
  available, span ID. Body search prompts for a window of at most 7 days before sending the query.
  The chart above the logs counts them over the same window and filters. Click a bar, drag across several, or
  press Enter on one to zoom in. An open log offers "only" and "hide" filters next to each attribute.
  Trace links open the selected span directly when its ID is available. Back links restore the
  originating scope, filters, incident tab, and selected span.
- **Explorer and Overview.** Cursor-based tables fetch more on request, up to 20 pages per query, then
  ask the user to narrow the filters. Timestamps show millisecond precision in the local time zone.
- **Span precision.** The waterfall positions spans from their nanosecond start and end times and
  shows durations under a millisecond in microseconds. Each span's self-time is its duration minus the
  union of its children's intervals, so overlapping children are not subtracted twice. The inspector
  lists span links with their trace and span IDs, trace state, and attributes, and notes any dropped
  attributes, events, or links. Log details show record attributes and the dropped attribute count.
  Overview labels counts from the loaded page and gets aggregate error signals from Performance for the
  same window. It avoids inferring overall system health from a partial incident page or an empty
  traffic result.

```mermaid
flowchart LR
  Incidents["Incident workspace"] -->|Linked trace| Trace["Trace detail"]
  Trace --> Flow["Request summary and service self-time"]
  Flow -->|On demand| Map["Service map"]
  Trace -->|Load spans| Waterfall["Virtualized waterfall"]
  Trace -->|Load independently| Logs["Correlated logs"]
  Waterfall -->|Select a span| Inspector["Span inspector"]
  Inspector -->|Logs for this span| Explorer["Log explorer"]
  Logs --> Explorer
  Explorer -->|Open trace or return| Inspector
  Trace -->|Back to incident tab| Incidents
```

## 12. Known limits

- Rate limits hold across replicas only with a Redis cache, and per process while Redis is down. Failed OTLP
  authentication is always limited per process. See [rate limits](#rate-limits).
- Exports cover logs and the audit trail, not traces or metrics, and stop at 50,000 rows. Export a longer period in several time ranges.
- SSE is best-effort and uses memory in the process serving the connection. Events stay within that
  replica. Live logs reconcile up to 100 recent matches from shared storage every five seconds and
  after gaps/reconnect; this bounded preview does not guarantee delivery of every event. Live incident
  alerts do not have the same periodic backfill. Track the chosen contract in TP-013/014.
- The ingestion queue lives in memory. No acknowledged record depends on it, because the acknowledgment waits for the
  stores, but records in the queue are lost with the process unless the sender retries. SDK exporters retry for
  about a minute and only from memory. For long outages or heavy load, put the
  [Collector with a disk queue](../README.md#collector-with-a-disk-queue) in front. Event IDs come from the record's
  content, so it may regroup and resend records without creating duplicates.
- The queue byte budget estimates queued data. gRPC decodes before queuing and its stream limit applies
  per connection, so process RSS can exceed the queue budget.
- Alert rules run once a minute on the telemetry stored by then. Spans that arrive after their window closed can
  still count in longer windows but do not trigger the shorter one again.
- SSO, email password reset, and project or environment deletion are outside the current feature
  set. Two-step sign-in has no QR code and no WebAuthn or passkeys.
- Use the [load test](../README.md#load-testing) to establish capacity on the deployment hardware.
  `ListTraces` picks the page from matching spans first, ordered by each trace's latest matching span,
  then summarizes only those traces. Matching still reads every span in the window, so cost grows with
  the window's span count. A duration filter needs whole traces and summarizes every match first.
  Requests without `from` or a `traceId` filter read only the hour before `to`, the page cursor, or the
  current time. The console checks its connection through `GET /projects/{id}`.
- A ClickHouse outage causes readiness checks to return 503. Verify recovery on each replica before resuming traffic.
- See [database test prerequisites](../README.md#development-checks) and [migration safeguards](../README.md#schema-migrations).

### Maintenance coordination

A PostgreSQL transaction advisory lock permits one backend to run a detection/rollup pass. Retention holds the project policy locks while ClickHouse expires telemetry. Each retention sweep also reads ClickHouse part metadata and exports active rows, bytes on disk, and part counts. This usage snapshot is not a count of expired ClickHouse rows.

## Configuration

[Environment sources](#sources) · [Precedence](#precedence) · [Variable prefixes](#groups) · [Production requirements](#production-requirements) · [Workload budgets](#log-and-workload-budgets)

### Sources

| File | Consumer | Example |
| --- | --- | --- |
| `backend/.env` | Go commands and the backend container | [Backend settings](../backend/.env.example) |
| `frontend/.env` | Vite build and console container | [Console settings](../frontend/.env.example) |
| Root `.env` | Local ClickHouse and CH-UI Compose variables | [Local setup](../README.md#local-clickhouse) |

The Go loader ignores the root and frontend files. Keep credentials out of `VITE_*` variables because the build can expose them to browsers. See [production deployment](../README.md#production-deployment) for the separate container configuration.

The backend reads at most one environment file when run from source.

- **From the repository root**, it reads `backend/.env`.
- **From the `backend` directory**, it reads `.env`.

The directory must contain `go.mod`. In any other working directory, the backend reads no file.

| Case | Behavior |
| --- | --- |
| The file is missing. | Allowed. Defaults and process variables apply. |
| The file is malformed. | Startup stops. The error names the file but does not show its contents. |

The file never changes the process environment.

### Precedence

Each setting is resolved on its own. The first source that defines it wins:

1. Process environment.
2. Environment file.
3. Built-in default.

A variable that is set counts as configured, even when its value is `false`, `0`, `0s`, or empty. An
empty value clears a string or a list. For a number, boolean, or duration, an empty value is an error.
Changing the worker count leaves queue size, batch size and timeouts unchanged. Check both database pools before raising it. See [workload budgets](#log-and-workload-budgets).

### Names and types

A variable name is `TRACEPILOT_` followed by the setting's path in upper case, joined with
underscores. For example, `storage.retention.max_age` becomes `TRACEPILOT_STORAGE_RETENTION_MAX_AGE`.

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

### Groups

| Group | Prefix | Owns |
| --- | --- | --- |
| `app` | `TRACEPILOT_APP_` | Production mode, shutdown deadline, and listener TLS |
| `http` | `TRACEPILOT_HTTP_` | API listener, CORS, trusted proxies, rate limits, query limits, and timeouts |
| `database` | `TRACEPILOT_DATABASE_` | PostgreSQL URL, pool, session timeouts, and migrations |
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

### Production requirements

With `TRACEPILOT_APP_PRODUCTION=true`, startup fails unless every item below holds:

- `TRACEPILOT_AUTH_JWT_SECRET` and `TRACEPILOT_AUTH_INGEST_JWT_SECRET` are set and different.
- Each secret has at least 32 characters and is not a sample value from the repository.
- `TRACEPILOT_HTTP_METRICS_TOKEN` is not a sample value.
- The PostgreSQL URL uses `sslmode=require`, `verify-ca`, or `verify-full`, unless it points to a Unix
  socket.
- ClickHouse TLS is enabled (`TRACEPILOT_CLICKHOUSE_TLS_ENABLED=true`). The server certificate is always verified.

`migrate` loads `app.production` and the selected storage groups. `create-admin` loads
`app.production` and the `database` group. Settings outside these scopes do not block the commands.

### Log and workload budgets

- `TRACEPILOT_INGESTION_MAX_LOG_BODY_BYTES` defaults to 65536 and must be positive and no larger than `MAX_REQUEST_BYTES`. It bounds serialized JSON, including quotes and escapes; a longer body is cut and ends in `…[truncated]`. `MAX_ATTRIBUTE_VALUE_BYTES` independently defaults to 4096. Both HTTP and gRPC use these limits.
- A named project can use half (minimum one slot) of each receiver request pool, API query pool, event queue slot budget, and queue byte budget. Rejected temporary admission returns a retryable overload response. Idle project budget entries are removed.
- With `W = TRACEPILOT_QUEUE_WORKERS`, the event dispatcher runs up to `W` groups per project and `2 × W` overall. Log and span writes share `2 × W` ClickHouse slots across all projects. Each of the `W` metric workers can use one more connection.
- Per replica, set `TRACEPILOT_CLICKHOUSE_MAX_CONNECTIONS` to at least `3 × W + 2` and `TRACEPILOT_DATABASE_MAX_CONNECTIONS` to at least `2 × W + 2`. For two workers these minima are eight and six. Multiply the configured pool sizes by the replica count when estimating total connections. The ClickHouse read gate allows at most `max(1, floor(MAX_CONNECTIONS / 4))` concurrent reads.
- `TRACEPILOT_QUEUE_BATCH_SIZE` caps the number of events or metric points per storage write. A request can span several writes. Metric parts are submitted sequentially and never wait for queue space.
- Log API pages end at the requested count or approximately 4 MiB. Always follow `next_cursor`, including when fewer records than `limit` are returned.
- Live Tail retains up to 100 recent matches and reconciles shared storage every five seconds. A gap or reconnect also requests reconciliation. It is a preview; historical pagination is the complete read path.

Check the [OTLP response and counter guide](#ingestion-contract) before interpreting a rejection as permanent data loss. For example, a metrics write can increment the rejection counter and still be retried by the exporter.

## Application structure

`cmd/tracepilot` wires dependencies and manages the process lifecycle. `application` coordinates use
cases through small interfaces. `domain` contains pure rules. `ingest`, `transport/httpapi`, and
`storage` handle protocol and persistence details. Bootstrap opens PostgreSQL for metadata and
ClickHouse for telemetry. It passes each HTTP feature the adapter or service that implements its
interface. The event writer routes logs and spans through `application/logs`. `application/telemetryquery`
applies project retention and combines incident evidence with topology for incident analysis.
`application/retention` owns the policy cache and runs telemetry cleanup under PostgreSQL policy locks.
`application/lifecycle` checks both databases concurrently and closes their clients after shutdown drains.
`application/session` verifies credentials and
handles password changes, and `application/live` manages the in-memory telemetry hub. In the console,
`shared/session` provides the authentication context and `app` owns the session lifecycle and route
composition. Feature modules stay independent of `app`. See the [MVP scope, release criteria, and
roadmap](../README.md#mvp-scope-and-release-criteria).

Storage is grouped by feature under each database adapter. The root files compose the stores; the
feature packages own their SQL, transactions, mappings, and tests.

| Area | PostgreSQL | ClickHouse |
| --- | --- | --- |
| Accounts, projects, sessions, tokens, scope provisioning | `identity/` | — |
| Audit trail of control-plane changes | `audit/` (written in each change's transaction) | — |
| Incidents, occurrences, status, notification events | `incidents/` | — |
| Delivery queue and webhook configuration | `outbox/`, `webhooks/` | — |
| Alert rules and their state | `alerts/` | `analytics/` (request windows) |
| Telemetry persistence | `signals/` (incident occurrence links) | `logs/`, `traces/`, `metrics/`, `failures/` |
| Analysis and detection | `analytics/`, `detection/` (worker lease) | `analytics/`, `detection/`, `rollups/` |
| Cleanup and retention | `maintenance/` (history, policy locks) | `retention/` (partitions, deletes) |
| Pool, session settings, tracing | `client/` | `client/` |
| Schema readiness and migration | `schema/`, `migrations/` | `schema/` |

PostgreSQL's `sqlc/`, `pgbatch/`, `pglock/`, and `pgvalue/` remain shared infrastructure. Integration
tests live beside the feature they exercise and use `integration/pgtest` or `integration/chtest` for
fixtures. PostgreSQL feature suites create separate migrated databases, and ClickHouse tests create a
database per test. Runtime packages cannot import these test helpers.

### Console motion

Shared motion lives in [motion.css](../frontend/src/styles/motion.css) and [motion.tsx](../frontend/src/shared/ui/motion.tsx). Animations play when something appears, not when data refreshes, and are off when the browser asks for reduced motion. When a filter or time range changes, lists keep the earlier rows, dimmed, until the new ones arrive; rows of another list or project are never kept.

## HTTP API architecture

[Layout](#layout) · [Dependencies](#dependencies) · [Request lifecycle](#request-lifecycle) · [Errors](#errors) · [Adding an endpoint](#adding-an-endpoint)

`backend/internal/transport/httpapi` serves the console's REST API, the OpenAPI document, health
checks, and `/metrics`. The root package only assembles the API. The security boundary, the shared
route contract, and each feature live in their own packages. This page explains how a request moves
through them and where new code belongs.

### Layout

Use the [HTTP API source tree](../backend/internal/transport/httpapi/) to find the package that owns a change.

| Change | Start here |
| --- | --- |
| Server lifecycle, shared middleware, rate limits | [server.go](../backend/internal/transport/httpapi/server.go) and [middleware](../backend/internal/transport/httpapi/middleware/) |
| Route registration, dependencies and CORS methods | [routes.go](../backend/internal/transport/httpapi/routes.go) |
| Authentication, scope, access checks and admission | [access](../backend/internal/transport/httpapi/access/) |
| Handler contracts, errors, pagination and OpenAPI | [api](../backend/internal/transport/httpapi/api/), [render](../backend/internal/transport/httpapi/render/) and [openapi](../backend/internal/transport/httpapi/openapi/) |
| Resource handlers, including issues, incidents and live streams | [features](../backend/internal/transport/httpapi/features/) |
| Router tests with fake stores or disposable databases | [apitest](../backend/internal/transport/httpapi/apitest/) and [integration](../backend/internal/transport/httpapi/integration/) |

Each resource declares its routes next to its handlers. A feature defines the backend methods it calls. Shared authorization belongs in `access`. Features communicate through interfaces and never import each other or the guard.

### Dependencies

```mermaid
flowchart LR
  cmd["cmd/tracepilot"] -->|"New(config, Dependencies)"| root["httpapi<br/>server.go, routes.go"]
  root --> access["httpapi/access"]
  root --> features["httpapi/features/*"]
  root --> middleware["httpapi/middleware"]
  access --> api["httpapi/api"]
  features --> api
  features --> render["httpapi/render"]
  features --> openapi["httpapi/openapi"]
  features --> app["application: session, incident, replay, live"]
  access --> domain["auth"]
  features --> domain
  cmd --> postgres["PostgreSQL metadata adapter"]
  cmd --> services["Telemetry query and retention services"]
  services --> postgres
  services --> clickhouse["ClickHouse telemetry adapter"]
```

The root package assembles `access` and the features. `routes.go` defines `Backends` with a field
for each consumer interface. `cmd/tracepilot` supplies the PostgreSQL adapter for metadata, the
query service for telemetry, incident timelines and incident analysis, and the retention policy
service for settings. Incident timelines come from the query service because each page joins
PostgreSQL occurrence links with the failure details stored in ClickHouse.

Webhook, analysis insight, request performance, and incident analysis backends are optional. Their
routes answer 501 when the corresponding dependency is nil.
Webhook routes also answer 501 while notifications are disabled. Without a replay runner the replay
route is not mounted and the OpenAPI document leaves it out.

`Server` owns the router, the middleware chain, and the admission guard. It does not own the store,
the metrics registry, or the live stream hub. `cmd/tracepilot` creates and closes those and passes
them in `Dependencies`.

### Request lifecycle

```mermaid
flowchart TD
  In["Request"] --> RID["RequestID: X-Request-ID and W3C traceparent in the context"]
  RID --> SEC["Security headers"] --> MET["Metrics"] --> RL["Rate limit per client and class"]
  RL --> LOG["Access log"] --> CORS["CORS and preflight"] --> PAN["Panic recovery"] --> BODY["Body limit"]
  BODY --> MUX{"Guard.Admit by route kind"}
  MUX -->|public| PUB["Sign-in slot, request deadline"]
  MUX -->|scoped| DL["Request deadline"] --> AUTH["Authenticate and check scope"]
  MUX -->|streaming| SAUTH["Authenticate, check scope, token strictly unexpired"]
  AUTH --> ENV["Select environment"] --> SLOT["Query or log slot"] --> H["Feature handler"]
  SAUTH --> SENV["Select environment"] --> WATCH["Recheck access every 15 s; end at token expiry"] --> H
  PUB --> H
```

The middleware order lives in one list in `withMiddleware`. The request ID and trace context come
first so the access log, error logs, and panic recovery can include them. The body limit wraps the
router directly.

`RegisterAPIRoutes` mounts each route through `Guard.Admit`, which picks the admission from the route
declaration. Scoped routes start the deadline before authentication because the user, project, role,
and environment lookups also wait for a pooled database connection. A request that cannot get a slot
within 500 ms gets `503 OVERLOADED` with `Retry-After`. Log reads use their own pool, and sign-ins
use another, so neither waits behind slow PostgreSQL queries.

See [API authentication and authorization](#4-api-authentication-and-authorization) for account, role and project checks.

### Errors

Every error uses one envelope:

```json
{ "error": { "code": "FORBIDDEN", "message": "...", "request_id": "..." } }
```

- `api.DecodeBody` rejects unknown fields and trailing documents and answers `400 INVALID_REQUEST`.
- `api.Errors.Identity` maps account and project errors from `internal/auth` to 400, 403, 404, or
  409 with stable codes.
- Features with their own domain errors map them in the feature, such as webhook validation errors
  in `features/webhooks`.
- `api.Errors.Internal` logs the cause once, with the request context so the line carries
  `request_id`, `trace_id`, and `span_id`. It answers `500 INTERNAL_ERROR`, or
  `504 QUERY_TIMEOUT` when the deadline expired. The response never includes the cause. A client that
  leaves before the answer, such as a closed tab, counts as 499 and is logged at debug level with the cause, so it does not
  raise the error rate. During a slowdown, requests that people abandon are counted this way too, so the 5xx rate understates it.

Handlers return after writing an error. Lower layers wrap errors with context and do not log them.

### Adding an endpoint

1. Add the route to the feature's `Routes()` with its path, method, scope, operation ID, success
   status, and OpenAPI request and response types. For a new resource, create a package under
   `features/` with the same shape and add it to `featureRoutes` in `routes.go`.
2. Write the handler as a method of the feature's `Handler` with the `api.Handler` signature. Read
   the project and environment from the `auth.Principal` the router passes in, never from headers.
3. Decode bodies with `api.DecodeBody`, and serve paged lists with `api.ListPage`. Parse other
   queries with `render`. Pass `request.Context()` to every storage call.
4. Declare new methods on the feature's consumer interface. Implement them in the relevant adapter
   or application service and supply that dependency through `Backends`.
5. Map expected errors explicitly and send everything else to `Errors.Internal`.
6. Add a unit test next to the handler. `apitest` checks the new route's scope enforcement through
   the OpenAPI document, and the root OpenAPI contract tests check its declaration. Update
   `docs/tracepilot.postman_collection.json`, and `docs/FLOW.md` when the flow changes.
