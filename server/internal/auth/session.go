package auth

import (
	"errors"
	"time"
)

// Assurance is how a session was proved, stored on its refresh token and kept
// by a rotation.
type Assurance string

const (
	AssurancePassword Assurance = "password"
	AssuranceMFA      Assurance = "mfa"
	AssurancePasskey  Assurance = "passkey"
)

// Valid reports one of the three stored values.
func (a Assurance) Valid() bool {
	return a == AssurancePassword || a == AssuranceMFA || a == AssurancePasskey
}

// TokenRow is a row of refresh_tokens as a decision reads it.
type TokenRow struct {
	ID          int64
	UserID      UserID
	SessionID   string
	ExpiresAt   time.Time
	Revoked     bool
	AuthVersion int64
	Assurance   Assurance
}

// TokenStateOf is the state of refresh-token-session of a row at now:
// revoked wins over expired; expired is derived and never written.
func TokenStateOf(r TokenRow, now time.Time) TokState {
	switch {
	case r.Revoked:
		return TokRevoked
	case now.After(r.ExpiresAt):
		return TokExpired
	default:
		return TokActive
	}
}

// DecideIssueToken is event Issue: a new refresh token is a new row, stepped
// from `(none)` (amendment 507); the state it is inserted in is the cell's.
// The insert binds it (TokenColumns) and the store derives the row's state
// again after the write.
func DecideIssueToken() (TokState, error) { return create(TokTable, TokNone, TokIssue, nil) }

// TokenColumns are the stored columns of a refresh-token-session state an
// insert may write: is_revoked. Only `active` is ever inserted; expired is
// derived from expires_at and never written.
func TokenColumns(s TokState) (revoked bool, err error) {
	switch s {
	case TokActive:
		return false, nil
	case TokRevoked:
		return true, nil
	case TokNone, TokExpired:
		// `(none)` is no row and `expired` is derived from expires_at, never
		// written (refresh-token-session.md, States): no insert writes either.
		return false, errors.New("auth: refresh-token-session state " + string(s) + " is not written by an insert")
	}
	return false, errors.New("auth: refresh-token-session state " + string(s) + " is not written by an insert")
}

// TokenStateOrNone is the state of the row a presented token names: `(none)`
// when no row has it (amendment 507).
func TokenStateOrNone(found bool, r TokenRow, now time.Time) TokState {
	if !found {
		return TokNone
	}
	return TokenStateOf(r, now)
}

// RefreshOutcome says what a refresh does to the catalog.
type RefreshOutcome int

const (
	// RefreshUnknown: no row has the presented token, `(none)` x Refresh.
	// Nothing is written.
	RefreshUnknown RefreshOutcome = iota
	// RefreshRotate: the presented row is revoked and a successor of the same
	// session is inserted, `(none)` x Issue, in the one transaction (E191,
	// amendments 131, 507).
	RefreshRotate
	// RefreshRevokeRow: the presented row is revoked and the refresh is
	// refused with Err.
	RefreshRevokeRow
	// RefreshReuse: the presented row was already revoked. Every unrevoked row
	// of the user is revoked and the refresh is refused with Err.
	RefreshReuse
)

// RefreshFacts are what a refresh's transaction reads: the row of the
// presented token (Found), and the row's user.
type RefreshFacts struct {
	Found     bool
	Row       TokenRow
	UserFound bool
	User      User
	Now       time.Time
}

// RefreshPlan is the decision of a refresh.
type RefreshPlan struct {
	Outcome RefreshOutcome
	// Err is the refusal of every outcome but Rotate: ErrTokenNotFound (the
	// `(none)` cell's refusal, joined with it), ErrInvalidToken,
	// ErrExpiredToken, ErrUserNotFound, ErrPasswordChangeRequired.
	Err error
	// From is the state of the presented row.
	From TokState
	// To is the state the presented row is left in: the cell's `-> revoked`,
	// or From when the cell refuses.
	To TokState
}

// DecideRefresh is the guard chain of `Refresh` (service.go:304-377), in its
// order: an unknown token (`(none)` x Refresh, refused); a revoked row (reuse
// detection) before expiry; an expired row; an inactive user; a pending
// password change; a stale auth_version; then the rotation. Every row's cell
// is `-> revoked`, read from Step; the refusal of the answer is the old
// code's, beside the cell's outcome.
func DecideRefresh(f RefreshFacts) (RefreshPlan, error) {
	from := TokenStateOrNone(f.Found, f.Row, f.Now)
	if from == TokNone {
		return RefreshPlan{Outcome: RefreshUnknown, Err: refuse(TokTable, from, TokRefresh, ErrTokenNotFound), From: from, To: from}, nil
	}
	to, err := next(TokTable, from, TokRefresh)
	if err != nil {
		return RefreshPlan{}, err
	}
	plan := RefreshPlan{From: from, To: to}
	switch {
	case from == TokRevoked:
		plan.Outcome, plan.Err = RefreshReuse, ErrInvalidToken
	case from == TokExpired:
		plan.Outcome, plan.Err = RefreshRevokeRow, ErrExpiredToken
	case !f.UserFound || !f.User.IsActive:
		plan.Outcome, plan.Err = RefreshRevokeRow, ErrUserNotFound
	case f.User.PasswordChangeRequired:
		plan.Outcome, plan.Err = RefreshRevokeRow, ErrPasswordChangeRequired
	case f.Row.AuthVersion != f.User.AuthVersion:
		plan.Outcome, plan.Err = RefreshRevokeRow, ErrInvalidToken
	default:
		plan.Outcome = RefreshRotate
	}
	return plan, nil
}

// LogoutPlan is the decision of a logout.
type LogoutPlan struct {
	// RevokeSession: every unrevoked row of the presented row's session is
	// revoked, whatever state the presented row is in (amendment 131).
	RevokeSession bool
	// Err is the refusal of `(none)` x Logout, ErrTokenNotFound joined with
	// the cell's refusal, for a token no row has; the answer is still 200
	// with the cookie cleared.
	Err error
}

// DecideLogout is the cell of `Logout` of the presented row's state:
// `(none)` refuses (ignored by the caller), every row is `-> revoked`.
func DecideLogout(found bool, row TokenRow, now time.Time) (LogoutPlan, error) {
	from := TokenStateOrNone(found, row, now)
	if from == TokNone {
		return LogoutPlan{Err: refuse(TokTable, from, TokLogout, ErrTokenNotFound)}, nil
	}
	to, err := next(TokTable, from, TokLogout)
	if err != nil {
		return LogoutPlan{}, err
	}
	return LogoutPlan{RevokeSession: to == TokRevoked}, nil
}

// DecideReplaced is the cell of `ReplacedByNewSession` (and its alias
// RevokeUninstalledSession): a request that carries a refresh cookie revokes
// that one row, not its session. A token no row has (`(none)`) and a revoked
// row refuse with ErrTokenNotFound, which the caller ignores.
func DecideReplaced(found bool, row TokenRow, now time.Time) (revoke bool, err error) {
	from := TokenStateOrNone(found, row, now)
	if outcomes, refusal := TokTable.Step(from, TokReplacedByNewSession); refusal != nil && len(outcomes) == 0 {
		return false, refuse(TokTable, from, TokReplacedByNewSession, ErrTokenNotFound)
	}
	to, err := next(TokTable, from, TokReplacedByNewSession)
	if err != nil {
		return false, err
	}
	return to == TokRevoked, nil
}
