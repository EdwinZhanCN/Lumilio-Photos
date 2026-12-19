package ops_test

import (
	"fmt"
	"log/slog"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeCatalog answers the reads and writes a test sets; every method it does
// not set is the embedded nil interface's, which panics, so a test names every
// call its operation makes.
type fakeCatalog struct {
	ops.Catalog
	users    map[auth.UserID]auth.User
	totp     map[auth.UserID]store.TOTPCredential
	issued   []store.Issue
	revoked  []string
	verify   func(store.LoginFactor) (auth.User, error)
	verified int
	proofs   []store.ProofRequest

	// UserOn records the reader it is given; userOnErr is its answer when set.
	userOnReaders []*catalog.Reader
	userOnErr     error
}

func (f *fakeCatalog) UserOn(r *catalog.Reader, _ wait.Deadline, id auth.UserID) (store.Found, error) {
	f.userOnReaders = append(f.userOnReaders, r)
	if f.userOnErr != nil {
		return store.Found{}, f.userOnErr
	}
	u, ok := f.users[id]
	return store.Found{User: u, Found: ok}, nil
}

func (f *fakeCatalog) UserByID(_ wait.Deadline, id auth.UserID) (store.Found, error) {
	u, ok := f.users[id]
	return store.Found{User: u, Found: ok}, nil
}

func (f *fakeCatalog) UserByName(_ wait.Deadline, name string) (store.Found, error) {
	for _, u := range f.users {
		if u.Username == auth.LookupUsername(name) {
			return store.Found{User: u, Found: true}, nil
		}
	}
	return store.Found{}, nil
}

func (f *fakeCatalog) TOTP(_ wait.Deadline, id auth.UserID) (store.TOTPCredential, error) {
	return f.totp[id], nil
}

func (f *fakeCatalog) MFAFacts(_ wait.Deadline, id auth.UserID) (auth.MFAFacts, error) {
	return auth.MFAFacts{TOTPEnabled: f.totp[id].Found, RecoveryCodesRemaining: 10 * b2i(f.totp[id].Found)}, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (f *fakeCatalog) VerifyLogin(_ wait.Deadline, p store.LoginFactor) (auth.User, error) {
	f.verified++
	return f.verify(p)
}

// IssueProof records the request and answers the factor's refusal as the
// store does for a code that matched no step (amendment 511).
func (f *fakeCatalog) IssueProof(_ wait.Deadline, p store.ProofRequest) (store.Proof, error) {
	f.proofs = append(f.proofs, p)
	if p.Method == auth.MethodTOTP && !p.TOTPMatched {
		return store.Proof{}, fmt.Errorf("%w: %w", auth.ErrInvalidSecurityProof, auth.DecideTOTPUse(auth.FacTotp, false, 0, p.TOTPStep))
	}
	return store.Proof{ExpiresAt: epoch.Add(auth.SecurityVerificationTTL)}, nil
}

func (f *fakeCatalog) RecordLogin(_ wait.Deadline, id auth.UserID) (auth.User, error) {
	u := f.users[id]
	u.LastLogin = epoch
	return u, nil
}

func (f *fakeCatalog) IssueToken(_ wait.Deadline, p store.Issue) (auth.TokenRow, error) {
	f.issued = append(f.issued, p)
	return auth.TokenRow{UserID: p.User}, nil
}

func (f *fakeCatalog) ViewOf(_ wait.Deadline, u auth.User) (compose.View, error) {
	return compose.View{User: u}, nil
}

func (f *fakeCatalog) RevokeToken(_ wait.Deadline, token string) (bool, error) {
	f.revoked = append(f.revoked, token)
	return true, nil
}

func rateConfig() config.AuthRateLimitConfig {
	return config.AuthRateLimitConfig{IPAttempts: 3, SubjectAttempts: 2, Window: time.Minute, Lockout: 5 * time.Minute, MaxEntries: 8}
}

func authConfig() config.AuthConfig {
	return config.AuthConfig{
		AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: time.Hour, MediaTokenTTL: 10 * time.Minute,
		Passkey: config.PasskeyConfig{Enabled: true, Name: "Lumilio Photos"}, RateLimit: rateConfig(),
	}
}

// newService is a service on a fake clock and a fake catalog.
func newService(t *testing.T, cat ops.Catalog) (*ops.Service, *clock.Fake) {
	t.Helper()
	return newServiceWithSecret(t, cat, "0123456789abcdef0123456789abcdef")
}

func newServiceWithSecret(t *testing.T, cat ops.Catalog, secret string) (*ops.Service, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(epoch)
	svc, err := ops.New(ops.Config{
		Catalog: cat, Clock: clk, Auth: authConfig(), Secret: secret,
		Origin: auth.OriginConfig{PasskeyEnabled: true, Normalize: config.NormalizeOrigin},
		Log:    slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, clk
}

func deadline(clk clock.Clock) wait.Deadline { return wait.ReadSnapshot.Start(clk) }

func activeUser(id auth.UserID, name string) auth.User {
	return auth.User{ID: id, Username: name, Role: auth.RoleUser, IsActive: true, AuthVersion: 3, PasswordHash: "hash"}
}
