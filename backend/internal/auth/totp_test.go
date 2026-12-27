package auth

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

// The secret and times of RFC 6238, appendix B, cut to six digits.
func TestTOTPMatchesTheStandard(t *testing.T) {
	secret := secretEncoding.EncodeToString([]byte("12345678901234567890"))
	for unix, code := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		step, ok := VerifyTOTP(secret, code, time.Unix(unix, 0), 0)
		if !ok || step != unix/30 {
			t.Errorf("time %d: code %s refused (step %d)", unix, code, step)
		}
	}
}

func TestTOTPAllowsANeighboringStepAndNoReuse(t *testing.T) {
	secret, err := NewTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_015, 0)
	current, previous, old := now.Unix()/30, now.Unix()/30-1, now.Unix()/30-2
	code := func(step int64) string { text, _ := totpAt(secret, step); return text }
	if step, ok := VerifyTOTP(secret, code(previous), now, 0); !ok || step != previous {
		t.Fatal("the code of the step before was refused")
	}
	if _, ok := VerifyTOTP(secret, code(old), now, 0); ok && code(old) != code(current) && code(old) != code(previous) && code(old) != code(current+1) {
		t.Fatal("a code two steps old was accepted")
	}
	if _, ok := VerifyTOTP(secret, code(current), now, current); ok {
		t.Fatal("a code was accepted twice")
	}
	if _, ok := VerifyTOTP(secret, "12345", now, 0); ok {
		t.Fatal("a short code was accepted")
	}
	if !IsTOTPCode("012345") || IsTOTPCode("abcde-fghij") || IsTOTPCode("1234567") || !IsTOTPCode(CleanCode(" 123 456\t")) || CleanCode("  ") != "" {
		t.Fatal("codes are told apart wrongly")
	}
	if link := TOTPAuthURL("TracePilot", "ann@example.com", secret); !strings.HasPrefix(link, "otpauth://totp/TracePilot:ann@example.com?") || !strings.Contains(link, "secret="+secret) {
		t.Fatalf("link = %s", link)
	}
}

func TestRecoveryCodesAreDistinctAndForgiving(t *testing.T) {
	codes, hashes, err := NewRecoveryCodes()
	if err != nil || len(codes) != 8 || len(hashes) != 8 {
		t.Fatal(len(codes), err)
	}
	seen := map[string]bool{}
	for index, code := range codes {
		if seen[code] || len(code) != 19 {
			t.Fatalf("code %q", code)
		}
		seen[code] = true
		if !bytes.Equal(HashRecoveryCode(" "+strings.ToUpper(strings.ReplaceAll(code, "-", " "))), hashes[index]) {
			t.Fatalf("%q does not match when typed in capitals with a space", code)
		}
	}
}

func TestSecretIsSealedAndSurvivesOneKeyRotation(t *testing.T) {
	oldKey, newKey := []byte("old-signing-secret-0123456789abcdef"), []byte("new-signing-secret-0123456789abcdef")
	sealed, err := SealSecret(oldKey, "JBSWY3DPEHPK3PXP")
	other, _ := SealSecret(oldKey, "JBSWY3DPEHPK3PXP")
	if err != nil || strings.Contains(sealed, "JBSWY3DP") || sealed == other {
		t.Fatalf("sealed = %q, %v", sealed, err)
	}
	if secret, current, err := OpenSecret([][]byte{newKey, oldKey}, sealed); err != nil || secret != "JBSWY3DPEHPK3PXP" || current {
		t.Fatalf("after a rotation: %q, current %t, %v", secret, current, err)
	}
	if _, current, err := OpenSecret([][]byte{oldKey}, sealed); err != nil || !current {
		t.Fatal(err)
	}
	for _, unreadable := range []string{sealed[:len(sealed)-2] + "AA", "JBSWY3DPEHPK3PXP", ""} {
		if _, _, err := OpenSecret([][]byte{newKey}, unreadable); !errors.Is(err, ErrMFASecretUnusable) {
			t.Fatalf("%q: %v", unreadable, err)
		}
	}
}
