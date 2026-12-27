package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 authenticator apps use HMAC-SHA1.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod        = 30 * time.Second
	totpDigits        = 6
	recoveryCodeCount = 8

	// MFAFailureLimit wrong codes in a row lock the second step for MFALockout. Five guesses each
	// quarter of an hour leave a guesser about one chance in 700 a day.
	MFAFailureLimit = 5
	MFALockout      = 15 * time.Minute
	// MFASetupTTL is how long a setup key waits for its first code.
	MFASetupTTL  = 15 * time.Minute
	sealedPrefix = "v1:"
)

var (
	ErrMFARequired       = errors.New("a code from your authenticator app is required")
	ErrInvalidMFACode    = errors.New("the code is wrong or was already used")
	ErrMFAAlreadyEnabled = errors.New("two-step sign-in is already on")
	ErrMFANotEnabled     = errors.New("two-step sign-in is not on")
	ErrMFASecretUnusable = errors.New("the stored two-step secret cannot be read with the configured keys")
	ErrMFASetupExpired   = errors.New("the setup key expired or was replaced; start the setup again")
	ErrMFALocked         = errors.New("too many wrong codes; try again later")

	secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// MFA is an account's second factor as stored: the secret stays encrypted.
type MFA struct {
	SealedSecret string
	Enabled      bool
	LastStep     int64
	// StartedAt is when the setup began; a pending secret is only good for MFASetupTTL.
	StartedAt time.Time
	// LockedUntil is in the future while too many wrong codes keep the second step shut.
	LockedUntil time.Time
}

// MFALockedError refuses a code, right or wrong, until the lock ends.
type MFALockedError struct{ Until time.Time }

func (*MFALockedError) Error() string        { return ErrMFALocked.Error() }
func (*MFALockedError) Is(target error) bool { return target == ErrMFALocked }

// NewTOTPSecret returns a secret in the form authenticator apps take.
func NewTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return secretEncoding.EncodeToString(raw), nil
}

// TOTPAuthURL is what an authenticator app reads to add the account.
func TOTPAuthURL(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	return "otpauth://totp/" + label + "?" + url.Values{"secret": {secret}, "issuer": {issuer}}.Encode()
}

func totpAt(secret string, step int64) (string, error) {
	key, err := secretEncoding.DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, uint64(step))
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, value%1_000_000), nil
}

// TOTPCode is the code an authenticator app shows for secret at a moment.
func TOTPCode(secret string, at time.Time) (string, error) {
	return totpAt(secret, at.Unix()/int64(totpPeriod/time.Second))
}

// VerifyTOTP accepts the code of the current 30-second step or of a neighbor, for clocks a little
// apart, and only a step newer than lastStep, so that a code seen once cannot be used again.
func VerifyTOTP(secret, code string, now time.Time, lastStep int64) (step int64, ok bool) {
	current := now.Unix() / int64(totpPeriod/time.Second)
	for _, candidate := range []int64{current, current - 1, current + 1} {
		expected, err := totpAt(secret, candidate)
		if err == nil && candidate > lastStep && subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return candidate, true
		}
	}
	return 0, false
}

// CleanCode removes the spaces people type or paste into a code, such as "123 456".
func CleanCode(code string) string { return strings.Join(strings.Fields(code), "") }

// IsTOTPCode tells a cleaned code from an authenticator app from a recovery code.
func IsTOTPCode(code string) bool {
	if len(code) != totpDigits {
		return false
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

// NewRecoveryCodes returns single-use codes for a lost device, and the digests to store.
func NewRecoveryCodes() (codes []string, hashes [][]byte, err error) {
	for range recoveryCodeCount {
		raw := make([]byte, 10)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		// 80 bits: too many to search even with every digest in hand.
		text := strings.ToLower(secretEncoding.EncodeToString(raw))
		codes = append(codes, text[:4]+"-"+text[4:8]+"-"+text[8:12]+"-"+text[12:])
		hashes = append(hashes, HashRecoveryCode(text))
	}
	return codes, hashes, nil
}

// HashRecoveryCode ignores case, spaces, and dashes, so a code can be typed as it was shown or not.
func HashRecoveryCode(code string) []byte {
	normalized := strings.NewReplacer("-", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(code)))
	sum := sha256.Sum256([]byte("tracepilot recovery code:" + normalized))
	return sum[:]
}

func sealingCipher(key []byte) (cipher.AEAD, error) {
	derived := hmac.New(sha256.New, key)
	derived.Write([]byte("tracepilot two-step secret v1"))
	block, err := aes.NewCipher(derived.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SealSecret encrypts a second-factor secret for storage with a key derived from the signing secret.
func SealSecret(key []byte, secret string) (string, error) {
	aead, err := sealingCipher(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return sealedPrefix + base64.RawStdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(secret), nil)), nil
}

// OpenSecret decrypts with the first key that fits; current reports whether that was the first one.
func OpenSecret(keys [][]byte, sealed string) (secret string, current bool, err error) {
	raw, decodeError := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(sealed, sealedPrefix))
	if decodeError != nil || !strings.HasPrefix(sealed, sealedPrefix) {
		return "", false, ErrMFASecretUnusable
	}
	for index, key := range keys {
		aead, cipherError := sealingCipher(key)
		if cipherError != nil || len(raw) < aead.NonceSize() {
			continue
		}
		if plain, openError := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil); openError == nil {
			return string(plain), index == 0, nil
		}
	}
	return "", false, ErrMFASecretUnusable
}

// Who must use two-step sign-in, as configured.
const (
	RequireMFAOff    = "off"
	RequireMFAAdmins = "admins"
	RequireMFAAll    = "all"
)

// MFASetupRequired reports whether policy keeps the account out until it turns two-step sign-in on.
func MFASetupRequired(policy string, user User) bool {
	if user.MFAEnabled {
		return false
	}
	return policy == RequireMFAAll || policy == RequireMFAAdmins && user.PlatformAdmin
}
