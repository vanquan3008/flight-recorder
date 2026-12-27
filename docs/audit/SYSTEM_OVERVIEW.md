# TracePilot | Kiến trúc đang chạy trong mã nguồn

Ảnh chụp 13/12/2026, HEAD d680b84 cộng thay đổi chưa commit, kể cả migration PostgreSQL 000011 và các test mới. Đọc [kết luận](PRODUCTION_READINESS.md), [sổ rủi ro](AUDIT_FINDINGS.md), [cleanup](CODEBASE_CLEANUP.md), [tính năng](FEATURE_GAP_ANALYSIS.md), [đích](TARGET_ARCHITECTURE.md), [roadmap](PRODUCT_ROADMAP.md) và [kế hoạch](IMPLEMENTATION_PLAN.md). Các tài liệu audit có trước phản ánh mốc khác. Báo cáo này phân biệt bằng chứng trên đĩa và kết quả chạy.

## Ranh giới

|Thành phần|Trách nhiệm và phụ thuộc|
|---|---|
|backend/cmd/tracepilot/app.go, newApp và wire, dòng 35–90|Mở PostgreSQL và ClickHouse trước khi phục vụ, đăng ký đo pool, ghép cache, replay, retention, query, pipeline và hub. Hai kho đều là phụ thuộc khởi động.|
|backend/internal/domain, application, query|Kiểu dữ liệu, quy tắc issue/incident, điều phối qua interface, bộ lọc và lỗi truy vấn. application vẫn biết một số cấu hình và kiểu lưu trữ nghiệp vụ.|
|internal/ingest, transport/httpapi|Biên OTLP riêng với API console, xác thực, validation và mã lỗi. HTTP handler gọi service hoặc store qua interface.|
|internal/storage, backend/db|PostgreSQL qua SQL có tên và sqlc, ClickHouse qua client và SQL nhúng. Database version, migrations và schema test cần đi cùng binary.|
|frontend/src/app, features, shared|React, Router, TanStack Query, API client và SSE. Vite build console. UI render, lọc và giữ trạng thái chọn, nên lỗi diễn giải có thể xuất hiện ngay cả khi SQL đúng.|
|deploy, .github, scripts|Compose dev và production riêng, nginx mẫu, CI với DB tạm, release và script đóng gói, catalog mã nguồn. Không suy ra cấu hình máy thật từ file mẫu.|

## Một lần ghi và đọc

1. SDK hoặc Collector gửi OTLP gRPC 4317 hoặc HTTP 4318. Receiver giải mã, xác định project/environment từ token và cấu hình, chuẩn hóa resource, scope và record. Mặc định trong backend/internal/config/defaults.go:73–96 là 4 MiB/request, 10.000 record, 32 request đồng thời và giới hạn thuộc tính. Đây là cấu hình, chưa phải năng lực đo được.
2. Log và span đi qua pipeline/submit.go:15–178. Chia yêu cầu lớn, đặt chỗ theo project và ngân sách chung, chờ ACK từng item. Queue cấu hình 4.096, 64 MiB ước lượng, 2 worker, batch 1.024, flush 200 ms, thời hạn ghi 5 s. Bộ nhớ process còn gồm giải nén, object, request đang chờ, driver và kết quả query.
3. pipeline/worker.go:32–175 gom theo scope, retry lỗi tạm với exponential backoff có jitter, tách dữ liệu sai. cmd/tracepilot/event_writer.go:31–60 và application/logs/persist.go:15–46 ghi log và span song song vào ClickHouse, mỗi nhánh ghi thêm failure candidate. Sau khi cả hai thành công, PostgreSQL RecordFailures liên kết incident. Nhánh đã thành công có thể bị gửi lại khi nhánh kia lỗi. ACK thành công sau callback lưu, hủy context bên gửi vẫn có thể để lại bản ghi.
4. Metric đi qua metrics_pipeline.go:115–200 và metrics_worker.go:52–107, chia theo byte/point, chờ kết quả batch, ghi ClickHouse độc lập. Metric có giới hạn byte theo project riêng. Khi ghi lỗi tạm, worker trả lỗi cho sender thay vì dùng vòng retry của log. Lỗi tạm cần sender retry. Record không thể chứa được có bộ đếm rejected riêng.
5. Console đăng nhập, access token và refresh session có thời hạn. Guard.Admit, scoped, principalFor phân giải user, role và quyền theo project. Các pool log, metadata và analytics có mặc định 8/4/4 mỗi process. telemetryquery áp cutoff retention. Log lấy keys rồi details, trace dùng index và summary, metrics lấy các điểm gần nhất, topology nối span, performance tổng hợp route/service. readSettings giới hạn tài nguyên đọc. Đường ghi và rollup cần ngân sách riêng.
6. ClickHouse đánh dấu phút có span. rollups/rollups.go:48,112 tìm phút bẩn, tính lại, đánh dấu hoàn tất. analytics/performance.go:29,94 chọn phút sạch để dùng rollup, kết hợp raw cho phần còn lại. retention/runner.go:45 chạy dọn hai kho. Mặc định telemetry 7 ngày, incident 90, audit 180, delivery 30. Bằng chứng gốc có thể hết hạn trước incident.
7. Ngoài failure tức thời, intelligence/worker.go:13 gọi detector khi khởi động và theo phút. detection/service.go:39 chạy theo mốc UTC, lưu evidence và incident. Notification đọc outbox PostgreSQL, dispatch song song có giới hạn, ký payload, ghi outcome và lên lịch thử lại với jitter/Retry-After. Replay là hành động riêng có execution record, command hash và khóa theo actor, scope, incident.
8. Sau persist, hub trong process phát SSE theo scope. Client log bổ sung snapshot REST, client incident dựa vào luồng live. Kết quả đọc từ DB và số frame nhận được có thể khác nhau. Khi shutdown, pipeline ngừng nhận, chờ drain, hủy khi hết hạn. Crash cứng bỏ qua drain.

## Vận hành

deploy/compose.yaml chạy hai job migrate trước serve, console đợi backend healthy. Port bind loopback, filesystem read-only, bỏ capabilities, chứng thư mount ngoài, stop grace 60 s. IP cố định và một backend trong mẫu. Health handler ở internal/transport/httpapi/features/health/health.go:45–72 tách liveness, readiness có kiểm tra kho và metrics. Readiness thành công chưa chứng minh detector theo kịp hay outbox đã giao. Migration thành công ở một kho cũng chưa đủ để mở traffic.
