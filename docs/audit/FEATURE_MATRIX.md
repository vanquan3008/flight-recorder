# TracePilot — Feature matrix

Ngày 2026-12-13, baseline `d680b84`. Trạng thái phản ánh implementation và giới hạn kiểm chứng, không phải chỉ có route/schema. `COMPLETE` nghĩa là có luồng MVP hoàn chỉnh trong source; không đồng nghĩa đã qualification production. `BROKEN` chỉ áp cho hành vi lỗi cụ thể. Kết quả chạy: [Audit Progress](AUDIT_PROGRESS.md).

| Module / khả năng | Trạng thái | Implementation / bằng chứng | Giới hạn và backlog |
| --- | --- | --- | --- |
| OTLP HTTP/gRPC traces, logs | COMPLETE | `backend/internal/ingest/otlp/http.go:31`, `grpc.go:38`, `export.go`; `pipeline/worker.go` | Unit pass; chưa thử sustained load hiện tại; TP-019 |
| OTLP metrics ingestion | COMPLETE | `normalize/metric_normalizer.go`, `metric_histogram.go`, `storage/clickhouse/metrics/metrics.go:64` | Query/explorer chưa tương xứng ingestion; TP-011/012 |
| Payload/admission/backpressure | COMPLETE | `otlp/admission.go:19`, `pipeline/submit.go`, `config/defaults.go:73` | Per-process và in-memory; không phải persistent broker; TP-019/021 |
| Redaction credential | PARTIAL | `normalize/scrub.go:12`, `normalizer.go:137`, replay capture | Có mặc định và tests; chưa có content policy/DLP xuyên mọi sink; TP-023/026 |
| Local login/password change | COMPLETE | `features/session/session.go:99`, `application/session/credentials.go` | TTL và lỗi rotation ở dòng dưới |
| Configurable refresh session TTL | BROKEN | `identity/store.go:21`, `identity/sessions.go:23`, `session/cookie.go:30` | Cookie dùng config, DB cố định; TP-001 |
| Refresh rotation khi lỗi bước sau | PARTIAL | `identity/sessions.go:60`, `session/session.go:194` | Fault path có thể mất phiên; TP-002 |
| Project/environment isolation | COMPLETE | `access/authenticate.go:103`, `access/environment.go`, CH `client/scope.go:14` | Unit source review; current integration/E2E chưa chạy lại |
| Ingest token issue/revoke | PARTIAL | `auth/tokens.go:63`, `auth/token_cache.go:140`, `features/ingesttokens` | Cross-replica revocation có TTL; TP-003 |
| RBAC owner/user | COMPLETE | `auth/roles.go:29`, `features/members/members.go` | Theo model hai role hiện tại; không có reader/environment grant; TP-023 |
| Enterprise IAM: MFA/OIDC/SAML/SCIM | NOT_IMPLEMENTED | Scope hiện tại trong `docs/ROADMAP.md:24`; không có route/module tương ứng trong inventory | Ngoài delivery hiện tại; chỉ backlog có điều kiện TP-023 |
| Log explorer/search/pagination/detail | COMPLETE | `storage/clickhouse/logs/logs.go:45`, `logs/page.go:18`, `frontend/src/features/logs` | Có search index + keyset; cần capacity query TP-010 |
| Trace list/filter/detail/waterfall | COMPLETE | `storage/clickhouse/traces/traces.go:45,163`, `frontend/src/features/traces` | Trang span bounded/virtualized; whole-trace filter và summary lookaround cần test TP-009 |
| Logs ↔ traces correlation | COMPLETE | `frontend/src/features/traces/trace-logs.tsx`, `features/logs/log-detail.tsx`, query trace/span IDs | Phụ thuộc producer gửi đúng context; retention/sampling có thể thiếu signal |
| Metrics series identity trong explorer | BROKEN | `frontend/src/features/metrics/page.tsx:55`; SQL không trả `series_id` | Nối label-set khác nhau; TP-011 |
| Metrics rate/aggregate/histogram query | PARTIAL | `analytics/metric_points.go:29`, `sql/list_metric_points.sql:1`, `metrics/metric-chart.tsx:5` | Recent raw points, chưa rate/reset/delta/downsample/quantile query đầy đủ; TP-012 |
| Metric exemplar → trace | PARTIAL | `frontend/src/features/metrics/page.tsx:140`, `metric-chart.tsx:79` | Có link trace; identity/semantics/query còn thiếu TP-011/012 |
| Request performance RED/p95/p99 | COMPLETE | `analytics/performance.go:29`, `query/performance.go:77` | Có raw/rollup merge; top-N ở Go; TP-007 |
| Service map/dependency graph | COMPLETE | `analytics/topology.go:48`, `sql/list_topology.sql`, `frontend/src/features/topology` | Đã tồn tại, không xây lại; bounded graph/cache/rollup TP-008 |
| Incident CRUD/status/timeline | COMPLETE | `features/incidents`, `storage/postgres/incidents`, `application/telemetryquery/incident_timeline.go` | Có persisted history; contention/outage qualification TP-005/019 |
| Issues/fingerprint/regression | COMPLETE | `db/postgres/migrations/000010_issues.up.sql`, `storage/postgres/issues`, `frontend/src/features/issues` | Có regression tests; grouping quality ngoài fixtures chưa đo |
| Anomaly detection | PARTIAL | `domain/analysis/detection.go:35`, `cmd/tracepilot/detection.go:69` | Heuristic baseline, sampling floors; chưa catch-up/rule management TP-018/024 |
| Incident RCA | PARTIAL | `domain/analysis/root_cause.go:13`, `frontend/src/features/operations/incident-analysis.tsx:39` | Heuristic có evidence, không xác nhận causal certainty hoặc AI; TP-025 |
| Signed webhook/outbox/retries | COMPLETE | `application/notification/service.go:118`, `db/queries/outbox.sql` | Cần bật config; lease fencing; external receiver cần dedup; chưa routing/escalation TP-024 |
| Live logs/incident stream, 1 process | PARTIAL | `application/live/hub.go:93`, `features/stream/stream.go:37` | Bounded/drop gap, refresh từ REST; không durable replay; TP-014 |
| Live stream nhiều replica | PARTIAL | `cmd/tracepilot/app.go:85`, `application/live/hub.go:30`; `frontend/src/features/logs/use-live-logs.ts:5` | SSE không fanout; live logs đã poll shared store mỗi 5s/100 matches, incident alerts chưa có cùng backfill; TP-013/014 |
| Replay request có allowlist | PARTIAL | `application/replay/executor.go:29`, `policy.go`; `features/incidents/replay.go:70` | Optional, owner-only, body đã sanitize; thiếu idempotency side effect TP-017 |
| Telemetry retention/project override | COMPLETE | `application/retention/runner.go:53`, `storage/clickhouse/retention/retention.go:54` | Có read cutoff và background delete; cần qualification mutations/physical reclaim TP-019 |
| Span minute rollup + late arrival marks | COMPLETE | `storage/clickhouse/rollups/rollups.go:54`, `analytics/sql/clean_minutes.sql` | Safety mark và raw fallback; backlog/8-day lookback cần theo dõi TP-019/026 |
| Alert rules/routing/silence/escalation | NOT_IMPLEMENTED | Webhook subscription tồn tại nhưng route inventory `httpapi/routes.go:61` không có alert policy engine | TP-024; không coi webhook đơn thuần là advanced alerting |
| SLI/SLO/error budget/burn-rate | NOT_IMPLEMENTED | `query/performance.go` có RED statistics; không có SLO persistence/evaluator/UI | TP-024, sau metric accuracy và completeness |
| AI incident assistant/NLQ | NOT_IMPLEMENTED | `cmd/aidemo` là producer demo; `root_cause.go` là heuristic | TP-025; cần evidence, privacy, quota và evaluation |
| Incident automation/runbooks | NOT_IMPLEMENTED | Replay executor không phải workflow engine; route inventory không có workflow/action policy | TP-025; chỉ thêm controlled actions có audit/approval |
| Internal Prometheus/health | COMPLETE | `observability/metrics`, `features/health/health.go`, `cmd/tracepilot/wiring.go:152` | Có metrics/pool/worker signal; deployment alerts/dashboard chưa có TP-026 |
| CI unit/integration/race/E2E | COMPLETE | `.github/workflows/ci.yml:70,124,127` | Pipeline có; current CI run không được truy vấn; local race bị CGO chặn, frontend flake TP-022 |
| Docker hardened single backend | COMPLETE | `deploy/compose.yaml:3,53`, backend/frontend Dockerfile | Không có DB HA topology trong compose này; chưa build lại image |
| Backup/restore/DR | UNVERIFIED | README có quy trình backup/restore; `docs/ROADMAP.md:69` còn yêu cầu tự động hóa | Không phải hoàn toàn không có docs; bản hiện tại chưa restore drill TP-020 |
| Sustained capacity / high cardinality | UNVERIFIED | `cmd/loadgen/main.go:1`, `docs/development/test-results.md` | Có load tool/smoke cũ, chưa xác nhận tải production TP-019/021 |
| Database replication/sharding/failover | UNVERIFIED | CH migrations dùng local MergeTree; không có managed DB infrastructure trong repo | Hạ tầng ngoài repo có thể cung cấp; TP-027 |
| Multi-region active-active | NOT_IMPLEMENTED | Application/cache/stream và SQL contracts hiện hướng single deployment | Chỉ cân nhắc sau TP-027; tránh overengineering |
| Billing/commerce modules | NOT_APPLICABLE | Không phải mục tiêu observability hiện tại | Không đưa vào roadmap |
