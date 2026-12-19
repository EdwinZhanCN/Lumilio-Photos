package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// readOnlyCatalog is the production Catalog over a real catalog with no
// writer, reduced to its two user reads: every other method is the embedded
// nil interface's and panics, so an operation that writes, or reads anything
// else, fails the test. It counts the reads.
type readOnlyCatalog struct {
	ops.Catalog
	live      ops.Catalog
	byID, on  int
	onReaders []*catalog.Reader
}

func (c *readOnlyCatalog) UserByID(dl wait.Deadline, id auth.UserID) (store.Found, error) {
	c.byID++
	return c.live.UserByID(dl, id)
}

func (c *readOnlyCatalog) UserOn(r *catalog.Reader, dl wait.Deadline, id auth.UserID) (store.Found, error) {
	c.on++
	c.onReaders = append(c.onReaders, r)
	return c.live.UserOn(r, dl, id)
}

// mediaWorld is a real catalog with the bootstrap administrator and bob, a
// plain user, and the auth service over it.
type mediaWorld struct {
	t          *testing.T
	d          *catalogtest.DB
	admin, bob auth.User
	cat        *readOnlyCatalog
	svc        *ops.Service
	clk        *clock.Fake
}

func newMediaWorld(t *testing.T) *mediaWorld {
	t.Helper()
	d := catalogtest.Open(t, store.Schema)
	reg := func(name string) auth.User {
		r, err := catalogtest.Write(t, d, store.Users{}.Register(store.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User
	}
	w := &mediaWorld{t: t, d: d}
	w.admin, w.bob = reg("admin"), reg("bob")
	if w.admin.Role != auth.RoleAdmin || w.bob.Role != auth.RoleUser {
		t.Fatalf("roles: admin %q, bob %q", w.admin.Role, w.bob.Role)
	}
	w.cat = &readOnlyCatalog{live: ops.NewCatalog(d.Reader(), nil)}
	w.svc, w.clk = newService(t, w.cat)
	return w
}

// edit is the administrator's PATCH of bob: store.Users.AdminUpdate, which is
// AdminUpdateTx in a transaction of its own.
func (w *mediaWorld) edit(e auth.UserEdit) auth.User {
	w.t.Helper()
	u, err := catalogtest.Write(w.t, w.d, store.Users{}.AdminUpdate(w.admin.ID, w.bob.ID, e))
	if err != nil {
		w.t.Fatalf("admin update: %v", err)
	}
	return u
}

func (w *mediaWorld) mint() string {
	w.t.Helper()
	tok, _, err := w.svc.MediaToken(deadline(w.clk), w.bob.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return tok
}

func (w *mediaWorld) check(tok string) (ops.MediaClaims, error) {
	return w.svc.CheckMediaToken(w.d.Reader(), deadline(w.clk), tok)
}

func role(r auth.Role) *auth.Role { return &r }

// A token minted for an administrator, then demoted, checks as a user: the
// row's role, not the signed one (amendment 567).
func TestCheckMediaTokenAfterDemotionOnTheCatalog(t *testing.T) {
	w := newMediaWorld(t)
	w.edit(auth.UserEdit{Role: role(auth.RoleAdmin)})
	tok := w.mint()
	if got, err := w.check(tok); err != nil || !got.Admin() {
		t.Fatalf("before the demotion: %+v, %v", got, err)
	}
	if u := w.edit(auth.UserEdit{Role: role(auth.RoleUser)}); u.Role != auth.RoleUser {
		t.Fatalf("demotion wrote role %q", u.Role)
	}
	got, err := w.check(tok)
	if err != nil {
		t.Fatalf("after the demotion: %v (a role change does not advance auth_version)", err)
	}
	if got.Admin() || got.User != w.bob.ID {
		t.Errorf("claims = %+v, want bob without the admin right", got)
	}
	if sc := got.Scope(); sc != owner.Of(w.bob.ID) {
		t.Errorf("scope = %v, want %v", sc, owner.Of(w.bob.ID))
	}
}

// A token minted for a user, then promoted, checks as an administrator.
func TestCheckMediaTokenAfterPromotionOnTheCatalog(t *testing.T) {
	w := newMediaWorld(t)
	tok := w.mint()
	if got, err := w.check(tok); err != nil || got.Admin() {
		t.Fatalf("before the promotion: %+v, %v", got, err)
	}
	w.edit(auth.UserEdit{Role: role(auth.RoleAdmin)})
	got, err := w.check(tok)
	if err != nil || !got.Admin() || !got.Scope().IsEveryone() {
		t.Errorf("after the promotion: %+v, %v", got, err)
	}
}

// A deactivation still refuses a live token.
func TestCheckMediaTokenAfterDeactivationOnTheCatalog(t *testing.T) {
	w := newMediaWorld(t)
	tok := w.mint()
	off := false
	w.edit(auth.UserEdit{IsActive: &off})
	if got, err := w.check(tok); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("deactivated: %+v, %v, want ErrInvalidToken", got, err)
	}
}

// The check makes one user read, on the reader it is handed, and nothing else:
// the Catalog has no writer and panics on any other method; the row is as it
// was.
func TestCheckMediaTokenReadsOneUserAndWritesNothing(t *testing.T) {
	w := newMediaWorld(t)
	tok := w.mint()
	before, err := catalogtest.Read(t, w.d, store.Users{}.Lookup(w.bob.ID))
	if err != nil {
		t.Fatal(err)
	}
	w.cat.byID, w.cat.on, w.cat.onReaders = 0, 0, nil
	r := w.d.Reader()
	if _, err := w.svc.CheckMediaToken(r, deadline(w.clk), tok); err != nil {
		t.Fatal(err)
	}
	if w.cat.on != 1 || w.cat.byID != 0 {
		t.Errorf("reads: UserOn %d, UserByID %d, want 1 and 0", w.cat.on, w.cat.byID)
	}
	if len(w.cat.onReaders) != 1 || w.cat.onReaders[0] != r {
		t.Errorf("UserOn saw %v, want the reader passed in", w.cat.onReaders)
	}
	after, err := catalogtest.Read(t, w.d, store.Users{}.Lookup(w.bob.ID))
	if err != nil {
		t.Fatal(err)
	}
	if after.User.UpdatedAt != before.User.UpdatedAt || after.User.AuthVersion != before.User.AuthVersion ||
		after.User.LastLogin != before.User.LastLogin {
		t.Errorf("row changed: %+v -> %+v", before.User, after.User)
	}
}
