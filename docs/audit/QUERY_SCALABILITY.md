# TracePilot — Query, stability và capacity plan

Ngày 2026-12-13. Phân tích tĩnh dựa trên baseline `d680b84`; **chưa chạy EXPLAIN, system.query_log hoặc benchmark DB trong lượt audit này**. Các con số SLO phía dưới là mục tiêu đề nghị, không phải kết quả đo hay capacity đã cam kết. ID công việc: [Master Checklist](MASTER_CHECKLIST.md).

## Kết luận kỹ thuật

Tối ưu theo thứ tự: **đúng dữ liệu → admission/resource budget → đo query → sửa query đắt → cache/rollup có kiểm soát → scale**. Backend đã có nhiều giới hạn; không tăng queue/workers/pool đồng loạt để xử lý chậm. Việc đó chỉ đẩy nhiều công việc hơn xuống database.

## Đường query hiện tại và bottleneck có căn cứ

| Query / module | Implementation hiện tại | Điểm đắt hoặc giới hạn | Thay đổi ưu tiên / ID |
| --- | --- | --- | --- |
| Log list | `logs/logs.go:45`: keys trước, details sau; cursor `(occurred_at,event_id)`; page byte budget | Key storage `(project,environment,service,time,event)` thuận service-filter; global time sort chưa chắc dùng read-in-order. `FINAL` cần cho retry dedup | EXPLAIN service/all-service/search; thử time-first projection sau đo; giữ keyset/byte budget. TP-010 |
| Log substring search | `logs/log_filters.go:22`; DDL ngram index trên lowerUTF8(body) | `%term%`, term ngắn và granule không selective có thể đọc nhiều | Kiểm skip index thực tế với 1/2/3+ ký tự; hướng dẫn scope/time filter; không ép scan rộng trên interactive UI. TP-010/006 |
| Trace list thường | `traces/traces.go:45`: page matching IDs trước rồi summarize page | Hai query có scope/time bounds, tốt hơn summarize mọi trace; raw match vẫn GROUP BY trace ID trong window | Đo cardinality/window, không phá cursor `last_match`. TP-009 |
| Trace list duration/status | `traces/sql/traces_by_duration.sql` + `wholeTraceConditions` | Aggregate toàn bộ match rồi HAVING/LIMIT; LIMIT 100 không có nghĩa chỉ đọc 100 trace | Summary/index có late-arrival semantics nếu số đo xác nhận; raw fallback/reference để giữ đúng. TP-009 |
| Trace detail | `traces/traces.go:163`: bounds từ trace index rồi page span, `spanBlockRows=100` | Trace index vật lý có thể có retry duplicates; đọc bounds bằng aggregate vẫn đúng. Trace rất dài/nhiều span cần giữ pagination | Không tải toàn trace không giới hạn; đo 10k+ spans/trace và retention boundary. TP-009/019 |
| Services | `analytics/services.go:46`, `sql/list_services.sql` | Raw FINAL, `uniqExact(trace_id)`, GROUP BY service không top-N | Đo state memory; chỉ dùng approximate distinct khi API công bố sai số; có thể rollup tách distinct đúng semantics. TP-006/021 |
| Topology | `analytics/sql/list_topology.sql`: nhiều raw branches, self join theo hash trace/span, JSON links, group sets | Hash state và graph cardinality; filter UI tải full graph, limit chung không được áp cho node/edge | Bound nodes/edges + cờ truncated, cache scoped/singleflight; edge rollup chỉ sau kiểm retry/async/parent semantics. TP-008 |
| Request performance | `analytics/performance.go:29`, SQL GROUPING SETS; raw cho dirty/boundary minute, clean rollup cho window >=1h | Top-N cắt trong Go sau DB; endpoint cardinality phình state/response | Push top-N service/endpoint vào SQL, giữ toàn population cho summary/buckets; preaggregate endpoint chuẩn hóa. TP-007/021 |
| Metrics | `analytics/metric_points.go:29`, `sql/list_metric_points.sql` | Recent LIMIT chung, không series identity/range step; không phải full metrics query engine | Sửa series ID → discovery/range/step → typed aggregate/rate/histogram, budgets. TP-011/012 |
| Incident/issues browse | `db/queries/incidents.sql`, `issues.sql`; composite indexes; keyset | OR optional filters có thể cho generic plan kém; status/fingerprint query và hot incident row contention cần đo | EXPLAIN ANALYZE BUFFERS trên dữ liệu tạm; chỉ thêm index theo predicate thật; không mặc định N+1 vì đã có batch queries |
| Incident write | `incidents.sql`: fingerprint advisory locks thứ tự hash; event uniqueness; batch helpers | Error storm cùng fingerprint serializes có chủ đích; PG write latency nằm trên ACK lỗi | Đo lock wait/transaction time; batch update theo fingerprint, giữ occurrence/outbox idempotency. TP-016/019 |
| Outbox | `db/queries/outbox.sql`: partial due index, SKIP LOCKED, fenced attempt | Tốc độ claim tối đa Workers mỗi poll, hết batch mới poll tiếp; tenant noise có thể chiếm oldest work | Đo oldest pending age và throughput; drain bounded/adaptive polling khi cần, giữ fencing. TP-019/026 |
| Retention | `retention/retention.go:54`: kiểm unfinished mutation rồi lightweight DELETE; drop partition theo longest policy | Nhiều project có nhiều statements/mutations; xóa logical khác physical disk reclamation | Theo dõi `system.mutations`, disk, sweep duration; bounded housekeeping; kiểm policy locks trước tối ưu. TP-019/026 |
| Rollup/detection | Rollup tối đa 1000 minute/pass, refresh lặp trong 20s; lookback 8 ngày; detection <=4 scope đồng thời | Rollup backlog làm tăng raw fallback; detector latest window bỏ catch-up sau downtime | Lag/backlog metrics, recovery cursor; không lấy percentile trung bình từ các percentile. TP-018/019/026 |

`FINAL` hiện phục vụ ReplacingMergeTree dedup. **Không bỏ FINAL đại trà** và không tạo materialized view cộng dồn trực tiếp trên raw retry khi chưa chứng minh không đếm đôi. Span rollup hiện recompute từ raw FINAL cùng dirty marks là thiết kế có chủ đích cần bảo toàn.

## Resource budget và tính pool theo deployment

Giá trị mặc định từ `config/defaults.go` và `config/clickhouse.go`, không phải sizing production:

| Resource | Mặc định | Hệ quả |
| --- | --- | --- |
| API query gate | 4 request/process | Metadata và analytics dùng chung trừ log routes; TP-005 |
| API log gate | 8 request/process | Chưa có nghĩa 8 CH reads thực thi cùng lúc |
| ClickHouse pool | 8 connection/process | Query read slot `max(1, pool/4)` = 2; inserts/Exec dùng chung pool |
| PostgreSQL pool | max 20, min 2/process | Auth đọc user trước gate, ingestion error metadata, background jobs và API cùng dùng |
| Event queue | 4096 waiting + workers × batch slots | 2 worker ×1024 tạo tổng slot budget 6144; thêm byte budget 64 MiB |
| Metrics queue | Có pipeline/budget riêng | Không gộp 64 MiB của một pipeline thành toàn bộ memory process |
| OTLP admission | 32 requests/process; max body 4 MiB | Wire payload và decoded proto/maps/copies có thể dùng RAM nhiều hơn payload; không coi queue budget là RSS cap |
| Event batch | 1024, flush 200ms, timeout 5s, 3 attempts | Throughput phụ thuộc latency/payload/scope/failure mix, không chỉ batch size |
| Timeouts | API request 20s; PG statement 30s; API write 30s | Context sớm hơn có thể cancel DB; giới hạn interactive latency nên nhỏ hơn timeout cứng |

Budget toàn hệ thống phải thỏa:

```text
PG total connections = replicas × PG max pool + migration/admin/monitoring reserve
CH total connections = replicas × CH pool + other clients + operational reserve
CH read concurrency  = tổng read slot của replicas + background Exec/clients ngoài app
Memory envelope      = decoded requests + normalized copies + cả hai queue + query responses
                       + caches + workers + runtime overhead + headroom
In-flight requests   ≈ arrival rate × observed service time (chỉ ước tính ở steady state)
```

Config ClickHouse có check `3*workers+2 <= MaxConnections` (`config/clickhouse.go:97`). Tuy vậy worker event có thể xử lý nhiều scope và logs/spans song song; check cấu hình không thay measurement pool contention. Đừng nâng gate vượt khả năng DB rồi gọi đó là scale.

Áp memory/read/join/thread budgets ở profile database và query class, cùng hard deadline và giới hạn spill disk. Chọn giá trị theo RAM ClickHouse **sau khi trừ insert/merge/background reserve**, không theo RAM của container backend. `max_result_bytes` chỉ giới hạn output; state trung gian vẫn cần budget riêng. Các giới hạn và overflow semantics được mô tả trong [ClickHouse query complexity](https://clickhouse.com/docs/concepts/features/configuration/settings/query-complexity). Dùng overflow `throw` cho kết quả cần chính xác, không âm thầm `break`/`any` rồi coi result đầy đủ.

## Kế hoạch đo query có thể lặp lại

Thực hiện trên database tạm, với schema/index/config như deployment dự định. Không kết nối `.env` hoặc database production cho test này.

1. **Chốt workload:** logs/s, spans/s, points/s; số service/project/series; body p50/p95/p99; tỷ lệ lỗi; tỷ lệ retry; retention; người dùng/refresh/tab; window 15m/24h/7d/30d.
2. **Nạp lịch sử đại diện:** có các ngày/partition, endpoint/cardinality thật ở dạng synthetic; không chỉ gửi timestamp hiện tại trong vài giây. `loadgen` có `-prefill`, `-history`, `-projects`, `-read-window` nhưng shape mặc định chỉ vài service/operation, phải bổ sung generator fixture nếu cần cardinality lớn.
3. **Đo một query:** cold/warm cache, first/deep cursor, với/không service filter. Ghi SQL template ID, normalized filter, query ID, time range; tránh lưu credential/telemetry content vào log chẩn đoán.
4. **ClickHouse:** `EXPLAIN indexes = 1` và pipeline; thu query_log duration/read_rows/read_bytes/result_rows/result_bytes/memory_usage, selected parts/granules, CPU và disk metrics. So với row-count/reference query để phát hiện trả thiếu.
5. **PostgreSQL:** `EXPLAIN (ANALYZE, BUFFERS)` chỉ SELECT trên fixture; kiểm index scans, rows removed, sort spill, execution/plan time và optional-filter plans. Dùng pg_stat_statements nếu môi trường test bật. Theo dõi lock wait và pool acquire riêng.
6. **Tải hỗn hợp:** ingest + list + topology/performance + incident mutations + background rollup/retention/outbox. Thay đổi một cấu hình mỗi lần và lưu before/after.
7. **Chọn tối ưu bằng bằng chứng:** chỉ thêm index/projection/rollup/cache khi query-log chứng minh read/state giảm và write/storage cost hợp lý. Không có index nào mặc định bảo đảm query nhanh.

Đối với SELECT có `FINAL`, xác minh version ClickHouse thực dùng và schema thực tế; benchmark tối ưu trên 26.8 trước khi áp dụng lời khuyên cho version khác.

## Ma trận kiểm thử tải và reliability

Các lượt dưới là **test plan chưa chạy**. Chỉ cấp quyền fault-inject trên stack disposable; không chạy destructive drill trên production.

| Lượt | Thời lượng đề nghị | Load/data | Điều phải quan sát |
| --- | --- | --- | --- |
| Baseline | 10–15 phút | Tải pilot dự kiến, dữ liệu 24h và 7d | Offered/accepted/persisted/partial/retryable/drop, read p50/p95/p99, DB waits, RSS |
| Ramp | 10–15 phút mỗi bậc | 1×, 2×, 4×… đến khi vượt SLO | Điểm saturation, 429/503 có kiểm soát, không crash/OOM; ghi cả failed latency |
| Soak | 2 giờ ban đầu; dài hơn nếu retention/compaction cần | Tải sustainable đo được + headroom, churn labels | RSS/goroutine/queue/parts/mutation/outbox/detection lag không tăng vô hạn |
| Noisy neighbour | 30 phút | 1 project chiếm phần lớn volume, project khác traffic đều | Fairness, metadata latency, query/ingest quotas và disk pressure |
| High cardinality | Theo quy mô fixture | Nhiều endpoint/series/label-set, 24h/30d | Memory guards, top-N bounded, UI báo truncated/incomplete |
| DB latency/failure | Sau baseline | Fake DB chậm/lỗi ở từng write boundary; staging tạm outage có kiểm soát | ACK contract, retries, incident/telemetry reconciliation, control-plane availability |
| Recovery | Cho đến hết backlog | Restore/restart stack tạm sau fault | Event-ID accounting, dedup, backlog drain rate, freshness, pending deliveries |
| Two replica | 1–2 giờ | Round-robin API/ingest, cùng DB/cache | TP-003/013, total pools, rolling restart, leases, scoped fanout |

Rate limit API mặc định 120/phút/IP có thể trở thành bottleneck của chính load tool. Ghi lại override trong cấu hình test; không âm thầm vô hiệu hóa rate limit trên production. `loadgen` báo skipped khi hết client slot; skipped là offered load chưa gửi, không được tính như server xử lý thành công. Nó không thay thế Collector có persistent retry queue để xác minh delivery guarantees.

## Mục tiêu nghiệm thu đề nghị

Cần thống nhất workload và phần cứng trước khi coi các mục sau là release gate:

- Query logs/traces list p95 ≤1s; topology/performance 24h p95 ≤2s ở tải pilot. Đây phù hợp hướng đề nghị trong `docs/ROADMAP.md:72`, **chưa đạt/đo trong audit này**. Ghi thêm p99 và tỷ lệ lỗi.
- Tải bình thường: không reject ngoài policy đã công bố; overload: trả retryable trong thời gian hữu hạn, không OOM/crash, không để metadata bị analytics kéo sập.
- Acknowledged data phải xuất hiện sau consistency window đã chốt. Unacknowledged data có thể đã commit; retries phải dedup theo contract. Compare IDs, không chỉ compare tổng counter.
- Retry budget của exporter/Collector phải bao outage mục tiêu. Queue RAM không chịu được process crash; cân nhắc [Collector persistent storage](https://opentelemetry.io/docs/collector/resiliency/) và nêu rõ giới hạn disk/retry expiry trước khi thêm Kafka.
- Backup restore đạt RPO/RTO đã ký nhận; detection/rollup/outbox có freshness budget; khi thiếu evidence hoặc series bị cắt, UI hiển thị rõ.

## Các tối ưu chưa nên áp dụng trước đo

- Bỏ FINAL, chuyển exact distinct thành approximate, cộng raw MV hoặc lấy trung bình percentile: có thể đổi tính đúng.
- Cache dùng chung không chứa project/environment/retention/query version trong key: nguy cơ dữ liệu sai scope hoặc hết hạn vẫn lộ.
- Tăng queue bytes để chữa DB chậm: chỉ kéo dài chờ và tăng RSS.
- Kafka/sharding/microservices: chỉ thực hiện khi outage durability hoặc measured capacity yêu cầu, sau TP-016/019/020.
