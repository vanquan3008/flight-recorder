-- One row per edge, plus one per target (with no source) totalling the calls into it.
-- Trace IDs prefer failing traces.
SELECT
    source_type,
    source_name,
    target_type,
    target_name,
    edge_kind,
    toInt64(count()) AS call_count,
    toInt64(countIf(request_failed)) AS error_count,
    toInt64(avg(duration_ns)) AS average_latency_nanos,
    toInt64(quantileTDigest(0.95)(duration_ns)) AS p95_latency_nanos,
    arraySlice(arrayDistinct(arrayConcat(
        groupUniqArrayIf(5)(trace_id, request_failed),
        groupUniqArray(5)(trace_id)
    )), 1, 5) AS trace_ids
FROM (
    -- 1. Service to service: a span continues (parent) or links to (async) a span of another service.
    SELECT
        'service' AS source_type,
        parent.service_name AS source_name,
        'service' AS target_type,
        child.service_name AS target_name,
        child.cause.2 AS edge_kind,
        child.trace_id AS trace_id,
        child.request_failed AS request_failed,
        child.duration_ns AS duration_ns
    FROM (
        SELECT
            trace_id, service_name, request_failed, duration_ns,
            -- A consumer that its producer reaches through the queue (part 2) gets no direct edge.
            if(span_kind = 5 AND dependency_type = 'queue', dependency_name, '') AS consumed_queue,
            arrayJoin(arrayConcat(
                if(parent_span_id = '', [], [(cityHash64(trace_id, parent_span_id), 'service')]),
                arrayMap(
                    link -> (cityHash64(link.1, link.2), 'async'),
                    arrayFilter(
                        link -> link.1 != trace_id OR link.2 != parent_span_id,
                        if(span_links = '[]', [], JSONExtract(span_links, 'Array(Tuple(TraceID String, SpanID String))'))
                    )
                )
            )) AS cause,
            cause.1 AS cause_key
        FROM tracepilot_spans FINAL
        WHERE %s
          AND (parent_span_id != '' OR span_links != '[]')
    ) AS child
    INNER JOIN (
        SELECT
            cityHash64(trace_id, span_id) AS span_key,
            service_name,
            if(dependency_type = 'queue', dependency_name, '') AS queue
        FROM tracepilot_spans FINAL
        WHERE %s
    ) AS parent
        ON child.cause_key = parent.span_key
    WHERE parent.service_name != child.service_name
      AND ({every_edge:Bool} OR child.consumed_queue = '' OR child.consumed_queue != parent.queue)

    UNION ALL

    -- 2. Service to dependency, turned around for a consumer: queue to service.
    SELECT
        if(consumed, 'queue', 'service'),
        if(consumed, dependency_name, service_name),
        if(consumed OR names_service, 'service', dependency_type),
        if(consumed, service_name, dependency_name),
        if(names_service, 'service', dependency_type),
        trace_id,
        request_failed,
        duration_ns
    FROM (
        SELECT
            service_name, dependency_type, dependency_name, trace_id, request_failed, duration_ns,
            span_kind = 5 AND dependency_type = 'queue' AS consumed,
            -- An external call to a host that is itself a service becomes a service edge.
            NOT {every_edge:Bool}
                AND dependency_type = 'external'
                AND dependency_name != service_name
                AND dependency_name IN (
                    SELECT service_name
                    FROM tracepilot_spans
                    WHERE %s
                ) AS names_service
        FROM tracepilot_spans FINAL
        WHERE %s
          AND dependency_type != ''
          AND dependency_name != ''
          -- An external call answered by a server span is drawn by part 1 already.
          AND (
              {every_edge:Bool}
              OR dependency_type != 'external'
              OR cityHash64(trace_id, span_id) NOT IN (
                  SELECT cityHash64(trace_id, parent_span_id)
                  FROM tracepilot_spans
                  WHERE %s
                    AND span_kind = 2
                    AND parent_span_id != ''
              )
          )
    )
)
WHERE {service:String} = ''
   OR (source_type = 'service' AND source_name = {service:String})
   OR (target_type = 'service' AND target_name = {service:String})
GROUP BY GROUPING SETS (
    (source_type, source_name, target_type, target_name, edge_kind),
    (target_type, target_name)
)
ORDER BY source_type, source_name, target_type, target_name, edge_kind%s
