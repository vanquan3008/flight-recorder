package auth

import (
	"bytes"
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
	maxJWTHeaderBytes = 512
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
	KeyID        string
	TokenVersion int64
}

type jwtHeaderPayload struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
	KeyID     string `json:"kid,omitempty"`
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

var jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// SignJWT signs claims with HMAC-SHA256.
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
	if claims.IssuedAt.IsZero() || claims.IssuedAt.Unix() <= 0 || claims.ExpiresAt.IsZero() || !claims.ExpiresAt.After(claims.IssuedAt) {
		return "", errors.New("invalid JWT validity window")
	}
	header, headerError := encodeJWTHeader(claims.KeyID)
	if headerError != nil {
		return "", fmt.Errorf("encode JWT header: %w", headerError)
	}
	issuer := claims.Issuer
	if issuer == "" {
		issuer = jwtIssuer
	}
	audience := claims.Audience
	if audience == "" {
		audience = jwtAudience
	}
	body, marshalError := json.Marshal(jwtPayload{
		Issuer: issuer, Audience: audience, Subject: claims.Subject, ID: claims.ID, Kind: claims.Kind,
		IssuedAt: claims.IssuedAt.Unix(), ExpiresAt: claims.ExpiresAt.Unix(),
		TokenVersion: claims.TokenVersion,
	})
	if marshalError != nil {
		return "", fmt.Errorf("encode JWT: %w", marshalError)
	}
	signingInput := header + "." + base64.RawURLEncoding.EncodeToString(body)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sign(secret, signingInput)), nil
}

func encodeJWTHeader(keyID string) (string, error) {
	if keyID == "" {
		return jwtHeader, nil
	}
	raw, err := json.Marshal(jwtHeaderPayload{Algorithm: "HS256", Type: "JWT", KeyID: keyID})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func validJWTHeader(segment string) (string, bool) {
	if segment == jwtHeader {
		return "", true
	}
	if len(segment) == 0 || len(segment) > maxJWTHeaderBytes {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		return "", false
	}
	var header jwtHeaderPayload
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&header); err != nil || decoder.More() {
		return "", false
	}
	if header.Algorithm != "HS256" || header.Type != "JWT" {
		return "", false
	}
	return header.KeyID, true
}

func sign(secret []byte, signingInput string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}

// VerifyJWT checks the signature, issuer, audience, kind and expiry using defaults.
func VerifyJWT(secret []byte, token, wantKind string, now time.Time) (Claims, error) {
	return VerifyJWTWithIssuerAudienceKeys([][]byte{secret}, token, wantKind, jwtIssuer, jwtAudience, now)
}

// VerifyJWTWithIssuerAudience checks the signature, custom issuer and audience, kind and expiry.
func VerifyJWTWithIssuerAudience(secret []byte, token, wantKind, wantIssuer, wantAudience string, now time.Time) (Claims, error) {
	return VerifyJWTWithIssuerAudienceKeys([][]byte{secret}, token, wantKind, wantIssuer, wantAudience, now)
}

// VerifyJWTWithIssuerAudienceKeys verifies a JWT against one or more candidate HMAC secrets
// (supporting zero-downtime key rotation), custom issuer/audience, token kind, and expiry.
func VerifyJWTWithIssuerAudienceKeys(secrets [][]byte, token, wantKind, wantIssuer, wantAudience string, now time.Time) (Claims, error) {
	if len(token) == 0 || len(token) > maxJWTTokenBytes {
		return Claims{}, ErrInvalidToken
	}
	if wantIssuer == "" {
		wantIssuer = jwtIssuer
	}
	if wantAudience == "" {
		wantAudience = jwtAudience
	}
	headerSeg, rest, ok := strings.Cut(token, ".")
	if !ok {
		return Claims{}, ErrInvalidToken
	}
	keyID, headerOK := validJWTHeader(headerSeg)
	if !headerOK {
		return Claims{}, ErrInvalidToken
	}
	payloadSeg, sigSeg, ok := strings.Cut(rest, ".")
	if !ok || payloadSeg == "" || sigSeg == "" || strings.ContainsRune(sigSeg, '.') {
		return Claims{}, ErrInvalidToken
	}
	signature, signatureError := base64.RawURLEncoding.DecodeString(sigSeg)
	if signatureError != nil || !verifySignatureWithAnyKey(secrets, token[:len(headerSeg)+1+len(payloadSeg)], signature) {
		return Claims{}, ErrInvalidToken
	}
	body, bodyError := base64.RawURLEncoding.DecodeString(payloadSeg)
	if bodyError != nil {
		return Claims{}, ErrInvalidToken
	}
	var payload jwtPayload
	if unmarshalError := json.Unmarshal(body, &payload); unmarshalError != nil {
		return Claims{}, ErrInvalidToken
	}
	if !validJWTPayload(payload, wantKind, wantIssuer, wantAudience) {
		return Claims{}, ErrInvalidToken
	}
	claims := Claims{
		Kind: payload.Kind, Subject: payload.Subject, ID: payload.ID,
		Issuer: payload.Issuer, Audience: payload.Audience, KeyID: keyID,
		IssuedAt: time.Unix(payload.IssuedAt, 0).UTC(), ExpiresAt: time.Unix(payload.ExpiresAt, 0).UTC(),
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

func verifySignatureWithAnyKey(secrets [][]byte, signingInput string, signature []byte) bool {
	matched := false
	for _, secret := range secrets {
		if len(secret) < MinJWTSecretBytes {
			continue
		}
		if subtle.ConstantTimeCompare(signature, sign(secret, signingInput)) == 1 {
			matched = true
		}
	}
	return matched
}

func validJWTPayload(payload jwtPayload, wantKind, wantIssuer, wantAudience string) bool {
	if payload.Issuer != wantIssuer || payload.Audience != wantAudience || payload.Kind != wantKind {
		return false
	}
	if strings.TrimSpace(payload.Subject) == "" || payload.IssuedAt <= 0 || payload.ExpiresAt <= payload.IssuedAt {
		return false
	}
	if wantKind == TokenIngest && strings.TrimSpace(payload.ID) == "" {
		return false
	}
	return true
}

func NewJWTSecret() ([]byte, error) {
	secret := make([]byte, MinJWTSecretBytes)
	if _, readError := rand.Read(secret); readError != nil {
		return nil, fmt.Errorf("generate JWT secret: %w", readError)
	}
	return secret, nil
}
