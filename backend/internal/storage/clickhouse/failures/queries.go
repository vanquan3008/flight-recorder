package failures

import _ "embed"

//go:embed sql/failure_events.sql
var failureEventsSQL string
