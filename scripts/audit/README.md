# Đối soát sự kiện lỗi theo project và environment

Hai truy vấn chỉ đọc dành cho người vận hành có quyền ở cả hai kho. Dùng cùng project UUID, environment UUID và khoảng UTC [start, stop) tính bằng giây Unix. Chọn khoảng đã qua thời gian retry và còn nằm trong retention của cả hai kho. Mỗi lần nên bắt đầu với một phút. Dùng tài khoản read-only, profile kết nối cục bộ có TLS và thư mục mới có quyền truy cập hạn chế. Không đặt mật khẩu trên dòng lệnh.

Ví dụ chạy bằng Bash với biến project, environment, start, stop, ch_database và PGSERVICE đã đặt. Cấu hình clickhouse-client phải trỏ tới cluster cần kiểm tra.

```bash
set -euo pipefail
umask 077
export LC_ALL=C
: "${project:?}" "${environment:?}" "${start:?}" "${stop:?}" "${ch_database:?}" "${PGSERVICE:?}"
test "$start" -lt "$stop"
report=$(mktemp -d)
clickhouse-client --database "$ch_database" --param_project="$project" --param_environment="$environment" \
  --param_start="$start" --param_stop="$stop" < scripts/audit/clickhouse-failures.sql > "$report/ch.tsv"
psql -X -qAt -v ON_ERROR_STOP=1 -v project="$project" -v environment="$environment" \
  -v start="$start" -v stop="$stop" -f scripts/audit/postgres-links.sql > "$report/pg.tsv"
join -a 1 -a 2 -e 0 -o 0,1.2,1.3,1.4,2.2 "$report/ch.tsv" "$report/pg.tsv" |
  awk '$2 != 1 || $4 != 1 || $5 != 1' > "$report/review.txt"
wc -l "$report"/*
```

Các cột trong review.txt lần lượt là event ID, có raw, có dấu hiệu lỗi trực tiếp, có failure và số link PostgreSQL. Thiếu raw có thể do retention. Có raw và failure nhưng thiếu link có thể do gián đoạn trước commit. Nhiều link cần kiểm tra quy tắc grouping. So lại hai lần sau thời gian trễ vì không có snapshot phân tán.

Phép quét nhóm theo ID để bỏ bản sao vật lý chưa merge. Dấu hiệu trực tiếp chỉ gồm span ERROR và log severity từ 17 hoặc text chứa ERROR/FATAL. Không thể dựng lại đầy đủ HTTP status hay exception đã được normalizer suy ra từ raw bằng phép lọc này. Dòng thiếu cả failure và link có thể bị bỏ sót. Không dùng báo cáo để tự ghi bù. Nếu timeout hoặc vượt budget, bỏ kết quả dở và chia nhỏ khoảng. Không gửi ID hoặc báo cáo ra ngoài phạm vi project.
