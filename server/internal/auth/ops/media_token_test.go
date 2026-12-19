package ops_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
)

// mintMedia is a media token of user 1 made while the fake row is as given.
func mintMedia(t *testing.T, role auth.Role) (*ops.Service, *clock.Fake, *fakeCatalog, string) {
	t.Helper()
	u := activeUser(1, "alice")
	u.Role = role
	cat := &fakeCatalog{users: map[auth.UserID]auth.User{1: u}}
	svc, clk := newService(t, cat)
	tok, _, err := svc.MediaToken(deadline(clk), 1)
	if err != nil {
		t.Fatal(err)
	}
	return svc, clk, cat, tok
}

func TestCheckMediaTokenAnswersTheClaimsOnTheGivenReader(t *testing.T) {
	svc, clk, cat, tok := mintMedia(t, auth.RoleUser)
	r := &catalog.Reader{}
	got, err := svc.CheckMediaToken(r, deadline(clk), tok)
	if err != nil {
		t.Fatal(err)
	}
	if got.User != 1 || got.Role != auth.RoleUser {
		t.Errorf("claims = %+v", got)
	}
	if len(cat.userOnReaders) != 1 || cat.userOnReaders[0] != r {
		t.Errorf("UserOn saw %v, want the reader passed in", cat.userOnReaders)
	}
}

// The role is the row's at the check, not the one signed into the token
// (amendment 567): a demotion or a promotion holds on a live token at once.
func TestCheckMediaTokenAnswersTheRowsRole(t *testing.T) {
	svc, clk, cat, tok := mintMedia(t, auth.RoleAdmin)
	u := cat.users[1]
	u.Role = auth.RoleUser
	cat.users[1] = u
	got, err := svc.CheckMediaToken(nil, deadline(clk), tok)
	if err != nil || got.Admin() || got.Role != auth.RoleUser {
		t.Errorf("demoted after minting as admin: %+v, %v", got, err)
	}

	svc, clk, cat, tok = mintMedia(t, auth.RoleUser)
	u = cat.users[1]
	u.Role = auth.RoleAdmin
	cat.users[1] = u
	got, err = svc.CheckMediaToken(nil, deadline(clk), tok)
	if err != nil || !got.Admin() || got.Role != auth.RoleAdmin {
		t.Errorf("promoted after minting as user: %+v, %v", got, err)
	}
}

func TestCheckMediaTokenRefusals(t *testing.T) {
	change := func(f func(*auth.User)) func(*testing.T, *fakeCatalog, *clock.Fake, *ops.Service, string) string {
		return func(_ *testing.T, cat *fakeCatalog, _ *clock.Fake, _ *ops.Service, tok string) string {
			u := cat.users[1]
			f(&u)
			cat.users[1] = u
			return tok
		}
	}
	for name, mutate := range map[string]func(*testing.T, *fakeCatalog, *clock.Fake, *ops.Service, string) string{
		"inactive":        change(func(u *auth.User) { u.IsActive = false }),
		"password change": change(func(u *auth.User) { u.PasswordChangeRequired = true }),
		"auth version":    change(func(u *auth.User) { u.AuthVersion++ }),
		"unknown user": func(_ *testing.T, cat *fakeCatalog, _ *clock.Fake, _ *ops.Service, tok string) string {
			delete(cat.users, 1)
			return tok
		},
		"read error": func(_ *testing.T, cat *fakeCatalog, _ *clock.Fake, _ *ops.Service, tok string) string {
			cat.userOnErr = errors.New("disk on fire")
			return tok
		},
		"expired": func(_ *testing.T, _ *fakeCatalog, clk *clock.Fake, _ *ops.Service, tok string) string {
			clk.Advance(authConfig().MediaTokenTTL + time.Second)
			return tok
		},
		"access token": func(t *testing.T, cat *fakeCatalog, _ *clock.Fake, svc *ops.Service, _ string) string {
			tok, _, err := svc.AccessToken(cat.users[1])
			if err != nil {
				t.Fatal(err)
			}
			return tok
		},
		"garbage": func(*testing.T, *fakeCatalog, *clock.Fake, *ops.Service, string) string { return "not-a-token" },
		"empty":   func(*testing.T, *fakeCatalog, *clock.Fake, *ops.Service, string) string { return "" },
	} {
		t.Run(name, func(t *testing.T) {
			svc, clk, cat, tok := mintMedia(t, auth.RoleUser)
			tok = mutate(t, cat, clk, svc, tok)
			if _, err := svc.CheckMediaToken(nil, deadline(clk), tok); !errors.Is(err, auth.ErrInvalidToken) {
				t.Errorf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestCheckMediaTokenRefusesOtherKeysAndScopes(t *testing.T) {
	_, clk, _, tok := mintMedia(t, auth.RoleUser)
	other, _ := newServiceWithSecret(t, &fakeCatalog{users: map[auth.UserID]auth.User{1: activeUser(1, "alice")}}, "fedcba9876543210fedcba9876543210")
	if _, err := other.CheckMediaToken(nil, deadline(clk), tok); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("token of another key: %v", err)
	}
	svc, _, cat, _ := mintMedia(t, auth.RoleUser)
	wrong, err := svc.MediaTokenWithScope(cat.users[1], "download")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CheckMediaToken(nil, deadline(clk), wrong); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("media-key token of another scope: %v", err)
	}
	pw, err := svc.PasswordChangeToken(cat.users[1])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CheckMediaToken(nil, deadline(clk), pw); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("password-change token: %v", err)
	}
}

func TestMediaClaimsScope(t *testing.T) {
	if !(ops.MediaClaims{User: 4, Role: auth.RoleAdmin}).Scope().IsEveryone() {
		t.Error("an admin claim is not everyone")
	}
	if !(ops.MediaClaims{User: 4, Role: "Admin"}).Admin() {
		t.Error("the role is read as legacy IsAdminRole does")
	}
	if got := (ops.MediaClaims{User: 4, Role: auth.RoleUser}).Scope(); got != owner.Of(4) {
		t.Errorf("a user claim's scope = %v", got)
	}
}
