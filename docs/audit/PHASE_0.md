# Phase 0 | Nhật ký triển khai 13/12/2026

Quyết định hiện tại vẫn là **No-Go**. Các kết quả dưới đây bổ sung cho [baseline audit](PRODUCTION_READINESS.md) và [kế hoạch](IMPLEMENTATION_PLAN.md). Thử nghiệm chạy trên working tree d680b84 có thay đổi local. Không đẩy code, sửa dữ liệu hệ thống thật hoặc áp migration vào DB có sẵn.

**Kết quả cuối**. Linux Go 1.26.12 chạy `go test -race -p 3 -count=1 ./...` với TRACEPILOT_INTEGRATION_TEST=1 và TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1. Exit 0, 76 package qua, 15 không có test, không có báo cáo race. Không tăng timeout để qua test. Manifest SHA-256 của 851 file local thuộc backend, frontend, scripts, .github và deploy trước và sau lượt cuối đều là `5233E1D9109FB6E0781667765640364104A0B939B0873EB05526817B93A5B50F`. Log và manifest tạm nằm trong %TEMP%/tpaudit1312. Chưa có artifact từ CI trên commit phát hành.

**Còn mở trước production**. A01 cần thiết kế đối soát tự động có review, A03 cần SLA thu hồi token ingest và đo ảnh hưởng lên pool, A10 cần xử lý kết quả không chắc chắn sau khi đóng tab. Phase 1 tiếp tục với checkpoint detector, restore drill và live preview xuyên replica. Chưa có kết quả capacity hoặc DR để nâng quyết định phát hành.

## 0.2 · Thu hồi quyền

- Guard gọi MemberRole trên mọi request dự án của thành viên thường. Loại bỏ cache role và hook invalidation ở members. Cache project và environment vẫn hoạt động. Khi membership đã bị xóa trước lúc lookup, cả read và write sẽ bị từ chối. Request đã được cấp quyền trước lúc thu hồi có thể vẫn hoàn thành. Tăng một lần lookup PG khi lẽ ra trúng cache, cần đo p95 và pool wait trước rollout.
- Test hai Guard dùng chung store kiểm tra đọc, ghi và cấp lại quyền. Test stream kiểm tra thành viên bị xóa, tài khoản disabled và tài khoản không còn tồn tại. Giữ chu kỳ kiểm tra 15 giây với timeout 2 giây và deadline token. Đây là cấu hình, chưa phải SLA đã đo.
- Test hai CachedTokenSource dùng chung byte cache, với đồng hồ giả, xác nhận token không được kéo dài TTL khi replica khác nạp từ cache chung. Ingest vẫn có cửa sổ stale tới TTL ban đầu, mặc định 30 giây. Không suy ra mọi replica nhận revoke tức thời.
- Đã chạy hai container backend từ image cuối, chung PG và CH, không qua load balancer. Cùng token thành viên thường đọc services ở A và B trả 200, mở SSE ở B trả connected. Xóa membership qua API trên A trả 204. GET tiếp theo trên B rồi A đều 403. SSE ở B kết thúc sau 14,98 giây tính từ phản hồi xóa. Một mẫu không xác định p99. Còn kiểm tra qua proxy production, xoay khóa và tải sau thay đổi.

## 0.3 · Ghi hai kho và mất ACK

TestRetryConvergesAcrossStorageBoundariesIntegration dùng PostgreSQL 17 và ClickHouse 26.8 thật. Chèn lỗi có chủ đích ở biên callback, giữ event ID qua hai lần phát lại. Mỗi dòng dùng project riêng và webhook fixture chỉ ghi outbox.

|Điểm ngắt|Raw span|Failure CH|Incident link PG|Delivery PG|
|---|---:|---:|---:|---:|
|Sau ghi raw|1|0|0|0|
|Sau ghi failure|1|1|0|0|
|Trước gọi PostgreSQL|1|1|0|0|
|Sau commit, trước ACK|1|1|1|1|
|Sau mỗi lần retry ở cả bốn trường hợp|1|1|1|1|

Cả bốn kịch bản qua. ClickHouse đếm hàng logic bằng FINAL. Không chứng minh số bản sao vật lý, transaction phân tán hoặc tự phục hồi nếu sender bỏ retry. Chưa kill DB giữa transaction. Xem [truy vấn đối soát](../../scripts/audit/README.md) để kiểm tra theo cửa sổ. Đã chạy với scope trống và dữ liệu giả có một log thiếu failure, một span đủ failure và link. Kết quả mỗi kho đúng với fixture. Chưa bật auto-repair.

Đã thử Collector Contrib 0.145.0 trong network tạm. OTLP/HTTP gửi một log, exporter không nén, file_storage trên volume và hàng đợi 32 request, một consumer. Receiver trả 200, đích giả nhận cùng dấu hiệu payload và trả 503 năm lần. Dừng Collector, chuyển đích sang 200 và start lại cùng storage. Đích nhận log mà không phải submit lần nữa. Ở container khác với tmpfs riêng 128 KiB, payload khoảng 256 KiB nhận 503, mã 14 và no space left on device. Thử nghiệm này kiểm tra restart có trật tự và hết chỗ ghi trên Collector. Chưa kiểm thử mất điện hoặc lỗi filesystem tại triển khai thực.

## 0.4 · Replay và delivery

- Console lưu duy nhất khóa ngẫu nhiên trong sessionStorage theo user, project, environment và incident. Reload cùng tab có thể nhập lại request gốc với khóa cũ. Máy chủ so hash để ngăn dùng lại khóa cho lệnh khác. Không ghi target, header hoặc body vào storage. Không gửi khi storage không thể giữ khóa. Khi lỗi, refresh lịch sử và yêu cầu chọn rõ nếu muốn cấp khóa mới.
- Test frontend bao gồm retry trong cùng form và sau remount, kiểm tra không lưu URL. Test backend xác nhận GET/HEAD cũ có RequestID vẫn hoạt động, POST/PUT/PATCH/DELETE thiếu khóa bị chặn. Quy tắc này đã có ở working tree trước đợt triển khai, client cũ gửi mutation cần kiểm tra trước rollout.
- TestReceiverCanDeduplicateAfterLostDeliveryResponse dùng HTTP loopback. Đích ghi nhận ID rồi đóng kết nối, lần gửi tiếp có cùng ID. Đích nhận hai HTTP request. Receiver phải tự dedup. Không có cam kết exactly-once.
- Đóng tab hoặc xóa storage làm mất khóa. Trạng thái failed do hết thời gian chờ kết quả không chứng minh đích chưa xử lý. Giữ replay tắt trong pilot cho đến khi duyệt chính sách xử lý kết quả không rõ.

## 0.1 · Môi trường và lỗi phát hiện khi chạy

- Docker Desktop chạy lại được. Dùng container riêng, cổng động loopback và database riêng cho Playwright. Chạy migrate up hai lần trên từng kho. PG 11/11 và CH 15/15, không dirty, không pending. sqlc 1.31.1 generate và vet qua, diff so với mã local không có thay đổi khi bỏ khác biệt CRLF.
- Go trong module dùng toolchain 1.26.12. Lượt Windows bật cả hai cờ integration có ba test lỗi. Test TLS healthcheck qua khi chạy riêng mà không tăng timeout. Hai test trang log và trace lớn trả ClickHouse 396 vì áp giới hạn tổng kết quả buffered trước khi consumer cắt trang.
- Đã thêm Client.QueryPage dành cho hai consumer có giới hạn byte và đóng sớm. Không đặt max_result_bytes ở mức request cho hai truy vấn này. Vẫn áp profile server, giới hạn RAM, scan, join, group, threads, deadline và admission. Các query buffered vẫn giới hạn 32 MiB. TestWideLogsPageByBytesWithoutLosingRecordsIntegration và TestTracePageReturnsCursorWhenQueryExceedsWireLimitIntegration cùng các test budget và hủy đọc đều qua khi chạy lại. Cần kiểm tra thêm profile production có thể áp trần riêng.
- Bản Windows build lại thành công. Frontend npm ci trên bản sao sạch báo 0 vulnerability, type check và Vite build qua. Bộ test replay 3/3 qua.
- Test nâng cấp CH 14 → 15 giữ failure cũ, cột mới mặc định rỗng. Lần đầu chạy test PG 10 → 11 chạm deadline của fixture. Lượt race Linux đầu tiên dùng snapshot trước sửa paging và thiếu sqlc.yaml cùng .env.example trong bản sao. Các lần chạy lại phải dùng đủ fixture và code đã sửa.
- PG 10 → 11 qua sau khi chạy lại với cùng timeout trên Windows và Linux. Giữ nguyên trạng thái replay cũ và bổ sung hash rỗng. Với CH trước bước 10, thử swap và copy 240 điểm trên DB tạm. Trước bước drop, mỗi bảng có 240 ID phân biệt, sum(value) = 28.680, EXCEPT từ bảng cũ sang bảng mới trả 0 dòng. Test rekey riêng xác nhận đọc sau drop.
- Vitest 221/221 trong 50 file. Playwright 41/41 trên Chromium với một worker, gồm test dùng fixture và luồng đăng nhập thật. Chạy trên bản build trước khi sửa câu chữ nút xác nhận replay. Image server và console được build lại sau sửa, chạy nonroot:nonroot và nginx. Console trả 200 cho / và /healthz, proxy API không token trả 401. Không dùng certificate hoặc secret production.
- go vet, staticcheck 2026.1, govulncheck và git diff --check qua. Linux Go 1.26.12 với cả hai biến integration bật. Lượt đầu có bốn package lỗi, gồm hai file thiếu, hai lỗi paging và một timeout ghi trace. Chạy lại 11 package liên quan với -race trên snapshot đủ file đều qua.
