# TracePilot roadmap

[Milestones](#delivery-scope) · [Release gates](#release-gates) · [Checks by area](#checks-for-each-change) · [Evidence template](#release-evidence) · [Technical qualification](#technical-qualification-roadmap)

## Audit baseline and implementation checklist

The 2026-12-13 source audit at `d680b84` identifies 27 open findings and qualification tasks. Use the [actionable Master Checklist](audit/MASTER_CHECKLIST.md#checklist-triển-khai) for status, evidence, dependencies and acceptance criteria. Existing product milestone IDs below remain delivery references; link them to the relevant TP IDs rather than tracking a second independent completion status.

| Execution order | Audit work | Product alignment | Gate |
| --- | --- | --- | --- |
| 1 | TP-001–006, TP-011, TP-017 when replay is enabled | M0 / M1, ACCESS-03 / ACCESS-05 | Correct session/series behavior; bounded auth/query work; metadata usable during telemetry latency |
| 2 | TP-012–018, with overlap from step 1 | M2 / M3, ALERT-02, AUTO-04 | Typed metrics, declared live preview/replay contract, data reconciliation and detection catch-up |
| 3 | TP-007–010, TP-019–022, TP-026 | M0, BASE-01 / BASE-04–08 | Query-plan evidence, sustained capacity, resource quotas, monitoring and timed restore |
| 4 | TP-023–024 | M1–M3, ACCESS / ALERT / SLO / UX | Scoped content access, actionable alerting and qualified SLI/SLO inputs |
| 5 | TP-025 | M4 / M5, AUTO / AI | Evidence-linked assistance and controlled actions; no unbounded SQL or blind retries |
| 6 | TP-027 plus TP-003 / TP-013 | Two-replica technical qualification | Shared-service budgets, correct fanout/revocation, verified failover and recovery |

HA can move ahead of AI when availability requires it, after correctness and recovery gates pass. The audit does not establish a production RPS limit. See the [six-phase roadmap](audit/DEVELOPMENT_ROADMAP.md), [query and load plan](audit/QUERY_SCALABILITY.md), [validation record](audit/AUDIT_PROGRESS.md), and [current/target diagrams](diagrams.html#audit-current).

```mermaid
flowchart LR
  P1["1. Security and stabilization"] --> P2["2. Functional completeness"]
  P2 --> P3["3. Capacity and production qualification"]
  P3 --> P4["4. Advanced observability"]
  P4 --> P5["5. AI and controlled automation"]
  P3 --> P6["6. Distributed scale and enterprise"]
  P1 -. "revocation and live contract required" .-> P6
```

## Product roadmap and delivery checklist

TracePilot helps an operator follow a request across services, recover the evidence behind its result, and investigate failures. For an AI request, the operator should be able to start with the trace ID from a customer report and identify the retrieved data, prompt version, model, tool results, and final response available under the project's capture policy. This includes incorrect answers returned with HTTP `200`.

### Current product

Checked items identify capabilities already present in the repository. Release verification is tracked separately below.

- [x] Receive OpenTelemetry traces, logs, and metrics over OTLP/HTTP and OTLP/gRPC. Scope ingestion with project tokens and environments.
- [x] Browse and filter traces and logs, follow the span waterfall and service flow, inspect attributes and events, and correlate logs by trace or span ID.
- [x] Show service dependencies, request performance, telemetry quality, and incident evidence. Stream scoped logs and incidents through Live Tail.
- [x] Alert on an error rate, a p95 latency, or missing telemetry with rules per environment. Preview a rule on the last day, snooze it, and turn it off.
- [x] Manage users, project memberships and roles, environments, ingest tokens, project retention, and audit events.
- [x] Investigate incidents, deliver signed webhooks when enabled, and replay eligible HTTP requests when enabled.
- [x] Store telemetry in ClickHouse and application records in PostgreSQL. Provide health endpoints, database integration tests against disposable stores, Playwright browser tests, and the `loadgen` synthetic load tool.

See the [current application flow](FLOW.md), [application structure](FLOW.md#application-structure), and [setup and release checks](../README.md#mvp-scope-and-release-criteria).

The refund policy pilot runs `POST /ask` against disposable PostgreSQL and returns the answer with a trace ID. It defaults to the deterministic stub and can call OpenAI Responses in sandbox mode. The OpenTelemetry SDK sends spans, and a Go standard-library sender exports correlated logs to TracePilot over OTLP/HTTP. [Current pilot diagram](FLOW.md#refund-policy-demo) · [Pilot setup](../README.md#try-the-refund-policy-ai-tracing-demo)

### Delivery scope

Develop TracePilot into a platform that detects incidents, gathers evidence, routes ownership, and runs controlled response workflows. SSO, OIDC, SAML, and SCIM are outside this delivery scope. Use the existing local accounts and project roles throughout these milestones. The [enterprise checklist (Vietnamese)](ENTERPRISE.md) lists the work beyond this scope.

This is the product delivery checklist. [Technical qualification](#technical-qualification-roadmap) contains the supporting capacity and replica qualification work. Use the item IDs below in implementation issues and pull requests. Check an item only when its behavior and the applicable verification have passed; the current capabilities above do not establish release readiness.

| Order | Milestone | Depends on | Suggested implementation owner | Completion gate |
| --- | --- | --- | --- | --- |
| M0 | Reliability and recovery | Current application | Backend and operations | Repeatable load, failure, and restore evidence |
| M1 | Local account and data controls | M0 | Backend and frontend | Scoped access and bounded revocation verified |
| M2 | Alerting and incident operations | M0, M1 | Backend and frontend | Detect, route, acknowledge, escalate, and recover |
| M3 | Investigation and onboarding | M0, M1; incident view uses M2 | Frontend and backend | Reproducible investigation across related signals |
| M4 | Controlled response workflows | M2, M3 | Backend and operations | Durable execution and safe handling of uncertain outcomes |
| M5 | AI evidence and assistance | M1, M3; summaries use M2 | Backend and frontend | Evidence-linked output within access and cost policies |

M0 through M3 form the first enterprise pilot. M4 and M5 are subsequent releases. Assign a named owner, a target release, and an evidence link to each issue before scheduling it. Estimate dates after the M0 workload and available staffing are defined.

### Existing AI traces and logs work

Apply the demo's direct OTLP trace and log flow to one real AI endpoint. The pilot records operational metadata. Later work can add approved model inputs and outputs to the trace inspector. [Demo flow](FLOW.md#refund-policy-demo) · [Pilot setup](../README.md#try-the-refund-policy-ai-tracing-demo)

### Source architecture

Keep the Go backend as one modular application and the React console organized by feature. PostgreSQL owns application state and ClickHouse owns telemetry. Reuse existing persistence, authorization, and read paths when a feature fits their contracts. Create an additional process when a requirement or a repeatable measurement justifies it. [Application structure](FLOW.md#application-structure) · [Application flow](FLOW.md)

| Source area | Responsibility |
| --- | --- |
| `backend/cmd/tracepilot` | Configuration, dependency wiring, and server lifecycle |
| `backend/cmd/aidemo` and `backend/cmd/loadgen` | The reproducible AI producer and the synthetic load tool |
| `backend/internal/application` and `backend/internal/domain` | Use cases and small interfaces in application, pure models and rules in domain |
| `backend/internal/ingest` | OTLP transport, validation, redaction, normalization, and bounded queues |
| `backend/internal/transport/httpapi` | Scoped authorization, REST endpoints, and response contracts |
| `backend/internal/storage` | PostgreSQL and ClickHouse queries, migrations, retention, and persistence |
| `frontend/src/features` and `frontend/src/shared` | Feature workflows and shared API, session, and UI utilities |

Use `backend/.env` and `frontend/.env` as documented for development and production. Update their example files when configuration changes. Use the existing Go, Vite, and container entry points for builds and deployments. [Setup](../README.md#quick-start) · [Production deployment](../README.md#production-deployment)

### M0 Reliability and recovery

Priority: P0. Follow the [qualification plan](#technical-qualification-roadmap) and track the [remaining reliability checks](#reliability-changes-and-open-checks) against the gates below.

- [ ] **BASE-01** Define projects, environments, traffic skew, signal rates, event sizes, series cardinality, retention volume, query windows, and concurrent console users for the pilot.
- [x] **BASE-02** Reconcile the ACK, rejection, retry, and visibility contracts for traces, logs, and metrics across code, tests, exported metrics, and documentation. Include a ClickHouse success followed by a PostgreSQL failure and an interrupted client request. [Ingestion contract](FLOW.md#ingestion-contract)
- [x] **BASE-03** On the candidate revision, run the backend and frontend checks, the database integration tests against disposable PostgreSQL and ClickHouse, and the Playwright browser tests. Preserve the results with the build ID and configuration. Reproduce project creation, token creation, ingestion, and investigation. [Test results](development/test-results.md)
- [ ] **BASE-04** Seed representative retained volume; run the 60-minute mixed workload twice, then burst and hot-project scenarios. Record offered, persisted, rejected, retryable, and duplicate counts, API p95/p99, visibility delay, queue drain, database waits, CPU, memory, and disk use.
- [ ] **BASE-05** Exercise both database outages, exporter retry, replica restart, worker lease takeover, and shutdown under load. Verify acknowledged data remains readable and incident occurrences are not duplicated. A short drill passed: 3,500 logs and 35 failures sent through a 15-second hang of each database and a killed backend arrived once each ([runbook](RUNBOOK.md#1-mất-kết-nối-cơ-sở-dữ-liệu)); open: worker lease takeover, pilot load, and longer outages.
- [ ] **BASE-06** Build an operator dashboard and actionable alerts for ingest failures, queue saturation, storage/query latency, rollup lag, retention failures, and notification backlog. Keep metric labels bounded and document scrape access. The [alert rules, dashboard, and monitoring stack](../README.md#monitor-tracepilot) are written; open: starting the stack against a real deployment, rollup lag, notification backlog, and a drill for each rule.
- [ ] **BASE-07** Define recovery point and recovery time objectives. Automate backup procedures for both databases, state their consistency limits, and restore a fresh disposable stack; compare scoped telemetry, accounts, incidents, audit history, and pending deliveries. The [backup job](../deploy/backup/README.md) and its restore drill are built and were run on disposable databases; open: objectives agreed with the pilot owner, and a timed restore at pilot volume.
- [ ] **BASE-08** Rehearse fresh install, migration failure recovery, and application rollback. Use the documented stopped upgrade until previous/new binary schema compatibility is tested; account for the combined connection pools of all replicas.

**Exit criterion.** Two representative load runs meet the recorded budgets, failure scenarios preserve the declared contracts, and a timed restore meets the agreed recovery objectives. Proposed initial read budgets are p95 <= 1 second for trace/log lists and <= 2 seconds for 24-hour topology/performance; confirm these against the pilot workload. Record skipped checks and unresolved limits in [the release evidence report](#release-evidence).

### M1 Local accounts and data controls

Priority: P0. Depends on M0. Retain the current single-super-administrator account model.

Part of ACCESS-04 and ACCESS-06 is built, and [two-step sign-in](FLOW.md#3-accounts-sign-in-and-refresh) is added beyond this milestone's list. [Token rotation](FLOW.md#8-ingest-tokens) has a bounded overlap and a last-used time. Open: a run with a real exporter across the change. [Audit](FLOW.md#audit-trail) covers sign-ins, exports, and alert rules, with filters and [export](FLOW.md#exports). Open: replay and views of sensitive content, and a feed to a SIEM.

- [ ] **ACCESS-01** Document and test a role-to-action matrix for telemetry reads, sensitive content, exports, membership, tokens, rules, incident transitions, replay, and automation. Enforce it at the API boundary and mirror it in the console.
- [ ] **ACCESS-02** Complete administrator-assisted account recovery with expiring, single-use credentials and forced password replacement. Test expiry, replay, unauthorized reset, and secret leakage in logs or audit details.
- [ ] **ACCESS-03** Define a maximum revocation interval for accounts, sessions, memberships, and ingest tokens. Warm caches on replica B, revoke on A, and test reads, mutations, OTLP, and existing SSE connections on B against that interval.
- [ ] **ACCESS-04** Add token rotation with a bounded overlap period and safe usage metadata. Verify old-token expiry, immediate revocation, and continuity for exporters using the replacement.
- [ ] **ACCESS-05** Verify every supported signal, object lookup, export, and background operation stays within its authorized project/environment. Include regular users, guessed object IDs, and a second project.
- [ ] **ACCESS-06** Extend audit coverage to security and operational configuration changes; add scoped filtering and export with actor, action, target, timestamp, and outcome. Exclude credentials and captured sensitive content.
- [ ] **ACCESS-07** Apply redaction, retention, and content access rules consistently to reads, Live Tail, exports, notification payloads, replay capture, and later AI context. Prove the policy with synthetic sensitive fixtures.

**Exit criterion.** Recovery credentials cannot be reused, revocation meets the agreed bound across replicas, cross-project access is rejected, and protected actions have an audit trail.

### M2 Alerting and incident operations

Priority: P1. Depends on M0 and M1. Extend the existing detection, incident, notification, and outbox use cases.

[Alert rules](FLOW.md#alert-rules) cover part of ALERT-01 to ALERT-04. Open: rule versions and recovery thresholds, a stored state for insufficient data and evaluation errors, and maintenance windows.

Part of INC-01 is built: [owner, notes, and activity](FLOW.md#6-incident-lifecycle). Open: an explicit acknowledge step and the rule for concurrent updates. INC-03 is built and tested against PostgreSQL: [delivery history and redelivery](FLOW.md#9-webhooks-and-the-outbox). Open: evidence from a real receiver.

- [ ] **ALERT-01** Add versioned rule CRUD scoped by project/environment/service, with validated thresholds, severity, evaluation windows, pending duration, recovery thresholds, and enable/disable controls. Start with error rate, latency, and missing telemetry.
- [ ] **ALERT-02** Define and test rule states for pending, firing, recovered, insufficient data, and evaluation error. Specify minimum samples, counter resets, late data, evaluation checkpoints, and restart behavior; missing data must not imply recovery.
- [ ] **ALERT-03** Preview a rule over retained history before activation. Show the evaluated scope, sample coverage, firing periods, and estimated alert volume; cap preview cost and isolate it from ingestion.
- [ ] **ALERT-04** Add deduplication, grouping, cooldown, expiring silences, and maintenance windows with timezone behavior. Verify overlapping rules, repeat evaluations, lease takeover, and reopen behavior.
- [ ] **INC-01** Add assignment, severity, acknowledge, resolution notes, and a persistent timeline. Define allowed transitions, concurrent update behavior, and the boundary between alert recovery and incident resolution.
- [ ] **INC-02** Add scoped routing and timed escalation when an incident remains unacknowledged. Integrate one pilot-selected chat channel and one on-call destination using the existing delivery path; test cancellation and reassignment races.
- [ ] **INC-03** Add delivery history, next retry time, terminal failure visibility, and authorized redelivery. Preserve signed payloads and stable delivery identifiers so downstream consumers can deduplicate at-least-once delivery.
- [ ] **SLO-01** Define availability and latency SLIs from a qualified source, including sampling and missing-data limits. Add SLO targets, error budgets, and multiwindow burn-rate alerts only after source accuracy is verified.

**Exit criterion.** A scripted failure opens the expected incident, routes to its owner, escalates only when needed, records acknowledgement, and handles recovery without duplicate occurrences or outbox records. Repeat with two replicas, missing telemetry, and a temporarily unavailable destination.

### M3 Investigation and onboarding

Priority: P1. Depends on M0 and M1; the unified incident view also depends on M2.

- [ ] **UX-01** Build a unified incident view with impact, owner, timeline, correlated traces/logs/metrics, and evidence-linked hypotheses. Label absent, stale, sampled, and truncated evidence; heuristic RCA scores must remain distinguishable from causal probabilities.
- [ ] **UX-02** Add a service catalog with responsible owners, environment, dependencies, runbook links, and SLO references. Distinguish discovered metadata from operator-maintained ownership.
- [ ] **UX-03** Add saved searches and shareable investigation URLs that preserve scope, filters, time range, and span selection. A shared URL must still enforce the recipient's permissions.
- [ ] **UX-04** Add time histograms and useful facets to log/trace exploration. Bound query cost, distinguish sampled/approximate counts, and cover empty, loading, error, and large-result states.
- [ ] **UX-05** Measure large-trace rendering. If needed, render the first span page while later pages load, retain selection, show correlated logs promptly, and label incomplete counts and stream gaps.
- [ ] **UX-06** Add an authenticated deployment-event contract and timeline markers. Compare error rate and latency before/after a release with sample counts and workload context; a nearby deployment is a correlation.
- [ ] **UX-07** Export a deterministic postmortem draft from incident facts, timeline, evidence links, and actions. Preserve author review and redact protected content.
- [ ] **ONBOARD-01** Provide runnable onboarding and support procedures for exporter failures, token rotation, retained-data lookup, and project recovery. Instrument an outbound HTTP call and receiving service with W3C context and prove both services' logs/spans share a trace. The [runbook](RUNBOOK.md) covers the operator procedures; open: onboarding examples and a walkthrough by someone new.

**Exit criterion.** An operator completes a scripted alert-to-evidence investigation and a two-service trace investigation. Record elapsed time and interaction count against the current console, and verify keyboard access, narrow-screen layout, and permission-aware sharing.

### M4 Controlled response workflows

Priority: P2. Depends on M2 and M3. Start with incident-triggered evidence collection, ticket creation, and a configured response endpoint.

- [ ] **AUTO-01** Define a small versioned workflow model with trigger, scoped conditions, steps, timeouts, retry limits, cooldown, and concurrency limits. Store configuration and run state in PostgreSQL; use existing application workers and small adapter interfaces.
- [ ] **AUTO-02** Add a preview/dry-run mode that shows matched conditions and proposed actions without side effects. Record the evaluated workflow version and sanitized inputs.
- [ ] **AUTO-03** Persist step attempts and claim work with leases. Test competing workers, lease expiry, crash recovery, duplicate triggers, and cancellation; freeze the configuration version for each run.
- [ ] **AUTO-04** Define idempotency and reconciliation for every action. A timeout after an external side effect must become an explicit uncertain result; retry automatically only when the destination contract makes it safe.
- [ ] **AUTO-05** Require configured approval for state-changing actions, bind approval to the exact action/version, expire it, and recheck actor permissions and scope before execution. Audit approval, execution, cancellation, and denial.
- [ ] **AUTO-06** Add destination allowlists, controlled credential references, bounded payloads, and post-action health verification. Define a compensation step or manual recovery procedure where applicable; preserve replay restrictions for requests with side effects.
- [ ] **AUTO-07** Provide run history, per-step evidence, sanitized failures, pause/disable controls, and an audited stop mechanism for future steps. Explain which already-running external actions cannot be cancelled.

**Exit criterion.** A workflow survives a worker restart and handles an ambiguous external timeout without blindly repeating an action. Unauthorized execution is rejected, and operators can inspect each decision and stop subsequent steps.

### M5 AI evidence and investigation assistance

Priority: P2. Depends on M1 and M3; incident summaries also depend on M2. Continue the [AI endpoint pilot](#existing-ai-traces-and-logs-work).

- [x] Add the standard-library log sender within `cmd/aidemo`, using existing trace context and `/v1/logs`, with bounded queuing, partial acceptance, retry, and shutdown handling.
- [ ] **AI-01** Verify sanitized request, retrieval, and model logs correlate to the right span without changing incident counts unexpectedly. Exercise policy versions `1` and `2`, database failure, model timeout, and export outage; retain a support procedure.
- [ ] **AI-02** Preserve typed input/output usage counters, configured and built-in credential redaction, prompt version, and both configured and provider-reported model identities. Represent missing usage and prices as unknown; use an explicit versioned price table for cost estimates.
- [ ] **AI-03** Define opt-in prompt/output capture by project, role, and environment. Test masking, retention, exports, and disabled-capture behavior on synthetic fixtures before accepting customer content; keep ordinary request logs metadata-only.
- [ ] **AI-04** Instrument one real AI workflow's retrieval, tools, retries, and model fallback. Cover parallel calls, timeout, cancellation, and streaming when present, using the existing trace inspector.
- [ ] **AI-05** Attach scoped answer-quality feedback to the originating trace, including incorrect answers returned with HTTP `200`. Build deterministic known-good/bad fixtures to compare prompt and model revisions.
- [ ] **AI-06** Generate incident summaries, investigation suggestions, and postmortem drafts with evidence references. Distinguish observed facts from hypotheses and state when evidence is insufficient.
- [ ] **AI-07** Enforce context scope, redaction, provider data policy, timeouts, and request/token/cost budgets. Treat telemetry and runbook text as untrusted input; AI output cannot authorize workflow execution.
- [ ] **AI-08** Evaluate summaries and suggestions on representative fixtures for supported claims, useful evidence, unsupported conclusions, sensitive-data leakage, latency, and cost. Keep a usable investigation flow during provider failure.

**Exit criterion.** An operator follows the trace ID of an incorrect successful answer to the selected policy and model evidence. AI-generated claims link to accessible evidence and pass the recorded quality, privacy, and cost criteria.

### Release gates

Apply these gates to the first M0-M3 pilot and again to releases that enable M4 or M5.

- [ ] **REL-01** Complete the milestone's applicable checks below, attach evidence to its issues, and document skipped checks and accepted limits in [the release evidence report](#release-evidence).
- [ ] **REL-02** Rehearse install, upgrade, restart, and rollback using the release images and disposable stores. Verify production-mode TLS, listener exposure, readiness, scrape protection, persistent secrets, and the documented schema compatibility policy.
- [ ] **REL-03** Verify retention, capacity limits, backup scheduling, restore procedures, and exporter buffering/retry budgets match the intended investigation and outage windows.
- [ ] **REL-04** Run browser coverage for onboarding, scoped investigation, incident transitions, and any enabled automation/AI features, including error and permission-denied paths.
- [ ] **REL-05** Prepare a one-project rollout plan with success metrics, stop conditions, support ownership, and rollback steps. Production migrations, deployments, commits, and pushes remain owner actions unless explicitly authorized.
- [ ] **REL-06** Review the pilot's detection delay, notification delay, time to acknowledge, time to resolve, actionable-alert ratio, investigation completion time, resource use, and enabled automation/AI outcomes before expanding.

### First implementation batch

Start with BASE-01, BASE-02, and BASE-03. Use their results to schedule BASE-04 through BASE-08 and define the revocation acceptance bound in ACCESS-03. During baseline qualification, draft ACCESS-01 and ALERT-01/ALERT-02 contracts and the incident-screen flow. Enable incident automation after its access and reliability dependencies pass.

### Checks for each change

| Affected area | Required evidence |
| --- | --- |
| Go logic | A focused regression test, `make fmt`, `make fmt-check`, `go -C backend test ./...`, `go -C backend vet ./...`, and `go -C backend build ./...` |
| Concurrent queue or worker | Tests for saturation, cancellation, and shutdown under the Go race detector |
| PostgreSQL or ClickHouse behavior | Integration tests against disposable stores with the relevant flags enabled. Run `make sqlc-check` for PostgreSQL query/schema changes. Exercise migrations and recovery when the schema changes, and verify existing records and query callers. |
| API and ingestion | Verify the existing route through authentication, validation, persistence, and reads. Update Postman for route or ingestion changes. |
| React | `npm --prefix frontend run check`, `npm --prefix frontend run test`, and `npm --prefix frontend run build`, plus a browser check of the changed workflow |
| Operating flow | Update `README.md`, `FLOW.md`, and the matching Mermaid diagram in `diagrams.html` when the flow changes. Record skipped checks and gaps. |

#### Definition of done

- [ ] Check callers, fixtures, configuration, API contracts, and existing data affected by the change. Keep PostgreSQL application SQL in `backend/db/queries` and multiline ClickHouse queries/fragments in storage-package `sql/*.sql` files embedded by `queries.go`; bind request values.
- [ ] Cover the changed rules, authorization, failure behavior, and relevant concurrency with focused regression tests. Check the feature from input through persistence and reads when its flow changes.
- [ ] Run the applicable checks above and required CI checks, including source-size, static analysis, and dependency vulnerability checks. Unit tests alone do not establish production readiness.
- [ ] Update `backend/.env.example`, `frontend/.env.example`, and configuration documentation when settings change. Keep the established `.env` paths in development and production.
- [ ] Update API/ingest examples and `tracepilot.postman_collection.json` when routes or ingestion behavior change. Update `FLOW.md` and `diagrams.html` when the implemented application flow changes.
- [ ] Attach build ID, test configuration, observed outcome, and unresolved limits before marking the implementation issue complete. Preserve existing uncommitted changes and leave real database operations and publication to the owner.

Database integration setup and browser harness commands are maintained in [Development](../README.md#development). Enable PostgreSQL integration with `TRACEPILOT_INTEGRATION_TEST=1` and ClickHouse integration with `TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1` against disposable stores. Run `npm --prefix frontend run test:e2e` against a running console (`TRACEPILOT_E2E_BASE_URL`, default `http://127.0.0.1:4173`) when the browser workflow changes; the CI workflow shows the setup. A plain `go test` run with skipped database tests does not complete a storage item.

[Contributing and security](../README.md#contributing-and-security) · [Development checks](../README.md#development)

### Release evidence

Use this template in the milestone issue or release notes. Link to sanitized results and record skipped checks explicitly.

| Check | Evidence to attach |
| --- | --- |
| Build and scope | Commit or image digest, date, configuration changes and dataset size |
| Automated checks | Go tests, race detector, frontend tests and build, PostgreSQL and ClickHouse integration results |
| User journey | Browser, role, projects and environments tested, failed trace, matching logs and incident |
| Capacity | Workload, duration, accepted and rejected records, endpoint p95 and p99 where available, resource use and drain time |
| Recovery | Restart, interrupted migration, restored database checks, measured recovery time and any missing data |
| Decision | Pass, fail or skipped per check, outstanding risks, owner and follow-up date |

[Development checks](../README.md#development-checks) · [MVP criteria](../README.md#mvp-scope-and-release-criteria) · [Capacity plan (Vietnamese)](README.md#đánh-giá-tải)

## Technical qualification roadmap

TracePilot should qualify its current Go modular monolith and React console for a multi-project pilot. PostgreSQL owns management and incident data. ClickHouse owns telemetry. Ship the two-replica pilot before scaling the processes independently or expanding enterprise administration.

Use the [product delivery checklist](#delivery-scope) for milestone dependencies, implementation IDs, and acceptance gates. This roadmap covers supporting technical qualification. SSO, OIDC, SAML, and SCIM are outside the current delivery scope; enterprise access work uses local accounts and existing project roles.

### Current baseline

- Query-time retention covers trace matches and summaries, parent and child spans in analytics, and the raw portion of a minute that crosses the Performance cutoff. Trace detail pages stop at a byte budget and keep cursor ordering.
- The ClickHouse adapter streams metric detection one series at a time and uses native protocol structs across metrics, logs, retention, and buffered queries. Trace detail and log pages stream bounded results. Log lists use exact page IDs and preserve a continuation when the byte budget ends a page early.
- Establish a fresh [workload baseline](../README.md#load-testing) for the build under review. Record the dataset age, project distribution and database resources in the [release report](#release-evidence).

Core release controls include per-project admission/queue budgets, scope-isolated event retries, independent 64 KiB log-body limits, full live log payloads with explicit gaps and five-second shared-store reconciliation, and a PostgreSQL advisory lease for detection/rollup passes.

#### Reliability changes and open checks

The local Go suite, 206 frontend tests and the frontend production build passed. The ingestion benchmarks used a simulated store. Keep M0 open until the candidate build passes the [release gates](#release-gates), including race detection, database integration and browser checks.

| Area | Implemented behavior | Remaining verification |
| --- | --- | --- |
| [Metric workers](../backend/internal/ingest/pipeline/metrics_queue.go) | Projects take turns. Each can use up to half the workers, rounded up. | **BASE-04** Compare single-project throughput with latency for a second project during a burst. With one worker, writes remain serial. |
| [Invalid events](../backend/internal/ingest/pipeline/worker.go) | Log and span batches reuse the event array when split. After a run of invalid events, the writer probes individual records and resumes batching when the run ends. | **BASE-02, BASE-04** Test clustered and scattered invalid records. Reconcile committed and rejected counts and measure storage calls per batch. |
| [Topology](../backend/internal/storage/clickhouse/analytics/sql/list_topology.sql) and [detection](../backend/internal/storage/clickhouse/detection/sql/window_signal_columns.sql) | Partial sorting selects the five smallest distinct trace IDs. Deduplication still retains every distinct ID in each group. | **BASE-03, BASE-04** Compare results with a full sort on duplicate and high-cardinality inputs. Measure peak ClickHouse memory and query p95. |
| [Live Tail](../frontend/src/features/logs/page.tsx) | Explicit start and end times disable streaming. Relative windows slide forward and exclude expired rows. Trace searches also support any time. | **BASE-03** In Playwright, switch between fixed and rolling windows, reconnect and check that expired rows stay hidden. |
| [Ingestion gauges](../backend/internal/observability/metrics/ingestion.go) | Concurrent admissions and completions apply deltas to queue depth, in-flight events and bytes. | **BASE-05, BASE-06** Scrape during load and shutdown. Verify all three gauges return to zero after the queue drains and writes finish. |

### 1. Establish the pilot workload

See the [capacity assessment plan in Vietnamese](README.md#đánh-giá-tải) for the measurement plan, workload scenarios and acceptance criteria.

- [ ] Define expected projects, traffic skew, spans/logs/metric points per second, event size, series cardinality, retention, and console concurrency. Record which read windows the pilot actually needs.
- [ ] Populate a disposable stack with the expected retained record volume and timestamp distribution. Run the 60-minute mixed workload twice, then run a burst where one project consumes most of the offered traffic.
- [ ] Capture offered, persisted, rejected, and retryable counts by signal. Capture per-endpoint p95/p99, queue peak and drain, database connection wait, ClickHouse bytes read, and time from ACK to visible telemetry. Keep build ID, resource limits, and workload parameters alongside the results.
- [ ] Test an interrupted database write and exporter retry. Verify the same event ID is readable once and the corresponding incident occurrence is persisted once.

Initial thresholds to agree with the pilot owner are p95 at or below 1 second for trace and log lists, p95 at or below 2 seconds for 24-hour topology and performance reads, and at least 99.9% successful valid requests in steady state. Count client-side skipped starts, overload rejections, and partial OTLP failures separately so the offered rate is visible. [Load generator](../backend/cmd/loadgen/main.go), [Ingest write contract](../backend/internal/application/logs/persist.go)

### 2. Qualify two backend replicas

| Order | Work | Acceptance test |
| --- | --- | --- |
| 1 | Define the maximum time between a membership or ingest-token revocation and enforcement across replicas. Check the authoritative store for sensitive operations and propagate cache invalidation where needed. | Warm replica B's caches, revoke on A, then read, write, export OTLP, and keep an SSE stream open on B. Enforce the agreed interval. |
| 2 | Qualify bounded Live Tail reconciliation from shared storage and the detection/rollup lease. Add an event bus only if every cross-replica live event must be delivered. | Ingest on A and observe the bounded preview on B. Stop the active detection replica during a pass and verify the next pass runs, without duplicate incident occurrences or webhook records. |
| 3 | Qualify the implemented project-level ingest/read budgets under the intended tenant skew. Budget PostgreSQL and ClickHouse connections across the full replica count. | Saturate one project and verify the other projects remain within the agreed latency and error budgets. Drain one replica and verify acknowledged records remain readable. |
| 4 | Support expand-and-contract migrations with a single migration job and an explicit schema compatibility policy. Rehearse startup, readiness, rolling upgrade, and rollback of the application. | Run the previous and new binaries together through a compatible schema upgrade. Restore both databases on a fresh stack and compare telemetry, incidents, and audit state before cutting over. |

The Compose deployment uses static addresses and host ports today. Exercise the pilot through a load balancer and a separate disposable configuration. [Runtime lifecycle](../backend/cmd/tracepilot/serve.go), [Live Tail](../backend/internal/application/live/hub.go), [Schema readiness](../backend/internal/storage/clickhouse/schema/ready.go)

### 3. Reduce the measured bottlenecks

- [ ] Profile trace duration filtering, topology evidence, and Performance top endpoints with realistic history. Evaluate bounding explicit list `from` windows (aligned with the 30-day analytics cap) and adding a trace summary or projection if duration filters still miss latency budgets.
- [ ] Enforce per-project metric series cardinality caps. During shutdown, verify that [metric workers](../backend/internal/ingest/pipeline/metrics_worker.go) drain pending projects or return retryable errors on cancellation. Test exporter retries before adding server-side retries.
- [ ] Measure scope-isolated retries during a ClickHouse success followed by a PostgreSQL incident-write failure, and qualify the console's sequenced Overview queries under expected concurrency.
- [ ] Compare vertical scaling and two replicas at equal CPU and memory before splitting ingest, API, or worker processes.

Exit this phase when two repeated tests meet the pilot thresholds with the intended retained volume, and the results explain the cost and capacity of the chosen deployment. [Trace queries](../backend/internal/storage/clickhouse/traces/traces.go), [Topology queries](../backend/internal/storage/clickhouse/analytics/topology.go), [Overview queries](../frontend/src/features/overview/use-overview-data.ts)

### 4. Expand AI tracing and operator workflows

- [ ] Roll out direct correlated spans and logs (`aidemo` contract) to one real AI service with `WARN`-level failure context, multi-service W3C `traceparent` propagation, and retrieval/tool/fallback/streaming spans.
- [ ] Define role/environment gating, retention, and masking rules before enabling opt-in AI prompt/output capture on span attributes; keep production defaults metadata-only, and attach trace-linked answer-quality feedback on known bad cases.
- [ ] Render the first waterfall page progressively while remaining pages load if large-trace load times hinder investigations.
- [ ] Add runnable onboarding examples and operator runbooks for exporter failures, token rotation, retained-data lookups, and project recovery.

### 5. Deliver enterprise controls

- [ ] Complete local account recovery with expiring, single-use credentials and forced password replacement. Qualify account/session offboarding, cross-replica revocation, and emergency administrator recovery with the existing single-super-administrator model.
- [ ] Define token rotation and audit export workflows. Test project and environment isolation with regular users, operators, and ingest tokens across each supported signal.
- [ ] Set recovery point and recovery time objectives with the pilot owner. Automate paired database backups, rehearse restore, and document failure triage, rollback, and credential rotation.
- [ ] Continue the onboarding and incident workflow backlog with expiring account recovery, scoped incident rules, evaluation previews, and notification routing.

Release after the pilot passes its load, isolation, rollout, and recovery tests. Preserve the two-database ownership boundaries in [Application structure](FLOW.md#application-structure) and update the [flow diagrams](diagrams.html) when an application flow changes.
