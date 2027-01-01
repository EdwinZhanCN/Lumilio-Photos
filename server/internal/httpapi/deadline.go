package httpapi

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
)

// The body read deadline of DESIGN 9.1 (amendments 569 and 570, B-569b):
// every body byte is read under the connection's read deadline, and its one
// owner is bodyEdge, the outermost handler of every http.Server of the
// module. None of it is a wait.Deadline, and the transport sets no
// ReadTimeout.
//
// TODO(port): amendments 569 and 570 (B-569b): 60 s, 60 s and 64 KiB are
// decided by nothing; the old transport read every body with no deadline
// (legacy: server/internal/api/httpx/operation.go:145) and huma's default is
// 5 s.
const (
	// DefaultBodyReadTimeout is the whole-body deadline of a body huma reads
	// when the operation's BodyReadTimeout is 0.
	DefaultBodyReadTimeout = 60 * time.Second
	// BodyStallWindow is how long the meter may wait inside its reads
	// without BodyStallBytes arriving.
	BodyStallWindow = 60 * time.Second
	// BodyStallBytes is what must arrive for the meter's stall window to
	// restart.
	BodyStallBytes int64 = 64 << 10
)

// connReadDeadline sets the connection's read deadline through net/http's
// own writer: bodyEdge's setter in production.
func connReadDeadline(w http.ResponseWriter, t time.Time) error {
	return http.NewResponseController(w).SetReadDeadline(t)
}

// timedOut reports whether a read failed on its deadline.
func timedOut(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// bodyEdge is the outermost handler of the http.Server newHTTPServer makes
// (DESIGN 9.1, amendment 570), so the edge, gin's answers that run no
// middleware and the SPA fallback all run inside it. It enables full duplex
// on net/http's writer, so net/http reads nothing of the body at header
// commit; replaces r.Body by its bodyMeter; and hands the handler
// meterWriter, whose SetReadDeadline only records a bound. Nothing below it
// can set or clear the connection's read deadline.
type bodyEdge struct {
	handler http.Handler
	clock   clock.Clock
	// deadline sets the connection's read deadline through net/http's
	// writer; nil is connReadDeadline. The unit tests' seam.
	deadline func(http.ResponseWriter, time.Time) error
}

func (e bodyEdge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	set := e.deadline
	if set == nil {
		set = connReadDeadline
	}
	setD := func(t time.Time) { _ = set(w, t) }
	m := newBodyMeter(e.clock, setD, nil, bodyNone)
	if r.Body != nil && r.Body != http.NoBody {
		// HTTP/2 is always full duplex and may answer ErrNotSupported.
		_ = http.NewResponseController(w).EnableFullDuplex()
		m = newBodyMeter(e.clock, setD, r.Body, bodyOpen)
		r = r.WithContext(context.WithValue(r.Context(), meterKey{}, m))
		r.Body = m
	}
	// The return cell runs whether the handler returns or panics, last
	// before net/http's finishRequest.
	defer m.finish()
	e.handler.ServeHTTP(&meterWriter{w: w, m: m}, r)
}

// bodyState is a row of DESIGN 9.1's table.
type bodyState uint8

const (
	// bodyNone: the request has no body; net/http reads nothing of it.
	bodyNone bodyState = iota
	// bodyOpen: the body has neither ended, failed nor been closed.
	bodyOpen
	// bodyEnded: a read answered io.EOF; net/http has cleared the deadline
	// and started its background read.
	bodyEnded
	// bodyFailed: a read answered another error.
	bodyFailed
	// bodyClosed: the body was closed.
	bodyClosed
)

// bodyMeter is r.Body under every reader of the request (MaxBytesReader,
// huma, a handler), over net/http's body. Its Read, Close, setBound and
// finish are the columns of DESIGN 9.1's table; meterState decides each
// cell, and the meter does the cell's I/O (the connection's deadline,
// net/http's Read and Close) outside the cell.
type bodyMeter struct {
	clock clock.Clock
	// set sets the connection's read deadline.
	set  func(time.Time)
	body io.ReadCloser
	st   *cell.Cell[meterState]
}

func newBodyMeter(clk clock.Clock, set func(time.Time), body io.ReadCloser, state bodyState) *bodyMeter {
	return &bodyMeter{clock: clk, set: set, body: body, st: cell.New(meterState{state: state})}
}

// meterState is the meter's row and window.
type meterState struct {
	state bodyState
	// waited is the time spent inside reads since the window last
	// restarted; arrived the bytes those reads returned.
	waited  time.Duration
	arrived int64
	// reading and readStart: a read is in flight since readStart, its time
	// already the client's.
	reading   bool
	readStart time.Time
	// err is a failed body's error.
	err error
	// bound is huma's whole-body deadline, the zero time for none.
	bound   time.Time
	stalled bool
}

// deadline is d = min(now + BodyStallWindow − waited, bound), a read in
// flight counting in waited.
func (s *meterState) deadline(now time.Time) time.Time {
	waited := s.waited
	if s.reading {
		waited += now.Sub(s.readStart)
	}
	d := now.Add(BodyStallWindow - waited)
	if !s.bound.IsZero() && s.bound.Before(d) {
		return s.bound
	}
	return d
}

// readStep is what a Read does: read under d, or answer err without
// reading.
type readStep struct {
	read bool
	d    time.Time
	err  error
}

// beginRead is the Read cell of each row, up to net/http's Read.
func (s *meterState) beginRead(now time.Time) readStep {
	switch s.state {
	case bodyNone, bodyEnded:
		return readStep{err: io.EOF}
	case bodyFailed:
		return readStep{err: s.err}
	case bodyClosed:
		return readStep{err: http.ErrBodyReadAfterClose}
	case bodyOpen:
	}
	d := s.deadline(now)
	s.reading, s.readStart = true, now
	return readStep{read: true, d: d}
}

// endRead is the rest of the open row's Read cell: the read's time and
// bytes join the window, which restarts at BodyStallBytes; io.EOF ends the
// body, any other error fails it (stalled when it timed out). A body closed
// meanwhile stays closed.
func (s *meterState) endRead(took time.Duration, n int, err error, eof, timeout bool) {
	s.reading = false
	s.waited += took
	s.arrived += int64(n)
	if s.arrived >= BodyStallBytes {
		s.waited, s.arrived = 0, 0
	}
	if timeout {
		s.stalled = true
	}
	switch {
	case s.state != bodyOpen, err == nil:
	case eof:
		s.state = bodyEnded
	default:
		s.state, s.err = bodyFailed, err
	}
}

// closeStep is what a Close does: set d first when setD, then net/http's
// Close when close.
type closeStep struct {
	setD, close bool
	d           time.Time
}

// close is the Close cell of each row.
func (s *meterState) close(now time.Time) closeStep {
	switch s.state {
	case bodyNone, bodyClosed:
		return closeStep{}
	case bodyOpen:
		d := s.deadline(now)
		s.state = bodyClosed
		return closeStep{setD: true, close: true, d: d}
	case bodyEnded, bodyFailed:
	}
	s.state = bodyClosed
	return closeStep{close: true}
}

// finishStep is what the return does: set d when setD.
type finishStep struct {
	setD bool
	d    time.Time
}

// finish is the return cell of each row: only an open body gets d.
func (s *meterState) finish(now time.Time) finishStep {
	if s.state != bodyOpen {
		return finishStep{}
	}
	return finishStep{setD: true, d: s.deadline(now)}
}

// Read is the table's Read column.
func (m *bodyMeter) Read(p []byte) (int, error) {
	start := m.clock.Now()
	step := cell.Do(m.st, func(s *meterState) readStep { return s.beginRead(start) })
	if !step.read {
		return 0, step.err
	}
	m.set(step.d)
	n, err := m.body.Read(p)
	took := m.clock.Now().Sub(start)
	eof := errors.Is(err, io.EOF)
	timeout := err != nil && !eof && timedOut(err)
	cell.Do(m.st, func(s *meterState) struct{} {
		s.endRead(took, n, err, eof, timeout)
		return struct{}{}
	})
	return n, err
}

// Close is the table's Close column.
func (m *bodyMeter) Close() error {
	now := m.clock.Now()
	step := cell.Do(m.st, func(s *meterState) closeStep { return s.close(now) })
	if step.setD {
		m.set(step.d)
	}
	if !step.close {
		return nil
	}
	return m.body.Close()
}

// setBound is the table's SetReadDeadline column, in every row: t is the
// bound, the zero time none; the connection is not touched.
func (m *bodyMeter) setBound(t time.Time) {
	cell.Do(m.st, func(s *meterState) struct{} { s.bound = t; return struct{}{} })
}

// finish is the table's return column, under which net/http's
// finishRequest discards the rest of an open body.
func (m *bodyMeter) finish() {
	now := m.clock.Now()
	step := cell.Do(m.st, func(s *meterState) finishStep { return s.finish(now) })
	if step.setD {
		m.set(step.d)
	}
}

// stalled is the meter's mark: a read failed on its deadline.
func (m *bodyMeter) stalled() bool {
	return cell.Do(m.st, func(s *meterState) bool { return s.stalled })
}

// meterWriter is the writer bodyEdge hands the handler over net/http's: its
// SetReadDeadline records the meter's bound and never touches the
// connection; Unwrap reaches net/http's writer for SetWriteDeadline and
// EnableFullDuplex. It has no Hijack and no CloseNotify: no operation of the
// API takes a connection over. The one handler that does, the Lumen SDK's node
// feed (lumen/ops/external.go), asks for it through Unwrap.
type meterWriter struct {
	w http.ResponseWriter
	m *bodyMeter
}

func (w *meterWriter) Header() http.Header         { return w.w.Header() }
func (w *meterWriter) Write(p []byte) (int, error) { return w.w.Write(p) }
func (w *meterWriter) WriteHeader(code int)        { w.w.WriteHeader(code) }
func (w *meterWriter) Flush()                      { _ = w.FlushError() }
func (w *meterWriter) FlushError() error           { return http.NewResponseController(w.w).Flush() }

// SetReadDeadline records t as the meter's bound (huma's whole-body
// deadline, huma v2.39.1 huma.go:60-71, 1013-1031).
func (w *meterWriter) SetReadDeadline(t time.Time) error {
	w.m.setBound(t)
	return nil
}

// Unwrap is net/http's writer.
func (w *meterWriter) Unwrap() http.ResponseWriter { return w.w }

type meterKey struct{}

// meterOf is the bodyMeter of the request ctx belongs to, if it has a body.
func meterOf(ctx context.Context) *bodyMeter {
	m, _ := ctx.Value(meterKey{}).(*bodyMeter)
	return m
}
