# Kết quả kiểm thử

Lượt mới nhất ở trên cùng. Mỗi lượt ghi bản code, cấu hình, kết quả, phần chưa chạy và giới hạn đã biết.

## 2026-12-11: mục 1.2 (máy local)

**Bản code:** `a0d947c` cộng các thay đổi chưa commit của mục 1.2, Go 1.26.12 và `golang.org/x/net` v0.64.0.

**Cấu hình:** như lượt 2026-12-08, Go 1.26.12.

| Kiểm tra | Kết quả |
| --- | --- |
| Format, giới hạn 300 dòng, vet, staticcheck | Sạch |
| govulncheck | Code không gọi tới lỗ hổng nào; trước đó Go 1.26.11 có 5 lỗ hổng thư viện chuẩn, `x/net` v0.62.0 có 1 |
| Go unit test | Qua |
| Integration ClickHouse (gói `traces` và `analytics`) | Qua |
| Integration PostgreSQL | 4 test timeout khi `DROP DATABASE` trên Docker Desktop Windows; không liên quan tới thay đổi, đã qua trên CI |
| Frontend: kiểm tra kiểu, unit test, build | 215/215 |
| Playwright (bản build, backend thật) | 41/41; một test hết giờ lúc đăng nhập khi máy tải nặng, chạy lại thì qua |

## 2026-12-11: CI

**Bản code:** `c4936f1` trên nhánh `feat/ingestion-topology-health`, gồm mục 0.1 và 1.1 trong [lộ trình](implementation-roadmap.md).

**Cấu hình:** GitHub Actions, PostgreSQL và ClickHouse 26.8 tạm. [Lượt chạy 48345747166](https://github.com/vanquan3008/flight-recorder/actions/runs/48345747166).

| Kiểm tra | Kết quả |
| --- | --- |
| Format, giới hạn 300 dòng, vet, staticcheck, sqlc, test kiến trúc | Sạch |
| Migration chạy hai lần, tạo tài khoản quản trị | Sạch |
| Go test kèm integration và race detector | Qua |
| Frontend: kiểm tra kiểu, unit test, build | Qua |
| Playwright (bản build, backend thật) | Qua |

Phần tải và ClickHouse ngừng không chạy lại; số đo ở lượt 2026-12-08 bên dưới.

## 2026-12-08

**Bản code:** `develop` tại `2ae6583`, cộng các thay đổi chưa commit của mục 0.1 trong [lộ trình](implementation-roadmap.md).

**Cấu hình:** Windows 11, 8 luồng CPU, Docker Desktop. Go 1.26.11, Node 24, PostgreSQL 17, ClickHouse 26.8. Database tạm, dữ liệu giả, cấu hình server mặc định trừ rate limit API.

| Kiểm tra | Kết quả |
| --- | --- |
| Format, giới hạn 300 dòng, vet, staticcheck, sqlc | Sạch |
| govulncheck, `npm audit` | Không có lỗ hổng |
| Go test kèm integration và race detector (Linux, `-p 3`) | 76/76 package, không có data race |
| Frontend: kiểm tra kiểu, build | Sạch |
| Frontend: unit test | 200/200 |
| Playwright (bản build, backend thật) | 41/41 |
| Tạo project, tạo token, ingest và đọc lại (`loadgen`) | Không request nào lỗi |

### Tải ổn định

45 giây, 2 project, mỗi giây 200 span, 200 log, 50 điểm metric và 5 lượt đọc.

| Loại | Request | Lỗi | p95 |
| --- | --- | --- | --- |
| Traces | 142 | 0 | 677 ms |
| Logs | 142 | 0 | 678 ms |
| Metrics | 36 | 0 | 92 ms |
| Đọc | 224 | 0 | 58 ms |

Lượt này ngắn và ít dữ liệu lưu, nên chưa nói lên sức chứa.

### ClickHouse ngừng 25 giây

Cùng tốc độ ingest, không có lượt đọc. Mỗi request mang 64 bản ghi; bảng tính cả giai đoạn khởi động.

| Tín hiệu | Thành công | Lỗi ghi | Hết slot | `ingested` | `retryable` (`storage`) |
| --- | --- | --- | --- | --- | --- |
| Traces | 118 | 2 | 68 | 7.552 | 128 |
| Logs | 119 | 2 | 67 | 7.616 | 128 |
| Metrics | 28 | 6 | 14 | 1.792 | 384 |

Số bản ghi bằng đúng số request nhân 64, khớp với [hợp đồng ingest](../FLOW.md#ingestion-contract).

### Giới hạn đã biết

- **Hết slot không nằm trong `retryable`.** Request bị trả 503 trước khi giải mã nên chưa biết có bao nhiêu bản ghi. Khi database ngừng, phần lớn lỗi thuộc loại này, vì vậy cảnh báo phải xem thêm `tracepilot_otlp_requests_total{outcome="overloaded"}`. `loadgen` chưa in số này.
- **Danh sách incident cũng lỗi khi ClickHouse ngừng.** Trong một lượt 75 giây có thêm lượt đọc, 10/33 lần đọc incident thất bại dù incident nằm ở PostgreSQL. Có thể do dùng chung giới hạn truy vấn với các API đọc ClickHouse; chưa xác minh.
- **Integration test có thể quá giờ ở mức song song mặc định trên Windows**, lúc xoá database tạm. Dùng `-p 3`.

### Chưa chạy

- CI trên bản đã commit.
- Build Docker image backend và console.
