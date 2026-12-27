# Trạng thái sản phẩm

Mốc 13/12/2026. Đánh giá đường đi từ đầu vào qua lưu trữ tới người dùng. Implemented but incomplete nghĩa là đã nối các bước chính trong code nhưng còn thiếu kiểm chứng hoặc một số trường hợp. Partially implemented nghĩa là thiếu một phần nghiệp vụ chính. Broken or risky áp dụng khi dùng theo cam kết nêu trong bảng. Missing nghĩa là không tìm thấy luồng sản phẩm tương ứng. Không có dòng nào đủ bằng chứng Production-ready cho triển khai nhiều tenant.

|Năng lực|Trạng thái|Điểm đã nối và phép thử còn thiếu|
|---|---|---|
|OpenTelemetry ingestion|Implemented but incomplete|Receiver → normalize → queue → ACK sau callback lưu. Test quá tải và lỗi store. Cần Collector thật retry khi mất ACK giữa batch và đếm ID sau restart (A01, A02).|
|Logs|Implemented but incomplete|ClickHouse → keys/details → tìm kiếm và live tail. Cần test trang sâu, cùng timestamp, chuỗi ngắn và cutoff qua nhiều service (A08).|
|Metrics|Partially implemented|Store → series_id → danh sách, biểu đồ và exemplar. Thiếu range theo step, rate/reset, histogram buckets, sparse series (A06).|
|Distributed tracing|Implemented but incomplete|Span → index → summary → chi tiết phân trang. Cần so trace kéo dài và span đến trễ với raw (A08).|
|Search & Query Engine|Partially implemented|Có filter theo signal, cursor và budget đọc. Chưa có ngữ nghĩa truy vấn tương quan tùy ý hoặc chi phí đã đo theo tenant (A07–09).|
|Dashboard & visualization|Partially implemented|Các trang cố định với biểu đồ và drill-down. Chưa xác nhận luồng tạo, lưu, chia sẻ dashboard có version và phân quyền. Ưu tiên view điều tra dùng lại được.|
|Service map & dependency|Partially implemented|Join parent, link → graph → chọn service → log. Chưa có giới hạn nghiệp vụ cho graph và thông báo truncation (A07).|
|Request performance|Implemented but incomplete|Raw + rollup → quantile và xếp hạng trong SQL → service/endpoint. Cần so late span và top-N đồng hạng với raw trên CH (A07).|
|Incident & issue|Broken or risky|Candidate → PG liên kết incident, detector định kỳ → evidence → UI. Mất một chặng ghi hoặc nghỉ nhiều phút có thể bỏ qua bằng chứng (A01, A04).|
|Alerting & notification|Partially implemented|Outbox → webhook ký → outcome/retry. Chưa chứng minh receiver dedup sau timeout, thiếu SLO routing và silence (A10).|
|Live monitoring nhiều replica|Broken or risky|SSE cục bộ, snapshot log định kỳ, có thể hụt incident ở replica khác (A05).|
|Retention & rollup|Implemented but incomplete|Cutoff đọc, dọn nền, dirty minute → done. Cần chứng minh xóa vật lý, xử lý đổi policy, late data và khôi phục hai kho (A11).|
|Multi-tenancy & access|Implemented but incomplete|Session → Guard → project/environment → role. Đã tách pool, mutation kiểm tra role mới. Cần kiểm chứng thu hồi read, SSE, token và quota xuyên replica (A03, A09).|
|Request replay|Broken or risky|UI tạo key → PG claim → HTTP → complete. Khi mất kết quả, reload và gửi lại có thể tạo lệnh mới (A10).|
|AI-powered observability|Missing|Worker intelligence chạy detector theo thời gian. Chưa tìm thấy luồng model có quyền truy cập, dẫn nguồn, đánh giá và kiểm toán trên console.|

## Đối chiếu với checklist trước

- TP-001/002 đã có lifetime và callback chuẩn bị trước khi xoay session ở storage/postgres/identity/sessions.go:17,42,86 và features/session/session.go:135. Vẫn cần transaction test thật.
- TP-003 giảm rủi ro cho mutation và stream. TP-004/005 đã có admission trước auth ở Guard.scoped:139 và streaming:174, tách pool metadata. Không suy rộng kết quả này sang mọi endpoint public.
- TP-006/007 có readSettings và QUALIFY row_number theo dimension. Giới hạn kết quả không loại chi phí GROUP BY. TP-011 có series_id từ SQL đến page.tsx:55. TP-015 có jitter và Retry-After trong shared/api/retry.ts:15, cần đo reconnect đồng loạt.
- TP-017 có claim và hash. TP-022 không tái hiện ở lượt Vitest này. Chưa đóng thủ công mục nào trong [checklist cũ](MASTER_CHECKLIST.md).
