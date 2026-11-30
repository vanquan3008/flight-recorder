package logs

import (
	"encoding/json"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

const logPageBytes = 4 << 20

type logRows interface {
	Next() bool
	Scan(any) error
	Err() error
}

func readLogPage(rows logRows, limit int) ([]query.LogRecord, bool, error) {
	records := make([]query.LogRecord, 0, limit)
	size := 2
	for rows.Next() {
		if len(records) == limit {
			return records, true, nil
		}
		var row storedLog
		if err := rows.Scan(&row); err != nil {
			return nil, false, err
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
