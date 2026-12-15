# Lộ trình sản phẩm | 13/12/2026

Ưu tiên nhóm vận hành tự host cần trả lời nhanh “request nào chậm, phụ thuộc nào lỗi, có bao nhiêu người bị ảnh hưởng?”. Điểm khác biệt đề xuất là từ một incident có thể truy ngược đến bằng chứng còn trong retention, xem mức đầy đủ của dữ liệu và tái hiện có kiểm soát. Khi thiếu dữ liệu, hiển thị rõ phần không xác định. Đo thời gian từ mở incident tới trace liên quan, tỷ lệ liên kết còn truy cập được và số cảnh báo trùng mỗi episode trước khi đầu tư AI.

## Những mẫu nên học

- [SigNoz Metrics](https://signoz.io/docs/metrics-management/overview/) dẫn từ trace đến chỉ số APM. Dùng span minutes hiện hữu để xây màn hình route và exemplar, kiểm tra sai lệch do sampling.
- [Sentry Project Settings](https://docs.sentry.io/api/projects/update-a-project/) cho phép điều chỉnh grouping và scrubbing. Ưu tiên xem trước tác động của thay đổi fingerprint trên tập lỗi cũ.
- [Grafana SLO](https://grafana.com/docs/plugins/grafana-slo-app/latest/introduction/) dùng error budget và burn rate. Đợi khi mẫu số, cửa sổ trễ và khoảng thiếu đã có hợp đồng rõ.
- [Datadog Observability Pipelines](https://docs.datadoghq.com/observability_pipelines/) quản lý xử lý và định tuyến dữ liệu trước đích. Với TracePilot, bắt đầu bằng cấu hình Collector theo ngân sách và báo cáo byte theo project.

## Thứ tự đầu tư

Độ khó S/M/L/XL tương ứng một module, nhiều module, thay đổi mô hình dữ liệu hoặc nhiều hệ thống. Chi phí là vận hành tăng thêm tương đối. Phase là thời điểm sớm nhất nên bắt đầu, không cam kết ngày phát hành.

|Phase|Năng lực và giá trị|Khó|Cần có trước|Chi phí và quyết định|
|---|---|---|---|---|
|0|Critical fixes & stabilization, tránh lặp thao tác và mất bằng chứng|L|Fixture hai DB và hợp đồng retry|Vừa, chặn phát hành|
|1|Production hardening & codebase cleanup, bản tự host có thể khôi phục|L|Gate 0, môi trường cô lập|Vừa, bắt buộc|
|2|Performance & scalability, dự báo tải|L|Đo baseline đồng thời đọc và ghi|Vừa, đo trước đổi schema|
|2|Cost & usage, biết project gây tăng đĩa hay cardinality|M|Đếm byte nén, series, thời gian lưu|Thấp nếu aggregate theo giờ, trước billing|
|3|APM, từ p95 route đến trace mẫu|M|Rollup đúng và route chuẩn hóa|Vừa, ưu tiên đầu|
|3|Service dependency map, khoanh vùng upstream|M|Graph có giới hạn và sampling metadata|Vừa, theo sau APM|
|3|Error tracking, nhận ra regression theo release|M|Issue grouping, release tag, scrubbing|Thấp, cùng luồng điều tra|
|3|SLI/SLO và error budget, định lượng ảnh hưởng|L|Counter reset, good/total và no-data|Vừa, chỉ mở cho route đủ mẫu|
|3|Intelligent alerting, giảm nhiễu bằng burn rate và silence|L|SLO, dedup, outbox, lịch trực|Vừa, thử shadow trước khi gửi|
|3|Infrastructure monitoring, liên hệ host với service|M|OTel host metrics và resource mapping|Cao do series, dùng preset tùy chọn|
|3|SDK, integrations và plugins, giảm thời gian onboarding|M|OTLP contract, webhook versioned|Thấp cho ví dụ SDK và adapter, hoãn chạy plugin trong process|
|4|Root cause analysis, xếp hạng giả thuyết|L|Timeline, dependencies và thay đổi release|Vừa, bắt đầu bằng quy tắc dễ kiểm tra|
|4|Anomaly detection, phát hiện lệch theo mùa|L|Baseline theo tenant và ground truth|Cao, chỉ bật khi giảm false positive|
|4|AI incident investigation, tóm tắt kèm nguồn|L|RCA, redaction, quyền đọc và bộ đánh giá|Cao, giới hạn token và opt-in|
|4|Incident automation & workflow, giao việc có kiểm soát|L|Duyệt thao tác, audit, idempotency|Vừa, dry run và kill switch|
|5|Enterprise security & administration, tổ chức nhiều nhóm|XL|SSO, SCIM, policy, quota, HA|Cao, bắt buộc trước SaaS đa tenant không tin cậy|
|5|RUM, liên kết trình duyệt đến backend|XL|Consent, SDK, sampling, PII policy|Cao, chỉ thử khi có khách hàng cần|
|5|Synthetic monitoring, đo từ bên ngoài|L|Probe cô lập và kiểm soát egress|Cao, nhận kết quả OTLP từ probe ngoài trước|

SaaS chỉ mở sau khi kiểm chứng giới hạn chi phí và phục hồi riêng từng tenant. Nếu nhu cầu dừng ở self-hosted, duy trì bản đơn giản qua phase 3 và chỉ thêm tích hợp theo số lần sử dụng. Xem [kế hoạch và cổng nghiệm thu](IMPLEMENTATION_PLAN.md).
