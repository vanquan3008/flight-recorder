// Package notification defines webhook models and encrypted outbox secret helpers.
package notification

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/netaddr"
)

var (
	ErrWebhookNotFound  = errors.New("webhook not found")
	ErrInvalidWebhook   = errors.New("invalid webhook configuration")
	ErrNameExists       = errors.New("webhook name already exists")
	ErrDeliveryNotFound = errors.New("webhook delivery not found")
	// ErrDeliveryActive and ErrWebhookDisabled refuse a redelivery that would do nothing.
	ErrDeliveryActive  = errors.New("this delivery is still being attempted")
	ErrWebhookDisabled = errors.New("enable the webhook before sending a delivery again")
)

// AllowedEvents is the set of event types that can be subscribed to.
var AllowedEvents = map[string]struct{}{
	"incident.opened":   {},
	"incident.resolved": {},
}

// Webhook is the configuration for an outbound notification endpoint.
type Webhook struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// WebhookRecord is the delivery-time view carrying the secret (kept out of Webhook API responses).
type WebhookRecord struct {
	ID        string
	ProjectID string
	URL       string
	Secret    string
}

// IssuedWebhook contains the one-time secret returned only upon creation.
type IssuedWebhook struct {
	Webhook
	Secret string `json:"secret"`
}

// DeliveryOutcome records the terminal or retryable result of a delivery attempt.
type DeliveryOutcome struct {
	DeliveryID string
	WebhookID  string
	ProjectID  string
	// Attempt is the attempt number the delivery was claimed with. The store
	// ignores an outcome whose lease expired and was claimed again, which shows
	// as a higher attempt number on the delivery.
	Attempt       int
	HTTPStatus    int
	LastError     string
	Succeeded     bool
	Permanent     bool
	NextAttemptAt time.Time
}

// WebhookTestResult reports the immediate probe result of POST /webhooks/{id}/test.
type WebhookTestResult struct {
	WebhookID  string `json:"webhook_id"`
	DeliveryID string `json:"delivery_id"`
	Succeeded  bool   `json:"succeeded"`
	HTTPStatus *int   `json:"http_status,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

// DeliveryAttempt holds a claimed delivery with its decrypted secret in memory.
type DeliveryAttempt struct {
	Delivery
	ProjectID string
	URL       string
	Secret    string
	Payload   []byte
}

type WebhookFilter struct {
	Before   time.Time
	CursorID string
	Limit    int
}

type Delivery struct {
	ID            string    `json:"id"`
	WebhookID     string    `json:"webhook_id"`
	EventType     string    `json:"event_type"`
	Status        string    `json:"status"`
	Attempt       int       `json:"attempt"`
	MaxAttempts   int       `json:"max_attempts"`
	HTTPStatus    *int      `json:"http_status,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
	CreatedAt     time.Time `json:"created_at"`
}

type DeliveryFilter struct {
	WebhookID string
	Status    string
	Before    time.Time
	CursorID  string
	Limit     int
}

// NormalizeDeliveryStatus validates and normalizes optional delivery status filters.
func NormalizeDeliveryStatus(value string) (string, bool) {
	status := strings.ToLower(strings.TrimSpace(value))
	switch status {
	case "pending", "sending", "succeeded", "failed":
		return status, true
	default:
		return "", false
	}
}

// CreateWebhookParams is the input for creating a new webhook.
type CreateWebhookParams struct {
	Name   string
	URL    string
	Secret string
	Events []string
}

type UpdateWebhookParams struct {
	Name    string
	URL     string
	Events  []string
	Enabled *bool
}

func normalizeWebhookFields(name, rawURL string, events []string) (string, string, []string) {
	return strings.TrimSpace(name), strings.TrimSpace(rawURL), normalizeEvents(events)
}

// Normalize trims names/URLs and deduplicates event names while preserving order.
func (p CreateWebhookParams) Normalize() CreateWebhookParams {
	p.Name, p.URL, p.Events = normalizeWebhookFields(p.Name, p.URL, p.Events)
	return p
}

// Normalize trims names/URLs and deduplicates event names while preserving order.
func (p UpdateWebhookParams) Normalize() UpdateWebhookParams {
	p.Name, p.URL, p.Events = normalizeWebhookFields(p.Name, p.URL, p.Events)
	return p
}

func normalizeEvents(events []string) []string {
	if len(events) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(events))
	normalized := make([]string, 0, len(events))
	for _, raw := range events {
		event := strings.TrimSpace(raw)
		if event == "" {
			continue
		}
		if _, exists := seen[event]; exists {
			continue
		}
		seen[event] = struct{}{}
		normalized = append(normalized, event)
	}
	return normalized
}

func (p UpdateWebhookParams) Validate() error {
	return (CreateWebhookParams{Name: p.Name, URL: p.URL, Events: p.Events}).Validate()
}

func (p CreateWebhookParams) Validate() error {
	p = p.Normalize()
	if p.Name == "" || len(p.Name) > 128 {
		return fmt.Errorf("%w: webhook name must be 1-128 characters", ErrInvalidWebhook)
	}
	parsed, parseError := url.ParseRequestURI(p.URL)
	if parseError != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || strings.Contains(p.URL, "#") {
		return fmt.Errorf("%w: webhook URL must be an HTTPS URL without credentials or fragments", ErrInvalidWebhook)
	}
	if address, addressError := netip.ParseAddr(parsed.Hostname()); addressError == nil && !netaddr.IsPublic(address) {
		return fmt.Errorf("%w: webhook URL must not target a private or reserved IP", ErrInvalidWebhook)
	}
	if len(p.URL) > 2048 {
		return fmt.Errorf("%w: webhook URL is too long", ErrInvalidWebhook)
	}
	if p.Secret != "" && len(p.Secret) < 16 {
		return fmt.Errorf("%w: webhook secret must be at least 16 characters", ErrInvalidWebhook)
	}
	if len(p.Events) == 0 {
		return fmt.Errorf("%w: at least one event type is required", ErrInvalidWebhook)
	}
	for _, event := range p.Events {
		if _, ok := AllowedEvents[event]; !ok {
			return fmt.Errorf("%w: event type is not allowed: %s", ErrInvalidWebhook, event)
		}
	}
	return nil
}

// DecodeEncryptionKey accepts either hex or standard/raw URL-safe base64 and
// requires exactly 32 bytes for AES-256-GCM. It keeps key parsing at the
// configuration boundary so storage never guesses at key formats.
func DecodeEncryptionKey(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("webhook encryption key is required")
	}
	if decoded, err := hex.DecodeString(value); err == nil && len(decoded) == 32 {
		return decoded, nil
	}
	for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if decoded, err := encoding.DecodeString(value); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	return nil, errors.New("webhook encryption key must encode exactly 32 bytes (hex or base64)")
}

func newWebhookAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("webhook encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create webhook cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create webhook AEAD: %w", err)
	}
	return gcm, nil
}

func EncryptSecret(key []byte, secret string) (string, error) {
	gcm, err := newWebhookAEAD(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate webhook nonce: %w", err)
	}
	ciphertext := gcm.Seal(nil, nonce, []byte(secret), nil)
	encoded := append(nonce, ciphertext...)
	return "v1:" + base64.RawStdEncoding.EncodeToString(encoded), nil
}

func DecryptSecret(key []byte, value string) (string, error) {
	if !strings.HasPrefix(value, "v1:") {
		return "", errors.New("webhook secret has an unsupported format")
	}
	gcm, err := newWebhookAEAD(key)
	if err != nil {
		return "", err
	}
	encoded, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, "v1:"))
	if err != nil {
		return "", fmt.Errorf("decode webhook secret: %w", err)
	}
	if len(encoded) < gcm.NonceSize() {
		return "", errors.New("webhook secret is truncated")
	}
	plaintext, err := gcm.Open(nil, encoded[:gcm.NonceSize()], encoded[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("webhook secret authentication failed")
	}
	return string(plaintext), nil
}
