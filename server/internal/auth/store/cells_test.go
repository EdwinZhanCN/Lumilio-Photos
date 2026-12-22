package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/table"
)

// fromCell runs w and holds its error to the refusal of one cell: sentinel
// joined with the *table.Refusal of (state, event) of machine (DESIGN 5.3,
// amendments 507, 508, 509).
func fromCell[T any](t *testing.T, d *catalogtest.DB, w db.Write[T], sentinel error, machine, state, event string) {
	t.Helper()
	_, err := catalogtest.Write(t, d, w)
	var r *table.Refusal
	if !errors.Is(err, sentinel) || !errors.As(err, &r) || r.Machine != machine || r.State != state || r.Event != event {
		t.Fatalf("err = %v, want %v from %s %s x %s", err, sentinel, machine, state, event)
	}
}

// The creates are stepped from `(none)` and bind the cell's state into the
// insert (amendment 507): a registration whose name a row has is refused by
// `(none)` x Register and writes nothing.
func TestRegisterIsStepped(t *testing.T) {
	d := open(t)
	register(t, d, "alex")
	fromCell(t, d, users.Register(store.Registration{Username: "alex", PasswordHash: "x", UserHandle: []byte("x")}), auth.ErrUserAlreadyExists, "user-account", "(none)", "Register")
	if n := count(t, d, "SELECT COUNT(*) FROM users"); n != 1 {
		t.Fatalf("%d users", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM users WHERE is_active = 1 AND password_change_required = 0"); n != 1 {
		t.Fatal("the account is written active")
	}
}

// Public registration makes the administrator and is closed from then on, for
// a free name and a taken one alike, and while the only account is disabled.
func TestPublicRegistrationClosesAfterTheFirstAccount(t *testing.T) {
	d := open(t)
	first := write(t, d, users.RegisterPublic(store.Registration{Username: "alex", PasswordHash: "h", UserHandle: []byte("a")}))
	if !first.BootstrapAdmin || first.User.Role != auth.RoleAdmin {
		t.Fatalf("first: %+v", first)
	}
	refused := func(name string) {
		t.Helper()
		fromCell(t, d, users.RegisterPublic(store.Registration{Username: name, PasswordHash: "x", UserHandle: []byte("x")}), auth.ErrRegistrationClosed, "user-account", "(none)", "Register")
	}
	refused("bob")
	refused("alex")
	write(t, d, func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec("UPDATE users SET is_active = 0")
		return struct{}{}, err
	})
	refused("bob")
	if n := count(t, d, "SELECT COUNT(*) FROM users"); n != 1 {
		t.Fatalf("%d users", n)
	}
}

// A token no row has is `(none)` of refresh-token-session: Refresh refuses,
// Logout refuses (ignored), ReplacedByNewSession refuses (ignored). Nothing
// is written.
func TestRefreshTokenNoneRow(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "live")
	rot := write(t, d, store.RefreshTokens{}.Refresh(store.Rotation{Presented: "nobody", Next: "n", TTL: ttl}))
	var r *table.Refusal
	if rot.Plan.Outcome != auth.RefreshUnknown || !errors.Is(rot.Plan.Err, auth.ErrTokenNotFound) || !errors.As(rot.Plan.Err, &r) || r.State != "(none)" || r.Event != "Refresh" {
		t.Fatalf("refresh of no row: %+v", rot.Plan)
	}
	ended := write(t, d, store.RefreshTokens{}.Logout("nobody"))
	if ended.Revoked != 0 || !errors.Is(ended.Plan.Err, auth.ErrTokenNotFound) || !errors.As(ended.Plan.Err, &r) || r.State != "(none)" || r.Event != "Logout" {
		t.Fatalf("logout of no row: %+v", ended)
	}
	if ok := write(t, d, store.RefreshTokens{}.Revoke("nobody")); ok {
		t.Fatal("a replaced cookie no row has revokes nothing")
	}
	if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens"); n != 1 || revoked(t, d, "live") {
		t.Fatalf("nothing written: %d rows", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens WHERE is_revoked = 0"); n != 1 {
		t.Fatal("Issue writes the row unrevoked")
	}
}

// `(none)` x Issue of security-verification names its four refusals in the
// old order (amendment 509); none writes a proof.
func TestProofIssueRefusalsInTheCellsOrder(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	req := func(mod func(*store.ProofRequest)) db.Write[store.Proof] {
		cur := read(t, d, users.ByID(u.ID))
		p := store.ProofRequest{User: u.ID, VerifiedHash: cur.PasswordHash, TokenHash: store.TokenHash("t"), Purpose: auth.PurposeTOTPSetup}
		mod(&p)
		return proofs.Issue(p)
	}
	// Each case also breaks every later check, so the order is held.
	fromCell(t, d, req(func(p *store.ProofRequest) { p.User = 999; p.VerifiedHash = "x"; p.Purpose = "x" }), auth.ErrUserNotFound, "security-verification", "(none)", "Issue")
	fromCell(t, d, req(func(p *store.ProofRequest) { p.VerifiedHash = "x"; p.Purpose = "x" }), auth.ErrInvalidCurrentSecret, "security-verification", "(none)", "Issue")
	fromCell(t, d, req(func(p *store.ProofRequest) { p.Purpose = "x" }), auth.ErrInvalidSecurityProof, "security-verification", "(none)", "Issue")
	enableTOTP(t, d, u, "s")
	fromCell(t, d, req(func(p *store.ProofRequest) {}), auth.ErrInvalidSecurityProof, "security-verification", "(none)", "Issue")
	if n := count(t, d, "SELECT COUNT(*) FROM auth_security_verifications WHERE token_hash = ?", store.TokenHash("t")); n != 0 {
		t.Fatalf("a refused issue writes no proof: %d", n)
	}
	// A proof no row has is `(none)` x ConsumeMatching.
	fromCell(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "never-issued", SecretCiphertext: []byte("s")}), auth.ErrInvalidSecurityProof, "security-verification", "(none)", "ConsumeMatching")
}

// An inactive user's setup is `(none)` x BeginSetupAgain's refusal, decided
// before the proof (amendment 509); a first setup is stepped from `(none)`,
// and a second deletes the first by its own step (amendment 507).
func TestBeginSetupIsStepped(t *testing.T) {
	d := open(t)
	admin := register(t, d, "root")
	u := register(t, d, "alex")
	proof(t, d, u, auth.PurposeTOTPSetup, "p0")
	off := false
	write(t, d, users.AdminUpdate(admin.ID, u.ID, auth.UserEdit{IsActive: &off}))
	fromCell(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "never-issued", SecretCiphertext: []byte("s")}), auth.ErrUserNotFound, "pending-totp-enrollment", "(none)", "BeginSetupAgain")
	on := true
	write(t, d, users.AdminUpdate(admin.ID, u.ID, auth.UserEdit{IsActive: &on}))
	proof(t, d, u, auth.PurposeTOTPSetup, "p1")
	write(t, d, setups.Begin(store.NewSetup{User: u.ID, SecurityToken: "p1", SecretCiphertext: []byte("s1")}))
	if n := count(t, d, "SELECT COUNT(*) FROM pending_totp_enrollments WHERE consumed_at IS NULL"); n != 1 {
		t.Fatalf("the first setup is pending: %d", n)
	}
	enableTOTP(t, d, u, "s2")
	if n := count(t, d, "SELECT COUNT(*) FROM pending_totp_enrollments"); n != 1 {
		t.Fatalf("begin again leaves only its own setup: %d", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM user_mfa_recovery_codes WHERE used_at IS NULL"); n != auth.RecoveryCodeCount {
		t.Fatalf("ReplaceSet writes ten unused codes from (none): %d", n)
	}
}

// The user-account refusals of amendments 508 and 509 at the store: a
// non-admin naming a missing user is 403 from `(none)`; a wrong current
// password is the active row's; break-glass on an active non-admin is the
// active row's.
func TestAccountRefusalsAtTheStore(t *testing.T) {
	d := open(t)
	admin := register(t, d, "root")
	bob := register(t, d, "bob")
	fromCell(t, d, users.ResetAccess(bob.ID, 999, "h"), auth.ErrInsufficientPermissions, "user-account", "(none)", "ResetAccess")
	fromCell(t, d, users.ResetAccess(admin.ID, 999, "h"), auth.ErrUserNotFound, "user-account", "(none)", "ResetAccess")
	off := false
	fromCell(t, d, users.AdminUpdate(bob.ID, 999, auth.UserEdit{IsActive: &off}), auth.ErrInsufficientPermissions, "user-account", "(none)", "AdminDisable")
	fromCell(t, d, users.AdminUpdate(admin.ID, 999, auth.UserEdit{IsActive: &off}), auth.ErrUserNotFound, "user-account", "(none)", "AdminDisable")
	fromCell(t, d, users.ChangePassword(store.PasswordChange{User: bob.ID, VerifiedHash: "stale", NewHash: "n"}), auth.ErrInvalidCurrentSecret, "user-account", "active", "OwnPasswordChange")
	fromCell(t, d, users.ChangePassword(store.PasswordChange{User: 999, VerifiedHash: "x", NewHash: "n"}), auth.ErrUserNotFound, "user-account", "(none)", "OwnPasswordChange")
	fromCell(t, d, users.BreakGlass("bob", "h"), auth.ErrBreakGlassTargetInvalid, "user-account", "active", "BreakGlassReset")
	fromCell(t, d, users.BreakGlass("nobody", "h"), auth.ErrUserNotFound, "user-account", "(none)", "BreakGlassReset")
	fromCell(t, d, users.CompleteRequiredPasswordChange(999, 0, "n"), auth.ErrInvalidPasswordChangeToken, "user-account", "(none)", "CompletePasswordChange")
	if got := read(t, d, users.ByID(bob.ID)); got.PasswordHash != bob.PasswordHash || got.State() != auth.AcctActive {
		t.Fatalf("a refusal writes nothing: %+v", got)
	}
}

// A TOTP code that matches no step of the window is `totp` x TotpCodeWrong of
// user-mfa-factors at both uses (amendment 511): at security verification it
// is answered as the proof's refusal, both sentinels matchable; at login MFA
// verify as itself. Nothing is written: no proof, no login, the last step
// unchanged.
func TestTOTPCodeWrongIsItsCell(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	enableTOTP(t, d, u, "s") // last step 100
	cur := read(t, d, users.ByID(u.ID))
	issue := store.ProofRequest{User: u.ID, VerifiedHash: cur.PasswordHash, TokenHash: store.TokenHash("wrong"), Purpose: auth.PurposeTOTPDisable, Method: "totp", TOTPStep: 101}
	fromCell(t, d, proofs.Issue(issue), auth.ErrInvalidMFACode, "user-mfa-factors", "totp", "TotpCodeWrong")
	_, err := catalogtest.Write(t, d, proofs.Issue(issue))
	if !errors.Is(err, auth.ErrInvalidSecurityProof) {
		t.Fatalf("security verification answers the proof's refusal: %v", err)
	}
	fromCell(t, d, mfa.VerifyLogin(store.LoginFactor{User: u.ID, ClaimVersion: cur.AuthVersion, Method: "totp", TOTPStep: 101}), auth.ErrInvalidMFACode, "user-mfa-factors", "totp", "TotpCodeWrong")
	if n := count(t, d, "SELECT COUNT(*) FROM auth_security_verifications WHERE token_hash = ?", store.TokenHash("wrong")); n != 0 {
		t.Fatal("a wrong code writes no proof")
	}
	if cred := read(t, d, factors.TOTP(u.ID)); cred.LastUsedStep != 100 {
		t.Fatalf("a wrong code records no step: %d", cred.LastUsedStep)
	}
	if got := read(t, d, users.ByID(u.ID)); !got.LastLogin.IsZero() {
		t.Fatal("a wrong code writes no last_login")
	}
}
