# TracePilot — Master checklist

Ngày 2026-12-13; baseline `d680b84533944005a64f0575a0652705dde630bf`. Đây là nguồn theo dõi tập trung. Mỗi ID chỉ có một finding; các báo cáo khác tham chiếu ID này.

**Loại bằng chứng:** CONFIRMED = hành vi xác nhận từ implementation hoặc kết quả chạy; RISK = failure mode có căn cứ, chưa tái hiện ở runtime; GAP = năng lực cần bổ sung; UNVERIFIED = có implementation/tài liệu nhưng chưa qualification. Status ban đầu `OPEN`; không đóng chỉ bằng sửa code, phải đạt acceptance và test plan. Severity tách biệt Priority. P0 chưa có finding xác nhận. Complexity XS/S/M/L/XL là cỡ tương đối, không phải cam kết ngày công.

## Checklist triển khai

Tất cả hạng mục đang **OPEN** tại baseline audit 2026-12-13. Đây là checklist thao tác của các finding chi tiết bên dưới; chỉ tick sau khi đạt Acceptance Criteria và đính kèm commit/test evidence. Khi tick, cập nhật Status của cùng ID; không dùng checkbox để xác nhận một phần chưa kiểm chứng.

### P1 — Correctness, security và release gates

- [ ] [TP-001](#tp-001) — Đồng bộ TTL cookie và phiên database.
- [ ] [TP-002](#tp-002) — Bảo toàn khả năng phục hồi khi refresh rotation gặp lỗi.
- [ ] [TP-003](#tp-003) — Thu hồi role/token xuyên replica trong SLA đã chốt.
- [ ] [TP-004](#tp-004) — Giới hạn concurrency trước bước xác thực dùng database.
- [ ] [TP-005](#tp-005) — Tách ngân sách metadata khỏi telemetry analytics.
- [ ] [TP-006](#tp-006) — Áp ClickHouse memory/read/join/thread budgets.
- [ ] [TP-011](#tp-011) — Giữ đúng series identity từ metrics API tới chart.
- [ ] [TP-013](#tp-013) — Chốt distributed SSE hoặc chấp nhận preview có đối soát; bắt buộc trước khi hứa giao đầy đủ sự kiện xuyên replica.
- [ ] [TP-016](#tp-016) — Bổ sung reconciliation cho CH committed / PG missing.
- [ ] [TP-017](#tp-017) — Thêm idempotency cho replay có side effect trước khi bật.
- [ ] [TP-019](#tp-019) — Chạy workload đại diện, ramp/soak/recovery và công bố capacity.
- [ ] [TP-020](#tp-020) — Tự động hóa backup và đo restore theo RPO/RTO.

### P2 — Query, functional completeness và vận hành

- [ ] [TP-007](#tp-007) — Đưa performance top-N xuống SQL, giữ đúng summary/buckets.
- [ ] [TP-008](#tp-008) — Giới hạn topology graph; đo raw joins/cache/rollup.
- [ ] [TP-009](#tp-009) — Tối ưu whole-trace filters và chốt summary-window semantics.
- [ ] [TP-010](#tp-010) — Đo và tối ưu logs cross-service sort/search bằng query plans.
- [ ] [TP-012](#tp-012) — Hoàn thiện metrics discovery/range/step/rate/histogram query.
- [ ] [TP-014](#tp-014) — Công bố live gap/backfill contract và giới hạn preview.
- [ ] [TP-015](#tp-015) — Thêm retry jitter/Retry-After và giữ cancellation.
- [ ] [TP-018](#tp-018) — Thêm detection watermark/catch-up và freshness signals.
- [ ] [TP-021](#tp-021) — Giới hạn series/cardinality, ingest bytes và storage theo project.
- [ ] [TP-022](#tp-022) — Điều tra và xử lý frontend test không ổn định.
- [ ] [TP-026](#tp-026) — Bổ sung dashboard/alerts/synthetic checks và runbooks.

### P3/P4 — Mở rộng sau qualification

- [ ] [TP-023](#tp-023) — Bổ sung quyền/content policy theo nhu cầu; IAM federation ở backlog riêng.
- [ ] [TP-024](#tp-024) — Xây rule/routing/silence, sau đó SLI/SLO/error budget.
- [ ] [TP-027](#tp-027) — Qualification HA, failover và connection budgets nhiều replica.
- [ ] [TP-025](#tp-025) — AI summary/NLQ có budget và automation có kiểm soát, sau evidence/access gates.

[Sơ đồ hiện trạng và mục tiêu](../diagrams.html#audit-current) · [Roadmap 6 phase](DEVELOPMENT_ROADMAP.md) · [Kế hoạch query/chịu tải](QUERY_SCALABILITY.md)

## Chỉ mục ưu tiên

| Priority | ID | Thứ tự đề nghị |
| --- | --- | --- |
| P1 | TP-001–006, TP-011, TP-013, TP-016–017, TP-019–020 | Correctness/security → resource isolation → qualification; TP-013 chặn cam kết đầy đủ live events xuyên replica, hoặc phải chốt giới hạn preview; TP-017 chỉ chặn bật replay ghi dữ liệu |
| P2 | TP-007–010, TP-012, TP-014–015, TP-018, TP-021–022, TP-026 | Query + completeness + vận hành trước tăng traffic |
| P3 | TP-023–024, TP-027 | Product/enterprise/distributed khi có nhu cầu và gates |
| P4 | TP-025 | AI/NLQ/automation sau khi evidence và policy đủ tốt |

<a id="tp-001"></a>

## TP-001 ? — Session TTL cấu hình không chi phối hạn database

- **Category / Type / Status:** Security, configuration / CONFIRMED / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** `RefreshTokenTTL` đổi MaxAge cookie nhưng session store luôn idle 7 ngày, absolute 30 ngày.
- **Evidence:** `backend/internal/storage/postgres/identity/store.go:21`; `identity/sessions.go:23,26,56`; `backend/internal/transport/httpapi/features/session/cookie.go:30`.
- **Root Cause / Impact:** Contract TTL không được truyền vào store; TTL ngắn không thu hẹp tuổi thọ token ở DB, TTL dài gây logout sớm.
- **Recommended Solution / Dependencies:** Tách idle và absolute TTL hoặc xác định rõ một TTL; truyền policy vào store, đồng bộ cookie với hạn thực tế. Không phụ thuộc task khác.
- **Acceptance Criteria:** TTL tùy chỉnh áp ở DB, rotation và cookie; absolute lifetime không gia hạn ngoài policy.
- **Test Plan:** Fake clock với TTL ngắn/dài, idle expiry, refresh ngay trước absolute expiry và token giữ riêng sau cookie hết hạn.

<a id="tp-002"></a>

## TP-002 ? — Refresh có thể xoay token nhưng không trả cookie mới

- **Category / Type / Status:** Reliability/auth / RISK / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** Rotation commit trước `sessionFor`; lỗi list membership hoặc issue access token khiến response không đặt cookie successor.
- **Evidence:** `backend/internal/storage/postgres/identity/sessions.go:60`; `backend/internal/transport/httpapi/features/session/session.go:130,194,205`.
- **Root Cause / Impact:** Storage mutation và response construction không cùng recovery contract; lỗi tạm thời có thể làm mất phiên. Đây là suy luận failure path, chưa fault-inject ở runtime.
- **Recommended Solution / Dependencies:** Chuẩn bị dữ liệu trước rotation, transaction/recovery token có giới hạn hoặc mô hình retry an toàn; xác định rõ hành vi khi response mất. Depends TP-001.
- **Acceptance Criteria:** Lỗi membership sau refresh không khóa người dùng khỏi session một cách ngoài dự kiến; replay token cũ vẫn bị chặn theo policy.
- **Test Plan:** Inject membership/signing failure, response loss, concurrent tab refresh; chứng minh không tạo reuse window vô hạn.

<a id="tp-003"></a>

## TP-003 ? — Thu hồi quyền/token còn cửa sổ stale xuyên replica

- **Category / Type / Status:** Authorization/distributed cache / CONFIRMED / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** ForgetRole và invalidation token chỉ bỏ L1 ở process nhận mutation. Redis delete không đẩy invalidation tới L1 replica khác.
- **Evidence:** `backend/internal/auth/token_cache.go:138,140`; `backend/internal/transport/httpapi/access/guard.go:103`; `features/members/members.go:113,134`; `access/stream.go:14`.
- **Root Cause / Impact:** Cache theo TTL; mặc định identity/token 30s, stream kiểm trực tiếp mỗi 15s. Quyền vừa thu hồi có thể còn dùng được trong cửa sổ đó.
- **Recommended Solution / Dependencies:** Chốt SLA revocation, dùng version hoặc invalidation fanout; giữ source check cho thao tác nhạy cảm; document degraded behavior khi Redis lỗi. Không cần microservices.
- **Acceptance Criteria:** Hai replica đáp ứng SLA thu hồi được công bố; Redis lỗi không kéo dài stale vô hạn.
- **Test Plan:** Warm cache cả hai replica, revoke ở A rồi gọi read/write/ingest ở B; thử TTL boundary và cache outage.

<a id="tp-004"></a>

## TP-004 ? — DB authentication chạy trước concurrency gate

- **Category / Type / Status:** Security/performance / RISK / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** Scoped request đọc user/project/role trước gate. Stream auth cũng chưa có deadline riêng như scoped request.
- **Evidence:** `backend/internal/transport/httpapi/access/guard.go:132,140,147,169`; `access/authenticate.go:41`.
- **Root Cause / Impact:** Gate chỉ bao handler; DB pool bounded nhưng số goroutine chờ auth có thể tăng, ảnh hưởng ingest metadata/health khi nhiều client. IP rate limit giảm rủi ro nhưng không thay global cap.
- **Recommended Solution / Dependencies:** Global cheap pre-auth slots + timeout trước DB; giữ project fairness sau authentication; edge connection limits. Coordinate TP-005.
- **Acceptance Criteria:** Burst nhiều IP/valid JWT không tạo backlog auth ngoài budget; 503/429 và Retry-After đúng.
- **Test Plan:** Load auth với DB chậm trên stack tạm, quan sát goroutines/RSS/pool wait, cancel stream lúc authenticate.

<a id="tp-005"></a>

## TP-005 ? — Metadata và analytics dùng chung admission pool

- **Category / Type / Status:** Availability/query isolation / CONFIRMED + RISK / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** Incident/project/session-scoped routes và CH analytics mặc định cùng `guard.queries`; CH Query chỉ có MaxConnections/4 read slots, mặc định 2.
- **Evidence:** `backend/internal/transport/httpapi/access/guard.go:107,119`; `storage/clickhouse/client/client.go:81`; `config/defaults.go:21`; `docs/development/test-results.md`, phần ClickHouse ngừng, là bằng chứng lịch sử chưa tái xác nhận.
- **Root Cause / Impact:** Request analytics giữ API slot khi chờ CH; outage có thể chặn thao tác metadata vốn dùng PostgreSQL. Chưa tái hiện outage trong audit này.
- **Recommended Solution / Dependencies:** Classify metadata/analytics/logs/auth budgets, reserve capacity; chốt tổng PG/CH connections. Depends TP-004/006.
- **Acceptance Criteria:** CH unavailable vẫn xem và cập nhật incident bằng PG trong latency budget đã thống nhất; overload bounded.
- **Test Plan:** Giả lập telemetry backend chậm/unavailable bằng fake trong regression, sau đó staging fault drill riêng.

<a id="tp-006"></a>

## TP-006 ? — Thiếu ClickHouse memory/read/join budgets rõ ràng

- **Category / Type / Status:** Resource safety / RISK / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** Source đặt max execution time và max result bytes nhưng không có profile/budget cho state GROUP BY/JOIN, read bytes, threads.
- **Evidence:** `backend/internal/storage/clickhouse/client/options.go:34`; `client/query.go:14,120`; search source không có `max_memory_usage`, `max_bytes_to_read`, `max_bytes_in_join`.
- **Root Cause / Impact:** Result cap không cap bộ nhớ trung gian; query hợp lệ với cardinality lớn có thể tranh RAM/CPU. Profile server thực tế ngoài repo chưa kiểm tra, không khẳng định server đang unlimited.
- **Recommended Solution / Dependencies:** Budget theo query class và server user profile; overflow phải throw, giới hạn spill disk; map limit errors rõ. Không phụ thuộc query rewrite.
- **Acceptance Criteria:** Query lớn bị từ chối có kiểm soát, không trả success với kết quả partial; ingest và PG còn hoạt động.
- **Test Plan:** High-cardinality GROUP BY/JOIN trên fixture tạm; thu query_log memory/read bytes, timeout/cancel và RSS.

<a id="tp-007"></a>

## TP-007 ? — Performance top-N chỉ cắt sau khi tải mọi group

- **Category / Type / Status:** Query performance / CONFIRMED / OPEN. **Severity / Priority / Complexity:** Medium / P2 / M.
- **Description:** SQL GROUPING SETS trả mọi service/endpoint; Go sort và slice theo Limit sau đó.
- **Evidence:** `backend/internal/storage/clickhouse/analytics/sql/request_performance.sql:13`; `analytics/performance.go:80,98`.
- **Root Cause / Impact:** API limit không giới hạn response từ DB hoặc số group cần giữ trong Go; endpoint động làm tăng chi phí và có thể vượt result cap.
- **Recommended Solution / Dependencies:** Giữ summary/buckets đúng toàn bộ population, nhưng top-N service/endpoint lọc ở SQL qua CTE/window hoặc query riêng. Depends TP-006.
- **Acceptance Criteria:** Output top-N/summary/quantile không đổi so fixture chuẩn; số group DB trả bounded theo N và buckets.
- **Test Plan:** Nhiều endpoint, ties deterministic, raw/rollup/dirty-minute mixed, compare counts/latency/bytes trước sau.

<a id="tp-008"></a>

## TP-008 ? — Topology raw join và graph không giới hạn thực thể

- **Category / Type / Status:** Query/UI scalability / CONFIRMED + RISK / OPEN. **Severity / Priority / Complexity:** High / P2 / L.
- **Description:** Raw spans đọc nhiều nhánh, parent/self join, link JSON và GROUPING SETS; không top-N nodes/edges. UI lấy toàn graph để filter.
- **Evidence:** `backend/internal/storage/clickhouse/analytics/sql/list_topology.sql:44,53,56,85,106`; `analytics/topology.go:48`; `frontend/src/features/topology/page.tsx:44`.
- **Root Cause / Impact:** Window tối đa 30 ngày vẫn có thể rất lớn; server hash state, transfer và browser layout tăng. Chưa đo điểm gãy.
- **Recommended Solution / Dependencies:** Scoped query cache ngắn + singleflight, giới hạn graph có cờ truncated; benchmark edge rollup; push filter hợp lý nhưng giữ parent matching. Depends TP-006/019.
- **Acceptance Criteria:** Graph bounded và hiển thị rõ thiếu dữ liệu; service scope/async/queue semantics giữ đúng.
- **Test Plan:** Graph nhiều node/edge/link, 24h/7d/30d, selected service neighbours, parent ngoài window, browser interaction/RSS.

<a id="tp-009"></a>

## TP-009 ? — Whole-trace filter phải tổng hợp toàn bộ trace matches

- **Category / Type / Status:** Query scalability / CONFIRMED + RISK / OPEN. **Severity / Priority / Complexity:** Medium / P2 / L.
- **Description:** Duration/status filter yêu cầu summarize mọi trace match trước LIMIT; trace summary có lookaround một giờ.
- **Evidence:** `backend/internal/storage/clickhouse/traces/traces.go:22,45,68`; `traces/sql/trace_matches.sql:1`; `traces/sql/traces_by_duration.sql:1`.
- **Root Cause / Impact:** LIMIT page không giảm aggregation trước HAVING. Trace dài hơn lookaround có thể có summary không đầy đủ; cần chốt semantics thay vì tự khẳng định mất spans.
- **Recommended Solution / Dependencies:** Benchmark trace summary projection/index có late-arrival/update semantics; công bố giới hạn summary window; giữ đúng cursor. Depends TP-006/019.
- **Acceptance Criteria:** Whole-trace filters/cursor đúng khi retry, late span, trace nhiều trang và trace dài; chi phí trong budget.
- **Test Plan:** Compare raw reference với query tối ưu, cùng timestamp cursor, 10k+ spans/trace và trace vượt một giờ.

<a id="tp-010"></a>

## TP-010 ? — Logs cross-service sort/search cần query-plan qualification

- **Category / Type / Status:** Query tuning / RISK / OPEN. **Severity / Priority / Complexity:** Medium / P2 / M.
- **Description:** ORDER BY storage có service trước time; list không filter service lại sort time toàn scope. Search substring ngắn có thể không hưởng lợi nhiều từ ngram skip index.
- **Evidence:** `backend/db/clickhouse/migrations/000001_tracepilot_log_records.up.sql:31,35`; `storage/clickhouse/logs/sql/list_log_keys.sql:1`; `logs/log_filters.go:22`; `logs/logs.go:45`.
- **Root Cause / Impact:** Trật tự phục vụ service reads khác global time reads; không được coi có bloom/ngram là chắc chắn đọc ít.
- **Recommended Solution / Dependencies:** Giữ keyset và hai bước keys/details hiện có; đo projection time-first, PREWHERE/primary-key pruning và search từ ngắn. Depends TP-019.
- **Acceptance Criteria:** Filter/search/cursor đúng; EXPLAIN cho thấy pruning, số byte đọc/latency đạt budget đã chốt, write cost chấp nhận được.
- **Test Plan:** Service vs all-service, first/deep page, body lớn, search 1/2/3+ ký tự, trace ID/attribute và retry duplicates.

<a id="tp-011"></a>

## TP-011 ? — Metrics explorer gộp sai series identity

- **Category / Type / Status:** Data correctness/UI / CONFIRMED / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** Nhóm UI chỉ theo service/name; hai instance hoặc label-set khác nhau bị nối cùng chart. Storage đã có `series_id` nhưng query response bỏ trường đó.
- **Evidence:** `frontend/src/features/metrics/page.tsx:55`; `backend/internal/storage/clickhouse/analytics/sql/list_metric_points.sql:1`; `storage/clickhouse/metrics/metrics.go:68`.
- **Root Cause / Impact:** Read contract làm mất identity; chart có thể cho kết luận sai về từng instance.
- **Recommended Solution / Dependencies:** Expose series ID và metadata identity, nhóm/filter theo series; chỉ aggregate label khi người dùng yêu cầu. Không cần thay ingestion.
- **Acceptance Criteria:** Hai label-set cùng service/name tách riêng; units/types/scopes khác không trộn; exemplar đúng series.
- **Test Plan:** Fixture cùng timestamp, khác instance/labels/resource/scope/unit; assert grouping/chart và API contract.

<a id="tp-012"></a>

## TP-012 ? — Metrics query mới là recent raw sample explorer

- **Category / Type / Status:** Functional completeness / GAP / OPEN. **Severity / Priority / Complexity:** Medium / P2 / L.
- **Description:** Global LIMIT recent points, không cursor/downsampling hoặc rate/reset/temporality/histogram aggregate contract. API không trả hist buckets/temporality dù storage lưu.
- **Evidence:** `backend/internal/storage/clickhouse/analytics/sql/list_metric_points.sql:1,15`; `analytics/metric_points.go:29`; `frontend/src/features/metrics/metric-chart.tsx:5`.
- **Root Cause / Impact:** Dữ liệu ingestion giàu hơn read model; series ít traffic có thể vắng vì limit chung, histogram sum được vẽ như scalar.
- **Recommended Solution / Dependencies:** Series discovery + range query theo step, typed operations, reset/delta semantics; bổ sung histogram distribution/quantile, trạng thái incomplete. Depends TP-011/006.
- **Acceptance Criteria:** UI phân biệt raw sample và aggregate; coverage toàn window theo step, không trộn series và không tự xem sum histogram là latency percentile.
- **Test Plan:** Counter reset, delta/cumulative, sparse/no data, histogram +Inf, nhiều series, exemplar retention và late arrival.

<a id="tp-013"></a>

## TP-013 ? — Live stream không fanout xuyên replica

- **Category / Type / Status:** Distributed correctness / CONFIRMED / OPEN. **Severity / Priority / Complexity:** High / P1 / L.
- **Description:** Event chỉ Broadcast vào hub của process persist; stream ở B không nhận ingest vào A.
- **Evidence:** `backend/internal/application/live/hub.go:30,93`; `backend/cmd/tracepilot/app.go:85`.
- **Root Cause / Impact:** Process-local pub/sub; SSE thiếu một phần sự kiện khi scale ngang. Live logs đã poll shared storage mỗi 5s, tối đa 100 recent matches (`frontend/src/features/logs/use-live-logs.ts:5`); đó là bounded preview. `frontend/src/shared/api/live-incidents.tsx` chưa có periodic backfill tương đương. Không xác nhận mất dữ liệu đã lưu.
- **Recommended Solution / Dependencies:** Chốt SLA bounded preview nếu đủ cho pilot; nếu cần đầy đủ live events thì thêm shared fanout với scope, event ID/dedup và gap/resync contract; chọn Pub/Sub hoặc durable stream theo TP-014. Depends TP-003/014.
- **Acceptance Criteria:** Preview contract phải kiểm chứng freshness/giới hạn và hiển thị rõ; full-event contract phải giao event A tới subscriber B và ngược lại. Slow consumer không chặn ACK; không rò scope.
- **Test Plan:** Hai replica/round-robin, reconnect, broker restart, cache outage, token revoke, slow client.

<a id="tp-014"></a>

## TP-014 ? — Live gap/reconnect chưa có durable replay

- **Category / Type / Status:** Realtime reliability / GAP / OPEN. **Severity / Priority / Complexity:** Medium / P2 / M.
- **Description:** Hub queue 64 có gap; frame không có durable ID/replay cursor. REST resync là snapshot, chưa có contract khôi phục mọi event trong khoảng mất kết nối.
- **Evidence:** `backend/internal/application/live/hub.go:66,107`; `features/stream/stream.go:90`; `frontend/src/shared/api/live-stream.ts:54`.
- **Root Cause / Impact:** Live Tail best effort; burst dài hoặc disconnect có thể thiếu dòng trong live view dù đã persist.
- **Recommended Solution / Dependencies:** Chốt best-effort + visible gap + bounded REST backfill, hoặc durable cursor với replay window; đừng hứa lossless nếu chỉ Pub/Sub. Coordinate TP-013.
- **Acceptance Criteria:** UI báo rõ gap và giới hạn recovery; backfill không duplicate/ngoài scope; cắt retention có trạng thái rõ.
- **Test Plan:** Overflow 64, disconnect giữa batch, hơn một REST page, reconnect sau retention và cùng timestamp.

<a id="tp-015"></a>

## TP-015 ? — Reconnect đồng bộ, chưa tôn trọng Retry-After

- **Category / Type / Status:** Client resilience / CONFIRMED + RISK / OPEN. **Severity / Priority / Complexity:** Medium / P2 / S.
- **Description:** SSE backoff cố định 1/2/4…15s, không jitter; JSON API retry policy bỏ mọi 4xx gồm 429, không đọc Retry-After.
- **Evidence:** `frontend/src/shared/api/live-stream.ts:101`; `frontend/src/app/app.tsx:26`; `frontend/src/shared/api/client.ts:94`.
- **Root Cause / Impact:** Nhiều browser reconnect cùng nhịp sau outage, hoặc không tự phục hồi sau 429.
- **Recommended Solution / Dependencies:** Bounded jitter + Retry-After, phân biệt lỗi permanent, giữ cancellation; chỉ retry read/idempotent operations. Depends TP-017 nếu muốn retry mutations.
- **Acceptance Criteria:** Phân tán retries; không retry thao tác ghi thiếu idempotency; hủy component dừng mọi timer/request.
- **Test Plan:** Fake timers/seeded random với nhiều clients, 429/503 Retry-After giây/ngày HTTP, network flaps và unmount.

<a id="tp-016"></a>

## TP-016 ? — Ghi ClickHouse và incident metadata chưa có reconciliation độc lập

- **Category / Type / Status:** Data integrity/recovery / RISK / OPEN. **Severity / Priority / Complexity:** High / P1 / L.
- **Description:** Persist raw/failure telemetry rồi PG. ACK chờ tất cả và retry idempotent là tốt; nếu PG lỗi sau CH commit, việc hoàn tất phụ thuộc retry của pipeline/exporter.
- **Evidence:** `backend/cmd/tracepilot/event_writer.go:31,46`; `application/logs/persist.go:20`; `ingest/pipeline/worker.go:132`; `storage/clickhouse/failures`.
- **Root Cause / Impact:** Không atomic qua hai DB và không có durable reconciliation cursor trong wiring. Sender hết retry có thể để raw failure chưa gắn incident. Không kết luận đã mất acknowledged telemetry.
- **Recommended Solution / Dependencies:** Document at-least-once contract; chọn reconciler bounded đọc failure events và idempotent PG record, hoặc durable ingestion ledger nếu yêu cầu cao hơn. Depends TP-019/020.
- **Acceptance Criteria:** Khôi phục được CH committed/PG missing mà không tăng occurrence/outbox trùng; phân biệt acknowledged/unacknowledged events.
- **Test Plan:** Inject lỗi tại mỗi boundary, timeout sau commit, process restart; compare event IDs/occurrence/outbox trước và sau reconcile trên fixture tạm.

<a id="tp-017"></a>

## TP-017 ? — Replay side effect chưa idempotent

- **Category / Type / Status:** Functional integrity/security / RISK / OPEN. **Severity / Priority / Complexity:** High / P1 khi bật replay / M.
- **Description:** Replay cho phép POST/PUT/PATCH; execution ID chứa thời điểm hiện tại, cùng request ID sinh execution khác khi retry.
- **Evidence:** `backend/internal/application/replay/service.go:49`; `replay/capture/request.go:23`; `replay/executor.go:45`; `db/queries/replays.sql`.
- **Root Cause / Impact:** Request tracking không phải idempotency; người dùng retry sau timeout có thể gọi side effect lần nữa. Feature mặc định disabled giảm exposure.
- **Recommended Solution / Dependencies:** Scoped idempotency key + command hash, atomic claim và trạng thái unknown nếu remote outcome không biết; chỉ retry downstream có contract. Không tự động retry replay.
- **Acceptance Criteria:** Cùng key/body trả cùng execution; key khác body bị 409; timeout không âm thầm gửi lại.
- **Test Plan:** Concurrent identical requests, timeout sau downstream commit, PG completion failure, restart, key reuse khác actor/project.

<a id="tp-018"></a>

## TP-018 ? — Detection chưa có durable watermark/catch-up

- **Category / Type / Status:** Detection reliability / RISK / OPEN. **Severity / Priority / Complexity:** Medium / P2 / M.
- **Description:** Worker evaluate thời điểm hiện tại rồi mỗi phút; service truncate `now`. Không lưu last evaluated window để xử lý backlog sau downtime.
- **Evidence:** `backend/internal/application/intelligence/worker.go:24,32`; `application/detection/service.go:41`; `cmd/tracepilot/detection.go:69`.
- **Root Cause / Impact:** Episode ngắn trong khoảng ngừng có thể không được đánh giá lại. Dữ liệu raw vẫn còn; độ dài gap phụ thuộc detector window và outage.
- **Recommended Solution / Dependencies:** Watermark per scope, bounded catch-up và freshness/late-data policy; giữ lease và idempotency evidence. Depends TP-019.
- **Acceptance Criteria:** Restart xử lý cửa sổ thiếu trong budget; UI/metrics báo detection lag và stale baselines.
- **Test Plan:** Dừng fake clock/evaluator 10 phút, late arrival, partial scope failure, lease đổi replica, compare expected windows.

<a id="tp-019"></a>

## TP-019 ? — Chưa qualification capacity và failure contracts bản hiện tại

- **Category / Type / Status:** Production readiness / UNVERIFIED / OPEN. **Severity / Priority / Complexity:** High / P1 / L.
- **Description:** Có loadgen và smoke cũ 45 giây; chưa có test hỗn hợp dài với volume retention/cardinality mục tiêu cho baseline audit.
- **Evidence:** `backend/cmd/loadgen/main.go:1,72`; `docs/development/test-results.md`, lượt 2026-12-08; [Query plan](QUERY_SCALABILITY.md).
- **Root Cause / Impact:** Chưa chốt workload/hardware/SLO nên không biết maximum sustainable rate hay headroom. Không được dùng queue size làm RPS.
- **Recommended Solution / Dependencies:** Baseline → ramp → soak → recovery → hai replica, ghi offered/accepted/persisted/dedup/read latency/resource metrics. Depends TP-001/004/005/006/011 trước release.
- **Acceptance Criteria:** Hai lần chạy đại diện đạt SLO đã thống nhất, không tăng backlog/RSS vô hạn, accounting khớp event IDs; công bố giới hạn tải.
- **Test Plan:** Ma trận chi tiết trong QUERY_SCALABILITY; mọi fault drill chỉ stack disposable, không thao tác production.

<a id="tp-020"></a>

## TP-020 ? — Backup/restore/RPO/RTO chưa kiểm chứng bản hiện tại

- **Category / Type / Status:** Disaster recovery / UNVERIFIED / OPEN. **Severity / Priority / Complexity:** High / P1 / M.
- **Description:** README có lệnh backup/restore hai DB, chưa có job tự động và current restore evidence. ClickHouse dirty-journal repair cũng được tài liệu cũ ghi chưa xác minh.
- **Evidence:** `README.md:339–353`; `docs/ROADMAP.md:69`; inventory `deploy/`, `.github/workflows/` không có backup scheduler.
- **Root Cause / Impact:** Hai DB có consistency boundary; có file backup chưa chứng minh phục hồi đầy đủ identity/telemetry/incident/outbox.
- **Recommended Solution / Dependencies:** Chốt RPO/RTO, automate backup mã hóa + restore tạm, version compatibility và paired consistency contract. Coordinate TP-016.
- **Acceptance Criteria:** Restore timed vào DB mới đạt RPO/RTO; so scope/count/sample IDs, pending deliveries, migration state; có owner và runbook.
- **Test Plan:** Verify restore độc lập và backup thiếu/hỏng, key rotation, migration dirty recovery trên bản sao tạm; không sửa journal thật trong audit.

<a id="tp-021"></a>

## TP-021 ? — Chưa có quota cardinality và storage/ingest theo project

- **Category / Type / Status:** Scalability/resource abuse / GAP / OPEN. **Severity / Priority / Complexity:** Medium / P2 / L.
- **Description:** Có giới hạn record/attributes/queue/project concurrency; chưa budget số series/endpoint mới, sustained bytes hoặc disk usage của project.
- **Evidence:** `backend/internal/config/defaults.go:73,91`; `ingest/otlp/normalize/attributes.go`; `domain/telemetry/metric.go`; `storage/clickhouse/metrics/metrics.go:68`.
- **Root Cause / Impact:** Bounded request không đồng nghĩa bounded historical cardinality; series và endpoint động làm tăng disk/query/rollup state.
- **Recommended Solution / Dependencies:** Meter active series/new-series/bytes; soft warning rồi quotas có policy, aggregation/drop rules opt-in; giữ lỗi hiển thị. Depends TP-006/019.
- **Acceptance Criteria:** Noisy project không vượt budget đã cấp; lý do reject/drop và cardinality metrics có thể quan sát, không label-bomb self metrics.
- **Test Plan:** Rotate labels/service/endpoint, nhiều project, override quota, burst và durable accounting qua restart.

<a id="tp-022"></a>

## TP-022 ? — Frontend test có failure phụ thuộc scheduling

- **Category / Type / Status:** Testing / CONFIRMED (test run) / OPEN. **Severity / Priority / Complexity:** Low / P2 / S.
- **Description:** Lần chạy mặc định lỗi `findByRole` payment service ở topology; chạy lại một worker qua 215/215. Chưa chứng minh bug sản phẩm.
- **Evidence:** `frontend/src/features/topology/page.test.tsx:40`; `frontend/src/testing/setup.ts:5`; `frontend/vite.config.ts:19`; [Audit Progress](AUDIT_PROGRESS.md).
- **Root Cause / Impact:** Root cause chưa xác định; nghi scheduling/lazy import khi máy đồng thời compile nhiều gói. CI có thể đỏ không tái hiện.
- **Recommended Solution / Dependencies:** Điều tra fixture/lazy readiness và worker budget runner; lưu trace/log khi fail; không chỉ tăng timeout đại trà.
- **Acceptance Criteria:** Lặp nhiều lần theo worker budget CI không fail, test vẫn phát hiện UI không render.
- **Test Plan:** Chạy topology riêng và cả suite trên loaded/idle runner, so cold import và uncaught errors; giữ async expectations.

<a id="tp-023"></a>

## TP-023 ? — Quyền chi tiết/content policy và enterprise IAM

- **Category / Type / Status:** Product/security / GAP / OPEN. **Severity / Priority / Complexity:** Medium / P3 / L (IAM đầy đủ XL).
- **Description:** Hiện owner/user, user có read+write; chưa reader, environment grant hoặc field-level telemetry policy. SSO/MFA/SCIM không nằm trong scope hiện tại.
- **Evidence:** `backend/internal/auth/roles.go:14,29`; `docs/ROADMAP.md:24`; `httpapi/routes.go:61`.
- **Root Cause / Impact:** RBAC MVP phù hợp nhóm nhỏ; chưa đủ khi khách hàng cần phân quyền nội dung/enterprise. Đây không phải bypass role hiện có.
- **Recommended Solution / Dependencies:** Reader + scoped permissions trước; content policy cùng retention/redaction. Chỉ bổ sung IAM federation khi có yêu cầu được chốt. Depends TP-003/020.
- **Acceptance Criteria:** Permission matrix rõ, deny-by-default; reader không mutation/replay; mọi sink cùng policy; IAM theo scope riêng.
- **Test Plan:** Matrix route/role/project/environment, audit changes, SSE revoke, export/webhook/replay privacy fixtures.

<a id="tp-024"></a>

## TP-024 ? — Advanced alerting và SLO chưa có engine

- **Category / Type / Status:** Product / GAP / OPEN. **Severity / Priority / Complexity:** Medium / P3 / XL, chia nhỏ.
- **Description:** Đã có anomaly heuristic và webhook outbox; thiếu configurable rules, routing/ownership, silence/dedup/escalation, SLI/SLO/error budget/burn-rate.
- **Evidence:** `backend/internal/domain/analysis/detection.go:35`; `application/notification/service.go`; `httpapi/routes.go:61`; `docs/ROADMAP.md:99`.
- **Root Cause / Impact:** Không thể quản lý alert noise và ngân sách độ tin cậy theo policy; không nên gọi heuristics là SLO engine.
- **Recommended Solution / Dependencies:** Ownership/rule model + evaluator state/outbox → mute/routing → SLI quality → SLO/burn-rate. Depends TP-011/012/018/026.
- **Acceptance Criteria:** Rules versioned/audited, no-data semantics, dedup và delivery contract; SLO tính đúng trên fixture sampling/missing data.
- **Test Plan:** Replay known anomaly/noise, silence expiry, restart evaluator, failed delivery, multiwindow burn and backfill.

<a id="tp-025"></a>

## TP-025 ? — AI/NLQ và controlled incident automation

- **Category / Type / Status:** Future product / GAP / OPEN. **Severity / Priority / Complexity:** Low hiện tại / P4 / XL.
- **Description:** `aidemo` là producer, RCA deterministic; chưa AI assistant, query planner ngôn ngữ tự nhiên hoặc workflow automation engine.
- **Evidence:** `backend/cmd/aidemo/main.go`; `domain/analysis/root_cause.go:13`; `httpapi/routes.go:61`; `docs/ROADMAP.md:132`.
- **Root Cause / Impact:** Feature mới, không phải production blocker; làm sớm sẽ khuếch đại evidence sai và chi phí/privacy risk.
- **Recommended Solution / Dependencies:** Evidence-linked summary trước; NLQ chỉ tạo read plan allowlisted có budget; actions có permission/approval/idempotency/audit; không SQL tự do/auto-remediation tự trị. Depends TP-023/024/017/020.
- **Acceptance Criteria:** Claims trỏ evidence truy cập được, giới hạn token/cost, không rò scope/secret, provider lỗi vẫn điều tra thủ công được.
- **Test Plan:** Offline eval known incidents, adversarial telemetry prompt injection, missing evidence, query budget, action dry-run/retry/rollback.

<a id="tp-026"></a>

## TP-026 ? — Có self-metrics nhưng thiếu deployment observability package

- **Category / Type / Status:** SRE / GAP / OPEN. **Severity / Priority / Complexity:** Medium / P2 / M.
- **Description:** Registry đã có HTTP/ingest/PG/CH/worker/retention signals; repo chưa có scrape+dashboard+alert rules triển khai cùng hệ thống và synthetic check xuyên write/read.
- **Evidence:** `backend/internal/observability/metrics/`; `cmd/tracepilot/app.go:57,58`; inventory `deploy/` và `.github/workflows/`.
- **Root Cause / Impact:** Metrics endpoint không tự tạo cảnh báo; operator có thể không thấy backlog, mutation lag, disk pressure hay detection staleness đủ sớm.
- **Recommended Solution / Dependencies:** Dashboard/alerts cho accepted-vs-persisted, overload, pool waits, query limits, rollup/detection lag, outbox age, storage/backup freshness; external monitoring độc lập. Depends TP-019 để calibrate thresholds.
- **Acceptance Criteria:** Mỗi alert có owner/runbook và thử kích hoạt; không dùng chính instance chết để báo nó chết.
- **Test Plan:** Synthetic telemetry read-back, stale heartbeat, exporter queue, backup overdue, slow DB trên fixture tạm; verify bounded labels.

<a id="tp-027"></a>

## TP-027 ? — HA/database failover chưa được qualification

- **Category / Type / Status:** Distributed operations / UNVERIFIED / OPEN. **Severity / Priority / Complexity:** Medium / P3 / XL.
- **Description:** CH migrations là local MergeTree-family, production compose một backend; PostgreSQL/CH HA có thể do hạ tầng ngoài repo nhưng không có evidence ở audit này.
- **Evidence:** `backend/db/clickhouse/migrations/000002_tracepilot_spans.up.sql:42`; `deploy/compose.yaml:53`; `docs/ROADMAP.md` phần two-replica pilot.
- **Root Cause / Impact:** Scale backend không tự tạo DB replication/failover; connection budgets nhân theo replicas và workers.
- **Recommended Solution / Dependencies:** Hai replica backend + shared services trước, chọn managed DB HA/replication theo SLO; migration ownership, routing, backup và failover runbook. Chỉ shard/multi-region khi capacity chứng minh cần.
- **Acceptance Criteria:** Rolling restart/failover không vượt declared loss/recovery window; tổng pool/quota không vượt DB budget; realtime/revocation đúng.
- **Test Plan:** Staging two-replica soak, DB endpoint failover bằng môi trường test, rolling deploy, cache partition; reconcile data IDs và client retries.
