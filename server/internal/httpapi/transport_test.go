package httpapi

import (
	"errors"
	"net"
	"net/http"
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
