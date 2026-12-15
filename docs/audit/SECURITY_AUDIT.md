# TracePilot — Security audit

Ngày 2026-12-13; baseline và giới hạn kiểm chứng: [Audit Progress](AUDIT_PROGRESS.md). ID/trạng thái chuẩn: [Master Checklist](MASTER_CHECKLIST.md).

## Kết luận và phạm vi

Không xác nhận lỗ hổng P0, SQL injection, XSS, SSRF bypass hay cross-project read trong phần code đã kiểm tra. Điều này không chứng minh toàn hệ thống không có lỗ hổng. Audit không truy cập `.env`, không in secret, không dò mạng hoặc khai thác hệ thống đang chạy. Dependency scan local được ghi riêng; không thay thế kiểm tra cấu hình triển khai thật.

## Findings cần xử lý

| ID | Phân loại | Vấn đề | Điều kiện / tác động | Hướng xử lý |
| --- | --- | --- | --- | --- |
| TP-001 | Lỗi xác nhận qua source, P1 | Refresh TTL không áp vào session store | Cấu hình TTL ngắn chỉ hết cookie; token opaque bị giữ riêng vẫn theo hạn DB cố định. TTL dài lại bị DB cắt sớm | Contract TTL idle/absolute thống nhất, test đồng hồ giả |
| TP-002 | Rủi ro failure path, P1 | Rotation commit trước khi response session được tạo | Query membership hoặc ký token lỗi sau rotation có thể khiến browser giữ token cũ không dùng được | Thiết kế rotation/response recovery và retry có giới hạn, không mở reuse vô hạn |
| TP-003 | Hành vi xác nhận qua source, P1 | Revocation không tức thời xuyên replica | Role cache và ingest-token L1 replica khác còn hiệu lực tới TTL; stream có chu kỳ kiểm tra 15s | Công bố SLA thu hồi; invalidation/version dùng chung và fallback fail closed theo policy |
| TP-004 | Rủi ro resource abuse, P1 | Xác thực DB nằm trước query admission | Nhiều IP hoặc valid JWT gây chờ PostgreSQL trước gate, dù pool DB vẫn bounded | Gate rẻ trước DB; deadline stream auth; bảo vệ edge |
| TP-006 | Rủi ro resource abuse, P1 | Query được phép có thể dùng memory/join lớn | Timeout và max result không giới hạn đầy đủ state trung gian | ClickHouse user profiles, memory/read/join budgets, lỗi giới hạn có mã ổn định |
| TP-017 | Rủi ro integrity, P1 khi bật replay | Retry thao tác replay có thể thực hiện side effect hai lần | ID có `time.Now()`, cùng request ID không dedup | Idempotency key theo project/actor/command, persist trước dispatch; downstream contract |
| TP-021 | Rủi ro abuse/chi phí, P2 | Chưa có quota cardinality/storage theo project | Giới hạn từng request/queue không chặn label/endpoint mới liên tục | Quota series và ingest bytes, budgets, feedback trước khi drop |
| TP-023 | Khoảng trống product, P3 | RBAC hiện chỉ owner/user | Không có vai trò read-only hoặc quyền nội dung telemetry theo environment | Quyền chi tiết khi có yêu cầu thật; SSO/MFA/SCIM là backlog ngoài delivery hiện tại |

Mỗi finding có evidence file/line, nguyên nhân, acceptance và test plan trong checklist. Không nâng quyền cảnh báo chỉ vì thiếu một tính năng enterprise.

## Kiểm tra boundary hiện có

| Boundary | Kết quả source review | Bằng chứng |
| --- | --- | --- |
| JWT | Header/algorithm cố định, chữ ký constant-time, phân biệt access/ingest, kiểm issuer/audience/expiry và token version | `backend/internal/auth/jwt.go:18,159`; `access/authenticate.go:28,50` |
| Password | Có hash/verify, dummy verification và chặn tài khoản disabled; chưa benchmark password CPU riêng | `backend/internal/auth/password.go`, `application/session/credentials.go` |
| Refresh cookie / CSRF | HttpOnly, Secure theo production/TLS/trusted proxy; yêu cầu custom header trước đọc cookie; CORS allowlist | `features/session/cookie.go:19,38`; `middleware/middleware.go:149` |
| Browser token | Access token nằm trong module memory; localStorage chỉ lưu hint/scope, không lưu access token | `frontend/src/shared/api/client.ts:29`; `app/shell/app-shell.tsx:32` |
| RBAC / BOLA | Project lấy từ route/header rồi lookup membership; environment phải thuộc project; composite scope trong SQL/foreign keys | `access/authenticate.go:103`, `access/environment.go`; `client/scope.go:14` |
| Revocation account | Mỗi authenticated request đọc user/token version; stream kiểm tra lại trực tiếp định kỳ | `access/authenticate.go:41`; `access/stream.go:14` |
| API key | Ingest JWT chỉ cấp scope ingest, project claim phải khớp token row và token active | `backend/internal/auth/tokens.go:63` |
| SQL injection | SQLC + bind parameters; ClickHouse dynamic strings là column/operator/template nội bộ trong các đường đã đọc | `storage/clickhouse/client/query.go:23`; `client/filters.go:20` |
| XSS | UI render text qua React; Nginx có CSP; chưa thấy sử dụng HTML telemetry không sanitize trong search source | `frontend/nginx.conf.template:12`; `frontend/src/features/logs/log-row.tsx` |
| SSRF webhook | HTTPS validation, public-IP checks ở dial, tắt proxy môi trường và redirects | `domain/notification/webhook.go`; `application/notification/http_client.go:21` |
| SSRF replay | Allowlist hostname, kiểm DNS ở dial, private access chỉ khi bật, owner-only; body response bị bỏ | `application/replay/policy.go:93`; `executor.go:61`; `auth/roles.go:29` |
| Secret at rest | Webhook secret có mã hóa application-level; refresh token DB giữ digest; production validate secret/TLS | `storage/postgres/webhooks`, `identity/sessions.go:25`; `config/auth.go:184` |
| Telemetry redaction | Có key-based và free-text credential masking, nested limits, mặc định scrub bật. Chưa phải DLP hoàn chỉnh cho mọi PII/custom format | `normalize/normalizer.go:113`, `normalize/scrub.go:12`; `config/defaults.go:98` |
| Audit | Mutation identity/membership/webhook có audit cùng transaction; có request origin; chưa xác minh tamper-evident external archive | `storage/postgres/identity/audit.go`; `middleware/origin.go:16` |
| Rate limiting | Có IP/email/window và admission; process-local nên quota tăng theo số replica | `middleware/ratelimit.go`; `features/session/session.go:104` |

## Tiêu chí đóng security gate

- TP-001/002 có fault-path regression; TP-003 có test hai replica và SLA thu hồi rõ ràng.
- TP-004/006 kiểm thử abuse trên stack tạm: tải bị từ chối có giới hạn, metadata vẫn đọc được và không OOM.
- Fixture gồm secret trong nested JSON, URL, span events/links, logs, exemplars, webhook payload và replay. So storage/read/SSE/notification, không chỉ so output normalizer.
- Nếu bật replay, đóng TP-017 và kiểm chứng allowlist/private-network policy theo môi trường.
- Scan dependencies trên bản phát hành, kiểm TLS/secret thực tế, ghi lại residual risk. Không dùng kết quả `npm audit=0` để suy ra mọi dependency an toàn.
