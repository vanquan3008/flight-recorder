# Release validation

This report covers the uncommitted working tree reviewed on November 29, 2026. It does not publish a release or certify a production capacity.

## Implemented fixes

- Log pages stream small blocks, select exact UUIDs, and return an explicit continuation when the 4 MiB page budget ends before the requested count.
- Live and stored log payloads share all response fields. Historical copies take precedence when live and stored records overlap.
- Subscriber overflow emits a gap and increments `tracepilot_live_dropped_events_total`. The console reconciles up to 100 recent matching logs from shared storage every five seconds and after reconnects or gaps. Gap refreshes are coalesced to avoid request storms.
- gRPC reserves a process-wide request slot before protobuf decoding, including across connections.
- Named projects receive half (minimum one slot) of process-local admission, query, queue slot, byte, and subscriber budgets. Idle budget entries are removed. A split request can continue after initial admission without holding up shutdown.
- Event batches isolate storage, ACKs and retries by project/environment. Metrics batches isolate scope outcomes and reserve project bytes.
- The ClickHouse read gate uses at most one quarter of the connection pool, with a minimum of one. Insert acknowledgment and retry deduplication remain unchanged.
- Log bodies have an independent 64 KiB default limit; attribute values stay at 4 KiB. Partial-success responses and rejection metrics distinguish body limits, record limits and validation failures.
- PostgreSQL transaction advisory locking coordinates detection and rollup passes across replicas.
- Retention sweeps report ClickHouse active rows, disk bytes and part counts. The PostgreSQL envelope backlog remains a separate metric.
- Overview loads its primary queries before secondary analytics to reduce burst pressure.

## Verification

| Check | Result |
| --- | --- |
| Windows Go tests | Passed unit and database integration checks; final OTLP tests passed after rejection-reason changes |
| Frontend type checking, unit tests and build | Passed; 187 tests in 44 files |
| sqlc generation and vet | Passed |
| Linux formatting, source size, vet and staticcheck | Passed |
| Dependency vulnerability checks | govulncheck found no vulnerabilities; npm audit reported zero vulnerabilities |
| Linux race tests and final Go build | Passed across all packages with both disposable-database integration flags enabled, after the final rejection-reason changes |
| Browser tests | 41/41 passed against Vite preview and again against hardened Docker images; both Live Tail scenarios passed again on the final console image |
| Release builds | Go build, Linux amd64/arm64 builds, backend and console Docker builds passed; release packaging PowerShell syntax parsed successfully |
| Final backend image smoke | An 8-KiB log body was accepted while an oversized body in the same request was rejected with `body_limit=1` in partial success |
| Disposable database integration tests | Passed against PostgreSQL 17 and ClickHouse 26.8, including byte-bounded pages, early read cancellation, insert availability and maintenance lease exclusion |
| Mixed workload and replica checks | Passed the short scenarios below |

## Measured scenarios

All data and credentials were synthetic. Two backend replicas each had a 2-vCPU/1-GiB Docker limit. PostgreSQL and ClickHouse ran separately on the same Docker host, with approximately 7.65 GiB available to Docker and no individual database CPU/memory limits. The console ran as an unprivileged, read-only nginx container. These measurements describe this environment, not a production sizing guarantee. API rate limits were raised for the load test so they did not mask storage and ingestion capacity.

| Scenario | Observed result |
| --- | --- |
| Five-minute mixed load, three projects, 24-hour read windows after a short history prefill spread across 167 hours | 497 logs/s, 497 spans/s, 100 metric points/s and 5 reads/s; zero failed requests, partial rejections or skipped client starts |
| Mixed-load latency | Ingestion p95: logs 524 ms, traces 589 ms, metrics 162 ms. Reads p95 96 ms, p99 128 ms; log-list p95 79 ms |
| Ingestion replica sampled during mixed load | Peak 3,072 in-flight events, 1,936,255 in-flight bytes and 1,024 queued events; zero storage errors, admission timeouts or retries |
| One-minute skew, hot project offering 90% of ingestion | Hot project offered 900 logs/s; quiet project offered 50 logs/s and 50 spans/s with 5 reads/s. Zero request failures; quiet read p95 67 ms |
| Default maximum batch, identical timestamps | One 10,000-log OTLP request (1,709,032 bytes) acknowledged in 1.716 seconds; all 10,000 records read through 100 pages without loss or duplicates |
| Two-replica consistency | Ingest on one replica and read on the other; retry deduplication, full 12-KiB bodies, metadata and project isolation passed. Revocation propagated in about 29.83 seconds, within the configured 30-second cache lifetime |
| SIGTERM with 3,072 events in flight | Clean stop in 2.287 seconds; the 10,000-log request received HTTP 200 and all records remained readable on the other replica |

No real database migrations, deployment, release tag or publication were performed. The owner's existing uncommitted changes were preserved.

## Operational limits

- Live Tail is a preview. Its five-second reconciliation includes writes from another replica but does not replay every SSE event. Use historical pagination for a complete query window. A cross-replica incident event bus is not part of this release.
- Admission and connection budgets apply per replica. Add every replica's pool when sizing both databases.
- ACKs still require ClickHouse writes and the PostgreSQL incident transaction when applicable. For outage buffering that must survive producer restarts, deploy a Collector with persistent sending queues and a stated retry/storage budget.
- Existing schema readiness checks require the binary's schema version. Use one migration job and the documented stopped upgrade until a previous/new binary compatibility matrix has passed; do not assume a rolling schema upgrade is supported.
- Short functional and load tests do not establish the capacity of hundreds of millions of retained records. Qualify the actual retention volume, tenant skew, event sizes, read windows, backup/restore and recovery objectives before general production release.
- A full-retention-volume soak, a sustained 60-minute load run, a backup/restore drill, production TLS configuration and a rolling schema compatibility matrix have not been validated here.
- This change does not add a query language, histogram/facet UI, OIDC, cold storage or a broker. Those are product/capacity work in the roadmap, rather than correctness fixes.
