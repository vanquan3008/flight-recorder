package client

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"
)

func TestSafeErrorKeepsTheCauseWithoutLeakingContent(t *testing.T) {
	const secret = "private telemetry SELECT password"
	for name, test := range map[string]struct {
		failure error
		is      error
		text    string
	}{
		"server exception": {failure: &clickhouse.Exception{Code: 241, Message: secret}, text: "code 241"},
		"authentication":   {failure: &clickhouse.Exception{Code: 516, Message: secret}, text: "code 516"},
		"result too large": {failure: &clickhouse.Exception{Code: 396, Message: secret}, is: ErrResultTooLarge, text: "code 396"},
		"cancelled":        {failure: context.Canceled, is: context.Canceled},
		"deadline":         {failure: context.DeadlineExceeded, is: context.DeadlineExceeded},
		"server deadline":  {failure: &clickhouse.Exception{Code: 159, Message: secret}, is: context.DeadlineExceeded, text: "code 159"},
		"pool exhausted":   {failure: clickhouse.ErrAcquireConnTimeout, is: context.DeadlineExceeded},
		"network":          {failure: &net.OpError{Op: "dial", Err: errors.New(secret)}, text: "connection failed"},
		"unknown":          {failure: errors.New(secret), text: "query failed"},
	} {
		t.Run(name, func(t *testing.T) {
			err := safeError(context.Background(), test.failure, "query failed")
			if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "password") {
				t.Fatalf("missing or leaking error: %v", err)
			}
			if test.is != nil && !errors.Is(err, test.is) {
				t.Errorf("error %v, want %v", err, test.is)
			}
			if !strings.Contains(err.Error(), test.text) {
				t.Errorf("error %q, want it to mention %q", err, test.text)
			}
		})
	}
}

// A caller that gave up must see why, whatever the driver reported afterwards.
func TestSafeErrorPrefersTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := safeError(ctx, &clickhouse.Exception{Code: 394}, "query failed"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestIsUnknownDatabaseReadsTheExceptionCode(t *testing.T) {
	ctx := context.Background()
	if !IsUnknownDatabase(safeError(ctx, &clickhouse.Exception{Code: 81}, "query failed")) {
		t.Error("code 81 must mean the database does not exist")
	}
	if IsUnknownDatabase(safeError(ctx, &clickhouse.Exception{Code: 60}, "query failed")) || IsUnknownDatabase(nil) {
		t.Error("another failure was taken for a missing database")
	}
}
