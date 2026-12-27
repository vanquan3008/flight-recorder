# Kiến trúc mục tiêu và cách xác định sức tải

Giữ một Go binary với các worker hiện có và một console. Mỗi bước bên dưới là đề xuất để review. Không có thay đổi schema, API hoặc hạ tầng trong đợt audit.

## Hợp đồng giữa các chặng

|Chặng|Cam kết và xử lý lỗi đề xuất|
|---|---|
|SDK → Collector → OTLP|ACK sau khi lưu như hiện tại. Quy định timeout và thời gian retry của sender, dùng [sending queue bền của Collector](https://opentelemetry.io/docs/collector/resiliency/) nếu cần chịu restart. Đo tuổi item cũ nhất, dung lượng đĩa và lần hết retry. Hết ngân sách trả lỗi tạm hoặc partial rejection đúng loại.|
|Admission → worker|Giữ hai pipeline. Đặt giới hạn byte và concurrency theo project, riêng cho auth, ingest, query và background. Đếm cả batch đang flush. Kiểm tra fairness khi hai scope chậm chiếm cả hai writer. Không tăng worker cho tới khi đo pool wait.|
|ClickHouse → PostgreSQL|Giữ thứ tự đồng bộ. Đối soát raw candidate → failure event → incident link theo scope và event ID, kể cả lỗi trước khi StoreFailures chạy. Quét chồng cửa sổ cho late data, khóa theo scope, ghi idempotent và không tạo lại notification đã có. Lưu checkpoint sau commit. Đầu tiên chỉ báo chênh lệch.|
|Detector và outbox|Watermark UTC theo scope và detector version. Bù tuần tự có giới hạn, không đi qua khoảng lỗi, tách catch-up khỏi traffic nóng. Gắn delivery ID ổn định, receiver dedup. Trạng thái replay không rõ phải cho phép tra cứu trước khi thử lại.|
|Read API → console|Dùng chung định nghĩa scope, retention và trạng thái incomplete. Cache gồm project, environment, phiên bản policy/quyền, filter chuẩn hóa, cursor và bucket thời gian. Xác thực trước khi trả cache. Chỉ hợp nhất query giống hệt sau khi đo tỷ lệ trùng.|
|SSE|Bản tự host công bố preview, hiển thị gap và thời điểm đồng bộ, refetch cả incident. Nếu cần đủ sự kiện xuyên replica, đo polling trước khi thêm broker, thiết kế ID/cursor, retention và dedup trước khi cam kết replay.|

## Scale theo nút nghẽn

1. Chạy một replica và đo đồng thời ingest, đọc, detect, retention. Tách pool nền khi peak làm tăng wait của request. Giới hạn tổng connection theo công thức N replica × max pool mỗi tiến trình + job migrate + admin ≤ ngân sách kho. PG mặc định 20 mỗi tiến trình. Kiểm tra riêng ClickHouse và profile server. Mỗi batch event có tối đa hai scope writer đồng thời, mỗi scope có thể ghi log và span song song. Hai worker có thể cần tới 8 lượt kết nối đồng thời ở nhánh này, chưa kể metrics, query hay nền. Đây là phép tính upper bound theo mã.
2. Chạy hai replica sau load balancer với readiness và drain. Thay IP container cố định bằng service discovery có review proxy. Kiểm chứng refresh, revoke, token ingest, quota tổng, leadership detector, lease outbox và kết quả SSE khi đổi replica. Phối hợp qua PostgreSQL trước. Chỉ tách tiến trình khi profile cho thấy contention không kiểm soát được.
3. PostgreSQL theo dõi lock, dead tuple, WAL, p95 pool wait, EXPLAIN ANALYZE BUFFERS trên bản sao. ClickHouse kiểm tra system.query_log, parts, merges và EXPLAIN indexes. So sánh service-first với time-first cho log toàn project. Span có bloom/minmax, trace index và bảng failure chia tuần UTC. Đo pruning theo cửa sổ và chi phí mutation retention trước khi thay partition hay thêm projection.
4. Sampling ở Collector giữ lỗi và request chậm theo chính sách, đo bias của mẫu so với tổng request độc lập. Không tính SLO trực tiếp từ trace đã tail-sample. So sánh codec theo byte nén, CPU insert/merge và độ trễ đọc. Hot raw theo retention, warm rollup khi chấp nhận giảm độ chi tiết, cold object storage chỉ khi có nhu cầu restore và cơ chế xóa đồng bộ.

## Kế hoạch đo có thể lặp

- Cố định SHA, diff, CPU/RAM/IOPS, giới hạn container, cấu hình, dữ liệu seed và thời gian UTC. Đề xuất ma trận 1/10/100 tenant, 1/20/200 service, phân phối đều và 90% traffic vào một tenant. Dùng payload nhỏ, stack sâu, histogram lớn và label churn. Đây là đầu vào thử nghiệm.
- Tăng tốc độ gửi theo bậc đến khi queue tăng liên tục hoặc vượt SLO do nhóm vận hành duyệt. Burst 3 lần baseline, soak qua ít nhất một chu kỳ retention, lặp ba lần. Đo accepted, persisted unique, rejected, retry, unknown, p50/p95/p99 ACK, heap, RSS, GC, goroutine và saturation theo scope.
- Chạy đồng thời log search ngắn/dài, trace duration, topology, metrics và route top-N với 1/10/50 user, cache lạnh/ấm, cửa sổ 1h/24h/7d và 30d nếu policy cho phép. Đo scan bytes, memory peak, p95/p99, timeouts, render time, so kết quả với raw reference gồm late span và duplicate.
- Dung lượng dự trù = tổng theo signal của record/s × 86.400 × byte nén/record × ngày giữ × bản sao, cộng index, rollup, PG/WAL, backup và khoảng trống merge. Chi phí = GB-tháng theo tầng × đơn giá cộng compute, I/O và egress. Thời gian đầy queue khi quá tải ổn định ≈ phần trống / (tốc độ vào − tốc độ ra), lấy nhỏ nhất theo byte và item. Không ngoại suy khi phân phối payload đổi.
- Chỉ công bố capacity tại bậc ổn định giữ SLO cho cả tenant nhỏ, backlog trở về baseline và kiểm đếm ID khớp sau drain. Lưu raw report, cấu hình và giới hạn sai số cùng bản phát hành.
