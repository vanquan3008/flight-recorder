%sSELECT
    multiIf(grouping(bucket) = 0, 'bucket', grouping(endpoint) = 0, 'endpoint', grouping(service_name) = 0, 'service', 'summary') AS dimension,
    service_name,
    endpoint,
    bucket,
    toInt64(sum(calls)) AS requests,
    toInt64(sum(failed)) AS errors,
    if(requests = 0, 0, toInt64(sum(duration_sum) / requests)) AS average_ns,
    quantilesTDigestMerge(0.95, 0.99)(quantile_state) AS quantiles
FROM (
%s
)
GROUP BY GROUPING SETS ((), (service_name), (service_name, endpoint), (bucket))
QUALIFY dimension IN ('summary', 'bucket')
    OR row_number() OVER (PARTITION BY dimension ORDER BY requests DESC, service_name, endpoint) <= {group_limit:UInt32}
%s, force_grouping_standard_compatibility = 1
