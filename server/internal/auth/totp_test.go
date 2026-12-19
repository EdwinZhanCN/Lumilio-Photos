package auth

import (
	"strings"
	"testing"
	"testing/quick"
	"time"
)

func TestTOTPWindowIsTheOldOrder(t *testing.T) {
	at := time.Unix(1_000_000, 0).UTC()
	step := TOTPStep(at)
	got := TOTPWindow(at)
	if len(got) != 3 || got[0] != step-1 || got[1] != step || got[2] != step+1 {
		t.Fatalf("window = %v around %d", got, step)
	}
	if TOTPStep(time.Unix(0, 0)) != 0 || TOTPStep(time.Unix(29, 0)) != 0 || TOTPStep(time.Unix(30, 0)) != 1 {
		t.Fatal("a step is 30 seconds")
	}
}

func TestNormalizeTOTPCode(t *testing.T) {
	for in, want := range map[string]string{"123 456": "123456", " 123456 ": "123456", "12-34-56": "123456", "abc": ""} {
		if got := NormalizeTOTPCode(in); got != want {
			t.Errorf("NormalizeTOTPCode(%q) = %q", in, got)
		}
	}
	if !WellFormedTOTPCode("123456") || WellFormedTOTPCode("12345") || WellFormedTOTPCode("1234567") {
		t.Fatal("a code has six digits")
	}
}

// A step is accepted exactly when it is newer than the last one used, so a
// code can be used once and never replayed (TotpCodeReplayed).
func TestTOTPCounterAcceptedIsStrictlyIncreasing(t *testing.T) {
	prop := func(last, step int64) bool { return TOTPCounterAccepted(last, step) == (step > last) }
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
	if TOTPCounterAccepted(5, 5) || !TOTPCounterAccepted(-1, 0) {
		t.Fatal("equal steps are replays; the first step after -1 is fresh")
	}
}

func TestRecoveryCodeNormalizationAndHash(t *testing.T) {
	if got := NormalizeRecoveryCode(" abcd-efgh "); got != "ABCDEFGH" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeRecoveryCode("AB01-CD1I"); got != "ABCDI" {
		t.Fatalf("the digits 0 and 1 are dropped, every letter is kept: got %q", got)
	}
	if HashRecoveryCode("----") != "" {
		t.Fatal("a code that normalizes to nothing has no hash")
	}
	if HashRecoveryCode("abcd-efgh") != HashRecoveryCode("ABCDEFGH") || len(HashRecoveryCode("ABCDEFGH")) != 64 {
		t.Fatal("the hash is of the normalized text, hex SHA-256")
	}
}

// Whatever bytes the randomness gives, a set ends with ten distinct codes of
// eight letters from the alphabet, shown as two groups of four.
func TestRecoverySetProperty(t *testing.T) {
	prop := func(seed []byte) bool {
		var set RecoverySet
		for i := 0; !set.Full(); i++ {
			raw := make([]byte, RecoveryCodeLength)
			for j := range raw {
				raw[j] = byte(i*7 + j*13 + len(seed) + int(firstOr(seed, j)))
			}
			set.Add(raw)
			if i > 5000 {
				return false
			}
		}
		seen := map[string]bool{}
		for i, c := range set.Codes {
			n := NormalizeRecoveryCode(c)
			if len(c) != 9 || c[4] != '-' || len(n) != RecoveryCodeLength || HashRecoveryCode(c) != set.Hashes[i] || seen[set.Hashes[i]] {
				return false
			}
			for _, r := range n {
				if !strings.ContainsRune(RecoveryCodeAlphabet, r) {
					return false
				}
			}
			seen[set.Hashes[i]] = true
		}
		return len(set.Codes) == RecoveryCodeCount && !set.Add(make([]byte, RecoveryCodeLength))
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 50}); err != nil {
		t.Fatal(err)
	}
}

func firstOr(b []byte, i int) byte {
	if len(b) == 0 {
		return 0
	}
	return b[i%len(b)]
}

func TestRecoverySetRefusesWrongLengthAndDuplicates(t *testing.T) {
	var set RecoverySet
	raw := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	if set.Add(raw[:7]) || !set.Add(raw) || set.Add(raw) || len(set.Codes) != 1 {
		t.Fatal("a code is eight bytes and a duplicate is not added")
	}
}

func TestOTPAuthURI(t *testing.T) {
	got := OTPAuthURI(TOTPIssuer, "alex", "JBSWY3DPEHPK3PXP")
	for _, part := range []string{"otpauth://totp/Lumilio", "secret=JBSWY3DPEHPK3PXP", "algorithm=SHA1", "digits=6", "period=30", "issuer=Lumilio+Photos"} {
		if !strings.Contains(got, part) {
			t.Errorf("%q lacks %q", got, part)
		}
	}
}

func TestNormalizeMFAMethod(t *testing.T) {
	for in, want := range map[string]string{"totp": "totp", " TOTP ": "totp", "recovery_code": "recovery_code", "bogus": "", "passkey": ""} {
		if got := NormalizeMFAMethod(in); got != want {
			t.Errorf("NormalizeMFAMethod(%q) = %q", in, got)
		}
	}
}
