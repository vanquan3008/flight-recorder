// Package failures keeps the failing spans and logs that incidents link to, with the fields the
// ingest normalizer derived, so an incident timeline reads one small table instead of
// re-deriving them from raw spans and logs.
package failures

import "github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"

// Failures reads and writes through one shared ClickHouse client.
type Failures struct{ client *client.Client }

func New(clickhouse *client.Client) *Failures { return &Failures{client: clickhouse} }
