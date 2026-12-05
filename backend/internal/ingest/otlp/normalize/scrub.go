package normalize

import (
	"regexp"
	"strings"
)

const redacted = "[REDACTED]"

// Free-text scrubbing masks credentials inside log bodies/messages/URLs using trigger checks before regexes.
var (
	privateKeyBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	sensitivePair   = regexp.MustCompile(`(?i)("?[a-z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_.-]?key|apikey|authorization|credential|private[_.-]?key|access[_.-]?key|cookie)"?\s*[:=]\s*)((?:(?:bearer|basic)\s+)?(?:\[REDACTED\]|"[^"]*"|'[^']*'|[^\s,;&"'}\]]+))`)
	authScheme      = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	jsonWebToken    = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
	urlUserinfo     = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@:]+:[^\s/@]+@`)
	knownToken      = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b|\bgh[pousr]_[A-Za-z0-9]{36,}|\bxox[abprs]-[A-Za-z0-9-]{10,}|\bsk-[A-Za-z0-9_-]{20,}|\btracepilot_[A-Za-z0-9_-]{20,}`)
)

var (
	pairWords    = []string{"password", "passwd", "pwd", "secret", "token", "apikey", "api_key", "api-key", "api.key", "authorization", "credential", "private_key", "private-key", "private.key", "access_key", "access-key", "access.key", "cookie"}
	tokenPrefixs = []string{"akia", "asia", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "xox", "sk-", "tracepilot_"}
)

func containsAny(value string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

func scrubText(value string) string {
	if len(value) < 8 {
		return value
	}
	lower := strings.ToLower(value)
	if strings.Contains(lower, "-----begin") {
		value = privateKeyBlock.ReplaceAllString(value, redacted)
	}
	if strings.ContainsAny(lower, ":=") && containsAny(lower, pairWords) {
		value = sensitivePair.ReplaceAllStringFunc(value, maskPair)
	}
	if strings.Contains(lower, "://") && strings.Contains(lower, "@") {
		value = urlUserinfo.ReplaceAllString(value, "${1}"+redacted+"@")
	}
	if strings.Contains(lower, "bearer") || strings.Contains(lower, "basic") {
		value = authScheme.ReplaceAllString(value, "${1} "+redacted)
	}
	if strings.Contains(lower, "eyj") {
		value = jsonWebToken.ReplaceAllString(value, redacted)
	}
	if containsAny(lower, tokenPrefixs) {
		value = knownToken.ReplaceAllString(value, redacted)
	}
	return value
}

func (normalizer *Normalizer) scrub(value string) string {
	if !normalizer.configuration.ScrubFreeText {
		return value
	}
	return scrubText(value)
}

func maskPair(match string) string {
	parts := sensitivePair.FindStringSubmatch(match)
	quote := ""
	if value := parts[2]; value != "" && (value[0] == '"' || value[0] == '\'') {
		quote = value[:1]
	}
	return parts[1] + quote + redacted + quote
}
