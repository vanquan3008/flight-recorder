// Command tracepilot runs the TracePilot server and its operator commands.
package main

import (
	"log/slog"
	"os"

	"github.com/vanquan3008/tracepilot/internal/observability/logging"
)

// Set at build time with -ldflags.
var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
)

const usage = "tracepilot <serve|migrate|create-admin|healthcheck|version>"

func main() {
	os.Exit(run(os.Args[1:]))
}

// run dispatches a sub-command and returns the process exit code: 0 on success, 1 when the
// command failed, and 2 when it was called incorrectly.
func run(args []string) int {
	slog.SetDefault(logging.NewLogger(os.Stdout, &logging.Options{ServiceName: "tracepilot", ServiceVersion: version}))
	if len(args) == 0 {
		slog.Error("missing sub-command", "usage", usage)
		return 2
	}
	switch command, arguments := args[0], args[1:]; command {
	case "serve":
		return runServer(arguments)
	case "migrate":
		return runMigrations(arguments)
	case "create-admin":
		return runCreateAdmin(arguments, os.Stdin)
	case "healthcheck":
		return healthcheck()
	case "version":
		slog.Info("TracePilot version", "version", version, "commit", commit, "built", buildTime)
		return 0
	default:
		slog.Error("unknown sub-command", "subcommand", command, "usage", usage)
		return 2
	}
}
