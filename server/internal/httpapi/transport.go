package httpapi

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// The server settings of the old transport (legacy:
// server/internal/api/servertransport/transport.go:17-20, 76-84).
const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	maxHeaderBytes    = 1 << 20
)

// CertificateStatus is a non-secret snapshot of the TLS certificate, for
// runtime diagnostics.
type CertificateStatus struct {
	Hostname      string
	Status        string
	ExpiresAt     *time.Time
	LastManagedAt *time.Time
}

// Transport owns every listener and HTTP server of one generation. Its
// serving goroutines belong to the run.Group it was started in.
type Transport struct {
	servers   []*http.Server
	listeners []net.Listener
	manager   certificateManager

	remaining atomic.Int32
	done      *wait.Gate
	firstErr  *cell.Cell[error]

	closing      atomic.Bool
	shutdownDone *wait.Gate
	shutdownErr  *cell.Cell[error]
}

// StartTransport binds and starts the configured transport on goroutines of
// group. ACME certificate acquisition is synchronous and bounded by d: a
// failure closes both listeners and is returned instead of degrading to
// plaintext HTTP. With TLS off, d is not used.
func StartTransport(group *run.Group, d wait.Deadline, cfg config.ServerConfig, handler http.Handler, clk clock.Clock) (*Transport, error) {
	return startTransport(group, d, cfg, handler, clk, newCertMagicManager, net.Listen)
}

type listenFunc func(network, address string) (net.Listener, error)

func startTransport(group *run.Group, d wait.Deadline, cfg config.ServerConfig, handler http.Handler, clk clock.Clock, newManager certificateManagerFactory, listen listenFunc) (*Transport, error) {
	switch cfg.TLS.Mode {
	case config.TLSModeOff:
		listener, err := listen("tcp", cfg.Listen)
		if err != nil {
			return nil, fmt.Errorf("listen on %s: %w", cfg.Listen, err)
		}
		return newTransport(group, []*http.Server{newHTTPServer(cfg.Listen, handler, clk)}, []net.Listener{listener}, nil), nil
	case config.TLSModeACME:
		return startACME(group, d, cfg, handler, clk, newManager, listen)
	default:
		return nil, fmt.Errorf("unsupported TLS mode %q", cfg.TLS.Mode)
	}
}

// newHTTPServer is the only http.Server of the module (DESIGN 9.1, amendment
// 570): its handler is always bodyEdge over handler, on the transport's
// clock, so every body byte it reads is under bodyEdge's deadline. It sets
// no ReadTimeout, which would cut a slow upload.
func newHTTPServer(addr string, handler http.Handler, clk clock.Clock) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           bodyEdge{handler: handler, clock: clk},
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

func newTransport(group *run.Group, servers []*http.Server, listeners []net.Listener, manager certificateManager) *Transport {
	t := &Transport{
		servers:      servers,
		listeners:    listeners,
		manager:      manager,
		done:         wait.NewGate(),
		firstErr:     cell.New[error](nil),
		shutdownDone: wait.NewGate(),
		shutdownErr:  cell.New[error](nil),
	}
	t.remaining.Store(int32(len(servers)))
	for i := range servers {
		server, listener := servers[i], listeners[i]
		group.Go("httpapi.serve", func(wait.Deadline) {
			if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				t.recordError(err)
				t.closeListeners()
			}
			if t.remaining.Add(-1) == 0 {
				t.done.Open()
			}
		})
	}
	return t
}

func (t *Transport) recordError(err error) {
	cell.Do(t.firstErr, func(e *error) struct{} {
		if *e == nil {
			*e = err
		}
		return struct{}{}
	})
}

func (t *Transport) closeListeners() {
	for _, l := range t.listeners {
		_ = l.Close()
	}
}

// Addrs are the addresses the listeners are bound to, the HTTPS one first.
func (t *Transport) Addrs() []net.Addr {
	out := make([]net.Addr, len(t.listeners))
	for i, l := range t.listeners {
		out[i] = l.Addr()
	}
	return out
}

// Wait blocks until every listener has stopped, or d ends, and returns the
// first unexpected serving error, if any.
func (t *Transport) Wait(d wait.Deadline) error {
	if err := t.done.Wait(d); err != nil {
		return err
	}
	return cell.Do(t.firstErr, func(e *error) error { return *e })
}

// CertificateStatus reports the in-process TLS certificate state:
// "not_applicable" when TLS is off.
func (t *Transport) CertificateStatus() CertificateStatus {
	if t.manager == nil {
		return CertificateStatus{Status: "not_applicable"}
	}
	return t.manager.CertificateStatus()
}

// Shutdown gracefully drains all HTTP servers, closes listeners, stops the
// certificate maintenance and waits, until d ends, for the serving goroutines
// to return. A second call waits for the first and returns its answer.
func (t *Transport) Shutdown(d wait.Deadline) error {
	if !t.closing.CompareAndSwap(false, true) {
		if err := t.shutdownDone.Wait(d); err != nil {
			return err
		}
		return cell.Do(t.shutdownErr, func(e *error) error { return *e })
	}
	var errs []error
	ctx, cancel := d.Context()
	defer cancel()
	for _, server := range t.servers {
		if err := server.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	t.closeListeners()
	if t.manager != nil {
		t.manager.Stop()
	}
	if err := t.done.Wait(d); err != nil {
		errs = append(errs, err)
	}
	err := errors.Join(errs...)
	cell.Do(t.shutdownErr, func(e *error) struct{} { *e = err; return struct{}{} })
	t.shutdownDone.Open()
	return err
}
