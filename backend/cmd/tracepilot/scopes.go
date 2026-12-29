package main

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	ingestotlp "github.com/vanquan3008/tracepilot/internal/ingest/otlp"
)

// scopeSource is the part of the database the catalog reads.
type scopeSource interface {
	GetProject(context.Context, string) (auth.Project, error)
	ListEnvironments(context.Context, string) ([]auth.Environment, error)
	ListScopes(context.Context) ([]auth.Scope, error)
}

const (
	scopeCacheTTL = 30 * time.Second
	// scopeCacheLimit bounds the cache; senders choose the environment text, so it must not grow without limit.
	scopeCacheLimit    = 1024
	scopeLookupTimeout = 5 * time.Second
)

type cachedScope struct {
	scope    config.IngestionConfig
	err      error
	loadedAt time.Time
}

type scopeLoadResult struct {
	scope config.IngestionConfig
	stale bool
}

// scopeCatalog resolves and briefly caches ingestion scopes per project/environment.
type scopeCatalog struct {
	base       config.IngestionConfig
	source     scopeSource
	now        func() time.Time
	cacheTTL   time.Duration
	cacheLimit int
	flight     singleflight.Group

	mu           sync.RWMutex
	cache        map[string]cachedScope
	nextRevision uint64
	revisions    map[string]uint64
}

func newScopeCatalog(base config.IngestionConfig, source scopeSource) *scopeCatalog {
	return &scopeCatalog{
		base:       base,
		source:     source,
		now:        time.Now,
		cacheTTL:   scopeCacheTTL,
		cacheLimit: scopeCacheLimit,
		cache:      make(map[string]cachedScope),
		revisions:  make(map[string]uint64),
	}
}

// withCache overrides the default TTL and capacity limit when positive values are provided.
func (catalog *scopeCatalog) withCache(ttl time.Duration, limit int) *scopeCatalog {
	if ttl > 0 {
		catalog.cacheTTL = ttl
	}
	if limit > 0 {
		catalog.cacheLimit = limit
	}
	return catalog
}

func (catalog *scopeCatalog) scopeFor(project auth.Project, environment auth.Environment) config.IngestionConfig {
	scope := catalog.base
	scope.ProjectID, scope.ProjectSlug, scope.ProjectName = project.ID, project.Slug, project.Name
	scope.EnvironmentID, scope.EnvironmentName = environment.ID, environment.Name
	return scope
}

// Resolve returns the ingestion scope for a project and optional environment name/ID.
func (catalog *scopeCatalog) Resolve(ctx context.Context, projectID, environment string) (config.IngestionConfig, error) {
	// 1. Fast-path the default configured scope
	base := catalog.base
	if projectID == base.ProjectID && (environment == "" || environment == base.EnvironmentName || environment == base.EnvironmentID) {
		return base, nil
	}

	key := projectID + "\x00" + environment
	for ctx.Err() == nil {
		// 2. Check TTL cache under read lock
		now := catalog.now()
		catalog.mu.RLock()
		entry, cached := catalog.cache[key]
		revision := catalog.revisions[projectID]
		catalog.mu.RUnlock()
		if cached && now.Sub(entry.loadedAt) < catalog.cacheTTL {
			return entry.scope, entry.err
		}

		// 3. Coalesce concurrent misses for the same key and avoid caching stale reads after invalidation.
		lookup := catalog.flight.DoChan(key, func() (any, error) {
			lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), scopeLookupTimeout)
			defer cancel()
			loadedAt := catalog.now()
			scope, resolveError := catalog.load(lookupCtx, projectID, environment)
			if resolveError != nil && !errors.Is(resolveError, ingestotlp.ErrUnknownEnvironment) {
				return scopeLoadResult{}, resolveError
			}
			catalog.mu.Lock()
			stale := catalog.revisions[projectID] != revision
			if !stale {
				if len(catalog.cache) >= catalog.cacheLimit {
					catalog.evictLocked(loadedAt)
				}
				catalog.cache[key] = cachedScope{scope: scope, err: resolveError, loadedAt: loadedAt}
			}
			catalog.mu.Unlock()
			if stale {
				return scopeLoadResult{stale: true}, nil
			}
			return scopeLoadResult{scope: scope}, resolveError
		})
		select {
		case <-ctx.Done():
			return config.IngestionConfig{}, ctx.Err()
		case outcome := <-lookup:
			if outcome.Err != nil {
				return config.IngestionConfig{}, outcome.Err
			}
			if result := outcome.Val.(scopeLoadResult); !result.stale {
				return result.scope, nil
			}
		}
	}
	return config.IngestionConfig{}, ctx.Err()
}

func (catalog *scopeCatalog) evictLocked(now time.Time) {
	for k, entry := range catalog.cache {
		if now.Sub(entry.loadedAt) >= catalog.cacheTTL {
			delete(catalog.cache, k)
		}
	}
	if len(catalog.cache) < catalog.cacheLimit {
		return
	}
	type agedKey struct {
		key      string
		loadedAt time.Time
	}
	entries := make([]agedKey, 0, len(catalog.cache))
	for k, entry := range catalog.cache {
		entries = append(entries, agedKey{key: k, loadedAt: entry.loadedAt})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].loadedAt.Before(entries[j].loadedAt)
	})
	removeCount := min(len(entries), max(1, catalog.cacheLimit/4))
	for i := range removeCount {
		delete(catalog.cache, entries[i].key)
	}
}

// ForgetProject clears cached scope entries for projectID.
func (catalog *scopeCatalog) ForgetProject(projectID string) {
	catalog.ForgetEnvironments(projectID)
}

// ForgetEnvironments clears cached scope entries (including negative unknown-environment entries) for projectID.
func (catalog *scopeCatalog) ForgetEnvironments(projectID string) {
	prefix := projectID + "\x00"
	var forgotten []string
	catalog.mu.Lock()
	catalog.nextRevision++
	catalog.revisions[projectID] = catalog.nextRevision
	for key := range catalog.cache {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(catalog.cache, key)
			forgotten = append(forgotten, key)
		}
	}
	catalog.mu.Unlock()
	for _, key := range forgotten {
		catalog.flight.Forget(key)
	}
}

func (catalog *scopeCatalog) load(ctx context.Context, projectID, environment string) (config.IngestionConfig, error) {
	project, projectError := catalog.source.GetProject(ctx, projectID)
	if errors.Is(projectError, auth.ErrProjectNotFound) {
		return config.IngestionConfig{}, ingestotlp.ErrUnknownEnvironment
	}
	if projectError != nil {
		return config.IngestionConfig{}, projectError
	}
	environments, listError := catalog.source.ListEnvironments(ctx, project.ID)
	if listError != nil {
		return config.IngestionConfig{}, listError
	}
	for _, candidate := range environments {
		if environment == "" || candidate.ID == environment || candidate.Name == environment {
			return catalog.scopeFor(project, candidate), nil
		}
	}
	return config.IngestionConfig{}, ingestotlp.ErrUnknownEnvironment
}

// All lists every project environment, for work that runs in each of them.
func (catalog *scopeCatalog) All(ctx context.Context) ([]config.IngestionConfig, error) {
	scopes, listError := catalog.source.ListScopes(ctx)
	if listError != nil {
		return nil, listError
	}
	all := make([]config.IngestionConfig, 0, len(scopes))
	for _, scope := range scopes {
		if scope.Project.ID == catalog.base.ProjectID && scope.Environment.ID == catalog.base.EnvironmentID {
			all = append(all, catalog.base)
			continue
		}
		all = append(all, catalog.scopeFor(scope.Project, scope.Environment))
	}
	return all, nil
}

type scopeKey struct{ project, environment string }

// storeByScope stores a batch that may mix projects, one group per scope. Every scope is
// resolved before anything is written, and one that no longer exists marks the batch invalid so
// the pipeline isolates those items instead of retrying forever.
func storeByScope[T any](catalog *scopeCatalog, scopeOf func(*T) scopeKey, store func(context.Context, config.IngestionConfig, []T) error) func(context.Context, []T) error {
	resolve := func(ctx context.Context, key scopeKey) (config.IngestionConfig, error) {
		scope, err := catalog.Resolve(ctx, key.project, key.environment)
		if errors.Is(err, ingestotlp.ErrUnknownEnvironment) {
			err = errors.Join(telemetry.ErrInvalidEvent, err)
		}
		return scope, err
	}
	return func(ctx context.Context, items []T) error {
		if len(items) == 0 {
			return nil
		}
		// Both pipelines normally deliver one scope. Reuse their slice after
		// checking every key, keeping the mixed-batch fallback for other callers.
		first := scopeOf(&items[0])
		i := 1
		for i < len(items) && scopeOf(&items[i]) == first {
			i++
		}
		if i == len(items) {
			scope, err := resolve(ctx, first)
			if err != nil {
				return err
			}
			return store(ctx, scope, items)
		}
		groups := make(map[scopeKey][]T)
		for i := range items {
			key := scopeOf(&items[i])
			groups[key] = append(groups[key], items[i])
		}
		scopes := make(map[scopeKey]config.IngestionConfig, len(groups))
		for key := range groups {
			scope, resolveError := resolve(ctx, key)
			if resolveError != nil {
				return resolveError
			}
			scopes[key] = scope
		}
		var storeError error
		for key, group := range groups {
			storeError = errors.Join(storeError, store(ctx, scopes[key], group))
		}
		return storeError
	}
}

// storeEventsByScope groups events by project and environment ID.
func storeEventsByScope(catalog *scopeCatalog, store func(context.Context, config.IngestionConfig, []telemetry.Event) error) func(context.Context, []telemetry.Event) error {
	return storeByScope(catalog, func(event *telemetry.Event) scopeKey { return scopeKey{event.ProjectID, event.EnvironmentID} }, store)
}

// storeMetricsByScope groups metric data points, which name their environment by ID.
func storeMetricsByScope(catalog *scopeCatalog, store func(context.Context, config.IngestionConfig, []telemetry.MetricDataPoint) error) func(context.Context, []telemetry.MetricDataPoint) error {
	return storeByScope(catalog, func(point *telemetry.MetricDataPoint) scopeKey { return scopeKey{point.ProjectID, point.EnvironmentID} }, store)
}
