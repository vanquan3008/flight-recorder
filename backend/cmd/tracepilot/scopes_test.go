package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	ingestotlp "github.com/vanquan3008/tracepilot/internal/ingest/otlp"
)

type fakeScopeSource struct {
	projects     map[string]auth.Project
	environments map[string][]auth.Environment
	lookups      int
	failure      error
}

func (source *fakeScopeSource) GetProject(_ context.Context, reference string) (auth.Project, error) {
	source.lookups++
	if source.failure != nil {
		return auth.Project{}, source.failure
	}
	if project, found := source.projects[reference]; found {
		return project, nil
	}
	return auth.Project{}, auth.ErrProjectNotFound
}

func (source *fakeScopeSource) ListEnvironments(_ context.Context, projectID string) ([]auth.Environment, error) {
	return source.environments[projectID], nil
}

func (source *fakeScopeSource) ListScopes(context.Context) ([]auth.Scope, error) {
	var scopes []auth.Scope
	for id, project := range source.projects {
		for _, environment := range source.environments[id] {
			scopes = append(scopes, auth.Scope{Project: project, Environment: environment})
		}
	}
	return scopes, nil
}

func newTestCatalog() (*scopeCatalog, *fakeScopeSource, config.IngestionConfig) {
	base := config.IngestionConfig{ProjectID: "default", ProjectSlug: "default", ProjectName: "Default", EnvironmentID: "env-default", EnvironmentName: "development", MaxRecordsPerRequest: 7}
	source := &fakeScopeSource{
		projects: map[string]auth.Project{"alpha": {ID: "alpha", Slug: "alpha", Name: "Alpha"}, "default": {ID: "default", Slug: "default", Name: "Default"}},
		environments: map[string][]auth.Environment{
			"alpha":   {{ID: "alpha-prod", ProjectID: "alpha", Name: "production"}, {ID: "alpha-stage", ProjectID: "alpha", Name: "staging"}},
			"default": {{ID: "env-default", ProjectID: "default", Name: "development"}},
		},
	}
	return newScopeCatalog(base, source), source, base
}

func TestConfiguredProjectResolvesWithoutALookup(t *testing.T) {
	catalog, source, base := newTestCatalog()
	for _, environment := range []string{"", "development", "env-default"} {
		scope, err := catalog.Resolve(context.Background(), "default", environment)
		if err != nil || scope.EnvironmentID != base.EnvironmentID {
			t.Fatalf("environment %q: scope %+v, error %v", environment, scope, err)
		}
	}
	if source.lookups != 0 {
		t.Fatalf("the configured project must not touch the database, got %d lookups", source.lookups)
	}
}

func TestOtherProjectsResolveByNameIDOrDefault(t *testing.T) {
	catalog, source, base := newTestCatalog()
	for environment, want := range map[string]string{"": "alpha-prod", "production": "alpha-prod", "staging": "alpha-stage", "alpha-stage": "alpha-stage"} {
		scope, err := catalog.Resolve(context.Background(), "alpha", environment)
		if err != nil || scope.EnvironmentID != want || scope.ProjectID != "alpha" || scope.ProjectSlug != "alpha" {
			t.Fatalf("environment %q: scope %+v, error %v", environment, scope, err)
		}
		if scope.MaxRecordsPerRequest != base.MaxRecordsPerRequest {
			t.Fatalf("a resolved scope must keep the configured limits, got max records %d", scope.MaxRecordsPerRequest)
		}
	}
	lookups := source.lookups
	if _, err := catalog.Resolve(context.Background(), "alpha", "staging"); err != nil || source.lookups != lookups {
		t.Fatalf("a repeated resolution must come from the cache (lookups %d -> %d, error %v)", lookups, source.lookups, err)
	}
}

func TestUnknownProjectsAndEnvironmentsAreRefused(t *testing.T) {
	catalog, _, _ := newTestCatalog()
	for _, testCase := range [][2]string{{"alpha", "qa"}, {"ghost", ""}, {"ghost", "production"}} {
		if _, err := catalog.Resolve(context.Background(), testCase[0], testCase[1]); !errors.Is(err, ingestotlp.ErrUnknownEnvironment) {
			t.Errorf("%v: error %v, want ErrUnknownEnvironment", testCase, err)
		}
	}
}

func TestLookupFailuresAreNotRemembered(t *testing.T) {
	catalog, source, _ := newTestCatalog()
	source.failure = errors.New("database unavailable")
	if _, err := catalog.Resolve(context.Background(), "alpha", ""); err == nil || errors.Is(err, ingestotlp.ErrUnknownEnvironment) {
		t.Fatalf("error %v, want the database failure", err)
	}
	source.failure = nil
	if scope, err := catalog.Resolve(context.Background(), "alpha", ""); err != nil || scope.ProjectID != "alpha" {
		t.Fatalf("after the database recovered: scope %+v, error %v", scope, err)
	}
}

func TestEveryEnvironmentIsListedForDetection(t *testing.T) {
	catalog, _, base := newTestCatalog()
	all, err := catalog.All(context.Background())
	if err != nil || len(all) != 3 {
		t.Fatalf("scopes %+v, error %v; want the default environment and alpha's two", all, err)
	}
	for _, scope := range all {
		if scope.ProjectID == "default" && scope.EnvironmentID != base.EnvironmentID {
			t.Fatalf("the configured project must keep its configured scope: %+v", scope)
		}
	}
}

func TestSingleScopeReusesBatchAndRejectsDeletedEnvironment(t *testing.T) {
	catalog, _, _ := newTestCatalog()
	points := []telemetry.MetricDataPoint{
		{ProjectID: "alpha", EnvironmentID: "alpha-prod"},
		{ProjectID: "alpha", EnvironmentID: "alpha-prod"},
	}
	calls := 0
	store := storeMetricsByScope(catalog, func(_ context.Context, scope config.IngestionConfig, batch []telemetry.MetricDataPoint) error {
		calls++
		if scope.EnvironmentID != "alpha-prod" || len(batch) != len(points) || &batch[0] != &points[0] {
			t.Fatal("expected the original batch in the resolved environment")
		}
		return nil
	})
	if err := store(context.Background(), points); err != nil {
		t.Fatal(err)
	}
	points[0].EnvironmentID = "deleted"
	if err := store(context.Background(), points[:1]); !errors.Is(err, telemetry.ErrInvalidEvent) || calls != 1 {
		t.Fatalf("deleted environment: calls=%d error=%v", calls, err)
	}
}

func TestMixedBatchesAreStoredPerScopeAndRefusedWhole(t *testing.T) {
	catalog, _, _ := newTestCatalog()
	var stored []string
	store := storeEventsByScope(catalog, func(_ context.Context, scope config.IngestionConfig, events []telemetry.Event) error {
		stored = append(stored, scope.ProjectID+"/"+scope.EnvironmentName+":"+string(rune('0'+len(events))))
		return nil
	})
	events := []telemetry.Event{
		{ProjectID: "alpha", Environment: "production", EnvironmentID: "alpha-prod"}, {ProjectID: "alpha", Environment: "production", EnvironmentID: "alpha-prod"},
		{ProjectID: "alpha", Environment: "staging", EnvironmentID: "alpha-stage"}, {ProjectID: "default", Environment: "development", EnvironmentID: "env-default"},
	}
	if err := store(context.Background(), events); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sortedCopy(stored), " "); got != "alpha/production:2 alpha/staging:1 default/development:1" {
		t.Fatalf("stored groups = %q", got)
	}

	stored = nil
	err := store(context.Background(), append(events, telemetry.Event{ProjectID: "alpha", Environment: "deleted", EnvironmentID: "deleted"}))
	if !errors.Is(err, telemetry.ErrInvalidEvent) || len(stored) != 0 {
		t.Fatalf("error %v, stored %v; an unresolvable scope must refuse the batch before any write, so the pipeline can isolate it", err, stored)
	}
}

func sortedCopy(values []string) []string {
	copied := append([]string(nil), values...)
	for i := range copied {
		for j := i + 1; j < len(copied); j++ {
			if copied[j] < copied[i] {
				copied[i], copied[j] = copied[j], copied[i]
			}
		}
	}
	return copied
}

func TestForgetEnvironmentsClearsNegativeCacheEntry(t *testing.T) {
	catalog, source, _ := newTestCatalog()
	if _, err := catalog.Resolve(context.Background(), "alpha", "qa"); !errors.Is(err, ingestotlp.ErrUnknownEnvironment) {
		t.Fatalf("expected ErrUnknownEnvironment, got %v", err)
	}
	source.environments["alpha"] = append(source.environments["alpha"], auth.Environment{ID: "alpha-qa", ProjectID: "alpha", Name: "qa"})
	catalog.ForgetProject("alpha")
	scope, err := catalog.Resolve(context.Background(), "alpha", "qa")
	if err != nil || scope.EnvironmentID != "alpha-qa" {
		t.Fatalf("expected new environment after ForgetProject, got scope=%+v err=%v", scope, err)
	}
}

func TestScopeCatalogRespectsCustomCacheTTLAndLimit(t *testing.T) {
	catalog, source, _ := newTestCatalog()
	current := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	catalog.now = func() time.Time { return current }
	catalog.withCache(5*time.Second, 1)

	if _, err := catalog.Resolve(context.Background(), "alpha", "production"); err != nil {
		t.Fatal(err)
	}
	lookups := source.lookups
	current = current.Add(4 * time.Second)
	if _, err := catalog.Resolve(context.Background(), "alpha", "production"); err != nil || source.lookups != lookups {
		t.Fatalf("expected cached lookup before custom TTL expiry, lookups %d -> %d, err=%v", lookups, source.lookups, err)
	}
	current = current.Add(2 * time.Second)
	if _, err := catalog.Resolve(context.Background(), "alpha", "production"); err != nil || source.lookups == lookups {
		t.Fatalf("expected cache miss after custom TTL expiry, lookups stayed %d, err=%v", source.lookups, err)
	}
}

type blockingScopeSource struct {
	calls   atomic.Int64
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (source *blockingScopeSource) GetProject(_ context.Context, id string) (auth.Project, error) {
	source.calls.Add(1)
	source.once.Do(func() { close(source.started) })
	<-source.release
	return auth.Project{ID: id, Slug: id, Name: id}, nil
}

func (source *blockingScopeSource) ListEnvironments(_ context.Context, projectID string) ([]auth.Environment, error) {
	return []auth.Environment{{ID: projectID + "-prod", ProjectID: projectID, Name: "production"}}, nil
}

func (source *blockingScopeSource) ListScopes(context.Context) ([]auth.Scope, error) { return nil, nil }

func TestScopeCatalogCoalescesConcurrentMisses(t *testing.T) {
	source := &blockingScopeSource{started: make(chan struct{}), release: make(chan struct{})}
	base := config.IngestionConfig{ProjectID: "default", EnvironmentID: "env-default", EnvironmentName: "development"}
	catalog := newScopeCatalog(base, source)

	const callers = 8
	var wg sync.WaitGroup
	wg.Add(callers)
	errs := make(chan error, callers)
	for range callers {
		go func() {
			defer wg.Done()
			scope, err := catalog.Resolve(context.Background(), "alpha", "production")
			if err == nil && scope.EnvironmentID != "alpha-prod" {
				err = errors.New("unexpected environment ID")
			}
			errs <- err
		}()
	}
	<-source.started
	close(source.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls := source.calls.Load(); calls != 1 {
		t.Fatalf("expected concurrent misses to collapse to 1 lookup, got %d", calls)
	}
}
