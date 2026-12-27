%sSELECT
    service_name,
    window_end,
    toInt64(sum(calls)) AS requests,
    toInt64(sum(failed)) AS errors,
    quantilesTDigestMerge(0.95, 0.99)(quantile_state) AS quantiles
FROM (
    -- A minute belongs to every window that ends within the window's length after it.
    SELECT
        service_name,
        minute + toIntervalMinute(arrayJoin(range(1, {window_minutes:UInt32} + 1))) AS window_end,
        calls,
        failed,
        quantile_state
    FROM (
        SELECT
            service_name,
            toDateTime(toStartOfMinute(started_at), 'UTC') AS minute,
            count() AS calls,
            countIf(request_failed) AS failed,
            quantilesTDigestState(0.95, 0.99)(duration_ns) AS quantile_state
        FROM tracepilot_spans FINAL
        WHERE %s
          AND toDateTime(toStartOfMinute(started_at), 'UTC') NOT IN (SELECT minute FROM clean)
        GROUP BY service_name, minute
        UNION ALL
        SELECT
            service_name,
            minute,
            sum(calls),
            sum(failed),
            quantilesTDigestMergeState(0.95, 0.99)(duration_quantiles)
        FROM tracepilot_span_minutes FINAL
        WHERE %s
          AND minute IN (SELECT minute FROM clean)
        GROUP BY service_name, minute
    )
)
WHERE window_end >= {first:DateTime64(9, 'UTC')}
  AND window_end <= {last:DateTime64(9, 'UTC')}
  AND (toUnixTimestamp(window_end) - toUnixTimestamp(toDateTime({first:DateTime64(9, 'UTC')}, 'UTC'))) %% {step_seconds:UInt32} = 0
GROUP BY service_name, window_end
ORDER BY service_name, window_end%s
