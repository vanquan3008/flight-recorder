# Tài liệu TracePilot

Lần đầu chạy dự án, hãy bắt đầu với [hướng dẫn cài đặt](../README.md#quick-start). Sau khi đăng nhập, [gửi dữ liệu OTLP](../README.md#send-telemetry) và mở một trace lỗi để kiểm tra log liên quan.

## Chọn tài liệu theo công việc

| Bạn cần làm gì? | Đọc ở đâu? | Kết quả cần kiểm tra |
| --- | --- | --- |
| Cấu hình máy phát triển | [Nguồn cấu hình](FLOW.md#sources) và [ClickHouse cục bộ](../README.md#local-clickhouse) | Backend kết nối được cả hai cơ sở dữ liệu, console gọi được API |
| Tìm nơi xử lý một request | [Luồng ứng dụng](FLOW.md) và [bản đồ mã nguồn](diagrams.html#source-map) | Theo được request từ điểm nhận đến nơi ghi hoặc đọc dữ liệu |
| Điều tra lỗi gửi telemetry | [Phản hồi OTLP](FLOW.md#ingestion-contract) và [giới hạn tài nguyên](FLOW.md#log-and-workload-budgets) | Phân biệt bản ghi bị loại với request cần gửi lại |
| Thử API | [Kiến trúc HTTP](FLOW.md#http-api-architecture) và [bộ request Postman](tracepilot.postman_collection.json) | Xác minh quyền truy cập đúng project và environment |
| Đo hiệu năng | [Bài thực hành](#benchmark) và [kế hoạch đánh giá tải](#đánh-giá-tải) | Ghi lại phiên bản, cấu hình, dữ liệu đầu vào và kết quả từng lần đo |
| Đánh giá MVP | [Tiêu chí phát hành](../README.md#mvp-scope-and-release-criteria) và [mẫu báo cáo kiểm thử](ROADMAP.md#release-evidence) | Ghi rõ phần đã đạt, chưa chạy và giới hạn còn lại |
| Xử lý sự cố khi vận hành | [Sổ tay xử lý sự cố](RUNBOOK.md) và [sao lưu, khôi phục](../deploy/backup/README.md) | Mỗi cảnh báo có bước xác nhận, xử lý và kiểm tra lại |
| Chuẩn bị cho doanh nghiệp lớn | [Checklist doanh nghiệp](ENTERPRISE.md) | Biết việc nào chặn mốc nào, và điều kiện để coi là xong |
| Đối chiếu kết quả đánh giá ngày 13/12/2026 | [Đánh giá hệ thống](audit/SYSTEM_ASSESSMENT.md), [danh sách công việc](audit/MASTER_CHECKLIST.md) và [kế hoạch kiểm thử tải](audit/QUERY_SCALABILITY.md) | Phân biệt các phát hiện tại thời điểm đánh giá với những thay đổi sau đó |
| Triển khai hoặc nâng cấp | [Triển khai](../README.md#production-deployment), [migration](../README.md#schema-migrations) và [phục hồi](../README.md#updates-and-recovery) | Kiểm tra dữ liệu sau khởi động lại và phục hồi |

## Ba phạm vi cấu hình

| Tệp | Thành phần sử dụng |
| --- | --- |
| [`backend/.env`](../backend/.env.example) | Ứng dụng Go, gồm kết nối PostgreSQL, ClickHouse và các biến xác thực |
| [`frontend/.env`](../frontend/.env.example) | Vite khi build và cấu hình proxy của console khi chạy container |
| `.env` ở thư mục gốc | [Stack ClickHouse và CH-UI cục bộ](../deploy/docker-compose.yaml) khi dùng lệnh trong README |

Hai liên kết đầu mở tệp mẫu trong kho mã nguồn. Nếu đã có ClickHouse riêng, bỏ qua stack cục bộ. Không đưa mật khẩu, token hoặc tệp `.env` thật vào Git hay báo cáo đo tải.

## Benchmark

Chạy các lệnh bên dưới trong bản sao đầy đủ của kho Git. Gói phát hành ngoại tuyến không chứa mã nguồn để chạy benchmark.

[Theo luồng ghi](#1-đọc-hệ-thống-theo-một-yêu-cầu) · [So sánh hai phiên bản](#so-sánh-hai-phiên-bản) · [pprof](#3-dùng-pprof-để-tìm-nơi-cấp-phát) · [Đo từng kho dữ liệu](#4-đo-từng-kho-dữ-liệu) · [Đo toàn hệ thống](#5-đo-toàn-hệ-thống-bằng-loadgen) · [Đánh giá tải](#đánh-giá-tải)

Chạy PowerShell từ thư mục gốc. Bài 1–3 chỉ cần Git và phiên bản Go trong [go.mod](../backend/go.mod). Bài 4–5 ghi dữ liệu thật và cần cơ sở dữ liệu thử riêng.

**Bắt đầu nhanh.** Ghi lại phiên bản và thay đổi chưa commit, chạy nhóm kiểm thử liên quan rồi đo hai trường hợp trong [mã benchmark](../backend/internal/ingest/pipeline/pipeline_test.go). Dùng kết quả trên máy của bạn cho bài 2.

```powershell
go version
git rev-parse --short HEAD
git status --short
go -C backend test ./cmd/loadgen ./internal/ingest/pipeline ./internal/application/live ./internal/domain/analysis -count=1
go -C backend test ./internal/ingest/pipeline -run '^$' -bench '^BenchmarkSubmitBatch' -benchmem -benchtime=500ms -count=3
```

### 1. Đọc hệ thống theo một yêu cầu

Giả sử dịch vụ checkout gửi hai log, trong đó một log báo lỗi. Trước khi đọc code, hãy dự đoán điều gì xảy ra nếu PostgreSQL ngừng trả lời ngay sau khi ClickHouse ghi thành công.

```text
Ứng dụng → OTLP → chuẩn hóa → Submit → hàng đợi theo ngân sách
                                          ↓
                                  điều phối theo project và environment
                                          ↓
                              ClickHouse lưu log và span
                                          ↓
                         PostgreSQL nếu có lỗi đủ điều kiện
                                          ↓
                 callback Live Tail → xác nhận từng event → trả OTLP
```

| Đọc theo thứ tự | Câu hỏi cần trả lời | Thử nghiệm hoặc đánh đổi |
|---|---|---|
| [export.go](../backend/internal/ingest/otlp/export.go) → [submit.go](../backend/internal/ingest/pipeline/submit.go) | Một request có thể bị từ chối một phần ở đâu? | Phân biệt lỗi nội dung và lỗi tạm thời. Đếm cả partial success trong phản hồi HTTP thành công. |
| [worker.go](../backend/internal/ingest/pipeline/worker.go) | Project đang chờ ghi có chặn lô tiếp theo không? | Theo dõi `dispatch`, `persistScope` và `settle`. Chạy [test cô lập giữa các lô](../backend/internal/ingest/pipeline/isolation_test.go) để kiểm tra giới hạn đồng thời và cách trả lại quota. |
| [event_writer.go](../backend/cmd/tracepilot/event_writer.go) → [Persist](../backend/internal/application/logs/persist.go) | Khi nào mới có thể ACK thành công? | Log và span có thể ghi song song. Khi có lỗi đủ điều kiện, chờ giao dịch PostgreSQL. Hai kho không có giao dịch chung. |
| [Fingerprint](../backend/internal/domain/incident/fingerprint.go) → [RecordFailures](../backend/internal/storage/postgres/signals/events.go) | Cùng lỗi có đồng nghĩa cùng event? | Hai ID khác nhau có thể thuộc một incident. Gửi lại cùng ID cần kiểm tra chống trùng riêng. |
| [Hub](../backend/internal/application/live/hub.go) → [useLiveLogs](../frontend/src/features/logs/use-live-logs.ts) | Vì sao trình duyệt có thể bỏ lỡ một dòng? | Client chậm có thể nhận gap. Hub vẫn phải chuyển đổi và duyệt subscriber trước ACK. Đo lúc có và không có người xem. |
| [ListLogs](../backend/internal/storage/clickhouse/logs/logs.go) → [Log explorer](../frontend/src/features/logs/page.tsx) | Trang ngắn có đồng nghĩa hết log? | Đọc khóa trước, nội dung sau. Ngân sách byte có thể kết thúc trang sớm. Thử nhiều log dài trùng timestamp và kiểm tra cursor. |

**Lời giải tình huống checkout.** Khi PostgreSQL lỗi, nhánh ghi incident chưa hoàn tất và worker có thể thử lại toàn phạm vi. Vì vậy ClickHouse có thể nhận lại dữ liệu đã ghi. Thử phát lại cùng hai ID trên stack thử, kiểm tra số dòng vật lý, số ID đọc được, occurrence và công việc webhook. Chỉ kiểm tra HTTP 200 sẽ bỏ qua các sai lệch này.

Đọc tiếp [sơ đồ luồng](FLOW.md), [cấu trúc ứng dụng](FLOW.md#application-structure) và [quy tắc phụ thuộc](../backend/internal/architecture/dependencies_test.go). Metrics đi qua [worker riêng](../backend/internal/ingest/pipeline/metrics_worker.go). Tránh áp dụng kết luận về retry của log và span cho metric point.

### 2. Đo chi phí của một lần Submit

Benchmark là phép đo có đầu vào, đơn vị và điều kiện cố định để so sánh hai cách triển khai. Trước khi chạy hãy viết một giả thuyết có thể bị bác bỏ. Ví dụ, bỏ bước nhóm khi toàn lô cùng dự án và môi trường sẽ giảm ít nhất 20% B/op mà vẫn bảo toàn cách ly giữa các môi trường.

#### Đọc kết quả

| Cột | Ý nghĩa |
| --- | --- |
| `BenchmarkSubmitBatch` | Một lần `Submit` với 256 event cùng project và environment. Hàm ghi giả lập trả về thành công. |
| `BenchmarkSubmitBatchMixed` | Cùng số event, hai environment xen kẽ. So sánh với trường hợp trên để đo chi phí tách lô. |
| Hậu tố như `-8` | Giá trị GOMAXPROCS. Bài đo đặt riêng 4 worker, hàng đợi 4.096, ngân sách 64 MiB, batch tối đa 256 và thời gian gom lô 1 ms. |
| Số vòng lặp | Go tự điều chỉnh số lần thực hiện để đạt thời lượng mẫu. |
| `ns/op` | Tổng thời gian chia số lần thực hiện. Vì có `RunParallel`, cần đo riêng p95 và p99 từng request. |
| `B/op` | Số byte cấp phát trung bình mỗi lần Submit. Chia 256 để ước tính chi phí trên một event. |
| `allocs/op` | Số lần cấp phát heap trung bình mỗi lần Submit. Đọc cùng `B/op` để biết chi phí từng lần cấp phát. |

Lệnh đầu bài dùng `-run '^$'` để bỏ qua test thường và `-bench '^BenchmarkSubmitBatch'` để chọn cả hai biến thể. Thêm `$` cuối tên để chỉ đo một biến thể. Bài này bỏ qua OTLP, database và SSE.

#### So sánh hai phiên bản

Chạy đoạn sau trước khi sửa code. Thư mục tạm chứa dữ liệu thô và thông tin phiên bản của mỗi lần đo.

```powershell
$lab = (New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("tp-bench-" + [guid]::NewGuid()))).FullName
function Measure-TracePilotPipeline([string]$Name) {
    $file = Join-Path $lab "$Name.txt"
    if (Test-Path $file) { throw "Choose a new sample name" }
    git rev-parse HEAD | Set-Content "$lab/$Name-revision.txt"
    git status --short | Add-Content "$lab/$Name-revision.txt"
    go version | Add-Content "$lab/$Name-revision.txt"
    go -C backend test ./internal/ingest/pipeline -run '^$' -bench '^BenchmarkSubmitBatch' -benchmem -benchtime=500ms -count=7 | Tee-Object -FilePath $file
    if ($LASTEXITCODE -ne 0) { throw "Benchmark failed" }
}
Measure-TracePilotPipeline before
```

Giữ nguyên terminal. Chỉ sửa một yếu tố, lưu bản diff hoặc commit cục bộ để truy lại. Giữ nguyên Go, CPU, nguồn điện, cấu hình và dữ liệu. Tránh chạy test khác song song. Sau khi sửa, chạy tiếp.

```powershell
go -C backend test ./internal/ingest/pipeline -count=1
if ($LASTEXITCODE -ne 0) { throw "Pipeline tests failed" }
Measure-TracePilotPipeline after
./scripts/compare-pipeline.ps1 -Before "$lab/before.txt" -After "$lab/after.txt" | Format-Table -AutoSize
```

Nếu chênh lệch nhỏ hoặc các lần chạy dao động, tăng thời gian mỗi mẫu và đo xen kẽ hai phiên bản. Xem cả dữ liệu thô. Script kiểm tra PASS và số mẫu khớp theo tên, không tự xác minh hai máy hay tính ý nghĩa thống kê.

[Script so sánh](../scripts/compare-pipeline.ps1) lấy trung vị từng cột của từng benchmark. `ReductionPct` bằng `(trước − sau) / trước × 100`. Giá trị âm cho biết chi phí tăng. Để ước lượng độ nhiễu, thử chạy hai lượt trên cùng một phiên bản trước khi kết luận.

### 3. Dùng pprof để tìm nơi cấp phát

Chạy riêng để tránh trộn chi phí thu thập profile vào bảng so sánh.

```powershell
$out = (New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("tp-lab-" + [guid]::NewGuid()))).FullName
go -C backend test ./internal/ingest/pipeline -run '^$' -bench '^BenchmarkSubmitBatch$' -benchtime=3s -benchmem -o "$out/pipeline.test.exe" -memprofile "$out/heap.out" -cpuprofile "$out/cpu.out"
if ($LASTEXITCODE -ne 0) { throw "Profile failed" }
go tool pprof -top -nodecount=5 -alloc_space "$out/pipeline.test.exe" "$out/heap.out"
go tool pprof -top -nodecount=5 "$out/pipeline.test.exe" "$out/cpu.out"
```

- `flat` là chi phí trực tiếp của hàm. `cum` tính cả hàm con, cộng nhiều giá trị cum dễ đếm trùng.
- `alloc_space` đo tổng lượng cấp phát ước tính trong profile. `-inuse_space` cho biết phần heap còn được giữ ở thời điểm lấy mẫu. RSS là bộ nhớ tiến trình đang nằm trong RAM, cần đo riêng bằng hệ điều hành.
- CPU profile giúp chọn hàm để đọc tiếp. Nếu thấy nhiều hàm runtime, xem call stack và thử block/mutex profile trước khi kết luận do khóa. Thời gian chờ I/O cần thêm số đo từ ứng dụng và DB.

**Bài tập.** Tìm slice `part` trong admit và slice `events` trong persistScope. Vẽ ai đọc dữ liệu cuối cùng trước khi đề xuất tái sử dụng bộ nhớ. Chạy test trường hợp hủy context, retry, chia đôi lô lỗi và nhiều môi trường. Dùng thêm `go -C backend test -race ./internal/ingest/pipeline` trên máy hỗ trợ CGO và có trình biên dịch C phù hợp. Không dùng thời gian chạy với race detector để so tốc độ.

### 4. Đo từng kho dữ liệu

Các lệnh dưới đây dành cho DB **dùng riêng cho thử nghiệm**. Fixture có thể tạo và xóa dữ liệu hoặc database. Mở terminal riêng, kiểm tra đích kết nối trước khi bật cờ và đóng terminal sau khi đo. Không đưa mật khẩu vào báo cáo.

**ClickHouse.** [Fixture](../backend/internal/storage/clickhouse/integration/chtest/database.go) kết nối cổng native với user default. Ví dụ này giả định instance thử ở máy cục bộ. Thay địa chỉ theo stack thử.

```powershell
$env:TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST = "1"
$env:TRACEPILOT_CLICKHOUSE_TEST_ADDRESS = "127.0.0.1:9000"
go -C backend test ./internal/storage/clickhouse/logs -v -run '^$' -bench '^Benchmark(StoreLogs|ListLogs)$' -benchmem -benchtime=3x -count=3
```

[BenchmarkInsert](../backend/internal/storage/clickhouse/integration/chtest/benchmarks.go) tạo và ghi 1.000 dòng mỗi op, có tính chi phí tạo dữ liệu. `3x` là ba vòng đo mỗi mẫu. Xem `rows/s` ở bài ghi. Xem thời gian mỗi truy vấn ở bài đọc. Để giải thích vì sao chậm, đối chiếu số hàng, byte đọc, bộ nhớ và thời gian trong query log của ClickHouse nếu đã bật.

[BenchmarkListLogs](../backend/internal/storage/clickhouse/logs/benchmark_integration_test.go) nạp trước 20 lô × 1.000 dòng và đặt limit 200. Hãy ghi rõ quy mô này khi trình bày kết quả đọc. Một bảng có hàng chục triệu log cần phép đo riêng.

**PostgreSQL.** Dùng database thử đã migrate theo [hướng dẫn thiết lập](../README.md#quick-start). Đặt biến môi trường `TRACEPILOT_DATABASE_URL` của tiến trình PowerShell tới DB thử. Bài này không tự chọn DB từ file .env. [Fixture đo incident](../backend/internal/storage/postgres/signals/benchmark_integration_test.go) dùng project ID cố định và dọn phạm vi đó sau khi chạy. Tránh chạy hai bản đồng thời trên cùng DB.

```powershell
if (!$env:TRACEPILOT_DATABASE_URL) { throw "Set the disposable PostgreSQL URL first" }
$env:TRACEPILOT_INTEGRATION_TEST = "1"
go -C backend test ./internal/storage/postgres/signals -v -run '^$' -bench '^BenchmarkRecordFailuresIntegration$' -benchmem -benchtime=3x -count=3
```

Mỗi op tạo và ghi 256 span lỗi. `records/s` phản ánh đường ghi occurrence khi 100% span lỗi. Hệ thống thật có tỷ lệ lỗi và phân bố fingerprint khác. Kiểm tra log có dòng benchmark với số vòng thực sự. Có thể thấy PASS kèm SKIP khi quên cờ.

### 5. Đo toàn hệ thống bằng loadgen

**Mục tiêu.** Tìm tốc độ giữ được khi vừa nhận dữ liệu vừa phục vụ người đọc. Dùng stack thử đã migrate, backend sẵn sàng và tài khoản được tạo project. Đặt `TRACEPILOT_LOAD_EMAIL`, `TRACEPILOT_LOAD_PASSWORD` và `TRACEPILOT_HTTP_METRICS_TOKEN` nếu cần. Công cụ tạo project, môi trường và token mới mỗi lần chạy. Dữ liệu được ghi thật. Không dùng tài khoản production.

```powershell
go -C backend run ./cmd/loadgen -api-url http://127.0.0.1:8080 -ingest-url http://127.0.0.1:4318 -projects 3 -spans-per-second 500 -logs-per-second 500 -metric-points-per-second 100 -spans-per-request 50 -logs-per-request 50 -metric-points-per-request 10 -reads-per-second 5 -error-fraction 0.02 -read-window 24h -warmup 30s -duration 5m
```

#### Tính tải trước khi bấm chạy

- Mỗi giây có 500 span, 500 log và 100 điểm metric. Tổng là 1.100 bản ghi. Mỗi tín hiệu phát khoảng 10 request/s vì `500/50 = 10` và `100/10 = 10`. Cộng 5 lượt đọc được khoảng **35 request/s**. [Bộ lập lịch](../backend/cmd/loadgen/main.go) chia tổng tải cho ba project.
- Trong 300 giây đo, mục tiêu xấp xỉ 330.000 bản ghi, 9.000 request ghi và 1.500 lượt đọc. Warmup 30 giây tạo thêm dữ liệu. Lịch theo từng project và thời điểm biên có thể làm lệch vài request.
- `-error-fraction 0.02` tạo lỗi nghiệp vụ trong span và log. Một span mô tả HTTP 500 vẫn có thể được TracePilot nhận thành công.
- `-read-window 24h` đặt khoảng truy vấn. Nó không tạo lịch sử. Thêm `-prefill 5m -history 24h` chỉ rải khoảng 330.000 bản ghi trên 24 giờ. Tải 1× liên tục cả ngày tương ứng 95.040.000 bản ghi trước retention.

#### Đọc báo cáo

| Trường | Cách hiểu và lỗi dễ mắc |
|---|---|
| requests, failed, failures-by-status | Số request đã phát, lỗi HTTP hoặc lỗi truyền/đọc. Mã 0 là không nhận phản hồi. Với 3 lỗi trong 1.500 lượt đọc, thành công 99,8%, dưới mục tiêu 99,9%. |
| accepted-records, partially-rejected | [Báo cáo](../backend/cmd/loadgen/report.go) lấy bản ghi trong request thành công trừ số bị từ chối một phần rồi chia số giây. Ví dụ 100 lô × 50, lỗi 2 lô, từ chối thêm 10 bản ghi trong 10 giây thì `(98 × 50 − 10) / 10 = 489` bản ghi/s. Đây là góc nhìn client. Cần đối soát kho sau khi xả hàng đợi. |
| client-skipped-starts | Phát theo lịch độc lập với phản hồi. Khi hết suất đang chờ, client bỏ lượt. Bộ đếm hiện gộp cả warmup. Nếu khác 0, kiểm tra máy phát, giới hạn in-flight và độ trễ server trước khi kết luận đạt tải. |
| p50, p95, p99, max | [Thời gian client](../backend/cmd/loadgen/workload.go) từ trước khi gửi HTTP đến khi đọc phản hồi, gồm cả mẫu lỗi. Sắp tăng dần rồi lấy hạng `ceil(p × N / 100)`, đếm từ 1. Với 1.500 mẫu, p95 là mẫu 1.425, p99 là mẫu 1.485. Có thể p95 thấp vì nhiều lỗi bị trả ngay. |
| reads và read theo endpoint | p99 hiện có ở nhóm chung. Từng endpoint chỉ có p50 và p95. Không lấy trung bình các p95 hoặc dùng p99 chung thay cho p99 từng API. Độ trễ này chưa gồm render React. |
| server peak, server change | Công cụ lấy mẫu /metrics theo nhịp 500 ms. Peak là đỉnh quan sát được, có thể bỏ qua đỉnh ngắn. Change là cuối trừ đầu, dễ sai nếu restart. Thiếu dòng có thể do token, endpoint hoặc chỉ số không đổi. |

#### Tìm giới hạn và quyết định tối ưu

Chạy thử ngắn, sau đó thực hiện [ma trận A–E](#đánh-giá-tải). Đo riêng ghi, riêng đọc và hỗn hợp. Tăng từng nấc, giữ kích thước lô và cấu hình cố định. Ví dụ tăng từ 500 lên 1.000 span/s bằng cách tăng tốc độ, giữ 50 span/request. Nếu đổi luôn thành 100 span/request thì chi phí trên mỗi request cũng đổi.

| Hiện tượng | Dữ liệu cần xem trước | Thay đổi thử nghiệm |
|---|---|---|
| Tăng worker nhưng ACK chậm | Pool wait, lock PostgreSQL, số kết nối ClickHouse, số lần retry | Thử giảm worker một nấc, giữ nguyên tải và pool. |
| API trace chậm khi xem nhiều ngày | Byte đọc khi có và không lọc duration, p95 từng API | Đo truy vấn rút gọn trước khi thêm bảng tổng hợp. |
| Project nhỏ cũng chậm khi project lớn gửi dồn | Thời gian giữ quota và thời gian chờ lượt ghi theo project | Thử tải lệch 90/5/5 bằng ba tiến trình riêng. Báo cáo từng tiến trình. |
| UI chậm dù API nhanh | Trong DevTools, so thời gian Network với lúc bảng hiện trên Performance, đếm số hàng DOM | Giữ nguyên payload, so thao tác mở trace 5.000 span. Test Playwright kiểm tra hành vi, chưa thay cho đo thời gian render. |

### 6. Từ kết quả đo đến thay đổi code

Chỉ thay đổi một yếu tố trong mỗi lần so sánh. Chạy [kiểm tra phát triển](../README.md#development-checks) và [các kiểm thử theo phạm vi thay đổi](ROADMAP.md#checks-for-each-change). Nếu phần cấp phát giảm nhưng độ trễ tăng, đo lại với cùng dữ liệu và cùng mức tải trước khi quyết định.

**Mẫu ghi kết quả cho pull request**

```text
Câu hỏi và tiêu chí đạt
Revision trước / sau, diff chưa commit, Go, OS, CPU, RAM, giới hạn container
Phiên bản DB, số replica, worker, pool, kích thước lô và lịch sử đã seed
Lệnh tái hiện đã bỏ thông tin xác thực, số lượt, warmup, thời gian đo
Dữ liệu thô trước / sau, trung vị, độ dao động, p95/p99 theo đúng phạm vi
Số gửi, nhận, từ chối, bỏ lượt, ID thiếu/trùng, thời gian xả hàng đợi
Đánh đổi, kết quả kiểm thử, giới hạn chưa đo, quyết định giữ hoặc hoàn tác
```

## Đánh giá tải

Dùng cho [mốc M0](ROADMAP.md#technical-qualification-roadmap). Các ngưỡng dưới đây là mục tiêu thử nghiệm. Ghi cấu hình, thời gian chạy và kết quả thực đo của từng phiên bản vào [báo cáo phát hành](ROADMAP.md#release-evidence).

### Rủi ro cần kiểm chứng

| Ưu tiên | Quan sát | Thử nghiệm và quyết định |
| --- | --- | --- |
| P0 · ACK và retry | [Persist](../backend/internal/application/logs/persist.go) ghi log và span song song rồi ghi incident nếu có lỗi đủ điều kiện. [Worker](../backend/internal/ingest/pipeline/worker.go) có thể gọi lại cả scope tới 3 lần. | Cố ý làm PostgreSQL lỗi sau khi ClickHouse ghi thành công. Gửi lại cùng ID, đối chiếu bản ghi vật lý, kết quả API, occurrence và outbox. Nếu trùng, sửa tính idempotent trước khi tăng worker. Giữ ACK sau khi hoàn tất các bước ghi bắt buộc. |
| P0 · Công bằng giữa project | [Bộ điều phối](../backend/internal/ingest/pipeline/worker.go) luân phiên giữa các project. Với W worker, mỗi project chạy tối đa W nhóm và toàn tiến trình chạy tối đa 2W nhóm log/span. [Metrics](../backend/internal/ingest/pipeline/metrics_worker.go) ghi lần lượt từng phạm vi trong một lần gom lô. | Giữ một project chờ ghi, sau đó gửi lô khác từ project khỏe. Đo thời gian chờ ACK, thời gian giữ quota và số lượt chờ kết nối. Lặp lại khi nhiều project cùng gặp lỗi. |
| P1 · Cấp phát | [Bộ ghi theo phạm vi](../backend/cmd/tracepilot/scopes.go) dùng lại slice đầu vào nếu mọi phần tử cùng project và environment. Lô hỗn hợp cần tách nhóm. | Đo riêng lô nhỏ, lô hỗn hợp, lô có dữ liệu lỗi và request bị hủy. Theo dõi cả heap còn sống và RSS. |
| P1 · Live Tail | [app.go](../backend/cmd/tracepilot/app.go#L86) gắn callback chạy trước settle. [Hub](../backend/internal/application/live/hub.go#L93) tạo log record và duyệt danh sách subscriber mỗi lần broadcast, kể cả subscriber khác project. | Đo với 0/32/128 subscriber, thêm client chậm. Nếu CPU hoặc ACK tăng mạnh, thử bỏ bước chuyển đổi khi không có người nhận và lập chỉ mục theo project. Giữ lọc environment, gap và giới hạn bộ đệm. |
| P1 · Đọc dữ liệu dài ngày | [Traces](../backend/internal/storage/clickhouse/traces/traces.go#L41) cần tổng hợp mọi trace phù hợp khi lọc duration. [Overview](../frontend/src/features/overview/use-overview-data.ts) tải theo hai đợt. | So sánh có/không lọc duration ở 1h, 24h, 7 ngày. Đo rows/bytes đọc, bộ nhớ và thời gian hiển thị đủ Overview. Chỉ thử bảng tổng hợp nếu truy vấn vẫn vượt SLO. Kiểm tra span đến muộn, retention và phân trang. |
| P1 · Metrics | [loadgen](../backend/cmd/loadgen/workload.go) dùng gauge tổng hợp với tên cố định. Lưu lượng điểm/s chưa mô tả được số chuỗi khác nhau. | Giữ nguyên điểm/s, tăng số tổ hợp label lên 10 lần. Theo dõi bộ nhớ, thời gian detection, số part và merge. Nếu cần quota series, định nghĩa cửa sổ đếm, hành vi khi vượt hạn mức và khả năng phục hồi của project. |

### Tiêu chí đánh giá

Dùng ngưỡng dự kiến trong roadmap cho giai đoạn ổn định. Chốt thêm mục tiêu p99 ACK, độ trễ hiển thị, thời gian phục hồi và ngân sách máy với đội vận hành trước khi cam kết SLA.

- p95 riêng từng API danh sách trace và log ≤ 1 giây. p95 riêng topology và performance trong cửa sổ 24h ≤ 2 giây.
- Tối thiểu 99,9% request hợp lệ thành công cho mỗi nhóm tín hiệu và nhóm đọc. Tách thành công một phần, từ chối, timeout, retry và lượt client không phát được. Loại lần đo có skipped starts khỏi kết luận đạt tải mục tiêu.
- Sau khi hàng đợi xả hết, mọi ID được ACK phải đọc được trong phạm vi retention. Không có occurrence trùng do retry. Với partial success, đối soát số lượng và dùng lô có ID hợp lệ đã biết trước.
- Báo cáo riêng từng project khi tải lệch. Project phụ vẫn phải đạt ngưỡng ổn định. Khi quá tải, ghi nhận mức từ chối và thời gian xả sau khi giảm tải. Dừng tăng tải nếu backlog tăng liên tục, có mất dữ liệu hoặc tiến sát hạn mức RAM/đĩa của môi trường thử.

### Ma trận thử nghiệm

**Chuẩn bị** — Dùng stack thử riêng, tài khoản tạo được project và hai DB có thể khôi phục. Ghi SHA, phiên bản DB, giới hạn CPU/RAM/IOPS, số replica, pool, worker, batch, timeout, retention, kích thước payload p50/p95 và tỷ lệ lỗi. Giữ cố định các biến khác khi so sánh. Tách máy phát tải để kiểm tra giới hạn client.

Dùng [lệnh loadgen](#5-đo-toàn-hệ-thống-bằng-loadgen) làm mốc 1×. Giữ nguyên tỷ lệ tín hiệu khi thay đổi tổng tải. Kiểm tra số bản ghi theo giờ, project và environment trước mỗi lượt đo.

| Bước | Kịch bản đề xuất | Bằng chứng cần lưu |
| --- | --- | --- |
| A | Chạy riêng ghi, riêng đọc trên dữ liệu đã seed, rồi chạy hỗn hợp. Tăng 0,5× → 1× → 1,5× → 2×, mỗi nấc 10 phút. | Tốc độ thực gửi và lưu, p95/p99 từng endpoint, CPU, RSS, GC, queue, pool wait, lock, truy vấn ClickHouse đọc nhiều byte nhất. |
| B | Chọn mức cao nhất đạt A, chạy 2 lượt độc lập × 60 phút với cùng phân bố dữ liệu ban đầu và worker nền bật. | So sánh từng lượt, lưu mẫu mỗi 5 giây. Nếu trượt, giảm một nấc và thử lại. |
| C | Giữ tải nền, tăng lên 3× trong 2 phút rồi về mức nền 10 phút. Thử riêng phân bố 90/5/5, log lớn, tỷ lệ lỗi 10%, nhiều series và SSE. | Độ trễ project phụ, thời gian queue về mức nền, gap, retry và 429/503 theo nguyên nhân. |
| D | Ngắt từng DB, thử lỗi giữa hai lần ghi, retry từ exporter, SIGTERM khi còn backlog và khôi phục bản sao hai DB trên stack mới. | Đối soát ID, incident, outbox, audit, thời gian sẵn sàng và phần dữ liệu phải phục hồi. |
| E | So sánh 1 và 2 replica cùng tổng CPU/RAM sau load balancer. Dừng replica giữ lease, thu hồi token trên A và thử lại trên B. | Độ trễ thu hồi quyền, Live Tail xuyên replica, số lượt detection và webhook, pool tổng, p99 và chi phí trên một triệu bản ghi. |

**Khoảng trống công cụ** — [report.go](../backend/cmd/loadgen/report.go) có p99 theo nhóm, từng endpoint mới có p50/p95. [main.go](../backend/cmd/loadgen/main.go) chia đều tải, dùng project mới và gộp skipped starts cả warmup vào bộ đếm. Bổ sung p99, thống kê theo project và pha, trọng số, dùng lại fixture, đầu ra JSON và probe đo từ ACK tới lần đọc thấy đầu tiên. Khi chờ tính năng trọng số, có thể chạy ba tiến trình với tốc độ riêng cho ba project. Dùng fixture riêng cho lỗi ghi, gRPC và SSE. Đo số bản ghi lưu thực tế bằng truy vấn độc lập.

**Đầu ra cuối M0** — Công bố mức tải ổn định cao nhất vượt cả hai lượt B cùng cấu hình, dung lượng lịch sử, phân bố project, giới hạn tải đột biến, thời gian phục hồi, kết quả đối soát và chi phí. Ghi riêng các trường hợp chưa đạt. Nếu chưa chạm ngưỡng lỗi, chỉ công bố mức đã thử thành công.

## Cập nhật tài liệu

- Khi thay đổi cấu hình, cập nhật tệp mẫu và [tài liệu cấu hình](FLOW.md#configuration). Khi thay đổi hành vi, cập nhật [luồng ứng dụng](FLOW.md).
- Lưu kết quả đo theo từng lần chạy ở ngoài thư mục mã nguồn. Đính kèm dữ liệu đã loại bỏ thông tin nhạy cảm vào báo cáo phát hành.
- Sau khi đổi tên hoặc di chuyển mã nguồn, chạy các lệnh sau từ thư mục gốc với Go và các gói frontend đã cài. Mở `docs/diagrams.html` bằng trình duyệt để xem sơ đồ.

```powershell
node scripts/update-source-map.cjs
node scripts/update-source-map.cjs --check
```
