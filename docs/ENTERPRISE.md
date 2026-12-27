# Checklist cho doanh nghiệp lớn

[Mốc nghiệm thu](#mốc-nghiệm-thu) · [Cần quyết định trước](#cần-quyết-định-trước) · [Đã hỗ trợ và đánh đổi](#đã-hỗ-trợ-và-đánh-đổi) · [0. Chốt bản hiện tại](#0-chốt-bản-hiện-tại) · [A. Dữ liệu và sẵn sàng cao](#a-an-toàn-dữ-liệu-và-sẵn-sàng-cao) · [B. Danh tính](#b-danh-tính-và-phân-quyền) · [C. Bảo mật](#c-bảo-mật-và-tuân-thủ) · [D. Vận hành](#d-vận-hành-và-quy-mô) · [E. Sự cố](#e-quy-trình-xử-lý-sự-cố) · [F. Sản phẩm](#f-sản-phẩm-cho-nhiều-đội) · [G. Phát hành](#g-phát-hành-và-hỗ-trợ)

[Roadmap](ROADMAP.md) đưa TracePilot tới đợt dùng thử đầu tiên (M0 đến M3) với tài khoản nội bộ. Tài liệu này liệt kê phần còn lại để một doanh nghiệp lớn chạy thật: nhiều đội, yêu cầu duyệt bảo mật, không được mất dữ liệu.

## Cách dùng

- Mỗi việc có một mã, dùng mã đó trong issue và pull request.
- Chỉ đánh dấu khi điều kiện **Xong khi** đã được kiểm chứng và có bằng chứng theo [mẫu báo cáo](ROADMAP.md#release-evidence).
- Dòng bắt đầu bằng ↗ là việc roadmap đã theo dõi. Đánh dấu ở roadmap, không đánh dấu ở đây.
- Mức ưu tiên: **P0** chặn việc chạy thật, **P1** chặn vòng duyệt bảo mật hoặc mua sắm, **P2** cần khi mở rộng ra nhiều đội, **P3** làm khi có khách hàng yêu cầu.

## Mốc nghiệm thu

| Mốc | Ý nghĩa | Cần xong |
| --- | --- | --- |
| 1. Chạy thật một đơn vị | Một đơn vị dùng hằng ngày mà không sợ mất dữ liệu | Phần 0, các việc P0 của A và D |
| 2. Qua duyệt bảo mật | Bộ phận an toàn thông tin chấp thuận | Các việc P0 và P1 của B và C |
| 3. Mở rộng toàn công ty | Nhiều đội cùng dùng, có trực sự cố | Các việc P1 và P2 của A, D, E |
| 4. Sản phẩm hoàn chỉnh | Bán và hỗ trợ được cho khách hàng khác | F, G và các việc P3 còn lại |

## Cần quyết định trước

Các câu trả lời này đổi thiết kế, nên chốt trước khi làm phần A và B.

| Câu hỏi | Ảnh hưởng tới |
| --- | --- |
| Chấp nhận mất tối đa bao nhiêu phút dữ liệu (RPO) và phải khôi phục trong bao lâu (RTO)? | DR-01 đến DR-04, HA-01, HA-02 |
| Triển khai ở đâu: Kubernetes nội bộ, đám mây, hay mạng cách ly không có internet? | HA-06, SUP-04 |
| Dùng nhà cung cấp danh tính nào (Entra ID, Okta, Keycloak, Google)? | IAM-01 đến IAM-03 |
| Phải đạt chuẩn nào (ISO 27001, SOC 2, quy định bảo vệ dữ liệu cá nhân)? | Phần C |
| Bao nhiêu GB mỗi ngày, giữ bao lâu, bao nhiêu đội và người dùng cùng lúc? | OPS-03, CAP-01 đến CAP-04 |
| Đội trực nhận tin qua kênh nào (Slack, Teams, PagerDuty, email)? | IR-01, IR-02 |

## Đã hỗ trợ và đánh đổi

Phần này mô tả những gì mã nguồn hiện làm được cho doanh nghiệp, cái giá của từng lựa chọn, và khi nào nên đổi cách. Chi tiết kỹ thuật nằm ở [FLOW.md](FLOW.md).

### Bảng khả năng

| Nhu cầu | Hiện hỗ trợ | Chưa có |
| --- | --- | --- |
| Tra log | Tìm theo nội dung, thuộc tính, dịch vụ, mức độ, trace; biểu đồ theo thời gian; Live Tail | Gợi ý giá trị, gom log giống nhau (`PROD-03`) |
| Lấy dữ liệu ra ngoài | [Xuất](FLOW.md#exports) log và audit ra CSV hoặc NDJSON, tối đa 50.000 dòng, lần nào cũng ghi audit | Xuất trace và metric; đẩy tự động sang SIEM (`SEC-06`) |
| Khóa cho ứng dụng gửi dữ liệu | [Xoay token](FLOW.md#8-ingest-tokens) không gián đoạn, biết lần dùng cuối, thu hồi | API key cho tự động hóa (`IAM-08`) |
| Truy vết | [Audit](FLOW.md#audit-trail) không sửa được: cấu hình, thành viên, đăng nhập, đăng nhập bị từ chối, xuất dữ liệu; lọc theo hành động, người, thời gian | Ghi audit khi replay hoặc xem nội dung nhạy cảm (`SEC-06`) |
| Chống dò mật khẩu và quá tải | [Giới hạn tần suất](FLOW.md#rate-limits) chung cho mọi bản backend khi có Redis | Hạn mức theo dự án (`CAP-01`) |
| Cảnh báo | [Quy tắc](FLOW.md#alert-rules) cho tỷ lệ lỗi, độ trễ, mất dữ liệu; xem thử trên 24 giờ gần nhất; tạm hoãn | Cảnh báo trên log và metric (`IR-03`) |
| Xử lý sự cố | [Người phụ trách, ghi chú, dòng hoạt động](FLOW.md#6-incident-lifecycle), lọc "của tôi" và "chưa ai nhận" | Leo thang, báo cho người được giao (`INC-02`), Slack và Teams (`IR-01`) |
| Gửi thông báo | [Webhook](FLOW.md#9-webhooks-and-the-outbox) có chữ ký, tự thử lại, xem lịch sử, gửi lại bằng tay | Mẫu tin nhắn theo từng kênh (`IR-01`) |
| Đăng nhập an toàn | [Đăng nhập hai bước](FLOW.md#3-accounts-sign-in-and-refresh) bằng ứng dụng xác thực, 8 mã dự phòng, bắt buộc được cho quản trị viên hoặc mọi người | SSO (`IAM-01`), mã QR, khóa bảo mật vật lý |
| Không mất dữ liệu | [Sao lưu tự động](../deploy/backup/README.md): PostgreSQL khôi phục tới từng giây, ClickHouse mỗi 15 phút; lệnh diễn tập khôi phục | Sao lưu sang vùng khác (`HA-07`), dọn bản sao lưu ClickHouse cũ |
| Chịu lỗi cơ sở dữ liệu | Bên gửi nhận lỗi để thử lại, dữ liệu tới đủ và không trùng sau khi kho hoạt động lại | Tự chuyển sang máy dự phòng (`HA-01`, `HA-02`) |
| Giám sát chính TracePilot | `/metrics`, [14 quy tắc cảnh báo, dashboard Grafana và stack giám sát](../README.md#monitor-tracepilot), [sổ tay xử lý](RUNBOOK.md) | Chạy thử stack với Prometheus thật (`OPS-01`) |
| Thời hạn lưu | [Theo dự án](FLOW.md#10-partitioning-and-retention), tính bằng ngày và giờ | Riêng cho log, trace, metric (`GOV-01`) |

### Đánh đổi của từng quyết định

**Giới hạn tần suất dùng Redis**

- **Được:** kẻ dò mật khẩu không nhân được số lần thử bằng cách đi qua nhiều bản backend.
- **Mất:** mỗi yêu cầu hợp lệ thêm một lượt đi về Redis, bị cắt ở 100 ms. Yêu cầu đã vượt giới hạn bị chặn ngay trong bộ nhớ, không chạm Redis.
- **Khi Redis hỏng:** quay về đếm riêng từng bản, không chặn người dùng. Lúc đó N bản cho qua tối đa N lần giới hạn. Chọn như vậy vì mất Redis không đáng để cả hệ thống ngừng trả lời.
- **Cửa sổ cố định:** quanh ranh giới hai cửa sổ, một địa chỉ có thể gửi tới gấp đôi giới hạn. Cửa sổ trượt chính xác hơn nhưng tốn bộ nhớ và lệnh Redis hơn.
- **Đổi khi:** cần chặn tấn công lớn. Việc đó thuộc về reverse proxy hoặc WAF đứng trước.

**Xoay token có thời gian gối nhau**

- **Được:** đổi khóa mà không mất bản ghi nào trong lúc triển khai lại ứng dụng.
- **Mất:** trong thời gian gối nhau (mặc định 24 giờ, tối đa 7 ngày) có hai khóa cùng dùng được. Khi khóa đã lộ, chọn 0 giờ và thu hồi khóa cũ.
- **Độ trễ giữa các bản:** bản backend khác có thể còn chấp nhận khóa cũ tới hết thời gian cache, mặc định 30 giây. Giảm cache thì thu hồi nhanh hơn nhưng PostgreSQL bị đọc nhiều hơn.
- **"Lần dùng cuối" không tức thời:** chỉ ghi khi cache hết hạn và cách nhau ít nhất 5 phút, để đường nhận dữ liệu không phải ghi PostgreSQL theo từng yêu cầu.

**Ghi audit cho đăng nhập**

- **Được:** thấy được ai đăng nhập, từ đâu, và tài khoản nào đang bị thử mật khẩu.
- **Mất:** thêm một dòng cho mỗi lần thử, kể cả với tài khoản không tồn tại. Giới hạn tần suất chặn trước nên số dòng có trần; dòng cũ bị dọn sau 180 ngày.
- **Không lưu email đã gõ:** nhiều người gõ nhầm mật khẩu vào ô email. Đổi lại, với tài khoản không tồn tại chỉ biết địa chỉ mạng, không biết tên đã thử.

**Xuất dữ liệu theo luồng**

- **Được:** bộ nhớ máy chủ chỉ giữ một trang (1.000 log), dù xuất 100 hay 50.000 dòng. Tệp tải dở luôn báo lỗi, không bao giờ trông như đã đủ.
- **Mất:** mỗi trang là hai truy vấn ClickHouse (tìm khóa, đọc nội dung), nên 50.000 dòng cần 50 lượt nối tiếp, khoảng 5 giây. Cách này đơn giản và dùng lại đúng truy vấn đã kiểm tra quyền, nhưng chậm hơn một truy vấn dài.
- **Trần 50.000 dòng, 4 lượt cùng lúc mỗi bản, mỗi người một lượt, 5 phút:** để một người xuất dữ liệu không làm chậm người đang tra log và không chiếm hết các lượt xuất. API không báo khi chạm trần; console có báo. Quyền chỉ được kiểm tra lúc bắt đầu, nên người vừa bị gỡ quyền vẫn nhận nốt lượt xuất đang chạy (tối đa 5 phút).
- **Ai đọc được log thì xuất được:** chặn riêng quyền xuất không có tác dụng thật khi họ vẫn đọc được từng trang. Thay vào đó, mỗi lần xuất được ghi audit trước, và không ghi được thì từ chối. Muốn tách quyền thì cần vai trò mới của `IAM-05`.
- **Đổi khi:** cần xuất hàng triệu dòng. Lúc đó dùng `INSERT INTO FUNCTION s3(...)` của ClickHouse chạy nền.

**Gửi lại webhook**

- **Được:** cứu được thông báo đã hỏng mà không phải chờ sự cố mới.
- **Mất:** giữ nguyên mã và nội dung nên bên nhận phải tự bỏ qua mã đã xử lý. Đổi mã mới thì bên nhận không thể nhận ra tin trùng.
- **Nội dung là lúc xảy ra:** tin gửi lại sau một ngày vẫn ghi trạng thái sự cố của hôm trước.

**Người phụ trách và ghi chú**

- **Được:** biết ai đang xử lý và đã thử gì, ngay trên trang sự cố.
- **Mất:** ghi chú không sửa, không xóa được, đổi lại lịch sử đáng tin. Lỡ dán bí mật vào thì phải xóa trong cơ sở dữ liệu; ô nhập có nhắc điều này.
- **Hai người cùng giao một lúc:** người sau thắng, cả hai lần đều nằm trong dòng hoạt động.
- **Quay lui migration `000014` xóa hết ghi chú và người phụ trách.** Sao lưu trước khi quay lui.

**Sao lưu bằng một tác vụ đứng ngoài**

- **Được:** PostgreSQL mất tối đa vài giây vì mọi thay đổi được ghi xuống đĩa sao lưu ngay khi phát sinh, và quay về được đúng thời điểm trước một thao tác sai. ClickHouse mất tối đa 15 phút cộng thời gian của lượt sao lưu dài nhất. Mỗi lần sao lưu xong đều báo về, nên có cảnh báo khi một loại sao lưu ngừng hoặc chưa từng chạy được.
- **Khôi phục không bao giờ thiếu dữ liệu mà không báo.** Lệnh khôi phục từ chối chạy khi chuỗi thay đổi đã lưu có khoảng trống. Bài diễn tập đánh dấu một vị trí rồi khôi phục tới đúng vị trí đó, nên chuỗi đứt ở đâu cũng làm nó hỏng.
- **Mất slot thì bắt đầu chuỗi mới.** Khi máy chủ không còn slot (bị xóa, hoặc vừa khôi phục xong), các bản cũ được cất riêng và một bản sao lưu gốc mới chạy ngay. Đổi lại, khoảng giữa hai chuỗi không khôi phục được tới từng giây.
- **Mất:** tác vụ nhận thay đổi mà ngừng lâu thì PostgreSQL giữ lại mọi thay đổi chưa gửi và **đầy đĩa**. Đã có cảnh báo sau 5 phút cho việc này.
- **Hai kho không được chụp cùng một khoảnh khắc.** Sau khi khôi phục, một sự cố có thể trỏ tới dữ liệu mới hơn ClickHouse. Chụp đồng thời đòi hỏi dừng nhận dữ liệu mỗi lần sao lưu.
- **ClickHouse sao lưu qua cổng HTTP,** nên cần mở cổng đó cho máy sao lưu và một tài khoản riêng. Đổi lại, tác vụ không cần cài thêm gì ngoài image PostgreSQL. Hai điểm yếu đi kèm: mật khẩu ClickHouse nằm trên dòng lệnh của `wget`, và `wget` của image không kiểm tra chứng chỉ máy chủ, nên đường nối này phải nằm trong mạng riêng.
- **PostgreSQL dùng dịch vụ quản lý (RDS, Cloud SQL):** dùng tính năng khôi phục tới thời điểm của nhà cung cấp, và chỉ chạy dịch vụ `clickhouse` của tác vụ này.
- **Đổi khi:** dữ liệu vượt vài trăm GB. Lúc đó sao lưu đầy đủ mỗi ngày quá chậm; chuyển sang pgBackRest và sao lưu ClickHouse theo từng partition.

**Đăng nhập hai bước**

- **Được:** lộ mật khẩu không còn đủ để vào hệ thống. Mỗi mã chỉ dùng được một lần. Năm mã sai liên tiếp khóa bước hai 15 phút, nên người đã có mật khẩu chỉ còn khoảng 1 phần 700 cơ hội đoán trúng mỗi ngày.
- **Khóa 15 phút cũng chặn luôn chủ tài khoản** trong lúc kẻ có mật khẩu đang thử. Chấp nhận điều này vì mỗi lần thử sai đều vào audit với lý do `second_factor`, và cách xử lý đúng lúc đó là đổi mật khẩu.
- **Mất:** người dùng phải tự nhập khóa vào ứng dụng xác thực vì chưa có mã QR. Console có sẵn liên kết mở ứng dụng trên cùng thiết bị.
- **Khóa bí mật được mã hóa bằng khóa ký phiên đăng nhập,** nên không thêm biến cấu hình. Đổi lại, khi thay khóa ký vì lộ thì mọi người phải bật lại hai bước. Khi xoay khóa định kỳ (có khóa cũ trong `PREVIOUS`), khóa bí mật được mã hóa lại ở lần đăng nhập kế tiếp.
- **Không có bước hai khi đổi mật khẩu,** và phiên đã mở trước khi bật vẫn còn hiệu lực. Chặt hơn thì phiền hơn; `IAM-09` (xem và thu hồi phiên) bù cho điểm này.
- **Quản trị viên duy nhất mất cả điện thoại lẫn mã dự phòng** thì phải sửa trong cơ sở dữ liệu ([sổ tay](RUNBOOK.md#5-lộ-khóa)). `IAM-06` (nhiều quản trị viên) giải quyết gốc.
- **Mặc định là không bắt buộc,** để nâng cấp không khóa ai ở ngoài. Đặt `TRACEPILOT_AUTH_REQUIRE_MFA=admins` hoặc `all` khi đã báo trước cho mọi người.

**Hai kho dữ liệu: ClickHouse và PostgreSQL**

- **Được:** ClickHouse nén và quét nhanh lượng log lớn, ghi liên tục. PostgreSQL giữ giao dịch cho tài khoản, sự cố, audit.
- **Mất:** phải vận hành và sao lưu hai hệ thống, và không có giao dịch chung. Mã xử lý việc này bằng cách ghi telemetry trước, sự cố sau, và dùng mã bản ghi tính từ nội dung để gửi lại không sinh bản trùng.

### Rà soát độc lập (25/12/2026)

Ba lượt rà soát do ba agent riêng thực hiện, mỗi lượt chỉ đọc mã, không biết kết luận của người viết. Mỗi phát hiện được đối chiếu lại trên mã hoặc bằng diễn tập trước khi sửa.

| Mảng | Kết quả | Đã sửa | Chấp nhận, chưa sửa |
| --- | --- | --- | --- |
| Đăng nhập hai bước | Không có đường nào vào được mà thiếu bước hai; 16 điểm yếu | Khóa sau 5 mã sai; quản trị viên không tự đặt lại bước hai của mình; mã dự phòng 80 bit; mã dự phòng không còn biến mất khỏi màn hình; chủ dự án không thấy ai chưa bật | Giới hạn đăng nhập theo email cho phép người biết email làm chủ tài khoản bị từ chối tạm thời (thiết kế có từ trước); mật khẩu đúng mà chưa nhập mã không để lại dòng audit |
| Xuất dữ liệu | Cách ly dự án và chống chèn lệnh đúng; 3 điểm mức trung bình | Mỗi người một lượt xuất; dòng audit không còn phình theo tham số; panic giữa chừng không tạo tệp trông như đủ; CSV đặt mọi ô trong dấu nháy | Quyền không được kiểm tra lại trong lúc xuất; giới hạn tần suất theo từng địa chỉ IPv6 thay vì theo dải /64 |
| Sao lưu | 5 điểm mức cao | Khôi phục phát hiện khoảng trống; cảnh báo theo từng loại sao lưu; không sao lưu lặp khi chưa ghi được kết quả; sao lưu ClickHouse chạy nền nên không bị cắt sau 15 phút; bài diễn tập dọn dẹp cả khi hỏng | Mật khẩu ClickHouse trên dòng lệnh; `wget` không kiểm tra chứng chỉ; chưa thử S3 và dữ liệu lớn |

Diễn tập còn bắt được một lỗi mà cả người viết lẫn lượt rà soát đều bỏ sót: lệnh khôi phục so sánh tên đoạn WAL sai khi tên có chữ cái hex, nên bỏ qua mọi thay đổi từ đoạn thứ mười trở đi mà không báo. Lỗi này chỉ lộ ra khi cơ sở dữ liệu thử đã ghi đủ nhiều; nó là lý do các bài diễn tập cần chạy trên dữ liệu lớn hơn trước khi tin vào bản sao lưu.

### Hiệu năng

Cách hệ thống giữ tốc độ khi vừa nhận vừa đọc:

- **Nhận dữ liệu:** gom lô trước khi ghi ClickHouse, chỉ xác nhận khi đã lưu xong. Hàng đợi có trần theo số bản ghi, số byte và theo dự án; quá trần thì bên gửi nhận lỗi để thử lại, không mất ngầm.
- **Đọc dữ liệu:** tra log, truy vấn khác, đăng nhập và xuất dữ liệu có [chỗ chạy riêng](FLOW.md#request-steps), nên loại này đầy không chặn loại kia.
- **Đọc một trang log:** tìm khóa trước, rồi đọc nội dung theo khóa. Danh sách khóa đi trong một tham số mảng: với 1.000 log, ClickHouse mất khoảng 27 ms, so với 220 ms khi mỗi khóa là một tham số riêng.
- **Đường nóng không ghi thêm:** kiểm tra token qua cache, lần dùng cuối lấy mẫu 5 phút, phân trang theo con trỏ thay vì `OFFSET`.

Số đo trên máy phát triển (Windows, 8 luồng, cơ sở dữ liệu trong Docker, dữ liệu nhỏ). Đây là chi phí của phần mã mới, **không phải** công suất của hệ thống:

| Phép đo | Kết quả | Ghi chú |
| --- | --- | --- |
| Lệnh đếm bên trong Redis | 0,18 ms (p50) | Đo bằng `redis-benchmark` ngay trong container |
| Đếm chung nhìn từ backend | 2,6 ms | Bằng đúng một lệnh `GET` trên cùng đường mạng (2,5 ms). Phần lớn là cổng ảo của Docker trên Windows; mạng nội bộ sẽ nhanh hơn |
| Nhận 60.000 log qua OTLP/HTTP | 4,0 giây | 4 luồng gửi, mỗi lô 1.000 log, một bản backend |
| Xuất 50.000 log ra NDJSON | 5,2 giây, 19,5 MB | ClickHouse 26.7 thật; khoảng 0,5 giây là phần của backend |
| Xuất 50.000 log ra CSV | 4,7 giây, 9,4 MB | Như trên |
| Tra 50 log trong lúc rảnh | 46 ms (trung vị) | 60.000 log trong dự án |
| Tra 50 log khi có hai lượt xuất chạy cùng lúc | 78 ms (trung vị) | 15 trên 15 lượt tra được trả lời, lượt xuất thứ ba nhận 503 |
| Thu hồi token lan sang bản backend khác | 30 giây | Đúng bằng thời gian cache mặc định |

Chạy lại bằng `go test -run xxx -bench "SharedCounter" ./internal/cache` (cần `TRACEPILOT_REDIS_TEST_ADDRESS`) và `go test -run xxx -bench Export ./internal/transport/httpapi/features/logs`. Công suất thật phải đo bằng [loadgen](../README.md#load-testing) trên máy triển khai (`BASE-04`), và **chưa được đo cho bản này**.

### Cấu hình gợi ý khi chạy nhiều bản

- Chạy [tác vụ sao lưu](../deploy/backup/README.md) trên máy và đĩa khác với cơ sở dữ liệu, rồi chạy lệnh `verify` trước khi nhận dữ liệu thật.
- Đặt `TRACEPILOT_AUTH_REQUIRE_MFA=admins`.
- Bật Redis. Thiếu nó, giới hạn tần suất tính riêng từng bản, và mỗi bản tự giữ cache token.
- Đặt `TRACEPILOT_HTTP_TRUSTED_PROXIES` đúng dải địa chỉ của reverse proxy. Sai chỗ này thì mọi người dùng bị tính chung một địa chỉ.
- Đặt Collector có [hàng đợi trên đĩa](../README.md#collector-with-a-disk-queue) trước backend.
- Nạp [quy tắc cảnh báo](../README.md#monitor-tracepilot) vào một Prometheus nằm ngoài TracePilot.
- Live Tail chỉ hiện tức thì những log đi vào đúng bản đang phục vụ trình duyệt. Log từ bản khác hiện ra ở lần làm mới từ kho, cách nhau 5 giây. Theo dõi ở [phần hai bản backend](ROADMAP.md#2-qualify-two-backend-replicas).

## 0. Chốt bản hiện tại

Việc của roadmap phải xong trước, vì các phần sau xây trên chúng.

- ↗ `BASE-01` đến `BASE-08`: tải, khả năng chịu lỗi, khôi phục và nâng cấp của bản hiện tại. [M0](ROADMAP.md#m0-reliability-and-recovery)
- ↗ `REL-01` đến `REL-06`: cổng phát hành. [Release gates](ROADMAP.md#release-gates)
- [ ] **VERIFY-01** (P0) Chạy toàn bộ kiểm thử trên bản ứng viên, gồm kiểm thử tích hợp ClickHouse, 8 bài Playwright cần backend thật, `-race` và staticcheck. **Xong khi:** không còn bài nào bị bỏ qua. **Đã đạt trên máy phát triển (25/12/2026, sau lượt rà soát):** 80/80 gói Go với ClickHouse 26.7, PostgreSQL 17 và Redis 7 thật (gói migration bị hết giờ khi máy chạy song song việc khác và đạt khi chạy riêng); 42/42 bài Playwright (8 bài cần backend thật); 244/244 kiểm thử giao diện; 101/101 phép kiểm Postman; một [quy tắc cảnh báo](FLOW.md#alert-rules) tự mở sự cố từ dữ liệu thật. **Còn:** `-race`, staticcheck, và chạy lại trên bản ứng viên đã commit.

## A. An toàn dữ liệu và sẵn sàng cao

**Hiện có:** một tiến trình Go chạy bằng Docker Compose. Bảng ClickHouse dùng `MergeTree` và `ReplacingMergeTree`, chưa nhân bản. Sao lưu có [tác vụ chạy theo lịch](../deploy/backup/README.md), khôi phục PostgreSQL tới một thời điểm. Giới hạn tần suất dùng chung qua Redis; Live Tail và hàng đợi nhận dữ liệu nằm trong bộ nhớ từng tiến trình ([giới hạn đã biết](FLOW.md#12-known-limits)).

- ↗ `BASE-07`: chốt RPO và RTO, tự động sao lưu, khôi phục ra stack mới.
- [x] **DR-01** (P0) Sao lưu PostgreSQL theo lịch, có khôi phục tới một thời điểm (base backup và WAL). **Xong khi:** khôi phục được về một phút bất kỳ trong khoảng đã cam kết. **Bằng chứng (25/12/2026, PostgreSQL 17 thử):** một dự án bị xóa sau 02:04:06 được khôi phục về 02:04:06 và còn nguyên; khoảng khôi phục là `BACKUP_KEEP_DAYS` (mặc định 7 ngày). Lệnh khôi phục từ chối chuỗi thay đổi có khoảng trống, và đã được thử qua tệp compose với đúng giới hạn quyền.
- [ ] **DR-02** (P0) Sao lưu ClickHouse theo lịch ra kho đối tượng (`BACKUP ... TO S3`, có bản tăng dần). **Xong khi:** khôi phục đủ số log và span theo từng ngày so với bản gốc. **Đã có:** bản đầy đủ mỗi ngày, bản tăng dần mỗi 15 phút chạy nền trên ClickHouse, lệnh `verify` khôi phục ra cơ sở dữ liệu tạm và so mọi bảng (khớp trên dữ liệu thử, với tài khoản ClickHouse chỉ có các quyền trong hướng dẫn). **Còn:** so theo từng ngày trên dữ liệu lớn, và chạy với S3.
- [ ] **DR-03** (P0) Cảnh báo khi một lần sao lưu hỏng hoặc bản mới nhất quá cũ. **Xong khi:** tắt thử tác vụ sao lưu thì có cảnh báo trong thời hạn đã định. **Đã có:** số đo `tracepilot_backup_last_success_timestamp_seconds` và 4 quy tắc cảnh báo, gồm cả trường hợp một loại sao lưu chưa từng chạy được; tắt tác vụ thì số đo ngừng tăng. **Còn:** thấy cảnh báo thật trong Prometheus (các biểu thức chưa được Prometheus kiểm tra).
- [ ] **DR-04** (P1) Diễn tập khôi phục tự động hằng tháng trên stack riêng, đo thời gian và so dữ liệu hai kho. **Xong khi:** có ba lần liên tiếp đạt RTO, kết quả được lưu lại.
- [ ] **HA-01** (P1) ClickHouse nhân bản: migration tạo được bảng `Replicated*MergeTree` trên cụm, có ClickHouse Keeper ba nút. **Xong khi:** tắt một nút mà việc ghi và đọc vẫn chạy, nút quay lại tự đồng bộ.
- [ ] **HA-02** (P1) PostgreSQL có máy dự phòng và tự chuyển. **Xong khi:** chuyển máy chính trong lúc nhận dữ liệu mà không sự cố nào bị ghi trùng, khóa phát hiện sự cố vẫn chỉ một bản giữ.
- ↗ [Hai bản backend](ROADMAP.md#2-qualify-two-backend-replicas): thu hồi quyền giữa các bản, Live Tail, ngân sách theo dự án, nâng cấp cuốn chiếu.
- [x] **HA-03** (P1) Giới hạn tần suất dùng chung giữa các bản (qua Redis, vốn đã dùng làm cache). **Xong khi:** hai bản cùng chạy vẫn giữ đúng một giới hạn cho mỗi địa chỉ. **Bằng chứng:** [hai máy chủ API dùng chung Redis 7 thật](../backend/internal/transport/httpapi/apitest/shared_limit_test.go) từ chối đúng từ yêu cầu thứ 10 khi giới hạn là 9.
- [ ] **HA-04** (P0) Kiến trúc chuẩn bắt buộc có [Collector với hàng đợi trên đĩa](../README.md#collector-with-a-disk-queue) trước backend. **Xong khi:** dừng backend 30 phút dưới tải rồi bật lại, không mất bản ghi nào đã được Collector nhận. **Đã có:** diễn tập ngắn không qua Collector: 3.500 log qua 15 giây treo của từng kho và một lần backend bị tắt ngang, tới đủ và không trùng. **Còn:** bài 30 phút với Collector.
- [ ] **HA-05** (P1) Helm chart cho Kubernetes: job migration, kiểm tra sống và sẵn sàng, giới hạn tài nguyên, PodDisruptionBudget, bí mật lấy từ kho bí mật, chính sách mạng. **Xong khi:** cài mới, nâng cấp và quay lui chạy được bằng một lệnh trên cụm thử.
- [ ] **HA-06** (P2) Tách vai trò nhận dữ liệu, API và tác vụ nền thành các nhóm máy riêng bằng cờ khởi động. Chỉ làm khi số đo của `BASE-04` cho thấy cần. **Xong khi:** tăng tải nhận dữ liệu không làm chậm truy vấn của console quá ngưỡng đã định.
- [ ] **HA-07** (P3) Trung tâm dữ liệu dự phòng ở vùng khác. **Xong khi:** diễn tập chuyển vùng đạt RPO và RTO đã cam kết.

## B. Danh tính và phân quyền

**Hiện có:** tài khoản nội bộ với mật khẩu từ 12 ký tự, đăng nhập hai bước, phiên đăng nhập xoay vòng, hai vai trò `owner` và `user`, đúng một quản trị viên hệ thống, token nhận dữ liệu theo dự án, xoay được không gián đoạn. Chưa có SSO, email, API key. Roadmap ghi rõ SSO và SCIM nằm ngoài phạm vi của nó.

- ↗ `ACCESS-01` đến `ACCESS-05`: ma trận quyền, khôi phục tài khoản, thời hạn thu hồi, xoay token, cô lập dự án. [M1](ROADMAP.md#m1-local-accounts-and-data-controls)
- [ ] **IAM-01** (P1) Đăng nhập một lần bằng OIDC. Ánh xạ nhóm của nhà cung cấp danh tính sang vai trò trong dự án, tạo tài khoản ở lần đăng nhập đầu. **Xong khi:** người bị gỡ khỏi nhóm mất quyền trong thời hạn của `ACCESS-03`, và có thể tắt đăng nhập bằng mật khẩu.
- [ ] **IAM-02** (P1) Tài khoản khẩn cấp dùng khi nhà cung cấp danh tính hỏng, bắt buộc MFA, mỗi lần dùng đều ghi audit và báo động. **Xong khi:** diễn tập mất SSO vẫn vào được hệ thống.
- [ ] **IAM-03** (P2) SCIM 2.0 để tạo, khóa người dùng và đồng bộ nhóm. **Xong khi:** khóa người dùng ở nguồn thì mọi phiên và API key của họ ngừng hoạt động.
- [x] **IAM-04** (P1) MFA cho tài khoản nội bộ (TOTP và mã dự phòng), bắt buộc với quản trị viên. **Xong khi:** tài khoản quản trị không đăng nhập được nếu thiếu bước hai. **Bằng chứng (25/12/2026, trình duyệt và backend thật, `TRACEPILOT_AUTH_REQUIRE_MFA=admins`):** quản trị viên chưa bật bị giữ ở màn hình thiết lập; sau khi bật, mật khẩu đúng mà thiếu mã, sai mã, dùng lại mã cũ hay dùng lại mã dự phòng đều bị từ chối. Năm mã sai liên tiếp khóa bước hai 15 phút (kiểm thử với PostgreSQL thật).
- [ ] **IAM-05** (P1) Thêm vai trò: chỉ xem, vận hành, quản trị dự án, kiểm toán (chỉ đọc cấu hình và audit). Phân quyền riêng cho từng environment. **Xong khi:** kiểm thử tự động chạy đủ ma trận quyền của `ACCESS-01` cho mọi route.
- [ ] **IAM-06** (P1) Nhiều quản trị viên hệ thống, không ai tự gỡ người cuối cùng. **Xong khi:** thay được quản trị viên mà không cần lệnh trên máy chủ.
- [ ] **IAM-07** (P2) Tổ chức và nhóm: dự án thuộc nhóm, gán quyền theo nhóm. **Xong khi:** thêm một người vào nhóm là đủ để họ thấy mọi dự án của nhóm.
- [ ] **IAM-08** (P1) API key cho tự động hóa, có phạm vi quyền, hạn dùng, xoay vòng và audit. **Xong khi:** tạo quy tắc cảnh báo và webhook được bằng API key mà không cần phiên đăng nhập của người.
- [ ] **IAM-09** (P2) Chính sách phiên: xem và thu hồi phiên đang mở, giới hạn thời gian không hoạt động, danh sách địa chỉ được phép vào console. **Xong khi:** quản trị viên thu hồi được mọi phiên của một người từ giao diện.
- [ ] **IAM-10** (P2) Gửi email (SMTP) cho đặt lại mật khẩu và lời mời. **Xong khi:** liên kết đặt lại chỉ dùng được một lần và hết hạn đúng giờ.
- [ ] **IAM-11** (P3) SAML 2.0 cho khách hàng không dùng OIDC. **Xong khi:** đăng nhập được với một nhà cung cấp SAML thật.

## C. Bảo mật và tuân thủ

**Hiện có:** che bí mật khi nhận dữ liệu theo danh sách khóa chung của máy chủ, audit không sửa được cho thay đổi cấu hình, đăng nhập và xuất dữ liệu, webhook có chữ ký và chặn địa chỉ nội bộ, TLS cho console và ClickHouse, các header bảo mật. Bản phát hành đã có SBOM, provenance và chữ ký Cosign; CI chạy govulncheck và Dependabot.

- ↗ `ACCESS-06`, `ACCESS-07`: mở rộng và xuất audit, áp quy tắc che dữ liệu cho mọi đường đọc.
- [ ] **SEC-01** (P1) Mã hóa mọi chặng truyền: PostgreSQL `verify-full`, ClickHouse, Redis, OTLP. Từ chối khởi động ở chế độ production nếu một chặng không mã hóa. **Xong khi:** quét mạng không thấy cổng nào nhận kết nối không mã hóa.
- [ ] **SEC-02** (P1) Mã hóa khi lưu cho đĩa của hai kho dữ liệu và cho bản sao lưu. **Xong khi:** bản sao lưu lấy ra ngoài không đọc được nếu thiếu khóa.
- [ ] **SEC-03** (P1) Lấy bí mật từ kho bí mật (Vault hoặc KMS) thay cho biến môi trường, và xoay được khóa mã hóa webhook mà không dừng dịch vụ. **Xong khi:** xoay cả ba loại khóa trên stack thử mà không lỗi request nào.
- [ ] **SEC-04** (P1) Quy tắc che dữ liệu riêng từng dự án, có mẫu sẵn cho email, số điện thoại, số thẻ. **Xong khi:** dữ liệu mẫu nhạy cảm không xuất hiện ở log, Live Tail, webhook hay bản xuất.
- [ ] **SEC-05** (P1) Xóa dự án, environment và người dùng, kèm xóa telemetry tương ứng. Xóa dữ liệu của một người theo yêu cầu. **Xong khi:** sau khi xóa, không truy vấn nào ở hai kho còn trả về dữ liệu đó. Hiện chưa có thao tác xóa nào.
- [ ] **SEC-06** (P1) Ghi audit cho đăng nhập (thành công và thất bại), xem nội dung nhạy cảm, replay và xuất dữ liệu. Đẩy audit sang SIEM. **Xong khi:** SIEM nhận được sự kiện trong một phút, không sự kiện nào chứa bí mật. **Đã có:** đăng nhập, xuất dữ liệu, lọc và tải audit. **Còn:** xem nội dung nhạy cảm, replay, đẩy sang SIEM.
- [ ] **SEC-07** (P1) Thêm vào CI: quét lỗ hổng image, `npm audit`, quét bí mật lọt vào mã, quét giấy phép thư viện. **Xong khi:** CI chặn bản dựng có lỗ hổng mức cao chưa được chấp nhận.
- [ ] **SEC-08** (P1) Tệp `SECURITY.md`, kênh nhận báo cáo lỗ hổng và thời hạn vá theo mức độ. **Xong khi:** một báo cáo thử đi hết quy trình đúng hạn.
- [ ] **SEC-09** (P1) Mô hình mối đe dọa và kiểm thử xâm nhập độc lập, tập trung vào truy cập chéo dự án, webhook, replay và truy vấn ClickHouse. **Xong khi:** mọi phát hiện mức cao và nghiêm trọng đã được sửa và kiểm tra lại.
- [ ] **GOV-01** (P2) Thời hạn lưu riêng cho log, trace, metric, và giữ dữ liệu theo yêu cầu pháp lý. **Xong khi:** đặt log 7 ngày và trace 30 ngày trên cùng một dự án, dọn dẹp chạy đúng cả hai.
- [ ] **GOV-02** (P2) Tài liệu luồng dữ liệu: dữ liệu gì, lưu ở đâu, ai đọc được, đi ra ngoài qua đâu. **Xong khi:** bộ phận pháp chế dùng được tài liệu để trả lời bảng câu hỏi của khách hàng.
- [ ] **GOV-03** (P2) Bảng đối chiếu kiểm soát với chuẩn đã chọn và quy trình ứng cứu sự cố bảo mật. **Xong khi:** mỗi kiểm soát có người chịu trách nhiệm và bằng chứng.

## D. Vận hành và quy mô

**Hiện có:** `/metrics`, quy tắc cảnh báo, dashboard và [sổ tay xử lý sự cố](RUNBOOK.md), kiểm tra sống và sẵn sàng, ngân sách hàng đợi theo dự án, giới hạn truy vấn đồng thời, thời hạn lưu theo giờ, công cụ `loadgen`.

- ↗ `BASE-06`: dashboard và cảnh báo cho chính TracePilot. Đã có [quy tắc cảnh báo và dashboard](../README.md#monitor-tracepilot), còn diễn tập từng cảnh báo. `ONBOARD-01`: hướng dẫn xử lý tình huống.
- ↗ [Giảm điểm nghẽn](ROADMAP.md#3-reduce-the-measured-bottlenecks): lọc trace theo thời lượng, giới hạn số series metric.
- [ ] **OPS-01** (P0) Giám sát TracePilot từ một hệ thống bên ngoài nó. **Xong khi:** tắt hẳn TracePilot vẫn có cảnh báo tới đội trực. **Đã có:** [stack Prometheus, Alertmanager, Grafana](../deploy/monitoring/compose.yaml) với quy tắc `TracePilotDown`. **Còn:** chạy thử stack (chưa tải image) và nối kênh nhận tin.
- [ ] **OPS-02** (P0) Hướng dẫn xử lý cho: ClickHouse đầy đĩa, PostgreSQL mất kết nối, hàng đợi đầy, migration dở dang, lộ khóa. **Xong khi:** một người chưa quen hệ thống làm theo được trong buổi diễn tập. **Đã có:** [sổ tay](RUNBOOK.md) cho 8 tình huống; các bước mất kết nối, migration dở dang, khôi phục dữ liệu và đặt lại hai bước đã được chạy thật. **Còn:** một người khác làm theo.
- [ ] **OPS-03** (P1) Bảng tính dung lượng: CPU, RAM, đĩa theo GB mỗi ngày và số ngày lưu, cho ba cỡ triển khai. **Xong khi:** số dự tính lệch không quá 20% so với số đo của `BASE-04`.
- [ ] **CAP-01** (P1) Hạn mức theo dự án: bản ghi mỗi giây và GB mỗi ngày, báo trước khi chạm ngưỡng, từ chối bằng mã lỗi mà exporter hiểu. **Xong khi:** một dự án gửi quá hạn mức không làm dự án khác chậm đi.
- [ ] **CAP-02** (P2) Báo cáo sử dụng theo dự án và nhóm: dung lượng nhận, dung lượng lưu, số truy vấn. **Xong khi:** tổng các dự án khớp với số của ClickHouse trong sai số 2%.
- [ ] **CAP-03** (P2) Lấy mẫu trace ở Collector (giữ trace lỗi và chậm), console hiển thị tỷ lệ mẫu. **Xong khi:** số request và tỷ lệ lỗi trên Performance vẫn đúng khi lấy mẫu 10%.
- [ ] **CAP-04** (P2) Chuyển dữ liệu cũ sang kho đối tượng. **Xong khi:** truy vấn dữ liệu 30 ngày trước vẫn trả về trong ngưỡng đã định, chi phí lưu giảm theo số đo.
- [ ] **CAP-05** (P2) Giới hạn chi phí mỗi truy vấn theo người dùng (số byte đọc, thời gian). **Xong khi:** một truy vấn quá rộng bị dừng với thông báo rõ ràng và không ảnh hưởng người khác.

## E. Quy trình xử lý sự cố

**Hiện có:** sự cố và issue, phát hiện lệch so với mức thường, [quy tắc cảnh báo](FLOW.md#alert-rules) cho tỷ lệ lỗi, độ trễ và mất dữ liệu, webhook cho sự cố mở và đóng, gửi lại webhook, người phụ trách và ghi chú trên sự cố.

- ↗ `ALERT-01` đến `ALERT-04`: phiên bản quy tắc, trạng thái thiếu dữ liệu, gom nhóm, lịch bảo trì. `INC-01` đến `INC-03`: giao người, leo thang, lịch sử gửi. `SLO-01`: SLO và ngân sách lỗi. [M2](ROADMAP.md#m2-alerting-and-incident-operations)
- ↗ `UX-01`, `UX-07`: trang sự cố hợp nhất, bản nháp postmortem.
- [ ] **IR-01** (P1) Kênh thông báo dựng sẵn: Slack, Microsoft Teams, email, PagerDuty. Tin nhắn có tên quy tắc, giá trị, liên kết tới sự cố. **Xong khi:** mỗi kênh nhận được tin mở và tin đóng của cùng một sự cố.
- [ ] **IR-02** (P2) Tạo và đồng bộ ticket hai chiều với Jira hoặc ServiceNow. **Xong khi:** đóng ticket thì sự cố chuyển trạng thái, và ngược lại.
- [ ] **IR-03** (P2) Quy tắc cảnh báo trên log (số log khớp bộ lọc) và trên metric bất kỳ. **Xong khi:** xem thử và trạng thái hoạt động giống quy tắc hiện có.
- [ ] **IR-04** (P2) Định tuyến theo dịch vụ và mức độ: cảnh báo của dịch vụ nào tới đội đó. **Xong khi:** hai đội chỉ nhận cảnh báo của dịch vụ mình.
- [ ] **IR-05** (P2) Báo cáo vận hành: thời gian phát hiện, thời gian nhận xử lý, thời gian khắc phục, tỷ lệ cảnh báo có ích. **Xong khi:** số liệu khớp với lịch sử của mười sự cố kiểm tra tay.

## F. Sản phẩm cho nhiều đội

**Hiện có:** tra log, trace, topology, performance, metric; giao diện tiếng Anh; xuất log ra CSV và NDJSON; chưa có dashboard tự tạo.

- ↗ `UX-02`, `UX-03`, `UX-06`: danh mục dịch vụ có người phụ trách, lưu bộ lọc, đánh dấu lần deploy. [M3](ROADMAP.md#m3-investigation-and-onboarding)
- [ ] **PROD-01** (P2) Dashboard tự tạo từ metric, log và trace, chia sẻ theo dự án. **Xong khi:** một đội dựng được dashboard dịch vụ của mình mà không cần hỗ trợ.
- [ ] **PROD-02** (P2) Xuất log và trace ra CSV và JSON, có giới hạn kích thước và ghi audit. **Xong khi:** bản xuất tuân theo quy tắc che dữ liệu của `SEC-04`. **Đã có:** log. **Còn:** trace, và `SEC-04`.
- [ ] **PROD-03** (P2) Gợi ý giá trị khi lọc (dịch vụ, thuộc tính) và gom các log giống nhau. **Xong khi:** tìm được nhóm log lỗi nhiều nhất trong ba thao tác.
- [ ] **PROD-04** (P3) Giao diện tiếng Việt và tiếng Anh. **Xong khi:** không còn chuỗi nào viết cứng trong mã giao diện.
- [ ] **PROD-05** (P2) Đạt WCAG 2.1 mức AA cho các luồng chính. **Xong khi:** kiểm tra tự động và kiểm tra tay bằng bàn phím, trình đọc màn hình không còn lỗi chặn.
- [ ] **PROD-06** (P3) Terraform provider cho dự án, token, quy tắc cảnh báo và webhook. **Xong khi:** dựng lại toàn bộ cấu hình một dự án từ mã.

## G. Phát hành và hỗ trợ

**Hiện có:** giấy phép Apache-2.0, phiên bản theo SemVer, image có chữ ký, [gói cài đặt ngoại tuyến](../README.md#offline-release-bundle).

- [ ] **SUP-01** (P1) Chính sách phiên bản: nhật ký thay đổi, bản hỗ trợ dài hạn, thời hạn hỗ trợ, quy tắc tương thích của API và schema. **Xong khi:** mỗi bản phát hành có ghi chú nâng cấp và danh sách thay đổi phá vỡ tương thích.
- [ ] **SUP-02** (P1) Cam kết dịch vụ: mức độ sẵn sàng, phân loại yêu cầu hỗ trợ, thời gian phản hồi. **Xong khi:** có văn bản được hai bên chấp thuận và số đo để đối chiếu.
- [ ] **SUP-03** (P1) Tài liệu cho quản trị viên: cài đặt, kiến trúc tham chiếu, nâng cấp, sao lưu, xử lý lỗi. **Xong khi:** đội vận hành của khách hàng tự cài được trên môi trường của họ.
- [ ] **SUP-04** (P2) Cài đặt trong mạng cách ly: Helm chart và image chạy được không cần internet. **Xong khi:** cài và nâng cấp thành công trên cụm không có đường ra ngoài.
- [ ] **SUP-05** (P2) Tài liệu và công cụ chuyển dữ liệu khi đổi phiên bản lớn. **Xong khi:** nâng cấp qua hai phiên bản lớn trên bản sao dữ liệu thật không mất bản ghi.
