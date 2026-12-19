package ops_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/table"
)

// refusalOf is the cell refusal an error carries, or a failure.
func refusalOf(t *testing.T, err error, machine, state, event string) {
	t.Helper()
	var ref *table.Refusal
	if !errors.As(err, &ref) {
		t.Fatalf("no cell refusal in %v", err)
	}
	if ref.Machine != machine || ref.State != state || ref.Event != event {
		t.Fatalf("refused by %s %s x %s, want %s %s x %s", ref.Machine, ref.State, ref.Event, machine, state, event)
	}
}

func TestReservationRefusalsComeFromTheCells(t *testing.T) {
	type reserver struct {
		reserve func(id string, exp, now time.Time) error
		release func(id string) error
		commit  func(id string)
		machine string
		pending string
		done    string
		ok      string
	}
	c := ops.NewChallenges(2)
	pk := ops.NewCeremonies(ops.NewChallenges(2))
	for name, r := range map[string]reserver{
		"login-challenge":  {c.Reserve, c.Release, c.Commit, "login-challenge", "mfa_pending", "session_issued", "MFAVerifyOk"},
		"passkey-ceremony": {pk.Reserve, pk.Release, pk.Commit, "passkey-ceremony", "login_challenge", "completed", "VerifyLoginOk"},
	} {
		t.Run(name, func(t *testing.T) {
			exp := epoch.Add(5 * time.Minute)
			if err := r.reserve("a", exp, epoch); err != nil {
				t.Fatal(err)
			}
			// Held by another verification: the pending cell refuses.
			err := r.reserve("a", exp, epoch)
			if !errors.Is(err, ops.ErrChallengeSpent) {
				t.Fatalf("held: %v", err)
			}
			refusalOf(t, err, r.machine, r.pending, r.ok)
			if err := r.release("a"); err != nil {
				t.Fatal(err)
			}
			if err := r.reserve("a", exp, epoch); err != nil {
				t.Fatalf("after a release: %v", err)
			}
			r.commit("a")
			// Spent by a success: the done cell refuses.
			err = r.reserve("a", exp, epoch)
			if !errors.Is(err, ops.ErrChallengeSpent) {
				t.Fatalf("spent: %v", err)
			}
			refusalOf(t, err, r.machine, r.done, r.ok)
			if err := r.reserve("b", exp, epoch); err != nil {
				t.Fatal(err)
			}
			// Full: the pending cell refuses as auth/rate-limited.
			err = r.reserve("c", exp, epoch)
			var lim problem.Refusal
			if !errors.As(err, &lim) || lim.Code != problem.AuthRateLimited {
				t.Fatalf("full: %v", err)
			}
			refusalOf(t, err, r.machine, r.pending, r.ok)
		})
	}
}

// Each begin refusal is the passkey-ceremony cell of idle x its event, and
// BeginEnroll's refusals come in the cell's order: each case below also
// breaks every later check, so the first that holds answers (amendment 508).
func TestPasskeyBeginsAreTheirCells(t *testing.T) {
	pk := ops.NewCeremonies(ops.NewChallenges(2))
	active := auth.User{ID: 1, IsActive: true}
	off := errors.New("passkeys off")
	for name, f := range map[string]auth.PasskeyBeginFacts{
		"no user":     {Unavailable: off},
		"unavailable": {Found: true, User: active, TOTPEnabled: true, PasskeyCount: 1, Unavailable: off},
		"inactive":    {Found: true, User: auth.User{ID: 1}, TOTPEnabled: true, PasskeyCount: 1},
		"no TOTP":     {Found: true, User: active, PasskeyCount: 1},
		"no passkey":  {Found: true, User: active, TOTPEnabled: true},
	} {
		err := pk.BeginLogin(f)
		if !errors.Is(err, auth.ErrPasskeyNotConfigured) {
			t.Fatalf("login, %s: %v", name, err)
		}
		refusalOf(t, err, "passkey-ceremony", "idle", "BeginLogin")
	}
	if err := pk.BeginLogin(auth.PasskeyBeginFacts{Found: true, User: active, TOTPEnabled: true, PasskeyCount: 1}); err != nil {
		t.Fatalf("login: %v", err)
	}
	for _, c := range []struct {
		name string
		f    auth.PasskeyEnrollBeginFacts
		want error
	}{
		{"no user", auth.PasskeyEnrollBeginFacts{Unavailable: off}, auth.ErrUserNotFound},
		{"inactive", auth.PasskeyEnrollBeginFacts{Found: true, User: auth.User{ID: 1}, Unavailable: off}, auth.ErrUserNotFound},
		{"no TOTP", auth.PasskeyEnrollBeginFacts{Found: true, User: active, Unavailable: off}, auth.ErrTOTPRequiredForPasskey},
		{"unavailable", auth.PasskeyEnrollBeginFacts{Found: true, User: active, TOTPEnabled: true, Unavailable: off}, auth.ErrPasskeyNotConfigured},
	} {
		err := pk.BeginEnroll(c.f)
		if !errors.Is(err, c.want) {
			t.Fatalf("enroll, %s: %v, want %v", c.name, err, c.want)
		}
		refusalOf(t, err, "passkey-ceremony", "idle", "BeginEnroll")
	}
	if err := pk.BeginEnroll(auth.PasskeyEnrollBeginFacts{Found: true, User: active, TOTPEnabled: true}); err != nil {
		t.Fatalf("enroll: %v", err)
	}
}
