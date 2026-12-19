package auth

import (
	"errors"
	"time"
)

// SecurityPurpose is what a security proof may be spent on.
type SecurityPurpose string

const (
	PurposeTOTPSetup          SecurityPurpose = "totp_setup"
	PurposeTOTPDisable        SecurityPurpose = "totp_disable"
	PurposeRecoveryRegenerate SecurityPurpose = "recovery_regenerate"
	PurposePasskeyMutation    SecurityPurpose = "passkey_mutation"
)

// Valid reports one of the four purposes the schema allows.
func (p SecurityPurpose) Valid() bool {
	switch p {
	case PurposeTOTPSetup, PurposeTOTPDisable, PurposeRecoveryRegenerate, PurposePasskeyMutation:
		return true
	}
	return false
}

// SecurityRow is a row of auth_security_verifications.
type SecurityRow struct {
	UserID      UserID
	AuthVersion int64
	Purpose     SecurityPurpose
	ExpiresAt   time.Time
	Consumed    bool
}

// SecurityStateOf is the state of security-verification of a row for a user
// whose auth_version is now `userVersion`: consumed wins; a proof past its
// life or of an older auth_version is expired (derived, never written).
func SecurityStateOf(r SecurityRow, userVersion int64, now time.Time) SecState {
	switch {
	case r.Consumed:
		return SecConsumed
	case !now.Before(r.ExpiresAt) || r.AuthVersion != userVersion:
		return SecExpired
	default:
		return SecIssued
	}
}

// ProofStateOrNone is the state of the proof a presented token names for a
// user whose auth_version is now `userVersion`: `(none)` when no row has the
// token (amendment 507).
func ProofStateOrNone(found bool, r SecurityRow, userVersion int64, now time.Time) SecState {
	if !found {
		return SecNone
	}
	return SecurityStateOf(r, userVersion, now)
}

// DecideConsumeProof is the lookup-and-consume of a proof for a mutation of
// `purpose`: the cell of the presented row's state, `(none)` when no row of
// that user has the token, for ConsumeMatching or, when the row's purpose is
// another, ConsumeWrongPurpose. A refusal is ErrInvalidSecurityProof joined
// with the cell's refusal and changes nothing; the answer is the state the
// row is left in, `consumed`. A purpose that is none of the four is refused
// before the lookup, from the request alone, with the miss's own sentinel
// (amendment 509: no outcome).
func DecideConsumeProof(found bool, row SecurityRow, userVersion int64, purpose SecurityPurpose, now time.Time) (SecState, error) {
	if !purpose.Valid() {
		return "", ErrInvalidSecurityProof
	}
	from := ProofStateOrNone(found, row, userVersion, now)
	event := SecConsumeMatching
	if found && row.Purpose != purpose {
		event = SecConsumeWrongPurpose
	}
	if outcomes, refusal := SecTable.Step(from, event); refusal != nil && len(outcomes) == 0 {
		return "", refuse(SecTable, from, event, ErrInvalidSecurityProof)
	}
	return next(SecTable, from, event)
}

// IssueProofFacts are what the issue of a security proof reads, in the old
// code's order: the user, the comparison of the presented password with the
// stored hash, the purpose, then in the transaction the factor state and the
// method presented.
type IssueProofFacts struct {
	UserFound bool
	User      User
	// PasswordOK: the stored hash is the one the caller compared the current
	// password with, and the comparison matched.
	PasswordOK bool
	Purpose    SecurityPurpose
	// Factors is the factor state, read in the transaction; FactorsErr the
	// error of reading it (an inconsistent factor set), answered when the
	// decision reaches it, as the old code did after the purpose.
	Factors    FacState
	FactorsErr error
	// Method is the method presented, normalized (NormalizeMFAMethod).
	Method string
}

// DecideIssueProof is `(none)` x Issue of security-verification: the state
// the new proof is inserted in, or the cell's refusals in its order (amendment
// 509): ErrUserNotFound for a user who is not active, ErrInvalidCurrentSecret
// for a password that does not match, ErrInvalidSecurityProof for a purpose
// that is none of the four, and ErrInvalidSecurityProof while TOTP is on for a
// method that is neither totp nor recovery_code. The factor's own refusal is
// its machine's cell, taken by the caller after this decision and before the
// insert.
func DecideIssueProof(f IssueProofFacts) (SecState, error) {
	switch {
	case !f.UserFound || !f.User.IsActive:
		return create(SecTable, SecNone, SecIssue, ErrUserNotFound)
	case !f.PasswordOK:
		return create(SecTable, SecNone, SecIssue, ErrInvalidCurrentSecret)
	case !f.Purpose.Valid():
		return create(SecTable, SecNone, SecIssue, ErrInvalidSecurityProof)
	case f.FactorsErr != nil:
		return "", f.FactorsErr
	case f.Factors != FacNone && f.Method != MethodTOTP && f.Method != MethodRecoveryCode:
		return create(SecTable, SecNone, SecIssue, ErrInvalidSecurityProof)
	}
	return create(SecTable, SecNone, SecIssue, nil)
}

// ProofConsumed is the consumed_at column of a security-verification state an
// insert may write: an issued proof has none. Only `issued` is ever inserted;
// expired is derived.
func ProofConsumed(s SecState) (consumed bool, err error) {
	switch s {
	case SecIssued:
		return false, nil
	case SecConsumed:
		return true, nil
	case SecNone, SecExpired:
		// `(none)` is no row and `expired` is derived, never stored
		// (security-verification.md, States): no insert writes either.
		return false, errors.New("auth: security-verification state " + string(s) + " is not written by an insert")
	}
	return false, errors.New("auth: security-verification state " + string(s) + " is not written by an insert")
}

// EnrollmentRow is a row of pending_totp_enrollments.
type EnrollmentRow struct {
	UserID      UserID
	AuthVersion int64
	ExpiresAt   time.Time
	Consumed    bool
}

// EnrollmentStateOf is the state of pending-totp-enrollment of a row that
// exists, for a user whose auth_version is now `userVersion`.
func EnrollmentStateOf(r EnrollmentRow, userVersion int64, now time.Time) EnrollState {
	switch {
	case r.Consumed:
		return EnrollConsumed
	case !now.Before(r.ExpiresAt) || r.AuthVersion != userVersion:
		return EnrollExpired
	default:
		return EnrollPending
	}
}

// EnrollmentStateOrDeleted is the state of the setup a presented token
// names for this user: `deleted` when no row has the id, or the row is
// another user's (amendment 443: a token that names no row is `deleted`).
func EnrollmentStateOrDeleted(found bool, row EnrollmentRow, userID UserID, userVersion int64, now time.Time) EnrollState {
	if !found || row.UserID != userID {
		return EnrollDeleted
	}
	return EnrollmentStateOf(row, userVersion, now)
}

// DecideEnableTOTP is the guard of `totp/enable` before the code is checked:
// a missing, consumed or expired setup (and every setup another user's or an
// older auth_version's) is ErrExpiredMFAToken joined with the cell's refusal
// (`deleted`, `consumed`, `expired` x EnableOk/EnableBadCode). codeOK is the
// check of the code against the stored secret; a bad code leaves the setup
// pending (`pending` x EnableBadCode, answered ErrInvalidMFACode). The state
// is the one the row is left in.
func DecideEnableTOTP(found bool, row EnrollmentRow, userID UserID, userVersion int64, now time.Time, codeOK bool) (EnrollState, error) {
	from := EnrollmentStateOrDeleted(found, row, userID, userVersion, now)
	event := EnrollEnableOk
	if !codeOK {
		event = EnrollEnableBadCode
	}
	if outcomes, refusal := EnrollTable.Step(from, event); refusal != nil && len(outcomes) == 0 {
		return "", refuse(EnrollTable, from, event, ErrExpiredMFAToken)
	}
	to, err := next(EnrollTable, from, event)
	if err != nil {
		return "", err
	}
	if !codeOK {
		return to, ErrInvalidMFACode
	}
	return to, nil
}

// DecideBeginTOTP is `(none)` x BeginSetupAgain of pending-totp-enrollment:
// the state the new setup row is inserted in, or ErrUserNotFound for a user
// who is not active, decided before the proof is consumed (amendment 509).
// The user's existing rows are each their own step (DecideDropEnrollment),
// taken before the insert in the same transaction (amendment 507).
func DecideBeginTOTP(userActive bool) (EnrollState, error) {
	if !userActive {
		return create(EnrollTable, EnrollNone, EnrollBeginSetupAgain, ErrUserNotFound)
	}
	return create(EnrollTable, EnrollNone, EnrollBeginSetupAgain, nil)
}

// DecideDropEnrollment is the step of one existing setup row of the user
// when the user begins setup again: every row is `-> deleted`.
func DecideDropEnrollment(from EnrollState) (EnrollState, error) {
	return next(EnrollTable, from, EnrollBeginSetupAgain)
}

// EnrollmentConsumed is the consumed_at column of a pending-totp-enrollment
// state an insert may write: only `pending` is ever inserted.
func EnrollmentConsumed(s EnrollState) (consumed bool, err error) {
	if s == EnrollPending {
		return false, nil
	}
	return false, errors.New("auth: pending-totp-enrollment state " + string(s) + " is not written by an insert")
}

// RecoveryStateOf is the state of a stored recovery code.
func RecoveryStateOf(used bool) RecState {
	if used {
		return RecUsed
	}
	return RecUnused
}

// DecideConsumeRecoveryCode is the cell of `Consume` for a code the user
// presents: only a stored, unused code counts; a code no row has is
// `deleted` (amendment 443). A refusal is ErrInvalidMFACode joined with the
// cell's; the answer is the state the row is left in.
func DecideConsumeRecoveryCode(found, used bool) (RecState, error) {
	from := RecDeleted
	if found {
		from = RecoveryStateOf(used)
	}
	if outcomes, refusal := RecTable.Step(from, RecConsume); refusal != nil && len(outcomes) == 0 {
		return "", refuse(RecTable, from, RecConsume, ErrInvalidMFACode)
	}
	return next(RecTable, from, RecConsume)
}

// DecideReplaceSet is ReplaceSet of recovery-code: each stored code of the
// user is its own step (`-> deleted`, DecideDropRecoveryCode), then each new
// code is `(none)` x ReplaceSet, whose state this answers (amendment 507).
func DecideReplaceSet() (RecState, error) { return create(RecTable, RecNone, RecReplaceSet, nil) }

// DecideDropRecoveryCode is the step of one stored code of the user when the
// set is replaced.
func DecideDropRecoveryCode(from RecState) (RecState, error) {
	return next(RecTable, from, RecReplaceSet)
}

// RecoveryUsed is the used_at column of a recovery-code state an insert may
// write: only `unused` is ever inserted.
func RecoveryUsed(s RecState) (used bool, err error) {
	if s == RecUnused {
		return false, nil
	}
	return false, errors.New("auth: recovery-code state " + string(s) + " is not written by an insert")
}

// ChallengeCurrent: every challenge token (MFA, password change, passkey)
// claims the user's auth_version at issue, and is honoured only while it is
// still the user's.
func ChallengeCurrent(claimVersion, userVersion int64) bool { return claimVersion == userVersion }

// PasskeyBeginFacts are what beginning a passkey login reads.
type PasskeyBeginFacts struct {
	Found        bool
	User         User
	TOTPEnabled  bool
	PasskeyCount int
	// Unavailable is the refusal the caller met before the lookup that this
	// cell names too (passkeys off, an origin that cannot hold a passkey, the
	// library's refusal), nil when none (amendment 508).
	Unavailable error
}

// DecidePasskeyBegin is BeginLogin of passkey-ceremony: a new token's
// ceremony is stepped from idle, and the state is `login_challenge`, or the
// cell's refusal ErrPasskeyNotConfigured (amendment 508) when passkeys are
// unavailable or the user is unknown, inactive, without TOTP or without a
// passkey (getUserForPasskey). Every row of the column gives the same cell.
func DecidePasskeyBegin(f PasskeyBeginFacts) (PkState, error) {
	if f.Unavailable != nil || !f.Found || !f.User.IsActive || !f.TOTPEnabled || f.PasskeyCount == 0 {
		return "", refuse(PkTable, PkIdle, PkBeginLogin, ErrPasskeyNotConfigured)
	}
	return next(PkTable, PkIdle, PkBeginLogin)
}

// PasskeyEnrollBeginFacts are what beginning a passkey enrolment reads.
type PasskeyEnrollBeginFacts struct {
	Found       bool
	User        User
	TOTPEnabled bool
	// Unavailable: passkeys are off or the origin cannot hold one, decided
	// by the caller; nil when neither.
	Unavailable error
}

// DecidePasskeyEnrollBegin is BeginEnroll of passkey-ceremony, its refusals
// in the cell's order (amendment 508): ErrUserNotFound for a user who is not
// active, ErrTOTPRequiredForPasskey without TOTP, ErrPasskeyNotConfigured
// when passkeys are unavailable; otherwise `enroll_challenge`.
func DecidePasskeyEnrollBegin(f PasskeyEnrollBeginFacts) (PkState, error) {
	switch {
	case !f.Found || !f.User.IsActive:
		return "", refuse(PkTable, PkIdle, PkBeginEnroll, ErrUserNotFound)
	case !f.TOTPEnabled:
		return "", refuse(PkTable, PkIdle, PkBeginEnroll, ErrTOTPRequiredForPasskey)
	case f.Unavailable != nil:
		return "", refuse(PkTable, PkIdle, PkBeginEnroll, ErrPasskeyNotConfigured)
	}
	return next(PkTable, PkIdle, PkBeginEnroll)
}

// DecidePasskeyVerify is the guard of a passkey login after its challenge
// was parsed: the user must be active and still on the challenge's
// auth_version, and must have TOTP and a passkey.
func DecidePasskeyVerify(found bool, user User, claimVersion int64, totpEnabled bool, passkeyCount int) error {
	if !found || !user.IsActive {
		return ErrPasskeyNotConfigured
	}
	if !ChallengeCurrent(claimVersion, user.AuthVersion) {
		return ErrInvalidPasskeyChallenge
	}
	if !totpEnabled || passkeyCount == 0 {
		return ErrPasskeyNotConfigured
	}
	return nil
}

// DecidePasskeyEnroll is the guard of a passkey enrolment after its
// challenge was parsed: it is the signed-in user's, the user is active, the
// challenge's auth_version is current, and the user has TOTP.
func DecidePasskeyEnroll(found bool, user User, claimUser UserID, claimVersion int64, totpEnabled bool) error {
	if !found || !user.IsActive {
		return ErrUserNotFound
	}
	if claimUser != user.ID || !ChallengeCurrent(claimVersion, user.AuthVersion) {
		return ErrInvalidPasskeyChallenge
	}
	if !totpEnabled {
		return ErrTOTPRequiredForPasskey
	}
	return nil
}

// DecideMFALogin is the guard of `mfa/verify` once the factor was consumed:
// the user must be active, on the token's auth_version, and still have TOTP;
// any change since the challenge was issued is ErrInvalidMFAToken.
func DecideMFALogin(found bool, user User, claimVersion int64, totpEnabled bool) error {
	if !found || !user.IsActive {
		return ErrUserNotFound
	}
	if !ChallengeCurrent(claimVersion, user.AuthVersion) || !totpEnabled {
		return ErrInvalidMFAToken
	}
	return nil
}
