package auth

import (
	"errors"
	"testing"
	"time"
)

func proofRow() SecurityRow {
	return SecurityRow{UserID: 7, AuthVersion: 3, Purpose: PurposeTOTPDisable, ExpiresAt: t0.Add(SecurityVerificationTTL)}
}

func TestSecurityStateOf(t *testing.T) {
	r := proofRow()
	if SecurityStateOf(r, 3, t0) != SecIssued {
		t.Error("issued")
	}
	if SecurityStateOf(r, 3, r.ExpiresAt) != SecExpired {
		t.Error("expired at its expiry instant: expires_at > now is required")
	}
	if SecurityStateOf(r, 4, t0) != SecExpired {
		t.Error("an auth_version bump expires it")
	}
	r.Consumed = true
	if SecurityStateOf(r, 4, t0.Add(time.Hour)) != SecConsumed {
		t.Error("consumed is terminal and wins")
	}
}

// Every cell of security-verification that a consume reaches, in every state.
func TestDecideConsumeProof(t *testing.T) {
	cases := []struct {
		name    string
		found   bool
		mod     func(*SecurityRow)
		version int64
		purpose SecurityPurpose
		now     time.Time
		ok      bool
		state   SecState // the row of the refusing cell
		event   SecEvent
	}{
		{"issued, matching", true, func(*SecurityRow) {}, 3, PurposeTOTPDisable, t0, true, "", ""},
		{"wrong purpose", true, func(*SecurityRow) {}, 3, PurposeTOTPSetup, t0, false, SecIssued, SecConsumeWrongPurpose},
		{"consumed", true, func(r *SecurityRow) { r.Consumed = true }, 3, PurposeTOTPDisable, t0, false, SecConsumed, SecConsumeMatching},
		{"consumed, wrong purpose", true, func(r *SecurityRow) { r.Consumed = true }, 3, PurposeTOTPSetup, t0, false, SecConsumed, SecConsumeWrongPurpose},
		{"expired by time", true, func(*SecurityRow) {}, 3, PurposeTOTPDisable, t0.Add(time.Hour), false, SecExpired, SecConsumeMatching},
		{"expired by version", true, func(*SecurityRow) {}, 4, PurposeTOTPDisable, t0, false, SecExpired, SecConsumeMatching},
		{"no row", false, func(*SecurityRow) {}, 3, PurposeTOTPDisable, t0, false, SecNone, SecConsumeMatching},
	}
	for _, c := range cases {
		r := proofRow()
		c.mod(&r)
		to, err := DecideConsumeProof(c.found, r, c.version, c.purpose, c.now)
		if c.ok {
			if err != nil || to != SecConsumed {
				t.Errorf("%s: %q %v", c.name, to, err)
			}
			continue
		}
		fromCell(t, err, ErrInvalidSecurityProof, "security-verification", string(c.state), string(c.event))
	}
	// A purpose that is none of the four is refused from the request alone,
	// before the lookup: no cell (amendment 509).
	if _, err := DecideConsumeProof(true, proofRow(), 3, "x", t0); !errors.Is(err, ErrInvalidSecurityProof) {
		t.Errorf("unknown purpose: %v", err)
	}
}

// `(none)` x Issue of security-verification: the proof is inserted issued,
// and the four refusals come from the cell in its order (amendment 509).
func TestDecideIssueProof(t *testing.T) {
	ok := IssueProofFacts{UserFound: true, User: activeUser(), PasswordOK: true, Purpose: PurposeTOTPSetup, Factors: FacTotp, Method: MethodTOTP}
	for _, p := range []SecurityPurpose{PurposeTOTPSetup, PurposeTOTPDisable, PurposeRecoveryRegenerate, PurposePasskeyMutation} {
		f := ok
		f.Purpose = p
		if s, err := DecideIssueProof(f); err != nil || s != SecIssued {
			t.Errorf("%s: %q %v", p, s, err)
		}
	}
	noTOTP := ok
	noTOTP.Factors, noTOTP.Method = FacNone, ""
	if s, err := DecideIssueProof(noTOTP); err != nil || s != SecIssued {
		t.Errorf("without TOTP no method is needed: %q %v", s, err)
	}
	rec := ok
	rec.Method = MethodRecoveryCode
	if s, err := DecideIssueProof(rec); err != nil || s != SecIssued {
		t.Errorf("a recovery code: %q %v", s, err)
	}
	if consumed, err := ProofConsumed(SecIssued); err != nil || consumed {
		t.Error("issued is written unconsumed")
	}
	if _, err := ProofConsumed(SecExpired); err == nil {
		t.Error("expired is derived, never written")
	}

	inactive := activeUser()
	inactive.IsActive = false
	cases := []struct {
		name string
		mod  func(*IssueProofFacts)
		want error
	}{
		// Each case also breaks every later check, so the order is held.
		{"no user", func(f *IssueProofFacts) { f.UserFound = false; f.PasswordOK = false; f.Purpose = "x"; f.Method = "" }, ErrUserNotFound},
		{"inactive user", func(f *IssueProofFacts) { f.User = inactive; f.PasswordOK = false; f.Purpose = "x"; f.Method = "" }, ErrUserNotFound},
		{"wrong password", func(f *IssueProofFacts) { f.PasswordOK = false; f.Purpose = "x"; f.Method = "" }, ErrInvalidCurrentSecret},
		{"unknown purpose", func(f *IssueProofFacts) { f.Purpose = "login"; f.Method = "" }, ErrInvalidSecurityProof},
		{"no method while TOTP is on", func(f *IssueProofFacts) { f.Method = "" }, ErrInvalidSecurityProof},
	}
	for _, c := range cases {
		f := ok
		c.mod(&f)
		s, err := DecideIssueProof(f)
		if s != "" {
			t.Errorf("%s: a refusal makes no row: %q", c.name, s)
		}
		fromCell(t, err, c.want, "security-verification", "(none)", "Issue")
		if errors.Is(c.want, ErrUserNotFound) && errors.Is(err, ErrInvalidCurrentSecret) {
			t.Errorf("%s: the user is decided first", c.name)
		}
	}
	// The factor set's error is answered after the purpose, as the old code
	// read the status after it: it is no refusal of the cell.
	bad := ok
	bad.FactorsErr = ErrInvalidMFAState
	if _, err := DecideIssueProof(bad); !errors.Is(err, ErrInvalidMFAState) {
		t.Errorf("factors error: %v", err)
	}
	bad.Purpose = "x"
	if _, err := DecideIssueProof(bad); !errors.Is(err, ErrInvalidSecurityProof) {
		t.Errorf("the purpose comes before the factors: %v", err)
	}
}

func TestEnrollmentStates(t *testing.T) {
	row := EnrollmentRow{UserID: 7, AuthVersion: 3, ExpiresAt: t0.Add(TOTPSetupTTL)}
	check := func(name string, found bool, r EnrollmentRow, user UserID, ver int64, now time.Time, codeOK bool, want error, wantTo EnrollState, cell EnrollState) {
		t.Helper()
		to, got := DecideEnableTOTP(found, r, user, ver, now, codeOK)
		if !errors.Is(got, want) || to != wantTo {
			t.Errorf("%s: %q %v, want %q %v", name, to, got, wantTo, want)
		}
		if errors.Is(want, ErrExpiredMFAToken) {
			ev := EnrollEnableOk
			if !codeOK {
				ev = EnrollEnableBadCode
			}
			fromCell(t, got, ErrExpiredMFAToken, "pending-totp-enrollment", string(cell), string(ev))
		}
	}
	check("pending, good code", true, row, 7, 3, t0, true, nil, EnrollConsumed, "")
	check("pending, bad code stays pending", true, row, 7, 3, t0, false, ErrInvalidMFACode, EnrollPending, "")
	check("deleted (no row)", false, EnrollmentRow{}, 7, 3, t0, true, ErrExpiredMFAToken, "", EnrollDeleted)
	check("another user's setup", true, row, 8, 3, t0, true, ErrExpiredMFAToken, "", EnrollDeleted)
	check("version moved", true, row, 7, 4, t0, true, ErrExpiredMFAToken, "", EnrollExpired)
	check("past its life", true, row, 7, 3, row.ExpiresAt, true, ErrExpiredMFAToken, "", EnrollExpired)
	consumed := row
	consumed.Consumed = true
	check("consumed, good code", true, consumed, 7, 3, t0, true, ErrExpiredMFAToken, "", EnrollConsumed)
	check("consumed, bad code", true, consumed, 7, 3, t0, false, ErrExpiredMFAToken, "", EnrollConsumed)
}

// `(none)` x BeginSetupAgain makes the new setup pending; every existing row
// of the user is deleted by its own step (amendment 507).
func TestDecideBeginTOTP(t *testing.T) {
	s, err := DecideBeginTOTP(true)
	if err != nil || s != EnrollPending {
		t.Fatalf("begin = %q %v", s, err)
	}
	if consumed, err := EnrollmentConsumed(s); err != nil || consumed {
		t.Error("pending is written unconsumed")
	}
	if _, err := EnrollmentConsumed(EnrollExpired); err == nil {
		t.Error("expired is derived, never written")
	}
	_, err = DecideBeginTOTP(false)
	fromCell(t, err, ErrUserNotFound, "pending-totp-enrollment", "(none)", "BeginSetupAgain")
	for _, from := range []EnrollState{EnrollPending, EnrollConsumed, EnrollExpired, EnrollDeleted} {
		if to, err := DecideDropEnrollment(from); err != nil || to != EnrollDeleted {
			t.Errorf("%s x BeginSetupAgain = %q %v", from, to, err)
		}
	}
}

func TestDecideConsumeRecoveryCode(t *testing.T) {
	if to, err := DecideConsumeRecoveryCode(true, false); err != nil || to != RecUsed {
		t.Errorf("an unused code is consumed: %q %v", to, err)
	}
	_, err := DecideConsumeRecoveryCode(true, true)
	fromCell(t, err, ErrInvalidMFACode, "recovery-code", "used", "Consume")
	_, err = DecideConsumeRecoveryCode(false, false)
	fromCell(t, err, ErrInvalidMFACode, "recovery-code", "deleted", "Consume")
}

// ReplaceSet: each new code is `(none)` x ReplaceSet, unused; each stored one
// is its own step to deleted (amendment 507).
func TestDecideReplaceSet(t *testing.T) {
	s, err := DecideReplaceSet()
	if err != nil || s != RecUnused {
		t.Fatalf("replace = %q %v", s, err)
	}
	if used, err := RecoveryUsed(s); err != nil || used {
		t.Error("unused is written unused")
	}
	if _, err := RecoveryUsed(RecDeleted); err == nil {
		t.Error("deleted is no row")
	}
	for _, used := range []bool{false, true} {
		if to, err := DecideDropRecoveryCode(RecoveryStateOf(used)); err != nil || to != RecDeleted {
			t.Errorf("used=%v: %q %v", used, to, err)
		}
	}
}

func TestPasskeyAndMFALoginGuards(t *testing.T) {
	u := activeUser()
	if s, err := DecidePasskeyBegin(PasskeyBeginFacts{Found: true, User: u, TOTPEnabled: true, PasskeyCount: 1}); err != nil || s != PkLoginChallenge {
		t.Errorf("begin: %q %v", s, err)
	}
	off := u
	off.IsActive = false
	for _, f := range []PasskeyBeginFacts{{}, {Found: true, User: off, TOTPEnabled: true, PasskeyCount: 1}, {Found: true, User: u, PasskeyCount: 1}, {Found: true, User: u, TOTPEnabled: true},
		{Found: true, User: u, TOTPEnabled: true, PasskeyCount: 1, Unavailable: errors.New("passkeys off")}} {
		_, err := DecidePasskeyBegin(f)
		fromCell(t, err, ErrPasskeyNotConfigured, "passkey-ceremony", "idle", "BeginLogin")
	}
	if s, err := DecidePasskeyEnrollBegin(PasskeyEnrollBeginFacts{Found: true, User: u, TOTPEnabled: true}); err != nil || s != PkEnrollChallenge {
		t.Errorf("enrol begin: %q %v", s, err)
	}
	unavailable := errors.New("origin")
	for _, c := range []struct {
		f    PasskeyEnrollBeginFacts
		want error
	}{
		{PasskeyEnrollBeginFacts{Unavailable: unavailable}, ErrUserNotFound},
		{PasskeyEnrollBeginFacts{Found: true, User: off, TOTPEnabled: true, Unavailable: unavailable}, ErrUserNotFound},
		{PasskeyEnrollBeginFacts{Found: true, User: u, Unavailable: unavailable}, ErrTOTPRequiredForPasskey},
		{PasskeyEnrollBeginFacts{Found: true, User: u, TOTPEnabled: true, Unavailable: unavailable}, ErrPasskeyNotConfigured},
	} {
		_, err := DecidePasskeyEnrollBegin(c.f)
		fromCell(t, err, c.want, "passkey-ceremony", "idle", "BeginEnroll")
	}

	if DecidePasskeyVerify(true, u, 3, true, 1) != nil {
		t.Error("verify")
	}
	if !errors.Is(DecidePasskeyVerify(true, u, 2, true, 1), ErrInvalidPasskeyChallenge) {
		t.Error("a bump since the challenge")
	}
	if !errors.Is(DecidePasskeyVerify(true, u, 3, true, 0), ErrPasskeyNotConfigured) || !errors.Is(DecidePasskeyVerify(false, User{}, 3, true, 1), ErrPasskeyNotConfigured) {
		t.Error("no passkey, no user")
	}

	if DecidePasskeyEnroll(true, u, 7, 3, true) != nil {
		t.Error("enrol")
	}
	if !errors.Is(DecidePasskeyEnroll(true, u, 8, 3, true), ErrInvalidPasskeyChallenge) || !errors.Is(DecidePasskeyEnroll(true, u, 7, 2, true), ErrInvalidPasskeyChallenge) {
		t.Error("another user's or a stale challenge")
	}
	if !errors.Is(DecidePasskeyEnroll(true, u, 7, 3, false), ErrTOTPRequiredForPasskey) || !errors.Is(DecidePasskeyEnroll(false, User{}, 7, 3, true), ErrUserNotFound) {
		t.Error("totp required; no user")
	}

	if DecideMFALogin(true, u, 3, true) != nil {
		t.Error("mfa login")
	}
	if !errors.Is(DecideMFALogin(true, u, 2, true), ErrInvalidMFAToken) || !errors.Is(DecideMFALogin(true, u, 3, false), ErrInvalidMFAToken) || !errors.Is(DecideMFALogin(false, User{}, 3, true), ErrUserNotFound) {
		t.Error("stale token, totp disabled meanwhile, no user")
	}
}
