SELECT
    service_name AS name,
    toInt64(countIf(handled)) AS request_count,
    toInt64(countIf(handled AND request_failed)) AS error_count,
    if(request_count = 0, 0, toInt64(sumIf(duration_ns, handled) / request_count)) AS average_latency_nanos,
    if(request_count = 0, 0, toInt64(quantileTDigestIf(0.95)(duration_ns, handled))) AS p95_latency_nanos
FROM (
    SELECT service_name, request_failed, duration_ns, span_kind IN (2, 5) OR parent_span_id = '' AS handled
    FROM tracepilot_spans FINAL
    WHERE %s
)
GROUP BY service_name
ORDER BY service_name%s
