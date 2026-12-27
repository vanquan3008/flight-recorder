# TracePilot

[![Beta](https://img.shields.io/badge/status-beta-yellow)](#mvp-scope-and-release-criteria)
[![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)](backend/go.mod)
[![React](https://img.shields.io/badge/React-20232A?logo=react&logoColor=61DAFB)](frontend/package.json)
[![OpenTelemetry](https://img.shields.io/badge/OpenTelemetry-F5A800?logo=opentelemetry&logoColor=black)](#send-telemetry)
[![MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

TracePilot is a self-hosted observability platform for OpenTelemetry traces, logs, and metrics. Use its React console to follow a failed trace to the logs, see which services are affected, and investigate the incident.

[Architecture](#architecture) · [Quick start](#quick-start) · [Send telemetry](#send-telemetry) · [Deployment](#production-deployment) · [Development](#development) · [Reference](#reference)

[Tài liệu tiếng Việt](docs/README.md) · [Thực hành benchmark](docs/README.md#benchmark) · [Kế hoạch đánh giá tải](docs/README.md#đánh-giá-tải)

## Features

- Explore traces, correlate spans with logs, and follow incoming events in Live Tail.
- Search logs by text, severity, service, or any attribute, and zoom in from a chart of logs over time.
- View service topology and performance trends, investigate incidents, and review root-cause evidence.
- Manage projects, environments, member roles, ingest tokens, and audit history: each project has its own trail, and the super administrator reads the platform trail of account changes.
- Set alert rules on error rate, latency, or a service that stops sending, and preview them on the last day before saving.
- Give an incident an owner, keep notes on it, and send a missed webhook again.
- Rotate ingest tokens without a gap, and see when each was last used.
- Add two-step sign-in with an authenticator app, and require it for administrators or for everyone.
- Back up both databases on a schedule, recover PostgreSQL to any moment, and get an alert when backups stop.
- Export logs and the audit trail, which also records sign-ins and every export, as CSV or JSON.
- Send signed webhooks and replay HTTP requests when those features are enabled.

## Architecture

One Go process runs the OTLP receiver, the REST API, and the background workers. ClickHouse stores every log, span, and metric point. PostgreSQL stores accounts, projects, tokens, incidents, webhooks, replays, and the audit trail; it holds no telemetry. The exporter receives its acknowledgment only after ClickHouse stores the batch and the PostgreSQL transaction for its failures commits. Redis is optional: it shares the ingest-token cache and the API rate limits between replicas.

![TracePilot architecture: producers send OTLP through bounded pipelines; eventWriter writes raw and failure telemetry to ClickHouse then incident metadata to PostgreSQL; the console uses scoped REST and process-local SSE, with shared-store polling for the live log preview](docs/images/architecture-overview.svg)

See the [application flow](docs/FLOW.md) for each path in detail.

The [2026-12-13 system audit](docs/audit/SYSTEM_ASSESSMENT.md) includes an [implementation checklist](docs/audit/MASTER_CHECKLIST.md#checklist-triển-khai), [six-phase roadmap](docs/audit/DEVELOPMENT_ROADMAP.md), and [query/capacity plan](docs/audit/QUERY_SCALABILITY.md). The [updated diagrams](docs/diagrams.html#audit-current) separate current behavior from proposed work; see the [validation record](docs/audit/AUDIT_PROGRESS.md) for checks run and remaining qualification.

## Requirements

| Dependency | Purpose |
| --- | --- |
| Go, using the version declared in [`backend/go.mod`](backend/go.mod) | Run or build the backend from source |
| Node.js 24 and npm, matching [`frontend/.nvmrc`](frontend/.nvmrc) | Run or build the console from source |
| PostgreSQL | Store accounts, projects, tokens, incidents, webhooks, and replays |
| ClickHouse | Store logs, traces, and metrics |
| Redis (optional) | Ingest-token cache and rate limits shared between replicas |

Provision PostgreSQL and ClickHouse separately. For a fresh setup, create the PostgreSQL database before running migrations. Use database credentials that can apply the schemas. The ClickHouse migration can create its configured database. For development, you can [start ClickHouse locally](#local-clickhouse).

## Quick start

Run the commands from the repository root. The examples use PowerShell.

### 1. Configure the backend

```powershell
if (-not (Test-Path backend/.env)) {
    Copy-Item backend/.env.example backend/.env
}
```

Set the following values in `backend/.env`. Variables already set in the shell take precedence over the file. See [the backend template](backend/.env.example) for every setting and its default, and [Configuration](docs/FLOW.md#configuration) for the groups and precedence rules.

| Setting | What to enter |
| --- | --- |
| `TRACEPILOT_DATABASE_URL` | Connection URL for your PostgreSQL database. URL-encode special characters in the password. |
| `TRACEPILOT_CLICKHOUSE_ADDRESSES` | ClickHouse native TCP addresses as `host:port`, comma-separated, for example `localhost:9000`. The HTTP port is not supported. |
| `TRACEPILOT_CLICKHOUSE_DATABASE`, `TRACEPILOT_CLICKHOUSE_USERNAME`, `TRACEPILOT_CLICKHOUSE_PASSWORD` | Your ClickHouse database and credentials. |
| `TRACEPILOT_AUTH_JWT_SECRET` | A persistent random secret of at least 32 characters. Use `openssl rand -hex 32` if OpenSSL is installed, or the PowerShell example below. |

<details>
<summary>Generate a secret with PowerShell</summary>

```powershell
$secretBytes = New-Object byte[] 32
$random = [System.Security.Cryptography.RandomNumberGenerator]::Create()
$random.GetBytes($secretBytes)
$random.Dispose()
[Convert]::ToBase64String($secretBytes)
```

</details>

### 2. Migrate and start the backend

```powershell
go -C backend run ./cmd/tracepilot migrate postgres up
if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL migration failed.' }
go -C backend run ./cmd/tracepilot migrate clickhouse up
if ($LASTEXITCODE -ne 0) { throw 'ClickHouse migration failed.' }

go -C backend run ./cmd/tracepilot serve
```

`migrate postgres up` and `migrate clickhouse up` apply the PostgreSQL and ClickHouse schemas independently. With Make installed, `make start` or `make dev` runs both steps before starting the server. Existing installations should review [schema migrations](#schema-migrations) before upgrading.

### 3. Launch the console

In a second terminal, from the repository root:

```powershell
if (-not (Test-Path frontend/.env)) {
    Copy-Item frontend/.env.example frontend/.env
}
npm --prefix frontend ci
if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed.' }
npm --prefix frontend run dev
```

Leave both servers running. On a fresh installation, open a third terminal at the repository root and follow [First sign-in](#first-sign-in). If you already have an account, open [localhost:5173](http://localhost:5173) and sign in. Vite proxies `/api` and `/health` to the backend on port `8080`.

#### First sign-in

TracePilot has exactly one super administrator, and nobody can sign up on their own. After migration, run `create-admin` once to create it. It is the same command used in production. The command needs only PostgreSQL, so the backend does not have to be running.

```powershell
$secret = Read-Host 'Administrator password' -AsSecureString
[Net.NetworkCredential]::new('', $secret).Password |
    go -C backend run ./cmd/tracepilot create-admin --email admin@tracepilot.local --name Admin --password-stdin
Remove-Variable secret
```

```bash
read -r -s -p 'Administrator password: ' ADMIN_PASSWORD; printf '\n'
printf '%s' "$ADMIN_PASSWORD" | go -C backend run ./cmd/tracepilot create-admin --email admin@tracepilot.local --name Admin --password-stdin
unset ADMIN_PASSWORD
```

- The password must be 12–256 characters and is read from stdin, so it stays out of the shell history and the process list. Windows PowerShell 5.1 sends piped text as ASCII. Use an ASCII password, or set `$OutputEncoding = [Text.UTF8Encoding]::new($false)` first.
- The command succeeds only once. Any later run, with any email, exits with code 1 because the super administrator already exists. The database refuses a second one as well.
- The super administrator creates every other account in **Settings → Accounts**. Each person signs in with a temporary password and must replace it before using the console. Project owners and admins then grant access in **Settings → Members**.

Sign in at [localhost:5173](http://localhost:5173), create a project and an environment, then [send telemetry](#send-telemetry).

<details>
<summary>Run the quick start in Bash</summary>

```bash
test -e backend/.env || cp backend/.env.example backend/.env
```

Edit the settings from step 1, then run:

```bash
go -C backend run ./cmd/tracepilot migrate postgres up &&
  go -C backend run ./cmd/tracepilot migrate clickhouse up &&
  go -C backend run ./cmd/tracepilot serve
```

In a second terminal:

```bash
test -e frontend/.env || cp frontend/.env.example frontend/.env
npm --prefix frontend ci && npm --prefix frontend run dev
```

For a fresh database, run the Bash command under [First sign-in](#first-sign-in) in a third terminal.

</details>

## Send telemetry

1. Create a project in the console and select or create an environment.
2. As the project owner, open **Settings → Ingest tokens** and create a token.
3. Set these variables in the terminal that starts your OpenTelemetry-instrumented application. Replace the token and environment with your own values.

```powershell
$env:OTEL_SERVICE_NAME = 'my-service'
$env:OTEL_EXPORTER_OTLP_ENDPOINT = 'http://localhost:4318'
$env:OTEL_EXPORTER_OTLP_PROTOCOL = 'http/protobuf'
$env:OTEL_EXPORTER_OTLP_HEADERS = 'authorization=Bearer%20<ingest-token>,x-environment=development'
```

In Bash, use `export NAME='value'` for the same variables. Generate traffic and open **Traces** in the selected environment. Open a trace to inspect its spans and any logs that carry its trace ID.

<details>
<summary>Generate sample traces locally</summary>

With the backend running and a development administrator created, run from the repository root:

```powershell
go -C backend run ./cmd/loadgen -email admin@tracepilot.local -password admin-password-123 -spans-per-second 16 -spans-per-request 8 -warmup 0s -duration 5s
```

The command creates a project named `Load <timestamp>` and an environment named `load`. Select them in the console and open **Traces**. Pass the account with `-email` and `-password`, or set `TRACEPILOT_LOAD_EMAIL` and `TRACEPILOT_LOAD_PASSWORD`.

</details>

| Interface | Local default |
| --- | --- |
| Console | [http://localhost:5173](http://localhost:5173) |
| Management API | `http://localhost:8080/api/v1` (console access token) |
| OTLP/HTTP | `http://localhost:4318` (ingest token). Supports Protobuf or JSON on `/v1/traces`, `/v1/logs`, and `/v1/metrics`. |
| OTLP/gRPC | `localhost:4317` (ingest token) |
| Health | [`/health/live`](http://localhost:8080/health/live) checks the process. [`/health/ready`](http://localhost:8080/health/ready) checks both databases. |

If readiness returns `503`, check both database connections and the migration status. If the exporter gets `401`, check that the authorization header contains an active **ingest token**. If an export succeeds and the console is empty, check the selected project, environment, and time range.

### Try the refund policy AI tracing demo

The pilot reads a refund policy from PostgreSQL and returns a trace ID with its answer. It sends spans and correlated logs directly to TracePilot. The Go log sender uses the standard library. [Current pilot diagram](docs/FLOW.md#refund-policy-demo)

Start TracePilot, select a project and environment, and create an ingest token as described above. Start a disposable PostgreSQL database for the demo.

```powershell
docker run -d --rm --name tracepilot-ai-demo-db -p 127.0.0.1:15432:5432 -e POSTGRES_USER=aidemo -e POSTGRES_PASSWORD=aidemo-only -e POSTGRES_DB=aidemo postgres:17.12-alpine
docker exec tracepilot-ai-demo-db pg_isready -h 127.0.0.1 -U aidemo -d aidemo
```

After PostgreSQL accepts connections, add these settings to `backend/.env`. Replace the ingest token and use the selected environment's name.

```dotenv
TRACEPILOT_AI_DEMO_DATABASE_URL=postgres://aidemo:aidemo-only@127.0.0.1:15432/aidemo?sslmode=disable
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://127.0.0.1:4318/v1/traces
OTEL_EXPORTER_OTLP_LOGS_ENDPOINT=http://127.0.0.1:4318/v1/logs
OTEL_EXPORTER_OTLP_HEADERS='authorization=Bearer%20<ingest-token>,x-environment=development'
```

From the repository root, start the demo with `go -C backend run ./cmd/aidemo`. In a second terminal, send both requests.

```powershell
Invoke-RestMethod -Method Post http://127.0.0.1:8090/ask -ContentType application/json -Body '{"policy_version":1}'
Invoke-RestMethod -Method Post http://127.0.0.1:8090/ask -ContentType application/json -Body '{}'
```

With the default model stub, version `1` returns a 14-day refund window. The default policy selection is version `2`, which returns 30 days. Both responses return HTTP `200` and include a `trace_id`. In **Traces**, select the same project and environment, search by that ID, and open `policy.retrieve` to see `demo.policy.version`. Its `SELECT refund_policies` child shows the database call. The `chat refund-demo` span shows the prompt version and model identifiers. **Correlated logs** shows `policy.retrieved`, `generation.completed`, and `request.completed` as their batches arrive. Use **Logs for this span** to isolate one step. Direct export contains metadata. The service also writes its structured logs to stderr.

Set `OTEL_EXPORTER_OTLP_LOGS_HEADERS` to override the shared headers for logs only. Clear any stale `OTEL_EXPORTER_OTLP_TRACES_HEADERS` that could override the shared trace credentials. Leave `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` unset to keep only the local log sink. Use HTTPS for production receiver URLs.

Stop the demo with Ctrl+C, then run `docker stop tracepilot-ai-demo-db` to discard its database. [Demo flow](docs/FLOW.md#refund-policy-demo)

From Log explorer, **Open trace** selects the producing span when its ID is available. Use **Back to trace** to restore that selection after filtering the logs. [Console investigation flow](docs/FLOW.md#11-live-telemetry-and-trace-waterfall)

### Run the demo with an OpenAI sandbox model

Add a model available to your OpenAI sandbox project and its API key to `backend/.env`, then restart `aidemo`. Leave the model unset to use the deterministic stub.

```dotenv
TRACEPILOT_AI_DEMO_OPENAI_MODEL=<model-id-for-your-project>
TRACEPILOT_AI_DEMO_OPENAI_API_KEY=<sandbox-api-key>
```

The demo sends its fixed instruction and the selected fixture policy to the Responses API. It sets `store=false` and limits output to 256 tokens. `POST /ask` returns `504` when the model call times out and `502` for other provider failures, including refusals or incomplete responses. These responses include the trace ID and selected policy version. [OpenAI Responses API](https://developers.openai.com/api/reference/resources/responses/methods/create)

Run the stale and current policy requests again. In TracePilot, open `chat openai` to see the requested model, the model reported by the provider when available, and the generation status.

## Production deployment

Use Docker Engine 25+ with BuildKit and Docker Compose 2.24+ for the container workflow. [`deploy/compose.yaml`](deploy/compose.yaml) connects to external PostgreSQL and ClickHouse services. The backend starts after both migration jobs succeed. The console starts once the backend is healthy.

### Container images

Build from the repository root or use tagged release images.

```powershell
docker build --target server -t tracepilot:local backend
docker build --target console -t tracepilot-console:local frontend
```

The backend runs as UID 65532 in a distroless image. The console runs as UID 101 in nginx and proxies API requests to the backend. Both images accept `VERSION`, `COMMIT`, and `BUILD_TIME` as build arguments. Pass `--platform linux/arm64` to build ARM images. Running them on amd64 requires emulation.

For a same-origin setup, leave the console build argument `VITE_API_BASE_URL` empty and set the runtime upstream `TRACEPILOT_API_UPSTREAM` in `frontend/.env`. For a separate API origin, set `VITE_API_BASE_URL` at build time, allow the console origin in the backend's CORS configuration, and allow the API origin in the console's Content Security Policy. [Frontend configuration template](frontend/.env.example)

### Stack and configuration

Run these Bash commands from the repository or extracted release bundle on the deployment host.

```bash
umask 077
test -e backend/.env || cp backend/.env.example backend/.env
test -e frontend/.env || cp frontend/.env.example frontend/.env
mkdir -p certs
chmod 755 certs
```

| Location | Production configuration |
| --- | --- |
| `backend/.env` | Set database endpoints reachable from the containers. Use PostgreSQL with `sslmode=verify-full`. Set `TRACEPILOT_CLICKHOUSE_TLS_ENABLED=true` and point `TRACEPILOT_CLICKHOUSE_ADDRESSES` at the secure native port, usually 9440. |
| `backend/.env` | Generate three separate persistent secrets with `openssl rand -hex 32` for `TRACEPILOT_AUTH_JWT_SECRET`, `TRACEPILOT_AUTH_INGEST_JWT_SECRET`, and `TRACEPILOT_HTTP_METRICS_TOKEN`. |
| `backend/.env` | Set `TRACEPILOT_HTTP_ALLOWED_ORIGINS` to the HTTPS console origin, `TRACEPILOT_HTTP_TRUSTED_PROXIES` to `172.30.90.1/32,172.30.90.3/32` for the supplied network. |
| `frontend/.env` | Set `TRACEPILOT_API_UPSTREAM=http://tracepilot:8080`. |
| `certs/` | Store public CA certificates here. Compose mounts the directory at `/etc/tracepilot`. Use mode `644` for public CA files so the backend can read them. Keep TLS private keys with the host proxy. |

Set the PostgreSQL CA in the connection URL with `sslrootcert=/etc/tracepilot/postgres-ca.pem`. For a private ClickHouse CA, set `TRACEPILOT_CLICKHOUSE_TLS_CA_FILE=/etc/tracepilot/clickhouse-ca.pem`. Use single quotes around values with literal `$` characters in Compose env files.

Compose enables production validation and disables auto-migration during `serve`. Both migration jobs use the backend image. Host ports bind to loopback (`8080` for the API, `8081` for the console, `4317` for OTLP/gRPC and `4318` for OTLP/HTTP). If you change the Compose subnet, update the gateway, static IPs, and trusted proxy CIDRs together. Keep the stop grace period longer than the request shutdown and pipeline drain deadlines.

Use a private native TCP endpoint for ClickHouse. Set `TRACEPILOT_CLICKHOUSE_TLS_CA_FILE` if the server uses a private CA. A load balancer on this path must forward TCP traffic.

### Start and verify

The defaults below match the local builds. Export your registry or offline bundle tags first to use those images.

```bash
export TRACEPILOT_BACKEND_IMAGE="${TRACEPILOT_BACKEND_IMAGE:-tracepilot:local}"
export TRACEPILOT_CONSOLE_IMAGE="${TRACEPILOT_CONSOLE_IMAGE:-tracepilot-console:local}"

docker compose -f deploy/compose.yaml config --quiet &&
  docker compose -f deploy/compose.yaml up --wait --wait-timeout 180
docker compose -f deploy/compose.yaml ps -a
```

Verify that `migrate-postgres` and `migrate-clickhouse` both exited with code 0 and that both application containers are healthy. If startup fails, inspect `docker compose -f deploy/compose.yaml logs migrate-postgres migrate-clickhouse tracepilot tracepilot-console`.

For a fresh database, create the super administrator interactively. The command records an audit event, visible in **Settings → Platform audit**, and succeeds only once. Every other account is created by the super administrator in the console.

```bash
read -r -s -p 'Administrator password: ' ADMIN_PASSWORD
printf '\n'
printf '%s' "$ADMIN_PASSWORD" | docker compose -f deploy/compose.yaml run --rm -T migrate-postgres \
  create-admin --email operator@your-domain.com --name "Administrator" --password-stdin
unset ADMIN_PASSWORD
```

Configure the host HTTPS proxy with [`deploy/nginx.conf.example`](deploy/nginx.conf.example). Replace the example DNS names and certificate paths, run `sudo nginx -t`, and reload nginx. The example exposes the HTTPS console and OTLP/HTTP on separate hostnames and supports SSE for Live Tail. Public OTLP/gRPC requires a TLS/HTTP2 ingress.

Before switching exporters, verify HTTPS sign-in and session refresh, an OTLP export with a new token, correlated trace and log reads, and Live Tail.

### Monitor TracePilot

[deploy/monitoring/alerts.yaml](deploy/monitoring/alerts.yaml) holds Prometheus alerting rules for TracePilot itself: process or database down, rejected telemetry, a full queue, storage errors, slow or failing API requests, stopped detection, failing retention, and failing webhooks. Run Prometheus outside TracePilot, because a system cannot report its own outage.

```yaml
rule_files:
  - /etc/prometheus/tracepilot-alerts.yaml
scrape_configs:
  - job_name: tracepilot # the rules expect this name
    authorization:
      credentials_file: /etc/prometheus/tracepilot-metrics-token # TRACEPILOT_HTTP_METRICS_TOKEN
    static_configs:
      - targets: ["tracepilot.internal:8080"]
```

Each alert says what to look at first, and the [runbook](docs/RUNBOOK.md) (Vietnamese) has the steps. The thresholds are starting points: adjust them after a [load test](#load-testing). A test checks that every metric the rules and the dashboard name exists.

[deploy/monitoring/compose.yaml](deploy/monitoring/compose.yaml) starts Prometheus, Alertmanager, and Grafana with these rules and a TracePilot dashboard. Put the metrics token in `deploy/monitoring/metrics-token` and the address alerts go to in `deploy/monitoring/webhook-url`, then:

```bash
TRACEPILOT_TARGET=tracepilot.internal:8080 GRAFANA_ADMIN_PASSWORD='<password>' docker compose -f deploy/monitoring/compose.yaml up -d
```

The stack's files are checked for syntax and metric names, but it has not been started in this repository's tests: check the image versions in the file against your registry first.

### Collector with a disk queue

SDK exporters retry from memory for about a minute, so a longer outage loses telemetry. For heavy load or longer outages, run the OpenTelemetry Collector from [`deploy/collector`](deploy/collector/compose.yaml) next to your applications. It keeps telemetry on disk until TracePilot confirms that it is stored.

```bash
export TRACEPILOT_OTLP_ENDPOINT=https://otlp.your-domain.com
export TRACEPILOT_ENVIRONMENT=production
read -r -s -p 'Ingest token: ' TRACEPILOT_INGEST_TOKEN && export TRACEPILOT_INGEST_TOKEN
docker compose -f deploy/collector/compose.yaml up -d
```

Point the applications at `http://localhost:4318` or `localhost:4317`, without a token: the Collector adds it.

- **One Collector per project and environment.** The Collector does not authenticate senders, so its ports bind to loopback. Do not expose them.
- **Check the token first.** The Collector accepts telemetry and then drops it if TracePilot rejects the token. Send a test log and find it in the console. To rotate a token, move the Collector to the new one before you revoke the old one.
- **Disk.** Logs, traces, and metrics may each queue up to 2 GB (`queue_size`). A full queue refuses senders, which then retry. Telemetry waits in the `queue` volume; `docker compose down -v` deletes it.
- **Watch the queue** at `http://localhost:8888/metrics`: `otelcol_exporter_queue_size` grows during an outage, and any `otelcol_exporter_send_failed_*` count is lost telemetry.
- **Ports.** `4317` and `4318` are also what TracePilot publishes. Change the host ports to run both on one machine.

### Updates and recovery

Pause exporters, stop the console and backend to drain accepted work, and back up **both databases**. Rehearse the upgrade on restored copies and keep the previous images and configuration. Review [schema compatibility](#schema-migrations), particularly the consolidated PostgreSQL baseline and migrations `000002` and `000004`.

```bash
docker compose -f deploy/compose.yaml stop tracepilot-console tracepilot
# After backing up both databases, set the two image variables to new immutable tags.
docker compose -f deploy/compose.yaml config --quiet &&
  docker compose -f deploy/compose.yaml up --wait --wait-timeout 180
```

Repeat the startup and telemetry checks before resuming exporters. Roll back the application only to a version compatible with the current schemas. Use the rehearsed database restore procedure for incompatible changes.

<details>
<summary>Database backups and migration recovery</summary>

For scheduled backups with point-in-time recovery, use the [backup job](deploy/backup/README.md). The commands below take one manual backup before an upgrade.

Take backups of both stores after draining ingestion so they reflect the same point in the workflow. Restore to fresh databases and verify them before routing traffic.

```bash
pg_dump -Fc -d "$TRACEPILOT_DATABASE_URL" -f tracepilot.dump
createdb tracepilot_restore && pg_restore --no-owner -j 2 -d tracepilot_restore tracepilot.dump

clickhouse-client --query "BACKUP DATABASE tracepilot TO File('/backups/tracepilot-backup')"
clickhouse-client --query "RESTORE DATABASE tracepilot AS tracepilot_restore FROM File('/backups/tracepilot-backup')"
```

For the ClickHouse example, allow `/backups/` in the server backup configuration and make the directory writable by the ClickHouse user. Point `TRACEPILOT_DATABASE_URL` and `TRACEPILOT_CLICKHOUSE_DATABASE` at the restored pair, then check both migration statuses and `/health/ready`.

A dirty journal blocks migration and startup. Compare the actual schema with a verified reference at the intended version. Verify whether the DDL completed before repairing the journal, or restore the backups and retry. PostgreSQL uses `schema_migrations`. ClickHouse uses `tracepilot_schema_migrations`; a verified clean row supersedes the dirty row for the same version. The PostgreSQL recovery path was rehearsed, while the ClickHouse journal repair remains unverified.

</details>

### Offline release bundle

<details>
<summary>Package, verify, and load images</summary>

```powershell
powershell -ExecutionPolicy Bypass -File scripts/package-release.ps1 -Version 0.1.0-rc.1
```

The script builds and smoke-tests both images. It writes an archive and SHA-256 file under `bin/releases/`. Linux amd64 is the default. Use `-Platform linux/arm64` for ARM and have emulation available if smoke tests run on amd64. The bundle contains the images, metadata, sample env files, `deploy/compose.yaml`, the Collector sample without its image, and docs. Builds from modified sources are marked dirty and include input hashes.

On the target Linux host, replace `<version>` with the archive version.

```bash
set -euo pipefail
sha256sum -c 'tracepilot-<version>-linux-amd64.tar.gz.sha256'
tar -xzf 'tracepilot-<version>-linux-amd64.tar.gz'
cd 'tracepilot-<version>-linux-amd64'
sha256sum -c SHA256SUMS
docker load -i images.tar
export TRACEPILOT_BACKEND_IMAGE="$(sed -n '1p' images.txt)"
export TRACEPILOT_CONSOLE_IMAGE="$(sed -n '2p' images.txt)"
docker run --rm "$TRACEPILOT_BACKEND_IMAGE" version
```

Use these exported tags when you complete [configuration](#stack-and-configuration) and [startup](#start-and-verify).

</details>

## Development

Run `make fmt` before submitting Go changes. It uses a pinned version of
`goimports`, which applies Go formatting and groups imports as standard library,
external dependencies, then `github.com/vanquan3008/tracepilot` packages.
`make fmt-check` checks the same convention without changing files and runs in CI.
The workspace settings enable formatting and import organization on save with
the Go extension in VS Code and compatible editors. EditorConfig defines tabs
for Go and four spaces for SQL. Go formatters do not format SQL inside strings.

PostgreSQL application queries belong in `backend/db/queries/*.sql`; regenerate
their Go bindings with `make sqlc-generate`. Never edit generated sqlc files.
ClickHouse multiline queries and aggregate column fragments belong in the owning
storage package's `sql/*.sql` directory and are embedded by `queries.go`.
Their `%s` placeholders accept only SQL fragments controlled by Go code, such as
column lists, WHERE terms and query settings. Pass all request values separately
as typed ClickHouse parameters (`{name:Type}`), never through `fmt.Sprintf`.
Escape a literal percent as `%%` in a template used by `fmt.Sprintf`.
Keep SQL keywords uppercase and use four spaces for indentation. Short predicates,
shared read-column lists and operational schema/retention statements may stay in Go.

### Local ClickHouse

Skip this step if you already have a ClickHouse server. The [local Compose stack](deploy/docker-compose.yaml) starts ClickHouse and CH-UI. Supply PostgreSQL separately. The [production stack](deploy/compose.yaml) uses external databases.

In the repository root, create a private `.env` file. Keep existing credentials if you are reusing a data volume. Replace both placeholders with separate random values before the first start.

```dotenv
CLICKHOUSE_DB=tracepilot
CLICKHOUSE_USER=tracepilot
CLICKHOUSE_PASSWORD=<database-password>
CH_UI_APP_SECRET_KEY=<ui-secret>
```

```powershell
docker compose --env-file .env -f deploy/docker-compose.yaml config --quiet
if ($LASTEXITCODE -ne 0) { throw 'Check the local ClickHouse settings.' }
docker compose --env-file .env -f deploy/docker-compose.yaml up -d
docker compose --env-file .env -f deploy/docker-compose.yaml ps
```

Wait for ClickHouse to become healthy. For a backend running on the host, set `TRACEPILOT_CLICKHOUSE_ADDRESSES=localhost:9000` in `backend/.env`. Copy the database, user and password into the [matching backend variables](#1-configure-the-backend). Open [CH-UI](http://127.0.0.1:3488) to inspect the database. Keep the UI secret in the root file.

### Development checks

Run these checks after installing frontend dependencies with `npm --prefix frontend ci`.

```powershell
go -C backend run github.com/rhysd/actionlint/cmd/actionlint@v1.7.9 ../.github/workflows/ci.yml ../.github/workflows/release.yml
go -C backend test ./...
go -C backend vet ./...
go -C backend build ./...
npm --prefix frontend audit --audit-level=moderate
npm --prefix frontend run lint
npm --prefix frontend run test
npm --prefix frontend run build
```

The frontend build runs the TypeScript check and writes to `frontend/dist`. On Linux with Make, run `make workflow-check size-check` to validate workflows and the 300-line source limit. [CI](.github/workflows/ci.yml) also runs Go tests with `-race` and Playwright against disposable databases. Failed browser runs keep available server logs and screenshots as a workflow artifact for five days.

Database integration tests run against disposable stores. Set `TRACEPILOT_INTEGRATION_TEST=1` and
`TRACEPILOT_DATABASE_URL` to a disposable PostgreSQL test database. Feature and migration suites create
and drop their own databases, so the PostgreSQL test role needs `CREATE DATABASE`. Enable ClickHouse
integration with `TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1` and `TRACEPILOT_CLICKHOUSE_TEST_ADDRESS`
(a native `host:port`). Integration tests and benchmarks live beside each storage feature; shared
fixtures remain under `integration/pgtest` and `integration/chtest`. Run ClickHouse benchmarks with
`go -C backend test -run '^$' -bench . ./internal/storage/clickhouse/...`, or use `make bench-postgres`
for PostgreSQL incident occurrence writes.

### Schema migrations

| Database | Commands after `migrate` | Migration files | Journal |
| --- | --- | --- | --- |
| PostgreSQL | `postgres up`, `postgres down STEPS`, `postgres status`, `postgres version` | [PostgreSQL migrations](backend/db/postgres/migrations/) | `schema_migrations` |
| ClickHouse | `clickhouse up`, `clickhouse status` | [ClickHouse migrations](backend/db/clickhouse/migrations/) | `tracepilot_schema_migrations` |

Run `migrate postgres up` and `migrate clickhouse up` independently. Each database retains its own applied versions and validates only its own database configuration. Rerun a command after resolving a connectivity error, or inspect and repair a dirty migration before retrying. `make migrate` / `make migrate-postgres` runs PostgreSQL migrations, and `make migrate-clickhouse` runs ClickHouse migrations.

Inspect the current and target versions, pending versions, and dirty state with these read-only commands.

```powershell
go -C backend run ./cmd/tracepilot migrate postgres status
go -C backend run ./cmd/tracepilot migrate clickhouse status
```

The independent flags `TRACEPILOT_DATABASE_AUTO_MIGRATE` and `TRACEPILOT_CLICKHOUSE_AUTO_MIGRATE` default to `false`. Setting a flag to `true` applies its pending SQL before opening listeners or starting workers. Migration failure stops startup.

> [!IMPORTANT]
> **Data loss warning.** Back up both databases and verify the restore before upgrading. PostgreSQL migrations `000002` and `000004` drop telemetry tables without copying their contents to ClickHouse. If those tables contain data you need, export and verify the data before migrating. Check that the target migration history matches the installed schema.

The PostgreSQL baseline has no down migration. ClickHouse has no automatic downgrade. Review the SQL and test recovery on a copy before changing an existing installation.

| Migration | Operational check |
| --- | --- |
| PostgreSQL `000005` | Ensure at most one account has `platform_admin` before applying the unique constraint. |
| ClickHouse `000010`–`000013` | Allow space for a second copy of metric points. Check `TRACEPILOT_CLICKHOUSE_MIGRATION_TIMEOUT` against the measured copy time. Metric history can be incomplete during the copy. |
| ClickHouse `000014` and PostgreSQL `000008`–`000009` | Create `tracepilot_failure_events` in ClickHouse first. Stop all backend replicas before migrating PostgreSQL. Export any required incident envelopes before the table is dropped. |
| ClickHouse `000015` | Verify the fingerprint and stack trace columns exist before starting the backend. |
| ClickHouse `000016`–`000019` | Allow space for a second copy of the logs, and check `TRACEPILOT_CLICKHOUSE_MIGRATION_TIMEOUT` against the measured copy time; a trial with 3 CPUs copied about 50,000 logs per second. Log history is incomplete during the copy. The new table takes the partitions in `TRACEPILOT_CLICKHOUSE_LOG_PARTITION`; set it before upgrading, as [a later change needs a new table](docs/FLOW.md#10-partitioning-and-retention). |
| PostgreSQL `000010` | Existing incidents acquire an issue when a matching failure recurs. |
| PostgreSQL `000011` | Adds a command hash to replay executions for idempotency. |
| PostgreSQL `000017` | Converts project retention from days to hours. Stop all backend replicas before migrating: older ones cannot read the policy. |

The ClickHouse runtime account needs `INSERT` and `SELECT` on every TracePilot table, and `ALTER DELETE` and `ALTER DROP PARTITION` on `tracepilot_log_records`, `tracepilot_spans`, `tracepilot_failure_events`, `tracepilot_trace_index`, `tracepilot_metric_points`, `tracepilot_span_minutes`, `tracepilot_span_minute_marks`, and `tracepilot_span_minute_done` for retention, and it must be able to read `system.parts` and `system.mutations`. Existing projects inherit `TRACEPILOT_STORAGE_RETENTION_MAX_AGE` until their owner sets an override.

For SQL changes, add a new versioned migration, update the named queries, regenerate SQLC with `make sqlc-check`, adapt the storage layer, and test on a disposable database. Keep already-applied migration files intact. Update database constraints when changing incident statuses, severity levels, or supported webhook events.

### Contributing and security

Keep changes focused and cover behavior changes with regression tests. Update the [flow documentation](docs/FLOW.md) and [diagrams](docs/diagrams.html) when a flow changes. Update the [Postman collection](docs/tracepilot.postman_collection.json) when routes or ingestion behavior change.

Keep credentials and real telemetry out of commits. Report vulnerabilities privately through the repository's security reporting channel. In production, use HTTPS, persistent secrets, and review the destination allowlist before enabling HTTP replay.

<details>
<summary>Application releases</summary>

Application releases use SemVer tags such as `v0.1.0-beta.1`. Application tags and database migration versions advance independently. The [release workflow](.github/workflows/release.yml) runs CI and publishes Linux binaries and backend and console images with SBOMs, provenance, and keyless signatures. The console image uses the same tag and the `-console` repository suffix. Published images include source and build metadata, and `tracepilot version` reports it.

Both images are pushed by digest first. The workflow signs, verifies and smoke-tests both digests before assigning release tags. Tags such as `v0.1.0-beta.1` and `v0.1.0-rc.1` create GitHub prereleases.

When preparing a release, synchronize the private frontend package and lockfile if needed with `npm --prefix frontend version 0.1.0-beta.1 --no-git-tag-version`. Use a new version for each publication.

</details>

## MVP scope and release criteria

The main journey is project setup → token creation → telemetry ingest → failed trace and correlated logs → incident investigation.

- Pass Go and frontend checks, both database integration suites, and the browser smoke test.
- Rehearse fresh installation, restart with existing data, migration recovery, and restoration of both databases.
- Measure a representative workload. Record throughput, rejections, query latency, resource use, and drain time.
- Verify the complete browser journey with a regular member and a second project and environment to check scope isolation.

### Load testing

Use disposable databases and a test account with permission to create projects. Set `TRACEPILOT_LOAD_EMAIL` and `TRACEPILOT_LOAD_PASSWORD` in the shell. For a protected metrics endpoint, also set `TRACEPILOT_HTTP_METRICS_TOKEN`. Each run creates a project, environment and token and writes real telemetry.

The command below requests a one-minute workload. Treat the rates as inputs to the test. Measure successful writes and reads, latency, rejections and drain time on the target hardware.

```powershell
go -C backend run ./cmd/loadgen -spans-per-second 500 -logs-per-second 500 -spans-per-request 512 -logs-per-request 512 -reads-per-second 5 -duration 60s
```

To run a mixed workload, add `-projects 3 -metric-points-per-second 100`. The offered rates are split across the projects. To populate historical data before measuring, add `-prefill 5m -history 167h`. The prefill stage sends telemetry at the configured rates and spreads its timestamps across the specified history. Its duration controls how many records are sent. Size it for the retained volume you want to test and keep the timestamp range within your retention policy. Use `-read-window 24h` to query a day of retained data and `-duration 60m` for an hour-long measurement.

See the [capacity plan](docs/README.md#đánh-giá-tải) for workload selection and [workload budgets](docs/FLOW.md#log-and-workload-budgets) for connection sizing.

Known operational limits are documented in [Application flow](docs/FLOW.md#12-known-limits).

## Reference

- [Documentation guide (Vietnamese)](docs/README.md)
- [Application flow and package map](docs/FLOW.md#application-structure)
- [Roadmap and release evidence](docs/ROADMAP.md#release-evidence)
- [Configuration](docs/FLOW.md#configuration)
- [HTTP API architecture](docs/FLOW.md#http-api-architecture)
- [Diagrams and searchable source map](docs/diagrams.html) (open in a browser)
- [Backups and restore](deploy/backup/README.md)
- [Operations runbook (Vietnamese)](docs/RUNBOOK.md)
- [Enterprise checklist (Vietnamese)](docs/ENTERPRISE.md)
- [Postman API collection](docs/tracepilot.postman_collection.json)
- [MIT license](LICENSE)
