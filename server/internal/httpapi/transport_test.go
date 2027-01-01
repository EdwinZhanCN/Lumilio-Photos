package httpapi

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// stop shuts the transport down and proves its goroutine returned.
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

func TestTransportServesHTTPWithTheServerSettings(t *testing.T) {
	k := newKit()
	tr, err := StartTransport(k.group, "127.0.0.1:0", noContent, k.clk)
	if err != nil {
		t.Fatal(err)
	}
	s := tr.server
	if s.ReadHeaderTimeout != 10*time.Second || s.IdleTimeout != 2*time.Minute || s.MaxHeaderBytes != 1<<20 {
		t.Fatalf("%v %v %v", s.ReadHeaderTimeout, s.IdleTimeout, s.MaxHeaderBytes)
	}
	// No ReadTimeout: it would cut a slow upload; bodyEdge's deadline bounds
	// every body instead (DESIGN 9.1, amendments 569 and 570).
	if s.ReadTimeout != 0 {
		t.Fatalf("ReadTimeout %v", s.ReadTimeout)
	}
	// The server serves bodyEdge on the transport's clock, with the
	// production deadline setter (DESIGN 9.1, amendment 570).
	if e, ok := s.Handler.(bodyEdge); !ok || e.clock != k.clk || e.deadline != nil || e.handler == nil {
		t.Fatalf("the server serves %T", s.Handler)
	}
	addr := tr.Addr().String()
	res, err := plain.Get("http://" + addr)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", res.StatusCode)
	}
	k.stop(t, tr)
	// A second Shutdown answers the first's result.
	if err := tr.Shutdown(k.d); err != nil {
		t.Fatal(err)
	}
	reusable(t, addr)
}

func TestTransportRefusesABusyAddress(t *testing.T) {
	k := newKit()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	busy := l.Addr().String()
	if _, err := StartTransport(k.group, busy, noContent, k.clk); err == nil || !strings.Contains(err.Error(), "listen on "+busy) {
		t.Fatalf("%v", err)
	}
}

// A serving error other than a closed server is what Wait returns.
func TestTransportWaitReturnsTheServingError(t *testing.T) {
	k := newKit()
	boom := errors.New("accept failed")
	tr, err := startTransport(k.group, "127.0.0.1:0", noContent, k.clk,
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

type failingListener struct {
	net.Listener
	err error
}

func (f failingListener) Accept() (net.Conn, error) { return nil, f.err }

func reusable(t *testing.T, addr string) {
	t.Helper()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("%s was not released: %v", addr, err)
	}
	_ = l.Close()
}

// ServeListener serves a TLS listener as the transport serves its own, over
// HTTP/2 too: the handler sees TLS, and no forwarded header of a client that
// no proxy can stand in front of.
func TestServeListenerOverTLSWithoutProxy(t *testing.T) {
	// httptest's certificate and the client that trusts it.
	borrowed := httptest.NewTLSServer(http.NotFoundHandler())
	defer borrowed.Close()
	for _, proto := range []string{"h2", "http/1.1"} {
		clk := clock.System()
		group := run.NewGroup(clk)
		plain, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		l := tls.NewListener(plain, &tls.Config{Certificates: borrowed.TLS.Certificates, NextProtos: []string{proto}})
		tr := ServeListener(group, l, WithoutProxy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			f := factsOf(r)
			_, _ = fmt.Fprintf(w, "%s %t %q %v %d%d%d%q", r.Proto, f.TLS, body, err, len(f.Forwarded), len(f.XForwardedProto), len(f.XForwardedHost), f.XForwardedFor)
		})), clk)
		c := borrowed.Client()
		c.Transport.(*http.Transport).ForceAttemptHTTP2 = proto == "h2"
		r, err := http.NewRequest(http.MethodPost, "https://"+tr.Addr().String(), strings.NewReader("a body"))
		if err != nil {
			t.Fatal(err)
		}
		for name, value := range map[string]string{"Forwarded": "for=1.2.3.4", "X-Forwarded-Proto": "http", "X-Forwarded-Host": "evil.test", "X-Forwarded-For": "1.2.3.4"} {
			r.Header.Set(name, value)
		}
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		want := map[string]string{"h2": "HTTP/2.0", "http/1.1": "HTTP/1.1"}[proto] + ` true "a body" <nil> 000""`
		if string(got) != want {
			t.Errorf("%s: %s, want %s", proto, got, want)
		}
		c.CloseIdleConnections()
		dl := wait.Shutdown.Start(clk)
		if err := tr.Shutdown(dl); err != nil {
			t.Error(err)
		}
		if _, err := group.Wait(dl); err != nil {
			t.Errorf("still running: %v", group.Running())
		}
	}
}
