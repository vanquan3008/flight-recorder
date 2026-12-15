# TracePilot — Development roadmap từ audit

Ngày 2026-12-13; baseline `d680b84`. Công việc/priority/complexity/acceptance chuẩn ở [Master Checklist](MASTER_CHECKLIST.md). Đây là thứ tự thực hiện, chưa phải cam kết lịch vì chưa có quy mô đội ngũ, workload và phần cứng mục tiêu.

Tôn trọng định hướng modular monolith và scope hiện có trong [product roadmap](../ROADMAP.md). Các mục audit tương ứng BASE-01…07, ACCESS, SLO, AI và release gates ở tài liệu đó; không coi hai bộ ID là hai lần triển khai. Khi tạo issue/PR, dùng `TP-*` để truy vết finding và liên kết milestone sản phẩm tương ứng.

## Phase 1 — Security & System Stabilization

**Mục tiêu:** sửa hành vi sai và bảo vệ hệ thống khi dependency chậm trước khi thêm traffic.

| Thứ tự | Tasks / ID | Kết quả cụ thể |
| --- | --- | --- |
| 1 | TP-001, TP-002 | Session lifetime contract thống nhất; refresh có failure recovery an toàn |
| 2 | TP-003 | Revocation SLA và test hai replica cho role/token; chính sách degraded cache |
| 3 | TP-004, TP-005, TP-006 | Pre-auth gate, metadata/analytics budgets riêng, ClickHouse memory/read/join profiles |
| 4 | TP-011 | Bảo toàn metrics series ID từ storage tới UI, tách label-set |
| 5 | TP-017 nếu bật replay | Scoped idempotency key/unknown-outcome contract; không tự retry side effect |
| 6 | TP-016, TP-020 thiết kế + fixture ban đầu | Chốt delivery/RPO/RTO, mô tả partial commits, validate reconciliation approach và restore procedure |
| 7 | TP-022 | Xử lý nguyên nhân frontend flaky test; giữ full CI gate |

**Dependencies:** Không cần feature mới hay microservices. Instrumentation TP-019/026 bắt đầu trong phase này để đo trước/sau. Khi rollout nhiều replica, TP-013 phải chốt và kiểm chứng bounded preview hiện có hoặc triển khai đầy đủ fanout nếu contract yêu cầu; nếu vẫn single process thì ghi limitation rõ.

**Acceptance criteria:** Auth/correctness regression pass; query abuse được giới hạn mà metadata còn usable; fixture metrics tách đúng instance; replay bật phải có idempotency; không có P0/P1 correctness đã xác nhận còn mở cho deployment đã chọn.

**Definition of Done:** PR có linked TP ID và evidence test; Go unit/integration/race, frontend type/test/build và E2E critical flows pass trên runner phù hợp; security scans sạch hoặc residual risk có owner; cập nhật checklist, không chỉ đổi code.

## Phase 2 — Functional Completeness

**Mục tiêu:** hoàn thiện investigation flows từ signal tới incident, recovery và realtime với contract rõ ràng.

| Tasks / ID | Deliverable |
| --- | --- |
| TP-012 sau TP-011 | Metrics discovery/range/step API, rate/reset/temporality và histogram semantics; UI tách raw samples khỏi aggregates |
| TP-014, TP-015 | Live gap/resync UX, bounded backfill, retry jitter/Retry-After và cancellation |
| TP-013 nếu nhiều replica | Shared fanout + scope/dedup; không dùng sticky routing làm giải pháp dữ liệu |
| TP-016 | Reconciler hoặc durable ledger theo contract đã chọn; error telemetry và incident/outbox khôi phục idempotent |
| TP-018 | Watermark/catch-up per scope, freshness/no-data behavior; giữ detection lease hiện có |
| TP-023 phần nhỏ khi cần | Reader role/content policy theo nhu cầu pilot, không kéo IAM federation vào milestone này |

**Dependencies:** Phase 1 đóng correctness/budget blockers; dùng existing normalizers/query service/storage adapters, không tạo pipeline thứ hai trùng chức năng. Realtime choice phụ thuộc yêu cầu best-effort hay replay bền vững.

**Acceptance criteria:** Counter reset và histogram fixtures đúng; correlation sang trace/log đúng scope; incident không đếm trùng sau retry/reconcile; live view báo gap và resync có giới hạn; detection xử lý window thiếu theo policy.

**Definition of Done:** API/OpenAPI/types/UI đồng bộ; có integration và E2E error/permission/no-data/retention paths; tài liệu delivery/freshness/disabled-feature behavior và checklist cập nhật.

## Phase 3 — Performance & Production Readiness

**Mục tiêu:** xác định tải bền vững và chứng minh phục hồi trên deployment mục tiêu.

| Thứ tự | Tasks / ID | Deliverable |
| --- | --- | --- |
| 1 | TP-019 | Workload/hardware/SLO baseline, query_log/EXPLAIN và load artifacts; dùng [Query & Scalability](QUERY_SCALABILITY.md) |
| 2 | TP-007 | Top-N từ SQL, summary/buckets/quantiles vẫn đúng |
| 3 | TP-008/009/010 | Chỉ áp cache/projection/trace summary/graph rollup có before-after evidence |
| 4 | TP-021 | Active-series/new-series/ingest/storage quotas, endpoint normalization, noisy-neighbour protection |
| 5 | TP-026 | Dashboard + alert + synthetic write/read + runbooks, metrics độc lập với instance được giám sát |
| 6 | TP-020 | Automated paired backups, restore drill đo RPO/RTO, key/migration compatibility |
| 7 | TP-019 kết thúc | Ramp/soak/recovery, rollout/canary; công bố capacity/headroom và giới hạn |

**Dependencies:** Phase 1 bắt buộc; Phase 2 metrics/reconciliation cần cho correctness gates tương ứng. Không chờ đến phase này mới đo query; đây là giai đoạn qualification chính thức.

**Acceptance criteria:** Hai lượt tải đại diện đạt budgets đã chốt, không tăng backlog/RSS vô hạn; metadata vẫn usable khi CH chậm; accepted/persisted/retry accounting khớp IDs; restore đạt mục tiêu; có cảnh báo và owner cho mọi failure mode trọng yếu.

**Definition of Done:** Báo cáo đo ghi commit/config/data shape/hardware/time/errors/skips; CI full và image checks pass; rollback/runbook/backup drill được review; chưa có benchmark thì chưa đánh dấu production qualified.

## Phase 4 — Advanced Observability

**Mục tiêu:** giảm thời gian điều tra và alert noise trên nền dữ liệu đã đúng.

| Module | Tasks | Giá trị / độ phức tạp |
| --- | --- | --- |
| Service ownership/catalog | Owner, runbook, environment, dependency metadata bên cạnh graph sẵn có | Operator biết chuyển incident cho ai; M. Không xây lại service map |
| Advanced alert policy | TP-024: versioned rules/evaluator state, no-data, silence, routing/dedup/escalation qua outbox hiện có | Alert actionable thay vì chỉ anomaly mặc định; L |
| SLI/SLO/error budget | TP-024: qualified denominator, sampling/completeness, rolling windows và multiwindow burn-rate | Ra quyết định theo reliability target; L, chỉ sau metrics correctness |
| Incident intelligence | Timeline liên signal, deployment/change context khi có nguồn thật, evidence quality và explainable hypothesis | Tăng chất lượng điều tra; M/L. Không gọi heuristic là causal proof |

**Dependencies:** Phase 2 typed metrics/correlation/catch-up; Phase 3 budgets/monitoring; TP-023 permission/content policy khi thêm nguồn dữ liệu mới.

**Acceptance criteria:** SLO fixture xác minh late/missing/sampled data; rule version/no-data/silence đúng; incident links truy cập đúng scope; đo actionable-alert ratio và thời gian điều tra trước/sau, không chỉ đếm số feature.

**Definition of Done:** Product owner xác nhận workflow; evaluator restart/idempotency tests; UI/API/docs đồng bộ; quota và runbook cho mỗi module.

## Phase 5 — AI Intelligence & Automation

**Mục tiêu:** trợ giúp điều tra có evidence và hành động có kiểm soát; không tự động hóa dựa trên giả thuyết chưa xác minh.

| Thứ tự | Tasks / ID | Giới hạn bắt buộc |
| --- | --- | --- |
| 1 | TP-025: evidence-linked incident summaries/postmortem drafts | Phân biệt fact/hypothesis, privacy policy, citations tới evidence có quyền |
| 2 | TP-025: NLQ thành typed read plan | Allowlist query/operators, bắt buộc scope/time/row/memory budgets, preview; không cho SQL tùy ý |
| 3 | TP-025: runbook suggestions và workflow state | Actions tách khỏi model output; quyền, approval theo risk, idempotency, audit/dry-run và outcome unknown |
| 4 | TP-025: evaluation và cost controls | Token/request/cost quota, timeout/provider outage; dữ liệu telemetry là untrusted input |

**Dependencies:** Phase 4 evidence/ownership; TP-023 privacy/access; TP-017 action idempotency; Phase 3 recovery. AI tracing demo tiếp tục dùng để kiểm chứng instrumentation, không coi nó là AI RCA backend.

**Acceptance criteria:** Offline evaluations đạt rubric được chốt về supported claims/leakage/usefulness/latency/cost; provider lỗi không phá investigation thủ công; prompt injection không cấp quyền/execute action; mọi action có record và bounded recovery.

**Definition of Done:** Eval artifacts, threat model và cost envelope có owner; opt-in capture theo project/role/environment; feature flags và rollback. Chưa đạt thì giữ experimental, không bật auto-remediation.

## Phase 6 — Distributed Scale & Enterprise

**Mục tiêu:** tăng availability/capacity theo nhu cầu đo được, giữ isolation và vận hành được.

| Tasks / ID | Gate triển khai |
| --- | --- |
| TP-027: hai replica backend, shared service budgets, rolling deployment | TP-003/013 đã đóng, total pool/quotas được tính theo replica count |
| TP-027: PostgreSQL HA/ClickHouse replication, failover/migration ownership | Có RPO/RTO, restore drill và managed infrastructure decision; không suy ra HA từ backend replicas |
| Broker/persistent ingestion tier nếu cần | TP-016/019 chứng minh outage/durability yêu cầu vượt Collector persistent queue |
| Read/write worker separation hoặc sharding | Measured contention/capacity chứng minh cần; scope routing và dedup/rollup correctness đã thiết kế |
| TP-023: enterprise role/content policy, audit export | Customer requirement cụ thể; default deny và cross-sink privacy tests |
| SSO/MFA/OIDC/SAML/SCIM, multi-region | Backlog riêng ngoài delivery hiện tại; chỉ ưu tiên khi yêu cầu/scale justified |

**Dependencies:** Phase 3 capacity/recovery là bắt buộc; Phase 5 không phải điều kiện để làm HA khi khách hàng cần availability sớm. Phases 4–6 có thể được sắp lại theo nhu cầu, nhưng không bỏ correctness gates.

**Acceptance criteria:** Failover/rolling restart đáp ứng declared loss/recovery window; fanout và revocation xuyên replica đúng; noisy tenant không làm vượt budget chung; audit migration/restore trên topology đã chọn.

**Definition of Done:** Topology/infrastructure-as-code và runbooks được review, có test deployment/failover/restore hiện tại, capacity/cost được công bố; chỉ ghi COMPLETE cho scope đã chứng minh.

## Các việc chưa nên ưu tiên

- Viết lại Go backend, thay database, chia mỗi feature thành microservice khi chưa có measurement.
- Thêm graph mới khi topology hiện có chưa được bound và benchmark.
- Kafka/multi-region trước khi biết outage window, RPO/RTO và sustainable throughput.
- SLO lấy trực tiếp từ sample chưa xác minh; AI tự chữa lỗi hoặc NLQ tự chạy SQL không giới hạn.
- Đồng loạt xây enterprise federation ngoài scope hiện tại, làm chậm correctness và qualification.
