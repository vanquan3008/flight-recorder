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
	redisInvalidationTimeout = 2 * time.Second
	tokenLookupTimeout       = 5 * time.Second
)

type cachedTokenEntry struct {
	token    IngestToken
	err      error
	loadedAt time.Time
	elem     *list.Element
}

type sharedTokenPayload struct {
	Token    IngestToken `json:"token"`
	LoadedAt time.Time   `json:"loaded_at"`
}

type flightResult struct {
	token IngestToken
	stale bool
}

type ByteCache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

// CacheObserver receives events when cache lookups hit or miss.
type CacheObserver interface {
	ObserveAuthCache(kind, result string)
}

// CachedTokenSource wraps an IngestTokenSource with a thread-safe bounded LRU cache,
// singleflight miss coalescing, and an optional distributed cache (Redis).
type CachedTokenSource struct {
	mu        sync.RWMutex
	writes    sync.Mutex
	flight    singleflight.Group
	revision  uint64
	source    IngestTokenSource
	byteCache ByteCache
	entries   map[string]cachedTokenEntry
	lru       *list.List
	ttl       time.Duration
	limit     int
	now       func() time.Time
	observer  CacheObserver
}

// NewCachedTokenSource creates an IngestTokenSource cache with the given TTL and entry limit.
func NewCachedTokenSource(source IngestTokenSource, ttl time.Duration, limit int) *CachedTokenSource {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	if limit <= 0 {
		limit = 4096
	}
	return &CachedTokenSource{
		source:  source,
		entries: make(map[string]cachedTokenEntry),
		lru:     list.New(),
		ttl:     ttl,
		limit:   limit,
		now:     time.Now,
	}
}

// WithByteCache attaches an external or resilient cache (e.g. Redis with Memory fallback).
func (cache *CachedTokenSource) WithByteCache(bc ByteCache) *CachedTokenSource {
	cache.byteCache = bc
	return cache
}

// WithObserver attaches a metric observer to the token cache.
func (cache *CachedTokenSource) WithObserver(observer CacheObserver) *CachedTokenSource {
	cache.observer = observer
	return cache
}

// GetIngestToken returns the cached IngestToken if fresh; otherwise it coalesces concurrent
// misses via singleflight and queries L2/backing source.
func (cache *CachedTokenSource) GetIngestToken(ctx context.Context, tokenID string) (IngestToken, error) {
	for ctx.Err() == nil {
		now := cache.now()
		cache.mu.RLock()
		entry, found := cache.entries[tokenID]
		revision := cache.revision
		cache.mu.RUnlock()
		if found && now.Sub(entry.loadedAt) < cache.ttl {
			cache.observe("hit")
			return entry.token, entry.err
		}

		ch := cache.flight.DoChan(tokenID, func() (any, error) {
			lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenLookupTimeout)
			defer cancel()
			return cache.loadToken(lookupCtx, tokenID, revision)
		})

		select {
		case <-ctx.Done():
			return IngestToken{}, ctx.Err()
		case res := <-ch:
			if res.Err != nil {
				return IngestToken{}, res.Err
			}
			loaded := res.Val.(flightResult)
			if loaded.stale {
				continue
			}
			return loaded.token, nil
		}
	}
	return IngestToken{}, ctx.Err()
}

func (cache *CachedTokenSource) loadToken(ctx context.Context, tokenID string, expectedRevision uint64) (flightResult, error) {
	now := cache.now()
	cache.mu.RLock()
	entry, found := cache.entries[tokenID]
	currentRevision := cache.revision
	cache.mu.RUnlock()
	if currentRevision != expectedRevision {
		return flightResult{stale: true}, nil
	}
	if found && now.Sub(entry.loadedAt) < cache.ttl {
		cache.observe("hit")
		return flightResult{token: entry.token}, entry.err
	}

	if cache.byteCache != nil {
		raw, hit, err := cache.byteCache.Get(ctx, "ingest_token:"+tokenID)
		if err == nil && hit {
			if shared, ok := decodeSharedToken(raw, now, cache.ttl); ok {
				if !cache.publish(ctx, tokenID, expectedRevision, shared, false) {
					return flightResult{stale: true}, nil
				}
				cache.observe("hit")
				return flightResult{token: shared.token}, nil
			}
		}
	}

	cache.observe("miss")
	token, err := cache.source.GetIngestToken(ctx, tokenID)
	if err != nil && !errors.Is(err, ErrIngestTokenNotFound) {
		return flightResult{}, err
	}
	if !cache.publish(ctx, tokenID, expectedRevision, cachedTokenEntry{token: token, err: err, loadedAt: now}, err == nil) {
		return flightResult{stale: true}, nil
	}
	return flightResult{token: token}, err
}

func (cache *CachedTokenSource) observe(result string) {
	if cache.observer != nil {
		cache.observer.ObserveAuthCache("token", result)
	}
}

// Serialize cache writes with invalidation while allowing local hits during Redis I/O.
func (cache *CachedTokenSource) publish(ctx context.Context, tokenID string, revision uint64, entry cachedTokenEntry, share bool) bool {
	cache.writes.Lock()
	defer cache.writes.Unlock()
	cache.mu.Lock()
	if cache.revision != revision {
		cache.mu.Unlock()
		return false
	}
	cache.putLocked(tokenID, entry)
	cache.mu.Unlock()
	if share && cache.byteCache != nil {
		if encoded, err := json.Marshal(sharedTokenPayload{Token: entry.token, LoadedAt: entry.loadedAt}); err == nil {
			_ = cache.byteCache.Set(ctx, "ingest_token:"+tokenID, encoded, cache.ttl)
		}
	}
	return true
}

func (cache *CachedTokenSource) putLocked(tokenID string, entry cachedTokenEntry) {
	if existing, ok := cache.entries[tokenID]; ok {
		entry.elem = existing.elem
		cache.entries[tokenID] = entry
		if existing.elem != nil {
			cache.lru.MoveToFront(existing.elem)
		}
		return
	}
	now := cache.now()
	cache.evictExpiredLocked(now)
	for len(cache.entries) >= cache.limit {
		oldest := cache.lru.Back()
		if oldest == nil {
			break
		}
		cache.lru.Remove(oldest)
		delete(cache.entries, oldest.Value.(string))
	}
	entry.elem = cache.lru.PushFront(tokenID)
	cache.entries[tokenID] = entry
}

func (cache *CachedTokenSource) evictExpiredLocked(now time.Time) {
	for elem := cache.lru.Back(); elem != nil && len(cache.entries) >= cache.limit; {
		prev := elem.Prev()
		key := elem.Value.(string)
		if entry, ok := cache.entries[key]; ok && now.Sub(entry.loadedAt) >= cache.ttl {
			cache.lru.Remove(elem)
			delete(cache.entries, key)
		}
		elem = prev
	}
}

func decodeSharedToken(raw []byte, now time.Time, ttl time.Duration) (cachedTokenEntry, bool) {
	var payload sharedTokenPayload
	if json.Unmarshal(raw, &payload) == nil && !payload.LoadedAt.IsZero() {
		if now.Sub(payload.LoadedAt) >= ttl {
			return cachedTokenEntry{}, false
		}
		return cachedTokenEntry{token: payload.Token, loadedAt: payload.LoadedAt}, true
	}
	var legacy IngestToken
	if json.Unmarshal(raw, &legacy) == nil && legacy.ID != "" {
		return cachedTokenEntry{token: legacy, loadedAt: now}, true
	}
	return cachedTokenEntry{}, false
}

// Invalidate removes a token from both caches and expires lookups already in flight.
func (cache *CachedTokenSource) Invalidate(tokenID string) {
	cache.writes.Lock()
	defer cache.writes.Unlock()
	cache.flight.Forget(tokenID)
	if cache.byteCache != nil {
		ctx, cancel := context.WithTimeout(context.Background(), redisInvalidationTimeout)
		_ = cache.byteCache.Delete(ctx, "ingest_token:"+tokenID)
		cancel()
	}
	cache.mu.Lock()
	cache.revision++
	if entry, ok := cache.entries[tokenID]; ok {
		if entry.elem != nil {
			cache.lru.Remove(entry.elem)
		}
		delete(cache.entries, tokenID)
	}
	cache.mu.Unlock()
}
