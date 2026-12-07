package auth

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type mockTokenSource struct {
	calls  atomic.Int64
	tokens map[string]IngestToken
	err    error
}

type pendingTokenRead struct {
	started, release chan struct{}
	reads            int
}

func (source *pendingTokenRead) GetIngestToken(context.Context, string) (IngestToken, error) {
	source.reads++
	if source.reads == 1 {
		close(source.started)
		<-source.release
		return IngestToken{ID: "revoked-token"}, nil
	}
	now := time.Now()
	return IngestToken{ID: "revoked-token", RevokedAt: &now}, nil
}

func TestInFlightTokenReadCannotRestoreRevokedToken(t *testing.T) {
	source := &pendingTokenRead{started: make(chan struct{}), release: make(chan struct{})}
	cache := NewCachedTokenSource(source, time.Hour, 8).WithByteCache(&mockByteCache{data: make(map[string][]byte)})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan IngestToken, 1)
	go func() {
		token, _ := cache.GetIngestToken(ctx, "revoked-token")
		result <- token
	}()
	<-source.started
	cache.Invalidate("revoked-token")
	close(source.release)
	select {
	case token := <-result:
		if token.RevokedAt == nil {
			t.Fatal("in-flight lookup returned a stale token")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	token, err := cache.GetIngestToken(ctx, "revoked-token")
	if err != nil || token.RevokedAt == nil {
		t.Fatalf("cached token has no revocation: %+v, %v", token, err)
	}
}

func (m *mockTokenSource) GetIngestToken(_ context.Context, id string) (IngestToken, error) {
	m.calls.Add(1)
	if m.err != nil {
		return IngestToken{}, m.err
	}
	tok, found := m.tokens[id]
	if !found {
		return IngestToken{}, ErrIngestTokenNotFound
	}
	return tok, nil
}

func TestCachedTokenSourceHitsAndMisses(t *testing.T) {
	mock := &mockTokenSource{
		tokens: map[string]IngestToken{
			"tok-1": {ID: "tok-1", ProjectID: "proj-1"},
		},
	}
	now := time.Now()
	cache := NewCachedTokenSource(mock, 10*time.Second, 4096)
	cache.now = func() time.Time { return now }

	ctx := context.Background()
	// First lookup: queries source.
	tok, err := cache.GetIngestToken(ctx, "tok-1")
	if err != nil || tok.ProjectID != "proj-1" {
		t.Fatalf("unexpected token result: %+v, %v", tok, err)
	}
	if calls := mock.calls.Load(); calls != 1 {
		t.Fatalf("expected 1 call to source, got %d", calls)
	}

	// Second lookup within TTL: served from cache.
	tok2, err2 := cache.GetIngestToken(ctx, "tok-1")
	if err2 != nil || tok2.ProjectID != "proj-1" {
		t.Fatalf("unexpected second token result: %+v, %v", tok2, err2)
	}
	if calls := mock.calls.Load(); calls != 1 {
		t.Fatalf("expected cache hit (still 1 call), got %d", calls)
	}

	// Lookup after TTL: queries source again.
	cache.now = func() time.Time { return now.Add(11 * time.Second) }
	tok3, err3 := cache.GetIngestToken(ctx, "tok-1")
	if err3 != nil || tok3.ProjectID != "proj-1" {
		t.Fatalf("unexpected third token result: %+v, %v", tok3, err3)
	}
	if calls := mock.calls.Load(); calls != 2 {
		t.Fatalf("expected 2 calls after TTL expiration, got %d", calls)
	}
}

func TestCachedTokenSourceInvalidate(t *testing.T) {
	mock := &mockTokenSource{
		tokens: map[string]IngestToken{
			"tok-1": {ID: "tok-1", ProjectID: "proj-1"},
		},
	}
	now := time.Now()
	cache := NewCachedTokenSource(mock, time.Hour, 4096)
	cache.now = func() time.Time { return now }

	ctx := context.Background()
	_, _ = cache.GetIngestToken(ctx, "tok-1")
	if mock.calls.Load() != 1 {
		t.Fatalf("expected 1 call, got %d", mock.calls.Load())
	}

	// Invalidate token
	cache.Invalidate("tok-1")

	// Next call must hit source
	_, _ = cache.GetIngestToken(ctx, "tok-1")
	if mock.calls.Load() != 2 {
		t.Fatalf("expected 2 calls after invalidation, got %d", mock.calls.Load())
	}
}

func TestCachedTokenSourceHonorsEntryLimit(t *testing.T) {
	mock := &mockTokenSource{
		tokens: map[string]IngestToken{
			"tok-1": {ID: "tok-1", ProjectID: "proj-1"},
			"tok-2": {ID: "tok-2", ProjectID: "proj-2"},
		},
	}
	cache := NewCachedTokenSource(mock, time.Hour, 1)
	ctx := context.Background()

	for _, tokenID := range []string{"tok-1", "tok-2", "tok-1"} {
		if _, err := cache.GetIngestToken(ctx, tokenID); err != nil {
			t.Fatalf("get token %q: %v", tokenID, err)
		}
	}
	if calls := mock.calls.Load(); calls != 3 {
		t.Fatalf("entry limit was not enforced; source calls = %d, want 3", calls)
	}
}

func TestCachedTokenSourceDoesNotCacheTransientErrors(t *testing.T) {
	transientErr := errors.New("database timeout")
	mock := &mockTokenSource{err: transientErr}
	cache := NewCachedTokenSource(mock, time.Hour, 4096)

	ctx := context.Background()
	_, err := cache.GetIngestToken(ctx, "tok-1")
	if !errors.Is(err, transientErr) {
		t.Fatalf("expected transientErr, got %v", err)
	}

	// Next call should re-query source, not use a cached error.
	_, _ = cache.GetIngestToken(ctx, "tok-1")
	if mock.calls.Load() != 2 {
		t.Fatalf("expected transient error not to be cached, got %d calls", mock.calls.Load())
	}
}

type testCacheObserver struct {
	hits   atomic.Int64
	misses atomic.Int64
}

func (o *testCacheObserver) ObserveAuthCache(kind, result string) {
	if kind == "token" {
		if result == "hit" {
			o.hits.Add(1)
		} else if result == "miss" {
			o.misses.Add(1)
		}
	}
}

func TestCachedTokenSourceObserver(t *testing.T) {
	mock := &mockTokenSource{
		tokens: map[string]IngestToken{
			"tok-1": {ID: "tok-1", ProjectID: "proj-1"},
		},
	}
	obs := &testCacheObserver{}
	cache := NewCachedTokenSource(mock, time.Hour, 4096).WithObserver(obs)

	ctx := context.Background()
	_, _ = cache.GetIngestToken(ctx, "tok-1") // miss
	_, _ = cache.GetIngestToken(ctx, "tok-1") // hit

	if obs.misses.Load() != 1 {
		t.Fatalf("expected 1 miss, got %d", obs.misses.Load())
	}
	if obs.hits.Load() != 1 {
		t.Fatalf("expected 1 hit, got %d", obs.hits.Load())
	}
}

type mockByteCache struct {
	data map[string][]byte
}

func (m *mockByteCache) Get(_ context.Context, key string) ([]byte, bool, error) {
	v, ok := m.data[key]
	return v, ok, nil
}

func (m *mockByteCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	m.data[key] = value
	return nil
}

func (m *mockByteCache) Delete(_ context.Context, key string) error {
	delete(m.data, key)
	return nil
}

func TestCachedTokenSourceWithByteCache(t *testing.T) {
	mock := &mockTokenSource{
		tokens: map[string]IngestToken{
			"tok-1": {ID: "tok-1", ProjectID: "proj-1"},
		},
	}
	byteCache := &mockByteCache{data: make(map[string][]byte)}
	cache := NewCachedTokenSource(mock, time.Hour, 4096).WithByteCache(byteCache)

	ctx := context.Background()
	// First lookup populates both in-memory and byteCache
	tok, err := cache.GetIngestToken(ctx, "tok-1")
	if err != nil || tok.ProjectID != "proj-1" {
		t.Fatalf("unexpected token: %+v, %v", tok, err)
	}
	if len(byteCache.data) == 0 {
		t.Fatalf("expected byteCache to be populated")
	}

	// Create a new in-memory cache instance sharing the same byteCache (simulating another replica)
	replicaCache := NewCachedTokenSource(mock, time.Hour, 4096).WithByteCache(byteCache)
	tokReplica, err := replicaCache.GetIngestToken(ctx, "tok-1")
	if err != nil || tokReplica.ProjectID != "proj-1" {
		t.Fatalf("unexpected replica token: %+v, %v", tokReplica, err)
	}
	// Source was only called once by the first instance!
	if mock.calls.Load() != 1 {
		t.Fatalf("expected 1 call to database source, got %d", mock.calls.Load())
	}

	// Invalidation removes from byteCache too
	cache.Invalidate("tok-1")
	if _, ok := byteCache.data["ingest_token:tok-1"]; ok {
		t.Fatalf("expected key to be deleted from byteCache")
	}
}

func TestCachedTokenSourcePreservesOriginalTTLAcrossSharedCache(t *testing.T) {
	mock := &mockTokenSource{tokens: map[string]IngestToken{"tok-1": {ID: "tok-1", ProjectID: "proj-1"}}}
	byteCache := &mockByteCache{data: make(map[string][]byte)}
	now := time.Unix(1_700_000_000, 0)

	primary := NewCachedTokenSource(mock, 30*time.Second, 8).WithByteCache(byteCache)
	primary.now = func() time.Time { return now }
	if _, err := primary.GetIngestToken(context.Background(), "tok-1"); err != nil {
		t.Fatal(err)
	}

	replica := NewCachedTokenSource(mock, 30*time.Second, 8).WithByteCache(byteCache)
	now = now.Add(20 * time.Second)
	replica.now = func() time.Time { return now }
	if _, err := replica.GetIngestToken(context.Background(), "tok-1"); err != nil {
		t.Fatal(err)
	}

	now = now.Add(15 * time.Second) // 35s after initial load (> 30s TTL)
	replica.now = func() time.Time { return now }
	if _, err := replica.GetIngestToken(context.Background(), "tok-1"); err != nil {
		t.Fatal(err)
	}
	if calls := mock.calls.Load(); calls != 2 {
		t.Fatalf("expected replica to reload after original 30s TTL elapsed, got %d DB calls", calls)
	}
}

// unreliableCache keeps what it is given and cannot delete it, like Redis during an outage.
type unreliableCache struct{ mockByteCache }

func (*unreliableCache) Delete(context.Context, string) error { return errors.New("redis is down") }

func TestRevocationHoldsWhenTheSharedCacheCannotBeCleared(t *testing.T) {
	source := &mockTokenSource{tokens: map[string]IngestToken{"tok-1": {ID: "tok-1", ProjectID: "proj-1"}}}
	cache := NewCachedTokenSource(source, time.Minute, 8).WithByteCache(&unreliableCache{mockByteCache{data: make(map[string][]byte)}})
	now := time.Now()
	cache.now = func() time.Time { return now }
	if _, err := cache.GetIngestToken(t.Context(), "tok-1"); err != nil {
		t.Fatal(err)
	}

	revokedAt := now
	source.tokens["tok-1"] = IngestToken{ID: "tok-1", ProjectID: "proj-1", RevokedAt: &revokedAt}
	cache.Invalidate("tok-1")
	if token, err := cache.GetIngestToken(t.Context(), "tok-1"); err != nil || token.RevokedAt == nil {
		t.Fatalf("token = %+v, error = %v; a revoked token must not come back from the shared cache", token, err)
	}

	now = now.Add(time.Minute)
	cache.Invalidate("tok-2")
	if _, kept := cache.invalidated["tok-1"]; kept || len(cache.invalidated) != 1 {
		t.Fatalf("invalidations = %v; they must be forgotten after one TTL", cache.invalidated)
	}
}

func TestSharedCacheEntriesAreCheckedBeforeUse(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for name, shared := range map[string]string{
		"another token":   `{"token":{"id":"tok-2","project_id":"proj-2"},"loaded_at":"2023-11-14T22:13:20Z"}`,
		"no load time":    `{"token":{"id":"tok-1","project_id":"proj-2"}}`,
		"a bare token":    `{"id":"tok-1","project_id":"proj-2"}`,
		"past its TTL":    `{"token":{"id":"tok-1","project_id":"proj-2"},"loaded_at":"2023-11-14T22:12:50Z"}`,
		"not JSON at all": `garbage`,
	} {
		source := &mockTokenSource{tokens: map[string]IngestToken{"tok-1": {ID: "tok-1", ProjectID: "proj-1"}}}
		cache := NewCachedTokenSource(source, 30*time.Second, 8).
			WithByteCache(&mockByteCache{data: map[string][]byte{sharedTokenKey("tok-1"): []byte(shared)}})
		cache.now = func() time.Time { return now }
		if token, err := cache.GetIngestToken(t.Context(), "tok-1"); err != nil || token.ProjectID != "proj-1" {
			t.Errorf("%s: token = %+v, error = %v; it must come from the source", name, token, err)
		}
	}
}

func TestSharedCacheEntryFromAFastClockStillExpires(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	source := &mockTokenSource{tokens: map[string]IngestToken{"tok-1": {ID: "tok-1"}}}
	cache := NewCachedTokenSource(source, 30*time.Second, 8).WithByteCache(&mockByteCache{data: map[string][]byte{
		sharedTokenKey("tok-1"): []byte(`{"token":{"id":"tok-1"},"loaded_at":"2023-11-14T23:13:20Z"}`), // an hour ahead
	}})
	cache.now = func() time.Time { return now }
	_, _ = cache.GetIngestToken(t.Context(), "tok-1")
	if cached, fresh, _ := cache.lookup("tok-1"); !fresh || !cached.loadedAt.Equal(now) {
		t.Fatalf("loaded at %s, want %s", cached.loadedAt, now)
	}
}
