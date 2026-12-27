# TracePilot — Đánh giá hệ thống

Ngày: **2026-12-13**, Asia/Bangkok. Baseline: `d680b84533944005a64f0575a0652705dde630bf`.

## Kết luận

TracePilot ở mức **MVP nâng cao / ứng viên pilot nội bộ có kiểm soát**. Code đã vượt mức demo: có OTLP logs/traces/metrics, phân quyền project, giới hạn tài nguyên ingestion, incident/issue, outbox, rollup và bộ test đáng kể. Tuy nhiên, **chưa có đủ bằng chứng để công nhận production-grade hoặc chịu tải lớn**. Không xác nhận được P0 trong phạm vi audit; các P1 về phiên đăng nhập, cô lập tài nguyên, tính đúng của metrics và vận hành nhiều replica cần xử lý trước khi mở rộng.

Đây là audit source và kiểm chứng local, không phải chứng nhận bảo mật, benchmark capacity hay pentest. Source ứng dụng không được sửa. Trạng thái và toàn bộ công việc nằm trong [Master Checklist](MASTER_CHECKLIST.md); số đo và giới hạn kiểm chứng ở [Audit Progress](AUDIT_PROGRESS.md).

## Kiến trúc và trách nhiệm

```mermaid
flowchart LR
  SDK[SDK / Collector] --> OTLP[OTLP HTTP + gRPC]
  OTLP --> N[Auth + normalize + redact]
  N --> Q[Bounded in-memory pipelines]
  Q --> CH[(ClickHouse telemetry)]
  Q --> PG[(PostgreSQL incidents / issues / outbox)]
  Q --> HUB[Process-local live hub]
  UI[React console] --> API[HTTP API + scoped access guard]
  API --> PG
  API --> CH
  HUB --> UI
  CH --> D[Rollup + heuristic detection]
  D --> PG
  PG --> W[Webhook worker]
```

- `cmd/tracepilot/app.go:52`: composition root kết nối application services và các storage adapters. Application/domain không phụ thuộc HTTP handler; test kiến trúc kiểm soát hướng dependency. Giữ modular monolith là hợp lý.
- PostgreSQL giữ identity, project/environment, membership, sessions, token registry, incidents/issues, evidence, replay, audit và webhook deliveries. ClickHouse giữ telemetry cùng index/rollup. Không nên đưa log raw trở lại PostgreSQL.
- `ingest/pipeline/worker.go`, `cmd/tracepilot/event_writer.go`: event batch được chia theo scope; logs và spans ghi song song, failure telemetry ghi trước incident metadata. ACK chờ kết quả lưu. Đây là ưu điểm reliability, đồng thời khiến PostgreSQL nằm trên đường ACK của các error events.
- `application/telemetryquery/service.go` và `application/retention`: lớp điều phối áp cutoff retention cho các đường đọc. Storage ClickHouse dùng parameter binding và scope UUID bắt buộc.
- `application/live/hub.go:15,93`: stream bounded, drop có thông báo gap; hub chỉ nằm trong process. Redis hiện là cache token, không phải event bus.
- `cmd/tracepilot/detection.go:61`, `storage/postgres/detection/lease.go:17`: detection có lease qua PostgreSQL và giới hạn số environment chạy đồng thời. RCA là heuristic có evidence, **không phải AI RCA**.

## Những phần đã làm tốt

| Lĩnh vực | Bằng chứng implementation | Ý nghĩa |
| --- | --- | --- |
| Backpressure | `ingest/pipeline/pipeline.go:48`, `submit.go`, `otlp/admission.go` | Giới hạn slots, bytes, project share; không ACK chỉ vì đã đưa vào RAM |
| Retry và lỗi input | `ingest/pipeline/worker.go:85,132` | Retry có backoff/jitter; chia batch để cô lập record invalid |
| Idempotency ingestion | `normalize/trace_normalizer.go:101`, `metric_identity.go:68`, `log_normalizer.go`; `db/queries/incidents.sql` | ID ổn định và occurrence uniqueness giúp chống retry trùng; vẫn phải kiểm chứng crash qua hai database |
| SQL safety | `storage/clickhouse/client/query.go:23`, `client/scope.go`; `db/queries/*` | Giá trị bind; SQL động dùng fragment nội bộ; chưa thấy đường SQL injection đã xác nhận |
| Query lifecycle | `storage/clickhouse/client/query.go:55,106`; `storage/postgres/client/session.go` | Context timeout, Close rows, statement/lock timeout |
| Notification | `db/queries/outbox.sql`, `application/notification/service.go` | Durable outbox, SKIP LOCKED, lease fencing, retry; không hứa exactly-once phía nhận |
| Security mặc định | `auth/jwt.go`, `auth/roles.go`, `session/cookie.go`, `config/auth.go` | JWT loại/issuer/audience, token version, cookie HttpOnly/Secure, secret validation |
| Outbound requests | `notification/http_client.go`, `replay/policy.go` | Kiểm tra DNS và IP tại lúc dial, tắt proxy môi trường và redirect |
| CI/deploy | `.github/workflows/ci.yml`, `deploy/compose.yaml` | Unit/integration/race/E2E, vulnerability checks; image nonroot và hardening |

Không coi các nhánh 501 khi backend optional là lỗi chức năng đã xác nhận: `cmd/tracepilot/app.go:106` thực sự wire các backend analytics/timeline/issues khi serve bình thường. Webhook/replay phụ thuộc cờ cấu hình.

## Rủi ro chính và điểm cần refactor

1. **Identity/session:** TTL database cố định khác cấu hình cookie (TP-001); refresh xoay token trước bước tạo response có thể thất bại (TP-002); cache quyền/token có cửa sổ stale ở replica khác (TP-003).
2. **Admission:** xác thực database trước gate; metadata và analytics dùng chung gate; pool đọc ClickHouse chỉ có 2 slot mặc định. Tối ưu đường này trước khi tăng workers (TP-004, TP-005).
3. **Queries:** thiếu ngân sách memory/read/join ở ứng dụng; performance trả toàn bộ group trước top-N; topology raw joins; trace aggregate filter phải tổng hợp nhiều trace; logs có chi phí sort/search đáng đo (TP-006–010). Xem [Query & Scalability](QUERY_SCALABILITY.md).
4. **Metrics:** storage có series identity nhưng API/UI chưa bảo toàn nó; màn hình nối các label-set khác nhau thành một series (TP-011). Query hiện trả các điểm gần nhất, thiếu aggregate/rate/histogram semantics cho dashboard đầy đủ (TP-012).
5. **Realtime:** local hub khiến SSE thiếu sự kiện replica khác. Live logs đã đối soát shared storage mỗi 5s/100 recent matches; incident alerts không có cùng periodic backfill. Bounded preview không phải durable replay (TP-013–015).
6. **Reliability:** chưa có reconciliation độc lập giữa telemetry và incident metadata; replay HTTP ghi dữ liệu chưa có idempotency key ổn định; detection không có durable catch-up cursor (TP-016–018).
7. **Operations:** thiếu qualification tải dài, restore tự động có thời gian đo, quota cardinality và bộ cảnh báo triển khai sẵn (TP-019–021, TP-026).

Không có bằng chứng cần viết lại toàn bộ backend, đổi ORM, thêm Kafka ngay, hay chia microservices ngay. Refactor theo các boundary cụ thể trên và giữ các test hợp đồng hiện có. Không gán nhãn dead code chỉ vì một interface hiện chưa được gọi từ UI.

## Production readiness

| Điều kiện | Đánh giá hiện tại |
| --- | --- |
| Core flows và guard rails trong source | Có, kiểm chứng unit local; integration/E2E hiện tại chưa chạy lại |
| Tính đúng của session và metrics | Có lỗi source đã xác nhận, cần sửa |
| Capacity/RPS/retention đã chứng minh | Chưa; số đo cũ 45 giây chỉ là smoke |
| Single replica, dữ liệu nội bộ, rollout có giám sát | Có thể dùng để pilot sau khi đóng P1 liên quan và chốt recovery contract |
| HA / realtime nhiều replica / multi-region | Chưa đủ; không dùng sticky sessions để thay thế event fanout |
| RPO/RTO và restore drill trên bản hiện tại | Chưa xác minh |

## Trả lời các câu hỏi phát triển

1. **Mức trưởng thành:** MVP nâng cao, chưa production-grade.
2. **Nghiêm trọng nhất:** TP-001/002/003, TP-004/005/006, TP-011/013/016/017 và thiếu qualification TP-019/020; mức tác động phụ thuộc bật replay hoặc dùng nhiều replica.
3. **Thiếu:** metrics query engine đầy đủ, distributed live delivery, alert policy/routing/silence, SLO/error budget, automation có kiểm soát, AI assistance/NLQ, quyền chi tiết enterprise.
4. **Đủ production chưa:** chưa đủ bằng chứng cho production tải lớn/HA; không suy diễn test xanh thành capacity.
5. **Refactor trước:** session contract, admission/resource budgets, query aggregation, metrics API/UI, event consistency.
6. **Tiếp theo:** sửa correctness → phục hồi/đo tải → hoàn thiện metrics/correlation và incident ownership → alerting/SLO.
7. **Chưa nên làm:** AI tự khắc phục, NLQ chạy SQL tự do, Kafka/microservices/multi-region khi chưa có số đo; SSO/SAML/SCIM ngoài scope hiện tại chỉ đưa vào backlog enterprise.
8. **Thứ tự hiệu quả:** [Roadmap 6 phase](DEVELOPMENT_ROADMAP.md), dùng acceptance gates thay vì cam kết ngày chưa có dữ liệu đội ngũ.

## Tham chiếu sản phẩm có chọn lọc

Mục tiêu là giảm thời gian điều tra, không sao chép mọi màn hình của đối thủ:

- TracePilot đã có service map; nên thêm giới hạn graph và ownership trước khi mở rộng visualizations. [Datadog Service Map](https://docs.datadoghq.com/tracing/services/services_map/) là tham chiếu về dependency investigation.
- Logs ↔ traces đã có; metric exemplars và series identity cần hoàn thiện. [SigNoz correlation](https://signoz.io/docs/traces-management/guides/correlate-traces-and-logs/) giải thích vai trò trace/span IDs.
- Issue grouping theo fingerprint đã có; ưu tiên accuracy/regression fixtures. [Sentry grouping](https://www.sentry.help/en/articles/13964350-why-are-my-events-grouped-or-separated-incorrectly-in-sentry) là tham chiếu, không phải bằng chứng TracePilot thiếu grouping.
- Chỉ thêm SLO sau khi xác định sampling, missing data và denominator. [Grafana SLO](https://grafana.com/docs/plugins/grafana-slo-app/latest/introduction/) cung cấp mô hình error budget/burn rate.
- Bảo vệ outage window bằng Collector persistent queue trước khi quyết định broker riêng. [OpenTelemetry resiliency](https://opentelemetry.io/docs/collector/resiliency/).
