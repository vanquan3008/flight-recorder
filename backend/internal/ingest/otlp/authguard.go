package otlp

import (
	"crypto/sha256"
	"errors"
	"sync"
	"time"
)

const badKeyTTL = 5 * time.Second
const maxGuardEntries = 4096

// ErrThrottled is returned while a client is over its failed-authentication budget.
var ErrThrottled = errors.New("too many failed authentication attempts")

type throttledError struct{ retryAfter time.Duration }

func (*throttledError) Error() string        { return ErrThrottled.Error() }
func (*throttledError) Is(target error) bool { return target == ErrThrottled }

type clientFailures struct {
	windowStart time.Time
	count       int
}

// authGuard caches rejected token digests (never accepted keys) and rate-limits failing clients.
type authGuard struct {
	mu      sync.Mutex
	now     func() time.Time
	limit   int
	window  time.Duration
	clients map[string]clientFailures
	badKeys map[[sha256.Size]byte]time.Time
}

func newAuthGuard(limit int, window time.Duration) *authGuard {
	if limit <= 0 || window <= 0 {
		return nil
	}
	return &authGuard{
		now: time.Now, limit: limit, window: window,
		clients: make(map[string]clientFailures), badKeys: make(map[[sha256.Size]byte]time.Time),
	}
}

// throttled reports whether the client is over budget and for how much longer.
func (guard *authGuard) throttled(client string) (time.Duration, bool) {
	if guard == nil {
		return 0, false
	}
	guard.mu.Lock()
	defer guard.mu.Unlock()
	entry, found := guard.clients[client]
	if !found {
		return 0, false
	}
	elapsed := guard.now().Sub(entry.windowStart)
	if elapsed >= guard.window || entry.count < guard.limit {
		return 0, false
	}
	return guard.window - elapsed, true
}

// knownBad reports whether the key was rejected within badKeyTTL.
func (guard *authGuard) knownBad(rawKey string) bool {
	if guard == nil {
		return false
	}
	return guard.knownBadDigest(sha256.Sum256([]byte(rawKey)))
}

func (guard *authGuard) knownBadDigest(digest [sha256.Size]byte) bool {
	if guard == nil {
		return false
	}
	guard.mu.Lock()
	defer guard.mu.Unlock()
	expires, found := guard.badKeys[digest]
	return found && guard.now().Before(expires)
}

// failed records one failed attempt. rememberKey is set when the key itself is
// unknown; a valid key that merely lacks the ingest scope is not remembered.
func (guard *authGuard) failed(client, rawKey string, rememberKey bool) {
	if guard == nil {
		return
	}
	var digest [sha256.Size]byte
	if rememberKey {
		digest = sha256.Sum256([]byte(rawKey))
	}
	guard.failedDigest(client, digest, rememberKey)
}

func (guard *authGuard) failedDigest(client string, digest [sha256.Size]byte, rememberKey bool) {
	if guard == nil {
		return
	}
	now := guard.now()
	guard.mu.Lock()
	defer guard.mu.Unlock()
	entry, found := guard.clients[client]
	if !found || now.Sub(entry.windowStart) >= guard.window {
		if !found && len(guard.clients) >= maxGuardEntries {
			evictEntries(guard.clients, maxGuardEntries, func(entry clientFailures) bool {
				return now.Sub(entry.windowStart) >= guard.window
			})
		}
		entry = clientFailures{windowStart: now}
	}
	entry.count++
	guard.clients[client] = entry
	if rememberKey {
		if len(guard.badKeys) >= maxGuardEntries {
			evictEntries(guard.badKeys, maxGuardEntries, func(expires time.Time) bool {
				return !now.Before(expires)
			})
		}
		guard.badKeys[digest] = now.Add(badKeyTTL)
	}
}

// evictEntries drops expired entries, then arbitrary entries until size is below limit.
func evictEntries[K comparable, V any](entries map[K]V, limit int, expired func(V) bool) {
	for key, value := range entries {
		if expired(value) {
			delete(entries, key)
		}
	}
	for key := range entries {
		if len(entries) < limit {
			return
		}
		delete(entries, key)
	}
}
