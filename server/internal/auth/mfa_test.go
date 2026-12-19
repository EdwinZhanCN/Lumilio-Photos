package auth

import (
	"errors"
	"slices"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

func TestAssessMFAStates(t *testing.T) {
	gen := time.Unix(100, 0)
	cases := []struct {
		name    string
		f       MFAFacts
		want    FacState
		methods []string
		err     error
	}{
		{"none", MFAFacts{}, FacNone, []string{}, nil},
		{"totp", MFAFacts{TOTPEnabled: true, RecoveryCodesRemaining: 10, RecoveryCodesGeneratedAt: gen}, FacTotp, []string{"totp", "recovery_code"}, nil},
		{"totp, codes used up", MFAFacts{TOTPEnabled: true}, FacTotp, []string{"totp"}, nil},
		{"totp and passkeys", MFAFacts{TOTPEnabled: true, PasskeyCount: 2, RecoveryCodesRemaining: 3}, FacTotpPasskeys, []string{"passkey", "totp", "recovery_code"}, nil},
		{"passkey without totp", MFAFacts{PasskeyCount: 1}, "", nil, ErrInvalidMFAState},
		{"codes without totp", MFAFacts{RecoveryCodesRemaining: 1}, "", nil, ErrInvalidMFAState},
	}
	for _, c := range cases {
		got, st, err := AssessMFA(c.f)
		if !errors.Is(err, c.err) || got != c.want {
			t.Errorf("%s: %q, %v", c.name, got, err)
			continue
		}
		if err == nil && !slices.Equal(st.AvailableMethods, c.methods) {
			t.Errorf("%s: methods %v, want %v", c.name, st.AvailableMethods, c.methods)
		}
	}
}

// A passkey never exists without TOTP: whatever the rows say, AssessMFA either
// refuses them or answers a state in which TOTP is on whenever a passkey or a
// recovery code is.
func TestAssessMFAInvariant(t *testing.T) {
	prop := func(totp bool, passkeys, codes uint8) bool {
		f := MFAFacts{TOTPEnabled: totp, PasskeyCount: int(passkeys % 4), RecoveryCodesRemaining: int(codes % 12)}
		state, st, err := AssessMFA(f)
		if err != nil {
			return !totp && (f.PasskeyCount > 0 || f.RecoveryCodesRemaining > 0)
		}
		if state == FacNone {
			return !st.TOTPEnabled && f.PasskeyCount == 0 && len(st.AvailableMethods) == 0
		}
		return st.TOTPEnabled && (state == FacTotpPasskeys) == (f.PasskeyCount > 0)
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

// The guards of user-mfa-factors, cell by cell, in every state.
func TestFactorGuards(t *testing.T) {
	states := []FacState{FacNone, FacTotp, FacTotpPasskeys}
	for _, s := range states {
		has := s != FacNone
		if err := DecideDisableTOTP(s); (err == nil) != has || (err != nil && !errors.Is(err, ErrMFANotEnabled)) {
			t.Errorf("DecideDisableTOTP(%s) = %v", s, err)
		}
		if err := DecideRegenerateRecovery(s); (err == nil) != has || (err != nil && !errors.Is(err, ErrMFANotEnabled)) {
			t.Errorf("DecideRegenerateRecovery(%s) = %v", s, err)
		}
		to, err := DecideAddPasskey(s)
		switch {
		case s == FacNone && !errors.Is(err, ErrTOTPRequiredForPasskey):
			t.Errorf("add passkey without TOTP = %v", err)
		case s != FacNone && (err != nil || to != FacTotpPasskeys):
			t.Errorf("add passkey from %s = %s, %v", s, to, err)
		}
	}
	del := []struct {
		from  FacState
		count int
		owned bool
		to    FacState
		err   error
	}{
		{FacNone, 0, true, "", ErrPasskeyNotConfigured},
		{FacNone, 0, false, "", ErrPasskeyNotConfigured},
		{FacTotp, 0, true, "", ErrPasskeyNotConfigured},
		{FacTotp, 0, false, "", ErrPasskeyNotConfigured},
		{FacTotpPasskeys, 2, true, FacTotpPasskeys, nil},
		{FacTotpPasskeys, 1, true, FacTotp, nil},
		// The id names no passkey of the user: the refusal of the cell
		// (amendment 486), whichever of the two events the count picks. A
		// refusal answers no state: nothing is written.
		{FacTotpPasskeys, 2, false, "", ErrPasskeyCredentialNotFound},
		{FacTotpPasskeys, 1, false, "", ErrPasskeyCredentialNotFound},
	}
	for _, c := range del {
		pre := DecidePasskeyDeletable(c.from, c.count)
		if wantPre := errors.Is(c.err, ErrPasskeyNotConfigured); (pre != nil) != wantPre || (wantPre && !errors.Is(pre, ErrPasskeyNotConfigured)) {
			t.Errorf("DecidePasskeyDeletable(%s, %d) = %v", c.from, c.count, pre)
		}
		to, err := DecideDeletePasskey(c.from, c.count, c.owned)
		if to != c.to || !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
			t.Errorf("DecideDeletePasskey(%s, %d, %v) = %s, %v", c.from, c.count, c.owned, to, err)
		}
		if err != nil {
			// Every refusal the guard answers is a refusal of the cell it steps.
			if _, refusal := FacTable.Step(c.from, deleteEvent(c.count)); refusal == nil {
				t.Errorf("(%s, %s) refused but the cell does not refuse", c.from, deleteEvent(c.count))
			}
		} else if !allows(FacTable, c.from, deleteEvent(c.count), to) {
			t.Errorf("(%s, %s) -> %s is not a cell", c.from, deleteEvent(c.count), to)
		}
	}
}

// Every state x {TotpCodeAccepted, TotpCodeReplayed, TotpCodeWrong}: the
// answer and the cell it comes from. A code that matches no step is
// TotpCodeWrong whatever the steps say (amendment 511).
func TestDecideTOTPUse(t *testing.T) {
	cases := []struct {
		from       FacState
		matched    bool
		last, step int64
		event      FacEvent
		err        error
	}{
		{FacNone, true, -1, 5, FacTotpCodeAccepted, ErrMFANotEnabled},
		{FacNone, true, 5, 5, FacTotpCodeReplayed, ErrMFANotEnabled},
		{FacNone, false, -1, 5, FacTotpCodeWrong, ErrMFANotEnabled},
		{FacTotp, true, -1, 5, FacTotpCodeAccepted, nil},
		{FacTotp, true, 5, 5, FacTotpCodeReplayed, ErrInvalidMFACode},
		{FacTotp, true, 6, 5, FacTotpCodeReplayed, ErrInvalidMFACode},
		{FacTotp, false, -1, 5, FacTotpCodeWrong, ErrInvalidMFACode},
		{FacTotp, false, 5, 5, FacTotpCodeWrong, ErrInvalidMFACode},
		{FacTotpPasskeys, true, 4, 5, FacTotpCodeAccepted, nil},
		{FacTotpPasskeys, true, 5, 5, FacTotpCodeReplayed, ErrInvalidMFACode},
		{FacTotpPasskeys, false, 4, 5, FacTotpCodeWrong, ErrInvalidMFACode},
	}
	for _, c := range cases {
		err := DecideTOTPUse(c.from, c.matched, c.last, c.step)
		if c.err == nil {
			if err != nil || !allows(FacTable, c.from, c.event, c.from) {
				t.Errorf("DecideTOTPUse(%s, %v, %d, %d) = %v", c.from, c.matched, c.last, c.step, err)
			}
			continue
		}
		var ref *table.Refusal
		if !errors.Is(err, c.err) || !errors.As(err, &ref) || ref.Machine != "user-mfa-factors" || ref.State != string(c.from) || ref.Event != string(c.event) {
			t.Errorf("DecideTOTPUse(%s, %v, %d, %d) = %v, want %v from (%s, %s)", c.from, c.matched, c.last, c.step, err, c.err, c.from, c.event)
		}
	}
}

func TestChooseMFAMethod(t *testing.T) {
	offered := []string{"passkey", "totp"}
	if m, err := ChooseMFAMethod(offered, " TOTP "); m != "totp" || err != nil {
		t.Errorf("got %q, %v", m, err)
	}
	for _, in := range []string{"recovery_code", "bogus", "", "passkey"} {
		if _, err := ChooseMFAMethod(offered, in); !errors.Is(err, ErrInvalidMFACode) {
			t.Errorf("ChooseMFAMethod(%q) = %v", in, err)
		}
	}
}

func TestLoginOptions(t *testing.T) {
	cases := []struct {
		found, active bool
		n             int
		want          LoginOptions
	}{
		{false, false, 0, LoginOptions{Password: true}},
		{false, false, 3, LoginOptions{Password: true}},
		{true, false, 3, LoginOptions{Password: true}},
		{true, true, 0, LoginOptions{Password: true}},
		{true, true, 2, LoginOptions{Password: true, Passkey: true}},
	}
	for _, c := range cases {
		if got := DecideLoginOptions(c.found, c.active, c.n); got != c.want {
			t.Errorf("DecideLoginOptions(%v,%v,%d) = %+v", c.found, c.active, c.n, got)
		}
	}
}
