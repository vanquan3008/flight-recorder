package logs

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// logKey is where a log sits in the table's sort key within its environment.
type logKey struct {
	OccurredAt time.Time `ch:"occurred_at"`
	ID         string    `ch:"id"`
}

// pageKeys returns the keys of up to count matching logs, newest first and each once. It reads without
// FINAL, because merging on read would visit the whole time window instead of stopping at a full page.
// A log that an exporter retry stored twice therefore comes back twice, next to its copy, until the
// parts merge; reading on from the last key makes up for the copies.
func (store *Logs) pageKeys(ctx context.Context, projectID string, filter query.LogFilter, count int) ([]logKey, error) {
	keys := make([]logKey, 0, count)
	for {
		where, parameters, err := store.logFilter(projectID, filter)
		if err != nil {
			return nil, err
		}
		parameters["limit"] = strconv.Itoa(count)
		rows, err := client.QueryRows[logKey](ctx, store.client, fmt.Sprintf(listLogKeysSQL, strings.Join(where, " AND ")), parameters)
		if err != nil {
			return nil, err
		}
		for _, key := range rows {
			if key.OccurredAt.IsZero() || !telemetry.ValidUUID(key.ID) {
				return nil, errors.New("decode ClickHouse logs")
			}
			if len(keys) == 0 || keys[len(keys)-1] != key {
				keys = append(keys, key)
			}
			if len(keys) == count {
				return keys, nil
			}
		}
		if len(rows) < count {
			return keys, nil
		}
		last := rows[len(rows)-1]
		filter.Before, filter.CursorID = last.OccurredAt, last.ID
	}
}

// inKeys matches exactly these logs through the sort key. The keys travel as one array: ClickHouse
// analyzes a parameter per key about ten times slower than it reads a full page.
func inKeys(keys []logKey, parameters map[string]string) string {
	list := make([]string, len(keys))
	for index, key := range keys {
		list[index] = "('" + client.Time(key.OccurredAt) + "','" + key.ID + "')"
	}
	parameters["keys"] = "[" + strings.Join(list, ",") + "]"
	return "(occurred_at, event_id) IN {keys:Array(Tuple(DateTime64(9, 'UTC'), UUID))}"
}
