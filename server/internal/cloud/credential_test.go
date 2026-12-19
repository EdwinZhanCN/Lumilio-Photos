package cloud

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
)

var allCredentialStates = CredentialTable.States()

func refused(err error) bool { return errors.As(err, new(*table.Refusal)) }

// Cell by cell, from the machine file: the state a decision gives for every
// state of a credential. "!" is a refusal, "=" the state is as it was.
func TestDecideCreateAndReconnectPassword(t *testing.T) {
	for _, from := range allCredentialStates {
		for _, auth := range AuthStates {
			for name, f := range map[string]func(from CredentialState, owns bool, auth CredentialState) (CredentialState, error){
				"create": DecideCreate, "reconnect-password": DecideReconnectPassword,
			} {
				to, err := f(from, true, auth)
				refuse := name == "reconnect-password" && (from == CredAbsent || from == CredRemoved)
				switch {
				case refuse:
					if !refused(err) || to != from {
						t.Errorf("%s from %s: %v, %v", name, from, to, err)
					}
				case err != nil || to != auth:
					t.Errorf("%s from %s with %s: %v, %v", name, from, auth, to, err)
				}
			}
		}
		for _, bad := range []CredentialState{CredDisabled, CredError, CredRemoved, CredAbsent} {
			if _, err := DecideCreate(from, true, bad); !errors.Is(err, ErrInvalid) {
				t.Errorf("create from %s with %s: %v", from, bad, err)
			}
		}
	}
}

func TestDecideVerify(t *testing.T) {
	type want struct {
		ok   string // "" refused, else the state of an accepted challenge with auth connected
		fail string // "" refused
	}
	// Rows of cloud-credential.md: verify-ok, verify-fail.
	cells := map[CredentialState]want{
		CredAbsent:           {"", ""},
		CredConnected:        {"connected", "error"},
		CredPendingChallenge: {"connected", "error"},
		CredDisabled:         {"", "error"},
		CredError:            {"connected", "error"},
		CredRemoved:          {"", "removed"},
	}
	for from, w := range cells {
		to, err := DecideVerify(from, true, true, true, CredConnected)
		if (w.ok == "") != (err != nil) || string(to) != orState(w.ok, from) {
			t.Errorf("verify-ok from %s: %v, %v", from, to, err)
		}
		// A challenge that is answered with another challenge is taken from
		// connected and error (recomputed) and refused from pending_challenge,
		// whose cell has the one outcome connected.
		to, err = DecideVerify(from, true, true, true, CredPendingChallenge)
		if from == CredConnected || from == CredError {
			if err != nil || to != CredPendingChallenge {
				t.Errorf("verify-ok pending_challenge from %s: %v, %v", from, to, err)
			}
		} else if !refused(err) || to != from {
			t.Errorf("verify-ok pending_challenge from %s: %v, %v", from, to, err)
		}
		to, err = DecideVerify(from, true, true, false, "")
		if (w.fail == "") != (err != nil) || string(to) != orState(w.fail, from) {
			t.Errorf("verify-fail from %s: %v, %v", from, to, err)
		}
		// No pending entry: the verify-ok cell's refusal, whatever accepted and
		// auth say (amendment 494). Every row but Absent names it and it wraps
		// ErrNoPendingChallenge; Absent's is the not-found refusal. The error
		// row is the case 494 adds.
		for _, accepted := range []bool{true, false} {
			for _, auth := range []CredentialState{CredConnected, CredError, ""} {
				to, err := DecideVerify(from, true, false, accepted, auth)
				if to != from || !refused(err) || errors.Is(err, ErrNoPendingChallenge) == (from == CredAbsent) {
					t.Errorf("verify without entry from %s (accepted=%v, auth=%q): %v, %v", from, accepted, auth, to, err)
				}
			}
		}
	}
	if _, err := DecideVerify(CredConnected, true, true, true, CredError); !errors.Is(err, ErrInvalid) {
		t.Errorf("an accepted challenge cannot give error: %v", err)
	}
}

func orState(s string, from CredentialState) string {
	if s == "" {
		return string(from)
	}
	return s
}

func TestDecideDisconnectRemoveForceAuth(t *testing.T) {
	for _, from := range allCredentialStates {
		to, err := DecideDisconnect(from, true)
		if from == CredAbsent || from == CredRemoved {
			if !refused(err) || to != from {
				t.Errorf("disconnect from %s: %v, %v", from, to, err)
			}
		} else if err != nil || to != CredDisabled {
			t.Errorf("disconnect from %s: %v, %v", from, to, err)
		}
		to, err = DecideRemove(from, true)
		if from == CredAbsent {
			if !refused(err) {
				t.Errorf("remove from absent: %v", err)
			}
		} else if err != nil || to != CredRemoved {
			t.Errorf("remove from %s: %v, %v", from, to, err)
		}
		to, changed, err := DecideForceAuthFailed(from)
		if from == CredAbsent {
			if !refused(err) {
				t.Errorf("forceauth from absent: %v", err)
			}
		} else if from == CredDisabled || from == CredRemoved {
			if err != nil || changed || to != from {
				t.Errorf("forceauth from %s: %v, %v, %v", from, to, changed, err)
			}
		} else if err != nil || to != CredError || changed != (from != CredError) {
			t.Errorf("forceauth from %s: %v, %v, %v", from, to, changed, err)
		}
	}
}

func TestDecideReconnectSessionAndCheck(t *testing.T) {
	for _, from := range allCredentialStates {
		for _, pw := range []bool{false, true} {
			err := CheckReconnect(from, true, pw)
			if gone := from == CredAbsent || from == CredRemoved; gone != (err != nil) {
				t.Errorf("CheckReconnect(%s, %v) = %v", from, pw, err)
			}
		}
		to, err := DecideReconnectSession(from, true)
		if from == CredAbsent || from == CredRemoved {
			if !refused(err) {
				t.Errorf("reconnect session from %s: %v", from, err)
			}
		} else if err != nil || to != CredConnected {
			t.Errorf("reconnect session from %s: %v, %v", from, to, err)
		}
	}
}

// Invariant (questions.md E72): no transition leaves removed except create.
func TestRemovedIsLeftOnlyByCreate(t *testing.T) {
	for _, ev := range CredentialTable.Events() {
		outs, _ := CredentialTable.Step(CredRemoved, ev)
		for _, o := range outs {
			if o.Kind == table.To && o.State != CredRemoved && ev != CredOnCreate {
				t.Errorf("removed x %s leads to %s", ev, o.State)
			}
		}
	}
}

// Invariant: the states a status column may hold are exactly the table's,
// less Absent, and Visible is every state but removed.
func TestStatusOf(t *testing.T) {
	for _, s := range allCredentialStates {
		got, ok := StatusOf(string(s))
		if ok != (s != CredAbsent) || (ok && got != s) {
			t.Errorf("StatusOf(%q) = %v, %v", s, got, ok)
		}
		if s.Visible() != (s != CredRemoved && s != CredAbsent) {
			t.Errorf("%s visible = %v", s, s.Visible())
		}
	}
	if _, ok := StatusOf("nope"); ok {
		t.Error("an unknown status is read")
	}
}

// credentialRequests are the decisions of the seven request columns, each
// given facts under which the caller's own row would take the event or be
// refused for another reason (no pending entry, removed).
var credentialRequests = map[CredentialEvent][]func(from CredentialState, owns bool) (CredentialState, error){
	CredOnCreate: {
		func(from CredentialState, owns bool) (CredentialState, error) { return from, CheckCreate(from, owns) },
		func(from CredentialState, owns bool) (CredentialState, error) {
			return DecideCreate(from, owns, CredPendingChallenge)
		},
	},
	CredOnVerifyOk: {
		func(from CredentialState, owns bool) (CredentialState, error) {
			return DecideVerify(from, owns, true, true, CredConnected)
		},
		// Without a pending entry the owner refusal still comes first
		// (sync_service.go:310-320).
		func(from CredentialState, owns bool) (CredentialState, error) {
			return DecideVerify(from, owns, false, true, CredConnected)
		},
	},
	CredOnVerifyFail: {
		func(from CredentialState, owns bool) (CredentialState, error) {
			return DecideVerify(from, owns, true, false, "")
		},
	},
	CredOnDisconnect: {DecideDisconnect},
	CredOnRemove:     {DecideRemove},
	CredOnReconnectNoPassword: {
		DecideReconnectSession,
		func(from CredentialState, owns bool) (CredentialState, error) {
			return from, CheckReconnect(from, owns, false)
		},
	},
	CredOnReconnectPassword: {
		func(from CredentialState, owns bool) (CredentialState, error) {
			return DecideReconnectPassword(from, owns, CredConnected)
		},
		func(from CredentialState, owns bool) (CredentialState, error) {
			return from, CheckReconnect(from, owns, true)
		},
	},
}

// Cell by cell (amendment 525): every existing row of the seven request
// columns refuses a caller who does not own it, first, with the cell's
// refusal wrapped in ErrAccessDenied, before any other refusal of the cell;
// Absent has no owner and answers as it does for the owner.
func TestOwnerRefusalIsFirstInEveryRequestCell(t *testing.T) {
	if len(credentialRequests) != 7 {
		t.Fatalf("%d request columns, want 7", len(credentialRequests))
	}
	for ev, decides := range credentialRequests {
		for _, from := range allCredentialStates {
			for i, decide := range decides {
				to, err := decide(from, false)
				ownTo, ownErr := decide(from, true)
				if from == CredAbsent {
					if to != ownTo || (err == nil) != (ownErr == nil) || errors.Is(err, ErrAccessDenied) {
						t.Errorf("%s x %s (%d) for another user: %v, %v; for the owner: %v, %v", from, ev, i, to, err, ownTo, ownErr)
					}
					continue
				}
				if to != from || !errors.Is(err, ErrAccessDenied) || !refused(err) || errors.Is(err, ErrNoPendingChallenge) {
					t.Errorf("%s x %s (%d) for another user: %v, %v", from, ev, i, to, err)
				}
				if errors.Is(ownErr, ErrAccessDenied) {
					t.Errorf("%s x %s (%d) refuses the owner: %v", from, ev, i, ownErr)
				}
			}
		}
	}
}

// The owner refusal is the cell's: a column whose cells do not name it (the
// import's own call, restart, timeout) is not refused for the owner by it, and
// asking for it there is a programming error, never a 403.
func TestOwnerRefusalOnlyWhereTheCellNamesIt(t *testing.T) {
	for _, ev := range []CredentialEvent{CredOnImportForceauthFail, CredOnRestart, CredOnTimeout} {
		for _, from := range []CredentialState{CredConnected, CredError} {
			err := ownerRefusal(CredentialTable, CredAbsent, from, ev, false, credOwnerRefusal)
			if !errors.Is(err, ErrTarget) || errors.Is(err, ErrAccessDenied) {
				t.Errorf("%s x %s: %v", from, ev, err)
			}
		}
	}
}
