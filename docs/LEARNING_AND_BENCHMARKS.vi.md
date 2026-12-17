# Học và phát triển TracePilot qua thực hành đo hiệu năng

Tài liệu ngày 17/12/2026. Chạy các lệnh PowerShell từ thư mục gốc TracePilot. Bài 1–3 chỉ cần Git và phiên bản Go trong [go.mod](../backend/go.mod). Các bài kết nối cơ sở dữ liệu cần môi trường thử riêng.

**Bắt đầu trong 10 phút.** Mở [mã benchmark](../backend/internal/ingest/pipeline/pipeline_test.go#L202), chạy lệnh dưới đây rồi thử giải thích từng cột ở bài 2. Nếu chỉ muốn kiểm tra số liệu đã công bố, dùng lệnh so sánh ở bài 2, không cần biên dịch.

```powershell
go version
git rev-parse --short HEAD
git status --short
go -C backend test ./cmd/loadgen ./internal/ingest/pipeline ./internal/application/live ./internal/domain/analysis -count=1
go -C backend test ./internal/ingest/pipeline -run '^$' -bench '^BenchmarkSubmitBatch' -benchmem -benchtime=500ms -count=3
```

## 1. Đọc hệ thống theo một yêu cầu

Giả sử dịch vụ checkout gửi hai log, trong đó một log báo lỗi. Trước khi đọc code, hãy dự đoán điều gì xảy ra nếu PostgreSQL ngừng trả lời ngay sau khi ClickHouse ghi thành công.

```text
Ứng dụng → OTLP → chuẩn hóa → Submit → hàng đợi theo ngân sách
                                          ↓
                                  worker gom và tách lô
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
| [worker.go](../backend/internal/ingest/pipeline/worker.go) | Vì sao có thể dùng lại bộ đệm? | Mỗi worker sở hữu bộ đệm riêng. Chờ tất cả nhánh ghi xong rồi mới clear. Thử đưa environment khác vào phần tử cuối bằng [test cách ly](../backend/internal/ingest/pipeline/isolation_test.go). |
| [event_writer.go](../backend/cmd/tracepilot/event_writer.go) → [Persist](../backend/internal/application/logs/persist.go) | Khi nào mới có thể ACK thành công? | Log và span có thể ghi song song. Khi có lỗi đủ điều kiện, chờ giao dịch PostgreSQL. Hai kho không có giao dịch chung. |
| [Fingerprint](../backend/internal/domain/incident/fingerprint.go) → [RecordFailures](../backend/internal/storage/postgres/signals/events.go) | Cùng lỗi có đồng nghĩa cùng event? | Hai ID khác nhau có thể thuộc một incident. Gửi lại cùng ID cần kiểm tra chống trùng riêng. |
| [Hub](../backend/internal/application/live/hub.go) → [useLiveLogs](../frontend/src/features/logs/use-live-logs.ts) | Vì sao trình duyệt có thể bỏ lỡ một dòng? | Client chậm có thể nhận gap. Hub vẫn phải chuyển đổi và duyệt subscriber trước ACK. Đo lúc có và không có người xem. |
| [ListLogs](../backend/internal/storage/clickhouse/logs/logs.go) → [Log explorer](../frontend/src/features/logs/page.tsx) | Trang ngắn có đồng nghĩa hết log? | Đọc khóa trước, nội dung sau. Ngân sách byte có thể kết thúc trang sớm. Thử nhiều log dài trùng timestamp và kiểm tra cursor. |

**Lời giải tình huống checkout.** Khi PostgreSQL lỗi, nhánh ghi incident chưa hoàn tất và worker có thể thử lại toàn phạm vi. Vì vậy ClickHouse có thể nhận lại dữ liệu đã ghi. Thử phát lại cùng hai ID trên stack thử, kiểm tra số dòng vật lý, số ID đọc được, occurrence và công việc webhook. Chỉ kiểm tra HTTP 200 sẽ bỏ qua các sai lệch này.

Đọc tiếp [sơ đồ luồng](FLOW.md), [cấu trúc ứng dụng](DETAILS.md) và [quy tắc phụ thuộc](../backend/internal/architecture/dependencies_test.go). Metrics đi qua [worker riêng](../backend/internal/ingest/pipeline/metrics_worker.go). Tránh áp dụng kết luận về retry của log và span cho metric point.

## 2. Đo chi phí của một lần Submit

Benchmark là phép đo có đầu vào, đơn vị và điều kiện cố định để so sánh hai cách triển khai. Trước khi chạy hãy viết một giả thuyết có thể bị bác bỏ. Ví dụ, bỏ bước nhóm khi toàn lô cùng dự án và môi trường sẽ giảm ít nhất 20% B/op mà vẫn bảo toàn cách ly giữa các môi trường.

### Đọc một dòng thật

```text
BenchmarkSubmitBatch-8   1354   415156 ns/op   871978 B/op   52 allocs/op
```

| Giá trị | Cách hiểu |
|---|---|
| BenchmarkSubmitBatch | Một op là một lần Submit 256 event đã tạo sẵn. Hàm lưu giả lập trả nil. Không chạy OTLP, database hoặc SSE. |
| -8 | GOMAXPROCS của phép đo là 8. Pipeline trong test cấu hình 4 worker, hàng đợi 4.096, ngân sách 64 MiB, batch tối đa 256, flush 1 ms. |
| 1354 | Tổng số lượt lặp được tính giờ trong mẫu này. Go tự hiệu chỉnh số lượt theo benchtime. Đây không phải số request mỗi giây. |
| 415156 ns/op | Tổng thời gian thực chia tổng số op. RunParallel chia công việc cho nhiều goroutine, nên không dùng số này làm độ trễ từng request hoặc p95. |
| 871978 B/op | Số byte cấp phát trung bình mỗi Submit. Chia 256 được khoảng 3.406 byte/event trong mẫu này. Bộ nhớ được cấp phát rồi thu hồi vẫn được tính. |
| 52 allocs/op | Số lần cấp phát heap trung bình mỗi Submit. Ít lần cấp phát vẫn có thể tốn nhiều byte nếu từng vùng nhớ lớn. |

Trong lệnh đầu bài, `-run '^$'` bỏ qua test thường, `-bench '^BenchmarkSubmitBatch'` chọn cả hai biến thể, `-benchmem` bật thống kê bộ nhớ, `-benchtime=500ms` đặt thời gian mục tiêu cho mỗi mẫu và `-count=3` lặp ba lần. Thêm `$` cuối tên benchmark để chỉ chạy trường hợp cùng phạm vi.

### Tự tính kết quả trước và sau

Hai tệp [trước](benchmarks/pipeline-before.txt) và [sau](benchmarks/pipeline-after.txt) lưu kết quả ngày 16/12/2026 trên Windows amd64, Go 1.26.4, i7-10510U. Bản nền là `2ae6583` có thêm cùng bài đo Mixed. Bản sau đã thay worker trong thư mục làm việc. Chỉ checkout commit nền sẽ thiếu benchmark Mixed.

```powershell
./scripts/compare-pipeline.ps1 -Before docs/benchmarks/pipeline-before.txt -After docs/benchmarks/pipeline-after.txt | Format-Table -AutoSize
```

[Script](../scripts/compare-pipeline.ps1) tính trung vị riêng cho từng cột và từng tên benchmark. Sắp xếp bảy mẫu từ nhỏ đến lớn rồi lấy mẫu thứ tư. Các trung vị có thể đến từ các dòng khác nhau.

| Trường hợp | ns/op trước → sau | B/op trước → sau | allocs/op trước → sau | Giảm B/op |
|---|---:|---:|---:|---:|
| Một phạm vi | 451.917 → 257.401 | 871.978 → 327.278 | 52 → 38 | 62,47% |
| Hai môi trường xen kẽ | 537.687 → 390.999 | 888.728 → 690.700 | 72 → 70 | 22,28% |

**Công thức** `(trước − sau) / trước × 100`. Ví dụ `(871978 − 327278) / 871978 × 100 ≈ 62,47%`. Tiết kiệm 544.700 byte mỗi Submit, khoảng 2.128 byte mỗi event. Khi đảo chiều phép so sánh phải đổi cả mẫu số.

Bản mới dùng lại bộ đệm worker và bỏ map, channel khi lô đồng nhất. Lô hỗn hợp vẫn phải chia nhóm. Thử nghiệm thay đổi hai yếu tố cùng lúc, nên chưa biết mỗi yếu tố đóng góp bao nhiêu. Muốn tách tác động, đo thêm bản chỉ dùng lại bộ đệm và bản chỉ bỏ nhóm. Số đo thời gian nhạy với tải nền. Bảy mẫu mô tả lần chạy này, chưa đủ để cam kết mức tăng tốc production.

### Tự đo thay đổi tiếp theo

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

**Bài đối chứng A/A.** Chạy lại cả hai lượt với cùng một phiên bản, không sửa code. Trong lần kiểm tra hướng dẫn ngày 17/12/2026, trung vị cùng phạm vi thay đổi từ 544.604 lên 615.299 ns/op (+12,98%) trong khi B/op chỉ đổi từ 328.327 lên 328.428 (+0,03%). Cột ReductionPct mang dấu âm khi chi phí tăng. Chênh lệch thời gian của một cặp đo có thể xuất hiện ngay cả khi code giữ nguyên. Con số 12,98% chỉ mô tả cặp đo này, không phải ngưỡng nhiễu chung.

## 3. Dùng pprof để tìm nơi cấp phát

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

Lần thực hành 17/12/2026 trên bản tối ưu, một phạm vi, ghi nhận `admit` 48,43% và `persistScope` 48,10% của alloc_space trực tiếp. Profile cũ ghi nhận `persist` 40,18%. Mẫu số đã thay đổi. Tỷ trọng lớn hơn chưa chứng minh từng hàm đã cấp phát nhiều hơn.

**Bài tập.** Tìm slice `part` trong admit và slice `events` trong persistScope. Vẽ ai đọc dữ liệu cuối cùng trước khi đề xuất tái sử dụng bộ nhớ. Chạy test trường hợp hủy context, retry, chia đôi lô lỗi và nhiều môi trường. Dùng thêm `go -C backend test -race ./internal/ingest/pipeline` trên máy hỗ trợ CGO và có trình biên dịch C phù hợp. Không dùng thời gian chạy với race detector để so tốc độ.

## 4. Đo từng kho dữ liệu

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

## 5. Đo toàn hệ thống bằng loadgen

**Mục tiêu.** Tìm tốc độ giữ được khi vừa nhận dữ liệu vừa phục vụ người đọc. Dùng stack thử đã migrate, backend sẵn sàng và tài khoản được tạo project. Đặt `TRACEPILOT_LOAD_EMAIL`, `TRACEPILOT_LOAD_PASSWORD` và `TRACEPILOT_HTTP_METRICS_TOKEN` nếu cần. Công cụ tạo project, môi trường và token mới mỗi lần chạy. Dữ liệu được ghi thật. Không dùng tài khoản production.

```powershell
go -C backend run ./cmd/loadgen -api-url http://127.0.0.1:8080 -ingest-url http://127.0.0.1:4318 -projects 3 -spans-per-second 500 -logs-per-second 500 -metric-points-per-second 100 -spans-per-request 50 -logs-per-request 50 -metric-points-per-request 10 -reads-per-second 5 -error-fraction 0.02 -read-window 24h -warmup 30s -duration 5m
```

### Tính tải trước khi bấm chạy

- Mỗi giây có 500 span, 500 log và 100 điểm metric. Tổng là 1.100 bản ghi. Mỗi tín hiệu phát khoảng 10 request/s vì `500/50 = 10` và `100/10 = 10`. Cộng 5 lượt đọc được khoảng **35 request/s**. [Bộ lập lịch](../backend/cmd/loadgen/main.go) chia tổng tải cho ba project.
- Trong 300 giây đo, mục tiêu xấp xỉ 330.000 bản ghi, 9.000 request ghi và 1.500 lượt đọc. Warmup 30 giây tạo thêm dữ liệu. Lịch theo từng project và thời điểm biên có thể làm lệch vài request.
- `-error-fraction 0.02` tạo lỗi nghiệp vụ trong span và log. Một span mô tả HTTP 500 vẫn có thể được TracePilot nhận thành công.
- `-read-window 24h` đặt khoảng truy vấn. Nó không tạo lịch sử. Thêm `-prefill 5m -history 24h` chỉ rải khoảng 330.000 bản ghi trên 24 giờ. Tải 1× liên tục cả ngày tương ứng 95.040.000 bản ghi trước retention.

### Đọc báo cáo

| Trường | Cách hiểu và lỗi dễ mắc |
|---|---|
| requests, failed, failures-by-status | Số request đã phát, lỗi HTTP hoặc lỗi truyền/đọc. Mã 0 là không nhận phản hồi. Với 3 lỗi trong 1.500 lượt đọc, thành công 99,8%, dưới mục tiêu 99,9%. |
| accepted-records, partially-rejected | [Báo cáo](../backend/cmd/loadgen/report.go) lấy bản ghi trong request thành công trừ số bị từ chối một phần rồi chia số giây. Ví dụ 100 lô × 50, lỗi 2 lô, từ chối thêm 10 bản ghi trong 10 giây thì `(98 × 50 − 10) / 10 = 489` bản ghi/s. Đây là góc nhìn client. Cần đối soát kho sau khi xả hàng đợi. |
| client-skipped-starts | Phát theo lịch độc lập với phản hồi. Khi hết suất đang chờ, client bỏ lượt. Bộ đếm hiện gộp cả warmup. Nếu khác 0, kiểm tra máy phát, giới hạn in-flight và độ trễ server trước khi kết luận đạt tải. |
| p50, p95, p99, max | [Thời gian client](../backend/cmd/loadgen/workload.go) từ trước khi gửi HTTP đến khi đọc phản hồi, gồm cả mẫu lỗi. Sắp tăng dần rồi lấy hạng `ceil(p × N / 100)`, đếm từ 1. Với 1.500 mẫu, p95 là mẫu 1.425, p99 là mẫu 1.485. Có thể p95 thấp vì nhiều lỗi bị trả ngay. |
| reads và read theo endpoint | p99 hiện có ở nhóm chung. Từng endpoint chỉ có p50 và p95. Không lấy trung bình các p95 hoặc dùng p99 chung thay cho p99 từng API. Độ trễ này chưa gồm render React. |
| server peak, server change | Công cụ lấy mẫu /metrics theo nhịp 500 ms. Peak là đỉnh quan sát được, có thể bỏ qua đỉnh ngắn. Change là cuối trừ đầu, dễ sai nếu restart. Thiếu dòng có thể do token, endpoint hoặc chỉ số không đổi. |

### Tìm giới hạn và quyết định tối ưu

Chạy thử ngắn, sau đó thực hiện [ma trận A–E](CAPACITY_PLAN.vi.md). Đo riêng ghi, riêng đọc và hỗn hợp. Tăng từng nấc, giữ kích thước lô và cấu hình cố định. Ví dụ tăng từ 500 lên 1.000 span/s bằng cách tăng tốc độ, giữ 50 span/request. Nếu đổi luôn thành 100 span/request thì chi phí trên mỗi request cũng đổi.

Mức đề xuất cho pilot là p95 từng danh sách log/trace ≤ 1 giây, p95 topology/performance 24h ≤ 2 giây và ít nhất 99,9% request hợp lệ thành công khi tải ổn định. Đối soát ID sau ACK, so từng project, theo dõi queue và RAM. Lặp hai lần 60 phút với dữ liệu đã seed. Nếu mới thử 1× và đạt, báo cáo “đã kiểm chứng 1× trong điều kiện X”. Chưa xác định tải tối đa.

| Hiện tượng | Dữ liệu cần xem trước | Thay đổi thử nghiệm |
|---|---|---|
| Tăng worker nhưng ACK chậm | Pool wait, lock PostgreSQL, số kết nối ClickHouse, số lần retry | Thử giảm worker một nấc, giữ nguyên tải và pool. |
| API trace chậm khi xem nhiều ngày | Byte đọc khi có và không lọc duration, p95 từng API | Đo truy vấn rút gọn trước khi thêm bảng tổng hợp. |
| Project nhỏ cũng chậm khi project lớn gửi dồn | Thời gian giữ quota và thời gian worker chờ scope lỗi | Thử tải lệch 90/5/5 bằng ba tiến trình riêng. Báo cáo từng tiến trình. |
| UI chậm dù API nhanh | Trong DevTools, so thời gian Network với lúc bảng hiện trên Performance, đếm số hàng DOM | Giữ nguyên payload, so thao tác mở trace 5.000 span. Test Playwright kiểm tra hành vi, chưa thay cho đo thời gian render. |

## 6. Từ kết quả đo đến thay đổi code

**Bài thực hành phát triển.** Thêm p99 theo endpoint trong [reportEndpoints](../backend/cmd/loadgen/report.go). Viết test cho 100 lượt đọc có độ trễ 1–100 ms theo thứ tự đảo lộn, thêm một endpoint khác có độ trễ 2 giây. Mong đợi endpoint đầu có p95 = 95 ms, p99 = 99 ms và không bị ảnh hưởng bởi endpoint còn lại. Tái sử dụng hàm percentile, kiểm tra cả trường hợp một mẫu và nhóm rỗng. Đây là bài tập đề xuất.

```powershell
go -C backend test ./cmd/loadgen -count=1
go -C backend test ./...
go -C backend vet ./...
# Nếu đổi console, cài dependency theo README trước lần chạy đầu.
npm.cmd --prefix frontend run check
npm.cmd --prefix frontend run test
npm.cmd --prefix frontend run build
```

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

**Hướng tiếp theo.** Hoàn thiện số đo theo endpoint và kiểm chứng phục hồi sau lỗi ghi. Sau đó mới chọn tối ưu dựa trên profile tải thực, so một và hai replica với cùng tổng tài nguyên. Xem [roadmap](ROADMAP.md) để gắn bài đo với từng mốc phát triển.
