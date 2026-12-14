# Tinh gọn có kiểm chứng

## C01 | Low | Đã xử lý

Trước sửa, backend/internal/application/notification/service.go:149 khai báo Service.dispatch chỉ chuyển nguyên đối số và attempt 0 sang dispatchWithAttempt. Ba caller ở service_test.go:94,115 và shutdown_test.go:66. Đường thực dùng processDue → dispatchAttempt:144 → dispatchWithAttempt với số lần do store cấp. Wrapper khiến test gọi một đường phụ và che giá trị attempt.

Đã xóa wrapper private và truyền 0 trực tiếp tại ba test. Đã rà reference trong package và repo, build tags, script, workflow và deploy. Method private không phải route, không đăng ký động và không liên quan SQL, migration hay public API. Effort S, không phụ thuộc. Nghiệm thu bằng tìm lại caller, gofmt, test notification, build binary và diff check. Xem [kết quả](PRODUCTION_READINESS.md). Hoàn tác riêng hunk nếu cần.

## Quyết định cho phần còn lại

|Nhóm|Thành phần|Căn cứ và hành động|
|---|---|---|
|Giữ|backend/db/*/migrations, sqlc, SQL nhúng, scripts đóng gói, hai Compose|Lịch sử nâng cấp, go:embed, CI và cấu hình vận hành có thể dùng dù không có caller Go trực tiếp. PG 000011 phải đi cùng query và generated model.|
|Giữ|pipeline và metrics_pipeline, mock/stub trong test|Khác đơn vị ACK, cách chia batch, giới hạn point. Giữ fixture để mô phỏng outage. Chưa có căn cứ hợp nhất generic.|
|Kiểm tra trước khi bỏ|analytics/performance.go:81–82,99 topGroups|SQL đã lọc top-N nhưng hàm còn sắp xếp và có test kiểm tra tie. Chỉ bỏ phần trùng sau so sánh output và benchmark A07.|
|Refactor|cmd/tracepilot/event_writer.go:46 và application/logs/persist.go:15|Cả hai lọc Candidate cho hai đích. Dùng cùng fixture kiểm tra tập ID trước khi đề xuất tính một lần. Không đổi thứ tự ghi hoặc thêm service. A01.|
|Thay thế có tương thích|features/metrics/metric-chart.tsx:5, page.tsx:55|Tách cách diễn giải histogram sau khi có API theo loại. Giữ fallback cho server cũ thiếu series_id cho tới khi chốt version hỗ trợ. A06.|
|Tối ưu|SQL logs, traces, topology và rollup|Đo query plan trước khi thêm index. Tránh bỏ nhánh raw cho phút bẩn hoặc thay FINAL tùy tiện. A07–08.|
|Đồng bộ sau review|docs/audit/MASTER_CHECKLIST.md và tài liệu roadmap cũ|Giữ snapshot và ID, gắn commit/test khi đóng từng mục. Dùng [đối chiếu](FEATURE_GAP_ANALYSIS.md) cho working tree hiện tại.|

## Phạm vi rà soát

Quét TODO/FIXME/deprecated trong backend ngoài sqlc và frontend/src chưa cho thấy mục đủ căn cứ để xóa. TypeScript bật noUnusedLocals/noUnusedParameters. Staticcheck và kiểm tra import hỗ trợ phát hiện dead code nhưng không chứng minh route, dependency hay biến môi trường vô dụng. Các mặc định trong config/defaults.go cần kiểm tra đường override và policy production trước khi bỏ. Không xóa package, asset, migration, dữ liệu hay env. Chưa có chứng cứ đủ chắc cho dependency dư qua lazy route, Vite plugin, build tag hệ điều hành, integration và release.

Mỗi PR dọn tiếp theo cần danh sách reference cả chuỗi ký tự, interface, reflection, đăng ký route, embed, generator, test, CI và image. So sánh API/schema trước và sau, chạy đúng suite và cập nhật source map ở snapshot phát hành. Không trộn regenerate toàn repo với diff người dùng.
