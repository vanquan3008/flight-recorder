# Sổ tay xử lý sự cố vận hành

[Mất kết nối cơ sở dữ liệu](#1-mất-kết-nối-cơ-sở-dữ-liệu) · [ClickHouse đầy đĩa](#2-clickhouse-đầy-đĩa) · [Hàng đợi đầy](#3-hàng-đợi-nhận-dữ-liệu-đầy) · [Migration dở dang](#4-migration-dở-dang) · [Lộ khóa](#5-lộ-khóa) · [Sao lưu ngừng](#6-sao-lưu-ngừng) · [Khôi phục dữ liệu](#7-khôi-phục-dữ-liệu) · [Webhook hỏng](#8-webhook-hỏng-hàng-loạt)

Mỗi mục ứng với một cảnh báo trong [alerts.yaml](../deploy/monitoring/alerts.yaml). Làm theo thứ tự: **xác nhận**, **xử lý**, **kiểm tra lại**. Các lệnh dùng [stack production](../deploy/compose.yaml); đổi tên dịch vụ nếu bạn triển khai khác.

Hai lệnh dùng ở mọi mục:

```bash
curl -s http://127.0.0.1:8080/health/ready            # 200 là cả hai kho trả lời, 503 là có kho hỏng
docker compose -f deploy/compose.yaml logs --since 10m tracepilot | grep '"level":"ERROR"' | tail -20
```

Mỗi dòng lỗi có `request_id`. Người dùng thấy cùng mã đó trong thông báo lỗi của console, nên có thể tìm đúng dòng.

## 1. Mất kết nối cơ sở dữ liệu

**Cảnh báo:** `TracePilotDatabaseUnavailable`, `TracePilotStorageErrors`.

**Điều gì đang xảy ra.** Backend trả 503 cho bên gửi và không nhận thêm. Dữ liệu đã báo nhận thì đã nằm trong kho. Bên gửi tự thử lại: SDK giữ được khoảng một phút, [Collector có hàng đợi trên đĩa](../README.md#collector-with-a-disk-queue) giữ được lâu hơn nhiều.

**Xác nhận.** Xem kho nào hỏng trong log lỗi (`clickhouse` hay `postgres`), rồi thử kết nối từ chính máy chạy backend.

```bash
pg_isready -d "$TRACEPILOT_DATABASE_URL"
clickhouse-client --host <host> --secure --query "SELECT 1"
```

**Xử lý.** Sửa kho dữ liệu hoặc đường mạng. Không cần khởi động lại backend: nó tự nối lại.

**Kiểm tra lại.** `/health/ready` trả 200 trên **từng** bản backend, và `tracepilot_event_storage_errors_total` ngừng tăng. Trong diễn tập, 3.500 log gửi qua 15 giây ClickHouse treo, 15 giây PostgreSQL treo và một lần backend bị tắt ngang đều tới đủ, không trùng.

## 2. ClickHouse đầy đĩa

**Cảnh báo:** `TracePilotStorageErrors`, `TracePilotRetentionFailing`.

**Xác nhận.**

```sql
SELECT name, formatReadableSize(free_space) AS free, formatReadableSize(total_space) AS total FROM system.disks;
SELECT table, formatReadableSize(sum(bytes_on_disk)) AS size, min(partition) AS oldest FROM system.parts
WHERE active AND database = 'tracepilot' GROUP BY table ORDER BY sum(bytes_on_disk) DESC;
```

**Xử lý, theo thứ tự ít rủi ro trước.**

1. Thêm dung lượng đĩa nếu làm được ngay.
2. Giảm thời hạn lưu của dự án lớn nhất ở **Settings → Projects → Data retention**. Lượt dọn chạy mỗi giờ (`TRACEPILOT_STORAGE_RETENTION_CHECK_INTERVAL`).
3. Khi ClickHouse không còn chỗ để tự dọn, xóa partition cũ nhất bằng tay. **Dữ liệu trong đó mất hẳn.**

   ```sql
   ALTER TABLE tracepilot.tracepilot_log_records DROP PARTITION '<oldest>';
   ```

**Kiểm tra lại.** Đĩa còn trống trên 20%, lỗi ghi ngừng tăng. Sau đó đặt cảnh báo dung lượng đĩa ở hệ thống giám sát hạ tầng: TracePilot không đo được đĩa của ClickHouse.

## 3. Hàng đợi nhận dữ liệu đầy

**Cảnh báo:** `TracePilotIngestionSaturated`.

**Điều gì đang xảy ra.** Dữ liệu tới nhanh hơn tốc độ ghi vào ClickHouse. Bên gửi nhận 503 hoặc 429 và thử lại, chưa mất gì. Kéo dài thì hàng đợi của bên gửi tràn và mất dữ liệu.

**Xác nhận.** Mở dashboard, xem ba biểu đồ: **Ingestion queue**, **ClickHouse operation time** và **Records stored per second** theo từng loại.

**Xử lý.**

- ClickHouse ghi chậm (p95 của `insert` tăng): xem tải và đĩa của ClickHouse trước. Thêm worker không giúp gì.
- ClickHouse vẫn nhanh: tăng `TRACEPILOT_QUEUE_WORKERS`. Mỗi worker cần thêm hai kết nối PostgreSQL trong `TRACEPILOT_DATABASE_MAX_CONNECTIONS`.
- Một dự án gửi đột biến: tìm dự án đó bằng truy vấn dưới đây, rồi thu hồi hoặc xoay token của nó trong **Settings → Ingest tokens**.

  ```sql
  SELECT project_id, count() AS logs FROM tracepilot.tracepilot_log_records
  WHERE occurred_at > now() - INTERVAL 10 MINUTE GROUP BY project_id ORDER BY logs DESC LIMIT 5;
  ```

**Kiểm tra lại.** `tracepilot_ingestion_admission_timeouts_total` ngừng tăng và hàng đợi về gần 0.

## 4. Migration dở dang

**Dấu hiệu:** backend không khởi động, log ghi `dirty`.

**Xác nhận.**

```bash
docker compose -f deploy/compose.yaml run --rm migrate-postgres migrate postgres status
docker compose -f deploy/compose.yaml run --rm migrate-clickhouse migrate clickhouse status
```

**Xử lý.** Không sửa bảng nhật ký khi chưa biết câu lệnh nào đã chạy.

- **PostgreSQL:** lệnh `up` từ chối chạy lại và báo `Dirty database version N`. Đọc lỗi của lần chạy hỏng để biết nguyên nhân (ví dụ một bảng trùng tên) và sửa nó. Migration hỏng đã được hoàn tác, nên đưa nhật ký về phiên bản trước rồi chạy lại:

  ```sql
  SELECT version, dirty FROM schema_migrations;                      -- N, true
  UPDATE schema_migrations SET version = <N - 1>, dirty = false;
  ```

  Các bước này đã được diễn tập với migration `000015`. Với migration nhiều câu lệnh không nằm trong `BEGIN ... COMMIT`, kiểm tra từng câu đã chạy tới đâu trước khi sửa nhật ký.
- **ClickHouse:** không có giao dịch. So schema thật với tệp migration của phiên bản đang dở. Nếu không chắc, [khôi phục từ bản sao lưu](#7-khôi-phục-dữ-liệu) rồi chạy lại. Chi tiết ở [README](../README.md#updates-and-recovery).

**Kiểm tra lại.** Cả hai lệnh `status` báo `dirty: false`, `pending: []`.

## 5. Lộ khóa

Làm ngay, điều tra sau. Mọi thao tác dưới đây đều được ghi vào **Settings → Audit**.

| Khóa bị lộ | Xử lý | Hệ quả |
| --- | --- | --- |
| Token gửi dữ liệu của một ứng dụng | **Settings → Ingest tokens → Rotate**, chọn "at once", đặt giá trị mới vào ứng dụng, rồi **Revoke** token cũ | Bản backend khác còn nhận token cũ tối đa 30 giây |
| Mật khẩu một người | Quản trị viên đặt mật khẩu tạm ở **Settings → Accounts** | Mọi phiên của người đó bị đăng xuất ngay |
| `TRACEPILOT_AUTH_JWT_SECRET` | Tạo khóa mới, khởi động lại mọi bản backend. **Không** đặt khóa cũ vào `TRACEPILOT_AUTH_PREVIOUS_JWT_SECRET` | Mọi người phải đăng nhập lại. Ai đã bật đăng nhập hai bước phải được đặt lại rồi bật lại, vì khóa bí mật của họ được mã hóa bằng khóa cũ |
| Điện thoại có ứng dụng xác thực | Người đó đăng nhập bằng một mã dự phòng. Hết mã thì quản trị viên bấm **Settings → Accounts → Reset two-step** | Tài khoản đăng nhập chỉ bằng mật khẩu cho tới khi bật lại |
| Mật khẩu của người đã bật hai bước (thấy nhiều dòng `Sign-in refused` có `reason=second_factor`) | Có người biết mật khẩu và đang đoán mã. Đặt mật khẩu tạm cho tài khoản đó ngay | Sau 5 mã sai liên tiếp, bước hai bị khóa 15 phút, nên chủ tài khoản cũng không vào được trong lúc đó |
| `TRACEPILOT_AUTH_INGEST_JWT_SECRET` | Tạo khóa mới, khởi động lại, rồi tạo lại **mọi** token gửi dữ liệu | Ứng dụng ngừng gửi được cho tới khi có token mới |
| Bí mật ký của webhook | **Settings → Webhooks → Rotate secret**, cập nhật bên nhận | Bên nhận từ chối tin cho tới khi cập nhật |
| `TRACEPILOT_HTTP_METRICS_TOKEN` | Đổi giá trị ở backend và ở Prometheus | Mất số đo trong lúc đổi |

Biến `PREVIOUS_*` chỉ dùng khi xoay khóa định kỳ, vì nó giữ cho khóa cũ còn hiệu lực.

**Quản trị viên duy nhất mất cả điện thoại lẫn mã dự phòng.** Không ai khác đặt lại được cho họ, nên phải sửa trong PostgreSQL. Sau đó họ đăng nhập bằng mật khẩu và bật lại hai bước.

```sql
BEGIN;
DELETE FROM mfa_recovery_codes WHERE user_id = (SELECT id FROM users WHERE email = '<email>');
UPDATE users SET totp_secret = NULL, totp_enabled_at = NULL, totp_last_step = 0 WHERE email = '<email>';
COMMIT;
```

Thao tác này không qua API nên không có dòng audit: ghi lại ai đã làm và vì sao.

**Đăng nhập báo `MFA_RESET_REQUIRED`.** Khóa ký đã đổi mà không giữ khóa cũ, nên không kiểm được mã của tài khoản đó. Người dùng vào bằng một mã dự phòng, hoặc quản trị viên bấm **Reset two-step** rồi họ bật lại.

Sau đó lọc audit theo thời gian nghi ngờ: **Settings → Platform audit → Sign-ins** để xem ai đăng nhập từ đâu, và **Audit → Log exports** để xem dữ liệu nào đã bị tải ra.

## 6. Sao lưu ngừng

**Cảnh báo:** `TracePilotBackupNotReporting`, `TracePilotWALBackupStalled`, `TracePilotClickHouseBackupStale`, `TracePilotFullBackupStale`.

**Xác nhận.** Có ba dịch vụ: `wal` nhận thay đổi của PostgreSQL, `postgres` và `clickhouse` sao lưu theo lịch.

```bash
docker compose -f deploy/backup/compose.yaml ps
docker compose -f deploy/backup/compose.yaml logs --tail 30
```

**Xử lý.** Đọc log theo từng dòng dưới đây, sửa nguyên nhân rồi `up -d` lại.

| Dòng trong log | Nghĩa là | Làm gì |
| --- | --- | --- |
| `PostgreSQL backup FAILED` | Lỗi của `pg_basebackup` nằm ngay phía trên | Thường là hết chỗ ở nơi lưu, sai mật khẩu hoặc mất mạng |
| `ClickHouse: Code: …` rồi `ClickHouse backup FAILED` | ClickHouse từ chối hoặc sao lưu hỏng; dòng đầu là lỗi của ClickHouse | Sửa theo lỗi đó. Nếu là `BACKUP_NOT_FOUND`, bản đầy đủ đã bị xóa khỏi nơi lưu; lượt sau tự sao lưu đầy đủ lại |
| `… backup is not reported yet; it will be retried` | Sao lưu đã xong nhưng chưa ghi được vào PostgreSQL | Không cần làm gì với bản sao lưu; kiểm tra kết nối và quyền trên bảng `backup_heartbeats` |
| `slot … is missing on the server …` | Chuỗi thay đổi bị đứt. Bản cũ đã được cất vào `previous/`, bản sao lưu gốc mới đang chạy | Tìm xem ai đã xóa slot. Dữ liệu giữa hai chuỗi không khôi phục được tới từng giây |
| `the WAL stream stopped` | Dịch vụ `wal` mất kết nối; nó tự khởi động lại | Nếu lặp lại, xem log của PostgreSQL |

Riêng `TracePilotWALBackupStalled` cần làm trong ngày: PostgreSQL giữ lại mọi thay đổi chưa được sao lưu, nên **đĩa của PostgreSQL sẽ đầy**. Xem lượng đang giữ:

```sql
SELECT slot_name, active, pg_size_pretty(pg_wal_lsn_diff(pg_current_wal_lsn(), restart_lsn)) AS kept FROM pg_replication_slots;
```

**Kiểm tra lại.** Biểu đồ **Age of the newest backup** về mức thường: `wal` dưới một phút, `increment` dưới 15 phút. Sau đó chạy [bài diễn tập khôi phục](../deploy/backup/README.md#check-that-a-restore-works).

## 7. Khôi phục dữ liệu

Dùng khi mất đĩa, hoặc khi cần quay về trước một thao tác sai. Các lệnh nằm ở [hướng dẫn sao lưu](../deploy/backup/README.md#restore).

1. Dừng nhận dữ liệu: `docker compose -f deploy/compose.yaml stop tracepilot-console tracepilot`. Collector giữ dữ liệu trong lúc này.
2. Khôi phục PostgreSQL. Với thao tác sai, chọn thời điểm **ngay trước** thao tác đó, giờ UTC.
3. Chỉ khôi phục ClickHouse khi chính ClickHouse mất dữ liệu. Sửa một thao tác sai trong PostgreSQL thì không cần, và khôi phục ClickHouse sẽ làm mất dữ liệu từ bản sao lưu gần nhất tới giờ.
4. Chạy hai lệnh `migrate ... status`, rồi khởi động lại stack và xem `/health/ready`.
5. Mở một trace và một sự cố gần đây để xem dữ liệu.
6. Khởi động lại tác vụ sao lưu. Máy chủ vừa khôi phục không còn slot, nên dịch vụ `wal` tự cất các bản cũ vào `previous/` và bắt đầu chuỗi mới bằng một bản sao lưu gốc. Xem log để chắc bản đó đã xong.

Lệnh khôi phục từ chối chạy khi chuỗi thay đổi đã lưu có khoảng trống (`WAL is missing before segment …`). Nếu bỏ qua, PostgreSQL sẽ mở cơ sở dữ liệu ngay tại khoảng trống mà không báo lỗi, và thiếu mọi thay đổi phía sau.

Hai kho không được sao lưu cùng một khoảnh khắc. Sau khi khôi phục ClickHouse, một sự cố có thể trỏ tới dữ liệu mới hơn ClickHouse đang có, và khi đó chỉ hiện thông tin chung.

## 8. Webhook hỏng hàng loạt

**Cảnh báo:** `TracePilotWebhooksFailing`.

**Xác nhận.** **Settings → Webhooks → Deliveries**, lọc `failed`, đọc cột **Last error**.

**Xử lý.** Sửa phía nhận (địa chỉ, chứng chỉ, giới hạn tần suất), bấm **Send test**, rồi **Send again** trên từng tin đã hỏng. Tin gửi lại giữ nguyên mã, nên bên nhận bỏ qua được tin đã xử lý.

## Sau mỗi sự cố

Ghi lại thời điểm phát hiện, nguyên nhân, việc đã làm và việc cần sửa để không lặp lại. Nếu sổ tay này thiếu hoặc sai ở bước nào, sửa ngay trong cùng thay đổi.
