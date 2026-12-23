package auth

import (
	"errors"
	"strings"

	"lumilio.dev/server/internal/kernel/table"
)

// LoginKind says what a login answers.
type LoginKind int

const (
	// LoginRefused: the answer is `auth/invalid-credentials`, the same for an
	// unknown user, an inactive one and a wrong password.
	LoginRefused LoginKind = iota
	// LoginPasswordChange: a password-change token, no session.
	LoginPasswordChange
	// LoginMFA: an MFA challenge listing Methods, no session.
	LoginMFA
	// LoginFailed: the stored factors contradict each other after a correct
	// password. The answer is an internal error, not a refusal, and no event
	// is raised (legacy: service.go:277-280, signin.go:161-165).
	LoginFailed
	// LoginSession: tokens are issued and last_login is written.
	LoginSession
)

// LoginFacts are what a login reads. PasswordOK is the result of comparing
// the password with the stored hash, which the caller computes outside any
// transaction.
type LoginFacts struct {
	Found      bool
	User       User
	PasswordOK bool
	MFA        MFAFacts
}

// LoginPlan is the decision of a login.
type LoginPlan struct {
	Kind    LoginKind
	Err     error
	Methods []string
	// Event is the event of login-challenge this login raises.
	Event ChalEvent
}

// DecideLogin is service.go:257-300: inconsistent MFA rows after a correct
// password are LoginFailed (a server error, no PasswordBad); an unknown or inactive user is refused
// as an unknown one, a wrong password is refused, a pending password change
// comes before MFA, and TOTP turns the answer into a challenge. An unknown
// user is `(none)` x Login and an inactive one its row's cell, both refused
// through Step (amendment 507).
func DecideLogin(f LoginFacts) LoginPlan {
	from := AcctNone
	if f.Found {
		from = f.User.State()
	}
	if refusesOnly(AcctTable, from, AcctLogin) {
		return LoginPlan{Kind: LoginRefused, Err: refuse(AcctTable, from, AcctLogin, ErrUserNotFound), Event: ChalPasswordBad}
	}
	if !f.PasswordOK {
		return LoginPlan{Kind: LoginRefused, Err: ErrInvalidPassword, Event: ChalPasswordBad}
	}
	if f.User.PasswordChangeRequired {
		return LoginPlan{Kind: LoginPasswordChange, Event: ChalPasswordOkChangeRequired}
	}
	_, status, err := AssessMFA(f.MFA)
	if err != nil {
		return LoginPlan{Kind: LoginFailed, Err: err}
	}
	if status.TOTPEnabled {
		return LoginPlan{Kind: LoginMFA, Methods: status.AvailableMethods, Event: ChalPasswordOkMFA}
	}
	return LoginPlan{Kind: LoginSession, Event: ChalPasswordOkPlain}
}

// DecideRegistrationRole is the role of a new account: the first account is
// the admin, every later one a user.
func DecideRegistrationRole(existingUsers int64) Role {
	if existingUsers == 0 {
		return RoleAdmin
	}
	return RoleUser
}

// DecideRegister is `(none)` x Register of user-account (amendment 507): the
// state the new account is inserted in, or ErrUserAlreadyExists joined with
// the cell's refusal when another row has the username, read in the same
// transaction. The username format and the password policy are decided from
// the request before the transaction and are no outcome.
func DecideRegister(usernameTaken bool) (AcctState, error) {
	if usernameTaken {
		return create(AcctTable, AcctNone, AcctRegister, ErrUserAlreadyExists)
	}
	return create(AcctTable, AcctNone, AcctRegister, nil)
}

// RegistrationOpen says whether a request that proves nothing about its sender
// may register: always for the catalog's first account, the administrator, and
// afterwards only while the administrator's setting opens it.
func RegistrationOpen(existingUsers int64, opened bool) bool { return existingUsers == 0 || opened }

// RefuseClosedRegister is `(none)` x Register while registration is closed:
// ErrRegistrationClosed joined with the cell's refusal, whatever name is asked
// for, so that the answer does not say which names are taken.
func RefuseClosedRegister() error {
	return refuse(AcctTable, AcctNone, AcctRegister, ErrRegistrationClosed)
}

// AccountColumns are the stored columns of a user-account state: is_active
// and password_change_required.
func AccountColumns(s AcctState) (active, passwordChangeRequired bool, err error) {
	switch s {
	case AcctActive:
		return true, false, nil
	case AcctActivePwchange:
		return true, true, nil
	case AcctDisabled:
		return false, false, nil
	case AcctDisabledPwchange:
		return false, true, nil
	case AcctNone:
		// `(none)` is the pseudo-state of no users row (user-account.md,
		// States): it has no columns, and no write binds it.
		return false, false, errors.New("auth: user-account state " + string(s) + " is no row")
	}
	return false, false, errors.New("auth: user-account state " + string(s) + " is no row")
}

// accountState is the state of the row an id or a username names: `(none)`
// when there is none (amendment 507).
func accountState(found bool, u User) AcctState {
	if !found {
		return AcctNone
	}
	return u.State()
}

// refusesOnly reports whether the cell of (from, event) refuses and has no
// other outcome.
func refusesOnly[S, E comparable](t *table.Table[S, E], from S, event E) bool {
	outcomes, refusal := t.Step(from, event)
	return refusal != nil && len(outcomes) == 0
}

// UserEdit is a PATCH of a user by an admin; a nil field is left as it is.
type UserEdit struct {
	Username    *string
	DisplayName *string
	Role        *Role
	IsActive    *bool
	// AvatarRefusal is the refusal of the PATCH's avatar, decided by the caller
	// that owns the avatar row (auth/compose through asset/store); nil when the
	// PATCH sets no avatar, clears it, or sets a valid one (DESIGN 6.3,
	// amendment 456).
	AvatarRefusal error
}

// AdminUpdateFacts are what the admin PATCH of a user reads.
type AdminUpdateFacts struct {
	ActorFound   bool
	Actor        User
	TargetFound  bool
	Target       User
	Edit         UserEdit
	ActiveAdmins int64
	// UsernameTakenBy is the owner of the new username, when another user has it.
	UsernameTaken   bool
	UsernameTakenBy UserID
}

// AdminUpdatePlan is the row an admin PATCH writes.
type AdminUpdatePlan struct {
	Username    string
	DisplayName string
	Role        Role
	IsActive    bool
	// Event is the event of user-account the PATCH writes, AdminDisable or
	// AdminEnable; "" when it sets no is_active (a change of name or role
	// only, which writes no transition of the table).
	Event AcctEvent
	// To is the state of the account after.
	To AcctState
}

// adminUpdateEvent is the event of user-account a PATCH raises (Events of
// migration/design/machines/user-account.md, amendments 508, 509, 510):
// AdminDisableLastActiveAdmin for every PATCH the old last-admin guard
// refuses (lastAdminGuardRefuses), whatever is_active it sets; otherwise
// AdminEnable or AdminDisable when it sets is_active. A PATCH that sets no
// is_active raises no event, except a role change to `user` of an id that
// names no row, which is stepped from `(none)` of
// AdminDisableLastActiveAdmin, whose cell names the actor refusals and the
// target's lookup (amendment 509).
func adminUpdateEvent(f AdminUpdateFacts, from AcctState) AcctEvent {
	switch {
	case lastAdminGuardRefuses(f):
		return AcctAdminDisableLastActiveAdmin
	case f.Edit.IsActive != nil && *f.Edit.IsActive:
		return AcctAdminEnable
	case f.Edit.IsActive != nil:
		return AcctAdminDisable
	case from == AcctNone && f.Edit.Role != nil && *f.Edit.Role != RoleAdmin:
		return AcctAdminDisableLastActiveAdmin
	}
	return ""
}

// lastAdminGuardRefuses is the old last-admin guard (users.go:244-251,
// 263-270; the count is users.sql:25-29): the target is an admin with an
// active row, at most one row is an active admin, and the PATCH leaves the
// target inactive or with a role other than `admin`. is_active and role are
// the values after the PATCH.
func lastAdminGuardRefuses(f AdminUpdateFacts) bool {
	if !f.TargetFound || !IsAdminRole(string(f.Target.Role)) || !f.Target.IsActive || f.ActiveAdmins > 1 {
		return false
	}
	active, role := f.Target.IsActive, NormalizeRole(string(f.Target.Role))
	if f.Edit.IsActive != nil {
		active = *f.Edit.IsActive
	}
	if f.Edit.Role != nil {
		role = *f.Edit.Role
	}
	return !active || role != RoleAdmin
}

// DecideAdminUpdate is users.go:197-271, in the order of the old code: actor
// found, actor an admin, target found, username format, display name format,
// avatar (Edit.AvatarRefusal), username taken, last active admin, then the
// is_active transition (legacy: server/internal/auth/users.go:197-271,
// amendments 456, 508, 509, 510).
//
// The target's state is its row's, or `(none)` when the id names no row.
// Every refusal is the cell's of the event the PATCH raises
// (adminUpdateEvent), in the cell's order; on the only active admin that is
// AdminDisableLastActiveAdmin, whose cell ends with the last-admin guard.
func DecideAdminUpdate(f AdminUpdateFacts) (AdminUpdatePlan, error) {
	from := accountState(f.TargetFound, f.Target)
	event := adminUpdateEvent(f, from)
	// fail is a refusal decided before the write: the cell's of (from,
	// event).
	fail := func(as error) (AdminUpdatePlan, error) {
		if event == "" {
			// A PATCH that changes no is_active and that the last-admin
			// guard does not refuse raises no event of user-account (Events
			// of migration/design/machines/user-account.md, AdminDisable and
			// AdminEnable, amendments 508, 510): its actor, target, format,
			// avatar and username refusals are not this table's. They are
			// the old code's, in its order (users.go:197-261).
			return AdminUpdatePlan{}, as
		}
		return AdminUpdatePlan{}, refuse(AcctTable, from, event, as)
	}
	if !f.ActorFound {
		return fail(ErrUserNotFound)
	}
	if !IsAdminRole(string(f.Actor.Role)) {
		return fail(ErrInsufficientPermissions)
	}
	if from == AcctNone {
		return fail(ErrUserNotFound)
	}
	t := f.Target
	plan := AdminUpdatePlan{
		Username:    strings.TrimSpace(t.Username),
		DisplayName: strings.TrimSpace(t.DisplayName),
		Role:        NormalizeRole(string(t.Role)),
		IsActive:    t.IsActive,
		To:          from,
	}
	if f.Edit.Username != nil {
		name, err := NormalizeUsername(*f.Edit.Username)
		if err != nil {
			return fail(err)
		}
		plan.Username = name
	}
	if f.Edit.DisplayName != nil {
		name, err := NormalizeDisplayName(*f.Edit.DisplayName)
		if err != nil {
			return fail(err)
		}
		plan.DisplayName = name
	}
	if f.Edit.AvatarRefusal != nil {
		return fail(f.Edit.AvatarRefusal)
	}
	if f.Edit.Role != nil {
		plan.Role = *f.Edit.Role
	}
	if f.Edit.IsActive != nil {
		plan.IsActive = *f.Edit.IsActive
	}
	if plan.Username != t.Username && f.UsernameTaken && f.UsernameTakenBy != t.ID {
		return fail(ErrUserAlreadyExists)
	}
	if event == AcctAdminDisableLastActiveAdmin {
		// The last-admin guard (users.go:263-270), the last refusal of the
		// cell (amendment 510): adminUpdateEvent raises the event only on
		// the only active admin, whose `active` and `active_pwchange` cells
		// only refuse.
		return fail(ErrCannotDisableLastAdmin)
	}
	if event != "" {
		plan.Event = event
		to, err := next(AcctTable, from, event)
		if err != nil {
			return AdminUpdatePlan{}, err
		}
		plan.To = to
	}
	return plan, nil
}

// DecideResetAccess is ResetAccess of user-account, its refusals in the
// cell's order (amendments 508, 509): no actor row, an actor who is not an
// admin, then a target id that names no row (`(none)`); any target state is
// reset, a disabled one included. The answer is the cell's next state.
func DecideResetAccess(actorFound bool, actor User, targetFound bool, target User) (AcctState, error) {
	from := accountState(targetFound, target)
	switch {
	case !actorFound:
		return "", refuse(AcctTable, from, AcctResetAccess, ErrUserNotFound)
	case !IsAdminRole(string(actor.Role)):
		return "", refuse(AcctTable, from, AcctResetAccess, ErrInsufficientPermissions)
	case from == AcctNone:
		return "", refuse(AcctTable, from, AcctResetAccess, ErrUserNotFound)
	}
	return next(AcctTable, from, AcctResetAccess)
}

// DecideBreakGlass is BreakGlassReset of user-account: a target that is not
// found is `(none)`, refused ErrUserNotFound; a disabled account's cell
// refuses, and an active one's refuses a user who is not an admin
// (ErrBreakGlassTargetInvalid, amendment 508); with no name the oldest active
// admin is the target, found by the store.
func DecideBreakGlass(found bool, target User) (AcctState, error) {
	from := accountState(found, target)
	switch {
	case from == AcctNone:
		return "", refuse(AcctTable, from, AcctBreakGlassReset, ErrUserNotFound)
	case refusesOnly(AcctTable, from, AcctBreakGlassReset), !IsAdminRole(string(target.Role)):
		return "", refuse(AcctTable, from, AcctBreakGlassReset, ErrBreakGlassTargetInvalid)
	}
	return next(AcctTable, from, AcctBreakGlassReset)
}

// DecideOwnPasswordChange is OwnPasswordChange of user-account: a user no row
// has is `(none)`, refused ErrUserNotFound; a flagged or disabled account's
// cell only refuses (the Auth guard, answered ErrInvalidToken); an active
// account's refuses a current password that does not match
// (ErrInvalidCurrentSecret, amendment 508). currentOK is the caller's
// comparison, fenced on the hash it compared with.
func DecideOwnPasswordChange(found bool, user User, currentOK bool) (AcctState, error) {
	from := accountState(found, user)
	switch {
	case from == AcctNone:
		return "", refuse(AcctTable, from, AcctOwnPasswordChange, ErrUserNotFound)
	case refusesOnly(AcctTable, from, AcctOwnPasswordChange):
		return "", refuse(AcctTable, from, AcctOwnPasswordChange, ErrInvalidToken)
	case !currentOK:
		return "", refuse(AcctTable, from, AcctOwnPasswordChange, ErrInvalidCurrentSecret)
	}
	return next(AcctTable, from, AcctOwnPasswordChange)
}

// DecideCompletePasswordChange is the guard of the required change: the
// account must be flagged and active, and its auth_version must be the
// token's. Anything else is ErrInvalidPasswordChangeToken, so a replayed or
// concurrent use of one token fails closed: a token whose user has no row is
// `(none)` x CompletePasswordChange (amendment 507), a version that moved
// since the token was issued is the refusal of active_pwchange x
// CompletePasswordChange (`-> active ; refused`, amendment 486), and every
// other state's cell only refuses. Each is taken through Step.
func DecideCompletePasswordChange(found bool, user User, tokenAuthVersion int64) (AcctState, error) {
	from := accountState(found, user)
	if refusesOnly(AcctTable, from, AcctCompletePasswordChange) || user.AuthVersion != tokenAuthVersion {
		return "", refuse(AcctTable, from, AcctCompletePasswordChange, ErrInvalidPasswordChangeToken)
	}
	return next(AcctTable, from, AcctCompletePasswordChange)
}

// DecideActiveUser is getActiveUserByID: a missing or inactive user is
// ErrUserNotFound.
func DecideActiveUser(found bool, user User) error {
	if !found || !user.IsActive {
		return ErrUserNotFound
	}
	return nil
}
