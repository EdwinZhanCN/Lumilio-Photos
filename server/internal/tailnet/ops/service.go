// Package ops runs the server's Tailscale node while the administrator's
// switch is on. Service.Run is the one goroutine that owns the node: it makes
// it, follows it from the sign-in to the certificate, serves the HTTP edge on
// it, and takes it down when the switch goes off or the server stops.
package ops

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/tailnet"
)

// certificateCheck is how often the certificate in use is looked at, which is
// what renews it on a server nobody visits.
const certificateCheck = time.Hour

// renewalLate is how long before its end a certificate is renewed at the
// latest when all is well: Tailscale renews one in the background, weeks ahead,
// and tells nobody when that fails.
const renewalLate = 7 * 24 * time.Hour

// A node that nobody knows asks for a sign-in link by itself; one whose key
// expired, or whose link grew old, does not. So a node that wants a sign-in is
// told to ask after linkPatience, and again every linkAgain: asking anew breaks
// off an answer that is still under way, and is nothing while the link is good.
const (
	linkPatience = 10 * time.Second
	linkAgain    = 5 * time.Minute
)

// asker says when a node is told to ask for a sign-in link. Zero, nobody needs
// one.
type asker struct{ at time.Time }

func (a *asker) due(wanted bool, now time.Time) bool {
	switch {
	case !wanted:
		a.at = time.Time{}
	case a.at.IsZero():
		a.at = now.Add(linkPatience)
	case !now.Before(a.at):
		a.at = now.Add(linkAgain)
		return true
	}
	return false
}

// Settings is the administrator's switch.
type Settings interface {
	TailscaleEnabled(dl wait.Deadline) (bool, error)
	// Changed is notified after the switch may have changed.
	Changed() *wait.Signal
}

// Node is a Tailscale node; internal/native/tailscale has the real one. Close
// is called only after a Start that succeeded.
type Node interface {
	Start() error
	Status(ctx context.Context) (tailnet.Node, error)
	SignIn(ctx context.Context) error
	// Certificate makes sure of a valid certificate and says when it ends.
	Certificate(ctx context.Context, domain string) (time.Time, error)
	Listen() (net.Listener, error)
	Close() error
}

// Web is an HTTP server on the node's listener.
type Web interface {
	// Wait returns once it stopped, with its error.
	Wait(dl wait.Deadline) error
	Shutdown(dl wait.Deadline) error
}

// Config is what New needs.
type Config struct {
	Clock    clock.Clock
	Group    *run.Group
	Settings Settings
	// NewNode makes the node, each time the switch goes on.
	NewNode func() (Node, error)
	// Serve serves h on l.
	Serve func(l net.Listener, h http.Handler) Web
	Log   *slog.Logger
}

// Service is the unit's operations.
type Service struct {
	cfg    Config
	status *cell.Cell[tailnet.Status]
}

// New returns the service. Nothing runs until Run.
func New(cfg Config) *Service {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, status: cell.New(tailnet.Status{State: tailnet.Off})}
}

// Status is where the node stands.
func (s *Service) Status() tailnet.Status {
	return cell.Do(s.status, func(st *tailnet.Status) tailnet.Status { return *st })
}

func (s *Service) publish(next tailnet.Status) {
	before := cell.Do(s.status, func(st *tailnet.Status) tailnet.Status {
		old := *st
		*st = next
		return old
	})
	if before.State != next.State || before.URL != next.URL {
		s.cfg.Log.Info("Tailscale", "state", next.State, "url", next.URL)
	}
}

// Run serves h on the tailnet whenever the switch is on, until stop ends.
func (s *Service) Run(stop wait.Deadline, h http.Handler) {
	changed := s.cfg.Settings.Changed().Waiter()
	for stop.Err() == nil {
		on, err := s.cfg.Settings.TailscaleEnabled(stop)
		switch {
		case err != nil:
			s.cfg.Log.Warn("reading the Tailscale switch failed", "err", err)
			_ = changed.Wait(stop.Within(wait.TailnetPoll))
		case on:
			s.session(stop, h)
			s.publish(tailnet.Status{State: tailnet.Off})
		default:
			_ = changed.Wait(stop)
		}
	}
}

// session holds a node from the switch going on until it goes off or stop
// ends. A node that fails is made again after a pause.
func (s *Service) session(stop wait.Deadline, h http.Handler) {
	on, off := stop.WithCancel()
	defer off()
	s.cfg.Group.Go("tailnet-switch", func(wait.Deadline) { s.watchSwitch(on, off) })
	var never wait.Signal
	for on.Err() == nil {
		s.publish(tailnet.Status{State: tailnet.Starting})
		s.serve(on, h)
		_ = never.Waiter().Wait(on.Within(wait.TailnetRetry))
	}
}

// watchSwitch calls off once the switch is off; it ends with on.
func (s *Service) watchSwitch(on wait.Deadline, off func()) {
	changed := s.cfg.Settings.Changed().Waiter()
	for on.Err() == nil {
		enabled, err := s.cfg.Settings.TailscaleEnabled(on)
		switch {
		case err != nil:
			_ = changed.Wait(on.Within(wait.TailnetPoll))
		case !enabled:
			off()
		default:
			_ = changed.Wait(on)
		}
	}
}

// serve runs one node until on ends or the node fails, and says which at once:
// what is still open then may take its time. Whatever it made is gone when it
// returns.
func (s *Service) serve(on wait.Deadline, h http.Handler) {
	node, err := s.cfg.NewNode()
	if err == nil {
		err = node.Start()
	}
	if err != nil {
		s.ended(on, err)
		return
	}
	web, err := s.follow(on, node, h)
	s.ended(on, err)
	if web != nil {
		if err := web.Shutdown(wait.TailnetDrain.Start(s.cfg.Clock)); err != nil {
			s.cfg.Log.Warn("requests over Tailscale were cut off", "err", err)
		}
	}
	if err := node.Close(); err != nil {
		s.cfg.Log.Warn("closing the Tailscale node failed", "err", err)
	}
}

func (s *Service) ended(on wait.Deadline, err error) {
	if on.Err() != nil {
		s.publish(tailnet.Status{State: tailnet.Off})
		return
	}
	s.cfg.Log.Error("the Tailscale node failed and will be started again", "err", err)
	s.publish(tailnet.Status{State: tailnet.Failed})
}

// follow takes a started node from the sign-in to the address and watches over
// it until on ends or the node fails. It returns what serves on it, if that
// came about.
func (s *Service) follow(on wait.Deadline, node Node, h http.Handler) (web Web, err error) {
	var (
		never     wait.Signal
		certified string    // the domain whose certificate was last checked
		checked   time.Time // and when,
		expires   time.Time // and its end
		link      asker
		problems  []string
	)
	for on.Err() == nil {
		n, err := call(on, wait.TailnetCall, node.Status)
		if err != nil {
			return web, err
		}
		if !slices.Equal(n.Problems, problems) {
			problems = n.Problems
			s.cfg.Log.Info("Tailscale reports on the node", "backend", n.Backend, "problems", problems)
		}
		if n.Backend == tailnet.BackendStopped {
			return web, fmt.Errorf("the node stopped by itself, as it does in a tailnet with network flow logs on: %s", strings.Join(n.Problems, "; "))
		}
		now := s.cfg.Clock.Now()
		if link.due(n.Backend == tailnet.BackendNeedsLogin, now) {
			if _, err := call(on, wait.TailnetCall, func(ctx context.Context) (struct{}, error) { return struct{}{}, node.SignIn(ctx) }); err != nil {
				return web, err
			}
		}
		if domain := n.Domain(); domain != "" && (domain != certified || now.Sub(checked) >= certificateCheck || !now.Before(expires)) {
			if domain != certified {
				expires = time.Time{}
			}
			if !now.Before(expires) {
				s.publish(tailnet.Status{State: tailnet.Starting})
			}
			end, err := call(on, wait.TailnetCertificate, func(ctx context.Context) (time.Time, error) { return node.Certificate(ctx, domain) })
			certified, checked = domain, s.cfg.Clock.Now()
			if err == nil {
				expires = end
			}
			switch {
			case !checked.Before(expires):
				return web, errors.Join(fmt.Errorf("there is no valid certificate for %s", domain), err)
			case err != nil:
				s.cfg.Log.Warn("checking the certificate failed", "expires", expires, "err", err)
			case expires.Sub(checked) < renewalLate:
				s.cfg.Log.Warn("the certificate is not being renewed", "expires", expires)
			}
			if web == nil {
				l, err := node.Listen()
				if err != nil {
					return web, err
				}
				web = s.cfg.Serve(l, h)
			}
		}
		if web != nil {
			if err := web.Wait(wait.TryOnly.Start(s.cfg.Clock)); !errors.Is(err, wait.ErrTimeout) {
				return web, errors.Join(errors.New("serving on the tailnet ended"), err)
			}
		}
		st := tailnet.Assess(n, web != nil)
		s.publish(st)
		pause := wait.TailnetPoll
		if st.State == tailnet.On {
			pause = wait.TailnetIdle
		}
		_ = never.Waiter().Wait(on.Within(pause))
	}
	return web, nil
}

// call makes one call to the node under budget b.
func call[T any](on wait.Deadline, b wait.Budget, f func(context.Context) (T, error)) (T, error) {
	ctx, cancel := on.Within(b).Context()
	defer cancel()
	return f(ctx)
}
