package cloud

import "fmt"

// Decisions of the machine cloud-credential (cloud-credential.md). Each one
// is a pure function of the row's state and the facts the caller read; the
// store applies the outcome in the transaction that read the row.

// AuthStates are the two states a provider's authentication result may put a
// credential in (`authResult.Status`, sync_service.go:325-344): the states
// `(recomputed)` and the two-outcome cells of create, verify-ok and
// reconnect-password stand for.
var AuthStates = []CredentialState{CredConnected, CredPendingChallenge}

// IsAuthState reports whether s is one of AuthStates.
func IsAuthState(s CredentialState) bool { return s == CredConnected || s == CredPendingChallenge }

// StatusOf reads a stored `status` as a state. A row never holds Absent.
func StatusOf(s string) (CredentialState, bool) {
	st := CredentialState(s)
	switch st {
	case CredConnected, CredPendingChallenge, CredDisabled, CredError, CredRemoved:
		return st, true
	case CredAbsent:
	}
	return "", false
}

// Visible reports whether the credential is listed: every state but removed
// (cloud_credentials.sql: `status <> 'removed'`).
func (s CredentialState) Visible() bool { return s != CredRemoved && s != CredAbsent }

// The decisions of the request columns (create, verify-ok, verify-fail,
// disconnect, remove, reconnect-no-password, reconnect-password) take owns:
// that the caller is an administrator or the row's owner (the caller's scope
// sees the row's owner). Every existing row's cell in those columns refuses
// first a caller who does not own it (amendment 525); on Absent owns is not
// read.

// CheckCreate is the refusal of event create on the row the request's
// identity names, before the provider authenticates (sync_service.go:263-270):
// the owner refusal of that row's cell, nil for Absent or a caller who owns
// the row. DecideCreate steps the same cell again in the write
// (sync_service.go:977-983).
func CheckCreate(from CredentialState, owns bool) error {
	return ownerRefusal(CredentialTable, CredAbsent, from, CredOnCreate, owns, credOwnerRefusal)
}

// DecideCreate is event create on a credential in from (CredAbsent for an
// insert, the row's state for the update of an existing identity), with auth
// the status the provider returned.
func DecideCreate(from CredentialState, owns bool, auth CredentialState) (CredentialState, error) {
	if err := CheckCreate(from, owns); err != nil {
		return from, err
	}
	if !IsAuthState(auth) {
		return from, ErrInvalid
	}
	to, _, err := takeOwned(CredentialTable, from, CredOnCreate, auth)
	return to, err
}

// DecideReconnectPassword is event reconnect-password: a full authentication
// of an existing credential. A caller who does not own the row is refused
// first; removed and Absent refuse it (questions.md E72).
func DecideReconnectPassword(from CredentialState, owns bool, auth CredentialState) (CredentialState, error) {
	if err := ownerRefusal(CredentialTable, CredAbsent, from, CredOnReconnectPassword, owns, credOwnerRefusal); err != nil {
		return from, err
	}
	if !IsAuthState(auth) {
		return from, ErrInvalid
	}
	to, _, err := takeOwned(CredentialTable, from, CredOnReconnectPassword, auth)
	return to, err
}

// CheckReconnect is the refusal of event reconnect-* before any provider call:
// a caller who does not own the row first (sync_service.go:365-368), then
// Absent and removed, whatever the provider would say.
func CheckReconnect(from CredentialState, owns, withPassword bool) error {
	ev := CredOnReconnectNoPassword
	if withPassword {
		ev = CredOnReconnectPassword
	}
	if err := ownerRefusal(CredentialTable, CredAbsent, from, ev, owns, credOwnerRefusal); err != nil {
		return err
	}
	return refusalOnly(CredentialTable, from, ev)
}

// DecideReconnectSession is event reconnect-no-password when the stored
// session is valid: connected (sync_service.go:399-401). With an invalid
// session nothing is written and the answer is `password_required`; the
// caller then raises no event.
func DecideReconnectSession(from CredentialState, owns bool) (CredentialState, error) {
	if err := ownerRefusal(CredentialTable, CredAbsent, from, CredOnReconnectNoPassword, owns, credOwnerRefusal); err != nil {
		return from, err
	}
	to, _, err := takeOwned(CredentialTable, from, CredOnReconnectNoPassword, CredConnected)
	return to, err
}

// DecideVerify is event verify-ok (accepted) or verify-fail (not) on a
// credential in from. A caller who does not own the row is refused first,
// before the pending entry is looked at (sync_service.go:310-313; amendment
// 525); the refusal is the same in both columns. pending says the process
// holds a pending authentication entry for it; without one the answer is the
// verify-ok cell's refusal, wrapped in ErrNoPendingChallenge, whatever the
// state (sync_service.go:315-320; amendment 494), and accepted and auth are
// not read. On Absent it is the cell's not-found refusal alone. auth is the
// status of an accepted challenge. A refused challenge puts the credential in
// error, except a removed one, which the cell leaves as it is.
func DecideVerify(from CredentialState, owns, pending, accepted bool, auth CredentialState) (CredentialState, error) {
	if err := ownerRefusal(CredentialTable, CredAbsent, from, CredOnVerifyOk, owns, credOwnerRefusal); err != nil {
		return from, err
	}
	if !pending {
		// No entry: the verify-ok cell's refusal, before any provider call
		// (sync_service.go:315-320; DESIGN 5.3, amendment 494).
		_, refusal := CredentialTable.Step(from, CredOnVerifyOk)
		switch {
		case refusal == nil:
			return from, fmt.Errorf("%w: %s x %s has no refusal", ErrTarget, from, CredOnVerifyOk)
		case from == CredAbsent:
			return from, refusal // the not-found row; the read answers it first
		}
		return from, fmt.Errorf("%w: %w", ErrNoPendingChallenge, refusal)
	}
	if !accepted {
		to, _, err := takeOwned(CredentialTable, from, CredOnVerifyFail, CredError)
		return to, err
	}
	if !IsAuthState(auth) {
		return from, ErrInvalid
	}
	to, _, err := takeOwned(CredentialTable, from, CredOnVerifyOk, auth, AuthStates...)
	return to, err
}

// DecideDisconnect is event disconnect: disabled. A caller who does not own
// the row is refused first; a removed credential refuses it (questions.md
// E72).
func DecideDisconnect(from CredentialState, owns bool) (CredentialState, error) {
	if err := ownerRefusal(CredentialTable, CredAbsent, from, CredOnDisconnect, owns, credOwnerRefusal); err != nil {
		return from, err
	}
	to, _, err := takeOwned(CredentialTable, from, CredOnDisconnect, CredDisabled)
	return to, err
}

// DecideRemove is event remove: removed; a second remove is idempotent. A
// caller who does not own the row is refused first.
func DecideRemove(from CredentialState, owns bool) (CredentialState, error) {
	if err := ownerRefusal(CredentialTable, CredAbsent, from, CredOnRemove, owns, credOwnerRefusal); err != nil {
		return from, err
	}
	to, _, err := takeOwned(CredentialTable, from, CredOnRemove, CredRemoved)
	return to, err
}

// DecideForceAuthFailed is event import-forceauth-fail: error, except for a
// disabled or removed credential, which the cell leaves as it is. changed is
// whether a write follows.
func DecideForceAuthFailed(from CredentialState) (to CredentialState, changed bool, err error) {
	return take(CredentialTable, from, CredOnImportForceauthFail, CredError)
}
