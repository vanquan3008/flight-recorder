package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	TokenAccess = "access"
	TokenIngest = "ingest"
)

const (
	jwtIssuer         = "tracepilot"
	jwtAudience       = "tracepilot"
	MinJWTSecretBytes = 32
	AccessTokenTTL    = 15 * time.Minute
	clockSkew         = 30 * time.Second
	maxJWTTokenBytes  = 4096
)

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpiredToken = errors.New("token expired")
)

type Claims struct {
	Kind         string
	Subject      string
	ID           string
	IssuedAt     time.Time
	ExpiresAt    time.Time
	Issuer       string
	Audience     string
	TokenVersion int64
}

type jwtPayload struct {
	Issuer       string `json:"iss"`
	Audience     string `json:"aud"`
	Subject      string `json:"sub"`
	ID           string `json:"jti"`
	Kind         string `json:"tp"`
	IssuedAt     int64  `json:"iat"`
	ExpiresAt    int64  `json:"exp"`
	TokenVersion int64  `json:"tp_ver,omitempty"`
}

var (
	// jwtHeader is the only header TracePilot signs, and the only one it accepts.
	jwtHeader = base64.RawURLEncoding.EncodeToString(
		[]byte(`{"alg":"HS256","typ":"JWT"}`),
	)
	jwtEncoding = base64.RawURLEncoding.Strict()
)

// SignJWT creates an HS256-signed JWT.
func SignJWT(secret []byte, claims Claims) (string, error) {
	if len(secret) < MinJWTSecretBytes {
		return "", errors.New("JWT secret is too short")
	}

	if claims.Kind != TokenAccess && claims.Kind != TokenIngest {
		return "", errors.New("invalid JWT kind")
	}

	if strings.TrimSpace(claims.Subject) == "" {
		return "", errors.New("JWT subject is required")
	}

	if claims.Kind == TokenIngest && strings.TrimSpace(claims.ID) == "" {
		return "", errors.New("ingest JWT ID is required")
	}

	if claims.TokenVersion < 0 {
		return "", errors.New("invalid JWT token version")
	}

	issuedAt := claims.IssuedAt.Unix()
	expiresAt := claims.ExpiresAt.Unix()

	if issuedAt <= 0 || expiresAt <= issuedAt {
		return "", errors.New("invalid JWT validity window")
	}

	issuer := claims.Issuer
	if issuer == "" {
		issuer = jwtIssuer
	}

	audience := claims.Audience
	if audience == "" {
		audience = jwtAudience
	}

	if strings.TrimSpace(issuer) == "" || strings.TrimSpace(audience) == "" {
		return "", errors.New("JWT issuer and audience are required")
	}

	payload, err := json.Marshal(jwtPayload{
		Issuer:       issuer,
		Audience:     audience,
		Subject:      claims.Subject,
		ID:           claims.ID,
		Kind:         claims.Kind,
		IssuedAt:     issuedAt,
		ExpiresAt:    expiresAt,
		TokenVersion: claims.TokenVersion,
	})
	if err != nil {
		return "", fmt.Errorf("encode JWT payload: %w", err)
	}

	signingInput := jwtHeader + "." +
		base64.RawURLEncoding.EncodeToString(payload)

	signature := sign(secret, signingInput)

	token := signingInput + "." +
		base64.RawURLEncoding.EncodeToString(signature)

	if len(token) > maxJWTTokenBytes {
		return "", errors.New("JWT exceeds maximum size")
	}

	return token, nil
}

func sign(secret []byte, signingInput string) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}

// VerifyJWT verifies a JWT using the default issuer and audience.
func VerifyJWT(secret []byte, token, wantKind string, now time.Time) (Claims, error) {
	return VerifyJWTWithIssuerAudienceKeys(
		[][]byte{secret},
		token,
		wantKind,
		jwtIssuer,
		jwtAudience,
		now,
	)
}

// VerifyJWTWithIssuerAudienceKeys supports verification with multiple
// candidate HMAC secrets during key rotation.
func VerifyJWTWithIssuerAudienceKeys(
	secrets [][]byte,
	token, wantKind, wantIssuer, wantAudience string,
	now time.Time,
) (Claims, error) {
	if len(token) == 0 || len(token) > maxJWTTokenBytes {
		return Claims{}, ErrInvalidToken
	}

	if wantKind != TokenAccess && wantKind != TokenIngest {
		return Claims{}, ErrInvalidToken
	}

	if now.IsZero() {
		return Claims{}, ErrInvalidToken
	}

	if wantIssuer == "" {
		wantIssuer = jwtIssuer
	}

	if wantAudience == "" {
		wantAudience = jwtAudience
	}

	headerSeg, rest, ok := strings.Cut(token, ".")
	if !ok || headerSeg != jwtHeader {
		return Claims{}, ErrInvalidToken
	}

	payloadSeg, sigSeg, ok := strings.Cut(rest, ".")
	if !ok || payloadSeg == "" || sigSeg == "" ||
		strings.ContainsRune(sigSeg, '.') {
		return Claims{}, ErrInvalidToken
	}

	signingInput := headerSeg + "." + payloadSeg

	signature, err := jwtEncoding.DecodeString(sigSeg)
	if err != nil || !verifySignatureWithAnyKey(
		secrets,
		signingInput,
		signature,
	) {
		return Claims{}, ErrInvalidToken
	}

	body, err := jwtEncoding.DecodeString(payloadSeg)
	if err != nil {
		return Claims{}, ErrInvalidToken
	}

	// Unknown claims are ignored, as RFC 7519 section 4 requires: ingest tokens live for years, so
	// a release that adds a claim must not make its tokens unreadable to the release before it.
	var payload jwtPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return Claims{}, ErrInvalidToken
	}

	if !validJWTPayload(payload, wantKind, wantIssuer, wantAudience) {
		return Claims{}, ErrInvalidToken
	}

	claims := Claims{
		Kind:         payload.Kind,
		Subject:      payload.Subject,
		ID:           payload.ID,
		Issuer:       payload.Issuer,
		Audience:     payload.Audience,
		IssuedAt:     time.Unix(payload.IssuedAt, 0).UTC(),
		ExpiresAt:    time.Unix(payload.ExpiresAt, 0).UTC(),
		TokenVersion: payload.TokenVersion,
	}

	if !now.Before(claims.ExpiresAt.Add(clockSkew)) {
		return Claims{}, ErrExpiredToken
	}

	if claims.IssuedAt.After(now.Add(clockSkew)) {
		return Claims{}, ErrInvalidToken
	}

	return claims, nil
}

func verifySignatureWithAnyKey(
	secrets [][]byte,
	signingInput string,
	signature []byte,
) bool {
	if len(signature) != sha256.Size {
		return false
	}

	matched := 0
	for _, secret := range secrets {
		if len(secret) < MinJWTSecretBytes {
			continue
		}

		expected := sign(secret, signingInput)
		matched |= subtle.ConstantTimeCompare(signature, expected)
	}
	return matched == 1
}

func validJWTPayload(
	payload jwtPayload,
	wantKind, wantIssuer, wantAudience string,
) bool {
	if payload.Issuer != wantIssuer ||
		payload.Audience != wantAudience ||
		payload.Kind != wantKind {
		return false
	}

	if strings.TrimSpace(payload.Subject) == "" ||
		payload.IssuedAt <= 0 ||
		payload.ExpiresAt <= payload.IssuedAt ||
		payload.TokenVersion < 0 {
		return false
	}

	if wantKind == TokenIngest &&
		strings.TrimSpace(payload.ID) == "" {
		return false
	}

	return true
}

// NewJWTSecret generates a cryptographically secure 256-bit secret.
func NewJWTSecret() ([]byte, error) {
	secret := make([]byte, MinJWTSecretBytes)

	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate JWT secret: %w", err)
	}

	return secret, nil
}
