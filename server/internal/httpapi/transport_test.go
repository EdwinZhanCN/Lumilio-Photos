package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// plain is a client with a bound; the transports of these tests are local.
var plain = &http.Client{Timeout: 30 * time.Second}

var noContent = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

type transportKit struct {
	clk   *clock.Fake
	group *run.Group
	d     wait.Deadline
}

func newKit() transportKit {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	return transportKit{clk: clk, group: run.NewGroup(clk), d: wait.Shutdown.Start(clk)}
}

// stop shuts the transport down and proves its goroutines returned.
func (k transportKit) stop(t *testing.T, tr *Transport) {
	t.Helper()
	if err := tr.Shutdown(k.d); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if err := tr.Wait(k.d); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if j, err := k.group.Wait(k.d); err != nil || j.IsZero() {
		t.Fatalf("goroutines: %v %v", err, k.group.Running())
	}
}

func offConfig() config.ServerConfig {
	return config.ServerConfig{Listen: "127.0.0.1:0", TLS: config.TLSConfig{Mode: config.TLSModeOff}}
}

func acmeConfig() config.ServerConfig {
	return config.ServerConfig{Listen: "127.0.0.1:0", TLS: config.TLSConfig{
		Mode: config.TLSModeACME, Hostname: "photos.example.com", HTTPListen: "127.0.0.1:0",
	}}
}

func TestTransportOffServesHTTPWithTheOldServerSettings(t *testing.T) {
	k := newKit()
	tr, err := StartTransport(k.group, k.d, offConfig(), noContent, k.clk)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.servers) != 1 {
		t.Fatalf("%d servers", len(tr.servers))
	}
	s := tr.servers[0]
	if s.ReadHeaderTimeout != 10*time.Second || s.IdleTimeout != 2*time.Minute || s.MaxHeaderBytes != 1<<20 {
		t.Fatalf("%v %v %v", s.ReadHeaderTimeout, s.IdleTimeout, s.MaxHeaderBytes)
	}
	// No ReadTimeout: it would cut a slow upload; bodyEdge's deadline bounds
	// every body instead (DESIGN 9.1, amendments 569 and 570).
	if s.ReadTimeout != 0 {
		t.Fatalf("ReadTimeout %v", s.ReadTimeout)
	}
	servedByBodyEdge(t, tr, k.clk)
	if got := tr.CertificateStatus(); got != (CertificateStatus{Status: "not_applicable"}) {
		t.Fatalf("%+v", got)
	}
	res, err := plain.Get("http://" + tr.Addrs()[0].String())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", res.StatusCode)
	}
	addr := tr.Addrs()[0].String()
	k.stop(t, tr)
	// A second Shutdown answers the first's result.
	if err := tr.Shutdown(k.d); err != nil {
		t.Fatal(err)
	}
	reusable(t, addr)
}

func TestTransportRefusesAnUnknownModeAndABusyAddress(t *testing.T) {
	k := newKit()
	cfg := offConfig()
	cfg.TLS.Mode = "mtls"
	if _, err := StartTransport(k.group, k.d, cfg, noContent, k.clk); err == nil || !strings.Contains(err.Error(), `unsupported TLS mode "mtls"`) {
		t.Fatalf("%v", err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cfg = offConfig()
	cfg.Listen = l.Addr().String()
	if _, err := StartTransport(k.group, k.d, cfg, noContent, k.clk); err == nil || !strings.Contains(err.Error(), "listen on "+cfg.Listen) {
		t.Fatalf("%v", err)
	}
}

// A serving error other than a closed server stops the other listeners and is
// what Wait returns.
func TestTransportWaitReturnsTheFirstServingError(t *testing.T) {
	k := newKit()
	boom := errors.New("accept failed")
	tr, err := startTransport(k.group, k.d, offConfig(), noContent, k.clk, nil,
		func(string, string) (net.Listener, error) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			return failingListener{l, boom}, err
		})
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.Wait(k.d); !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
	if err := tr.Shutdown(k.d); err != nil {
		t.Fatal(err)
	}
	if j, err := k.group.Wait(k.d); err != nil || j.IsZero() {
		t.Fatalf("goroutines: %v %v", err, k.group.Running())
	}
}

// servedByBodyEdge proves every server of tr serves bodyEdge on the
// transport's clock, with the production deadline setter (DESIGN 9.1,
// amendment 570).
func servedByBodyEdge(t *testing.T, tr *Transport, clk clock.Clock) {
	t.Helper()
	for i, s := range tr.servers {
		e, ok := s.Handler.(bodyEdge)
		if !ok || e.clock != clk || e.deadline != nil || e.handler == nil {
			t.Fatalf("server %d serves %T", i, s.Handler)
		}
	}
}

type failingListener struct {
	net.Listener
	err error
}

func (f failingListener) Accept() (net.Conn, error) { return nil, f.err }

func TestTransportACMEServesHTTPSChallengeAndRedirect(t *testing.T) {
	k := newKit()
	m := newFakeManager(t)
	tr, err := startTransport(k.group, k.d, acmeConfig(), noContent, k.clk, m.factory, net.Listen)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.managed) != 1 || m.managed[0] != "photos.example.com" {
		t.Fatalf("%v", m.managed)
	}
	if got := tr.CertificateStatus(); got.Status != "active" || got.Hostname != "photos.example.com" {
		t.Fatalf("%+v", got)
	}
	// The HTTPS server and the plain-HTTP listener both (amendment 570).
	servedByBodyEdge(t, tr, k.clk)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // fixture certificate
	res, err := client.Get("https://" + tr.Addrs()[0].String())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Strict-Transport-Security") != "max-age=31536000" {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	httpAddr := tr.Addrs()[1].String()
	res, err = plain.Get("http://" + httpAddr + "/.well-known/acme-challenge/test-token")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("challenge %d", res.StatusCode)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noFollow.Get("http://" + httpAddr + "/albums/夏?sort=new")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusPermanentRedirect || res.Header.Get("Location") != "https://photos.example.com/albums/%E5%A4%8F?sort=new" {
		t.Fatalf("%d %v", res.StatusCode, res.Header)
	}
	addrs := []string{tr.Addrs()[0].String(), httpAddr}
	k.stop(t, tr)
	if !m.stopped.Load() {
		t.Fatal("the certificate manager was not stopped")
	}
	for _, a := range addrs {
		reusable(t, a)
	}
}

func TestTransportACMEFailureClosesBothListeners(t *testing.T) {
	k := newKit()
	m := newFakeManager(t)
	m.manageErr = errors.New("issuer unavailable")
	var bound []net.Listener
	listen := func(network, address string) (net.Listener, error) {
		l, err := net.Listen(network, address)
		bound = append(bound, l)
		return l, err
	}
	tr, err := startTransport(k.group, k.d, acmeConfig(), http.NotFoundHandler(), k.clk, m.factory, listen)
	if tr != nil || !errors.Is(err, m.manageErr) || !strings.Contains(err.Error(), "obtain ACME certificate for photos.example.com") {
		t.Fatalf("%v %v", tr, err)
	}
	if !m.stopped.Load() || len(bound) != 2 {
		t.Fatalf("stopped %v, %d listeners", m.stopped.Load(), len(bound))
	}
	for _, l := range bound {
		if err := l.Close(); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("%s stayed open: %v", l.Addr(), err)
		}
	}
	if j, err := k.group.Wait(k.d); err != nil || j.IsZero() {
		t.Fatalf("goroutines: %v %v", err, k.group.Running())
	}
}

func TestTransportACMEListenAndManagerFailures(t *testing.T) {
	k := newKit()
	m := newFakeManager(t)
	if _, err := startTransport(k.group, k.d, acmeConfig(), noContent, k.clk,
		func(config.ServerConfig, clock.Clock) (certificateManager, error) {
			return nil, errors.New("no storage")
		}, net.Listen); err == nil || !strings.Contains(err.Error(), "initialize ACME certificate manager") {
		t.Fatalf("%v", err)
	}
	n := 0
	var first net.Listener
	listen := func(network, address string) (net.Listener, error) {
		if n++; n == 2 {
			return nil, errors.New("port taken")
		}
		l, err := net.Listen(network, address)
		first = l
		return l, err
	}
	if _, err := startTransport(k.group, k.d, acmeConfig(), noContent, k.clk, m.factory, listen); err == nil || !strings.Contains(err.Error(), "listen for ACME HTTP challenge") {
		t.Fatalf("%v", err)
	}
	if !m.stopped.Load() || first.Close() == nil {
		t.Fatal("the first listener or the manager stayed open")
	}
}

func TestCertMagicStoragePathErrorIsDiagnostic(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "storage-file")
	if err := os.WriteFile(notDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := newCertMagicManager(config.ServerConfig{TLS: config.TLSConfig{Hostname: "photos.example.com", StoragePath: notDir}}, clock.NewFake(time.Time{}))
	if err == nil || !strings.Contains(err.Error(), "ACME storage") || !strings.Contains(err.Error(), notDir) {
		t.Fatalf("%v", err)
	}
}

// The status of a manager that has not managed anything yet is deterministic.
func TestCertMagicManagerStatusBeforeAndAfterManaging(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	dir := filepath.Join(t.TempDir(), "acme")
	mgr, err := newCertMagicManager(config.ServerConfig{TLS: config.TLSConfig{Hostname: "photos.example.com", Email: "a@example.com", StoragePath: dir}}, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", info, err)
	}
	if st := mgr.CertificateStatus(); st.Status != "initializing" || st.Hostname != "photos.example.com" || st.LastManagedAt != nil {
		t.Fatalf("%+v", st)
	}
	// An already-cancelled context makes ManageSync fail without a network.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := mgr.ManageSync(ctx, []string{"photos.example.com"}); err == nil {
		t.Fatal("ManageSync with a cancelled context succeeded")
	}
	st := mgr.CertificateStatus()
	if st.Status != "error" || st.LastManagedAt == nil || !st.LastManagedAt.Equal(clk.Now()) {
		t.Fatalf("%+v", st)
	}
	mgr.Stop()
}

type fakeManager struct {
	tlsConfig *tls.Config
	managed   []string
	manageErr error
	stopped   atomic.Bool
}

func newFakeManager(t *testing.T) *fakeManager {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "photos.example.com"},
		DNSNames:     []string{"photos.example.com"},
		NotBefore:    time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2060, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeManager{tlsConfig: &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
		MinVersion:   tls.VersionTLS12,
	}}
}

func (m *fakeManager) factory(config.ServerConfig, clock.Clock) (certificateManager, error) {
	return m, nil
}

func (m *fakeManager) ManageSync(_ context.Context, domains []string) error {
	m.managed = append([]string(nil), domains...)
	return m.manageErr
}

func (m *fakeManager) TLSConfig() *tls.Config { return m.tlsConfig }

func (m *fakeManager) HTTPChallengeHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/acme-challenge/test-token" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *fakeManager) CertificateStatus() CertificateStatus {
	return CertificateStatus{Hostname: "photos.example.com", Status: "active"}
}

func (m *fakeManager) Stop() { m.stopped.Store(true) }

func reusable(t *testing.T, addr string) {
	t.Helper()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("%s was not released: %v", addr, err)
	}
	_ = l.Close()
}
