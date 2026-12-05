package notification

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestSecretEncryptionRoundTripAndAuthentication(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	ciphertext, err := EncryptSecret(key, "webhook-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if ciphertext == "webhook-secret-value" || !strings.HasPrefix(ciphertext, "v1:") {
		t.Fatalf("ciphertext is not an encrypted envelope: %q", ciphertext)
	}
	plaintext, err := DecryptSecret(key, ciphertext)
	if err != nil || plaintext != "webhook-secret-value" {
		t.Fatalf("round trip plaintext=%q error=%v", plaintext, err)
	}
	key[0]++
	if _, err := DecryptSecret(key, ciphertext); err == nil {
		t.Fatal("tampered key decrypted the secret")
	}
}

func TestDecodeEncryptionKeyAcceptsHexAndBase64(t *testing.T) {
	raw := []byte(strings.Repeat("x", 32))
	if decoded, err := DecodeEncryptionKey(hex.EncodeToString(raw)); err != nil || string(decoded) != string(raw) {
		t.Fatalf("hex key decode = %q, %v", decoded, err)
	}
}

func TestWebhookValidationRejectsSSRFTargets(t *testing.T) {
	for _, url := range []string{"http://example.com/hook", "https://127.0.0.1/hook", "https://user:pass@example.com/hook", "https://example.com/hook#fragment"} {
		err := (CreateWebhookParams{Name: "test", URL: url, Events: []string{"incident.opened"}}).Validate()
		if err == nil {
			t.Fatalf("Validate(%q) accepted an unsafe URL", url)
		}
	}
}

func TestWebhookValidationOnlyAllowsProducedEvents(t *testing.T) {
	params := CreateWebhookParams{Name: "test", URL: "https://example.com/hook", Events: []string{"incident.opened", "incident.resolved"}}
	if err := params.Validate(); err != nil {
		t.Fatal(err)
	}
	params.Events = []string{"detection.created"}
	if err := params.Validate(); err == nil {
		t.Fatal("obsolete event accepted")
	}
}

func TestWebhookNormalizationDeduplicatesEventsAndValidatesDeliveryStatus(t *testing.T) {
	normalized := (CreateWebhookParams{
		Name:   "  on-call  ",
		URL:    "  https://example.com/hook  ",
		Events: []string{" incident.opened ", "incident.opened", "incident.resolved"},
	}).Normalize()
	if normalized.Name != "on-call" || normalized.URL != "https://example.com/hook" {
		t.Fatalf("unexpected normalized strings: %+v", normalized)
	}
	if len(normalized.Events) != 2 || normalized.Events[0] != "incident.opened" || normalized.Events[1] != "incident.resolved" {
		t.Fatalf("unexpected deduplicated events: %v", normalized.Events)
	}
	if status, ok := NormalizeDeliveryStatus(" FAILED "); !ok || status != "failed" {
		t.Fatalf("NormalizeDeliveryStatus(FAILED) = %q, %t", status, ok)
	}
	if _, ok := NormalizeDeliveryStatus("unknown"); ok {
		t.Fatal("unexpected acceptance of invalid delivery status")
	}
}
