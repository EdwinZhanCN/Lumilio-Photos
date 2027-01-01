package tailscale

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/store/mem"
	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/logger"
)

const domain = "lumilio.test.ts.net"

// tailnet is a tailnet inside the test: Tailscale's own test control server
// and relay on loopback, where signing in is a call.
func tailnet(t *testing.T) *testcontrol.Server {
	t.Helper()
	netns.SetEnabled(false)
	t.Cleanup(func() { netns.SetEnabled(true) })
	c := &testcontrol.Server{
		DERPMap:        integration.RunDERPAndSTUN(t, logger.Discard, "127.0.0.1"),
		DNSConfig:      &tailcfg.DNSConfig{Proxied: true},
		MagicDNSDomain: "test.ts.net",
		RequireAuth:    true,
		Logf:           logger.Discard,
	}
	c.HTTPTestServer = httptest.NewServer(c)
	t.Cleanup(c.HTTPTestServer.Close)
	return c
}

func certificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{domain}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// await returns the node's first status that is ok, looking again whenever
// the node says that something changed.
func await(ctx context.Context, t *testing.T, n *Node, what string, ok func(Status) bool) Status {
	t.Helper()
	w, err := n.client.WatchIPNBus(ctx, ipn.NotifyInitialState)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for {
		s, err := n.Status(ctx)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if ok(s) {
			return s
		}
		if _, err := w.Next(); err != nil {
			t.Fatalf("%s: %v; last status %+v", what, err, s)
		}
	}
}

// The life of a node against a control server: it asks for a sign-in, serves
// HTTPS to another device of the tailnet once somebody signed in, disappears
// when closed, and comes back without a sign-in.
func TestANodeFromTheSignInToTheVisitorAndBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	control, cert, dir := tailnet(t), certificate(t), t.TempDir()
	newNode := func() *Node {
		n := New(dir, "lumilio")
		n.server.ControlURL = control.HTTPTestServer.URL
		n.certificate = func(_ context.Context, name string) (*tls.Certificate, error) {
			if name != domain {
				t.Errorf("a certificate for %q", name)
			}
			return &cert, nil
		}
		if err := n.Start(); err != nil {
			t.Fatal(err)
		}
		return n
	}
	visitor := &tsnet.Server{
		Dir: t.TempDir(), Hostname: "phone", Store: new(mem.Store), Ephemeral: true,
		ControlURL: control.HTTPTestServer.URL, UserLogf: logger.Discard,
	}
	defer visitor.Close()
	phone := &Node{server: visitor}
	if err := phone.Start(); err != nil {
		t.Fatal(err)
	}
	signIn := func(n *Node) {
		t.Helper()
		s := await(ctx, t, n, "a sign-in link", func(s Status) bool { return s.SignInURL != "" })
		if s.Backend != "NeedsLogin" || !control.CompleteAuth(s.SignInURL) {
			t.Fatalf("no sign-in with %+v", s)
		}
	}
	isRunning := func(s Status) bool { return s.Backend == "Running" }
	signIn(phone)
	await(ctx, t, phone, "the visitor", isRunning)

	serve := func(n *Node) *http.Server {
		t.Helper()
		if s := await(ctx, t, n, "running", isRunning); len(s.Domains) != 1 || s.Domains[0] != domain {
			t.Fatalf("status %+v", s)
		}
		if end, err := n.Certificate(ctx, domain); err != nil || !end.Equal(cert.Leaf.NotAfter) {
			t.Fatalf("a certificate until %v: %v", end, err)
		}
		l, err := n.Listen()
		if err != nil {
			t.Fatal(err)
		}
		web := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(r.RemoteAddr))
		})}
		go func() { _ = web.Serve(l) }()
		return web
	}
	visit := func(n *Node, name string) (*http.Response, error) {
		address, _ := n.server.TailscaleIPs()
		roots := x509.NewCertPool()
		roots.AddCert(cert.Leaf)
		transport := &http.Transport{DialContext: visitor.Dial, TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: name, InsecureSkipVerify: name != domain}, ForceAttemptHTTP2: true, DisableKeepAlives: true}
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+netip.AddrPortFrom(address, 443).String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return (&http.Client{Transport: transport}).Do(r)
	}
	look := func(n *Node) {
		t.Helper()
		res, err := visit(n, domain)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body := make([]byte, 64)
		size, _ := res.Body.Read(body)
		// The server sees the visitor's own tailnet address.
		if peer, err := netip.ParseAddrPort(string(body[:size])); err != nil || !netip.MustParsePrefix("100.64.0.0/10").Contains(peer.Addr()) {
			t.Errorf("the visitor is %q", body[:size])
		}
		if res.ProtoMajor != 2 {
			t.Errorf("served over %s", res.Proto)
		}
	}

	n := newNode()
	signIn(n)
	web := serve(n)
	look(n)
	// For another name nobody is asked for a certificate.
	if res, err := visit(n, "other.example.com"); err == nil {
		res.Body.Close()
		t.Error("the server answers for another name")
	}
	address, _ := n.server.TailscaleIPs()
	_ = web.Close()
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	again := newNode()
	web = serve(again) // no sign-in: the directory holds who it is
	if now, _ := again.server.TailscaleIPs(); now != address {
		t.Errorf("came back as %v, was %v", now, address)
	}
	look(again)
	_ = web.Close()
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
}

// In a tailnet with network flow logs on a node gives up, as it must without
// log upload, and says so: while it runs, and when it comes back.
func TestANodeInATailnetThatWantsItsLogs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	control, dir := tailnet(t), t.TempDir()
	start := func() *Node {
		t.Helper()
		n := New(dir, "lumilio")
		n.server.ControlURL = control.HTTPTestServer.URL
		if err := n.Start(); err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := start()
	s := await(ctx, t, n, "a sign-in link", func(s Status) bool { return s.SignInURL != "" })
	if !control.CompleteAuth(s.SignInURL) {
		t.Fatalf("no sign-in with %+v", s)
	}
	await(ctx, t, n, "running", func(s Status) bool { return s.Backend == "Running" })
	full, err := n.client.StatusWithoutPeers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	control.SetNodeCapMap(full.Self.PublicKey, tailcfg.NodeCapMap{tailcfg.CapabilityDataPlaneAuditLogs: nil})
	stopped := func(s Status) bool { return s.Backend == "Stopped" }
	await(ctx, t, n, "stopped while it runs", stopped)
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n = start()
	defer n.Close()
	await(ctx, t, n, "stopped when it comes back", stopped)
}

// Without the network a node starts, says so, and closes.
func TestANodeWithoutTheNetwork(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	n := New(t.TempDir(), "lumilio")
	n.server.ControlURL = gone.URL
	if err := n.Start(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := n.Status(ctx)
	if err != nil || s.Backend == "Running" || s.SignInURL != "" || len(s.Domains) != 0 {
		t.Errorf("%+v %v", s, err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
}

// Tailscale's log upload is off once a node starts.
func TestNoLogsGoToTailscale(t *testing.T) {
	n := New(t.TempDir(), "lumilio")
	n.server.ControlURL = "http://127.0.0.1:1"
	if err := n.Start(); err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	if !envknob.NoLogsNoSupport() {
		t.Error("log upload is on")
	}
}

// A node that cannot start leaves nothing running: it is tried again and again.
func TestAStartThatFailsLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tailscaled.state"), []byte("no JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	const starts = 5
	before := runtime.NumGoroutine()
	for range starts {
		n := New(dir, "lumilio")
		n.server.ControlURL = "http://127.0.0.1:1"
		if err := n.Start(); err == nil {
			t.Fatal("started")
		}
	}
	// What was told to end does so in its own time.
	for end := time.Now().Add(30 * time.Second); runtime.NumGoroutine() >= before+starts; runtime.Gosched() {
		if time.Now().After(end) {
			t.Fatalf("%d goroutines before, %d after %d starts", before, runtime.NumGoroutine(), starts)
		}
	}
}
