package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestValidUUIDAcceptsOnlyCanonicalText(t *testing.T) {
	for _, value := range []string{"01900000-0000-7000-8000-000000000001", "0190ABCD-0000-7000-8000-00000000000f"} {
		if !ValidUUID(value) {
			t.Errorf("rejected %q", value)
		}
	}
	for _, value := range []string{"", "not-a-uuid", "01900000-0000-7000-8000-00000000000z", "0190000000007000800000000000000100000", "01900000_0000-7000-8000-000000000001", "01900000-0000-7000-8000-0000000000012"} {
		if ValidUUID(value) {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestValidTraceAndSpanIDsRequireNonzeroHex(t *testing.T) {
	if !ValidTraceID("0123456789abcdef0123456789ABCDEF") {
		t.Fatal("rejected valid trace ID")
	}
	if !ValidSpanID("0123456789abcdef") {
		t.Fatal("rejected valid span ID")
	}
	for _, invalid := range []string{"", "0123456789abcdef", strings.Repeat("0", 32), strings.Repeat("z", 32)} {
		if ValidTraceID(invalid) {
			t.Errorf("accepted invalid trace ID %q", invalid)
		}
	}
	for _, invalid := range []string{"", "0123456789abcdef0", strings.Repeat("0", 16), strings.Repeat("g", 16)} {
		if ValidSpanID(invalid) {
			t.Errorf("accepted invalid span ID %q", invalid)
		}
	}
}

func TestDeterministicIDIsStableOrderedUUIDv7(t *testing.T) {
	firstTime := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	first := DeterministicID(firstTime, "trace", "span")
	retry := DeterministicID(firstTime, "trace", "span")
	later := DeterministicID(firstTime.Add(time.Millisecond), "trace", "span")
	if first != retry {
		t.Fatalf("retry ID changed: %q != %q", first, retry)
	}
	if !ValidUUID(first) || first[14] != '7' || !strings.ContainsRune("89ab", rune(first[19])) {
		t.Fatalf("ID is not RFC 9562 version 7 with the RFC variant: %q", first)
	}
	if first >= later {
		t.Fatalf("IDs are not timestamp ordered: %q >= %q", first, later)
	}

	// Verify exact compatibility with canonical NUL-joined SHA-256 layout.
	ms := firstTime.UnixMilli()
	hash := sha256.Sum256([]byte("trace\x00span"))
	var raw [16]byte
	raw[0], raw[1], raw[2], raw[3], raw[4], raw[5] = byte(ms>>40), byte(ms>>32), byte(ms>>24), byte(ms>>16), byte(ms>>8), byte(ms)
	copy(raw[6:], hash[:10])
	raw[6] = 0x70 | raw[6]&0x0f
	raw[8] = 0x80 | raw[8]&0x3f
	encoded := hex.EncodeToString(raw[:])
	want := encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
	if first != want {
		t.Fatalf("DeterministicID() = %q, want %q", first, want)
	}

	preEpoch := DeterministicID(time.UnixMilli(-100), "trace")
	if !strings.HasPrefix(preEpoch, "00000000-0000-7") {
		t.Fatalf("negative timestamp was not clamped to zero: %q", preEpoch)
	}
}

func TestNewUUIDGeneratesDistinctValidUUIDv7(t *testing.T) {
	first, err := NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if !ValidUUID(first) || !ValidUUID(second) || first[14] != '7' || !strings.ContainsRune("89ab", rune(first[19])) {
		t.Fatalf("invalid UUIDv7: %q, %q", first, second)
	}
	if first == second {
		t.Fatalf("expected distinct UUIDs, got duplicate %q", first)
	}
}
