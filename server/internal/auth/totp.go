package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The TOTP and recovery-code parameters of the old server
// (`legacy: server/internal/auth/totp.go`, `mfa.go`).
const (
	TOTPDigits    = 6
	TOTPPeriod    = 30 * time.Second
	totpSkewSteps = 1

	RecoveryCodeCount  = 10
	RecoveryCodeLength = 8

	// RecoveryCodeAlphabet is the alphabet of a recovery code; a byte picks a
	// letter by its value modulo the alphabet's length.
	RecoveryCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	TOTPIssuer = "Lumilio Photos"
)

// The lifetimes of the proofs and challenges of the unit.
const (
	LoginMFAChallengeTTL    = 5 * time.Minute  // login-challenge, mfa_pending
	PasswordChangeTokenTTL  = 10 * time.Minute // login-challenge, password_change_pending
	TOTPSetupTTL            = 10 * time.Minute // pending-totp-enrollment
	SecurityVerificationTTL = 5 * time.Minute  // security-verification
	PasskeyChallengeTTL     = 10 * time.Minute // passkey-ceremony
)

// The two MFA methods a code can be presented for.
const (
	MethodTOTP         = "totp"
	MethodRecoveryCode = "recovery_code"
	MethodPasskey      = "passkey"
)

// NormalizeMFAMethod reads the method of a verify request: "totp" or
// "recovery_code" in any case, and "" for anything else.
func NormalizeMFAMethod(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case MethodTOTP:
		return MethodTOTP
	case MethodRecoveryCode:
		return MethodRecoveryCode
	default:
		return ""
	}
}

// TOTPStep is the time step (counter) of an instant.
func TOTPStep(at time.Time) int64 { return at.Unix() / int64(TOTPPeriod/time.Second) }

// TOTPWindow is the steps a code presented at now may belong to. The old
// server tried the offsets -1, 0 and +1 in that order and took the first
// match, so the order is part of the answer.
func TOTPWindow(now time.Time) []int64 {
	steps := make([]int64, 0, 2*totpSkewSteps+1)
	for offset := -totpSkewSteps; offset <= totpSkewSteps; offset++ {
		steps = append(steps, TOTPStep(now.Add(time.Duration(offset)*TOTPPeriod)))
	}
	return steps
}

// NormalizeTOTPCode keeps the digits of a presented code.
func NormalizeTOTPCode(code string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(strings.ReplaceAll(code, " ", "")) {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// WellFormedTOTPCode reports whether a normalized code has the right length;
// a code of another length is never compared.
func WellFormedTOTPCode(normalized string) bool { return len(normalized) == TOTPDigits }

// TOTPCounterAccepted is the replay rule: a code is accepted only for a step
// above the last one used (`UseTOTPCode`, `last_used_counter < ?2`).
func TOTPCounterAccepted(lastUsed, step int64) bool { return lastUsed < step }

// NormalizeRecoveryCode keeps the letters A-Z and the digits 2-9 of a
// presented recovery code, upper-cased.
func NormalizeRecoveryCode(code string) string {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	var b strings.Builder
	for _, r := range normalized {
		if (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// HashRecoveryCode is the stored form of a recovery code: the hex SHA-256 of
// its normalized text, "" for a code that normalizes to nothing.
func HashRecoveryCode(code string) string {
	normalized := NormalizeRecoveryCode(code)
	if normalized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// RecoverySet collects the codes of one generation. The randomness is the
// caller's: Add takes the bytes of one candidate code.
type RecoverySet struct {
	Codes  []string // shown to the user, "ABCD-EFGH"
	Hashes []string // stored
}

// Full reports whether the set has all its codes.
func (s *RecoverySet) Full() bool { return len(s.Codes) >= RecoveryCodeCount }

// Add turns RecoveryCodeLength random bytes into a code and adds it unless
// its hash is already in the set. It reports whether it was added.
func (s *RecoverySet) Add(raw []byte) bool {
	if len(raw) != RecoveryCodeLength || s.Full() {
		return false
	}
	var b strings.Builder
	for _, v := range raw {
		b.WriteByte(RecoveryCodeAlphabet[int(v)%len(RecoveryCodeAlphabet)])
	}
	normalized := b.String()
	hash := HashRecoveryCode(normalized)
	for _, h := range s.Hashes {
		if h == hash {
			return false
		}
	}
	s.Codes = append(s.Codes, normalized[:4]+"-"+normalized[4:])
	s.Hashes = append(s.Hashes, hash)
	return true
}

// OTPAuthURI is the provisioning URI a TOTP app reads.
func OTPAuthURI(issuer, accountName, secret string) string {
	values := url.Values{}
	values.Set("secret", secret)
	values.Set("issuer", issuer)
	values.Set("algorithm", "SHA1")
	values.Set("digits", strconv.Itoa(TOTPDigits))
	values.Set("period", strconv.Itoa(int(TOTPPeriod/time.Second)))
	return (&url.URL{
		Scheme:   "otpauth",
		Host:     "totp",
		Path:     "/" + issuer + ":" + accountName,
		RawQuery: values.Encode(),
	}).String()
}
