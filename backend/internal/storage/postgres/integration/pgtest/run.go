package pgtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/migrations"
)

// Run gives a feature's tests their own migrated database. In particular,
// retention tests may delete globally expired data without touching another
// package's fixtures when go test runs packages concurrently.
func Run(tests *testing.M, feature string) (code int) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		return tests.Run()
	}
	if os.Getenv("TRACEPILOT_DATABASE_URL") == "" {
		fmt.Fprintln(os.Stderr, "TRACEPILOT_DATABASE_URL is required for disposable feature databases")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	endpoint, err := url.Parse(os.Getenv("TRACEPILOT_DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid disposable PostgreSQL test URL")
		return 1
	}
	admin, err := pgx.Connect(ctx, endpoint.String())
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect to disposable PostgreSQL test server:", err)
		return 1
	}
	defer admin.Close(context.Background())
	name := fmt.Sprintf("tracepilot_%s_%d", feature, time.Now().UnixNano())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		fmt.Fprintln(os.Stderr, "create disposable feature database:", err)
		return 1
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP DATABASE "+quoted+" WITH (FORCE)"); err != nil {
			fmt.Fprintln(os.Stderr, "drop disposable feature database:", err)
			code = 1
		}
	}()
	endpoint.Path = "/" + name
	if _, err := migrations.Run(ctx, endpoint.String(), "up", 0); err != nil {
		fmt.Fprintln(os.Stderr, "migrate disposable feature database:", err)
		return 1
	}
	if err := os.Setenv("TRACEPILOT_DATABASE_URL", endpoint.String()); err != nil {
		fmt.Fprintln(os.Stderr, "configure disposable feature database:", err)
		return 1
	}
	return tests.Run()
}
