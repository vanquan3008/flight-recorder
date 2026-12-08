package failures

import _ "embed"

//go:embed sql/failure_events.sql
var failureEventsSQL string

//go:embed sql/latest_failure.sql
var latestFailureSQL string
