package auth

import (
	"errors"
	"testing"
	"testing/quick"

	"lumilio.dev/server/internal/kernel/table"
)

func admin(id UserID) User {
	return User{ID: id, Username: "admin", Role: RoleAdmin, IsActive: true}
}

func TestDecideLogin(t *testing.T) {
	good := activeUser()
	flagged := good
	flagged.PasswordChangeRequired = true
	disabled := good
	disabled.IsActive = false
	totp := MFAFacts{TOTPEnabled: true, PasskeyCount: 1, RecoveryCodesRemaining: 10}
	cases := []struct {
		name   string
		f      LoginFacts
		kind   LoginKind
		err    error
		event  ChalEvent
		method []string
	}{
		{"unknown user", LoginFacts{}, LoginRefused, ErrUserNotFound, ChalPasswordBad, nil},
		{"disabled user looks unknown", LoginFacts{Found: true, User: disabled, PasswordOK: true}, LoginRefused, ErrUserNotFound, ChalPasswordBad, nil},
		{"wrong password", LoginFacts{Found: true, User: good}, LoginRefused, ErrInvalidPassword, ChalPasswordBad, nil},
		{"password only", LoginFacts{Found: true, User: good, PasswordOK: true}, LoginSession, nil, ChalPasswordOkPlain, nil},
		{"change required comes before MFA", LoginFacts{Found: true, User: flagged, PasswordOK: true, MFA: totp}, LoginPasswordChange, nil, ChalPasswordOkChangeRequired, nil},
		{"totp", LoginFacts{Found: true, User: good, PasswordOK: true, MFA: totp}, LoginMFA, nil, ChalPasswordOkMFA, []string{"passkey", "totp", "recovery_code"}},
		{"inconsistent factors", LoginFacts{Found: true, User: good, PasswordOK: true, MFA: MFAFacts{PasskeyCount: 1}}, LoginFailed, ErrInvalidMFAState, "", nil},
	}
	for _, c := range cases {
		got := DecideLogin(c.f)
		if got.Kind != c.kind || !errors.Is(got.Err, c.err) || got.Event != c.event {
			t.Errorf("%s: %+v", c.name, got)
		}
		if len(got.Methods) != len(c.method) {
			t.Errorf("%s: methods %v", c.name, got.Methods)
		}
		// The event is a column of login-challenge, and from `anonymous` it
		// leads where the plan says (or refuses, for a bad password).
		if got.Kind == LoginFailed {
			continue // a server error: no event, no challenge step
		}
		outcomes, refusal := ChalTable.Step(ChalAnonymous, got.Event)
		if (got.Kind == LoginRefused) != (refusal != nil) || (got.Kind != LoginRefused && len(outcomes) != 1) {
			t.Errorf("%s: event %s disagrees with the table", c.name, got.Event)
		}
	}
}

func TestDecideRegistrationRole(t *testing.T) {
	if DecideRegistrationRole(0) != RoleAdmin || DecideRegistrationRole(1) != RoleUser || DecideRegistrationRole(40) != RoleUser {
		t.Fatal("only the first account is an admin")
	}
}

func str(s string) *string { return &s }
func flag(b bool) *bool    { return &b }
func role(r Role) *Role    { return &r }

func TestDecideAdminUpdate(t *testing.T) {
	actor, target := admin(1), User{ID: 2, Username: "bob", DisplayName: " Bob ", Role: RoleUser, IsActive: true}
	only := admin(1) // the one active admin, editing itself
	base := func() AdminUpdateFacts {
		return AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: target, ActiveAdmins: 2}
	}
	t.Run("name only", func(t *testing.T) {
		f := base()
		f.Edit = UserEdit{DisplayName: str("  Robert ")}
		p, err := DecideAdminUpdate(f)
		if err != nil || p.DisplayName != "Robert" || p.Username != "bob" || p.Role != RoleUser || !p.IsActive || p.Event != "" || p.To != AcctActive {
			t.Fatalf("%+v %v", p, err)
		}
	})
	t.Run("disable and enable", func(t *testing.T) {
		f := base()
		f.Edit = UserEdit{IsActive: flag(false)}
		p, err := DecideAdminUpdate(f)
		if err != nil || p.Event != AcctAdminDisable || p.To != AcctDisabled || p.IsActive {
			t.Fatalf("%+v %v", p, err)
		}
		f.Target.IsActive, f.Target.PasswordChangeRequired = false, true
		f.Edit = UserEdit{IsActive: flag(true)}
		p, err = DecideAdminUpdate(f)
		if err != nil || p.Event != AcctAdminEnable || p.To != AcctActivePwchange {
			t.Fatalf("%+v %v", p, err)
		}
	})
	t.Run("errors in the order of the old code", func(t *testing.T) {
		f := base()
		f.ActorFound = false
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrUserNotFound) {
			t.Errorf("no actor: %v", err)
		}
		f = base()
		f.Actor.Role = RoleUser
		f.TargetFound = false
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrInsufficientPermissions) {
			t.Errorf("non-admin actor is judged before the target is looked at: %v", err)
		}
		f = base()
		f.TargetFound = false
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrUserNotFound) {
			t.Errorf("no target: %v", err)
		}
		f = base()
		f.Edit = UserEdit{Username: str("a")}
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrInvalidUsernameFormat) {
			t.Errorf("bad username: %v", err)
		}
		f = base()
		f.Edit = UserEdit{DisplayName: str("x\ty")}
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrInvalidDisplayName) {
			t.Errorf("bad display name: %v", err)
		}
		f = base()
		f.Edit = UserEdit{Username: str("Carol")}
		f.UsernameTaken, f.UsernameTakenBy = true, 9
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrUserAlreadyExists) {
			t.Errorf("taken username: %v", err)
		}
		f.UsernameTakenBy = target.ID
		if p, err := DecideAdminUpdate(f); err != nil || p.Username != "carol" {
			t.Errorf("the target's own name is not taken: %+v %v", p, err)
		}
	})
	t.Run("the avatar refusal sits after the formats and before the row checks", func(t *testing.T) {
		errAvatar := errors.New("avatar refused")
		f := base()
		f.Edit = UserEdit{AvatarRefusal: errAvatar}
		if _, err := DecideAdminUpdate(f); !errors.Is(err, errAvatar) {
			t.Errorf("valid facts: %v", err)
		}
		f = base()
		f.Edit = UserEdit{AvatarRefusal: errAvatar}
		f.TargetFound = false
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrUserNotFound) {
			t.Errorf("unknown target: %v", err)
		}
		f = base()
		f.Edit = UserEdit{AvatarRefusal: errAvatar, Username: str("a")}
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrInvalidUsernameFormat) {
			t.Errorf("bad username: %v", err)
		}
		f = base()
		f.Edit = UserEdit{AvatarRefusal: errAvatar, DisplayName: str("x\ty")}
		if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrInvalidDisplayName) {
			t.Errorf("bad display name: %v", err)
		}
		f = base()
		f.Edit = UserEdit{AvatarRefusal: errAvatar, Username: str("Carol")}
		f.UsernameTaken, f.UsernameTakenBy = true, 9
		if _, err := DecideAdminUpdate(f); !errors.Is(err, errAvatar) {
			t.Errorf("taken username: %v", err)
		}
		f = AdminUpdateFacts{ActorFound: true, Actor: only, TargetFound: true, Target: only, ActiveAdmins: 1,
			Edit: UserEdit{AvatarRefusal: errAvatar, IsActive: flag(false)}}
		if _, err := DecideAdminUpdate(f); !errors.Is(err, errAvatar) {
			t.Errorf("last admin: %v", err)
		}
	})
	t.Run("the last active admin", func(t *testing.T) {
		for _, e := range []UserEdit{{IsActive: flag(false)}, {Role: role(RoleUser)}} {
			f := AdminUpdateFacts{ActorFound: true, Actor: only, TargetFound: true, Target: only, ActiveAdmins: 1, Edit: e}
			if _, err := DecideAdminUpdate(f); !errors.Is(err, ErrCannotDisableLastAdmin) {
				t.Errorf("%+v: %v", e, err)
			}
			f.ActiveAdmins = 2
			if _, err := DecideAdminUpdate(f); err != nil {
				t.Errorf("with a second admin: %v", err)
			}
		}
		// A disabled admin is not the last active one.
		off := only
		off.IsActive = false
		f := AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: off, ActiveAdmins: 1, Edit: UserEdit{Role: role(RoleUser)}}
		if _, err := DecideAdminUpdate(f); err != nil {
			t.Errorf("demoting a disabled admin: %v", err)
		}
	})
}

// Property: whatever an admin PATCH asks, the result keeps at least one active
// admin whenever there was one, and an is_active edit follows the
// user-account table from the target's state.
func TestAdminUpdateKeepsAnActiveAdmin(t *testing.T) {
	prop := func(targetAdmin, targetActive, flagged, setActive, active, setRole, toAdmin bool, others uint8) bool {
		target := User{ID: 2, Username: "bob", IsActive: targetActive, PasswordChangeRequired: flagged, Role: RoleUser}
		if targetAdmin {
			target.Role = RoleAdmin
		}
		activeAdmins := int64(others % 3)
		if targetAdmin && targetActive {
			activeAdmins++
		}
		var e UserEdit
		if setActive {
			e.IsActive = flag(active)
		}
		if setRole {
			r := RoleUser
			if toAdmin {
				r = RoleAdmin
			}
			e.Role = &r
		}
		p, err := DecideAdminUpdate(AdminUpdateFacts{ActorFound: true, Actor: admin(1), TargetFound: true, Target: target, Edit: e, ActiveAdmins: activeAdmins})
		if err != nil {
			return errors.Is(err, ErrCannotDisableLastAdmin) && targetAdmin && targetActive && activeAdmins <= 1
		}
		if setActive {
			outcomes, _ := AcctTable.Step(target.State(), p.Event)
			if len(outcomes) != 1 || outcomes[0].State != p.To || p.To != AccountStateOf(p.IsActive, flagged) {
				return false
			}
		}
		if targetAdmin && targetActive && activeAdmins <= 1 {
			return p.IsActive && p.Role == RoleAdmin
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 3000}); err != nil {
		t.Fatal(err)
	}
}

func TestResetBreakGlassAndPasswordGuards(t *testing.T) {
	a, tgt := admin(1), User{ID: 2, Role: RoleUser, IsActive: false}
	if to, err := DecideResetAccess(true, a, true, tgt); err != nil || to != AcctDisabledPwchange {
		t.Errorf("a disabled target is reset too: %s %v", to, err)
	}
	if _, err := DecideResetAccess(true, User{Role: RoleUser}, true, tgt); !errors.Is(err, ErrInsufficientPermissions) {
		t.Error("a non-admin cannot reset")
	}
	if _, err := DecideResetAccess(false, a, true, tgt); !errors.Is(err, ErrUserNotFound) {
		t.Error("no actor")
	}
	if _, err := DecideResetAccess(true, a, false, tgt); !errors.Is(err, ErrUserNotFound) {
		t.Error("no target")
	}

	if to, err := DecideBreakGlass(true, a); err != nil || to != AcctActivePwchange {
		t.Errorf("break glass on an active admin: %s %v", to, err)
	}
	if _, err := DecideBreakGlass(false, User{}); !errors.Is(err, ErrUserNotFound) {
		t.Error("unknown name")
	}
	off := a
	off.IsActive = false
	for _, u := range []User{off, {ID: 3, Role: RoleUser, IsActive: true}} {
		if _, err := DecideBreakGlass(true, u); !errors.Is(err, ErrBreakGlassTargetInvalid) {
			t.Errorf("break glass on %+v: %v", u, err)
		}
	}

	u := activeUser()
	if to, err := DecideOwnPasswordChange(true, u, true); err != nil || to != AcctActive {
		t.Errorf("own change: %s %v", to, err)
	}
	if _, err := DecideOwnPasswordChange(true, u, false); !errors.Is(err, ErrInvalidCurrentSecret) {
		t.Error("wrong current password")
	}
	u.PasswordChangeRequired = true
	if _, err := DecideOwnPasswordChange(true, u, true); err == nil {
		t.Error("a flagged account cannot change its password through the ordinary route")
	}
	if _, err := DecideOwnPasswordChange(false, u, true); !errors.Is(err, ErrUserNotFound) {
		t.Error("unknown user")
	}
}

func TestDecideCompletePasswordChange(t *testing.T) {
	u := activeUser()
	u.PasswordChangeRequired = true
	cases := []struct {
		name  string
		found bool
		u     User
		ver   int64
		to    AcctState
		ok    bool
	}{
		{"flagged, current token", true, u, 3, AcctActive, true},
		{"flagged, version moved (a later reset; a replayed token)", true, u, 2, "", false},
		{"flagged, token from a newer version", true, u, 4, "", false},
		{"not flagged, version moved", true, activeUser(), 2, "", false},
		{"not flagged", true, activeUser(), 3, "", false},
		{"disabled and flagged (accepted open item E)", true, func() User { d := u; d.IsActive = false; return d }(), 3, "", false},
		{"no such user", false, User{}, 3, "", false},
	}
	for _, c := range cases {
		to, err := DecideCompletePasswordChange(c.found, c.u, c.ver)
		if (err == nil) != c.ok || (!c.ok && !errors.Is(err, ErrInvalidPasswordChangeToken)) || to != c.to {
			t.Errorf("%s: %s %v", c.name, to, err)
		}
		// A refusal of an existing account is a refusal of its cell, and a
		// change is one of its outcomes (DESIGN 5.3).
		if !c.found {
			continue
		}
		if _, refusal := AcctTable.Step(c.u.State(), AcctCompletePasswordChange); err != nil && refusal == nil {
			t.Errorf("%s: refused but (%s, CompletePasswordChange) does not refuse", c.name, c.u.State())
		}
		if err == nil && !allows(AcctTable, c.u.State(), AcctCompletePasswordChange, to) {
			t.Errorf("%s: (%s, CompletePasswordChange) -> %s is not a cell", c.name, c.u.State(), to)
		}
	}
}

func TestDecideActiveUser(t *testing.T) {
	if DecideActiveUser(true, activeUser()) != nil {
		t.Error("active")
	}
	off := activeUser()
	off.IsActive = false
	if !errors.Is(DecideActiveUser(true, off), ErrUserNotFound) || !errors.Is(DecideActiveUser(false, User{}), ErrUserNotFound) {
		t.Error("inactive and missing users are both not found")
	}
}

// Register is `(none)` x Register (amendment 507): the account is made
// active; a username another row has is the cell's refusal.
func TestDecideRegister(t *testing.T) {
	s, err := DecideRegister(false)
	if err != nil || s != AcctActive {
		t.Fatalf("register = %q %v", s, err)
	}
	if active, flagged, err := AccountColumns(s); err != nil || !active || flagged {
		t.Errorf("active is is_active 1, flag 0: %v %v %v", active, flagged, err)
	}
	if _, _, err := AccountColumns(AcctNone); err == nil {
		t.Error("(none) is no row")
	}
	s, err = DecideRegister(true)
	if s != "" {
		t.Errorf("a refusal makes no row: %q", s)
	}
	fromCell(t, err, ErrUserAlreadyExists, "user-account", "(none)", "Register")
}

// The first account may always be registered, a later one only while the
// administrator opened registration.
func TestRegistrationOpen(t *testing.T) {
	for _, c := range []struct {
		users  int64
		opened bool
		want   bool
	}{{0, false, true}, {0, true, true}, {1, false, false}, {2, true, true}} {
		if got := RegistrationOpen(c.users, c.opened); got != c.want {
			t.Errorf("%d users, opened %v: %v", c.users, c.opened, got)
		}
	}
	fromCell(t, RefuseClosedRegister(), ErrRegistrationClosed, "user-account", "(none)", "Register")
}

// The `(none)` row of user-account: a target that names no row, a login of
// an unknown name, an own change and a completion of a user no row has; and
// the actor refusals before the target, in the order of amendment 509.
func TestAccountNoneRow(t *testing.T) {
	actor := admin(1)
	nonAdmin := User{ID: 3, Username: "carol", Role: RoleUser, IsActive: true}
	for _, ev := range []struct {
		active *bool
		event  string
	}{{flag(false), "AdminDisable"}, {flag(true), "AdminEnable"}} {
		f := AdminUpdateFacts{ActorFound: true, Actor: actor, Edit: UserEdit{IsActive: ev.active}}
		_, err := DecideAdminUpdate(f)
		fromCell(t, err, ErrUserNotFound, "user-account", "(none)", ev.event)
		f.Actor = nonAdmin
		_, err = DecideAdminUpdate(f)
		fromCell(t, err, ErrInsufficientPermissions, "user-account", "(none)", ev.event)
		f.ActorFound = false
		_, err = DecideAdminUpdate(f)
		fromCell(t, err, ErrUserNotFound, "user-account", "(none)", ev.event)
		// Every later refusal of the PATCH is behind the target's lookup.
		f = AdminUpdateFacts{ActorFound: true, Actor: actor, Edit: UserEdit{IsActive: ev.active, Username: str("a")}}
		_, err = DecideAdminUpdate(f)
		fromCell(t, err, ErrUserNotFound, "user-account", "(none)", ev.event)
	}

	_, err := DecideResetAccess(true, actor, false, User{})
	fromCell(t, err, ErrUserNotFound, "user-account", "(none)", "ResetAccess")
	_, err = DecideResetAccess(true, nonAdmin, false, User{})
	fromCell(t, err, ErrInsufficientPermissions, "user-account", "(none)", "ResetAccess")
	_, err = DecideResetAccess(false, User{}, false, User{})
	fromCell(t, err, ErrUserNotFound, "user-account", "(none)", "ResetAccess")

	_, err = DecideBreakGlass(false, User{})
	fromCell(t, err, ErrUserNotFound, "user-account", "(none)", "BreakGlassReset")
	p := DecideLogin(LoginFacts{})
	fromCell(t, p.Err, ErrUserNotFound, "user-account", "(none)", "Login")
	_, err = DecideOwnPasswordChange(false, User{}, true)
	fromCell(t, err, ErrUserNotFound, "user-account", "(none)", "OwnPasswordChange")
	_, err = DecideCompletePasswordChange(false, User{}, 0)
	fromCell(t, err, ErrInvalidPasswordChangeToken, "user-account", "(none)", "CompletePasswordChange")
}

// The refusals amendment 508 put in the state rows come from their cells, in
// the cells' order.
func TestAccountRefusalsComeFromTheCells(t *testing.T) {
	actor, nonAdmin := admin(1), User{ID: 3, Username: "carol", Role: RoleUser, IsActive: true}
	for _, target := range []User{
		{ID: 2, Username: "bob", Role: RoleUser, IsActive: true},
		{ID: 2, Username: "bob", Role: RoleUser, IsActive: true, PasswordChangeRequired: true},
		{ID: 2, Username: "bob", Role: RoleUser},
		{ID: 2, Username: "bob", Role: RoleUser, PasswordChangeRequired: true},
	} {
		state := string(target.State())
		for _, active := range []bool{false, true} {
			event := "AdminDisable"
			if active {
				event = "AdminEnable"
			}
			base := AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: target, ActiveAdmins: 2, Edit: UserEdit{IsActive: flag(active)}}
			// Each case also breaks every later check, so the order is held.
			cases := []struct {
				mod  func(*AdminUpdateFacts)
				want error
			}{
				{func(f *AdminUpdateFacts) { f.ActorFound = false; f.Actor = nonAdmin; f.Edit.Username = str("a") }, ErrUserNotFound},
				{func(f *AdminUpdateFacts) { f.Actor = nonAdmin; f.Edit.Username = str("a") }, ErrInsufficientPermissions},
				{func(f *AdminUpdateFacts) { f.Edit.Username = str("a"); f.Edit.DisplayName = str("x\ty") }, ErrInvalidUsernameFormat},
				{func(f *AdminUpdateFacts) { f.Edit.DisplayName = str("x\ty"); f.Edit.AvatarRefusal = errAvatarRefused }, ErrInvalidDisplayName},
				{func(f *AdminUpdateFacts) {
					f.Edit.AvatarRefusal = errAvatarRefused
					f.Edit.Username = str("dave")
					f.UsernameTaken, f.UsernameTakenBy = true, 9
				}, errAvatarRefused},
				{func(f *AdminUpdateFacts) { f.Edit.Username = str("dave"); f.UsernameTaken, f.UsernameTakenBy = true, 9 }, ErrUserAlreadyExists},
			}
			for _, c := range cases {
				f := base
				c.mod(&f)
				_, err := DecideAdminUpdate(f)
				fromCell(t, err, c.want, "user-account", state, event)
			}
		}
		_, err := DecideResetAccess(false, User{}, true, target)
		fromCell(t, err, ErrUserNotFound, "user-account", state, "ResetAccess")
		_, err = DecideResetAccess(true, nonAdmin, true, target)
		fromCell(t, err, ErrInsufficientPermissions, "user-account", state, "ResetAccess")
	}

	// The last active admin: its own cell.
	only := admin(1)
	_, err := DecideAdminUpdate(AdminUpdateFacts{ActorFound: true, Actor: only, TargetFound: true, Target: only, ActiveAdmins: 1, Edit: UserEdit{Role: role(RoleUser)}})
	fromCell(t, err, ErrCannotDisableLastAdmin, "user-account", "active", "AdminDisableLastActiveAdmin")

	// Break-glass on an active user who is not an admin (amendment 508), and
	// on a disabled admin.
	_, err = DecideBreakGlass(true, User{ID: 3, Role: RoleUser, IsActive: true})
	fromCell(t, err, ErrBreakGlassTargetInvalid, "user-account", "active", "BreakGlassReset")
	_, err = DecideBreakGlass(true, User{ID: 3, Role: RoleUser, IsActive: true, PasswordChangeRequired: true})
	fromCell(t, err, ErrBreakGlassTargetInvalid, "user-account", "active_pwchange", "BreakGlassReset")
	_, err = DecideBreakGlass(true, User{ID: 1, Role: RoleAdmin})
	fromCell(t, err, ErrBreakGlassTargetInvalid, "user-account", "disabled", "BreakGlassReset")

	// A wrong current password is the active row's refusal (amendment 508);
	// a flagged account's cell only refuses.
	_, err = DecideOwnPasswordChange(true, activeUser(), false)
	fromCell(t, err, ErrInvalidCurrentSecret, "user-account", "active", "OwnPasswordChange")
	flagged := activeUser()
	flagged.PasswordChangeRequired = true
	_, err = DecideOwnPasswordChange(true, flagged, true)
	fromCell(t, err, ErrInvalidToken, "user-account", "active_pwchange", "OwnPasswordChange")

	// A disabled account logs in as an unknown one: its row's cell.
	disabled := activeUser()
	disabled.IsActive = false
	p := DecideLogin(LoginFacts{Found: true, User: disabled, PasswordOK: true})
	fromCell(t, p.Err, ErrUserNotFound, "user-account", "disabled", "Login")
}

// errAvatarRefused stands for the avatar's refusal, which auth/compose
// decides through asset/store (amendment 456).
var errAvatarRefused = errors.New("invalid avatar asset")

// A PATCH that sets no is_active (review A1/B2): a role change to `user` is
// AdminDisableLastActiveAdmin, stepped from `(none)` when the id names no row
// and from the only active admin's row (Events of user-account, amendments
// 508, 509); any other PATCH without is_active raises no event of the table,
// so its refusals are the old code's sentinels and no cell's.
func TestAdminPatchWithoutIsActive(t *testing.T) {
	actor, nonAdmin := admin(1), User{ID: 3, Username: "carol", Role: RoleUser, IsActive: true}
	demote := UserEdit{Role: role(RoleUser)}

	// A demotion of an id that names no row: the `(none)` cell, actor first.
	// Each case also breaks the checks after it, so the order is held.
	for _, c := range []struct {
		f    AdminUpdateFacts
		want error
	}{
		{AdminUpdateFacts{Actor: nonAdmin, Edit: UserEdit{Role: role(RoleUser), Username: str("a")}}, ErrUserNotFound},
		{AdminUpdateFacts{ActorFound: true, Actor: nonAdmin, Edit: UserEdit{Role: role(RoleUser), Username: str("a")}}, ErrInsufficientPermissions},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, Edit: UserEdit{Role: role(RoleUser), Username: str("a")}}, ErrUserNotFound},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, Edit: demote, ActiveAdmins: 1}, ErrUserNotFound},
	} {
		_, err := DecideAdminUpdate(c.f)
		fromCell(t, err, c.want, "user-account", "(none)", "AdminDisableLastActiveAdmin")
	}

	// A demotion of the only active admin, flagged or not: its row's cell
	// (amendment 510; every refusal in order is TestLastAdminGuardFromTheCell).
	for _, only := range []User{admin(1), {ID: 1, Username: "admin", Role: RoleAdmin, IsActive: true, PasswordChangeRequired: true}} {
		_, err := DecideAdminUpdate(AdminUpdateFacts{ActorFound: true, Actor: only, TargetFound: true, Target: only, ActiveAdmins: 1, Edit: demote})
		fromCell(t, err, ErrCannotDisableLastAdmin, "user-account", string(only.State()), "AdminDisableLastActiveAdmin")
	}

	// No event of the table: a change of name only, a promotion, a demotion
	// of an admin who is not the only active one, of a disabled admin and of
	// a user. The refusals are the sentinels, from no cell.
	target := User{ID: 2, Username: "bob", Role: RoleUser, IsActive: true}
	second := User{ID: 2, Username: "bob", Role: RoleAdmin, IsActive: true}
	offAdmin := User{ID: 2, Username: "bob", Role: RoleAdmin}
	for _, c := range []struct {
		f    AdminUpdateFacts
		want error
	}{
		{AdminUpdateFacts{ActorFound: true, Actor: actor, Edit: UserEdit{Username: str("dave")}}, ErrUserNotFound},
		{AdminUpdateFacts{ActorFound: true, Actor: nonAdmin, Edit: UserEdit{DisplayName: str("Dave")}}, ErrInsufficientPermissions},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, Edit: UserEdit{Role: role(RoleAdmin)}}, ErrUserNotFound},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: target, Edit: UserEdit{Username: str("a")}}, ErrInvalidUsernameFormat},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: target, Edit: UserEdit{DisplayName: str("x\ty")}}, ErrInvalidDisplayName},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: target, Edit: UserEdit{AvatarRefusal: errAvatarRefused}}, errAvatarRefused},
		{AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: target, Edit: UserEdit{Username: str("dave")}, UsernameTaken: true, UsernameTakenBy: 9}, ErrUserAlreadyExists},
		{AdminUpdateFacts{ActorFound: true, Actor: nonAdmin, TargetFound: true, Target: second, ActiveAdmins: 2, Edit: demote}, ErrInsufficientPermissions},
		{AdminUpdateFacts{ActorFound: true, Actor: nonAdmin, TargetFound: true, Target: offAdmin, ActiveAdmins: 1, Edit: demote}, ErrInsufficientPermissions},
		{AdminUpdateFacts{ActorFound: true, Actor: nonAdmin, TargetFound: true, Target: target, ActiveAdmins: 1, Edit: demote}, ErrInsufficientPermissions},
	} {
		_, err := DecideAdminUpdate(c.f)
		var r *table.Refusal
		if !errors.Is(err, c.want) || errors.As(err, &r) {
			t.Errorf("%+v: err = %v, want the bare %v", c.f.Edit, err, c.want)
		}
	}

	// And they write no transition: the plan's state is the target's.
	for _, f := range []AdminUpdateFacts{
		{ActorFound: true, Actor: actor, TargetFound: true, Target: target, Edit: UserEdit{Username: str("dave"), DisplayName: str("Dave")}},
		{ActorFound: true, Actor: actor, TargetFound: true, Target: second, ActiveAdmins: 2, Edit: demote},
	} {
		p, err := DecideAdminUpdate(f)
		if err != nil || p.Event != "" || p.To != f.Target.State() {
			t.Errorf("%+v: %+v %v", f.Edit, p, err)
		}
	}
}

// Every PATCH the old last-admin guard refuses is AdminDisableLastActiveAdmin
// of the only active admin's row, whatever is_active it sets (amendment
// 510): the six refusals the old code decides first and then
// ErrCannotDisableLastAdmin, each from the row's cell, in the cell's order
// (users.go:197-270).
func TestLastAdminGuardFromTheCell(t *testing.T) {
	actor, nonAdmin := admin(5), User{ID: 3, Username: "carol", Role: RoleUser, IsActive: true}
	for _, only := range []User{
		{ID: 1, Username: "admin", Role: RoleAdmin, IsActive: true},
		{ID: 1, Username: "admin", Role: RoleAdmin, IsActive: true, PasswordChangeRequired: true},
	} {
		state := string(only.State())
		for name, edit := range map[string]UserEdit{
			"is_active=false":           {IsActive: flag(false)},
			"is_active=true, role=user": {IsActive: flag(true), Role: role(RoleUser)},
			"role=user":                 {Role: role(RoleUser)},
		} {
			base := AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: only, ActiveAdmins: 1, Edit: edit}
			if ev := adminUpdateEvent(base, only.State()); ev != AcctAdminDisableLastActiveAdmin {
				t.Fatalf("%s %s raises %q", state, name, ev)
			}
			// Each case also breaks every later check; the guard holds in
			// all of them, so the order is held.
			cases := []struct {
				mod  func(*AdminUpdateFacts)
				want error
			}{
				{func(f *AdminUpdateFacts) { f.ActorFound = false; f.Actor = nonAdmin; f.Edit.Username = str("a") }, ErrUserNotFound},
				{func(f *AdminUpdateFacts) { f.Actor = nonAdmin; f.Edit.Username = str("a") }, ErrInsufficientPermissions},
				{func(f *AdminUpdateFacts) { f.Edit.Username = str("a"); f.Edit.DisplayName = str("x\ty") }, ErrInvalidUsernameFormat},
				{func(f *AdminUpdateFacts) { f.Edit.DisplayName = str("x\ty"); f.Edit.AvatarRefusal = errAvatarRefused }, ErrInvalidDisplayName},
				{func(f *AdminUpdateFacts) {
					f.Edit.AvatarRefusal = errAvatarRefused
					f.Edit.Username = str("dave")
					f.UsernameTaken, f.UsernameTakenBy = true, 9
				}, errAvatarRefused},
				{func(f *AdminUpdateFacts) { f.Edit.Username = str("dave"); f.UsernameTaken, f.UsernameTakenBy = true, 9 }, ErrUserAlreadyExists},
				{func(f *AdminUpdateFacts) {}, ErrCannotDisableLastAdmin},
			}
			for _, c := range cases {
				f := base
				f.Edit.Username, f.Edit.DisplayName, f.Edit.AvatarRefusal = nil, nil, nil
				c.mod(&f)
				p, err := DecideAdminUpdate(f)
				fromCell(t, err, c.want, "user-account", state, "AdminDisableLastActiveAdmin")
				if p != (AdminUpdatePlan{}) {
					t.Errorf("%s %s: a refusal writes nothing: %+v", state, name, p)
				}
				// The wire answer is legacy's: the error is the one sentinel
				// the handler maps (auth/http/users.go), and no other.
				for _, other := range []error{ErrUserNotFound, ErrInsufficientPermissions, ErrInvalidUsernameFormat, ErrInvalidDisplayName, errAvatarRefused, ErrUserAlreadyExists, ErrCannotDisableLastAdmin} {
					if !errors.Is(other, c.want) && errors.Is(err, other) {
						t.Errorf("%s %s: %v is also %v", state, name, err, other)
					}
				}
			}
			// With a second active admin the old guard refuses nothing: the
			// PATCH is AdminEnable, AdminDisable or no event, and is written.
			f := base
			f.ActiveAdmins = 2
			if ev := adminUpdateEvent(f, only.State()); ev == AcctAdminDisableLastActiveAdmin {
				t.Errorf("%s %s with a second admin raises %s", state, name, ev)
			}
			if _, err := DecideAdminUpdate(f); err != nil {
				t.Errorf("%s %s with a second admin: %v", state, name, err)
			}
		}
		// A PATCH that keeps the only admin active and an admin is no guard's.
		for _, edit := range []UserEdit{{IsActive: flag(true)}, {IsActive: flag(true), Role: role(RoleAdmin)}, {Role: role(RoleAdmin)}, {DisplayName: str("Root")}} {
			p, err := DecideAdminUpdate(AdminUpdateFacts{ActorFound: true, Actor: actor, TargetFound: true, Target: only, ActiveAdmins: 1, Edit: edit})
			if err != nil || p.To != only.State() || p.Role != RoleAdmin || !p.IsActive {
				t.Errorf("%s %+v: %+v %v", state, edit, p, err)
			}
		}
	}
}
