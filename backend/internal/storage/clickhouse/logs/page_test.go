package logs

import (
	"errors"
	"strings"
	"testing"
)

type pageRows struct {
	rows  []storedLog
	index int
	err   error
}

func (rows *pageRows) Next() bool { return rows.index < len(rows.rows) }
func (rows *pageRows) Scan(value any) error {
	*value.(*storedLog) = rows.rows[rows.index]
	rows.index++
	return nil
}
func (rows *pageRows) Err() error { return rows.err }

func TestLogPageStopsAtBytesAndResumesWithoutLosingTheNextRow(t *testing.T) {
	rows := make([]storedLog, 100)
	for index := range rows {
		rows[index] = storedLog{EventID: string(rune('a' + index)), Body: strings.Repeat("x", 400<<10)}
	}
	first, more, err := readLogPage(&pageRows{rows: rows}, 100)
	if err != nil || !more || len(first) != 10 {
		t.Fatalf("first page = %d, more=%t, %v", len(first), more, err)
	}
	next, _, err := readLogPage(&pageRows{rows: rows[len(first):]}, 100)
	if err != nil || len(next) == 0 || next[0].EventID != rows[len(first)].EventID {
		t.Fatalf("continuation lost its first row: %+v, %v", next, err)
	}
}

func TestLogPageDiscardsResultsOnReadError(t *testing.T) {
	problem := errors.New("interrupted result")
	got, more, err := readLogPage(&pageRows{rows: []storedLog{{Body: "ok"}}, err: problem}, 100)
	if got != nil || more || !errors.Is(err, problem) {
		t.Fatalf("%+v, %t, %v", got, more, err)
	}
}
