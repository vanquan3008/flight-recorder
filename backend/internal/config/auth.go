package config

import (
	"net/http"
	"strings"
	"time"
)

// AuthConfig controls console token authentication, token lifecycles, and session cookie policies.
type AuthConfig struct {
	JWTSecret               string        `config:"jwt_secret"`
	PreviousJWTSecret       string        `config:"previous_jwt_secret"`
	IngestJWTSecret         string        `config:"ingest_jwt_secret"`
	PreviousIngestJWTSecret string        `config:"previous_ingest_jwt_secret"`
	AccessTokenTTL          time.Duration `config:"access_token_ttl"`
	RefreshTokenTTL         time.Duration `config:"refresh_token_ttl"`

	// RequireMFA keeps accounts out until they turn two-step sign-in on: off, admins or all.
	RequireMFA string `config:"require_mfa"`

	CookieDomain   string `config:"cookie_domain"`
	CookieSameSite string `config:"cookie_same_site"`
	Issuer         string `config:"issuer"`
	Audience       string `config:"audience"`
}

// Sample secret markers are substrings that indicate a secret value is a sample or placeholder, not suitable for production use.
var sampleSecretMarkers = []string{
	"development",
	"dev-only",
	"example",
	"changeme",
	"change-me",
	"placeholder",
	"password123",
	"<generate_random_secret",
	"<db_password>",
}

// EffectiveIngestJWTSecret returns IngestJWTSecret if configured, else falls back to JWTSecret.
func (auth AuthConfig) EffectiveIngestJWTSecret() string {
	if auth.IngestJWTSecret != "" {
		return auth.IngestJWTSecret
	}
	return auth.JWTSecret
}

// VerificationSecrets returns the active and optional previous console JWT signing secrets.
func (auth AuthConfig) VerificationSecrets() [][]byte {
	return collectNonEmptySecrets(auth.JWTSecret, auth.PreviousJWTSecret)
}

// IngestVerificationSecrets returns the active and optional previous ingest JWT signing secrets.
func (auth AuthConfig) IngestVerificationSecrets() [][]byte {
	return collectNonEmptySecrets(auth.EffectiveIngestJWTSecret(), auth.PreviousIngestJWTSecret)
}

func collectNonEmptySecrets(primary, previous string) [][]byte {
	var secrets [][]byte
	if primary != "" {
		secrets = append(secrets, []byte(primary))
	}
	if previous != "" && previous != primary {
		secrets = append(secrets, []byte(previous))
	}
	return secrets
}

// EffectiveIssuer returns the configured token issuer or "tracepilot".
func (auth AuthConfig) EffectiveIssuer() string {
	if auth.Issuer != "" {
		return auth.Issuer
	}
	return "tracepilot"
}

// EffectiveAudience returns the configured token audience or "tracepilot".
func (auth AuthConfig) EffectiveAudience() string {
	if auth.Audience != "" {
		return auth.Audience
	}
	return "tracepilot"
}

// SigningSecrets lists the account signing secret and the previous one still accepted, current first.
func (auth AuthConfig) SigningSecrets() [][]byte {
	secrets := [][]byte{[]byte(auth.JWTSecret)}
	if auth.PreviousJWTSecret != "" {
		secrets = append(secrets, []byte(auth.PreviousJWTSecret))
	}
	return secrets
}

// CookieSameSiteMode maps the configured SameSite policy string to http.SameSite.
func (auth AuthConfig) CookieSameSiteMode() http.SameSite {
	switch strings.ToLower(strings.TrimSpace(auth.CookieSameSite)) {
	case "lax":
		return http.SameSiteLaxMode
	case "none":
		return http.SameSiteNoneMode
	case "strict", "":
		return http.SameSiteStrictMode
	default:
		return http.SameSiteStrictMode
	}
}

// Has sample secret markers checks if the provided value contains any known sample secret markers.
func hasSampleSecretMarker(value string) bool {
	lower := strings.ToLower(value)
	for _, marker := range sampleSecretMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func hasLowSecretEntropy(value string) bool {
	var seen [256]bool
	unique := 0
	for i := 0; i < len(value); i++ {
		b := value[i]
		if !seen[b] {
			seen[b] = true
			unique++
			if unique >= 8 {
				return false
			}
		}
	}
	return true
}

func validateOptionalSecret(validator *validator, field, value string) {
	if value == "" {
		return
	}
	if len(value) < 32 {
		validator.add(field, "must contain at least 32 characters")
		return
	}
	if hasLowSecretEntropy(value) {
		validator.add(field, "must not repeat a trivial pattern; generate a high-entropy random secret")
	}
}

func (configuration Config) validateAuth(validator *validator) {
	if configuration.App.Production && configuration.Auth.JWTSecret == "" {
		validator.add("auth.jwt_secret", "required in production")
	}
	if configuration.App.Production && configuration.Auth.IngestJWTSecret == "" {
		validator.add("auth.ingest_jwt_secret", "required in production")
	}
	validateOptionalSecret(validator, "auth.jwt_secret", configuration.Auth.JWTSecret)
	validateOptionalSecret(validator, "auth.previous_jwt_secret", configuration.Auth.PreviousJWTSecret)
	validateOptionalSecret(validator, "auth.ingest_jwt_secret", configuration.Auth.IngestJWTSecret)
	validateOptionalSecret(validator, "auth.previous_ingest_jwt_secret", configuration.Auth.PreviousIngestJWTSecret)

	// Token TTL validations
	if configuration.Auth.AccessTokenTTL <= 0 {
		validator.add("auth.access_token_ttl", "must be positive")
	} else if configuration.Auth.AccessTokenTTL > 24*time.Hour {
		validator.add("auth.access_token_ttl", "must not exceed 24 hours")
	}

	if configuration.Auth.RefreshTokenTTL <= 0 {
		validator.add("auth.refresh_token_ttl", "must be positive")
	} else if configuration.Auth.RefreshTokenTTL > 365*24*time.Hour {
		validator.add("auth.refresh_token_ttl", "must not exceed 365 days")
	}

	if configuration.Auth.AccessTokenTTL > 0 && configuration.Auth.RefreshTokenTTL > 0 &&
		configuration.Auth.RefreshTokenTTL < configuration.Auth.AccessTokenTTL {
		validator.add("auth.refresh_token_ttl", "must be greater than or equal to auth.access_token_ttl")
	}

	// Cookie validations
	if domain := configuration.Auth.CookieDomain; domain != "" {
		if strings.Contains(domain, "://") || strings.Contains(domain, "/") || strings.Contains(domain, ":") {
			validator.add("auth.cookie_domain", "must be a valid host or domain without scheme, path or port")
		}
	}

	if policy := configuration.Auth.RequireMFA; policy != "off" && policy != "admins" && policy != "all" {
		validator.add("auth.require_mfa", "must be one of 'off', 'admins', or 'all'")
	}
	if sameSite := strings.ToLower(strings.TrimSpace(configuration.Auth.CookieSameSite)); sameSite != "" {
		if sameSite != "strict" && sameSite != "lax" && sameSite != "none" {
			validator.add("auth.cookie_same_site", "must be one of 'strict', 'lax', or 'none'")
		}
	}

	if configuration.App.Production {
		validateProductionSecrets(configuration, validator)
	}
}

func validateProductionSecrets(configuration Config, validator *validator) {
	if hasSampleSecretMarker(configuration.Auth.JWTSecret) {
		validator.add("auth.jwt_secret", "sample value from repository; generate a random secret for production")
	}
	if configuration.Auth.PreviousJWTSecret != "" && hasSampleSecretMarker(configuration.Auth.PreviousJWTSecret) {
		validator.add("auth.previous_jwt_secret", "sample value from repository; generate a random secret for production")
	}
	if configuration.Auth.IngestJWTSecret != "" && hasSampleSecretMarker(configuration.Auth.IngestJWTSecret) {
		validator.add("auth.ingest_jwt_secret", "sample value from repository; generate a random secret for production")
	}
	if configuration.Auth.PreviousIngestJWTSecret != "" && hasSampleSecretMarker(configuration.Auth.PreviousIngestJWTSecret) {
		validator.add("auth.previous_ingest_jwt_secret", "sample value from repository; generate a random secret for production")
	}
	if configuration.Auth.JWTSecret != "" && configuration.Auth.IngestJWTSecret != "" &&
		configuration.Auth.JWTSecret == configuration.Auth.IngestJWTSecret {
		validator.add("auth.ingest_jwt_secret", "must not be identical to auth.jwt_secret in production to isolate telemetry ingestion from console access")
	}
	if prevIngest := configuration.Auth.PreviousIngestJWTSecret; prevIngest != "" &&
		(prevIngest == configuration.Auth.JWTSecret || prevIngest == configuration.Auth.PreviousJWTSecret) {
		validator.add("auth.previous_ingest_jwt_secret", "must not match console JWT secrets in production")
	}
	if hasSampleSecretMarker(configuration.HTTP.MetricsToken) {
		validator.add("http.metrics_token", "sample value from repository; generate a random token for production")
	}
	if hasSampleSecretMarker(configuration.Database.URL) {
		validator.add("database.url", "contains a sample credential from repository; use a real database password in production")
	}
	if configuration.Notifications.Enabled && hasSampleSecretMarker(configuration.Notifications.EncryptionKey) {
		validator.add("notifications.encryption_key", "sample value from repository; generate a random key for production")
	}
	if hasSampleSecretMarker(configuration.ClickHouse.Password) {
		validator.add("clickhouse.password", "sample value from repository; use a real ClickHouse password in production")
	}
	if hasSampleSecretMarker(configuration.Cache.Password) {
		validator.add("cache.password", "sample value from repository; use a real cache password in production")
	}
	if hasSampleSecretMarker(configuration.Cache.URL) {
		validator.add("cache.url", "contains a sample credential from repository; use a real cache credential in production")
	}
}
