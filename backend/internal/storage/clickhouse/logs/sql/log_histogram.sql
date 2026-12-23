SELECT
    intDiv(toUnixTimestamp64Second(occurred_at), {step:Int64}) * {step:Int64} AS start,
    toInt64(count()) AS total,
    toInt64(countIf(level = 'ERROR')) AS errors,
    toInt64(countIf(level = 'WARN')) AS warnings
FROM (
    SELECT
        occurred_at,
        multiIf(
            severity_number BETWEEN 17 AND 24, 'ERROR',
            severity_number BETWEEN 13 AND 16, 'WARN',
            severity_number BETWEEN 1 AND 12, '',
            match(upperUTF8(trimBoth(severity_text)), '^(ERROR|FATAL)[1-4]?$'), 'ERROR',
            match(upperUTF8(trimBoth(severity_text)), '^(WARN[1-4]?|WARNING)$'), 'WARN',
            ''
        ) AS level
    FROM tracepilot_log_records FINAL
    WHERE %s
)
GROUP BY start
ORDER BY start
SETTINGS do_not_merge_across_partitions_select_final = 1
