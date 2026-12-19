package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
)

func TestRegisterFirstIsAdmin(t *testing.T) {
	d := open(t)
	first := write(t, d, users.Register(store.Registration{Username: "alex", PasswordHash: "h1", UserHandle: []byte("a")}))
	if !first.BootstrapAdmin || first.User.Role != auth.RoleAdmin || !first.User.IsActive || first.User.PasswordChangeRequired || first.User.AuthVersion != 0 {
		t.Fatalf("first: %+v", first)
	}
	if first.User.DisplayName != "alex" || first.User.CreatedAt != epoch || !first.User.LastLogin.IsZero() || first.User.State() != auth.AcctActive {
		t.Fatalf("defaults: %+v", first.User)
	}
	second := write(t, d, users.Register(store.Registration{Username: "bob", PasswordHash: "h2", UserHandle: []byte("b")}))
	if second.BootstrapAdmin || second.User.Role != auth.RoleUser || second.User.ID == first.User.ID {
		t.Fatalf("second: %+v", second)
	}
	writeErr(t, d, users.Register(store.Registration{Username: "alex", PasswordHash: "x", UserHandle: []byte("c")}), auth.ErrUserAlreadyExists)
	if n := read(t, d, users.Count()); n != 2 {
		t.Fatalf("a refused registration changes nothing: %d users", n)
	}
}

func TestUserReads(t *testing.T) {
	d := open(t)
	a := register(t, d, "alex")
	d.SetNow(epoch.Add(time.Hour))
	b := register(t, d, "bob")
	if got := read(t, d, users.ByID(b.ID)); got.Username != "bob" || string(got.WebAuthnHandle) != "handle-bob" {
		t.Fatalf("%+v", got)
	}
	if _, err := catalogtestRead(t, d, users.ByID(999)); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("missing user: %v", err)
	}
	if f := read(t, d, users.ByUsername("  ALEX ")); !f.Found || f.User.ID != a.ID {
		t.Fatalf("lookup form: %+v", f)
	}
	if f := read(t, d, users.ByUsername("nobody")); f.Found {
		t.Fatal("found nobody")
	}
	if f := read(t, d, users.Lookup(999)); f.Found {
		t.Fatal("lookup of a missing id")
	}
	page := read(t, d, users.List(1, 0))
	if page.Total != 2 || len(page.Users) != 1 || page.Users[0].ID != b.ID {
		t.Fatalf("newest first: %+v", page)
	}
	page = read(t, d, users.List(10, 1))
	if len(page.Users) != 1 || page.Users[0].ID != a.ID {
		t.Fatalf("offset: %+v", page)
	}
	if f := read(t, d, users.OldestActiveAdmin()); !f.Found || f.User.ID != a.ID {
		t.Fatalf("oldest admin: %+v", f)
	}
}

func TestRecordLoginAndDisplayName(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	d.SetNow(epoch.Add(time.Minute))
	got := write(t, d, users.RecordLogin(u.ID))
	if !got.LastLogin.Equal(epoch.Add(time.Minute)) || got.UpdatedAt != got.LastLogin || got.AuthVersion != u.AuthVersion {
		t.Fatalf("%+v", got)
	}
	got = write(t, d, users.UpdateDisplayName(u.ID, "Alex C"))
	if got.DisplayName != "Alex C" {
		t.Fatalf("%+v", got)
	}
	writeErr(t, d, users.UpdateDisplayName(999, "x"), auth.ErrUserNotFound)
	writeErr(t, d, users.RecordLogin(999), auth.ErrUserNotFound)
}

func TestAdminUpdate(t *testing.T) {
	d := open(t)
	admin := register(t, d, "alex")
	bob := register(t, d, "bob")
	edit := func(e auth.UserEdit) auth.User { return write(t, d, users.AdminUpdate(admin.ID, bob.ID, e)) }
	off := false
	got := edit(auth.UserEdit{IsActive: &off, DisplayName: ptr("Bobby")})
	if got.IsActive || got.DisplayName != "Bobby" || got.State() != auth.AcctDisabled {
		t.Fatalf("%+v", got)
	}
	on, role := true, auth.RoleAdmin
	got = edit(auth.UserEdit{IsActive: &on, Role: &role, Username: ptr("Robert")})
	if !got.IsActive || got.Role != auth.RoleAdmin || got.Username != "robert" {
		t.Fatalf("%+v", got)
	}
	// A second admin now exists, so the first can be demoted, and then the
	// one left cannot be disabled or demoted by itself.
	user := auth.RoleUser
	write(t, d, users.AdminUpdate(bob.ID, admin.ID, auth.UserEdit{Role: &user}))
	writeErr(t, d, users.AdminUpdate(bob.ID, bob.ID, auth.UserEdit{IsActive: &off}), auth.ErrCannotDisableLastAdmin)
	writeErr(t, d, users.AdminUpdate(bob.ID, bob.ID, auth.UserEdit{Role: &user}), auth.ErrCannotDisableLastAdmin)
	if u := read(t, d, users.ByID(bob.ID)); !u.IsActive || u.Role != auth.RoleAdmin {
		t.Fatalf("a refused PATCH changes nothing: %+v", u)
	}
	writeErr(t, d, users.AdminUpdate(admin.ID, bob.ID, auth.UserEdit{}), auth.ErrInsufficientPermissions)
	writeErr(t, d, users.AdminUpdate(bob.ID, 999, auth.UserEdit{}), auth.ErrUserNotFound)
	writeErr(t, d, users.AdminUpdate(bob.ID, admin.ID, auth.UserEdit{Username: ptr("robert")}), auth.ErrUserAlreadyExists)
	writeErr(t, d, users.AdminUpdate(bob.ID, admin.ID, auth.UserEdit{Username: ptr("x")}), auth.ErrInvalidUsernameFormat)

	// The avatar's refusal is decided before the username is found taken, and
	// the row stays as it was (amendment 456).
	errAvatar := errors.New("avatar refused")
	writeErr(t, d, users.AdminUpdate(bob.ID, admin.ID, auth.UserEdit{Username: ptr("robert"), AvatarRefusal: errAvatar}), errAvatar)
	if u := read(t, d, users.ByID(admin.ID)); u.Username != "alex" {
		t.Fatalf("a refused PATCH changes nothing: %+v", u)
	}
}

func ptr[T any](v T) *T { return &v }

func TestChangePasswordRevokesSessions(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "t1")
	issue(t, d, u, "t2")
	writeErr(t, d, users.ChangePassword(store.PasswordChange{User: u.ID, VerifiedHash: "stale", NewHash: "new"}), auth.ErrInvalidCurrentSecret)
	if revoked(t, d, "t1") {
		t.Fatal("a refused change revokes nothing")
	}
	got := write(t, d, users.ChangePassword(store.PasswordChange{User: u.ID, VerifiedHash: "hash-alex", NewHash: "new"}))
	if got.PasswordHash != "new" || got.AuthVersion != 1 || got.PasswordChangeRequired {
		t.Fatalf("%+v", got)
	}
	if !revoked(t, d, "t1") || !revoked(t, d, "t2") {
		t.Fatal("every session of the user is revoked")
	}
	writeErr(t, d, users.ChangePassword(store.PasswordChange{User: 999, VerifiedHash: "x", NewHash: "y"}), auth.ErrUserNotFound)
}

func TestResetAccessAndCompleteChange(t *testing.T) {
	d := open(t)
	admin := register(t, d, "alex")
	bob := register(t, d, "bob")
	issue(t, d, bob, "bobtoken")
	other := issue(t, d, admin, "admintoken")
	_ = other
	// bob has every factor
	enableTOTP(t, d, bob, "secret")
	res := write(t, d, users.ResetAccess(admin.ID, bob.ID, "temp-hash"))
	if res.After.State() != auth.AcctActivePwchange || res.After.AuthVersion != bob.AuthVersion+2 || res.After.PasswordHash != "temp-hash" || !res.ClearedPasskeys || !res.ClearedTOTP {
		t.Fatalf("%+v", res)
	}
	if st := read(t, d, store.Factors{}.Status(bob.ID)); st.TOTPEnabled || st.PasskeyCount != 0 || st.RecoveryCodesRemaining != 0 {
		t.Fatalf("factors survive a reset: %+v", st)
	}
	if !revoked(t, d, "bobtoken") || revoked(t, d, "admintoken") {
		t.Fatal("only the target's sessions are revoked")
	}
	writeErr(t, d, users.ResetAccess(bob.ID, admin.ID, "x"), auth.ErrInsufficientPermissions)
	writeErr(t, d, users.ResetAccess(admin.ID, 999, "x"), auth.ErrUserNotFound)

	// The token of the login carried the version at that time.
	writeErr(t, d, users.CompleteRequiredPasswordChange(bob.ID, res.After.AuthVersion-1, "mine"), auth.ErrInvalidPasswordChangeToken)
	done := write(t, d, users.CompleteRequiredPasswordChange(bob.ID, res.After.AuthVersion, "mine"))
	if done.PasswordChangeRequired || done.PasswordHash != "mine" || done.AuthVersion != res.After.AuthVersion+1 || done.State() != auth.AcctActive {
		t.Fatalf("%+v", done)
	}
	writeErr(t, d, users.CompleteRequiredPasswordChange(bob.ID, res.After.AuthVersion, "again"), auth.ErrInvalidPasswordChangeToken)
	if u := read(t, d, users.ByID(bob.ID)); u.PasswordHash != "mine" {
		t.Fatal("a replayed token changes nothing")
	}
}

func TestCompleteChangeRefusedForDisabledAccount(t *testing.T) {
	d := open(t)
	admin := register(t, d, "alex")
	bob := register(t, d, "bob")
	res := write(t, d, users.ResetAccess(admin.ID, bob.ID, "temp"))
	off := false
	write(t, d, users.AdminUpdate(admin.ID, bob.ID, auth.UserEdit{IsActive: &off}))
	if u := read(t, d, users.ByID(bob.ID)); u.State() != auth.AcctDisabledPwchange {
		t.Fatalf("%s", u.State())
	}
	writeErr(t, d, users.CompleteRequiredPasswordChange(bob.ID, res.After.AuthVersion, "mine"), auth.ErrInvalidPasswordChangeToken)
}

func TestBreakGlass(t *testing.T) {
	d := open(t)
	admin := register(t, d, "alex")
	bob := register(t, d, "bob")
	writeErr(t, d, users.BreakGlass("bob", "x"), auth.ErrBreakGlassTargetInvalid)
	writeErr(t, d, users.BreakGlass("nobody", "x"), auth.ErrUserNotFound)
	res := write(t, d, users.BreakGlass("", "temp"))
	if res.Before.ID != admin.ID || res.After.State() != auth.AcctActivePwchange || res.Before.PasswordChangeRequired {
		t.Fatalf("no name targets the oldest active admin: %+v", res)
	}
	// A flagged admin is still an active admin: reset again by name.
	again := write(t, d, users.BreakGlass(" ALEX ", "temp2"))
	if again.After.PasswordHash != "temp2" {
		t.Fatalf("%+v", again)
	}
	off := false
	role := auth.RoleAdmin
	write(t, d, users.AdminUpdate(admin.ID, bob.ID, auth.UserEdit{Role: &role}))
	write(t, d, users.AdminUpdate(bob.ID, admin.ID, auth.UserEdit{IsActive: &off}))
	writeErr(t, d, users.BreakGlass("alex", "x"), auth.ErrBreakGlassTargetInvalid)
	if got := write(t, d, users.BreakGlass("", "t")); got.Before.ID != bob.ID {
		t.Fatalf("the oldest active admin skips a disabled one: %+v", got.Before)
	}
}
