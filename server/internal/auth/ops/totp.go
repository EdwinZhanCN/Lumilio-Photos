package ops

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 with SHA-1 is what the authenticator apps and the old server speak
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// newTOTPSecret is a new secret, base32 as the apps read it.
func newTOTPSecret() (string, error) {
	b, err := randomBytes(auth.TOTPSecretBytes)
	if err != nil {
		return "", fmt.Errorf("generate totp secret: %w", err)
	}
	return base32NoPad.EncodeToString(b), nil
}

// totpCode is the code of a secret at an instant (RFC 6238, SHA-1, 6 digits).
func totpCode(secret string, at time.Time) (string, error) {
	key, err := base32NoPad.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("decode totp secret: %w", err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(auth.TOTPStep(at)))
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)
	o := sum[len(sum)-1] & 0x0f
	bin := (int(sum[o])&0x7f)<<24 | (int(sum[o+1])&0xff)<<16 | (int(sum[o+2])&0xff)<<8 | int(sum[o+3])&0xff
	return fmt.Sprintf("%0*d", auth.TOTPDigits, bin%1000000), nil
}

// totpStep is the time step a presented code belongs to: the offsets -1, 0 and
// +1 are tried in that order and the first match wins (auth.TOTPWindow).
// Whether the step is new is the store's to decide (auth.TOTPCounterAccepted).
func totpStep(secret, code string, now time.Time) (int64, bool) {
	normalized := auth.NormalizeTOTPCode(code)
	if !auth.WellFormedTOTPCode(normalized) {
		return 0, false
	}
	for _, step := range auth.TOTPWindow(now) {
		want, err := totpCode(secret, time.Unix(step*int64(auth.TOTPPeriod/time.Second), 0))
		if err == nil && hmac.Equal([]byte(want), []byte(normalized)) {
			return step, true
		}
	}
	return 0, false
}

// newRecoverySet is ten distinct codes and their hashes.
func newRecoverySet() (auth.RecoverySet, error) {
	var set auth.RecoverySet
	for !set.Full() {
		raw, err := randomBytes(auth.RecoveryCodeLength)
		if err != nil {
			return auth.RecoverySet{}, fmt.Errorf("generate recovery code: %w", err)
		}
		set.Add(raw)
	}
	return set, nil
}
