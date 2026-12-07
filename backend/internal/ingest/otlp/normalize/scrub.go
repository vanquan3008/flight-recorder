package normalize

import (
	"regexp"
	"strings"
)

const redacted = "[REDACTED]"

// sensitiveWords name a credential, both in attribute keys and in free text. sensitivePair must match
// every one of them.
var sensitiveWords = []string{
	"password", "passwd", "pwd", "secret", "token", "authorization", "credential", "cookie",
	"apikey", "api_key", "api-key", "api.key",
	"accesskey", "access_key", "access-key", "access.key",
	"privatekey", "private_key", "private-key", "private.key",
}

// tokenPrefixes are the lower-case beginnings of what knownToken matches.
var tokenPrefixes = []string{"akia", "asia", "ghp_", "gho_", "ghu_", "ghs_", "ghr_", "xox", "sk-", "tracepilot_"}

var (
	// A block cut off before its END line is masked to the end of the text.
	privateKeyBlock = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|\z)`)

	// A cookie header holds several "name=value" pairs; sensitivePair alone would mask only the first.
	cookiePairs = regexp.MustCompile(`(?i)(cookie\s*[:=]\s*)(?:\[REDACTED\]|[^\s;,"'}\]]+)(?:;\s*[^\s;,="']+=[^\s;,"']*)*`)

	// The name may be quoted ("k", 'k', or \"k\" for JSON inside a string). The value is masked up to
	// its own closing quote, or to the end of the line when that quote is missing.
	sensitivePair = regexp.MustCompile(`(?i)([a-z0-9_.-]*(?:password|passwd|pwd|secret|token|authorization|credential|cookie|(?:api|access|private)[_.-]?key)\\*["']?\s*(?:=>|[:=])\s*)` +
		`((?:(?:bearer|basic|token|apikey)\s+)?(?:\[REDACTED\]` +
		`|\\+["'][^"'\\]*(?:\\+["'])?` +
		`|"(?:\\[\s\S]|[^"\\])*"|"[^\r\n]*` +
		`|'(?:\\[\s\S]|[^'\\])*'|'[^\r\n]*` +
		`|[^\s,;&"'}\]]+))`)
	openingQuote = regexp.MustCompile(`^\\*["']`)

	// The user name may be empty, and the password may itself contain "@".
	urlUserinfo  = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@:"']*:[^\s/"']+@`)
	authScheme   = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	jsonWebToken = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
	knownToken   = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b|\bgh[pousr]_[A-Za-z0-9]{36,}|\bxox[abprs]-[A-Za-z0-9-]{10,}|\bsk-[A-Za-z0-9_-]{20,}|\btracepilot_[A-Za-z0-9_-]{20,}`)
)

func (normalizer *Normalizer) scrub(value string) string {
	if !normalizer.configuration.ScrubFreeText {
		return value
	}
	return scrubText(value)
}

// scrubText masks credentials inside free text such as log bodies, messages and URLs. A cheap
// substring check guards each regular expression, because ordinary text contains none of them.
func scrubText(value string) string {
	if len(value) < len("pwd=x") {
		return value
	}
	lower := strings.ToLower(value)
	if strings.Contains(lower, "-----begin") {
		value = privateKeyBlock.ReplaceAllString(value, redacted)
	}
	if strings.ContainsAny(lower, ":=") && containsAny(lower, sensitiveWords) {
		value = cookiePairs.ReplaceAllString(value, "${1}"+redacted)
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
	if containsAny(lower, tokenPrefixes) {
		value = knownToken.ReplaceAllString(value, redacted)
	}
	return value
}

// maskPair keeps the name and the value's quotes, so masked JSON stays valid JSON.
func maskPair(match string) string {
	parts := sensitivePair.FindStringSubmatch(match)
	quote := openingQuote.FindString(parts[2])
	return parts[1] + quote + redacted + quote
}

func containsAny(value string, needles []string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}
