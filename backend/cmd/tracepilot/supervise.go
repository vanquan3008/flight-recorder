package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
)

const (
	minRestartBackoff = time.Second
	maxRestartBackoff = 30 * time.Second
	stableRunDuration = time.Minute
)

// component is a long-running server or background worker. A critical component that stops
// stops the process; any other is restarted with backoff.
type component struct {
	name     string
	critical bool
	run      func(context.Context) error
}

// superviseComponents runs every component until ctx ends or a critical component fails.
func superviseComponents(ctx context.Context, logger *slog.Logger, components []component) error {
	logger.Info("starting component supervisor", "components", len(components))

	group, groupCtx := errgroup.WithContext(ctx)
	started := time.Now()

	for _, current := range components {
		group.Go(func() error {
			if current.critical {
				return runComponent(groupCtx, logger, current.name, current.run)
			}
			return runResilientComponent(groupCtx, logger, current.name, current.run)
		})
	}

	err := group.Wait()
	duration := time.Since(started)

	if err != nil {
		logger.Error("component supervisor stopped with error",
			"error", err,
			"uptime", duration.String(),
		)
		return err
	}

	logger.Info("component supervisor stopped",
		"uptime", duration.String(),
		"reason", "shutdown",
	)

	return nil
}

func runComponent(ctx context.Context, logger *slog.Logger, name string, run func(context.Context) error) error {
	log := logger.With("component", name, "critical", true)
	started := time.Now()
	log.Info("component starting")

	err := run(ctx)
	duration := time.Since(started)
	if err == nil {
		if ctx.Err() != nil {
			log.Info("component stopped",
				"reason", "shutdown",
				"uptime", duration,
			)
			return nil
		}
		log.Error("critical component exited unexpectedly",
			"uptime", duration,
		)
		return fmt.Errorf("%s stopped unexpectedly", name)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, http.ErrServerClosed) {
		log.Info("component stopped",
			"reason", "shutdown",
			"error", err,
			"uptime", duration,
		)
		return nil
	}

	log.Error("critical component failed",
		"error", err,
		"uptime", duration,
	)
	return fmt.Errorf("%s: %w", name, err)
}

// runResilientComponent restarts a background worker that stops, backing off from one second to
// thirty; a run that lasted a minute resets the backoff.
func runResilientComponent(ctx context.Context, logger *slog.Logger, name string, run func(context.Context) error) error {
	log := logger.With("component", name, "critical", false)
	backoff := minRestartBackoff
	restarts := uint64(0)
	started := time.Now()
	log.Info("background worker starting")

	for ctx.Err() == nil {
		runStarted := time.Now()
		err := run(ctx)
		runDuration := time.Since(runStarted)
		if ctx.Err() != nil {
			break
		}
		if runDuration >= stableRunDuration {
			backoff = minRestartBackoff
		}

		restarts++

		if err != nil {
			log.Error("background worker failed",
				"error", err,
				"run_duration", runDuration.String(),
				"restart_count", restarts,
				"retry_in", backoff.String(),
			)
		} else {
			log.Warn("background worker exited unexpectedly",
				"run_duration", runDuration.String(),
				"restart_count", restarts,
				"retry_in", backoff.String(),
			)
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			log.Info("background worker restart cancelled",
				"restart_count", restarts,
			)
			return nil
		case <-timer.C:
		}

		backoff = min(backoff*2, maxRestartBackoff)

		log.Info("background worker restarting",
			"restart_count", restarts,
		)
	}

	log.Info("background worker stopped",
		"reason", "shutdown",
		"uptime", time.Since(started).String(),
		"restart_count", restarts,
	)

	return nil
}

// drainPipelines stops both ingestion pipelines at once; each persists what it holds before ctx
// ends. Exporters retry anything left unacknowledged.
func drainPipelines(ctx context.Context, logger *slog.Logger, events *pipeline.Pipeline, points *pipeline.MetricsPipeline) error {
	log := logger.With("component", "ingestion")
	stops := []struct {
		name string
		stop func(context.Context) error
	}{{"events", events.Shutdown}, {"metrics", points.Shutdown}}
	errs := make([]error, len(stops))
	var group sync.WaitGroup
	for index, pipe := range stops {
		group.Go(func() {
			started := time.Now()
			if err := pipe.stop(ctx); err != nil {
				log.Error("pipeline drain failed", "pipeline", pipe.name, "error", err, "duration", time.Since(started))
				errs[index] = err
				return
			}
			log.Info("pipeline drained", "pipeline", pipe.name, "duration", time.Since(started))
		})
	}
	group.Wait()
	return errors.Join(errs...)
}
