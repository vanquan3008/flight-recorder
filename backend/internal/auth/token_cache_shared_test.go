package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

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
