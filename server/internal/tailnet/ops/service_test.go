package ops

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/tailnet"
)

const domain = "lumilio.tail1234.ts.net"

// state is everything the fakes hold, under one cell.
type state struct {
	enabled   bool
	switchErr error
	node      tailnet.Node
	startErr  error
	certErr   error
	// expires is when the certificate ends; start gives it 90 days.
	expires  time.Time
	webEnded bool
	// looks counts the looks at a node that serves. The question whether it
	// still does is the last thing before the pause.
	looks int
	// atDrain is the status while the last requests end.
	atDrain tailnet.State
	// calls are the names of the calls made, in order; made the instants at
	// which a node was made.
	calls []string
	made  []time.Time
	certs []time.Time
}

type rig struct {
	t       *testing.T
	clk     *clock.Fake
	st      *cell.Cell[state]
	changed wait.Signal
	svc     *Service
	group   *run.Group
	stop    *wait.Stop
	log     *syncBuffer
}

// syncBuffer is a log several goroutines write.
type syncBuffer struct{ b *cell.Cell[bytes.Buffer] }

func (s syncBuffer) Write(p []byte) (int, error) {
	return cell.Do(s.b, func(b *bytes.Buffer) int { n, _ := b.Write(p); return n }), nil
}

func (r *rig) do(f func(*state)) {
	cell.Do(r.st, func(s *state) struct{} { f(s); return struct{}{} })
}

func (r *rig) TailscaleEnabled(wait.Deadline) (bool, error) {
	s := cell.Do(r.st, func(s *state) state { return *s })
	return s.enabled, s.switchErr
}
func (r *rig) Changed() *wait.Signal { return &r.changed }

func (r *rig) set(enabled bool) {
	r.do(func(s *state) { s.enabled = enabled })
	r.changed.Notify()
}

type fakeNode struct{ r *rig }

func (n fakeNode) call(name string) state {
	return cell.Do(n.r.st, func(s *state) state { s.calls = append(s.calls, name); return *s })
}
func (n fakeNode) Start() error { return n.call("start").startErr }

// Status answers from memory, as the real one does: no budget runs out on it
// however fast the test's clock goes.
func (n fakeNode) Status(context.Context) (tailnet.Node, error) {
	return cell.Do(n.r.st, func(s *state) tailnet.Node { return s.node }), nil
}
func (n fakeNode) SignIn(context.Context) error { n.call("sign-in"); return nil }
func (n fakeNode) Certificate(_ context.Context, d string) (time.Time, error) {
	n.r.do(func(s *state) { s.certs = append(s.certs, n.r.clk.Now()) })
	s := n.call("certificate " + d)
	if s.certErr != nil {
		return time.Time{}, s.certErr
	}
	return s.expires, nil
}
func (n fakeNode) Listen() (net.Listener, error) { n.call("listen"); return nil, nil }
func (n fakeNode) Close() error                  { n.call("close"); return nil }

type fakeWeb struct{ r *rig }

func (w fakeWeb) Wait(wait.Deadline) error {
	if cell.Do(w.r.st, func(s *state) bool { s.looks++; return s.webEnded }) {
		return nil
	}
	return wait.ErrTimeout
}
func (w fakeWeb) Shutdown(wait.Deadline) error {
	status := w.r.svc.Status().State
	w.r.do(func(s *state) { s.calls, s.atDrain = append(s.calls, "drain"), status })
	return nil
}

func start(t *testing.T, initial state) *rig {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if initial.expires.IsZero() {
		initial.expires = clk.Now().Add(90 * 24 * time.Hour)
	}
	r := &rig{t: t, clk: clk, st: cell.New(initial), group: run.NewGroup(clk), stop: wait.NewStop(clk), log: &syncBuffer{cell.New(bytes.Buffer{})}}
	r.svc = New(Config{
		Clock: clk, Group: r.group, Settings: r,
		NewNode: func() (Node, error) {
			r.do(func(s *state) { s.made = append(s.made, clk.Now()) })
			return fakeNode{r}, nil
		},
		Serve: func(net.Listener, http.Handler) Web {
			r.do(func(s *state) { s.calls = append(s.calls, "serve") })
			return fakeWeb{r}
		},
		Log: slog.New(slog.NewTextHandler(r.log, nil)),
	})
	r.group.Go("tailnet", func(wait.Deadline) { r.svc.Run(r.stop.Deadline(), http.NotFoundHandler()) })
	return r
}

// until lets time pass, a second at a time, until ok. Time does not wait for
// the service: this shows an order and a least duration, never a most.
func (r *rig) until(what string, ok func(state) bool) {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(cell.Do(r.st, func(s *state) state { return *s })); runtime.Gosched() {
		if time.Now().After(end) {
			r.t.Fatalf("never: %s; status %+v, state %+v", what, r.svc.Status(), cell.Do(r.st, func(s *state) state { return *s }))
		}
		r.clk.Advance(time.Second)
	}
}

// idle is the pause between two looks at a node that serves.
const idle = 30 * time.Second

// look lets the pause after a look at a serving node pass and returns when the
// next one is over, with time standing still meanwhile.
func (r *rig) look() {
	r.t.Helper()
	looks := func() int { return cell.Do(r.st, func(s *state) int { return s.looks }) }
	before := looks()
	r.clk.BlockUntil(2) // the wait for the switch, and the pause
	r.clk.Advance(idle)
	r.still("a further look", func() bool { return looks() > before || r.svc.Status().State == tailnet.Failed })
}

// still waits for ok with time standing still.
func (r *rig) still(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); runtime.Gosched() {
		if time.Now().After(end) {
			r.t.Fatalf("never: %s; status %+v", what, r.svc.Status())
		}
	}
}

func (r *rig) reaches(want tailnet.Status) {
	r.t.Helper()
	r.until(string(want.State), func(state) bool { return r.svc.Status() == want })
}

func (r *rig) calls() []string {
	return cell.Do(r.st, func(s *state) []string { return slices.Clone(s.calls) })
}

// end stops the service and proves that nothing is left running.
func (r *rig) end() {
	r.t.Helper()
	r.stop.Cancel()
	if _, err := r.group.Wait(wait.Quiesce.Start(clock.System())); err != nil {
		r.t.Fatalf("still running: %v", r.group.Running())
	}
	if err := r.group.Errors(); err != nil {
		r.t.Fatal(err)
	}
}

var running = tailnet.Node{Backend: tailnet.BackendRunning, Domains: []string{domain}}

var on = tailnet.Status{State: tailnet.On, URL: "https://" + domain}

func TestOffMakesNoNode(t *testing.T) {
	r := start(t, state{})
	r.changed.Notify()
	r.end()
	if got := r.svc.Status(); got != (tailnet.Status{State: tailnet.Off}) {
		t.Errorf("status %+v", got)
	}
	r.do(func(s *state) {
		if len(s.made) != 0 || len(s.calls) != 0 {
			t.Errorf("made %v, calls %v", s.made, s.calls)
		}
	})
}

// From the switch to the address: a sign-in link, an approval, certificates
// turned on, then a certificate before the first visitor. Switching it off
// drains the requests before the node goes.
func TestFromTheSwitchToTheAddressAndBack(t *testing.T) {
	r := start(t, state{node: tailnet.Node{Backend: "NoState"}})
	r.set(true)
	r.reaches(tailnet.Status{State: tailnet.Starting})
	r.do(func(s *state) {
		s.node = tailnet.Node{Backend: tailnet.BackendNeedsLogin, SignInURL: "https://login/a/secret"}
	})
	r.reaches(tailnet.Status{State: tailnet.NeedsSignIn, SignInURL: "https://login/a/secret"})
	r.do(func(s *state) { s.node = tailnet.Node{Backend: tailnet.BackendNeedsMachine} })
	r.reaches(tailnet.Status{State: tailnet.NeedsApproval})
	r.do(func(s *state) { s.node = tailnet.Node{Backend: tailnet.BackendRunning} })
	r.reaches(tailnet.Status{State: tailnet.NeedsHTTPS})
	r.do(func(s *state) { s.node = running })
	r.reaches(on)
	r.set(false)
	r.reaches(tailnet.Status{State: tailnet.Off})
	r.until("closed", func(s state) bool { return s.calls[len(s.calls)-1] == "close" })
	if got, want := r.calls(), []string{"start", "certificate " + domain, "listen", "serve", "drain", "close"}; !slices.Equal(got, want) {
		t.Errorf("calls %v, want %v", got, want)
	}
	r.do(func(s *state) {
		if s.atDrain != tailnet.Off {
			t.Errorf("%s while the last requests end", s.atDrain)
		}
	})
	// On again is a new node.
	r.set(true)
	r.reaches(on)
	r.end()
	if got := r.calls(); got[len(got)-1] != "close" {
		t.Errorf("the end of the server left the node: %v", got)
	}
	if log := cell.Do(r.log.b, func(b *bytes.Buffer) string { return b.String() }); strings.Contains(log, "secret") {
		t.Errorf("the sign-in link is in the log: %s", log)
	}
}

// A node whose key expired has no link until it is asked for one; a new node
// is given time to ask by itself.
func TestANodeWithoutALinkIsAskedForOne(t *testing.T) {
	r := start(t, state{enabled: true, node: tailnet.Node{Backend: tailnet.BackendNeedsLogin}})
	r.until("sign-in", func(s state) bool { return slices.Contains(s.calls, "sign-in") })
	r.do(func(s *state) {
		if waited := r.clk.Now().Sub(s.made[0]); waited < linkPatience {
			t.Errorf("asked after %v", waited)
		}
	})
	r.end()
}

// An answer under way is not broken off: the node is asked again much later,
// and from the start when it wants a sign-in anew.
func TestWhenALinkIsAskedFor(t *testing.T) {
	var a asker
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		after  time.Duration
		wanted bool
		due    bool
	}{
		{0, false, false},
		{0, true, false},
		{linkPatience - 1, true, false},
		{linkPatience, true, true},
		{linkPatience + time.Minute, true, false},
		{linkPatience + linkAgain, true, true},
		{time.Hour, false, false},
		{time.Hour, true, false},
		{time.Hour + linkPatience, true, true},
	} {
		if got := a.due(c.wanted, start.Add(c.after)); got != c.due {
			t.Errorf("after %v, wanted %t: %t", c.after, c.wanted, got)
		}
	}
}

// A failure closes the node and is not hammered; the switch still works while
// it waits.
func TestAFailedNodeIsMadeAgainAfterAPause(t *testing.T) {
	boom := errors.New("boom")
	for name, c := range map[string]struct {
		broken state
		closed bool
	}{
		"start":       {state{enabled: true, startErr: boom, node: running}, false},
		"certificate": {state{enabled: true, certErr: boom, node: running}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := start(t, c.broken)
			r.reaches(tailnet.Status{State: tailnet.Failed})
			r.do(func(s *state) { s.startErr, s.certErr = nil, nil })
			r.reaches(on)
			if got := slices.Contains(r.calls(), "close"); got != c.closed {
				t.Errorf("closed: %t, want %t", got, c.closed)
			}
			r.do(func(s *state) {
				if pause := s.made[1].Sub(s.made[0]); pause < 15*time.Minute {
					t.Errorf("tried again after %v", pause)
				}
			})
			r.end()

			r = start(t, c.broken)
			r.reaches(tailnet.Status{State: tailnet.Failed})
			r.set(false)
			r.reaches(tailnet.Status{State: tailnet.Off})
			r.end()
		})
	}
}

// The certificate in use is looked at again, and a look that fails does not
// take the server off the tailnet.
func TestTheCertificateIsCheckedHourly(t *testing.T) {
	r := start(t, state{enabled: true, node: running})
	r.reaches(on)
	r.do(func(s *state) { s.certErr = errors.New("rate limited") })
	r.until("three checks", func(s state) bool { return len(s.certs) >= 3 })
	if got := r.svc.Status(); got != on {
		t.Errorf("status %+v", got)
	}
	r.do(func(s *state) {
		if first := s.certs[1].Sub(s.certs[0]); first < time.Hour {
			t.Errorf("checked after %v", first)
		}
		if len(s.made) != 1 {
			t.Errorf("%d nodes", len(s.made))
		}
	})
	r.end()
}

// Without a valid certificate no visitor gets in, so the node fails, and is on
// again with the next certificate. That it is not renewed is said before.
func TestACertificateThatRunsOut(t *testing.T) {
	end := time.Date(2026, 1, 2, 6, 30, 0, 0, time.UTC)
	r := start(t, state{enabled: true, node: running, expires: end})
	r.still("on", func() bool { return r.svc.Status() == on })
	r.do(func(s *state) { s.certErr = errors.New("rate limited") })
	for r.svc.Status().State != tailnet.Failed {
		r.look()
	}
	if now := r.clk.Now(); now.Before(end) || now.Sub(end) > idle {
		t.Errorf("failed at %v", now)
	}
	if log := cell.Do(r.log.b, func(b *bytes.Buffer) string { return b.String() }); !strings.Contains(log, "not being renewed") {
		t.Errorf("no warning: %s", log)
	}
	r.do(func(s *state) { s.certErr, s.expires = nil, r.clk.Now().Add(90*24*time.Hour) })
	r.reaches(on)
	r.end()
}

// A node that gave up by itself is a failure, and the log has its reason.
func TestANodeThatStopsByItself(t *testing.T) {
	r := start(t, state{enabled: true, node: tailnet.Node{Backend: tailnet.BackendStopped, Problems: []string{"tailnet requires logging"}}})
	r.reaches(tailnet.Status{State: tailnet.Failed})
	if log := cell.Do(r.log.b, func(b *bytes.Buffer) string { return b.String() }); !strings.Contains(log, "network flow logs on: tailnet requires logging") {
		t.Errorf("log: %s", log)
	}
	r.end()
}

func TestAWebServerThatEndsFailsTheNode(t *testing.T) {
	r := start(t, state{enabled: true, node: running})
	r.reaches(on)
	r.do(func(s *state) { s.webEnded = true })
	r.reaches(tailnet.Status{State: tailnet.Failed})
	r.until("drain", func(s state) bool { return slices.Contains(s.calls, "drain") })
	r.do(func(s *state) {
		if s.atDrain != tailnet.Failed {
			t.Errorf("%s while the last requests end", s.atDrain)
		}
	})
	r.end()
}

// A switch that cannot be read is read again; it neither starts nor stops a
// node.
func TestASwitchThatCannotBeRead(t *testing.T) {
	r := start(t, state{enabled: true, switchErr: errors.New("busy"), node: running})
	r.do(func(s *state) { s.switchErr = nil })
	r.reaches(on)
	r.do(func(s *state) { s.switchErr = errors.New("busy") })
	r.changed.Notify()
	r.do(func(s *state) { s.switchErr, s.enabled = nil, false })
	r.reaches(tailnet.Status{State: tailnet.Off})
	r.end()
}
