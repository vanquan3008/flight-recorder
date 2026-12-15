# Kế hoạch triển khai và xét duyệt

Sử dụng [sổ A01–A12](AUDIT_FINDINGS.md) làm tiêu chí nghiệm thu và [C01](CODEBASE_CLEANUP.md) làm phạm vi cleanup đã làm. Mỗi dòng dưới đây là một nhóm PR có thể kiểm chứng độc lập. Owner là vai trò đề xuất. Mọi thay đổi dữ liệu, API, kiến trúc và quy tắc nghiệp vụ cần review trước khi triển khai.

## Phase 0 · Critical fixes & stabilization

[Nhật ký Phase 0](PHASE_0.md) ghi kết quả kiểm thử và các mục còn mở.

|Thứ tự và owner|Việc cần làm|Điều kiện qua và phương án dừng|
|---|---|---|
|0.1 QA + SRE · A12|Cố định SHA và diff gồm PG 000011, sqlc và console tương ứng. Dùng runner Linux sạch, PG 17 và CH 26.8 disposable. Chạy npm ci, kiểm tra frontend, sqlc-check trên bản sao sạch, staticcheck, vet, vuln, build hai image, race với TRACEPILOT_INTEGRATION_TEST=1 và TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1, Playwright.|Không skip ngoài danh sách duyệt. Test cài mới và upgrade từ PG 10/CH 14, thêm fixture CH trước 10 cho swap/copy, kiểm đếm trước drop. Nếu thất bại thì chặn publish, giữ artifact và snapshot.|
|0.2 Security + Go · A03|Chốt SLA thu hồi. Test hai replica, đọc/ghi, ingest token, stream, đổi role và vô hiệu user. Kiểm tra session lifetime, refresh lỗi sau chuẩn bị, cookie qua proxy và thay key.|Không có truy cập ngoài scope. Nếu không đạt thời hạn, bỏ cache cấp quyền nhạy cảm theo policy đã duyệt và đo lại pool.|
|0.3 Go + SRE · A01, A02|Tạo fixture ID cố định, fault sau raw, failure, trước PG commit và sau commit trước ACK. Kiểm đếm cả retries. Viết truy vấn đối soát read-only trước, review job sửa sau. Thử Collector có spool với đầy đĩa và restart.|Báo cáo đủ ID theo trạng thái, zero mất ACK và zero side effect trùng trong fixture. Nếu không hội tụ, tắt repair và giữ dữ liệu để điều tra.|
|0.4 Go + UI · A10|Test client cũ và mới với Idempotency-Key, GET/HEAD, POST thiếu key, xung đột hash và reload. Mô phỏng downstream thành công nhưng PG completion timeout. Dùng webhook sink cục bộ lưu delivery ID.|Không gửi lại mù. Khi chưa chốt compatibility và trạng thái unknown, tắt replay cho pilot. Không rollback bằng cách drop command_hash.|

## Phase 1 · Production hardening & codebase cleanup

1. **Backend, A04**. Sau 0.3, review checkpoint, khóa và thứ tự xử lý late evidence. So hai detector chạy liên tục và có gián đoạn trên cùng fixture. Chạy shadow trước, tắt catch-up nếu phát sinh trùng.
2. **SRE, A11**. Chủ dịch vụ duyệt RPO/RTO. Lưu mốc UTC, version, backup PG và CH, cấu hình và tham chiếu khóa. Restore vào mạng tách biệt, khóa outbound, đối chiếu tenant, counts, links, retention và job pending trước khi bật worker. Đo thời gian từ sự cố đến đọc/ghi bình thường và tuổi bản ghi phục hồi cuối cùng. Nếu lệch, giữ cụm gốc và điều tra.
3. **UI + Go, A05**. Công bố live preview, cảnh báo gap và stale, thêm incident resync. Test chậm, offline, đổi scope và token. Có thể dừng SSE và dùng refresh thủ công khi suy giảm.
4. **Maintainer, C01**. Review diff ba file, kiểm tra size, format, catalog, contract và release notes. Theo dõi ACK error, queue age/bytes, pool wait, lag rollup/detection, outbox lâu nhất và số orphan. Gắn runbook, người trực và test cảnh báo với sink giả.

## Phase 2 · Performance & scalability

- **SRE + Data, A09 trước A07/A08**. Chạy [ma trận tải](TARGET_ARCHITECTURE.md), lưu profile CPU, heap, goroutine, block, mutex trước tải và sau drain. Chốt throughput và latency mục tiêu trước phép đo nghiệm thu. Đo đơn máy, hai máy và khi mất một máy. Kiểm tra quota, fairness, lease và cache khi đổi replica.
- **Data + UI**. Ưu tiên cap graph, kiểm tra trace summary và log pruning. Mỗi tối ưu có raw reference, replay dataset cũ và so chi phí ghi. Thử projection ở bản sao, canary đọc song song và chuyển lại query cũ nếu sai kết quả.
- **Gate production**. Xét lại sau 0–2 cho đúng mô hình triển khai. Bắt buộc race/integration, phục hồi, isolation và SLO tải đạt. Nếu chỉ duyệt một replica phải ghi rõ downtime được chấp nhận và phạm vi live. A06 phải được giới hạn rõ ở raw preview nếu chưa hoàn tất.

## Phase 3 · Observability feature expansion

**Product + UI + Data**. A06 bắt đầu bằng nhãn raw, sau đó duyệt contract bổ sung cho range/step, histogram và exemplar. Giữ endpoint cũ. Tiếp theo route APM → graph → issue regression → SLI/SLO → cảnh báo burn rate. So golden dataset có counter reset, no-data, late arrival và sampling. Chỉ bật cảnh báo sau giai đoạn shadow. Đo thời gian tìm bằng chứng trước và sau.

## Phase 4 · AI intelligence & incident automation

**Product + Security**. Tạo tập incident đã khử dữ liệu nhạy cảm, đánh giá RCA theo evidence đúng tenant. So với quy tắc hiện tại về tỷ lệ kết luận có nguồn, false positive, chi phí mỗi incident. Sau review mới thử model opt-in, read-only, không chuyển raw ra ngoài mặc định. Workflow ghi cần dry run, người duyệt, giới hạn quyền, idempotency và audit. Dừng tích hợp khi vi phạm scope hoặc ngân sách.

## Phase 5 · Enterprise & SaaS readiness

**Platform + Security + SRE**. SSO/SCIM, audit export, policy, quota và usage ledger trước billing. Kiểm thử offboarding, restore tenant riêng, xóa dữ liệu qua các tầng, DR và noisy neighbor trước onboarding tenant không tin cậy. Mở theo cohort, dừng tenant mới khi vượt SLO. RUM và synthetic chỉ sau đánh giá nhu cầu và chi phí trong [roadmap](PRODUCT_ROADMAP.md).

Mỗi gate lưu SHA, configuration đã che secret, dataset, câu lệnh, exit code, log, kết quả so sánh, chủ sở hữu và quyết định rollback. Không sửa migration đã phát hành. Với schema dùng mở rộng tương thích, backfill kiểm đếm rồi mới tách PR loại bỏ sau giai đoạn hỗ trợ phiên bản cũ.
