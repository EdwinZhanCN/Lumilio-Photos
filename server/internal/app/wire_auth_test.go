package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authops "lumilio.dev/server/internal/auth/ops"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/logging"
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

// The wired origin policy takes its trusted proxies from
// server.proxy.trusted_cidrs: a LAN peer's forwarded scheme and host are
// ignored, a trusted proxy's name the target origin (ADR 6.4).
func TestTheWiredOriginPolicyBelievesForwardedHeadersOnlyFromTrustedCIDRs(t *testing.T) {
	var cfg config.Config
	cfg.Server.Proxy.TrustedCIDRs = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	var noted []string
	pol := originPolicy(originConfig(cfg), func(peer netip.Addr, headers []string) {
		noted = append(noted, peer.String()+" "+strings.Join(headers, ","))
	})
	f := httpapi.Facts{RemoteAddr: "192.168.1.5:5000", Host: "192.168.1.2:6680",
		Forwarded: []string{"proto=https;host=photos.example.com"}, XForwardedProto: []string{"https"},
		XForwardedHost: []string{"photos.example.com"}, XForwardedFor: "203.0.113.7"}
	if o, err := pol.Resolve(f); err != nil || o.TargetOrigin != "http://192.168.1.2:6680" || o.ClientIP.String() != "192.168.1.5" || !o.ForwardedIgnored {
		t.Errorf("LAN peer: %+v %v", o, err)
	}
	f.RemoteAddr = "127.0.0.1:5000"
	if o, err := pol.Resolve(f); err != nil || o.TargetOrigin != "https://photos.example.com" || o.ClientIP.String() != "203.0.113.7" || o.ForwardedIgnored {
		t.Errorf("trusted proxy: %+v %v", o, err)
	}
	if len(noted) != 1 || noted[0] != "192.168.1.5 Forwarded,X-Forwarded-Proto,X-Forwarded-Host,X-Forwarded-For" {
		t.Errorf("only the LAN peer's ignored headers are reported: %q", noted)
	}
}

// A docker-http server behind an HTTPS reverse proxy that is not in
// server.proxy.trusted_cidrs: the proxy's forwarded headers are ignored, so
// the browser's https origin is not the target and a sign-in is refused
// (B21). The operator is told how to fix it: one warning per peer that names
// it and the fix, and the refusal's log line carries the same fix. Neither
// changes the answer, and a trusted proxy's request is not warned about.
func TestAnUntrustedProxysForwardedHeadersAreDiagnosed(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(dir, "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	var console bytes.Buffer
	logs, err := logging.Open(config.LoggingConfig{Level: "info", LogDir: filepath.Join(dir, "logs"), ConsoleFormat: "json", FileFormat: "json"}, &console)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logs.Close() })
	cfg := testConfig(t, dir)
	cfg.Server.Proxy.TrustedCIDRs = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	g := &Gen{
		Config: cfg, Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Logs: logs, Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk)}),
	}
	if err := wireAuth(g); err != nil {
		t.Fatal(err)
	}
	var regs []httpapi.Registration
	for _, r := range g.registrations {
		regs = append(regs, r.register)
	}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: regs, Deps: g.gate, Origin: g.origin,
		Reader: cat.Reader, Clock: clk, IDs: &id.Sequence{}, Log: logs.Named("http"),
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	console.Reset() // the operations this test does not wire, each logged once by Bind
	signIn := func(peer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"alice","password":"Correct-Horse-7"}`))
		req.RemoteAddr = peer
		req.Host = "photos.example.com"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://photos.example.com")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", "203.0.113.7")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	const fix = "server.proxy.trusted_cidrs (lumilio-server config init --trusted-proxy <cidr>)"
	type line struct {
		Msg, Peer, Headers, Fix, Error string
		Status                         int
	}
	lines := func() []line {
		var out []line
		for _, raw := range strings.Split(strings.TrimSpace(console.String()), "\n") {
			var l line
			if raw != "" && json.Unmarshal([]byte(raw), &l) == nil {
				out = append(out, l)
			}
		}
		return out
	}

	for i := 0; i < 2; i++ {
		rec := signIn("172.18.0.5:41000")
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), "/problems/auth/untrusted-origin") {
			t.Fatalf("sign-in %d through the untrusted proxy: %d %s, want 403 auth/untrusted-origin", i+1, rec.Code, rec.Body)
		}
	}
	var warned, refused []line
	for _, l := range lines() {
		switch {
		case strings.Contains(l.Msg, "ignored forwarded headers"):
			warned = append(warned, l)
		case l.Msg == "http request rejected":
			refused = append(refused, l)
		}
	}
	if len(warned) != 1 || warned[0].Peer != "172.18.0.5" || warned[0].Headers != "X-Forwarded-Proto, X-Forwarded-For" || !strings.Contains(warned[0].Fix, fix) {
		t.Errorf("want one warning naming the peer, its headers and the fix; got %+v", warned)
	}
	if len(refused) != 2 {
		t.Fatalf("want two refusal lines, got %+v", refused)
	}
	for _, l := range refused {
		if l.Status != 403 || !strings.Contains(l.Error, "origin https://photos.example.com is not the target origin http://photos.example.com") ||
			!strings.Contains(l.Error, "from 172.18.0.5") || !strings.Contains(l.Error, fix) {
			t.Errorf("the refusal's log line does not point at the fix: %+v", l)
		}
	}

	console.Reset()
	if rec := signIn("127.0.0.1:41000"); rec.Code == 403 {
		t.Errorf("sign-in through the trusted proxy was refused: %s", rec.Body)
	}
	for _, l := range lines() {
		if strings.Contains(l.Msg, "ignored forwarded headers") || strings.Contains(l.Error, "trusted_cidrs") {
			t.Errorf("a trusted proxy's request was diagnosed: %+v", l)
		}
	}
}
