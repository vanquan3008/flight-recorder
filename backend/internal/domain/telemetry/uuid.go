package telemetry

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"time"
)

func isHexDigit(character byte) bool {
	return '0' <= character && character <= '9' ||
		'a' <= character && character <= 'f' ||
		'A' <= character && character <= 'F'
}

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
			if !isHexDigit(character) {
				return false
			}
		}
	}
	return true
}

// ValidTraceID reports whether value is a nonzero 32-character hexadecimal trace ID.
func ValidTraceID(value string) bool { return validHexID(value, 32, false) }

// ValidSpanID reports whether value is a nonzero 16-character hexadecimal span ID.
func ValidSpanID(value string) bool { return validHexID(value, 16, false) }

func validHexID(value string, size int, optional bool) bool {
	if value == "" {
		return optional
	}
	if len(value) != size {
		return false
	}
	nonzero := false
	for index := 0; index < len(value); index++ {
		character := value[index]
		if !isHexDigit(character) {
			return false
		}
		nonzero = nonzero || character != '0'
	}
	return nonzero
}

// DeterministicID returns a time-ordered UUIDv7 that is stable for the same
// inputs, so retried records deduplicate.
func DeterministicID(timestamp time.Time, identity ...string) string {
	milliseconds := max(timestamp.UnixMilli(), 0)
	digest := sha256.New()
	var separator = [1]byte{0}
	for index, part := range identity {
		if index > 0 {
			_, _ = digest.Write(separator[:])
		}
		_, _ = io.WriteString(digest, part)
	}
	var sum [sha256.Size]byte
	digest.Sum(sum[:0])

	var identifier [16]byte
	identifier[0] = byte(milliseconds >> 40)
	identifier[1] = byte(milliseconds >> 32)
	identifier[2] = byte(milliseconds >> 24)
	identifier[3] = byte(milliseconds >> 16)
	identifier[4] = byte(milliseconds >> 8)
	identifier[5] = byte(milliseconds)
	copy(identifier[6:], sum[:10])
	identifier[6] = 0x70 | identifier[6]&0x0f
	identifier[8] = 0x80 | identifier[8]&0x3f

	var formatted [36]byte
	formatUUID(&formatted, identifier)
	return string(formatted[:])
}

// NewUUID returns a random time-ordered RFC 9562 UUIDv7.
func NewUUID() (string, error) {
	var identifier [16]byte
	if _, err := rand.Read(identifier[6:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	milliseconds := max(time.Now().UTC().UnixMilli(), 0)
	identifier[0] = byte(milliseconds >> 40)
	identifier[1] = byte(milliseconds >> 32)
	identifier[2] = byte(milliseconds >> 24)
	identifier[3] = byte(milliseconds >> 16)
	identifier[4] = byte(milliseconds >> 8)
	identifier[5] = byte(milliseconds)
	identifier[6] = 0x70 | identifier[6]&0x0f
	identifier[8] = 0x80 | identifier[8]&0x3f

	var formatted [36]byte
	formatUUID(&formatted, identifier)
	return string(formatted[:]), nil
}

func formatUUID(formatted *[36]byte, identifier [16]byte) {
	hex.Encode(formatted[0:8], identifier[0:4])
	formatted[8] = '-'
	hex.Encode(formatted[9:13], identifier[4:6])
	formatted[13] = '-'
	hex.Encode(formatted[14:18], identifier[6:8])
	formatted[18] = '-'
	hex.Encode(formatted[19:23], identifier[8:10])
	formatted[23] = '-'
	hex.Encode(formatted[24:36], identifier[10:16])
}
