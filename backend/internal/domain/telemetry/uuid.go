package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// ValidUUID reports whether value is a UUID in canonical 8-4-4-4-12 text form.
func ValidUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index := 0; index < len(value); index++ {
		character := value[index]
		switch index {
		case 8, 13, 18, 23:
			if character != '-' {
				return false
			}
		default:
			if !('0' <= character && character <= '9' || 'a' <= character && character <= 'f' || 'A' <= character && character <= 'F') {
				return false
			}
		}
	}
	return true
}

// DeterministicID returns a time-ordered UUIDv7 that is stable for the same
// inputs, so retried records deduplicate.
func DeterministicID(timestamp time.Time, identity ...string) string {
	milliseconds := timestamp.UnixMilli()
	hash := sha256.Sum256([]byte(strings.Join(identity, "\x00")))
	var identifier [16]byte
	identifier[0] = byte(milliseconds >> 40)
	identifier[1] = byte(milliseconds >> 32)
	identifier[2] = byte(milliseconds >> 24)
	identifier[3] = byte(milliseconds >> 16)
	identifier[4] = byte(milliseconds >> 8)
	identifier[5] = byte(milliseconds)
	copy(identifier[6:], hash[:10])
	identifier[6] = 0x70 | identifier[6]&0x0f
	identifier[8] = 0x80 | identifier[8]&0x3f

	encoded := hex.EncodeToString(identifier[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
}
