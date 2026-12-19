package ops_test

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/problem"
)

// RFC 6238 appendix B: SHA-1, the secret "12345678901234567890", 8 digits; the
// six the server shows are the last six.
const rfcSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestTOTPCodes(t *testing.T) {
	for _, c := range []struct {
		at   int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1111111111, "050471"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		got, err := ops.TOTPCode(rfcSecret, time.Unix(c.at, 0))
		if err != nil || got != c.want {
			t.Fatalf("code at %d = %q, %v; want %q", c.at, got, err, c.want)
		}
	}
	if _, err := ops.TOTPCode("not base32!", epoch); err == nil {
		t.Fatal("a secret that is not base32 made a code")
	}
}

func TestTOTPStepWindow(t *testing.T) {
	now := time.Unix(1111111111, 0)
	step := auth.TOTPStep(now)
	for offset, ok := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		code, _ := ops.TOTPCode(rfcSecret, time.Unix((step+offset)*30, 0))
		got, found := ops.TOTPStep(rfcSecret, code, now)
		if found != ok || (ok && got != step+offset) {
			t.Fatalf("offset %d: step %d found %v, want found %v at %d", offset, got, found, ok, step+offset)
		}
	}
	code, _ := ops.TOTPCode(rfcSecret, now)
	if _, ok := ops.TOTPStep(rfcSecret, code[:3]+" "+code[3:], now); !ok {
		t.Fatal("a code with a space in it is read as its digits")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := ops.TOTPStep(rfcSecret, bad, now); ok {
			t.Fatalf("%q was accepted", bad)
		}
	}
}

func TestRecoverySetsAreTenDistinctCodes(t *testing.T) {
	set, err := ops.NewRecovery()
	if err != nil || len(set.Codes) != auth.RecoveryCodeCount || len(set.Hashes) != auth.RecoveryCodeCount {
		t.Fatalf("set = %+v, %v", set, err)
	}
	seen := map[string]bool{}
	for i, c := range set.Codes {
		if len(c) != 9 || c[4] != '-' || auth.HashRecoveryCode(c) != set.Hashes[i] || seen[set.Hashes[i]] {
			t.Fatalf("code %d = %q", i, c)
		}
		seen[set.Hashes[i]] = true
	}
}

func TestPasswordPolicyIsCheckedBeforeHashing(t *testing.T) {
	for _, weak := range []string{"", "short1A", "alllowercase123", "ALLUPPERCASE123", "NoDigitsHereAtAll", strings.Repeat("aA1", 30)} {
		if _, err := ops.HashPassword(weak); !errors.Is(err, auth.ErrWeakPassword) {
			t.Fatalf("%q: %v", weak, err)
		}
	}
	h, err := ops.HashPassword("Judge-Pass-2026!")
	if err != nil || !strings.HasPrefix(h, "$2") {
		t.Fatalf("hash = %q, %v", h, err)
	}
}

func TestCSRFTokenIsBoundToItsRefreshCredential(t *testing.T) {
	svc, _ := newService(t, nil)
	a, b := svc.CSRFToken("refresh-a"), svc.CSRFToken("refresh-b")
	if a == b || !strings.HasPrefix(a, "v1.") {
		t.Fatalf("tokens = %q, %q", a, b)
	}
	for name, c := range map[string]struct {
		refresh, csrf string
		want          bool
	}{
		"own":           {"refresh-a", a, true},
		"foreign":       {"refresh-a", b, false},
		"tampered":      {"refresh-a", a + "x", false},
		"no prefix":     {"refresh-a", strings.TrimPrefix(a, "v1."), false},
		"empty":         {"refresh-a", "", false},
		"empty refresh": {"", a, false},
		"not base64":    {"refresh-a", "v1.!!!", false},
	} {
		if got := svc.ValidCSRFToken(c.refresh, c.csrf); got != c.want {
			t.Fatalf("%s: %v", name, got)
		}
	}
	// The same secret gives the same proof (it survives a restart); another
	// secret gives another one.
	same, _ := newService(t, nil)
	if same.CSRFToken("refresh-a") != a {
		t.Fatal("the same secret must give the same proof (it survives a restart)")
	}
	other, _ := newServiceWithSecret(t, nil, "fedcba9876543210fedcba9876543210")
	if other.CSRFToken("refresh-a") == a || other.ValidCSRFToken("refresh-a", a) {
		t.Fatal("another secret must make another proof")
	}
	// Known answer, computed from the legacy derivation: the key is
	// sha256("csrf.refresh.binding.v1" 0x00 secret), the message
	// "lumilio.refresh.csrf.v1" 0x00 refresh (legacy: server/internal/auth/service.go:162-226).
	// A proof under any other scope (e.g. "jwt.signing.v1" gives
	// v1.am0z0f8_0GrH18eTQg3_P222vgkV3HKGZqxy4WJktSg) would not match.
	const want = "v1.TKLIAKQiLWV4BI6v3G8rmg6c8huPi2InJOVUcXGx08I"
	if a != want {
		t.Fatalf("CSRFToken(refresh-a) = %q, want the legacy %q", a, want)
	}
}

func TestAccessTokenOpensWhileCurrent(t *testing.T) {
	cat := &fakeCatalog{users: map[auth.UserID]auth.User{1: activeUser(1, "alice")}}
	svc, clk := newService(t, cat)
	tok, exp, err := svc.AccessToken(cat.users[1])
	if err != nil || !exp.Equal(epoch.Add(15*time.Minute)) {
		t.Fatalf("token: %v %v", exp, err)
	}
	if u, err := svc.Authenticate(deadline(clk), tok); err != nil || u.ID != 1 {
		t.Fatalf("authenticate: %+v, %v", u, err)
	}
	// A new auth_version, a disabled user and a pending password change end it.
	u := cat.users[1]
	u.AuthVersion++
	cat.users[1] = u
	if _, err := svc.Authenticate(deadline(clk), tok); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("stale version: %v", err)
	}
	u.AuthVersion--
	u.PasswordChangeRequired = true
	cat.users[1] = u
	if _, err := svc.Authenticate(deadline(clk), tok); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("password change pending: %v", err)
	}
	u.PasswordChangeRequired, u.IsActive = false, false
	cat.users[1] = u
	if _, err := svc.Authenticate(deadline(clk), tok); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("inactive: %v", err)
	}
	u.IsActive = true
	cat.users[1] = u
	clk.Advance(15*time.Minute + time.Second)
	if _, err := svc.Authenticate(deadline(clk), tok); err == nil {
		t.Fatal("an expired token opened")
	}
	if _, err := svc.Authenticate(deadline(clk), "not-a-token"); err == nil {
		t.Fatal("garbage opened")
	}
	// A media token is no access token and the reverse.
	media, _, err := svc.MediaToken(deadline(clk), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(deadline(clk), media); err == nil {
		t.Fatal("a media token authenticated a request")
	}
}

func TestRateLimiterLocksOutAndForgives(t *testing.T) {
	svc, _ := newService(t, nil)
	l := svc.Limiter()
	ip := netip.MustParseAddr("192.0.2.9")
	var retry int64
	for i := 1; i <= 3; i++ {
		if err := l.AllowNetwork(epoch, ops.ScopeLogin, ip); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	err := l.AllowNetwork(epoch, ops.ScopeLogin, ip)
	var ref problem.Refusal
	if !errors.As(err, &ref) || ref.Code != problem.AuthRateLimited {
		t.Fatalf("fourth attempt: %v", err)
	}
	retry = ref.RetryAfterSeconds
	if retry != 300 {
		t.Fatalf("retry after = %d", retry)
	}
	// Another scope and another address are other keys.
	if err := l.AllowNetwork(epoch, ops.ScopeRefresh, ip); err != nil {
		t.Fatalf("other scope: %v", err)
	}
	if err := l.AllowNetwork(epoch, ops.ScopeLogin, netip.MustParseAddr("192.0.2.10")); err != nil {
		t.Fatalf("other address: %v", err)
	}
	// An unresolved address is one subject: "unknown".
	for i := 0; i < 3; i++ {
		_ = l.AllowNetwork(epoch, ops.ScopeLogin, netip.Addr{})
	}
	if err := l.AllowNetwork(epoch, ops.ScopeLogin, netip.Addr{}); err == nil {
		t.Fatal("the unknown address was not limited")
	}
	if err := l.AllowNetwork(epoch.Add(5*time.Minute+time.Second), ops.ScopeLogin, ip); err != nil {
		t.Fatalf("after the lockout: %v", err)
	}

	// A username is compared without case and space; a success forgets it.
	now := epoch.Add(time.Hour)
	if err := l.AllowUsername(now, ops.ScopeLogin, "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := l.AllowUsername(now, ops.ScopeLogin, " alice "); err != nil {
		t.Fatal(err)
	}
	if err := l.AllowUsername(now, ops.ScopeLogin, "ALICE"); err == nil {
		t.Fatal("the third attempt of the same subject was admitted")
	}
	if err := l.AllowUsername(now, ops.ScopeLogin, "bob"); err != nil {
		t.Fatalf("other subject: %v", err)
	}
	l.ResetUsername(ops.ScopeLogin, "alice")
	if err := l.AllowUsername(now, ops.ScopeLogin, "alice"); err != nil {
		t.Fatalf("after a success: %v", err)
	}
	// The username and credential dimensions are not one key.
	if err := l.AllowCredential(now, ops.ScopeLogin, "alice"); err != nil {
		t.Fatalf("credential dimension: %v", err)
	}
}

func TestChallengesAreSingleUse(t *testing.T) {
	c := ops.NewChallenges(2)
	exp := epoch.Add(5 * time.Minute)
	if err := c.Reserve("a", exp, epoch); err != nil {
		t.Fatal(err)
	}
	if err := c.Reserve("a", exp, epoch); !errors.Is(err, ops.ErrChallengeSpent) {
		t.Fatalf("second spend: %v", err)
	}
	if err := c.Release("a"); err != nil {
		t.Fatal(err)
	}
	if err := c.Reserve("a", exp, epoch); err != nil {
		t.Fatalf("after a release: %v", err)
	}
	if err := c.Reserve("b", exp.Add(time.Minute), epoch); err != nil {
		t.Fatal(err)
	}
	// Full of unexpired entries: refused, with the time until the earliest ends.
	err := c.Reserve("c", exp, epoch)
	var ref problem.Refusal
	if !errors.As(err, &ref) || ref.Code != problem.AuthRateLimited || ref.RetryAfterSeconds != 300 {
		t.Fatalf("full ledger: %v", err)
	}
	// An entry is dropped by the first spend after it expired.
	if err := c.Reserve("c", exp.Add(2*time.Minute), exp.Add(time.Second)); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
}

func TestPasskeysNeedASecureDomainOrigin(t *testing.T) {
	svc, _ := newService(t, nil)
	for origin, want := range map[string]bool{
		"https://photos.example.com":      true,
		"https://photos.example.com:8443": true,
		"http://localhost:6680":           true,
		"https://localhost":               true,
		"https://203.0.113.10":            false,
		"https://[2001:db8::1]":           false,
		"http://photos.example.com":       false,
		"http://192.0.2.1":                false,
		"ftp://photos.example.com":        false,
		"not an origin":                   false,
	} {
		got, err := svc.RelyingPartyOrigin(origin)
		if (err == nil) != want {
			t.Fatalf("%s: %q, %v; want ok %v", origin, got, err, want)
		}
		if err != nil && !errors.Is(err, auth.ErrPasskeyNotConfigured) {
			t.Fatalf("%s: %v", origin, err)
		}
	}
	// Passkeys disabled: no origin is capable.
	off := authConfig()
	off.Passkey.Enabled = false
	svc2, err := ops.New(ops.Config{Clock: svc.Clock(), Auth: off, Secret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.RelyingPartyOrigin("https://photos.example.com"); !errors.Is(err, auth.ErrPasskeyNotConfigured) {
		t.Fatalf("disabled: %v", err)
	}
}

func TestNewRefusesWhatTheOldServerRefused(t *testing.T) {
	good := ops.Config{Clock: clock.NewFake(epoch), Auth: authConfig(), Secret: "s"}
	if _, err := ops.New(good); err != nil {
		t.Fatal(err)
	}
	noSecret := good
	noSecret.Secret = " "
	noName := good
	noName.Auth.Passkey.Name = " "
	noAttempts := good
	noAttempts.Auth.RateLimit.IPAttempts = 0
	noLockout := good
	noLockout.Auth.RateLimit.Lockout = 0
	for name, c := range map[string]ops.Config{"no secret": noSecret, "passkey without a name": noName, "no attempts": noAttempts, "no lockout": noLockout} {
		if _, err := ops.New(c); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
	// A disabled passkey needs no name.
	off := good
	off.Auth.Passkey = config.PasskeyConfig{}
	if _, err := ops.New(off); err != nil {
		t.Fatal(err)
	}
}
