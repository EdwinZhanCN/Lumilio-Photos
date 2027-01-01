package httpapi

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// The settings of the HTTP server.
const (
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 2 * time.Minute
	maxHeaderBytes    = 1 << 20
)

// Transport owns a listener and the HTTP server on it. The manifest's listener
// (StartTransport) serves plain HTTP: HTTPS, where a deployment wants it, is
// terminated in front of it. Its serving goroutine belongs to the run.Group it
// was started in.
type Transport struct {
	server   *http.Server
	listener net.Listener

	done     *wait.Gate
	firstErr *cell.Cell[error]

	closing      atomic.Bool
	shutdownDone *wait.Gate
	shutdownErr  *cell.Cell[error]
}

// StartTransport binds listen and serves handler on it, on a goroutine of
// group.
func StartTransport(group *run.Group, listen string, handler http.Handler, clk clock.Clock) (*Transport, error) {
	return startTransport(group, listen, handler, clk, net.Listen)
}

type listenFunc func(network, address string) (net.Listener, error)

func startTransport(group *run.Group, listen string, handler http.Handler, clk clock.Clock, listenOn listenFunc) (*Transport, error) {
	listener, err := listenOn("tcp", listen)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", listen, err)
	}
	return ServeListener(group, listener, handler, clk), nil
}

// ServeListener serves handler on a listener that something else made, on a
// goroutine of group. The Transport owns it from here on.
func ServeListener(group *run.Group, listener net.Listener, handler http.Handler, clk clock.Clock) *Transport {
	t := &Transport{
		server:       newHTTPServer(listener.Addr().String(), handler, clk),
		listener:     listener,
		done:         wait.NewGate(),
		firstErr:     cell.New[error](nil),
		shutdownDone: wait.NewGate(),
		shutdownErr:  cell.New[error](nil),
	}
	group.Go("httpapi.serve", func(wait.Deadline) {
		if err := t.server.Serve(t.listener); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			cell.Do(t.firstErr, func(e *error) struct{} { *e = err; return struct{}{} })
		}
		t.done.Open()
	})
	return t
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

// Addr is the address the listener is bound to.
func (t *Transport) Addr() net.Addr { return t.listener.Addr() }

// Wait blocks until the listener has stopped, or d ends, and returns the
// unexpected serving error, if any.
func (t *Transport) Wait(d wait.Deadline) error {
	if err := t.done.Wait(d); err != nil {
		return err
	}
	return cell.Do(t.firstErr, func(e *error) error { return *e })
}

// Shutdown gracefully drains the HTTP server, closes the listener and waits,
// until d ends, for the serving goroutine to return. A second call waits for
// the first and returns its answer.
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
	if err := t.server.Shutdown(ctx); err != nil {
		errs = append(errs, err)
	}
	_ = t.listener.Close()
	if err := t.done.Wait(d); err != nil {
		errs = append(errs, err)
	}
	err := errors.Join(errs...)
	cell.Do(t.shutdownErr, func(e *error) struct{} { *e = err; return struct{}{} })
	t.shutdownDone.Open()
	return err
}
