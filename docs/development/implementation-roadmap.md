# Kế hoạch phát triển TracePilot

**Cập nhật 2026-12-13:** Checklist thực thi và trạng thái audit hiện tại nằm trong [Master Checklist — 27 hạng mục](../audit/MASTER_CHECKLIST.md#checklist-triển-khai), kèm [roadmap 6 phase](../audit/DEVELOPMENT_ROADMAP.md), [query/chịu tải](../audit/QUERY_SCALABILITY.md) và [sơ đồ hiện trạng/mục tiêu](../diagrams.html#audit-current). Phần dưới giữ lịch sử và milestone sản phẩm từ lượt trước; không dùng trạng thái đó thay cho qualification của baseline mới. Khi tạo issue, liên kết TP ID với BASE/ACCESS/ALERT/UX/AUTO/AI tương ứng.

Đối chiếu yêu cầu nền tảng giám sát (observability) với code trên `develop` tại `2ae6583`, ngày 2026-12-08. Phần hiện trạng dựa trên đọc code; các lỗi ở mục 2 chưa được tái hiện trên giao diện.

Mã trong ngoặc như `BASE-02`, `ALERT-01` là mục tương ứng trong [ROADMAP](../ROADMAP.md). Đánh dấu một mục ở đây thì đánh dấu luôn bên đó.

## 1. Hiện trạng

Số mục (§) theo yêu cầu gốc.

| § | Hạng mục | Tình trạng | Đã có | Còn thiếu | Làm ở |
| --- | --- | --- | --- | --- | --- |
| 4 | Distributed tracing | Gần đủ | OTLP HTTP/gRPC, tìm và lọc trace (cả theo attribute), tên operation gốc, waterfall 5.000 span có critical path, span link, log theo trace/span | Từ trace sang incident | 1.4 |
| 5 | Service map | Đủ | Tự dò service, database, queue, external; luồng bất đồng bộ; số request, lỗi, avg/p95 từng node; lọc theo tên và lỗi; dạng list và graph | – | 1.1 |
| 6 | Log | Một phần | Tìm trong nội dung log, lọc service/severity/trace/span, Live Tail | Lọc attribute và request ID, ngôn ngữ truy vấn, saved query, thống kê, log pattern | 1.3, 2.2 |
| 7 | Tương quan (correlation) | Một phần | Log ↔ trace, metric → trace (exemplar), incident → trace/log | Trace → incident/issue, request ID, deployment, trang chi tiết service | 1.4, 4.1 |
| 8 | Metrics | Một phần nhỏ | Nhận gauge, sum, histogram, exponential histogram, summary; lưu bucket | Truy vấn chỉ trả điểm thô: chưa có rate, percentile, gom theo thời gian, so sánh kỳ | 2.1 |
| 9 | Phát hiện bất thường | Một phần | So 5 phút với 30 phút trước; lỗi, độ trễ, lưu lượng, dependency, metric | Ngưỡng nằm cứng trong code; chưa có EWMA, z-score, mùa vụ, trang Anomaly | 2.3, 2.4 |
| 10 | Incident | Một phần | 4 trạng thái, tự mở lại, gộp theo fingerprint trong 1 giờ, issue có regression | Acknowledge, người phụ trách, priority, comment, gộp nhiều service, tự phục hồi | 3.1, 3.2 |
| 11 | Root cause | Một phần | Xếp hạng giả thuyết theo bằng chứng, không gán nhân quả bừa | Lan truyền lỗi, mức chắc chắn, giả thuyết thay thế, incident tương tự | 3.3 |
| 12 | SLO/SLA | **Chưa có** | – | Toàn bộ | 4.2 |
| 13 | Deployment | **Chưa có** | `service.version`, release đầu/cuối của issue | Toàn bộ | 4.1 |
| 14 | Trợ lý AI | **Chưa có** | `aidemo` chỉ là app mẫu gửi trace | Toàn bộ | 5 |
| 15 | Thông báo | Một phần | Webhook có ký, outbox, retry, lịch sử gửi | Slack, Teams, email, định tuyến, leo thang, gửi lại, tắt tiếng | 4.3 |
| 16 | Giao diện (15 màn hình) | 7 đủ, 3 một phần, 5 chưa | Xem bảng dưới | | Theo từng mục |
| 17 | Đa tenant, bảo mật | Phần lớn | Project, environment, token, audit, rate limit, cô lập theo project | Role chỉ có owner/user, đổi token có thời gian chồng, khôi phục tài khoản | 4.4 |
| 18 | Kiến trúc dữ liệu | Có | PostgreSQL + ClickHouse, rollup theo phút, retention theo project | Rollup cho service map, giới hạn series của metric | 0.2, 1.1 |
| 19 | Độ tin cậy | Phần lớn | Hàng đợi có giới hạn, backpressure, retry, drain, ingest không trùng | Diễn tập sự cố, chạy 2 replica | 0, 6 |
| 20 | Test, benchmark | Phần lớn | Unit, integration, Playwright, `loadgen` | Tải dài, dữ liệu lớn, alert storm | 0.2, 6 |

| Màn hình | Danh sách |
| --- | --- |
| Đủ | Overview, Service Map, Logs, Traces, Incidents, Incident Details, Project Settings |
| Một phần | Metrics, Service Details (mới là khung trong trang Services), Notification Settings (chỉ webhook) |
| Chưa có | Anomaly, SLO, Deployment, AI Investigation, Alert Management |

## 2. Lỗi và rủi ro đã thấy

| # | Vấn đề | Vị trí | Sửa ở |
| --- | --- | --- | --- |
| 1 | ~~Service A gọi B thì hiện thêm một node "external" trùng với B~~ (đã sửa) | [list_topology.sql](../../backend/internal/storage/clickhouse/analytics/sql/list_topology.sql) | 1.1 |
| 2 | ~~Service cuối chuỗi bị lỗi vẫn hiện xanh, vì chỉ tính lỗi của call đi ra~~ (đã sửa) | [service-graph.tsx](../../frontend/src/shared/charts/service-graph.tsx) | 1.1 |
| 3 | ~~Consumer bị vẽ thành đang gọi queue~~ (đã sửa) | [span_analysis.go](../../backend/internal/domain/telemetry/span_analysis.go) | 1.1 |
| 4 | ~~Service map bỏ sót HTTP 5xx có status `UNSET`, lệch với trang Performance~~ (đã sửa) | [list_topology.sql](../../backend/internal/storage/clickhouse/analytics/sql/list_topology.sql) | 1.1 |
| 5 | ~~Ô lọc service gửi truy vấn mỗi phím, mất ô nhập khi tải, phải khớp cả tên~~ (đã sửa) | [topology/page.tsx](../../frontend/src/features/topology/page.tsx) | 1.1 |
| 6 | ~~Lọc trace "OK" bỏ sót span `UNSET`, trạng thái mặc định của OpenTelemetry~~ (đã sửa) | [traces.go](../../backend/internal/storage/clickhouse/traces/traces.go) | 1.2 |
| 7 | ~~Cột "Slowest" hiện p95~~ (đã sửa) | [trace-flow.tsx](../../frontend/src/features/traces/trace-flow.tsx) | 1.2 |
| 8 | Biểu đồ metric trộn các series khác attribute vào một đường; counter cộng dồn bị vẽ thô | [metrics/page.tsx](../../frontend/src/features/metrics/page.tsx) | 2.1 |
| 9 | Phát hiện dependency chậm chỉ cần 2 call hiện tại và 3 call nền, dễ báo nhầm | [detection.go](../../backend/internal/storage/clickhouse/detection/detection.go) | 2.4 |
| 10 | ~~Tài liệu mô tả số liệu retry mà code không có~~ (đã sửa) | [FLOW.md](../FLOW.md#ingestion-contract) | 0.1 |
| 11 | Không giới hạn số series metric của mỗi project | [metrics_pipeline.go](../../backend/internal/ingest/pipeline/metrics_pipeline.go) | 0.2 |

## 3. Thứ tự làm

| Giai đoạn | Nội dung | Cần trước | Qua được khi |
| --- | --- | --- | --- |
| 0 | Nền tảng | – | Toàn bộ test xanh, có số đo tải, restore thành công |
| 1 | Quan sát lõi | 0.1 | Đi được log → trace → service → incident, service map đúng |
| 2 | Phân tích, phát hiện | 0.2, 1.4 | Tạo được rule, xem trước trên dữ liệu cũ, có trang Anomaly |
| 3 | Incident | 2.3 | Một sự cố nhiều service chỉ tạo một incident, có người nhận |
| 4 | Doanh nghiệp | 3.1 | Có SLO, so sánh trước/sau deploy, báo được qua Slack |
| 5 | AI | 3.3, 4.1, 4.4 | Trả lời kèm bằng chứng, đúng quyền, trong ngân sách |
| 6 | Vận hành thật | 4 | Chạy 2 replica qua tải, lỗi và nâng cấp |

Mỗi mục đánh số bên dưới là một nhánh và một PR chạy được từ database tới giao diện. Cỡ: **S** nhỏ, **M** vừa, **L** lớn (nên chia 2–3 PR).

## 4. Checklist

### Giai đoạn 0: Nền tảng

**0.1 Dọn nền (S)**

- [x] Merge phần tăng cường auth và ingest (PR #90), tách file test quá 300 dòng
- [x] Làm lại số liệu retry của ingest cho khớp tài liệu (`BASE-02`)
- [x] Sửa `TestGetProjectPrefersAnIDOverAMatchingSlug`: integration test này hỏng vì slug dạng UUID nay bị cấm
- [x] Chạy integration, race test và Playwright, lưu vào [kết quả kiểm thử](test-results.md)
- [x] Commit, chờ CI xanh rồi đánh dấu `BASE-03` trong ROADMAP
- [x] Sửa link hỏng trong ROADMAP: `TRACEPILOT_TRACES_AND_LOGS_PLAN.md`, `RELEASE_VALIDATION.md`, `AGENTS.md`
- [x] Ghim `ch-ui` v2.34.0; CI và local cùng dùng ClickHouse 26.8

**0.2 Đo và bảo vệ (M)**

- [ ] Chốt tải mục tiêu: số project, record/giây, thời gian lưu, người dùng đồng thời (`BASE-01`)
- [ ] Giới hạn số series metric mỗi project, có số đếm phần bị từ chối
- [ ] Chạy tải 60 phút hai lần, thêm bài tải dồn và một project chiếm phần lớn (`BASE-04`)
- [ ] Cho `loadgen` in `tracepilot_otlp_requests_total`, để thấy request bị từ chối vì hết slot
- [ ] Tìm vì sao danh sách incident (PostgreSQL) cũng lỗi khi ClickHouse ngừng
- [ ] Diễn tập sập từng database, exporter gửi lại, tắt giữa lúc tải (`BASE-05`)

**0.3 Phục hồi và phát hành (M)**

- [ ] Script backup cả hai database, restore sang máy trống và so dữ liệu (`BASE-07`)
- [ ] Diễn tập cài mới, migration lỗi, rollback (`BASE-08`)
- [ ] Đưa `develop` vào `main` (đang chậm 81 commit) và gắn tag phiên bản

### Giai đoạn 1: Quan sát lõi

**1.1 Service map đúng và đủ (M)**

- [x] Bỏ node "external" khi call đó đã có span của service đích (lỗi 1)
- [x] Đảo chiều thành queue → consumer (lỗi 3); `span_kind` đã lưu sẵn nên không cần migration
- [x] Màu sức khỏe theo lỗi của chính service (lỗi 2); đếm lỗi bằng `request_failed` (lỗi 4)
- [x] Tên external chỉ lấy host, không lấy cả URL, để số node không tăng vô hạn
- [x] Mỗi node có số request, tỷ lệ lỗi, avg và p95
- [x] Lọc service ngay trên dữ liệu đã tải (lỗi 5); lọc chỉ cạnh có lỗi
- [x] Nối luồng bất đồng bộ qua span link
- [x] Test integration cho từng trường hợp, kể cả trace thiếu span

Xong khi: chuỗi A → B → database và A → queue → C vẽ đúng chiều, không node thừa, node lỗi có màu đỏ.

**1.2 Trace explorer (M)**

- [x] Danh sách có tên operation gốc
- [x] "OK" nghĩa là trace không có span lỗi (lỗi 6); sửa cột "Slowest" (lỗi 7)
- [x] Lọc theo attribute; index ClickHouse đã có sẵn, còn thiếu API
- [x] Nút lọc nhanh trace chậm và trace lỗi
- [x] Đánh dấu critical path trên waterfall

Xong khi: tìm được trace chậm theo một attribute, thấy ngay span gây chậm.

**1.3 Log explorer (L)**

- [ ] Lọc theo attribute và request ID
- [ ] Biểu đồ số log theo thời gian, thống kê theo service/severity (`UX-04`)
- [ ] Ngôn ngữ truy vấn: parser sinh cây cú pháp, chỉ cho phép field và toán tử trong danh sách, giá trị luôn là tham số, không nhận SQL
- [ ] Fuzz test cho parser; báo lỗi kèm vị trí
- [ ] Saved query theo project (bảng PostgreSQL), lịch sử truy vấn ở trình duyệt (`UX-03`)

Xong khi: `service = "payment" AND level = "ERROR" AND duration > 1000` chạy đúng, câu sai bị từ chối kèm vị trí lỗi.

**1.4 Tương quan (M)**

- [ ] API tìm incident và issue theo trace ID
- [ ] Nút từ log và trace sang incident liên quan
- [ ] Trang chi tiết service: sức khỏe, endpoint, dependency, log, trace, incident, issue
- [ ] Link chia sẻ giữ project, environment, khoảng thời gian (`UX-03`)

Xong khi: từ một dòng log lỗi tới được incident của nó mà không phải chép ID.

### Giai đoạn 2: Phân tích và phát hiện

**2.1 Metrics (L)**

- [ ] API gom theo thời gian: avg, sum, min, max, rate (xử lý counter reset và delta)
- [ ] p50/p95/p99 từ histogram; bucket đã lưu sẵn
- [ ] Trả `series_id`, chia nhóm theo attribute, danh sách metric để chọn (lỗi 8)
- [ ] So sánh với kỳ trước
- [ ] Màn hình Metrics vẽ nhiều series, có đơn vị, giới hạn số series

Xong khi: rate và p95 khớp dữ liệu mẫu tính tay, kể cả khi service restart.

**2.2 Log pattern (L)**

- [ ] Rút mẫu lúc ingest, dùng lại quy tắc chuẩn hóa của [fingerprint.go](../../backend/internal/domain/incident/fingerprint.go)
- [ ] Migration ClickHouse: cột mã mẫu và bảng đếm theo phút
- [ ] API và tab Patterns: số lần, lần đầu, lần cuối, log mẫu
- [ ] Đánh dấu mẫu mới và mẫu tăng đột biến
- [ ] Benchmark ingest trước/sau

Xong khi: 1.000 log "Payment failed for order N" gộp thành một mẫu, ingest chậm đi không quá 5%.

**2.3 Alert rule (L)**

- [ ] Bảng rule: phạm vi, ngưỡng, cửa sổ, thời gian chờ, ngưỡng phục hồi, bật/tắt (`ALERT-01`)
- [ ] Trạng thái: chờ, đang báo, phục hồi, thiếu dữ liệu, lỗi; thiếu dữ liệu không tính là phục hồi (`ALERT-02`)
- [ ] Xem trước rule trên dữ liệu cũ, có giới hạn chi phí (`ALERT-03`)
- [ ] Màn hình Alert Management

Xong khi: rule "tỷ lệ lỗi > 5% trong 5 phút" báo đúng một lần, tự phục hồi, sống qua restart.

**2.4 Phát hiện thống kê (L)**

- [ ] Nâng số mẫu tối thiểu (lỗi 9); dùng p95 thay trung bình cho độ trễ
- [ ] EWMA và z-score với baseline trượt; đủ mẫu mới kết luận
- [ ] Lưu bất thường: giá trị, kỳ vọng, độ lệch, độ tin cậy, bằng chứng
- [ ] Màn hình Anomaly
- [ ] Bộ dữ liệu mẫu đo tỷ lệ báo nhầm và bỏ sót
- [ ] Mùa vụ theo giờ trong tuần, chỉ làm khi số đo trên cho thấy cần

Xong khi: trên dữ liệu mẫu, báo nhầm ít hơn cách hiện tại mà không bỏ sót thêm.

### Giai đoạn 3: Incident

**3.1 Vòng đời (M)** (`INC-01`)

- [ ] Thêm trạng thái `ACKNOWLEDGED`, người phụ trách, priority
- [ ] Comment và ghi chú xử lý
- [ ] Chặn hai người sửa đè nhau
- [ ] Timeline gộp: phát hiện, alert, đổi trạng thái, comment

Xong khi: hai người xử lý cùng một incident không mất dữ liệu của nhau.

**3.2 Gộp và giảm nhiễu (L)** (`ALERT-04`)

- [ ] Gộp theo trace chung và quan hệ service, không chỉ theo fingerprint
- [ ] Incident do detector mở tự phục hồi khi tín hiệu bình thường
- [ ] Tắt tiếng có hạn, khung giờ bảo trì
- [ ] Test alert storm

Xong khi: database sập làm 5 service lỗi thì chỉ có một incident và một thông báo.

**3.3 Root cause (L)**

- [ ] Lần theo chiều gọi để tìm service lỗi sớm nhất
- [ ] Bốn mức: xác nhận (chỉ người dùng đặt), có khả năng, yếu tố góp phần, chưa rõ
- [ ] Giả thuyết thay thế, incident tương tự, phạm vi ảnh hưởng
- [ ] Bộ kịch bản sự cố để chấm điểm

Xong khi: kịch bản mẫu xếp đúng nguyên nhân vào top 3, thiếu bằng chứng thì nói chưa rõ.

### Giai đoạn 4: Doanh nghiệp

**4.1 Deployment (M)** (`UX-06`)

- [ ] API nhận sự kiện deploy, và tự nhận ra khi `service.version` mới xuất hiện
- [ ] Màn hình Deployment, vạch mốc trên biểu đồ
- [ ] So lỗi và độ trễ trước/sau, kèm số mẫu
- [ ] Gắn vào incident dưới dạng "xảy ra gần", không kết luận nguyên nhân

Xong khi: bản deploy làm tăng lỗi được cảnh báo, bản bình thường thì không.

**4.2 SLO (L)** (`SLO-01`)

- [ ] Định nghĩa SLO trong PostgreSQL: khả dụng, độ trễ, cửa sổ
- [ ] Khả dụng tính từ rollup phút có sẵn
- [ ] Migration thêm số đếm theo ngưỡng độ trễ; rollup hiện chỉ giữ p95/p99 nên không tính được "95% dưới 300 ms"
- [ ] Error budget, burn rate nhiều cửa sổ, nối vào alert rule
- [ ] Màn hình SLO

Xong khi: error budget khớp tính tay, cháy nhanh thì báo trong vài phút.

**4.3 Thông báo (L)** (`INC-02`, `INC-03`)

- [ ] Kênh Slack trên outbox hiện có, sau đó email, rồi Teams
- [ ] Định tuyến theo severity, service, environment
- [ ] Leo thang khi không ai nhận
- [ ] Gửi lại thủ công cho lần gửi thất bại

Xong khi: incident nghiêm trọng vào đúng kênh, không ai nhận thì leo thang, không gửi trùng.

**4.4 Phân quyền và bảo mật (L)**

- [ ] Ma trận quyền theo hành động, có test (`ACCESS-01`)
- [ ] Thêm role chỉ xem; hiện role thấp nhất vẫn sửa được incident
- [ ] Đổi token có thời gian chồng (`ACCESS-04`), khôi phục tài khoản (`ACCESS-02`)
- [ ] Giới hạn thời gian thu hồi quyền giữa các replica (`ACCESS-03`)
- [ ] Test cô lập project cho mọi API mới (`ACCESS-05`), lọc và xuất audit (`ACCESS-06`)

Xong khi: đoán ID của project khác luôn bị từ chối, trên mọi API.

### Giai đoạn 5: AI

**5.1 Bộ công cụ (M)**

- [ ] 9 công cụ đọc dữ liệu, gọi qua tầng ứng dụng với quyền của người hỏi
- [ ] Giới hạn số dòng, thời gian, số lần gọi; không SQL tự do
- [ ] Che dữ liệu nhạy cảm trước khi gửi đi (`ACCESS-07`)

**5.2 Trợ lý điều tra (L)** (`AI-06`, `AI-07`)

- [ ] Chốt quyết định 2 về nhà cung cấp và dữ liệu được gửi
- [ ] Vòng hỏi → chọn công cụ → gom bằng chứng → báo cáo, mỗi kết luận dẫn ID bản ghi
- [ ] Coi nội dung log là dữ liệu không tin cậy, chống chèn lệnh (prompt injection)
- [ ] Ngân sách token/chi phí theo project; AI lỗi thì giao diện vẫn dùng được
- [ ] Màn hình AI Investigation; hành động khắc phục chỉ là đề xuất

**5.3 Chấm chất lượng (M)** (`AI-08`)

- [ ] Bộ câu hỏi mẫu: đúng bằng chứng, không bịa, không lộ dữ liệu, chi phí
- [ ] Chạy lại mỗi khi đổi model hoặc prompt

Xong khi: mọi kết luận đều có bằng chứng mở được, thiếu dữ liệu thì nói thiếu.

### Giai đoạn 6: Vận hành thật

- [ ] Chạy 2 replica: thu hồi quyền, Live Tail, chuyển lease, nâng cấp cuốn chiếu
- [ ] Tải với dữ liệu lớn: log search, trace lớn, metric nhiều series, alert storm
- [ ] Rollup cho service map nếu số đo vượt ngưỡng
- [ ] Dashboard và cảnh báo cho chính TracePilot (`BASE-06`)
- [ ] Rà soát bảo mật toàn bộ API mới
- [ ] Hướng dẫn triển khai và xử lý sự cố
- [ ] Chạy thử với một project thật (`REL-05`)

## 5. Cần quyết định

1. **Số liệu retry của ingest.** Commit `0cbbaef` đã làm đúng như tài liệu, nhưng `0d0f6e8` revert cùng ngày 2026-12-05; tài liệu thì vẫn giữ. **Đã chốt:** làm lại, vì load test cần phân biệt "từ chối" với "gửi lại".
2. **AI dùng nhà cung cấp nào và được gửi dữ liệu gì.** *Đề xuất:* để tới giai đoạn 5; mặc định chỉ gửi metadata, project phải tự bật mới gửi nội dung log.

## 6. Khác với yêu cầu gốc

| Yêu cầu gốc | Kế hoạch này | Lý do |
| --- | --- | --- |
| Hardening ở cuối | Một phần làm ở giai đoạn 0 | Các truy vấn mới ở giai đoạn 2 cần số đo nền để so |
| Thêm cấp Organization | Hoãn | Project đã là ranh giới tenant; thêm khi có khách cần nhiều project chung một chủ |
| 7 trạng thái incident | 5 trạng thái | "Detected" và "Reopened" là sự kiện trên timeline; "Closed" trùng "Resolved" |
| 12 file tài liệu mới | Bổ sung vào FLOW, DETAILS, ROADMAP | Tài liệu vừa được gộp ở PR #88 |
| Kafka, Redis, microservice | Không thêm | Chưa có số đo nào cho thấy cần |

## 7. Quy tắc cho mỗi PR

Theo [Definition of done](../ROADMAP.md#definition-of-done). Ba điểm hay sót:

- [ ] API mới có test quyền và cô lập project
- [ ] Đổi schema thì có migration, và chạy integration với database thật
- [ ] Cập nhật FLOW, Postman, `.env.example` khi có thay đổi liên quan
