# TracePilot technical details

The [2026-12-13 audit](audit/SYSTEM_ASSESSMENT.md) distinguishes current implementation from planned changes. Use its [action checklist](audit/MASTER_CHECKLIST.md#checklist-triển-khai) and [query/capacity plan](audit/QUERY_SCALABILITY.md) alongside this reference. The [flow diagrams](FLOW.md#audit-baseline-current-write-read-and-live-paths) and [browser diagrams](diagrams.html#audit-current) show both current boundaries and the proposed work.

| Current boundary | Limitation to keep visible | Follow-up |
| --- | --- | --- |
| Session cookie / database lifetime | Cookie TTL is configurable; store uses fixed idle/absolute lifetimes | TP-001/002 |
| Request admission | Account/scope reads precede handler gates; metadata shares the analytics gate | TP-004/005 |
| ClickHouse query limits | Time and result caps do not fully bound intermediate join/aggregation state | TP-006–010 |
| Metrics explorer | Read model omits stored series identity; UI groups by service/name | TP-011/012 |
| Multi-replica live view | SSE is process-local; log preview polls shared storage, incident alerts lack the same polling | TP-013/014 |
| Dual-store write | ACK waits for required writes; there is no cross-database atomic commit | TP-016 |
| Production qualification | Current audit did not run database integration, E2E, load or restore drills | TP-019/020; [validation record](audit/AUDIT_PROGRESS.md) |

## Configuration

The backend reads all of its settings from environment variables. This page explains where they are
loaded from, which source wins when the same setting appears more than once, and how variable names
map to settings.

### Sources

The backend reads at most one environment file:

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
Setting one variable changes only that setting. For example, `TRACEPILOT_QUEUE_WORKERS=16` leaves the
queue size, batch size, and timeouts at their defaults.

### Names and types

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

### Upgrading configuration names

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

- `TRACEPILOT_INGESTION_MAX_LOG_BODY_BYTES` defaults to 65536 and must be positive and no larger than `MAX_REQUEST_BYTES`. It bounds serialized JSON, including quotes and escapes. `MAX_ATTRIBUTE_VALUE_BYTES` independently defaults to 4096. Both HTTP and gRPC use these limits.
- A named project can use half (minimum one slot) of each receiver request pool, API query pool, event queue slot budget, and queue byte budget. Rejected temporary admission returns a retryable overload response. Idle project budget entries are removed.
- The ClickHouse client limits simultaneous reads to `max(1, MAX_CONNECTIONS / 4)`, shared by logs, traces, analytics, detection and retention. This reserves capacity for inserts. Keep the existing minimum `3 * QUEUE_WORKERS + 2`; mixed-scope event batches may schedule two scopes per worker. Budget the total pool across replicas.
- Log API pages end at the requested count or approximately 4 MiB. Always follow `next_cursor`, including when fewer records than `limit` are returned.
- Live Tail retains up to 100 recent matches and reconciles shared storage every five seconds. A gap or reconnect also requests reconciliation. It is a preview; historical pagination is the complete read path.

OTLP log partial-success messages and `tracepilot_rejected_records_total` distinguish `body_limit`, `record_limit`, and `validation`; storage-invalid records retain the `invalid` metric reason. That counter covers only permanent rejections. Records in a request answered with a retryable 503 or `Unavailable` are counted in `tracepilot_retryable_records_total` with the reason `overload`, `storage`, `unavailable`, or `cancelled`. These are fixed labels and do not include telemetry values. See the [ingestion contract](FLOW.md#ingestion-contract).


---

## Application structure

TracePilot collects OpenTelemetry traces, logs, and metrics to help you monitor service performance and investigate incidents.

| Component | Role |
| --- | --- |
| Go backend (`backend/`) | Receives telemetry, serves the console API, and runs background tasks such as incident detection. |
| React console (`frontend/`) | Lets you explore traces, search logs, monitor performance, and manage incidents by project. |
| PostgreSQL | Stores accounts, projects, tokens, incidents, webhooks, and replays. |
| ClickHouse | Stores logs, traces, and metrics and serves their queries and anomaly signals. |
| Deployment (`deploy/`) | Configures the backend and console for production. |
| AI tracing demo (`backend/cmd/aidemo`) | Reads fixture policies from disposable PostgreSQL, runs a deterministic stub or an opt-in OpenAI sandbox model, and exports OpenTelemetry traces. |

See the [quick start](../README.md#quick-start), [application flow](FLOW.md), or [AI demo flow](FLOW.md#refund-policy-demo).

Storage is grouped by feature under each database adapter. The root files compose the stores; the
feature packages own their SQL, transactions, mappings, and tests.

| Area | PostgreSQL | ClickHouse |
| --- | --- | --- |
| Accounts, projects, sessions, tokens, scope provisioning | `identity/` | — |
| Audit trail of control-plane changes | `audit/` (written in each change's transaction) | — |
| Incidents, occurrences, status, notification events | `incidents/` | — |
| Delivery queue and webhook configuration | `outbox/`, `webhooks/` | — |
| Telemetry persistence | `signals/` (incident occurrence links) | `logs/`, `traces/`, `metrics/`, `failures/` |
| Analysis and detection | `analytics/`, `detection/` (worker lease) | `analytics/`, `detection/`, `rollups/` |
| Cleanup and retention | `maintenance/` (history, policy locks) | `retention/` (partitions, deletes) |
| Pool, session settings, tracing | `client/` | `client/` |
| Schema readiness and migration | `schema/`, `migrations/` | `schema/` |

PostgreSQL's `sqlc/`, `pgbatch/`, `pglock/`, and `pgvalue/` remain shared infrastructure. Integration
tests live beside the feature they exercise and use `integration/pgtest` or `integration/chtest` for
fixtures. PostgreSQL feature suites create separate migrated databases, and ClickHouse tests create a
database per test. Runtime packages cannot import these test helpers.


---

## HTTP API architecture

`backend/internal/transport/httpapi` serves the console's REST API, the OpenAPI document, health
checks, and `/metrics`. The root package only assembles the API. The security boundary, the shared
route contract, and each feature live in their own packages. This page explains how a request moves
through them and where new code belongs.

### Layout

```text
backend/internal/transport/httpapi/
├── server.go            Server, Dependencies, New, Run, middleware chain, rate-limit classes
├── routes.go            Backends, feature assembly, route registration, OpenAPI, CORS methods
├── api/                 the contract between the router and the features
│   ├── route.go           Route, Handler, header names
│   ├── errors.go          DecodeBody, Errors.Internal, Errors.Identity
│   ├── page.go            ListPage: parse page parameters, fetch, write the page and its cursor
│   └── project.go         RequireProject, VisibleProjects
├── access/              the security boundary
│   ├── guard.go           Guard, Admit, slot pools, request deadline, cache invalidation
│   ├── authenticate.go    access-token verification, principal, project and role lookup
│   ├── environment.go     environment selection
│   ├── stream.go          access checks for open streams
│   └── cache.go           short-lived project, role, and environment caches
├── features/            one package per resource
│   ├── session/           sign-in, refresh, sign-out, current user, password change
│   ├── users/             accounts managed by the super administrator
│   ├── projects/          projects, environments, retention
│   ├── members/           project members and the audit trail
│   ├── ingesttokens/      OTLP ingest tokens
│   ├── traces/            trace search and span pages
│   ├── logs/              log search and trace logs
│   ├── analysis/          topology, metrics, telemetry quality, services, performance
│   ├── incidents/         incidents, timelines, status changes, request replay
│   ├── webhooks/          webhook endpoints and deliveries
│   ├── stream/            live telemetry stream (SSE)
│   └── health/            /health/live, /health/ready, /metrics
├── middleware/          generic HTTP middleware with no TracePilot state
├── render/              JSON responses, error envelope, pagination, parameter parsing
├── openapi/             OpenAPI schema generation
├── apitest/             the assembled API against fake stores
└── integration/         the assembled API against real PostgreSQL and ClickHouse
```

Every feature package has the same shape:

- a `Backend` interface with only the storage methods the feature calls;
- a `Handler` built by `New` from that backend and the settings the feature needs;
- `Routes()`, which declares each route next to its handler, with the request and response types
  only that feature uses.

Unit tests sit next to the code and call handlers directly. `apitest` drives the whole router: scope
enforcement on every route, sessions, admission limits, and cross-feature rules.

#### Why this split

The packages follow what changes together. A feature changes with its resource, so its routes,
handlers, and types sit in one folder. The checks every request needs, which are authentication,
scope, environment, slots, and the deadline, change together and form the security boundary, so
they live in `access`. The compiler keeps each feature to its own `Backend` interface. A handler
cannot reach storage it did not declare.

Features never import each other or `access`. They depend only on `api`, `render`, `openapi`, and
the domain and application packages. Projects and members clear the router's caches through
one-method interfaces that `access.Guard` satisfies.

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

### Authentication and authorization

```mermaid
sequenceDiagram
  participant C as Console
  participant A as access.Guard
  participant S as Storage
  C->>A: Authorization: Bearer access token
  A->>A: Verify signature, issuer, audience, expiry
  A->>S: GetUser(subject)
  A->>A: Reject disabled accounts and stale token_version
  A->>A: Temporary password allows only /auth/me and /auth/password
  alt session or platform scope
    A-->>C: Principal without a project
  else project scope
    A->>S: GetProject(path or X-Project-ID), cached
    A->>S: MemberRole(project, user), cached; the super administrator acts as owner
    A->>A: Scopes from the role must include the route scope
    A-->>C: Principal with project, role, and scopes
  end
```

- An access token only proves identity. Account state, the super administrator flag, and membership
  are read on every request, so disabling an account or changing a password ends its tokens.
- An unknown project and a project the caller cannot open both answer 403, so project names cannot
  be probed.
- Project and role lookups are cached for `TRACEPILOT_CACHE_IDENTITY_TTL` and environment lists for
  `TRACEPILOT_CACHE_SCOPE_TTL`. Handlers that change membership, rename a project, or add an
  environment clear the affected entries. A full cache starts over instead of evicting entries.
- The refresh token lives in an HttpOnly cookie on `/api/v1/auth`. The cookie is sent only with
  the `X-TracePilot-Refresh` header, and it is marked `Secure` in production, over TLS, or behind a
  trusted HTTPS proxy.
- `/metrics` is open outside production. In production it needs the scrape token or a signed-in
  super administrator.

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
  `504 QUERY_TIMEOUT` when the deadline expired. The response never includes the cause.

Handlers return after writing an error. Lower layers wrap errors with context and do not log them.

### Startup and shutdown

`New` builds the guard, the features, the router, and `http.Server` but does not listen.
`cmd/tracepilot` runs `Server.Run` as a critical component under its supervisor. `Run` listens,
marks the server ready, and serves until the application context ends. Then it:

1. marks the server not ready, so `/health/ready` answers 503;
2. closes the live stream hub, so SSE handlers return;
3. calls `http.Server.Shutdown` for up to `TRACEPILOT_APP_SHUTDOWN_TIMEOUT`, and forces the
   remaining connections closed if it expires.

`cmd/tracepilot` closes the database clients after the supervisor returns, so active requests keep
their dependencies until they finish. The only goroutines the API starts are the serve loop in `Run`
and one access watcher per open stream, which stops with the stream's context.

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
