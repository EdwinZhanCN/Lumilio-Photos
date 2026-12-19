package httpapi

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/problem"
)

// conn stands for the connection under a request: bodyEdge's deadline
// function value is replaced to record each instant it sets (the seam of
// DESIGN 9.1's tests), and a body arrives in scripted steps on the test's
// fake clock. A step's bytes arrive after its wait; a Read that would wait to
// or past the deadline fails as net/http's does, with a timeout. Nothing
// sleeps: the fake clock moves by each step's wait.
type conn struct {
	clk      *clock.Fake
	deadline time.Time
	// sets records every deadline set.
	sets []time.Time
	// unchecked: reads never fail on the deadline (it is on another clock).
	unchecked bool
}

func (c *conn) setDeadline(_ http.ResponseWriter, t time.Time) error {
	c.deadline = t
	c.sets = append(c.sets, t)
	return nil
}

// step is wait then n bytes.
type step struct {
	wait time.Duration
	n    int
}

// connBody is net/http's body on conn: data's bytes ('a' when data is nil),
// in steps, then io.EOF.
type connBody struct {
	c       *conn
	steps   []step
	data    []byte
	pending int
	sent    int
	reads   int
}

func (b *connBody) Read(p []byte) (int, error) {
	b.reads++
	if b.pending == 0 {
		if len(b.steps) == 0 {
			return 0, io.EOF
		}
		s := b.steps[0]
		b.steps = b.steps[1:]
		b.c.clk.Advance(s.wait)
		if !b.c.unchecked && !b.c.deadline.IsZero() && !b.c.clk.Now().Before(b.c.deadline) {
			return 0, os.ErrDeadlineExceeded
		}
		b.pending = s.n
	}
	n := min(len(p), b.pending)
	for i := range n {
		if b.data != nil {
			p[i] = b.data[b.sent+i]
		} else {
			p[i] = 'a'
		}
	}
	b.pending -= n
	b.sent += n
	return n, nil
}

func (b *connBody) Close() error { return nil }

// every is count steps of n bytes, each after wait.
func every(count int, wait time.Duration, n int) []step {
	out := make([]step, count)
	for i := range out {
		out[i] = step{wait, n}
	}
	return out
}

// edgeOver is bodyEdge over h on clk, its deadline recorded on a new conn.
func edgeOver(h http.Handler, clk *clock.Fake) (bodyEdge, *conn) {
	c := &conn{clk: clk}
	return bodyEdge{handler: h, clock: clk, deadline: c.setDeadline}, c
}

// signedIn is a user's header: only a signed-in caller's body reaches the
// handler of an operation of unboundedBodies (DESIGN 9.1, amendment 571).
var signedIn = hdr("Authorization", "Bearer user")

// send serves one request through bodyEdge whose body arrives in steps (data
// its bytes, nil for 'a's); it returns the answer, the connection and the
// body.
func send(t *testing.T, h http.Handler, clk *clock.Fake, method, path string, header http.Header, data []byte, steps []step) (*httptest.ResponseRecorder, *conn, *connBody) {
	t.Helper()
	e, c := edgeOver(h, clk)
	body := &connBody{c: c, steps: steps, data: data}
	r := httptest.NewRequest(method, path, body)
	for k, v := range header {
		r.Header[k] = v
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r)
	return rec, c, body
}

// ownRead is what an upload-shaped handler saw of its body.
type ownRead struct {
	n       int64
	stalled bool
}

// seenReads is what the runs of an uploadOp saw, in order.
type seenReads = cell.Cell[[]ownRead]

// last is what the latest run saw.
func last(t *testing.T, seen *seenReads) ownRead {
	t.Helper()
	all := cell.Do(seen, func(v *[]ownRead) []ownRead { return append([]ownRead(nil), *v...) })
	if len(all) == 0 {
		t.Fatal("the handler did not run")
	}
	return all[len(all)-1]
}

// uploadOp registers op as an operation that reads its body itself, as the
// upload handlers do: a failed read answers 408 when the Call says the body
// stalled (DESIGN 9.1, amendments 569 and 570) and 400 otherwise. Each run
// records what it read in seen, when seen is not nil.
func uploadOp(op contractOp, limit int64, seen *seenReads) Registration {
	return func(api *API) {
		Register(api, Operation{
			Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent,
			Request:      &huma.RequestBody{Content: map[string]*huma.MediaType{"application/octet-stream": {}}},
			MaxBodyBytes: limit,
		}, func(c *Call, _ *none) (*none, error) {
			n, err := io.Copy(io.Discard, c.R.Body)
			if seen != nil {
				r := ownRead{n: n, stalled: c.BodyStalled()}
				cell.Do(seen, func(v *[]ownRead) struct{} { *v = append(*v, r); return struct{}{} })
			}
			switch {
			case err == nil:
				return nil, nil
			case c.BodyStalled():
				return nil, problem.Refuse(problem.AboutRequestTimeout, err)
			default:
				return nil, BadRequest(err)
			}
		})
	}
}

func fakeClock(cfg Config) *clock.Fake {
	return cfg.Clock.(*clock.Fake)
}

func TestBodyDeadlineValues(t *testing.T) {
	if DefaultBodyReadTimeout != 60*time.Second || BodyStallWindow != 60*time.Second || BodyStallBytes != 64<<10 {
		t.Fatalf("%v %v %d", DefaultBodyReadTimeout, BodyStallWindow, BodyStallBytes)
	}
}

// cellBody is net/http's body under one cell: each Read takes wait on the
// fake clock and answers n bytes and err.
type cellBody struct {
	clk      *clock.Fake
	wait     time.Duration
	n        int
	err      error
	closeErr error
	reads    int
	closes   int
}

func (b *cellBody) Read(p []byte) (int, error) {
	b.reads++
	b.clk.Advance(b.wait)
	return min(b.n, len(p)), b.err
}

func (b *cellBody) Close() error { b.closes++; return b.closeErr }

// Every cell of DESIGN 9.1's (state, event) table (amendment 570), against
// the recording seam: the state after, the deadlines set, the answer, and
// what reached net/http's body.
func TestBodyTableCells(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	errOther := errors.New("connection reset")
	errClose := errors.New("close failed")
	type tableCell struct {
		name  string
		state bodyState
		// prior failure of a failed body, and its stalled mark
		priorErr     error
		priorStalled bool
		// meter before the event
		waited, bound time.Duration
		// net/http's body
		body cellBody
		// the event: "read", "close", "set" or "return"
		event string

		wantState   bodyState
		wantSets    []time.Duration // after t0
		wantN       int
		wantErr     error
		wantReads   int
		wantCloses  int
		wantStalled bool
		wantBound   time.Duration // after t0; 0 is none
		wantWaited  time.Duration
		wantArrived int64
	}
	cells := []tableCell{
		// none
		{name: "none Read", state: bodyNone, event: "read", wantState: bodyNone, wantErr: io.EOF},
		{name: "none Close", state: bodyNone, event: "close", wantState: bodyNone},
		{name: "none SetReadDeadline", state: bodyNone, event: "set", wantState: bodyNone, wantBound: 5 * time.Second},
		{name: "none return", state: bodyNone, event: "return", wantState: bodyNone},
		// open
		{name: "open Read bytes", state: bodyOpen, body: cellBody{wait: 2 * time.Second, n: 100}, event: "read",
			wantState: bodyOpen, wantSets: []time.Duration{BodyStallWindow}, wantN: 100, wantReads: 1, wantWaited: 2 * time.Second, wantArrived: 100},
		{name: "open Read restarts the window at BodyStallBytes", state: bodyOpen, waited: 50 * time.Second,
			body: cellBody{wait: 3 * time.Second, n: int(BodyStallBytes)}, event: "read",
			wantState: bodyOpen, wantSets: []time.Duration{10 * time.Second}, wantN: int(BodyStallBytes), wantReads: 1},
		{name: "open Read EOF", state: bodyOpen, body: cellBody{n: 7, err: io.EOF}, event: "read",
			wantState: bodyEnded, wantSets: []time.Duration{BodyStallWindow}, wantN: 7, wantErr: io.EOF, wantReads: 1, wantArrived: 7},
		{name: "open Read timeout", state: bodyOpen, waited: 20 * time.Second, body: cellBody{wait: 40 * time.Second, err: os.ErrDeadlineExceeded}, event: "read",
			wantState: bodyFailed, wantSets: []time.Duration{40 * time.Second}, wantErr: os.ErrDeadlineExceeded, wantReads: 1, wantStalled: true, wantWaited: 60 * time.Second},
		{name: "open Read other error", state: bodyOpen, body: cellBody{err: errOther}, event: "read",
			wantState: bodyFailed, wantSets: []time.Duration{BodyStallWindow}, wantErr: errOther, wantReads: 1},
		{name: "open Read under a nearer bound", state: bodyOpen, bound: 10 * time.Second, body: cellBody{n: 1}, event: "read",
			wantState: bodyOpen, wantSets: []time.Duration{10 * time.Second}, wantN: 1, wantReads: 1, wantBound: 10 * time.Second, wantArrived: 1},
		{name: "open Read under a farther bound", state: bodyOpen, bound: 90 * time.Second, body: cellBody{n: 1}, event: "read",
			wantState: bodyOpen, wantSets: []time.Duration{BodyStallWindow}, wantN: 1, wantReads: 1, wantBound: 90 * time.Second, wantArrived: 1},
		{name: "open Close", state: bodyOpen, waited: 15 * time.Second, body: cellBody{closeErr: errClose}, event: "close",
			wantState: bodyClosed, wantSets: []time.Duration{45 * time.Second}, wantErr: errClose, wantCloses: 1, wantWaited: 15 * time.Second},
		{name: "open SetReadDeadline", state: bodyOpen, event: "set", wantState: bodyOpen, wantBound: 5 * time.Second},
		{name: "open return", state: bodyOpen, waited: 15 * time.Second, event: "return",
			wantState: bodyOpen, wantSets: []time.Duration{45 * time.Second}, wantWaited: 15 * time.Second},
		{name: "open return under a nearer bound", state: bodyOpen, bound: 5 * time.Second, event: "return",
			wantState: bodyOpen, wantSets: []time.Duration{5 * time.Second}, wantBound: 5 * time.Second},
		// ended
		{name: "ended Read", state: bodyEnded, event: "read", wantState: bodyEnded, wantErr: io.EOF},
		{name: "ended Close", state: bodyEnded, event: "close", wantState: bodyClosed, wantCloses: 1},
		{name: "ended SetReadDeadline", state: bodyEnded, event: "set", wantState: bodyEnded, wantBound: 5 * time.Second},
		{name: "ended return", state: bodyEnded, event: "return", wantState: bodyEnded},
		// failed
		{name: "failed Read", state: bodyFailed, priorErr: os.ErrDeadlineExceeded, priorStalled: true, event: "read",
			wantState: bodyFailed, wantErr: os.ErrDeadlineExceeded, wantStalled: true},
		{name: "failed Close", state: bodyFailed, priorErr: os.ErrDeadlineExceeded, priorStalled: true, event: "close",
			wantState: bodyClosed, wantCloses: 1, wantStalled: true},
		{name: "failed SetReadDeadline", state: bodyFailed, priorErr: errOther, event: "set", wantState: bodyFailed, wantBound: 5 * time.Second},
		{name: "failed return", state: bodyFailed, priorErr: errOther, event: "return", wantState: bodyFailed},
		// closed
		{name: "closed Read", state: bodyClosed, event: "read", wantState: bodyClosed, wantErr: http.ErrBodyReadAfterClose},
		{name: "closed Close", state: bodyClosed, event: "close", wantState: bodyClosed},
		{name: "closed SetReadDeadline", state: bodyClosed, event: "set", wantState: bodyClosed, wantBound: 5 * time.Second},
		{name: "closed return", state: bodyClosed, event: "return", wantState: bodyClosed},
	}
	for _, c := range cells {
		clk := clock.NewFake(t0)
		var sets []time.Time
		body := c.body
		body.clk = clk
		st := meterState{state: c.state, waited: c.waited, err: c.priorErr, stalled: c.priorStalled}
		if c.bound != 0 {
			st.bound = t0.Add(c.bound)
		}
		var under io.ReadCloser
		if c.state != bodyNone {
			under = &body
		}
		m := &bodyMeter{clock: clk, set: func(d time.Time) { sets = append(sets, d) }, body: under, st: cell.New(st)}
		var n int
		var err error
		switch c.event {
		case "read":
			n, err = m.Read(make([]byte, 1<<20))
		case "close":
			err = m.Close()
		case "set":
			rec := httptest.NewRecorder()
			err = (&meterWriter{w: rec, m: m}).SetReadDeadline(t0.Add(5 * time.Second))
		case "return":
			m.finish()
		}
		var want []time.Time
		for _, d := range c.wantSets {
			want = append(want, t0.Add(d))
		}
		var wantBound time.Time
		if c.wantBound != 0 {
			wantBound = t0.Add(c.wantBound)
		}
		after := snapshot(m)
		if after.state != c.wantState || n != c.wantN || !errors.Is(err, c.wantErr) || (c.wantErr == nil) != (err == nil) {
			t.Errorf("%s: state %d n %d err %v, want %d %d %v", c.name, after.state, n, err, c.wantState, c.wantN, c.wantErr)
		}
		if len(sets) != len(want) {
			t.Errorf("%s: deadlines %v, want %v", c.name, sets, want)
		} else {
			for i := range sets {
				if !sets[i].Equal(want[i]) {
					t.Errorf("%s: deadlines %v, want %v", c.name, sets, want)
				}
			}
		}
		if body.reads != c.wantReads || body.closes != c.wantCloses {
			t.Errorf("%s: %d reads %d closes of net/http's body, want %d %d", c.name, body.reads, body.closes, c.wantReads, c.wantCloses)
		}
		if after.stalled != c.wantStalled || !after.bound.Equal(wantBound) || after.waited != c.wantWaited || after.arrived != c.wantArrived || after.reading {
			t.Errorf("%s: %+v", c.name, after)
		}
	}
}

// snapshot is the meter's state.
func snapshot(m *bodyMeter) meterState {
	return cell.Do(m.st, func(s *meterState) meterState { return *s })
}

// A bound set to zero is none again: the next deadline is the stall rule's.
func TestZeroBoundIsNone(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clk := clock.NewFake(t0)
	var sets []time.Time
	m := newBodyMeter(clk, func(d time.Time) { sets = append(sets, d) }, &cellBody{clk: clk, n: 1}, bodyOpen)
	w := &meterWriter{w: httptest.NewRecorder(), m: m}
	_ = w.SetReadDeadline(t0.Add(time.Second))
	_ = w.SetReadDeadline(time.Time{})
	m.finish()
	if len(sets) != 1 || !sets[0].Equal(t0.Add(BodyStallWindow)) {
		t.Fatalf("%v", sets)
	}
}

// A Close or return while a read is in flight (a reader the handler left
// running) counts the read's time so far as waited, so it sets the same d
// as the read in flight, never a later one.
func TestInFlightReadCounts(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := meterState{state: bodyOpen, waited: 20 * time.Second, reading: true, readStart: t0.Add(-10 * time.Second)}
	if got := s.finish(t0); !got.setD || !got.d.Equal(t0.Add(30*time.Second)) {
		t.Fatalf("return %+v", got)
	}
	if got := s.close(t0); !got.setD || !got.close || !got.d.Equal(t0.Add(30*time.Second)) || s.state != bodyClosed {
		t.Fatalf("close %+v, %d", got, s.state)
	}
	// The read then returns into a closed body: its time counts, the state
	// stays closed.
	s.endRead(15*time.Second, 3, nil, false, false)
	if s.state != bodyClosed || s.reading || s.waited != 35*time.Second || s.arrived != 3 {
		t.Fatalf("%+v", s)
	}
}

// meterWriter passes the answer through to net/http's writer and unwraps
// to it; http.ResponseController's read deadline stops at it.
func TestMeterWriterForwards(t *testing.T) {
	rec := httptest.NewRecorder()
	m := newBodyMeter(clock.NewFake(time.Unix(0, 0)), func(time.Time) { t.Fatal("the connection was touched") }, nil, bodyNone)
	w := &meterWriter{w: rec, m: m}
	w.Header().Set("X-A", "b")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte("hi"))
	w.Flush()
	if rec.Code != http.StatusAccepted || rec.Header().Get("X-A") != "b" || rec.Body.String() != "hi" || !rec.Flushed || w.Unwrap() != rec {
		t.Fatalf("%d %v %q %v", rec.Code, rec.Header(), rec.Body.String(), rec.Flushed)
	}
	at := time.Unix(100, 0)
	if err := http.NewResponseController(w).SetReadDeadline(at); err != nil || !snapshot(m).bound.Equal(at) {
		t.Fatalf("%v %v", err, snapshot(m).bound)
	}
	var _ http.Flusher = w
	if _, ok := any(w).(http.Hijacker); ok {
		t.Fatal("meterWriter hijacks")
	}
}

// A request with no body gets no meter: r.Body stays net/http's, nothing
// is set, and BodyStalled is false.
func TestNoBodyIsNone(t *testing.T) {
	clk := clock.NewFake(time.Unix(0, 0))
	var got io.ReadCloser
	var stalled bool
	e, c := edgeOver(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Body
		stalled = (&Call{R: r}).BodyStalled()
		_ = http.NewResponseController(w).SetReadDeadline(time.Unix(1, 0))
	}), clk)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	e.ServeHTTP(httptest.NewRecorder(), r)
	if got != http.NoBody || stalled || len(c.sets) != 0 {
		t.Fatalf("%T %v %v", got, stalled, c.sets)
	}
}

// The return cell runs when the handler panics too (here a nil
// HandlerFunc, whose call panics).
func TestReturnCellRunsOnPanic(t *testing.T) {
	clk := clock.NewFake(time.Unix(0, 0))
	var nilHandler http.HandlerFunc
	e, c := edgeOver(nilHandler, clk)
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("abc"))
	func() {
		defer func() { _ = recover() }()
		e.ServeHTTP(httptest.NewRecorder(), r)
	}()
	if len(c.sets) != 1 || !c.sets[0].Equal(clk.Now().Add(BodyStallWindow)) {
		t.Fatalf("%v", c.sets)
	}
}

// A body the operation reads itself is cut when the meter has waited 60 s
// inside its reads without 64 KiB arriving: the handler sees BodyStalled
// and answers about/request-timeout (408). Each Read set its d; after the
// failed read nothing is set.
func TestStalledOwnBodyIs408(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/assets"]
	seen := cell.New[[]ownRead](nil)
	cfg := baseConfig(w, uploadOp(op, -1, seen))
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)
	t0 := clk.Now()

	rec, c, body := send(t, h, clk, op.Method, op.Path, signedIn, nil, []step{{time.Second, 10 << 10}, {60 * time.Second, 10 << 10}})
	p := problemOf(t, rec)
	got := last(t, seen)
	if rec.Code != http.StatusRequestTimeout || p["type"] != "about:blank" || p["status"] != float64(408) || !got.stalled || got.n != 10<<10 {
		t.Fatalf("%d %v, %+v", rec.Code, p, got)
	}
	// d of the first read is t0 + 60 s; of each later one, t0 + 1 s +
	// (60 s − 1 s): the second step's wait is inside the failed read.
	if len(c.sets) != body.reads || body.reads < 2 {
		t.Fatalf("deadlines %v, %d reads", c.sets, body.reads)
	}
	for _, d := range c.sets {
		if !d.Equal(t0.Add(BodyStallWindow)) {
			t.Fatalf("deadlines %v", c.sets)
		}
	}
}

// Time the handler spends between reads is not the client's: only time
// inside the meter's reads counts against the window.
func TestHandlerTimeIsNotTheClients(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/assets"]
	type outcome struct {
		errs    []error
		stalled bool
	}
	seen := cell.New(outcome{})
	var cfg Config
	cfg = baseConfig(w, func(api *API) {
		Register(api, Operation{
			Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent,
			Request:      &huma.RequestBody{Content: map[string]*huma.MediaType{"application/octet-stream": {}}},
			MaxBodyBytes: -1,
		}, func(c *Call, _ *none) (*none, error) {
			buf := make([]byte, 1<<10)
			var errs []error
			for range 3 {
				_, err := c.R.Body.Read(buf)
				errs = append(errs, err)
				// The handler works 1000 s after each read.
				fakeClock(cfg).Advance(1000 * time.Second)
			}
			o := outcome{errs: errs, stalled: c.BodyStalled()}
			cell.Do(seen, func(v *outcome) struct{} { *v = o; return struct{}{} })
			return nil, nil
		})
	})
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)
	t0 := clk.Now()
	_, c, _ := send(t, h, clk, op.Method, op.Path, signedIn, nil, []step{{50 * time.Second, 1 << 10}, {9 * time.Second, 1 << 10}, {2 * time.Second, 1 << 10}})
	got := cell.Do(seen, func(v *outcome) outcome { return *v })
	if len(got.errs) != 3 || got.errs[0] != nil || got.errs[1] != nil || !errors.Is(got.errs[2], os.ErrDeadlineExceeded) || !got.stalled {
		t.Fatalf("%+v", got)
	}
	// First: t0 + 60 s. Second: now t0 + 1050 s, waited 50 s. Third: now
	// t0 + 2059 s, waited 59 s; the read takes 2 s and fails. Nothing after.
	want := []time.Time{t0.Add(60 * time.Second), t0.Add(1060 * time.Second), t0.Add(2060 * time.Second)}
	if len(c.sets) != len(want) {
		t.Fatalf("deadlines %v", c.sets)
	}
	for i := range want {
		if !c.sets[i].Equal(want[i]) {
			t.Fatalf("deadline %d is %v, want %v", i, c.sets[i], want[i])
		}
	}
}

// A slow but live body is not cut, whatever its total time: 32 KiB every
// 29 s reaches 64 KiB inside each window. 32 KiB every 31 s does not, and is
// cut in the second step. Each Read sets one deadline, and nothing is set
// once the body has ended.
func TestSlowLiveOwnBodyIsNotCut(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/assets"]
	seen := cell.New[[]ownRead](nil)
	cfg := baseConfig(w, uploadOp(op, -1, seen))
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)

	t0 := clk.Now()
	rec, c, body := send(t, h, clk, op.Method, op.Path, signedIn, nil, every(40, 29*time.Second, 32<<10))
	got := last(t, seen)
	if rec.Code != http.StatusNoContent || got.stalled || got.n != 40*32<<10 {
		t.Fatalf("%d %s, %+v", rec.Code, rec.Body.String(), got)
	}
	if elapsed := clk.Now().Sub(t0); elapsed <= 10*BodyStallWindow {
		t.Fatalf("the body took only %v", elapsed)
	}
	if len(c.sets) != body.reads {
		t.Fatalf("%d deadlines for %d reads", len(c.sets), body.reads)
	}
	for i, d := range c.sets {
		if d.Before(clk.Now().Add(-40*29*time.Second)) || d.IsZero() {
			t.Fatalf("deadline %d is %v", i, d)
		}
	}

	rec, _, body = send(t, h, clk, op.Method, op.Path, signedIn, nil, every(40, 31*time.Second, 32<<10))
	got = last(t, seen)
	if rec.Code != http.StatusRequestTimeout || !got.stalled || got.n != 32<<10 || body.sent != 32<<10 {
		t.Fatalf("31 s steps: %d, %+v", rec.Code, got)
	}
}

// A read that fails for another reason (the body limit, above the meter) is
// not a stall; the body is still open when the chain returns, so the return
// cell sets its d for net/http's discard.
func TestOwnBodyLimitIsNotAStall(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/assets/search/by-image"]
	seen := cell.New[[]ownRead](nil)
	cfg := baseConfig(w, uploadOp(op, 0, seen))
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)
	rec, c, body := send(t, h, clk, op.Method, op.Path, nil, nil, []step{{0, int(DefaultMaxBodyBytes) + 1}})
	got := last(t, seen)
	if rec.Code != http.StatusBadRequest || got.stalled {
		t.Fatalf("%d, %+v", rec.Code, got)
	}
	if len(c.sets) != body.reads+1 || !c.sets[len(c.sets)-1].Equal(clk.Now().Add(BodyStallWindow)) {
		t.Fatalf("%d deadlines for %d reads, last %v", len(c.sets), body.reads, c.sets[len(c.sets)-1])
	}
}

// A body left unread when the chain returns gets the return cell's d for
// net/http's discard, whoever answered: a guard's refusal, a handler that
// reads nothing (and tries to clear the deadline through its writer), a
// request no operation claims, and gin's trailing-slash redirect, which runs
// no middleware.
func TestUnreadBodyGetsTheReturnDeadline(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	cfg := baseConfig(w, stub(op, func(c *Call) error {
		return http.NewResponseController(c.W).SetReadDeadline(time.Time{})
	}))
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)
	for _, c := range []struct {
		name   string
		path   string
		header http.Header
		status int
	}{
		{"guard refusal", op.Path, nil, http.StatusUnauthorized},
		{"handler reads nothing", op.Path, hdr("Authorization", "Bearer user"), http.StatusNoContent},
		{"no route", "/api/v1/no/such/route", nil, http.StatusNotFound},
		{"trailing-slash redirect", op.Path + "/", nil, http.StatusTemporaryRedirect},
	} {
		rec, cn, body := send(t, h, clk, op.Method, c.path, c.header, nil, []step{{0, 1 << 10}})
		if rec.Code != c.status || body.sent != 0 {
			t.Fatalf("%s: %d, %d bytes read", c.name, rec.Code, body.sent)
		}
		if len(cn.sets) != 1 || !cn.sets[0].Equal(clk.Now().Add(BodyStallWindow)) {
			t.Fatalf("%s: deadlines %v", c.name, cn.sets)
		}
	}
}

// A body huma reads: each Read sets d, huma's own whole-body deadline is
// only the meter's bound (its set and its clear never reach the connection),
// and nothing is set once the body has ended.
func TestHumaBodyThroughTheMeter(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	calls := 0
	cfg := baseConfig(w, jsonOp(op, 0, &calls))
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)
	data := []byte(`{"x":"a"}`)
	rec, c, body := send(t, h, clk, op.Method, op.Path, hdr("Authorization", "Bearer user", "Content-Type", "application/json"), data, []step{{0, len(data)}})
	if rec.Code != http.StatusNoContent || calls != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	// The fake clock is behind real time, so huma's bound (real now + 60 s)
	// is the farther and d is the stall rule's.
	if len(c.sets) != body.reads || len(c.sets) == 0 {
		t.Fatalf("%d deadlines for %d reads", len(c.sets), body.reads)
	}
	for _, d := range c.sets {
		if !d.Equal(clk.Now().Add(BodyStallWindow)) {
			t.Fatalf("deadlines %v", c.sets)
		}
	}
}

// huma's whole-body deadline is the meter's bound: with the clock ahead of
// real time, d is huma's instant (real now + BodyReadTimeout).
func TestHumaBoundIsTheNearer(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/auth/login/options"]
	cfg := baseConfig(w, func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent, BodyReadTimeout: 5 * time.Second},
			func(*Call, *bodyInput) (*none, error) { return nil, nil })
	})
	h := mustBind(t, cfg)
	clk := clock.NewFake(clock.System().Now().Add(time.Hour))
	data := []byte(`{"x":"a"}`)
	e, c := edgeOver(h, clk)
	// The bound is on real time and the fake clock is ahead of it: the
	// scripted connection does not judge it.
	c.unchecked = true
	r := httptest.NewRequest(op.Method, op.Path, &connBody{c: c, data: data, steps: []step{{0, len(data)}}})
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	before := clock.System().Now()
	e.ServeHTTP(rec, r)
	after := clock.System().Now()
	if rec.Code != http.StatusNoContent || len(c.sets) == 0 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body.String(), c.sets)
	}
	for _, d := range c.sets {
		if d.Before(before.Add(5*time.Second)) || d.After(after.Add(5*time.Second)) {
			t.Fatalf("deadline %v outside [%v, %v] + 5 s", d, before, after)
		}
	}
}

// huma's read past d fails on its deadline: huma answers 408,
// about/request-timeout, the handler never runs, and nothing is set after
// the failed read.
func TestHumaBodyPastDIs408(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	calls := 0
	cfg := baseConfig(w, jsonOp(op, 0, &calls))
	clk := fakeClock(cfg)
	h := mustBind(t, cfg)
	rec, c, _ := send(t, h, clk, op.Method, op.Path, hdr("Authorization", "Bearer user", "Content-Type", "application/json"), nil, []step{{61 * time.Second, 5}})
	p := problemOf(t, rec)
	if rec.Code != http.StatusRequestTimeout || p["type"] != "about:blank" || p["status"] != float64(408) || calls != 0 || len(c.sets) != 1 {
		t.Fatalf("%d %v, calls %d, deadlines %v", rec.Code, p, calls, c.sets)
	}
}

// A body huma reads has the whole-body default: 0 is 60 s, a positive value
// replaces it, and an operation that reads its own body hands huma -1.
func TestHumaBodyReadTimeout(t *testing.T) {
	albums := byKeyOf(t)["POST /api/v1/albums"]
	assets := byKeyOf(t)["POST /api/v1/assets"]
	api := NewSpecAPI()
	Register(api, Operation{Method: albums.Method, Path: albums.Path, Access: Write, Status: http.StatusNoContent},
		func(*Call, *bodyInput) (*none, error) { return nil, nil })
	uploadOp(assets, -1, nil)(api)
	login := byKeyOf(t)["POST /api/v1/auth/login/options"]
	Register(api, Operation{Method: login.Method, Path: login.Path, Access: Write, Status: http.StatusNoContent, BodyReadTimeout: 5 * time.Second},
		func(*Call, *bodyInput) (*none, error) { return nil, nil })
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]time.Duration{albums.Path: DefaultBodyReadTimeout, assets.Path: -1, login.Path: 5 * time.Second} {
		op := registeredOperation(api.OpenAPI(), http.MethodPost, path)
		if op == nil || op.BodyReadTimeout != want {
			t.Errorf("%s: %v, want %v", path, op, want)
		}
	}
}

// timeoutBody fails on the deadline after its first bytes, as a connection
// whose deadline passed mid-body.
type timeoutBody struct{ r io.Reader }

func (b *timeoutBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if errors.Is(err, io.EOF) {
		return n, os.ErrDeadlineExceeded
	}
	return n, err
}

// huma's 408 for a body read past its deadline is about/request-timeout
// through humaCode, and the handler never runs.
func TestHumaBodyTimeoutIs408(t *testing.T) {
	if humaCode(http.StatusRequestTimeout) != problem.AboutRequestTimeout {
		t.Fatalf("huma's 408 is %s", humaCode(http.StatusRequestTimeout))
	}
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["POST /api/v1/albums"]
	calls := 0
	h := mustBind(t, baseConfig(w, jsonOp(op, 0, &calls)))
	r := httptest.NewRequest(op.Method, op.Path, &timeoutBody{r: bytes.NewReader([]byte(`{"x":`))})
	r.Header.Set("Authorization", "Bearer user")
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	p := problemOf(t, rec)
	if rec.Code != http.StatusRequestTimeout || p["type"] != "about:blank" || p["status"] != float64(408) || calls != 0 {
		t.Fatalf("%d %v, calls %d", rec.Code, p, calls)
	}
}

// Register refuses a negative BodyReadTimeout on any operation and any
// non-zero one on an operation that reads its own body; 0 is allowed on both.
func TestRegisterRefusesBodyReadTimeouts(t *testing.T) {
	albums := byKeyOf(t)["POST /api/v1/albums"]
	assets := byKeyOf(t)["POST /api/v1/assets"]
	reg := func(op contractOp, own bool, d time.Duration) error {
		api := NewSpecAPI()
		o := Operation{Method: op.Method, Path: op.Path, Access: Write, Status: http.StatusNoContent, BodyReadTimeout: d}
		if own {
			o.Request = &huma.RequestBody{Content: map[string]*huma.MediaType{"application/octet-stream": {}}}
		}
		Register(api, o, func(*Call, *none) (*none, error) { return nil, nil })
		return api.Err()
	}
	for _, c := range []struct {
		name string
		op   contractOp
		own  bool
		d    time.Duration
		want string
	}{
		{"huma -1", albums, false, -1, "it is 0 or positive"},
		{"huma -1s", albums, false, -time.Second, "it is 0 or positive"},
		{"own -1", assets, true, -1, "it is 0 or positive"},
		{"own 5s", assets, true, 5 * time.Second, "with Request"},
	} {
		if err := reg(c.op, c.own, c.d); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	for _, c := range []struct {
		name string
		op   contractOp
		own  bool
		d    time.Duration
	}{
		{"huma 0", albums, false, 0},
		{"huma 5s", albums, false, 5 * time.Second},
		{"own 0", assets, true, 0},
	} {
		if err := reg(c.op, c.own, c.d); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
