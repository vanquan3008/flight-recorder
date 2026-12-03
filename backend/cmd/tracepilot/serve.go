package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/observability/logging"
)

// runServer runs the API, the OTLP receiver and the background workers until SIGINT or
// SIGTERM, then drains the ingestion pipelines.
func runServer(arguments []string) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	if err := flags.Parse(arguments); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		slog.Error("serve does not accept positional arguments")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		return 2
	}
	logger := logging.NewLogger(os.Stdout, &logging.Options{
		Level: cfg.Observability.LogLevel, Format: cfg.Observability.LogFormat,
		ServiceName: "tracepilot", ServiceVersion: version,
	})
	slog.SetDefault(logger)
	if err := ensureJWTSecret(&cfg, logger); err != nil {
		logger.Error("invalid authentication configuration", "error", err)
		return 1
	}

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	server, err := newApp(ctx, cfg, logger)
	if err != nil {
		logger.Error("startup failed", "error", err)
		return 1
	}
	defer server.close()
	if err := ctx.Err(); err != nil {
		logger.Info("startup interrupted", "error", err)
		return 0
	}
	return server.run(ctx)
}
