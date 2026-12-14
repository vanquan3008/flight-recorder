# TracePilot application flow

The [HTML source map](diagrams.html#reading-guide) describes file responsibilities, function signatures,
usage examples, and call chains. Its [file and function index](diagrams.html#source-map) includes search
and filters for tests and generated code. After installing the console dependencies, run
`node scripts/update-source-map.cjs` from the repository root to update the index or add `--check`
to verify it matches the current source. The generator uses Go and the parser shipped with the
console build tools.

The corresponding [diagrams](diagrams.html) open in a browser and need an internet connection to load
the rendering library. Numbers in the form `[n]` refer to diagram numbers.

One Go process runs the management API, OTLP receiver, and background workers. PostgreSQL and ClickHouse
run separately. ClickHouse stores every log, span, and metric point; PostgreSQL stores accounts,
projects, tokens, incidents, webhooks, and replays. The React console runs separately from the backend.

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

Storage source and integration tests are grouped by feature within each database adapter.
`postgres/database.go` composes stores on one pool; `postgres/client` owns pool configuration, session
limits, and query tracing. `postgres/identity` provisions ingestion scopes, `postgres/detection` owns
the worker lease, and `postgres/schema` checks readiness through the runtime pool. Feature tests use
the shared `integration/pgtest` or `integration/chtest` fixtures. Each PostgreSQL feature suite creates
its own migrated database so retention and partition tests can run alongside other features safely.
See the [storage responsibilities](DETAILS.md#application-structure) for the package map.

## 1. Overview [1]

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

## 2. Startup and shutdown [2]

### Container deployment

`deploy/compose.yaml` runs the application against external PostgreSQL and ClickHouse services. Compose
reads `backend/.env` and `frontend/.env` using paths relative to `deploy/`. Create `certs/` in advance
and use it for public CA certificates. The `migrate-postgres` and `migrate-clickhouse` services run `migrate postgres up` and `migrate clickhouse up` with the backend image
and its health check disabled. Exit code 0 allows the backend to start. The console starts when the
backend is healthy. `up --wait` waits for these conditions before returning successfully.

The stack enforces production validation and disables both auto-migration flags for `serve`, leaving
schema updates to the migration service. Container and network names are scoped to the Compose project,
and service DNS names stay stable. Ports bind to loopback and host nginx terminates HTTPS. The
filesystem is read-only, with tmpfs for rendered nginx configuration and temporary files. Containers
have a 60-second stop grace period.

For an upgrade, pause exporters, stop the backend and let it drain, back up both databases, then run the
new image's migrations before starting the application. Readiness and retries handle database failures
after the initial startup checks.

For each setting, the process environment takes precedence over `backend/.env` and built-in defaults.
`serve` loads and validates all groups. The event and metric pipelines use the same `TRACEPILOT_QUEUE_*`
settings. See [Configuration](DETAILS.md#configuration) for names and types.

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
for the calling command to log once. [Configuration](DETAILS.md#configuration) describes how settings load.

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

`000010` to `000013` re-key `tracepilot_metric_points` so its sort key starts with
`toStartOfHour(occurred_at)` after the scope. Metric reads always cover a recent window, and the old key,
which started with the metric name, made each of them scan nearly the whole week. `000010` creates the
new layout under a temporary name, `000011` swaps the two tables atomically so writes go to the new layout
at once, `000012` copies the old points, and `000013` drops the old table. Reads see only new points while
the copy runs. Each step is one statement under `CLICKHOUSE_MIGRATION_TIMEOUT` (30 minutes by default);
other statements use the request timeout. Metric queries add `toStartOfHour(occurred_at)` bounds implied
by their time range, because ClickHouse uses the key only when the query names that expression.
A ClickHouse database created by an earlier development build must be recreated before migrating.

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
the daily-partitioned `events` table of incident envelopes, which `000008` drops, in a single transaction. Fresh databases never
create telemetry tables. `000002_drop_postgres_logs` drops the legacy `logs` table.
`000003_project_retention` adds the optional project override. `000004_drop_signal_tables` drops the
legacy `spans`, `metric_data_points`, `services`, and span rollup tables and functions from databases
created by earlier releases; their rows are not copied to ClickHouse. `000005_single_platform_admin`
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
Each other down migration recreates the empty tables the previous release expects. The baseline has no down SQL, so a baseline rollback is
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

## 3. Accounts, sign-in, and refresh [3]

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
- **Sign-in.** Limits apply per IP and allow ten attempts per email during the configured window.
  Unknown emails and wrong passwords get the same message and take the same time to check. On success,
  the server creates a refresh session, sets the `tp_refresh` cookie (`HttpOnly`, `SameSite=Strict`,
  path `/api/v1/auth`), and returns the project list and an **access token** (HS256 JWT, valid for 15
  minutes).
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
  runs slow. Refresh and sign-in read the current version. Legacy JWTs without `tp_ver` remain valid
  only for accounts that have never had tokens revoked. Accounts created by an admin with a temporary
  password can call only `/auth/me` and `/auth/password` until changing it.
- `application/session.ChangePassword` verifies the current password, rejects reuse, and calls storage
  to change the password and revoke sessions and tokens in one transaction. It preserves the current
  browser session if a refresh cookie is present. The handler reloads the account and returns the
  session view and a new JWT.
- The JWT issued after a password change uses the same configured issuer, audience, and TTL as sign-in
  and refresh.

## 4. API authentication and authorization [4]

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
   and active slots per gate (`query`, `logs`, `auth`) in `tracepilot_concurrency_gate_*` and authentication cache activity in
   `tracepilot_auth_cache_requests_total`.

## 5. OTLP ingestion [5]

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
   failure storage, and a redacted stack trace is not kept. Numeric metrics require finite
   values and type-specific metadata. Histogram buckets, when present, have increasing bounds, end
   at positive infinity, and sum to the recorded count. Aggregate-only histograms remain supported.
   Invalid content wraps `telemetry.ErrInvalidEvent`, so workers isolate it without transient retries.
   Series identity encoding errors are returned rather than hashed as an empty payload.
6. Reserve slots and bytes for each admitted request part before putting events in the pipeline. A named project may use at most half of the event slots and byte budget. If space stays
   unavailable during `TRACEPILOT_QUEUE_ENQUEUE_TIMEOUT`, return 503 with `Retry-After`. Rejecting before any event is
   written lets exporters retry safely. Requests with more events than the project's slots are admitted in parts of at most `QUEUE_BATCH_SIZE`, so they do not wait for the project to be idle. After the first part, admission may wait up to three batch timeouts plus the flush interval, bounded by the caller deadline; shutdown cancels pending reservations.
   Capacity is `QUEUE_SIZE` + `WORKERS` × `BATCH_SIZE`. Slots remain reserved until events are
   acknowledged. The metrics pipeline never waits for space: a full queue returns 503 at once, and a
   request over its project's byte budget is stored one part after another.
7. Workers batch up to `QUEUE_BATCH_SIZE` events (1,024 by default), then isolate each project/environment before storage and retry. At most two scope groups run concurrently per event worker; each group receives its own ACK and retry outcome.
   `application/logs.Persist` writes raw logs to `tracepilot_log_records` and spans to
   `tracepilot_spans` at the same time, as one native protocol batch each, LZ4 compressed, with
   `async_insert=1` and `wait_for_async_insert=1`. An insert that fails after the rows were sent is
   unconfirmed: the pipeline retries it, and storage deduplicates by event ID. The storage client
   itself never retries. Each event worker can hold two ClickHouse connections and each metric worker
   one in the usual single-scope batch. The shared read gate admits at most a quarter of the pool (minimum one), leaving connections for writes. `CLICKHOUSE_MAX_CONNECTIONS` must be at least 3 × `QUEUE_WORKERS` + 2. Only after both
   telemetry writes succeed does it pass the failed spans and error logs to
   `Database.RecordFailures`, which records the incident occurrences and outbox deliveries in one
   PostgreSQL transaction, in `(id, occurred_at)` order so replicas acquire row locks consistently;
   it stores no event content. Each telemetry write is followed, on the same worker turn, by the
   failing events of that signal in `tracepilot_failure_events`, so failures add no extra round and
   a batch still holds at most two ClickHouse connections.
   Telemetry never reaches PostgreSQL. The metrics
   pipeline writes each batch to `tracepilot_metric_points` only. Both stores deduplicate by ID, so a
   retry after a partial failure is safe.
8. Acknowledge the batch after all steps succeed. Because the databases use separate transactions, a
   later failure can leave data written by an earlier step. The exporter retries with the same IDs.
   ClickHouse deduplicates with `ReplacingMergeTree` and `FINAL` reads, and PostgreSQL keeps its
   idempotent writes. A transient storage failure returns 503 or Unavailable. The worker bisects batches
   with unstorable content, events and metric points alike, to isolate the invalid record, commits the
   rest, and returns partial success.
   Each event batch gets up to three write attempts, with backoff only between attempts. Cancellation
   during backoff stops further storage calls. Retry metrics count retries that actually start.

### Ingestion contract

An ACK means every record that was not reported as rejected has been committed. All three signals
follow the same rules. Exporters resend only when the response is retryable.

| Outcome | OTLP/HTTP | OTLP/gRPC | Exporter action | Metric |
| --- | --- | --- | --- | --- |
| Every record committed | 200 | `OK` | None | `tracepilot_ingested_records_total{signal}`, counted when each write commits |
| Some records rejected | 200 with `partial_success` | `OK` with `partial_success` | Do not resend the rejected records | `tracepilot_rejected_records_total{signal,reason}` |
| Invalid body, unknown environment, unsupported content type or encoding | 400 or 415 | `InvalidArgument` for an unknown environment | Do not resend | `tracepilot_otlp_requests_total{outcome}` |
| Body above the request limit | 413 | `ResourceExhausted` from gRPC's message limit | Do not resend | `tracepilot_otlp_requests_total{outcome}` |
| Authentication failed | 401 | `Unauthenticated` | Fix the token | `tracepilot_otlp_requests_total{outcome}` |
| Too many failed authentications | 429 with `Retry-After` | `ResourceExhausted` with a `RetryInfo` delay | Resend after the delay | `tracepilot_otlp_requests_total{outcome}` |
| Receiver request slots full | 503 with `Retry-After: 1` | `Unavailable` | Resend | `tracepilot_otlp_requests_total{outcome}`. Nothing was decoded |
| Pipeline capacity full | 503 with `Retry-After: 1` | `Unavailable` | Resend the whole request | `tracepilot_retryable_records_total{reason="overload"}` |
| Storage failed after retries | 503 with `Retry-After: 1` | `Unavailable` | Resend the whole request | `tracepilot_retryable_records_total{reason="storage"}` |
| Pipeline shutting down | 503 with `Retry-After: 1` | `Unavailable` | Resend, preferably to another replica | `tracepilot_retryable_records_total{reason="unavailable"}` |
| Client cancelled or timed out | No response | No response | Resend | `tracepilot_retryable_records_total{reason="cancelled"}` |

Rejection reasons are `validation`, `body_limit`, and `record_limit` for normalizer limits, `invalid` for
content storage refuses or a record larger than the project's queue byte budget, and `unconfigured`
when a receiver has no metrics pipeline. Retryable counts include every normalized record in the
failed request, because the exporter resends all of them. Counters record each attempt: a resent
request counts its records again. A record committed by a request that still failed counts as both
ingested and retryable. A load test therefore expects `ingested + rejected + retryable` to be at least
the records it offered to the pipeline, and checks stored distinct IDs separately.

**Visibility before ACK.** ClickHouse rows are readable when their insert returns. A request can fail
after that point, for example when the PostgreSQL incident write fails, another part of the same request
fails, or the client disconnects. Those rows stay readable without an ACK. Admitted events keep
committing after the client disconnects, and they are counted when they commit. The resend uses the same
event IDs. `FINAL` reads return one row per ID, and the incident write skips events it already recorded,
so occurrences and outbox deliveries are not duplicated. Live Tail publishes a batch only after
the whole scope batch commits. `TestTelemetryIngestionPreservesIncidentsAndRetry` covers the
PostgreSQL failure, and `TestInterruptedRequestStillCommitsAdmittedEventsAndCountsThem` covers an
interrupted client.

**Metrics differences.** The metrics pipeline does not wait for queue space. A full queue returns 503
immediately. Each batch gets one write attempt, bounded by `TRACEPILOT_QUEUE_BATCH_TIMEOUT`, and no PostgreSQL step. A
request larger than the project byte budget is stored one part after another, so a failure can leave
earlier parts committed. A single point larger than that budget is rejected with partial success.

`ListLogs`, `GetLog`, and log counts in `TelemetryQuality` read directly from ClickHouse. They preserve
the project, environment, filters, cursor, and trace/span correlation. Log pagination uses ClickHouse
alone. `ListLogs` reads a page in two passes: the first selects the page's timestamps and IDs from
the sort key and filter columns. The second reads only those event IDs within the selected time range, without repeating body search. It streams small blocks and stops after 4 MiB of serialized records or the requested row limit. A single record may exceed 4 MiB, up to the 32 MiB record cap. The explicit has-more result preserves next_cursor for short byte-limited pages. `FINAL` deduplicates each partition separately.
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

## 6. Incident lifecycle [6]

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
- The console loads an incident with two queries, one for incident details and one for analysis. The
  header shows status, severity, service, occurrence count, and first and last seen timestamps.
  Investigation, Occurrences, Linked telemetry, and Status history support keyboard navigation and store
  the selected tab in the URL. The three data tabs query the API when opened. Cursor pagination fetches
  25 records at a time, renders the current page, and caches up to 20 loaded pages.
- Analysis shows up to three hypotheses, eight items of evidence, and eight relationships per page.
  Scores are heuristics for ranking possible causes. Selecting a hypothesis filters evidence by ID.
  Original values, series, IDs, and full trace links are available in the details. A successful status
  change updates the header and refreshes history. A failed change leaves the previous status and keeps
  all tabs usable.

## 7. Anomaly detection and root cause analysis [7]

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

## 8. Ingest tokens [8]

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
the shared cache. Other replicas may retain local entries until TTL expiry. Separate signing keys let operators rotate
user account keys without interrupting OTLP exporters.

## 9. Webhooks and the outbox [9]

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
environments, retention, members, accounts, ingest tokens, and webhooks. Every store records its entry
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
**Settings → Platform audit**. Both lists page newest first. Detail never holds secrets or passwords.

## 10. Partitioning and retention [10]

PostgreSQL holds no telemetry and has no partitions. Telemetry, including the failures incidents link
to, lives in ClickHouse and expires there.

In **Settings → Projects → Data retention**, project owners can enter whole days or inherit
`TRACEPILOT_STORAGE_RETENTION_MAX_AGE` (seven days by default, or `0s` for indefinite retention). The policy
covers logs, traces, and metrics across every environment of the project. `GET` and `PUT`
`/api/v1/projects/{projectID}/retention` read and update it. Send `retention_days: null` to restore the
default. The write and its `project.retention_updated` audit event commit together.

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
`ReplacingMergeTree` with `FINAL` reads deduplicates exporter retries by scope, service, timestamp, and
event ID. The ID hash includes the full nanosecond timestamp, so otherwise identical logs
in the same millisecond can have distinct IDs. Stored timestamps and cursors retain nanosecond
precision.

The query service enforces the project cutoff on telemetry reads. Each replica caches the policy for the
scope cache TTL (30 seconds by default). `PolicyService` invalidates the local cache after a successful
PostgreSQL commit. Other replicas pick up the change within the TTL. Each sweep first drops,
in every ClickHouse telemetry table, the partitions whose whole time range is older than the longest
project policy. It holds the PostgreSQL policy catalog lock while it drops them and skips this step while any project keeps telemetry indefinitely. These PostgreSQL transactions stay open
while ClickHouse works, so they lift `DATABASE_IDLE_IN_TRANSACTION_TIMEOUT` for themselves only; the
30-second group deadline still bounds them. Then, for each project, it checks each
table for rows before the start of the cutoff's UTC day and submits a lightweight `DELETE`, which marks
rows instead of rewriting parts, when needed. The delete runs in the background
(`lightweight_deletes_sync = 0`): marking a large table can outlast the request timeout, and reads already
apply the cutoff, so the sweep does not wait for it. A table that still has an unfinished delete for the
project in `system.mutations` is skipped until that delete finishes, so a slow mutation never gets a
duplicate. The span rollup tables expire with the spans they summarize. Dropped partitions free disk space at once; space under deleted rows is reclaimed as parts
merge. The runtime user needs `INSERT` and `SELECT` on every TracePilot table and `ALTER DELETE` and
`ALTER DROP PARTITION` on `tracepilot_log_records`, `tracepilot_spans`, `tracepilot_failure_events`, `tracepilot_trace_index`,
`tracepilot_metric_points`, `tracepilot_span_minutes`, `tracepilot_span_minute_marks`, and
`tracepilot_span_minute_done`, and must be able to read `system.parts` and `system.mutations`. If the runtime role has per-table grants, give it `SHOW TABLES` on
`tracepilot_trace_index_mv` and `tracepilot_span_minute_marks_mv` so readiness can see both views.
Shortening a policy can delete previously stored data at the next sweep.
The partition setting applies when the log table is created. Changing it later requires a new table
and data migration.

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
  seconds. Live Tail keeps up to 100 recent events, applies service, severity, body, trace, and span
  filters, and deduplicates against historical results, preferring complete stored records. It also queries the shared store for up to 100 recent matching logs every five seconds and after reconnects/gaps. This reconciles writes accepted by other backend replicas. Live Tail remains a bounded preview; use historical pagination for the full investigation window.
- **Trace Waterfall.** The dependency-free `useVirtualList` renders only spans in and around the visible
  scroll area. Even a trace with thousands of spans starts with a small DOM. Rows have a fixed height.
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
  available, span ID. Body search prompts for a window of at most 24 hours before sending the query.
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

- Rate limits apply per process. Use additional limits at the reverse proxy for multiple replicas.
- SSE is best-effort and uses memory in the process serving the connection. Events stay within that
  replica. Live logs reconcile up to 100 recent matches from shared storage every five seconds and
  after gaps/reconnect; this bounded preview does not guarantee delivery of every event. Live incident
  alerts do not have the same periodic backfill. Track the chosen contract in TP-013/014.
- The queue byte budget estimates queued data. gRPC decodes before queuing and its stream limit applies
  per connection, so process RSS can exceed the queue budget.
- SSO, MFA, email password reset, and project or environment deletion are outside the current feature
  set.
- See [measured capacity](../README.md#measured-capacity) for load results and deployment limits.
  `ListTraces` picks the page from matching spans first, ordered by each trace's latest matching span,
  then summarizes only those traces. Matching still reads every span in the window, so cost grows with
  the window's span count. A duration filter needs whole traces and summarizes every match first.
  Requests without `from` or a `traceId` filter read only the hour before `to`, the page cursor, or the
  current time. The console checks its connection through `GET /projects/{id}`.
- A ClickHouse outage returns 503 from readiness on all replicas while sign-in remains available. In
  testing, readiness took about 30 seconds to recover after ClickHouse returned.
- PostgreSQL integration tests require a disposable database (`TRACEPILOT_INTEGRATION_TEST=1`).
  ClickHouse integration tests require a disposable instance
  (`TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1`, `TRACEPILOT_CLICKHOUSE_TEST_ADDRESS`).
- The migration histories were separated before release and target fresh databases. Upgrading an earlier
  history requires a reviewed transition. Existing migration versions on real databases stay in place.

## Release ingestion limits and maintenance coordination

Log bodies have a separate `TRACEPILOT_INGESTION_MAX_LOG_BODY_BYTES` limit (64 KiB of serialized JSON by default); attribute values stay at 4 KiB. Oversized records are rejected through OTLP partial success, with no retry required. Log rejection counters and response messages distinguish body_limit, record_limit, and validation from storage-invalid records. Log bodies are stored once rather than copied into synthetic attributes.

Named projects receive half of each process-local request/query budget, with a minimum of one slot. Queue project slot and byte reservations remain held through persistence; idle project IDs are removed. Metrics batches also reserve project bytes and isolate storage outcomes by scope. These are per-replica limits, so connection budgets must include all replicas.

A PostgreSQL transaction advisory lock permits one backend to run a detection/rollup pass. Retention holds the project policy locks while ClickHouse expires telemetry. Each retention sweep also reads ClickHouse part metadata and exports active rows, bytes on disk, and part counts. This usage snapshot is not a count of expired ClickHouse rows.
