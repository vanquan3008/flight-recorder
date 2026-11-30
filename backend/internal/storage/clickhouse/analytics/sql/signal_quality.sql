SELECT
    toInt64(ifNull((
        SELECT count()
        FROM tracepilot_spans FINAL
        WHERE %s
    ), 0)) AS spans,
    toInt64(ifNull((
        SELECT count()
        FROM (
            SELECT trace_id, parent_span_id
            FROM tracepilot_spans FINAL
            WHERE %s
              AND parent_span_id != ''
        ) AS child
        LEFT ANTI JOIN (
            SELECT trace_id, span_id
            FROM tracepilot_spans FINAL
            WHERE %s
        ) AS parent
            ON child.trace_id = parent.trace_id
           AND child.parent_span_id = parent.span_id
    ), 0)) AS orphan_spans,
    toInt64(ifNull((
        SELECT count()
        FROM tracepilot_metric_points FINAL
        WHERE %s
    ), 0)) AS metric_points%s
