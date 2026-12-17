# TracePilot · Kế hoạch đánh giá và nâng tải

Ngày 16/12/2026 · Mã nguồn `2ae6583` · Phạm vi M0 trong [roadmap](ROADMAP.md#technical-qualification-roadmap).

**Quyết định đề xuất** — Giữ một ứng dụng Go với PostgreSQL và ClickHouse. Ưu tiên đo tính toàn vẹn khi retry, độ trễ từng API và chi phí cấp phát trên đường ghi. Chỉ tăng số replica sau khi biết giới hạn của một tiến trình và phần tài nguyên còn trống ở hai cơ sở dữ liệu.

Để chạy lại phép đo và tự kiểm tra các con số, xem [hướng dẫn thực hành benchmark](LEARNING_AND_BENCHMARKS.vi.md).

## 1. Bằng chứng hiện có

| Nguồn | Kết quả | Cách sử dụng |
| --- | --- | --- |
| [README](../README.md#measured-capacity), 60 giây, 1.000 span + log tổng cộng mỗi giây, 5 lượt đọc/s | PostgreSQL 2 vCPU có 101/300 lượt đọc lỗi, p95 3,621 s. Với 4 vCPU có 0/300 lỗi, p95 689 ms | Kiểm tra lại CPU, thời gian chờ pool, lock và nguồn trả 503 trước khi quyết định nâng máy. |
| [Roadmap](ROADMAP.md#current-baseline), 5 phút, 3 project | Khoảng 497 span/s, 497 log/s, 100 điểm/s, 5 lượt đọc/s, p95 đọc chung 96 ms | Mốc thử ban đầu. Khác workload và cấu hình nên không dùng để tính mức tăng tốc so với README. |
| Kiểm tra cục bộ Windows amd64, Go 1.26.4, i7-10510U | `go -C backend test ./...` thành công, 76 package báo ok, 15 package không có test | Chưa xác nhận integration trên hai DB, trình duyệt, race và tải end-to-end. |
| [BenchmarkSubmitBatch](../backend/internal/ingest/pipeline/pipeline_test.go#L202), 256 event cùng scope, 4 worker, flush 1 ms, hàm lưu trả nil | 3 lần đo được 880.610–899.190 B/op, 53–55 allocs/op. Lần chạy riêng có profile đạt 848.907 B/op, 50 allocs/op | Ba lần đầu chạy cùng bộ test nên bỏ qua so sánh thời gian. Benchmark bỏ qua OTLP, DB và Live Tail. |

Trong profile `alloc_space`, tỷ trọng cấp phát trực tiếp là **persist 40,18%**, collect 20,79%, admit 19,63%, persistScope 18,38%. Đây là lượng cấp phát tích lũy của benchmark. Cần đo thêm heap còn sống, GC và CPU ở tải thực. Chưa có số liệu kết luận công suất production.

### Kết quả tối ưu worker ngày 16/12/2026

So sánh mã nền `2ae6583` với bản thay đổi trong [worker.go](../backend/internal/ingest/pipeline/worker.go). Cả hai dùng cùng [bộ benchmark](../backend/internal/ingest/pipeline/pipeline_test.go#L202), chạy 7 lần mỗi trường hợp trên máy nêu trên. Mỗi lần Submit gửi 256 sự kiện. Bảng ghi trung vị từng chỉ số.

| Dữ liệu gửi | B/op trước | B/op sau | Giảm B/op | allocs/op trước → sau |
| --- | ---: | ---: | ---: | ---: |
| Cùng project và environment | 871.978 | 327.278 | 62,5% | 52 → 38 |
| Cùng project, hai environment xen kẽ | 888.728 | 690.700 | 22,3% | 72 → 70 |

Mỗi worker giữ một bộ đệm riêng và xóa tham chiếu sau khi mọi goroutine ghi xong. Lô cùng phạm vi đi thẳng tới persistScope. Đổi lại, bộ đệm còn tồn tại khi worker nhàn rỗi. Cần đo RSS khi rảnh và khi đầy tải. Kết quả trên chỉ xác nhận giảm số byte cấp phát, chưa chứng minh mức tăng thông lượng hoặc mức giảm RSS.

```powershell
go -C backend test ./internal/ingest/pipeline -run '^$' -bench '^BenchmarkSubmitBatch' -benchmem -benchtime=500ms -count=7
```

## 2. Rủi ro cần kiểm chứng theo mã nguồn

| Ưu tiên | Quan sát | Thử nghiệm và quyết định |
| --- | --- | --- |
| P0 · ACK và retry | [Persist](../backend/internal/application/logs/persist.go) ghi log và span song song rồi ghi incident nếu có lỗi đủ điều kiện. [Worker](../backend/internal/ingest/pipeline/worker.go) có thể gọi lại cả scope tới 3 lần. | Cố ý làm PostgreSQL lỗi sau khi ClickHouse ghi thành công. Gửi lại cùng ID, đối chiếu bản ghi vật lý, kết quả API, occurrence và outbox. Nếu trùng, sửa tính idempotent trước khi tăng worker. Giữ ACK sau khi hoàn tất các bước ghi bắt buộc. |
| P0 · Công bằng giữa project | [Submit](../backend/internal/ingest/pipeline/submit.go) giới hạn số event và byte. Worker ghi tối đa 2 scope song song mỗi batch và đợi cả nhóm. [Metrics](../backend/internal/ingest/pipeline/metrics_worker.go) ghi lần lượt từng scope trong nhóm, đã có rejectRemaining và giao retry lỗi tạm thời cho sender. | Cho một scope ghi chậm, đo p99 các scope còn lại và thời gian trả quota. Chỉ thử lập lịch công bằng hơn khi tái hiện được ảnh hưởng. Kiểm tra retry của exporter trước khi thêm retry tại server. |
| P1 · Cấp phát | [persist](../backend/internal/ingest/pipeline/worker.go) đã bỏ map và channel khi lô chỉ có một scope. | Đã đo lô cùng scope và lô hỗn hợp. Đo thêm lô nhỏ, sự kiện lỗi cần chia đôi và hủy context ở tải thực. |
| P1 · Live Tail | [app.go](../backend/cmd/tracepilot/app.go#L86) gắn callback chạy trước settle. [Hub](../backend/internal/application/live/hub.go#L93) tạo log record và duyệt danh sách subscriber mỗi lần broadcast, kể cả subscriber khác project. | Đo với 0/32/128 subscriber, thêm client chậm. Nếu CPU hoặc ACK tăng mạnh, thử bỏ bước chuyển đổi khi không có người nhận và lập chỉ mục theo project. Giữ lọc environment, gap và giới hạn bộ đệm. |
| P1 · Đọc dữ liệu dài ngày | [Traces](../backend/internal/storage/clickhouse/traces/traces.go#L41) cần tổng hợp mọi trace phù hợp khi lọc duration. [Overview](../frontend/src/features/overview/use-overview-data.ts) tải theo hai đợt. | So sánh có/không lọc duration ở 1h, 24h, 7 ngày. Đo rows/bytes đọc, bộ nhớ và thời gian hiển thị đủ Overview. Chỉ thử bảng tổng hợp nếu truy vấn vẫn vượt SLO. Kiểm tra span đến muộn, retention và phân trang. |
| P1 · Metrics | [loadgen](../backend/cmd/loadgen/workload.go) dùng gauge tổng hợp với tên cố định. Lưu lượng điểm/s chưa mô tả được số chuỗi khác nhau. | Giữ nguyên điểm/s, tăng số tổ hợp label lên 10 lần. Theo dõi bộ nhớ, thời gian detection, số part và merge. Nếu cần quota series, định nghĩa cửa sổ đếm, hành vi khi vượt hạn mức và khả năng phục hồi của project. |

## 3. Tiêu chí đánh giá

Dùng ngưỡng dự kiến trong roadmap cho giai đoạn ổn định. Chốt thêm mục tiêu p99 ACK, độ trễ hiển thị, thời gian phục hồi và ngân sách máy với đội vận hành trước khi cam kết SLA.

- p95 riêng từng API danh sách trace và log ≤ 1 giây. p95 riêng topology và performance trong cửa sổ 24h ≤ 2 giây.
- Tối thiểu 99,9% request hợp lệ thành công cho mỗi nhóm tín hiệu và nhóm đọc. Tách thành công một phần, từ chối, timeout, retry và lượt client không phát được. Loại lần đo có skipped starts khỏi kết luận đạt tải mục tiêu.
- Sau khi hàng đợi xả hết, mọi ID được ACK phải đọc được trong phạm vi retention. Không có occurrence trùng do retry. Với partial success, đối soát số lượng và dùng lô có ID hợp lệ đã biết trước.
- Báo cáo riêng từng project khi tải lệch. Project phụ vẫn phải đạt ngưỡng ổn định. Khi quá tải, ghi nhận mức từ chối và thời gian xả sau khi giảm tải. Dừng tăng tải nếu backlog tăng liên tục, có mất dữ liệu hoặc tiến sát hạn mức RAM/đĩa của môi trường thử.

## 4. Cách đo lặp lại

**Chuẩn bị** — Dùng stack thử riêng, tài khoản tạo được project và hai DB có thể khôi phục. Ghi SHA, phiên bản DB, giới hạn CPU/RAM/IOPS, số replica, pool, worker, batch, timeout, retention, kích thước payload p50/p95 và tỷ lệ lỗi. Giữ cố định các biến khác khi so sánh. Tách máy phát tải để kiểm tra giới hạn client.

**Mốc 1× đề xuất** — 3 project chia đều 500 span/s, 500 log/s, 100 điểm/s và 5 lượt đọc/s. Đây là mốc lấy từ thử nghiệm ngắn. Thay bằng phân bố thực khi có dữ liệu pilot. Ở tốc độ này, 24 giờ tạo 43,2 triệu span, 43,2 triệu log và 8,64 triệu điểm. Đo byte nén thực tế trên mẫu trước khi cấp đĩa, cộng dung lượng merge, replica và bản sao lưu.

Chạy smoke sau khi đặt `TRACEPILOT_LOAD_EMAIL`, `TRACEPILOT_LOAD_PASSWORD` và token metrics nếu cần. Kiểm tra địa chỉ mặc định 127.0.0.1 cổng 8080 và 4318 trỏ đúng stack thử. Mỗi lần chạy tạo project mới.

```powershell
go -C backend run ./cmd/loadgen -projects 3 -spans-per-second 500 -logs-per-second 500 -metric-points-per-second 100 -reads-per-second 5 -error-fraction 0.02 -read-window 24h -warmup 30s -duration 5m
```

`-prefill 5m -history 24h` chỉ trải khoảng 330.000 bản ghi theo thời gian. Để đo đủ 24h cần khoảng 95,04 triệu bản ghi ở 1×. Dùng prefill theo khối lượng hoặc bổ sung khả năng dùng lại project đã seed. Xác nhận số lượng theo giờ, scope và tín hiệu trước khi đo.

| Bước | Kịch bản đề xuất | Bằng chứng cần lưu |
| --- | --- | --- |
| A | Chạy riêng ghi, riêng đọc trên dữ liệu đã seed, rồi chạy hỗn hợp. Tăng 0,5× → 1× → 1,5× → 2×, mỗi nấc 10 phút. | Tốc độ thực gửi và lưu, p95/p99 từng endpoint, CPU, RSS, GC, queue, pool wait, lock, truy vấn ClickHouse đọc nhiều byte nhất. |
| B | Chọn mức cao nhất đạt A, chạy 2 lượt độc lập × 60 phút với cùng phân bố dữ liệu ban đầu và worker nền bật. | So sánh từng lượt, lưu mẫu mỗi 5 giây. Nếu trượt, giảm một nấc và thử lại. |
| C | Giữ tải nền, tăng lên 3× trong 2 phút rồi về mức nền 10 phút. Thử riêng phân bố 90/5/5, log lớn, tỷ lệ lỗi 10%, nhiều series và SSE. | Độ trễ project phụ, thời gian queue về mức nền, gap, retry và 429/503 theo nguyên nhân. |
| D | Ngắt từng DB, thử lỗi giữa hai lần ghi, retry từ exporter, SIGTERM khi còn backlog và khôi phục bản sao hai DB trên stack mới. | Đối soát ID, incident, outbox, audit, thời gian sẵn sàng và phần dữ liệu phải phục hồi. |
| E | So sánh 1 và 2 replica cùng tổng CPU/RAM sau load balancer. Dừng replica giữ lease, thu hồi token trên A và thử lại trên B. | Độ trễ thu hồi quyền, Live Tail xuyên replica, số lượt detection và webhook, pool tổng, p99 và chi phí trên một triệu bản ghi. |

**Khoảng trống công cụ** — [report.go](../backend/cmd/loadgen/report.go) có p99 theo nhóm, từng endpoint mới có p50/p95. [main.go](../backend/cmd/loadgen/main.go) chia đều tải, dùng project mới và gộp skipped starts cả warmup vào bộ đếm. Bổ sung p99, thống kê theo project và pha, trọng số, dùng lại fixture, đầu ra JSON và probe đo từ ACK tới lần đọc thấy đầu tiên. Khi chờ tính năng trọng số, có thể chạy ba tiến trình với tốc độ riêng cho ba project. Dùng fixture riêng cho lỗi ghi, gRPC và SSE. Đo số bản ghi lưu thực tế bằng truy vấn độc lập.

## 5. Thứ tự triển khai

1. **PR1 · Backend và QA** — Bổ sung báo cáo và fixture ở trên, test percentile, tách warmup, lưu cấu hình đã loại bí mật. Hoàn tất A và B để có mốc so sánh.
2. **PR2 · Backend và vận hành** — Tự động hóa C và D. Nếu phát hiện mất hoặc trùng dữ liệu, xử lý trước các thay đổi hiệu năng. Đối chiếu timeout với [cấu hình mẫu](../backend/.env.example). Ba lần ghi tối đa 5 giây mỗi lần cộng backoff có thể vượt 15 giây shutdown nếu không bị hủy sớm.
3. **PR3 · Backend** — Đã vượt mục tiêu giảm ≥ 20% B/op ở benchmark cùng scope. Còn kiểm tra race trên máy hỗ trợ và workload B trước khi kết luận về tải hỗn hợp.
4. **PR4 · Theo kết quả đo** — Nếu chờ PostgreSQL cao, phân tích lock và transaction incident. Nếu ClickHouse đọc nhiều, tối ưu truy vấn tốn byte nhất. Nếu CPU tăng theo SSE, tối ưu Hub. Mỗi PR thay đổi một yếu tố và có kết quả trước/sau cùng cách hoàn tác.
5. **PR5 · Vận hành** — Thực hiện E. Tính tổng kết nối của tất cả replica và phần dự phòng cho migration, quản trị, failover. Chỉ tách dịch vụ nếu thử nghiệm cho thấy nhu cầu mở rộng độc lập và hai replica vẫn không đạt mục tiêu.

Lệnh kiểm tra hồi quy cục bộ, chạy từ thư mục gốc khi máy rảnh

```powershell
go -C backend test ./...
go -C backend test ./internal/ingest/pipeline -run '^$' -bench '^BenchmarkSubmitBatch$' -benchmem -count 10
```

**Đầu ra cuối M0** — Công bố mức tải ổn định cao nhất vượt cả hai lượt B cùng cấu hình, dung lượng lịch sử, phân bố project, giới hạn tải đột biến, thời gian phục hồi, kết quả đối soát và chi phí. Ghi riêng các trường hợp chưa đạt. Nếu chưa chạm ngưỡng lỗi, chỉ công bố mức đã thử thành công.
