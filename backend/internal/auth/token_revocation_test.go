package auth

import (
	"context"
	"testing"
	"time"
)

func TestIngestTokenRevocationAcrossReplicasExpiresAtOriginalTTL(t *testing.T) {
	now := time.Now().UTC()
	const ttl = 30 * time.Second
	source := &mockTokenSource{tokens: map[string]IngestToken{"key": {ID: "key"}}}
	shared := &mockByteCache{data: make(map[string][]byte)}
	replica := func() *CachedTokenSource {
		c := NewCachedTokenSource(source, ttl, 8).WithByteCache(shared)
		c.now = func() time.Time { return now }
		return c
	}
	a, b := replica(), replica()
	check := func(c *CachedTokenSource, revoked bool) {
		t.Helper()
		token, err := c.GetIngestToken(context.Background(), "key")
		if err != nil || token.ID != "key" || (token.RevokedAt != nil) != revoked {
			t.Fatalf("expected revoked=%t, token=%+v err=%v", revoked, token, err)
		}
	}
	check(a, false)
	now = now.Add(ttl / 2)
	check(b, false)
	revokedAt := now
	source.tokens["key"] = IngestToken{ID: "key", RevokedAt: &revokedAt}
	a.Invalidate("key")
	check(a, true)
	now = now.Add(ttl / 2)
	check(b, true)
}
