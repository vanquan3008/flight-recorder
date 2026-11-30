package metrics

import "github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"

type Metrics struct{ client *client.Client }

func New(clickhouse *client.Client) *Metrics { return &Metrics{client: clickhouse} }
