package client

import (
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
)

func TestSchemaStatementsOutlastTheRequestTimeout(t *testing.T) {
	configuration := config.ClickHouseConfig{RequestTimeout: 10 * time.Second, MigrationTimeout: 30 * time.Minute}
	options, err := driverOptions(configuration, "tracepilot")
	if err != nil {
		t.Fatal(err)
	}
	if limit := options.Settings["max_execution_time"]; limit != 10 {
		t.Fatalf("connection max_execution_time = %v, want the 10 s request timeout", limit)
	}
	// The server enforces max_execution_time. Without the override a migration that copies a
	// table would stop after the request timeout, not the migration timeout.
	settings := schemaSettings(configuration)
	if limit := settings["max_execution_time"]; limit != 1800 {
		t.Fatalf("migration max_execution_time = %v, want the 30 min migration timeout", limit)
	}
	if materialize := settings["materialize_ttl_after_modify"]; materialize != 0 {
		t.Fatalf("materialize_ttl_after_modify = %v, want 0 so a TTL change never rewrites history", materialize)
	}
}

func TestExecutionSecondsNeverMeansUnlimited(t *testing.T) {
	// Zero would disable the server's limit, so a sub-second timeout rounds up to one second.
	for _, test := range []struct {
		timeout time.Duration
		want    int
	}{{0, 1}, {500 * time.Millisecond, 1}, {10 * time.Second, 10}, {90 * time.Second, 90}} {
		if got := executionSeconds(test.timeout); got != test.want {
			t.Errorf("executionSeconds(%v) = %d, want %d", test.timeout, got, test.want)
		}
	}
}
