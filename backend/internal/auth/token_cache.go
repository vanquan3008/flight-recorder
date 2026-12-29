package auth

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	defaultTokenCacheTTL   = 30 * time.Second
	defaultTokenCacheLimit = 4096
	sharedDeleteTimeout    = 2 * time.Second
	tokenLookupTimeout     = 5 * time.Second
)

// ByteCache is the cache replicas may share, such as Redis.
type ByteCache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

// CacheObserver receives events when cache lookups hit or miss.
type CacheObserver interface {
	ObserveAuthCache(kind, result string)
}

// CachedTokenSource keeps recently used ingest tokens in memory, and optionally in a cache shared
// between replicas, so that a busy sender does not cost a database read per request. Concurrent
// misses of one token share a single read. A full cache drops the token it loaded longest ago.
type CachedTokenSource struct {
	source    IngestTokenSource
	byteCache ByteCache
	observer  CacheObserver
	usage     TokenUsage
	ttl       time.Duration
	limit     int
	now       func() time.Time
	flight    singleflight.Group

	mu      sync.RWMutex
	entries map[string]*list.Element // each holds a cachedToken
	loads   *list.List               // the same elements, most recently loaded first
	// revision tracks the latest per-token invalidation generation so revoking one token does not
	// force unrelated in-flight lookups to reload.
	nextRevision uint64
	// invalidated holds when each token was invalidated and its generation, for at least one TTL
	// (and tokenLookupTimeout). Until then a copy from before may survive in the shared cache, so
	// those tokens are read from the source alone.
	invalidated map[string]tokenInvalidation
}

type tokenInvalidation struct {
	at       time.Time
	revision uint64
}

// cachedToken is the outcome of one lookup: a token, or ErrIngestTokenNotFound.
type cachedToken struct {
	id       string
	token    IngestToken
	err      error
	loadedAt time.Time
}

// sharedTokenPayload carries the original load time, so that a copy taken from the shared cache
// does not outlive the TTL.
type sharedTokenPayload struct {
	Token    IngestToken `json:"token"`
	LoadedAt time.Time   `json:"loaded_at"`
}

// flightResult is what callers sharing a lookup receive. A stale result was overtaken by an
// invalidation and must be looked up again.
type flightResult struct {
	token IngestToken
	stale bool
}

// NewCachedTokenSource creates an IngestTokenSource cache with the given TTL and entry limit.
func NewCachedTokenSource(source IngestTokenSource, ttl time.Duration, limit int) *CachedTokenSource {
	if ttl <= 0 {
		ttl = defaultTokenCacheTTL
	}
	if limit <= 0 {
		limit = defaultTokenCacheLimit
	}
	return &CachedTokenSource{
		source:      source,
		ttl:         ttl,
		limit:       limit,
		now:         time.Now,
		entries:     make(map[string]*list.Element),
		loads:       list.New(),
		invalidated: make(map[string]tokenInvalidation),
	}
}

// WithByteCache attaches a cache shared between replicas.
func (cache *CachedTokenSource) WithByteCache(byteCache ByteCache) *CachedTokenSource {
	cache.byteCache = byteCache
	return cache
}

// WithObserver attaches a metric observer to the token cache.
func (cache *CachedTokenSource) WithObserver(observer CacheObserver) *CachedTokenSource {
	cache.observer = observer
	return cache
}

// GetIngestToken returns the cached token while it is fresh, and looks it up otherwise. A caller
// that gives up does not cancel the lookup for the others waiting on it.
func (cache *CachedTokenSource) GetIngestToken(ctx context.Context, tokenID string) (IngestToken, error) {
	for ctx.Err() == nil {
		cached, fresh, revision := cache.lookup(tokenID)
		if fresh {
			cache.observe("hit")
			return cached.token, cached.err
		}

		lookup := cache.flight.DoChan(tokenID, func() (any, error) {
			lookupContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenLookupTimeout)
			defer cancel()
			return cache.load(lookupContext, tokenID, revision)
		})
		select {
		case <-ctx.Done():
			return IngestToken{}, ctx.Err()
		case outcome := <-lookup:
			if outcome.Err != nil {
				return IngestToken{}, outcome.Err
			}
			if result := outcome.Val.(flightResult); !result.stale {
				return result.token, nil
			}
		}
	}
	return IngestToken{}, ctx.Err()
}

// Invalidate makes the next lookup of a token read the source, whether or not the shared cache can
// be reached. Other replicas may keep their own copy until its TTL ends.
func (cache *CachedTokenSource) Invalidate(tokenID string) {
	cache.mu.Lock()
	now := cache.now()
	cache.nextRevision++
	retention := max(cache.ttl, tokenLookupTimeout)
	if element, found := cache.entries[tokenID]; found {
		cache.removeLocked(element)
	}
	for id, entry := range cache.invalidated {
		if now.Sub(entry.at) >= retention {
			delete(cache.invalidated, id)
		}
	}
	cache.invalidated[tokenID] = tokenInvalidation{at: now, revision: cache.nextRevision}
	cache.mu.Unlock()

	cache.flight.Forget(tokenID)
	if cache.byteCache != nil {
		ctx, cancel := context.WithTimeout(context.Background(), sharedDeleteTimeout)
		defer cancel()
		_ = cache.byteCache.Delete(ctx, sharedTokenKey(tokenID))
	}
}

// load answers one shared lookup from the shared cache or the source. revision is the one the
// caller saw; the result is stale when an invalidation has happened since.
func (cache *CachedTokenSource) load(ctx context.Context, tokenID string, revision uint64) (flightResult, error) {
	now := cache.now()
	cached, fresh, current := cache.lookup(tokenID)
	if current != revision {
		return flightResult{stale: true}, nil
	}
	if fresh {
		cache.observe("hit")
		return flightResult{token: cached.token}, cached.err
	}

	useShared := cache.byteCache != nil && !cache.recentlyInvalidated(tokenID, now)
	if useShared {
		if shared, found := cache.loadShared(ctx, tokenID, now); found {
			if !cache.publish(shared, revision) {
				return flightResult{stale: true}, nil
			}
			cache.observe("hit")
			return flightResult{token: shared.token}, nil
		}
	}

	cache.observe("miss")
	token, err := cache.source.GetIngestToken(ctx, tokenID)
	if err != nil && !errors.Is(err, ErrIngestTokenNotFound) {
		return flightResult{}, err
	}
	loaded := cachedToken{id: tokenID, token: token, err: err, loadedAt: now}
	if !cache.publish(loaded, revision) {
		return flightResult{stale: true}, nil
	}
	if useShared && err == nil {
		cache.storeShared(ctx, loaded, revision)
	}
	if err == nil && token.Active(now) {
		cache.recordUse(ctx, tokenID)
	}
	return flightResult{token: token}, err
}

// loadShared reads a token another replica looked up, if that lookup is still fresh.
func (cache *CachedTokenSource) loadShared(ctx context.Context, tokenID string, now time.Time) (cachedToken, bool) {
	raw, found, err := cache.byteCache.Get(ctx, sharedTokenKey(tokenID))
	if err != nil || !found {
		return cachedToken{}, false
	}
	var payload sharedTokenPayload
	if json.Unmarshal(raw, &payload) != nil || payload.Token.ID != tokenID || now.Sub(payload.LoadedAt) >= cache.ttl {
		return cachedToken{}, false
	}
	loadedAt := payload.LoadedAt
	if loadedAt.After(now) { // the other replica's clock is ahead
		loadedAt = now
	}
	return cachedToken{id: tokenID, token: payload.Token, loadedAt: loadedAt}, true
}

// storeShared shares a token with the other replicas, and takes it back when an invalidation
// overtook the write.
func (cache *CachedTokenSource) storeShared(ctx context.Context, loaded cachedToken, revision uint64) {
	encoded, err := json.Marshal(sharedTokenPayload{Token: loaded.token, LoadedAt: loaded.loadedAt})
	if err != nil {
		return
	}
	_ = cache.byteCache.Set(ctx, sharedTokenKey(loaded.id), encoded, cache.ttl)
	if _, _, current := cache.lookup(loaded.id); current != revision {
		_ = cache.byteCache.Delete(ctx, sharedTokenKey(loaded.id))
	}
}

// lookup returns the local copy of a token, whether it is fresh, and that token's invalidation revision.
func (cache *CachedTokenSource) lookup(tokenID string) (cachedToken, bool, uint64) {
	now := cache.now()
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	revision := cache.invalidated[tokenID].revision
	element, found := cache.entries[tokenID]
	if !found {
		return cachedToken{}, false, revision
	}
	cached := element.Value.(cachedToken)
	return cached, now.Sub(cached.loadedAt) < cache.ttl, revision
}

func (cache *CachedTokenSource) recentlyInvalidated(tokenID string, now time.Time) bool {
	cache.mu.RLock()
	defer cache.mu.RUnlock()
	entry, found := cache.invalidated[tokenID]
	return found && now.Sub(entry.at) < cache.ttl
}

// publish keeps a looked-up token, unless that token was invalidated since revision.
func (cache *CachedTokenSource) publish(loaded cachedToken, revision uint64) bool {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.invalidated[loaded.id].revision != revision {
		return false
	}
	if element, found := cache.entries[loaded.id]; found {
		element.Value = loaded
		cache.loads.MoveToFront(element)
		return true
	}
	if len(cache.entries) >= cache.limit {
		cache.removeLocked(cache.loads.Back())
	}
	cache.entries[loaded.id] = cache.loads.PushFront(loaded)
	return true
}

func (cache *CachedTokenSource) removeLocked(element *list.Element) {
	delete(cache.entries, element.Value.(cachedToken).id)
	cache.loads.Remove(element)
}

func (cache *CachedTokenSource) observe(result string) {
	if cache.observer != nil {
		cache.observer.ObserveAuthCache("token", result)
	}
}

func sharedTokenKey(tokenID string) string { return "ingest_token:" + tokenID }
