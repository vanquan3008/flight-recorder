# TracePilot Development Roadmap

TracePilot should qualify its current Go modular monolith and React console for a multi-project pilot. PostgreSQL owns management and incident data. ClickHouse owns telemetry. Ship the two-replica pilot before scaling the processes independently or expanding enterprise administration.

## Current baseline

- Query-time retention covers trace matches and summaries, parent and child spans in analytics, and the raw portion of a minute that crosses the Performance cutoff. Trace detail pages stop at a byte budget and keep cursor ordering.
- The ClickHouse adapter streams metric detection one series at a time and uses native protocol structs across metrics, logs, retention, and buffered queries. Trace detail and log pages stream bounded results. Log lists use exact page IDs and preserve a continuation when the byte budget ends a page early.
- A local five-minute smoke run on three projects accepted about 497 spans/s, 497 logs/s and 100 metric points/s alongside five reads/s. All 1,050 ingest requests and 1,500 API reads succeeded; overall read p95 was 96 ms with 24-hour read windows. Separate one-minute skew (90% hot project), 10,000-log batch, two-replica consistency (~30 s cache revocation), and graceful `SIGTERM` drain checks passed. These short runs establish a starting workload, not retained-volume capacity. [Load generator setup](../README.md#measured-capacity)

Core release controls include per-project admission/queue budgets, scope-isolated event retries, independent 64 KiB log-body limits, full live log payloads with explicit gaps and five-second shared-store reconciliation, and a PostgreSQL advisory lease for detection/rollup passes.

## 1. Establish the pilot workload

- [ ] Define expected projects, traffic skew, spans/logs/metric points per second, event size, series cardinality, retention, and console concurrency. Record which read windows the pilot actually needs.
- [ ] Populate a disposable stack with the expected retained record volume and timestamp distribution. Run the 60-minute mixed workload twice, then run a burst where one project consumes most of the offered traffic.
- [ ] Capture offered, persisted, rejected, and retryable counts by signal. Capture per-endpoint p95/p99, queue peak and drain, database connection wait, ClickHouse bytes read, and time from ACK to visible telemetry. Keep build ID, resource limits, and workload parameters alongside the results.
- [ ] Test an interrupted database write and exporter retry. Verify the same event ID is readable once and the corresponding incident occurrence is persisted once.

Initial thresholds to agree with the pilot owner are p95 at or below 1 second for trace and log lists, p95 at or below 2 seconds for 24-hour topology and performance reads, and at least 99.9% successful valid requests in steady state. Count client-side skipped starts, overload rejections, and partial OTLP failures separately so the offered rate is visible. [Load generator](../backend/cmd/loadgen/main.go), [Ingest write contract](../backend/internal/application/logs/persist.go)

## 2. Qualify two backend replicas

| Order | Work | Acceptance test |
| --- | --- | --- |
| 1 | Define the maximum time between a membership or ingest-token revocation and enforcement across replicas. Check the authoritative store for sensitive operations and propagate cache invalidation where needed. | Warm replica B's caches, revoke on A, then read, write, export OTLP, and keep an SSE stream open on B. Enforce the agreed interval. |
| 2 | Qualify bounded Live Tail reconciliation from shared storage and the detection/rollup lease. Add an event bus only if every cross-replica live event must be delivered. | Ingest on A and observe the bounded preview on B. Stop the active detection replica during a pass and verify the next pass runs, without duplicate incident occurrences or webhook records. |
| 3 | Qualify the implemented project-level ingest/read budgets under the intended tenant skew. Budget PostgreSQL and ClickHouse connections across the full replica count. | Saturate one project and verify the other projects remain within the agreed latency and error budgets. Drain one replica and verify acknowledged records remain readable. |
| 4 | Support expand-and-contract migrations with a single migration job and an explicit schema compatibility policy. Rehearse startup, readiness, rolling upgrade, and rollback of the application. | Run the previous and new binaries together through a compatible schema upgrade. Restore both databases on a fresh stack and compare telemetry, incidents, and audit state before cutting over. |

The Compose deployment uses static addresses and host ports today. Exercise the pilot through a load balancer and a separate disposable configuration. [Runtime lifecycle](../backend/cmd/tracepilot/serve.go), [Live Tail](../backend/internal/application/live/hub.go), [Schema readiness](../backend/internal/storage/clickhouse/schema/ready.go)

## 3. Reduce the measured bottlenecks

- [ ] Profile trace duration filtering, topology evidence, and Performance top endpoints with realistic history. Evaluate bounding explicit list `from` windows (aligned with the 30-day analytics cap) and adding a trace summary or projection if duration filters still miss latency budgets.
- [ ] Enforce per-project metric series cardinality caps and mirror the event pipeline's transient retry and `rejectRemaining` shutdown handling in the metrics pipeline.
- [ ] Measure scope-isolated retries during a ClickHouse success followed by a PostgreSQL incident-write failure, and qualify the console's sequenced Overview queries under expected concurrency.
- [ ] Compare vertical scaling and two replicas at equal CPU and memory before splitting ingest, API, or worker processes.

Exit this phase when two repeated tests meet the pilot thresholds with the intended retained volume, and the results explain the cost and capacity of the chosen deployment. [Trace queries](../backend/internal/storage/clickhouse/traces/traces.go), [Topology queries](../backend/internal/storage/clickhouse/analytics/topology.go), [Overview queries](../frontend/src/features/overview/use-overview-data.ts)

## 4. Expand AI tracing and operator workflows

- [ ] Roll out direct correlated spans and logs (`aidemo` contract) to one real AI service with `WARN`-level failure context, multi-service W3C `traceparent` propagation, and retrieval/tool/fallback/streaming spans.
- [ ] Define role/environment gating, retention, and masking rules before enabling opt-in AI prompt/output capture on span attributes; keep production defaults metadata-only, and attach trace-linked answer-quality feedback on known bad cases.
- [ ] Render the first waterfall page progressively while remaining pages load if large-trace load times hinder investigations.
- [ ] Add runnable onboarding examples and operator runbooks for exporter failures, token rotation, retained-data lookups, and project recovery.

## 5. Deliver enterprise controls

- [ ] Add OIDC sign-in and group-to-project role mapping, offboarding, emergency admin access, and multi-organization ownership when required.
- [ ] Define token rotation and audit export workflows, and verify project/environment isolation across roles and signals.
- [ ] Set RPO and RTO targets with the pilot owner; automate paired PostgreSQL and ClickHouse backups and rehearse restore, triage, rollback, and credential rotation.
- [ ] Continue the onboarding and incident workflow backlog with expiring single-use account recovery, scoped incident rules, evaluation previews, and notification routing.

Release after the pilot passes its load, isolation, rollout, and recovery tests. Preserve the two-database ownership boundaries in [Application structure](STRUCTURE.md) and update the [flow diagrams](diagrams.html) when an application flow changes.
