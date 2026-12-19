package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	authops "lumilio.dev/server/internal/auth/ops"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work"
)

// The live UserOn of auth-svc reads on the reader it is handed (amendment 474,
// DESIGN 9.3), not on the one its Catalog was built with.
func TestLiveUserOnReadsOnTheGivenReader(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	open := func() *catalog.Catalog {
		cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
			Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
		})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
		return cat
	}
	with, without := open(), open()
	reg, err := catalog.Transact(with.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.Register(authstore.Registration{
		Username: "alice", PasswordHash: "h", UserHandle: []byte("handle"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	c := authops.NewCatalog(without.Reader, without.Writer)
	dl := wait.ReadSnapshot.Start(clk)
	if got, err := c.UserOn(with.Reader, dl, reg.User.ID); err != nil || !got.Found {
		t.Errorf("on the reader that has the user: %+v, %v", got, err)
	}
	if got, err := c.UserOn(without.Reader, dl, reg.User.ID); err != nil || got.Found {
		t.Errorf("on the reader that has not: %+v, %v", got, err)
	}
}

// A real session token on an OptionalUser route whose handler calls
// RequirePrincipal (GET /api/v1/locations/clusters, place): before its expiry it
// signs the caller in (200); after it, on the generation's fake clock, the gate
// cannot verify it, leaves the caller anonymous, and the handler answers the
// old httpx.RequirePrincipal refusal, 401 auth/authentication-required, not
// the User guard's auth/session-expired (amendment 567, DESIGN 9.2).
func TestExpiredSessionOnARequirePrincipalRouteIsAuthenticationRequired(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(dir, "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	g := &Gen{
		Config: testConfig(t, dir), Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk)}),
	}
	if err := wireAuth(g); err != nil {
		t.Fatal(err)
	}
	if err := wirePlace(g); err != nil {
		t.Fatal(err)
	}
	svc, err := Provided[*authops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := svc.Register(wait.WriteForeground.Start(clk), "alice", "Correct-Horse-7")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	var regs []httpapi.Registration
	for _, r := range g.registrations {
		regs = append(regs, r.register)
	}
	deps := g.gate
	deps.Ready = func(wait.Deadline) (bool, error) { return true, nil }
	deps.AgentEnabled = func(wait.Deadline) (bool, error) { return false, nil }
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: regs, Deps: deps,
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Reader: cat.Reader, Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	const path = "/api/v1/locations/clusters"
	if rec := serveAs(h, "GET", path, sess.AccessToken, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"clusters":[]`) {
		t.Fatalf("before expiry: %d %s", rec.Code, rec.Body)
	}
	clk.Advance(sess.ExpiresAt.Sub(clk.Now()) + time.Second)
	rec := serveAs(h, "GET", path, sess.AccessToken, "")
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), `"type":"https://lumilio.org/problems/auth/authentication-required"`) {
		t.Errorf("after expiry: %d %s", rec.Code, rec.Body)
	}
}
