# TracePilot — Audit progress & validation record

Ngày **2026-12-13**, Asia/Bangkok. Baseline source: `d680b84533944005a64f0575a0652705dde630bf`. Working tree sạch khi bắt đầu. Lượt audit đầu thêm tài liệu dưới `docs/audit/`; lượt tiếp theo cập nhật checklist và các tài liệu/sơ đồ hiện có theo yêu cầu người dùng. Không sửa source ứng dụng, dependencies, schema hoặc CI.

## Deliverables

- [x] [System Assessment](SYSTEM_ASSESSMENT.md): architecture, maturity, production readiness và 8 câu hỏi kết luận.
- [x] [Security Audit](SECURITY_AUDIT.md): controls hiện có, risks có căn cứ và security gates.
- [x] [Feature Matrix](FEATURE_MATRIX.md): COMPLETE/PARTIAL/BROKEN/NOT_IMPLEMENTED/UNVERIFIED/NOT_APPLICABLE.
- [x] [Master Checklist](MASTER_CHECKLIST.md): 27 ID thống nhất, evidence/root cause/impact/severity/priority/solution/dependencies/complexity/acceptance/test/status.
- [x] [Development Roadmap](DEVELOPMENT_ROADMAP.md): 6 phase, dependencies, acceptance và Definition of Done.
- [x] Tài liệu này: phạm vi, kết quả kiểm chứng và phần chưa chạy.
- [x] [Query & Scalability](QUERY_SCALABILITY.md): tài liệu bổ sung theo trọng tâm chịu tải; query inventory, resource budgets, EXPLAIN/load/soak/recovery plan.

## Phương pháp và mức bằng chứng

Inventory repository, đọc implementation theo end-to-end boundary rồi đối chiếu tests/DDL/SQL/UI/config/CI. Không mặc định có API/schema là hoàn thiện. CONFIRMED, RISK, GAP và UNVERIFIED được tách ở checklist. Source evidence là file/function/line tại baseline trên; các số dòng có thể đổi sau implementation.

Đã dùng tham chiếu chính thức OpenTelemetry, ClickHouse, Grafana, SigNoz, Datadog và Sentry cho hướng thiết kế/product; các link nằm cạnh nội dung tương ứng. Chúng không được dùng làm bằng chứng rằng source TracePilot có hoặc thiếu feature. Không kiểm tra trạng thái CI remote trong lượt này.

## Phạm vi đã kiểm tra

| Module | Công việc thực hiện | Độ sâu / phần còn lại |
| --- | --- | --- |
| Composition/lifecycle | `cmd/tracepilot/app.go`, wiring, databases, supervise, serve; dependency boundaries và architecture tests | Đọc luồng chính, unit pass; chưa process-kill/shutdown fault drill |
| OTLP ingestion | HTTP/gRPC auth/admission/body limits, normalization, source/identity, pipeline submit/worker/retry/metrics và eventWriter | Đọc luồng chính + targeted normalizer; không chứng nhận mọi định dạng OTLP/interoperability SDK |
| Security/identity | JWT/password/tokens/cache, route scopes, project/environment guard, session/cookies, membership, secret/TLS validation | Source review + existing unit tests; chưa pentest/current two-replica revoke drill |
| Telemetry query | CH logs/traces/metric points/services/topology/performance SQL, schema/partition/index/pool/timeout | Đọc implementation/query chính; chưa chạy DB EXPLAIN/query_log |
| PostgreSQL | Incident/issues/outbox/session/membership queries, composite indexes/constraints, migrations inventory, retention locks | Đọc targeted queries; chưa review từng dòng SQLC generated code hoặc EXPLAIN optional-filter plans |
| Incident/detection/RCA | Persist path, grouping, analysis heuristics/evidence, lease/worker/rollup orchestration | Đọc principal flows; đánh giá detection quality trên dữ liệu thực chưa làm |
| Live streaming | Process hub, bounded subscribers/gap, stream handler/auth watcher, frontend reconnect | Source review + unit tests; chưa browser nhiều replica/broker test |
| Notification/replay | Durable outbox/claim/fencing/retry, HTTP client DNS restrictions, replay policy/capture/executor/persistence | Source review + unit tests; chưa gửi webhook thật hay replay vào service bên ngoài |
| Retention/rollup | Logical read cutoff, async mutations/partition expiry, policy locks, dirty/clean minute SQL và refresh lookback | Source review; current retention/rollup integration chưa chạy; không xóa dữ liệu |
| Frontend | Shell/session/scope/API client, topology/metrics implementation; traces/logs/operations/settings qua inventory, selected components và tests | 215 tests pass ở một worker; chưa đọc sâu từng UI component hoặc xác nhận accessibility mọi trang bằng browser |
| CI/Docker/deploy | `.github/workflows/ci.yml`, Makefile, Dockerfiles, nginx/compose configs, release inventory | Đọc config; chưa chạy image build/SQLC generation/deployment |
| Existing docs/loadgen | README, ROADMAP/FLOW/DETAILS tìm targeted evidence, development/test-results, implementation-roadmap, loadgen flags/workload | Historical results chỉ được trích là lịch sử; `aidemo` không audit sâu mọi provider request/prompt path |

## Kiểm chứng thực tế

Môi trường: Windows/PowerShell. Go launcher ngoài module báo 1.26.4 nhưng toolchain thực dùng trong backend qua auto-selection là **go1.26.12** (`go env GOVERSION`); **CGO_ENABLED=0**. Node **v24.16.0**, npm **11.13.0**. Không dùng secret hoặc địa chỉ DB từ `.env`.

| Lệnh | Kết quả quan sát | Giới hạn |
| --- | --- | --- |
| `go test ./...` trong backend | Exit 0; nhiều kết quả cached | Không dùng lượt cached làm bằng chứng duy nhất |
| `go test -count=1 -json ./...` | **Exit 0; 948 pass events cho test/subtest, 120 skip events, 76 packages pass** | Chủ động đặt `TRACEPILOT_INTEGRATION_TEST=0`, `TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=0`; không gọi DB thật. Count bao gồm subtests, không phải 948 top-level tests |
| `go vet ./...` | Exit 0, không diagnostics | Static analysis, không chứng minh không có runtime bug |
| `go run honnef.co/go/tools/cmd/staticcheck@2026.1 ./...` | Exit 0, không diagnostics | Version theo Makefile; không sửa module files |
| `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` | Exit 0, `No vulnerabilities found.` | Kết quả reachable-code/platform/tool/database tại thời điểm chạy; không chứng nhận mọi deployment/dependency an toàn |
| `go build ./...` | Exit 0 | Không build container image |
| `go test -count=1 -race ./...` | **Không chạy được**: `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` | Không tính là race pass hoặc source fail; cần Linux/CGO runner như CI |
| `npm run test` mặc định | Exit 1; topology test không tìm được button payment service | Lúc máy đồng thời chạy Go/vet/build; chưa kết luận root cause hoặc bug sản phẩm |
| `npm run test -- --maxWorkers=1 --reporter=json --outputFile=...` | **Exit 0; 77 suites, 215/215 tests pass** | Một lượt worker budget khác; không xóa failure ban đầu khỏi báo cáo |
| `npm run build` | Exit 0, gồm `tsc --noEmit` và Vite production build | Type check pass qua build; không coi đây là E2E |
| `npm audit --json` | Exit 0; info/low/moderate/high/critical đều 0 | Audit dependency registry tại thời điểm chạy |

Failure frontend đầu tiên:

```text
FAIL src/features/topology/page.test.tsx
lists services and shows the flow position and recent logs of the selected one
Unable to find role="button" and name /^payment service/i
at src/features/topology/page.test.tsx:40
```

Test artifacts raw được ghi trong thư mục temp của phiên local với prefix `tracepilot-audit-`: `go.jsonl`, `go.err`, `go-race.log`, `vitest.json`, `vitest.log`, `staticcheck.log`, `govulncheck.log`, `build.log`, `npm.json`. Đây là artifact tạm, không phải file được version-control hoặc permalink. Số liệu tóm tắt cần để review đã được ghi ở bảng trên.

## Chưa chạy / chưa đủ bằng chứng

- [ ] PostgreSQL và ClickHouse integration trên baseline audit. Các test có tồn tại và CI cấu hình chạy, nhưng 120 skipped test/subtest của lượt fresh không được tính là integration pass.
- [ ] Race detector trên CGO/Linux; local hiện không có compiler CGO được phát hiện. Không tự thay cấu hình máy để ép chạy.
- [ ] Playwright E2E với backend/DB disposable hiện tại; UI screenshot/manual accessibility toàn bộ surface.
- [ ] Docker image build/smoke, sqlc generate/vet/check, goimports format check, size-check và release workflow.
- [ ] Current remote CI status. Link CI và số đo trong `docs/development/test-results.md` thuộc commit/lượt cũ, không đại diện baseline audit.
- [ ] EXPLAIN/BUFFERS/ClickHouse query_log; cardinality/partition/pruning/latency/RSS measurements với DB thật.
- [ ] Sustained load, maximum capacity, 2-replica routing/revocation/fanout, failover/outage/recovery và restore drill.
- [ ] Production TLS certificates, real secret rotation/IAM/firewall/server-side ClickHouse profiles, external PG/CH HA/backup scheduler. Chúng có thể tồn tại ngoài repo.
- [ ] Exhaustive line-by-line audit mọi UI component, generated SQLC, dependency source hoặc AI demo provider path. Các phần đó được inventory/test hoặc targeted review, không tuyên bố đã security-audit toàn bộ.

Không test load, tắt database, xóa/move dữ liệu, migrate schema, gửi webhook/email hay replay tới hệ thống đang chạy. Không tạo benchmark hoặc kết quả fault test giả. Các failure drills trong roadmap là công việc tương lai trên môi trường tạm.

## Cập nhật sau audit

### 2026-12-13 — Checklist và đồng bộ sơ đồ

- Thêm 27 checkbox TP-001…027 theo priority vào Master Checklist, với 27 anchor tới finding chi tiết. Tất cả còn OPEN; đây là cập nhật tài liệu, chưa triển khai bản sửa.
- Liên kết audit vào README, DETAILS, ROADMAP và implementation-roadmap cũ. Thêm sơ đồ hiện trạng write/read/live, kiến trúc mục tiêu và dependency graph của 6 phase; phần mục tiêu dùng nét đứt và ghi rõ chưa triển khai.
- Sửa SVG overview: batch 1024, CH failure events, PG issue/evidence metadata, rollup stage, local SSE và live-log polling. Làm rõ không có transaction xuyên hai DB và replay khác webhook về transport/signing.
- Đọc thêm `frontend/src/features/logs/use-live-logs.ts` và `frontend/src/shared/api/live-incidents.tsx`: live logs **đã có** REST reconciliation mỗi 5s/100 recent matches; live incident alerts không có cùng polling. Điều chỉnh TP-013 và Feature Matrix thành PARTIAL cho nhiều replica, phân biệt bounded preview với full-event fanout. Không xem thiếu fanout là mất telemetry đã persist.
- Tạo lại source/function catalog: **846 files, 5138 functions, 229 callable signatures, 99 named SQL queries**; `node scripts/update-source-map.cjs --check` qua.
- Chromium headless đã render **22/22 sơ đồ HTML**, không có Mermaid syntax error hoặc page error. Sửa lỗi Mermaid có sẵn ở note của sơ đồ streaming (dấu chấm phẩy bị hiểu thành dấu tách lệnh).
- Parse **6 Mermaid blocks** trong FLOW/ROADMAP/audit documents: qua. Kiểm 27 checkbox/anchor và toàn bộ internal anchor của HTML: qua. Local file links trong 12 tài liệu Markdown: không có đường dẫn đích bị thiếu. SVG parse XML và `git diff --check`: qua.
- Đã xem ảnh render của sơ đồ hiện trạng và SVG overview. Không chạy lại backend/frontend application suite vì lượt này chỉ đổi tài liệu.

### Quy tắc theo dõi implementation

1. Tạo issue/PR theo TP ID và ghi owner khi bắt đầu triển khai.
2. Giữ checklist là canonical status; khi fix, thêm commit/test evidence, ngày và residual risks rồi mới đóng.
3. Feature matrix chỉ đổi COMPLETE khi luồng thực và acceptance tương ứng đã qua. UNVERIFIED chuyển trạng thái khi có artifact current-run.
4. Khi query/schema/architecture đổi, cập nhật FLOW/DETAILS/product roadmap hiện có và báo cáo này; không để số đo cũ gắn với commit mới.
