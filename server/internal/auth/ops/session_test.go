package ops_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

const password = "Judge-Pass-2026!"

func hashed(t *testing.T) string {
	t.Helper()
	h, err := ops.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestLoginAnswers(t *testing.T) {
	hash := hashed(t)
	user := func(id auth.UserID, name string, f func(*auth.User)) auth.User {
		u := activeUser(id, name)
		u.PasswordHash = hash
		if f != nil {
			f(&u)
		}
		return u
	}
	cat := &fakeCatalog{
		users: map[auth.UserID]auth.User{
			1: user(1, "plain", nil),
			2: user(2, "gone", func(u *auth.User) { u.IsActive = false }),
			3: user(3, "reset", func(u *auth.User) { u.PasswordChangeRequired = true }),
			4: user(4, "totp", nil),
		},
		totp: map[auth.UserID]store.TOTPCredential{4: {Found: true}},
	}
	svc, clk := newService(t, cat)
	dl := deadline(clk)

	for name, c := range map[string]struct {
		user, password string
		want           error
	}{
		"unknown user":   {"nobody", password, auth.ErrUserNotFound},
		"inactive user":  {"gone", password, auth.ErrUserNotFound},
		"wrong password": {"plain", "Wrong-Password-2026!", auth.ErrInvalidPassword},
		"empty password": {"plain", "", auth.ErrInvalidPassword},
	} {
		if _, err := svc.Login(dl, c.user, c.password); !errors.Is(err, c.want) {
			t.Fatalf("%s: %v, want %v", name, err, c.want)
		}
	}
	if len(cat.issued) != 0 {
		t.Fatalf("a refused login issued %d sessions", len(cat.issued))
	}

	got, err := svc.Login(dl, " PLAIN ", password)
	if err != nil || !got.Issued() || got.AccessToken == "" || got.RequiresMFA || got.User.User.LastLogin.IsZero() {
		t.Fatalf("plain login = %+v, %v", got, err)
	}
	if len(cat.issued) != 1 || cat.issued[0].Assurance != auth.AssurancePassword || cat.issued[0].TTL != time.Hour || len(cat.issued[0].Token) != 64 {
		t.Fatalf("issued = %+v", cat.issued)
	}

	got, err = svc.Login(dl, "reset", password)
	if err != nil || got.Issued() || !got.RequiresPasswordChange || got.PasswordChangeToken == "" {
		t.Fatalf("password change = %+v, %v", got, err)
	}
	got, err = svc.Login(dl, "totp", password)
	if err != nil || got.Issued() || !got.RequiresMFA || got.MFAToken == "" || len(got.MFAMethods) != 2 || got.MFAMethods[0] != "totp" || got.MFAMethods[1] != "recovery_code" {
		t.Fatalf("mfa challenge = %+v, %v", got, err)
	}
	if len(cat.issued) != 1 {
		t.Fatalf("a challenge issued a session: %+v", cat.issued)
	}
}

func TestLoginOptionsLeaveNoTrace(t *testing.T) {
	cat := &fakeCatalog{users: map[auth.UserID]auth.User{
		1: activeUser(1, "alice"),
		2: func() auth.User { u := activeUser(2, "gone"); u.IsActive = false; return u }(),
	}}
	svc, clk := newService(t, cat)
	dl := deadline(clk)
	for _, name := range []string{"alice", "gone", "nobody"} {
		got, err := svc.LoginOptions(dl, name)
		if err != nil || got != (auth.LoginOptions{Password: true}) {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
	}
	for _, bad := range []string{"", "a", "bad name!", "Trailing-"} {
		if _, err := svc.LoginOptions(dl, bad); !errors.Is(err, auth.ErrInvalidUsernameFormat) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

// mfaWorld is a user with TOTP on, a sealed secret and a challenge for them.
type mfaWorld struct {
	svc    *ops.Service
	cat    *fakeCatalog
	token  string
	secret string
	now    time.Time
}

func newMFAWorld(t *testing.T) *mfaWorld {
	t.Helper()
	cat := &fakeCatalog{users: map[auth.UserID]auth.User{7: activeUser(7, "mfa-user")}, totp: map[auth.UserID]store.TOTPCredential{}}
	svc, clk := newService(t, cat)
	sealed, err := svc.Seal(rfcSecret)
	if err != nil {
		t.Fatal(err)
	}
	cat.totp[7] = store.TOTPCredential{Found: true, SecretCiphertext: sealed}
	cat.verify = func(p store.LoginFactor) (auth.User, error) { return cat.users[p.User], nil }
	token, err := svc.MFAChallenge(cat.users[7], []string{"totp", "recovery_code"})
	if err != nil {
		t.Fatal(err)
	}
	return &mfaWorld{svc: svc, cat: cat, token: token, secret: rfcSecret, now: clk.Now()}
}

func (w *mfaWorld) code(t *testing.T) string {
	t.Helper()
	c, err := ops.TOTPCode(w.secret, w.now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (w *mfaWorld) verify(token, code, method string) (*ops.Session, error) {
	return w.svc.VerifyLoginMFA(deadline(w.svc.Clock()), token, code, method)
}

func TestMFAChallengeIsSpentOnlyBySuccess(t *testing.T) {
	w := newMFAWorld(t)
	// A wrong code spends nothing: the challenge may be tried again.
	w.cat.verify = func(store.LoginFactor) (auth.User, error) { return auth.User{}, auth.ErrInvalidMFACode }
	for i := 0; i < 3; i++ {
		if _, err := w.verify(w.token, w.code(t), "totp"); !errors.Is(err, auth.ErrInvalidMFACode) {
			t.Fatalf("store refusal: %v", err)
		}
	}
	// A code that matches no step reaches the store, which steps
	// user-mfa-factors x TotpCodeWrong in its transaction (amendment 511).
	var wrong store.LoginFactor
	w.cat.verify = func(p store.LoginFactor) (auth.User, error) {
		wrong = p
		return auth.User{}, auth.DecideTOTPUse(auth.FacTotp, p.TOTPMatched, 0, p.TOTPStep)
	}
	calls := w.cat.verified
	_, err := w.verify(w.token, "000000", "totp")
	if !errors.Is(err, auth.ErrInvalidMFACode) || w.cat.verified != calls+1 || wrong.Method != "totp" || wrong.TOTPMatched {
		t.Fatalf("wrong code: %v, factor %+v", err, wrong)
	}
	refusalOf(t, err, "user-mfa-factors", "totp", "TotpCodeWrong")
	if _, err := w.verify(w.token, "!!", "recovery_code"); !errors.Is(err, auth.ErrInvalidMFACode) {
		t.Fatalf("recovery code with no letters: %v", err)
	}

	var seen store.LoginFactor
	w.cat.verify = func(p store.LoginFactor) (auth.User, error) { seen = p; return w.cat.users[p.User], nil }
	got, err := w.verify(w.token, w.code(t), "TOTP")
	if err != nil || !got.Issued() {
		t.Fatalf("verify = %+v, %v", got, err)
	}
	if seen.User != 7 || seen.ClaimVersion != 3 || seen.Method != "totp" || seen.TOTPStep != auth.TOTPStep(w.now) || !seen.TOTPMatched {
		t.Fatalf("factor = %+v", seen)
	}
	if len(w.cat.issued) != 1 || w.cat.issued[0].Assurance != auth.AssuranceMFA {
		t.Fatalf("issued = %+v", w.cat.issued)
	}
	// The second use of the same challenge is refused whatever the code, and
	// reaches the store no more.
	calls = w.cat.verified
	if _, err := w.verify(w.token, w.code(t), "totp"); !errors.Is(err, auth.ErrInvalidMFAToken) {
		t.Fatalf("replay: %v", err)
	}
	if w.cat.verified != calls || len(w.cat.issued) != 1 {
		t.Fatalf("a replay reached the store: %d calls, %d sessions", w.cat.verified, len(w.cat.issued))
	}
}

func TestMFARecoveryCodeReachesTheStoreAsAHash(t *testing.T) {
	w := newMFAWorld(t)
	var seen store.LoginFactor
	w.cat.verify = func(p store.LoginFactor) (auth.User, error) { seen = p; return w.cat.users[p.User], nil }
	if _, err := w.verify(w.token, "abcd-efgh", "recovery_code"); err != nil {
		t.Fatal(err)
	}
	if seen.Method != "recovery_code" || seen.RecoveryHash != auth.HashRecoveryCode("ABCDEFGH") || seen.RecoveryHash == "" {
		t.Fatalf("factor = %+v", seen)
	}
}

func TestMFAChallengeRefusals(t *testing.T) {
	w := newMFAWorld(t)
	for name, c := range map[string]struct {
		token, method string
		want          error
	}{
		"garbage":                 {"not.a.token", "totp", auth.ErrInvalidMFAToken},
		"empty":                   {"", "totp", auth.ErrInvalidMFAToken},
		"method not offered":      {w.token, "passkey", auth.ErrInvalidMFACode},
		"method missing":          {w.token, "", auth.ErrInvalidMFACode},
		"a password change token": {mustToken(t, w), "totp", auth.ErrInvalidMFAToken},
	} {
		if _, err := w.verify(c.token, "123456", c.method); !errors.Is(err, c.want) {
			t.Fatalf("%s: %v, want %v", name, err, c.want)
		}
	}
	// A moved auth_version, a disabled user and an expired token end it.
	u := w.cat.users[7]
	u.AuthVersion++
	w.cat.users[7] = u
	if _, err := w.verify(w.token, w.code(t), "totp"); !errors.Is(err, auth.ErrInvalidMFAToken) {
		t.Fatalf("moved version: %v", err)
	}
	u.AuthVersion--
	u.IsActive = false
	w.cat.users[7] = u
	if _, err := w.verify(w.token, w.code(t), "totp"); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("disabled: %v", err)
	}
	u.IsActive = true
	w.cat.users[7] = u
	w.svc.Clock().(interface{ Advance(time.Duration) }).Advance(auth.LoginMFAChallengeTTL + time.Second)
	if _, err := w.verify(w.token, w.code(t), "totp"); !errors.Is(err, auth.ErrExpiredMFAToken) {
		t.Fatalf("expired: %v", err)
	}
	if w.cat.verified != 0 {
		t.Fatalf("a refused challenge reached the store %d times", w.cat.verified)
	}
}

func mustToken(t *testing.T, w *mfaWorld) string {
	t.Helper()
	tok, err := w.svc.PasswordChangeToken(w.cat.users[7])
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestFullChallengeLedgerFailsClosed(t *testing.T) {
	cat := &fakeCatalog{users: map[auth.UserID]auth.User{7: activeUser(7, "mfa-user")}, totp: map[auth.UserID]store.TOTPCredential{}}
	svc, clk := newService(t, cat)
	sealed, _ := svc.Seal(rfcSecret)
	cat.totp[7] = store.TOTPCredential{Found: true, SecretCiphertext: sealed}
	cat.verify = func(p store.LoginFactor) (auth.User, error) { return cat.users[p.User], nil }
	code, _ := ops.TOTPCode(rfcSecret, clk.Now())
	// MaxEntries is 8: eight spent challenges fill it.
	for i := 0; i < 8; i++ {
		tok, err := svc.MFAChallenge(cat.users[7], []string{"totp"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.VerifyLoginMFA(deadline(clk), tok, code, "totp"); err != nil {
			t.Fatalf("challenge %d: %v", i, err)
		}
	}
	tok, _ := svc.MFAChallenge(cat.users[7], []string{"totp"})
	before := cat.verified
	_, err := svc.VerifyLoginMFA(deadline(clk), tok, code, "totp")
	var ref problem.Refusal
	if !errors.As(err, &ref) || ref.Code != problem.AuthRateLimited || ref.RetryAfterSeconds < 1 || ref.RetryAfterSeconds > 300 {
		t.Fatalf("ninth: %v", err)
	}
	if cat.verified != before {
		t.Fatal("a refused reservation reached the store")
	}
	// Once the earliest entries have expired the ledger takes a new one.
	clk.Advance(auth.LoginMFAChallengeTTL + 2*time.Second)
	tok, _ = svc.MFAChallenge(cat.users[7], []string{"totp"})
	code, _ = ops.TOTPCode(rfcSecret, clk.Now())
	if _, err := svc.VerifyLoginMFA(deadline(clk), tok, code, "totp"); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
}

// rotated is a catalog that rotates and then cannot read the user.
type rotated struct{ fakeCatalog }

func (rotated) Refresh(wait.Deadline, store.Rotation) (store.Rotated, error) {
	return store.Rotated{Plan: auth.RefreshPlan{Outcome: auth.RefreshRotate}, User: auth.User{ID: 1}}, nil
}

func (rotated) ViewOf(wait.Deadline, auth.User) (compose.View, error) {
	return compose.View{}, wait.ErrTimeout
}

// ErrTimeout says that the credential can be presented again, which would
// revoke every session of the user once it was rotated.
func TestRefreshIsNoTimeoutOnceItRotated(t *testing.T) {
	svc, clk := newService(t, &rotated{})
	if _, err := svc.Refresh(deadline(clk), "old"); err == nil || errors.Is(err, wait.ErrTimeout) {
		t.Fatal(err)
	}
}

func TestReplaceRevokesTheOldCookieOnly(t *testing.T) {
	cat := &fakeCatalog{}
	svc, _ := newService(t, cat)
	for _, c := range []struct{ prev, issued string }{{"", "new"}, {"  ", "new"}, {"new", "new"}} {
		if err := svc.Replace(c.prev, c.issued); err != nil {
			t.Fatal(err)
		}
	}
	if len(cat.revoked) != 0 {
		t.Fatalf("revoked %v", cat.revoked)
	}
	if err := svc.Replace(" old ", "new"); err != nil || len(cat.revoked) != 1 || cat.revoked[0] != "old" {
		t.Fatalf("revoked %v, %v", cat.revoked, err)
	}
}

// Security verification with TOTP on hands a code that matches no step to
// the store with TOTPMatched false, where user-mfa-factors x TotpCodeWrong
// refuses it inside the Issue transaction; the answer is the proof's
// refusal, the factor's still matchable (amendment 511).
func TestSecurityVerifyWrongTOTPCodeIsItsCell(t *testing.T) {
	w := newMFAWorld(t)
	u := w.cat.users[7]
	u.PasswordHash = hashed(t)
	w.cat.users[7] = u
	dl := deadline(w.svc.Clock())
	in := ops.SecurityInput{CurrentPassword: password, Method: "totp", Code: "000000", Purpose: string(auth.PurposeTOTPDisable)}
	_, err := w.svc.VerifySecurity(dl, 7, in)
	if !errors.Is(err, auth.ErrInvalidSecurityProof) || !errors.Is(err, auth.ErrInvalidMFACode) {
		t.Fatalf("wrong code: %v", err)
	}
	refusalOf(t, err, "user-mfa-factors", "totp", "TotpCodeWrong")
	if len(w.cat.proofs) != 1 || w.cat.proofs[0].Method != "totp" || w.cat.proofs[0].TOTPMatched {
		t.Fatalf("the wrong code reaches the store unmatched: %+v", w.cat.proofs)
	}
	in.Code = w.code(t)
	if _, err := w.svc.VerifySecurity(dl, 7, in); err != nil {
		t.Fatalf("right code: %v", err)
	}
	if p := w.cat.proofs[1]; !p.TOTPMatched || p.TOTPStep != auth.TOTPStep(w.now) {
		t.Fatalf("right code: %+v", p)
	}
}
