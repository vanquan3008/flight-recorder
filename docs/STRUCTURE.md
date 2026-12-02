# TracePilot application structure

TracePilot collects OpenTelemetry traces, logs, and metrics to help you monitor service performance and investigate incidents.

| Component | Role |
| --- | --- |
| Go backend (`backend/`) | Receives telemetry, serves the console API, and runs background tasks such as incident detection. |
| React console (`frontend/`) | Lets you explore traces, search logs, monitor performance, and manage incidents by project. |
| PostgreSQL | Stores accounts, projects, tokens, incidents, webhooks, and replays. |
| ClickHouse | Stores logs, traces, and metrics and serves their queries and anomaly signals. |
| Deployment (`deploy/`) | Configures the backend and console for production. |
| AI tracing demo (`backend/cmd/aidemo`) | Reads fixture policies from disposable PostgreSQL, runs a deterministic stub or an opt-in OpenAI sandbox model, and exports OpenTelemetry traces. |
| Demo Collector (`deploy/aidemo`) | Routes operational spans to TracePilot and model observations to Langfuse for the local pilot. |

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
