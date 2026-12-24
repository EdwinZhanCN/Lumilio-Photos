// Package auth is the model of the auth unit: users, sessions, MFA, passkeys,
// the rate limiter and the origin policy as types, state tables and pure
// decisions (DESIGN 3.2). Nothing here blocks, reads a clock or reaches a
// file, a socket or a database: a decision is a function from facts to an
// outcome, and the store (internal/auth/store) applies it in one transaction.
package auth

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// UserID is the identifier of a user: the integer the contract serves
// (`user_id`, format int64) and the catalog stores. It is the kernel's type, so
// a session's id, a store's bound id and an owner.Scope's id are one Go type
// (DESIGN 6.3, amendment 424).
type UserID = owner.UserID

// Role is the role of a user.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

// Permissions of a role, as the old server named them.
const (
	PermissionManageUsers      = "manage_users"
	PermissionManageSettings   = "manage_settings"
	PermissionViewAllAssets    = "view_all_assets"
	PermissionManageAllAssets  = "manage_all_assets"
	PermissionViewOwnAssets    = "view_own_assets"
	PermissionManageOwnAssets  = "manage_own_assets"
	PermissionManageOwnProfile = "manage_own_profile"
)

// NormalizeRole reads a role from text: "admin" in any case and with
// surrounding space is an admin, everything else a user.
func NormalizeRole(value string) Role {
	if strings.ToLower(strings.TrimSpace(value)) == string(RoleAdmin) {
		return RoleAdmin
	}
	return RoleUser
}

// IsAdminRole reports whether the text names the admin role.
func IsAdminRole(value string) bool { return NormalizeRole(value) == RoleAdmin }

// PermissionsForRole is the permission list a user answer carries.
func PermissionsForRole(role Role) []string {
	if role == RoleAdmin {
		return []string{
			PermissionManageUsers,
			PermissionManageSettings,
			PermissionViewAllAssets,
			PermissionManageAllAssets,
			PermissionManageOwnProfile,
		}
	}
	return []string{
		PermissionViewOwnAssets,
		PermissionManageOwnAssets,
		PermissionManageOwnProfile,
	}
}

// User is one row of users, as the model sees it.
type User struct {
	ID                     UserID
	Username               string
	PasswordHash           string
	DisplayName            string
	Role                   Role
	IsActive               bool
	PasswordChangeRequired bool
	AuthVersion            int64
	WebAuthnHandle         []byte
	CreatedAt              time.Time
	UpdatedAt              time.Time
	LastLogin              time.Time // the zero time: never
}

// State is the state of the user-account machine the row is in.
func (u User) State() AcctState { return AccountStateOf(u.IsActive, u.PasswordChangeRequired) }

// ShownName is the display name an answer carries: the stored one, or the
// username when it is blank.
func (u User) ShownName() string {
	if name := strings.TrimSpace(u.DisplayName); name != "" {
		return name
	}
	return u.Username
}

// Usable reports whether an access or media token of the user is honoured:
// active, with no password change pending.
func (u User) Usable() bool { return u.IsActive && !u.PasswordChangeRequired }

// AccountStateOf is the state of user-account for the two flags.
func AccountStateOf(active, passwordChangeRequired bool) AcctState {
	switch {
	case active && !passwordChangeRequired:
		return AcctActive
	case active:
		return AcctActivePwchange
	case !passwordChangeRequired:
		return AcctDisabled
	default:
		return AcctDisabledPwchange
	}
}

// The refusals of this unit. The http edge maps them to Problems; the names
// are the old server's, so a reader can follow each to its source.
var (
	ErrInvalidToken               = errors.New("invalid token")
	ErrExpiredToken               = errors.New("token has expired")
	ErrTokenNotFound              = errors.New("token not found")
	ErrUserNotFound               = errors.New("user not found")
	ErrInvalidPassword            = errors.New("invalid password")
	ErrUserAlreadyExists          = errors.New("user already exists")
	ErrRegistrationClosed         = errors.New("registration is closed")
	ErrPasswordChangeRequired     = errors.New("password change required")
	ErrInvalidPasswordChangeToken = errors.New("invalid password change token")

	ErrInsufficientPermissions = errors.New("insufficient permissions")
	ErrCannotDisableLastAdmin  = errors.New("cannot disable the last active admin")
	ErrBreakGlassTargetInvalid = errors.New("break-glass target must be an active admin")

	ErrInvalidMFAToken      = errors.New("invalid mfa token")
	ErrExpiredMFAToken      = errors.New("expired mfa token")
	ErrInvalidMFACode       = errors.New("invalid mfa code")
	ErrMFANotEnabled        = errors.New("mfa is not enabled")
	ErrInvalidCurrentSecret = errors.New("current password is incorrect")
	ErrInvalidSecurityProof = errors.New("invalid or expired security verification")
	ErrInvalidMFAState      = errors.New("inconsistent mfa state")

	ErrInvalidPasskeyChallenge   = errors.New("invalid passkey challenge")
	ErrExpiredPasskeyChallenge   = errors.New("expired passkey challenge")
	ErrPasskeyNotConfigured      = errors.New("passkey is not configured")
	ErrPasskeyCredentialNotFound = errors.New("passkey credential not found")
	// ErrTOTPRequiredForPasskey keeps the invariant that a passkey exists only
	// beside TOTP, so every passkey account has a usable password + TOTP
	// fallback (user-mfa-factors).
	ErrTOTPRequiredForPasskey = errors.New("totp must be enabled before adding a passkey")
)

// next reads the one next state of a cell that has exactly one outcome and
// may refuse: the refusal when the cell only refuses, the state otherwise. A
// cell `-> s ; refused(…)` gives s: the guard that chose the refusal calls
// refuse instead. A cell with several outcomes is the decision function's to
// choose among, so it never goes through next.
func next[S, E comparable](t *table.Table[S, E], from S, event E) (S, error) {
	outcomes, refusal := t.Step(from, event)
	if refusal != nil && len(outcomes) == 0 {
		return from, refusal
	}
	if len(outcomes) != 1 || outcomes[0].Kind != table.To {
		return from, errors.New(t.Name() + ": cell has no single next state")
	}
	return outcomes[0].State, nil
}

// refuse is the refusal of the cell of (from, event), for a guard that chose
// it among the cell's outcomes: as, the error the old code answered, joined
// with the *table.Refusal Step gives the cell (errors.Is finds as, errors.As
// the refusal); an error of the table when the cell has no refusal, so a
// guard never refuses where its table does not (DESIGN 5.3, amendments 486,
// 508). When a cell names several refusals, the guard tries them in the
// cell's order and calls refuse for the first that holds.
func refuse[S, E comparable](t *table.Table[S, E], from S, event E, as error) error {
	if _, refusal := t.Step(from, event); refusal != nil {
		return fmt.Errorf("%w: %w", as, refusal)
	}
	return errors.New(t.Name() + ": the cell of " + fmt.Sprint(from) + " x " + fmt.Sprint(event) + " does not refuse " + as.Error())
}

// create is the step of an event that makes an instance, from the absent
// row none (DESIGN 5.3, amendments 443, 507): the state the new row is
// written in is the cell's one `-> state` other than none, never a constant.
// as selects the cell's refusal as refuse does; nil takes the event. A
// refusal answers the zero state: no row is made.
func create[S, E comparable](t *table.Table[S, E], none S, event E, as error) (S, error) {
	var zero S
	if as != nil {
		return zero, refuse(t, none, event, as)
	}
	outcomes, refusal := t.Step(none, event)
	var to []S
	for _, o := range outcomes {
		if o.Kind == table.To && o.State != none {
			to = append(to, o.State)
		}
	}
	if len(to) != 1 {
		if refusal != nil {
			return zero, refusal
		}
		return zero, errors.New(t.Name() + ": " + fmt.Sprint(none) + " x " + fmt.Sprint(event) + " makes no single state")
	}
	return to[0], nil
}

// guard is the cell of (from, event) for a guard that takes the event when
// it can: the refusal (as joined with Step's) when the cell only refuses, the
// cell's one next state otherwise. A Step error is never swallowed.
func guard[S, E comparable](t *table.Table[S, E], from S, event E, as error) (S, error) {
	if outcomes, refusal := t.Step(from, event); refusal != nil && len(outcomes) == 0 {
		var zero S
		return zero, refuse(t, from, event, as)
	}
	return next(t, from, event)
}

// allows reports whether the cell of (from, event) has a `-> to` outcome.
func allows[S, E comparable](t *table.Table[S, E], from S, event E, to S) bool {
	outcomes, _ := t.Step(from, event)
	for _, o := range outcomes {
		if o.Kind == table.To && o.State == to {
			return true
		}
	}
	return false
}
