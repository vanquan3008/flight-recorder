package auth

import "context"

// TokenUsage records that a token is in use. The cache calls it when it reads a token from the
// source, not on every request.
type TokenUsage interface {
	RecordIngestTokenUse(ctx context.Context, tokenID string) error
}

// WithUsage records when tokens are used, for owners who need to know whether one still is.
func (cache *CachedTokenSource) WithUsage(usage TokenUsage) *CachedTokenSource {
	cache.usage = usage
	return cache
}

// recordUse is best effort: knowing when a token was last used is worth less than its telemetry.
func (cache *CachedTokenSource) recordUse(ctx context.Context, tokenID string) {
	if cache.usage == nil {
		return
	}
	if err := cache.usage.RecordIngestTokenUse(ctx, tokenID); err != nil && cache.observer != nil {
		cache.observer.ObserveAuthCache("token_usage", "error")
	}
}
