package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func TestJWTRoundTrip(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	token, expires, err := IssueAccessToken(testSecret, "user-1", now)
	if err != nil || !expires.Equal(now.Add(AccessTokenTTL)) {
		t.Fatalf("token error = %v, expires = %v", err, expires)
	}
	claims, err := VerifyJWT(testSecret, token, TokenAccess, now.Add(time.Minute))
	if err != nil || claims.Subject != "user-1" || claims.Kind != TokenAccess || !claims.IssuedAt.Equal(now) {
		t.Fatalf("claims = %+v, error = %v", claims, err)
	}
}

func TestAccessTokenPreservesRevocationVersion(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 123456000, time.UTC)
	user := User{ID: "user-1", TokensValidAfter: now}
	token, _, err := IssueAccessTokenWithOptions(testSecret, user.ID, now, time.Minute, "", "", user.TokenVersion())
	if err != nil {
		t.Fatal(err)
	}
	claims, err := VerifyJWT(testSecret, token, TokenAccess, now)
	if err != nil || claims.TokenVersion != user.TokenVersion() {
		t.Fatalf("version=%d want=%d error=%v", claims.TokenVersion, user.TokenVersion(), err)
	}
	if (User{}).TokenVersion() != 0 || (User{TokensValidAfter: time.Unix(0, 0)}).TokenVersion() != 0 {
		t.Fatal("an account without a revocation must accept version zero")
	}
}

func TestJWTRefusesWhatIsNotExactlyOurs(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	token, _, _ := IssueAccessToken(testSecret, "user-1", now)
	parts := strings.Split(token, ".")
	b64 := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	other, _, _ := IssueAccessToken([]byte("another-secret-another-secret-0000"), "user-1", now)
	cases := map[string]string{
		"wrong secret":      other,
		"tampered payload":  parts[0] + "." + b64(`{"iss":"tracepilot","aud":"tracepilot","sub":"admin","tp":"access","iat":1,"exp":99999999999}`) + "." + parts[2],
		"alg none":          b64(`{"alg":"none","typ":"JWT"}`) + "." + parts[1] + ".",
		"another algorithm": b64(`{"alg":"HS512","typ":"JWT"}`) + "." + parts[1] + "." + parts[2],
		"missing signature": parts[0] + "." + parts[1],
		"garbage":           "not-a-token",
		"empty":             "",
		"extra segment":     token + ".x",
	}
	for name, candidate := range cases {
		if _, err := VerifyJWT(testSecret, candidate, TokenAccess, now); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: error = %v, want ErrInvalidToken", name, err)
		}
	}
}

func TestJWTExpiresAndKindsDoNotMix(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	access, _, _ := IssueAccessToken(testSecret, "user-1", now)
	if _, err := VerifyJWT(testSecret, access, TokenAccess, now.Add(AccessTokenTTL+time.Minute)); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("after expiry: error = %v, want ErrExpiredToken", err)
	}
	if _, err := VerifyJWT(testSecret, access, TokenAccess, now.Add(-time.Hour)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("issued in the future: error = %v, want ErrInvalidToken", err)
	}
	ingest, err := IssueIngestToken(testSecret, "project-1", "token-1", now, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyJWT(testSecret, ingest, TokenAccess, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("an ingest token must not open the console: %v", err)
	}
	if _, err := VerifyJWT(testSecret, access, TokenIngest, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("an access token must not send telemetry: %v", err)
	}
	if _, err := SignJWT([]byte("short"), Claims{Kind: TokenAccess, Subject: "u", IssuedAt: now, ExpiresAt: now.Add(time.Hour)}); err == nil {
		t.Fatal("a short secret must be refused")
	}
}

type tokenRows map[string]IngestToken

func (rows tokenRows) GetIngestToken(_ context.Context, id string) (IngestToken, error) {
	if token, ok := rows[id]; ok {
		return token, nil
	}
	return IngestToken{}, ErrIngestTokenNotFound
}

func TestIngestTokenAuthentication(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	expires := now.Add(24 * time.Hour)
	rows := tokenRows{"t1": {ID: "t1", ProjectID: "p1", ExpiresAt: expires}}
	good, _ := IssueIngestToken(testSecret, "p1", "t1", now, expires)
	principal, err := AuthenticateIngestToken(context.Background(), testSecret, rows, good, now)
	if err != nil || principal.ProjectID != "p1" || !principal.HasScope(ScopeIngest) || principal.HasScope(ScopeRead) || principal.UserID != "" {
		t.Fatalf("principal = %+v, error = %v; a sender may only ingest into its own project", principal, err)
	}

	revokedAt := now
	rows["t2"] = IngestToken{ID: "t2", ProjectID: "p1", ExpiresAt: expires, RevokedAt: &revokedAt}
	revoked, _ := IssueIngestToken(testSecret, "p1", "t2", now, expires)
	otherProject, _ := IssueIngestToken(testSecret, "p2", "t1", now, expires) // names a project the row does not belong to
	unknown, _ := IssueIngestToken(testSecret, "p1", "t9", now, expires)
	access, _, _ := IssueAccessToken(testSecret, "user-1", now)
	for name, token := range map[string]string{"revoked": revoked, "wrong project": otherProject, "unknown row": unknown, "an access token": access, "garbage": "x.y.z"} {
		if _, err := AuthenticateIngestToken(context.Background(), testSecret, rows, token, now); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%s: error = %v, want ErrUnauthorized", name, err)
		}
	}
	if _, err := AuthenticateIngestToken(context.Background(), testSecret, rows, good, expires.Add(time.Minute)); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("an expired token: error = %v, want ErrUnauthorized", err)
	}
}

func TestVerifyRejectsEmptyOrShortSecretsAndOversizedTokens(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"tracepilot","aud":"tracepilot","sub":"admin","jti":"","tp":"access","iat":1793448000,"exp":1793458000}`))
	unsigned := jwtHeader + "." + payload
	mac := hmac.New(sha256.New, nil)
	mac.Write([]byte(unsigned))
	emptySigned := unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	for _, secret := range [][]byte{nil, []byte(""), []byte("too-short")} {
		if _, err := VerifyJWT(secret, emptySigned, TokenAccess, now); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("secret %q accepted forged token: %v", secret, err)
		}
	}

	oversized := jwtHeader + "." + strings.Repeat("a", maxJWTTokenBytes) + ".sig"
	if _, err := VerifyJWT(testSecret, oversized, TokenAccess, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("oversized token error = %v, want ErrInvalidToken", err)
	}
}

func TestSignJWTRejectsInvalidClaims(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	for name, claims := range map[string]Claims{
		"unknown kind":        {Kind: "refresh", Subject: "u", IssuedAt: now, ExpiresAt: later},
		"empty subject":       {Kind: TokenAccess, Subject: "   ", IssuedAt: now, ExpiresAt: later},
		"ingest missing id":   {Kind: TokenIngest, Subject: "p1", IssuedAt: now, ExpiresAt: later},
		"zero expiry":         {Kind: TokenAccess, Subject: "u", IssuedAt: now},
		"expiry before issue": {Kind: TokenAccess, Subject: "u", IssuedAt: later, ExpiresAt: now},
	} {
		if _, err := SignJWT(testSecret, claims); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func TestJWTKeyRotationAndIngestIssuerAudience(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	expires := now.Add(time.Hour)
	oldSecret := []byte("old-secret-0123456789abcdef01234567")
	newSecret := []byte("new-secret-fedcba9876543210fedcba98")

	token, err := SignJWT(oldSecret, Claims{
		Kind: TokenAccess, Subject: "user-1",
		Issuer: "custom-iss", Audience: "custom-aud", IssuedAt: now, ExpiresAt: expires,
	})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := VerifyJWTWithIssuerAudienceKeys([][]byte{newSecret, oldSecret}, token, TokenAccess, "custom-iss", "custom-aud", now)
	if err != nil || claims.Subject != "user-1" {
		t.Fatalf("rotation verify failed: claims=%+v err=%v", claims, err)
	}

	b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	parts := strings.Split(token, ".")
	unknownHeader := b64(`{"alg":"HS256","typ":"JWT","crit":["exp"]}`) + "." + parts[1] + "." + parts[2]
	if _, err := VerifyJWTWithIssuerAudienceKeys([][]byte{oldSecret}, unknownHeader, TokenAccess, "custom-iss", "custom-aud", now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected unknown header field rejection, got %v", err)
	}

	rows := tokenRows{"t1": {ID: "t1", ProjectID: "p1", ExpiresAt: expires}}
	ingestJWT, err := IssueIngestTokenWithOptions(oldSecret, "p1", "t1", now, expires, "custom-iss", "custom-aud")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AuthenticateIngestTokenWithOptions(context.Background(), [][]byte{newSecret, oldSecret}, rows, ingestJWT, "custom-iss", "custom-aud", now); err != nil {
		t.Fatalf("rotated ingest token rejected: %v", err)
	}
	if _, err := AuthenticateIngestTokenWithOptions(context.Background(), [][]byte{newSecret, oldSecret}, rows, ingestJWT, "other-iss", "custom-aud", now); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("mismatched ingest issuer accepted: %v", err)
	}
}

func TestVerifyIgnoresClaimsItDoesNotKnow(t *testing.T) {
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	signed := func(payload string) string {
		input := jwtHeader + "." + base64.RawURLEncoding.EncodeToString([]byte(payload))
		return input + "." + base64.RawURLEncoding.EncodeToString(sign(testSecret, input))
	}
	const claims = `"iss":"tracepilot","aud":"tracepilot","sub":"user-1","jti":"","tp":"access","iat":1793448000,"exp":1793458000`
	if got, err := VerifyJWT(testSecret, signed(`{`+claims+`,"added_later":true}`), TokenAccess, now); err != nil || got.Subject != "user-1" {
		t.Fatalf("claims = %+v, error = %v; a claim added by a later release must not end sessions", got, err)
	}
	if _, err := VerifyJWT(testSecret, signed(`{`+claims+`}{}`), TokenAccess, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("trailing data: error = %v, want ErrInvalidToken", err)
	}
}
