package client

import (
	"strings"
	"testing"
	"time"
)

func TestAddHourRangeCoversTheWholeTimeRange(t *testing.T) {
	from := time.Date(2026, 11, 22, 11, 20, 30, 5, time.FixedZone("ICT", 7*3600))
	to := time.Date(2026, 11, 22, 19, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	parameters := map[string]string{}
	where := AddHourRange(nil, parameters, "occurred_at", from, to)
	if strings.Join(where, " AND ") != "toStartOfHour(occurred_at) >= {hour_from:DateTime64(9, 'UTC')} AND toStartOfHour(occurred_at) <= {hour_to:DateTime64(9, 'UTC')}" {
		t.Fatalf("terms = %q", where)
	}
	// The hour that holds each bound is kept, so no row of the range is excluded.
	if parameters["hour_from"] != "2026-11-22 04:00:00" || parameters["hour_to"] != "2026-11-22 12:00:00" {
		t.Fatalf("parameters = %v", parameters)
	}
	if where := AddHourRange([]string{"a"}, map[string]string{}, "occurred_at", time.Time{}, time.Time{}); len(where) != 1 {
		t.Fatalf("zero bounds added %q", where)
	}
}
