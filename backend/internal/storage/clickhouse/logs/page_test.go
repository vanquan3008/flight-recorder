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
	first, more, err := readLogPage(&pageRows{rows: rows})
	if err != nil || !more || len(first) != 10 {
		t.Fatalf("first page = %d, more=%t, %v", len(first), more, err)
	}
	next, _, err := readLogPage(&pageRows{rows: rows[len(first):]})
	if err != nil || len(next) == 0 || next[0].EventID != rows[len(first)].EventID {
		t.Fatalf("continuation lost its first row: %+v, %v", next, err)
	}
}

func TestLogPageDiscardsResultsOnReadError(t *testing.T) {
	problem := errors.New("interrupted result")
	got, more, err := readLogPage(&pageRows{rows: []storedLog{{Body: "ok"}}, err: problem})
	if got != nil || more || !errors.Is(err, problem) {
		t.Fatalf("%+v, %t, %v", got, more, err)
	}
}

func TestLogPageDropsCopies(t *testing.T) {
	rows := []storedLog{{EventID: "c"}, {EventID: "c"}, {EventID: "b"}, {EventID: "b"}, {EventID: "b"}, {EventID: "a"}}
	got, cut, err := readLogPage(&pageRows{rows: rows})
	if err != nil || cut || len(got) != 3 || got[0].EventID != "c" || got[1].EventID != "b" || got[2].EventID != "a" {
		t.Fatalf("page = %+v, cut=%t, %v", got, cut, err)
	}
}
