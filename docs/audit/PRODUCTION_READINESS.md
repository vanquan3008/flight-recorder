# Quyết định phát hành | 13/12/2026

> Đây là mốc trước triển khai. Xem [kết quả Phase 0](PHASE_0.md) để cập nhật các mục Docker, migration, integration, race, Playwright, phân quyền, phân trang và replay. Điểm bên dưới giữ nguyên để so sánh lịch sử.

**No-Go cho production có cam kết độ bền, bảo mật và khả dụng.** Cho phép đánh giá nội bộ với dữ liệu giả, một replica, sender có retry, replay tắt và chấp nhận live preview. Không dùng pilot làm kênh cảnh báo duy nhất. Lý do quyết định là chưa chứng minh khôi phục sau ghi một phần, thu hồi quyền xuyên replica, khả năng chịu tải và restore. [A01–A12](AUDIT_FINDINGS.md) và [kế hoạch](IMPLEMENTATION_PLAN.md) chỉ rõ điều kiện xét lại.

## Thang điểm

Đánh giá kỹ thuật, không phải tỷ lệ uptime hay coverage. Mỗi nhóm gồm thiết kế kiểm soát / hiện thực / kiểm thử cục bộ / bằng chứng vận hành, mỗi phần 0–25 theo bước 5. 0 là chưa có bằng chứng, 5 là có cấu hình hoặc kế hoạch, 10 là một phần, 15 là đường chính, 20 có cả nhánh lỗi, 25 đủ bằng chứng cho phạm vi mục tiêu. Trung bình đều **60,6/100**. Một gate chặn phát hành có quyền phủ quyết điểm trung bình.

|Tiêu chí|Điểm|Cấu phần|Căn cứ|
|---|---:|---|---|
|Reliability & availability|65|20/20/20/5|Readiness, bounded queue, drain có test. Chưa có failover thật, A02/11.|
|Performance & scalability|55|20/15/15/5|Pool, budget đọc, batching, rollup. Thiếu mixed load và graph bound, A07–09.|
|Security & data isolation|65|20/20/20/5|Role và token version, stream recheck, giới hạn admission. Còn cache read và thiếu proof thu hồi, A03.|
|Data integrity & durability|50|15/15/15/5|Có thứ tự ghi, deterministic replay ID. Không có bằng chứng hội tụ sau lỗi giữa hai kho, A01/10.|
|Fault tolerance & recovery|45|15/15/10/5|Retry và shutdown hoạt động trong fixture. Chưa kiểm chứng catch-up, restore và mất ACK, A02/04/11.|
|Maintainability & extensibility|80|25/25/25/5|Tách module, composition root, typed SQL, test kiến trúc và static checks. Cần cập nhật catalog và tài liệu theo snapshot.|
|Testing & deployment|65|20/20/20/5|Go, TS, Vitest, CI có DB và race. Local thiếu các gate A12.|
|Operational observability|60|20/20/15/5|Có self-metrics, health và pool gauges. Chưa chứng minh cảnh báo hữu hiệu cho lệch kho, detector lag và restore.|

## Nhật ký xác minh

Windows amd64, Go 1.26.4, HEAD d680b84 kèm thay đổi local. Dùng node_modules có sẵn. Phạm vi gồm inventory repo, đọc sâu các đường chính, diff và test. Không chứng nhận từng dòng generated SQL, dependency hay mọi cấu hình production bên ngoài. Log tạm trong %TEMP%/tpaudit1312 trên máy thực hiện, không phải artifact CI lâu dài.

|Lệnh hoặc phép thử|Kết quả của lượt này|
|---|---|
|go -C backend test -count=1 ./...|Exit 0, 76 package ok và 15 không có test. Không bật hai biến integration, không tính test DB bị skip là pass.|
|go -C backend build -o %TEMP%/tpaudit1312/tp.exe ./cmd/tracepilot|Pass. Sau cleanup build lại thành after.exe cũng pass.|
|go -C backend vet ./... và staticcheck@2026.1 ./...|Cả hai exit 0.|
|govulncheck@latest ./..., go mod verify trong backend|Không báo vulnerability, verify exit 0. Kết quả theo phiên bản và cơ sở dữ liệu lúc chạy.|
|npm --prefix frontend run check, test, run build, audit|Pass. Vitest 50 file, 220 test, 124,12 s. Vite build 4,54 s. npm audit báo 0. Không chứng minh an toàn runtime.|
|Sau C01, gofmt -l và git diff --check vùng notification, test -count=1 cho notification, ingest/pipeline và cmd/tracepilot|Không có lỗi format hoặc diff. Ba package pass, chạy lại verbose các nhánh lỗi.|
|go -C backend test -race ./...|Exit 2 do yêu cầu CGO. Bật CGO_ENABLED=1 riêng cho notification gặp thiếu gcc. Chưa thể kết luận về race, deadlock hoặc goroutine leak dài hạn.|
|Migrations|Kiểm kê 11 PostgreSQL up và 15 ClickHouse up liên tiếp. Kiểm tra cặp tên thấy PG init và 15 CH không có down cùng tên. Đây là giới hạn rollback tự động, không kết luận SQL lỗi. PG 000011 thêm command_hash có default. Chưa chạy SQL upgrade, downgrade, sqlc generate/vet hay restore thật.|
|docker compose config -q|Ban đầu thiếu image và biến secret. Dev pass với giá trị giả. Production sau khi đặt hai image mẫu thiếu frontend/.env, chỉ pass với --no-env-resolution. Chưa xác thực secrets, cert, proxy, volume hoặc health runtime.|
|Docker 29.10.1, desktop status|Không kết nối được dockerDesktopLinuxEngine. Không chạy image build/smoke, PG 17, CH 26.8, Playwright với stack thật hoặc release workflow. Không trỏ test vào database hiện có.|

## Thí nghiệm lỗi

- **Queue và burst**. TestSubmitRejectsWhenQueueStaysFull, TestMetricsBackpressureIsRetryableOverloadNotARejection và TestRequestLargerThanTheQueueIsAdmittedInParts pass. Xác nhận nhánh overload và chia request, chưa mô phỏng peak traffic nhiều máy.
- **Store unavailable**. TestEventWriterLinksNothingWhenClickHouseFails, TestStorageOutageIsReportedOnce và TestSubmitRecoversAfterTemporaryStoreOutage pass với store thay thế. TestInterruptedRequestStillCommitsAdmittedEventsAndCountsThem cho thấy timeout phía gửi chưa đủ để kết luận chưa ghi.
- **Shutdown**. TestShutdownDrainsQueuedWork, TestMetricsPipelineSubmitAndShutdownAreSafeConcurrently, TestMetricsShutdownTimeoutFailsInFlightRequestsRetryably và TestDispatchRecordsTheOutcomeEvenAfterShutdownCancelsTheContext pass. Chưa kiểm tra kill container lúc merge/commit.
- **Probe bổ sung**. Dùng go test -c -overlay thêm TestAuditProbe tạm cho pipeline, queue 4, batch 1, worker 1, submit một event. Lượt gọi đầu PowerShell tách sai flag, đã chạy lại với flag có dấu nháy. Store gọi HTTP loopback trả chậm 150 ms, client timeout 30 ms. Quan sát 3 lần gọi, persisted 0 và lỗi deadline. Đổi callback thành panic trước commit, tiến trình test thoát mã 2. Khởi chạy lại binary test, 0 lần ghi tự động trong 100 ms, gửi lại thì persisted 1 trong một lần. Đây là lỗi chủ động trong fixture, chưa tìm thấy panic tự phát hoặc chứng cứ mất bản ghi đã ACK.
- **Microbenchmark**. go -C backend test -run '^$' -bench BenchmarkSubmitBatch -benchmem ./internal/ingest/pipeline trên i7-10510U, BenchmarkSubmitBatch-8, 78 vòng, 14.375.010 ns/op, 869.987 B/op, 53 allocs/op. pipeline_test.go:202 dùng 256 event, 4 worker và store trả nil. Có tác vụ khác chạy cùng máy. Không chuyển số này thành throughput OTLP, latency DB hay SLO.

Đối chiếu nguyên tắc [OWASP về kiểm tra quyền](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html) và [Go race detector](https://go.dev/doc/articles/race_detector). Xem [kịch bản capacity](TARGET_ARCHITECTURE.md) trước khi đưa ra bất kỳ giới hạn thương mại nào.
