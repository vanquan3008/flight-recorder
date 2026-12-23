package logs

import (
	"encoding/json"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

const (
	logPageBytes = 4 << 20
	// pageBlockRows bounds what one block of very wide logs holds in memory. The driver decodes whole
	// blocks, and a page that reaches its byte budget leaves the rest unread.
	pageBlockRows = 16
)

type logRows interface {
	Next() bool
	Scan(any) error
	Err() error
}

// readLogPage reads logs until the page reaches its byte budget, and reports whether it left any out.
// It drops the copies of a log that a retry stored twice; the sort order puts them together.
func readLogPage(rows logRows) (records []query.LogRecord, cut bool, err error) {
	records = []query.LogRecord{}
	size := 2
	for rows.Next() {
		var row storedLog
		if err := rows.Scan(&row); err != nil {
			return nil, false, err
		}
		if len(records) > 0 && records[len(records)-1].EventID == row.EventID {
			continue
		}
		record, err := row.record()
		if err != nil {
			return nil, false, err
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return nil, false, err
		}
		if len(encoded) > client.MaxResultBytes {
			return nil, false, client.ErrResultTooLarge
		}
		if len(records) > 0 && size+len(encoded)+1 > logPageBytes {
			return records, true, nil
		}
		size += len(encoded) + 1
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	return records, false, nil
}
