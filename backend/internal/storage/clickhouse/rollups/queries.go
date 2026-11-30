package rollups

import _ "embed"

//go:embed sql/select_dirty_minutes.sql
var selectDirtyMinutesSQL string

//go:embed sql/insert_span_rollups.sql
var insertSpanRollupsSQL string

//go:embed sql/insert_rollup_completion.sql
var insertRollupCompletionSQL string

//go:embed sql/server_time.sql
var serverTimeSQL string
