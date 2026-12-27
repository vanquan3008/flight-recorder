
    toInt64(countIf(started_at >= {current:DateTime64(9, 'UTC')})) AS current_calls,
    toInt64(countIf(started_at < {current:DateTime64(9, 'UTC')})) AS baseline_calls,
    toInt64(countIf(started_at >= {current:DateTime64(9, 'UTC')} AND status_code = 'ERROR')) AS current_errors,
    toInt64(countIf(started_at < {current:DateTime64(9, 'UTC')} AND status_code = 'ERROR')) AS baseline_errors,
    if(current_calls = 0, 0,
       sumIf(duration_ns, started_at >= {current:DateTime64(9, 'UTC')}) / current_calls) AS current_latency_nanos,
    if(baseline_calls = 0, 0,
       sumIf(duration_ns, started_at < {current:DateTime64(9, 'UTC')}) / baseline_calls) AS baseline_latency_nanos,
    arraySlice(arrayPartialSort(5, groupUniqArrayIf(trace_id, started_at >= {current:DateTime64(9, 'UTC')})), 1, 5) AS trace_ids
