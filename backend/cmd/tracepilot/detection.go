package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vanquan3008/tracepilot/internal/application/alerting"
	"github.com/vanquan3008/tracepilot/internal/application/detection"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/rollups"
)

type detectionTelemetry interface {
	alerting.Telemetry
	DetectServiceEvidence(context.Context, config.IngestionConfig, time.Time) ([]analysis.DetectedEvidence, error)
	DetectDependencyEvidence(context.Context, config.IngestionConfig, time.Time) ([]analysis.DetectedEvidence, error)
	DetectMetricEvidence(context.Context, config.IngestionConfig, time.Time) ([]analysis.DetectedEvidence, error)
	RefreshSpanRollups(context.Context) (int, error)
}

type incidentPersister interface {
	alertRuleStore
	PersistObservabilityIncident(context.Context, config.IngestionConfig, string, time.Time, []analysis.Evidence) error
}

type alertRuleStore interface {
	EnabledAlertRules(context.Context, string, string) ([]alert.Rule, error)
	SaveAlertStep(context.Context, config.IngestionConfig, alert.Rule, *alert.State, alert.Step, alert.Sample, bool) error
	MarkAlertRulesEvaluated(context.Context, string, []alert.Rule, time.Time) error
}

// scopedAlertStore saves alerts under the ingestion scope they were evaluated for.
type scopedAlertStore struct {
	alertRuleStore
	ingestion config.IngestionConfig
}

func (store scopedAlertStore) SaveAlertStep(ctx context.Context, _ alerting.Scope, rule alert.Rule, previous *alert.State, step alert.Step, sample alert.Sample, quiet bool) error {
	return store.alertRuleStore.SaveAlertStep(ctx, store.ingestion, rule, previous, step, sample, quiet)
}

// evaluateScope runs the alert rules and the baseline detectors of one environment. A failure of one
// does not stop the other. Rules go first: people wrote them, so slow detectors must not delay them.
func evaluateScope(ctx context.Context, telemetry detectionTelemetry, metadata incidentPersister, scope config.IngestionConfig, now time.Time) (int, error) {
	breaches, alertError := alerting.NewEvaluator(telemetry, scopedAlertStore{alertRuleStore: metadata, ingestion: scope}).
		Run(ctx, alerting.Scope{ProjectID: scope.ProjectID, EnvironmentID: scope.EnvironmentID}, now)
	anomalies, detectError := detectionServiceFor(telemetry, metadata, scope).Run(ctx, now)
	return breaches + anomalies, errors.Join(alertError, detectError)
}

type incidentStore struct {
	store     incidentPersister
	ingestion config.IngestionConfig
}

func (store incidentStore) PersistObservabilityIncident(ctx context.Context, service string, end time.Time, evidence []analysis.Evidence) error {
	return store.store.PersistObservabilityIncident(ctx, store.ingestion, service, end, evidence)
}

func detectionServiceFor(telemetry detectionTelemetry, metadata incidentPersister, scope config.IngestionConfig) *detection.Service {
	bind := func(detect func(context.Context, config.IngestionConfig, time.Time) ([]analysis.DetectedEvidence, error)) detection.Detector {
		return detection.DetectorFunc(func(ctx context.Context, end time.Time) ([]analysis.DetectedEvidence, error) {
			return detect(ctx, scope, end)
		})
	}
	return detection.NewService(incidentStore{store: metadata, ingestion: scope},
		bind(telemetry.DetectServiceEvidence), bind(telemetry.DetectDependencyEvidence), bind(telemetry.DetectMetricEvidence))
}

const (
	maxConcurrentDetection = 4
	// scopeDetectionTimeout bounds one environment's detection pass.
	scopeDetectionTimeout = 30 * time.Second
)

// rollupTimeout bounds the minute rollup refresh that runs before each detection pass.
const rollupTimeout = 20 * time.Second

// refreshRollups repeats refresh passes until one returns less than a full
// batch, so a backlog larger than one batch (many active environments, or a
// catch-up after downtime) drains within one run instead of growing by the
// excess every minute. ctx bounds the total time.
func refreshRollups(ctx context.Context, refresh func(context.Context) (int, error), batch int) (int, error) {
	total := 0
	for {
		count, err := refresh(ctx)
		total += count
		if err != nil || count < batch {
			return total, err
		}
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
	}
}

func buildObservabilityDetectionFunc(scopes *scopeCatalog, telemetry detectionTelemetry, metadata incidentPersister, selfMetrics *metrics.Registry, clock func() time.Time) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		startedAt := time.Now()
		rollupCtx, cancelRollup := context.WithTimeout(ctx, rollupTimeout)
		minutes, rollupError := refreshRollups(rollupCtx, telemetry.RefreshSpanRollups, rollups.Batch)
		cancelRollup()
		selfMetrics.ObserveSpanRollup(minutes, rollupError != nil)
		all, listError := scopes.All(ctx)
		if listError != nil {
			selfMetrics.ObserveIncidentDetection(time.Since(startedAt), 0, true)
			return 0, errors.Join(rollupError, listError)
		}
		if len(all) == 0 {
			selfMetrics.ObserveIncidentDetection(time.Since(startedAt), 0, rollupError != nil)
			return 0, rollupError
		}
		workerCount := min(len(all), maxConcurrentDetection)
		jobs := make(chan config.IngestionConfig, len(all))
		for _, scope := range all {
			jobs <- scope
		}
		close(jobs)

		var (
			mu       sync.Mutex
			total    int
			runError = rollupError
			wg       sync.WaitGroup
			now      = clock()
		)
		for range workerCount {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for scope := range jobs {
					if ctx.Err() != nil {
						return
					}
					scopeCtx, cancel := context.WithTimeout(ctx, scopeDetectionTimeout)
					count, evaluateError := evaluateScope(scopeCtx, telemetry, metadata, scope, now)
					cancel()
					mu.Lock()
					total += count
					runError = errors.Join(runError, evaluateError)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		selfMetrics.ObserveIncidentDetection(time.Since(startedAt), total, runError != nil)
		return total, runError
	}
}
