// Package ops runs the server's Tailscale node while the administrator's
// switch is on. Service.Run is the one goroutine that owns the node: it makes
// it, follows it from the sign-in to the certificate, serves the HTTP edge on
// it, and takes it down when the switch goes off or the server stops.
package ops

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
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

// linkPatience is how many looks at a node that wants a sign-in and has no
// link pass before it is asked for one: a new node asks by itself.
const linkPatience = 5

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
	Certificate(ctx context.Context, domain string) error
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
		err := s.serve(on, h)
		if on.Err() != nil {
			return
		}
		s.cfg.Log.Error("the Tailscale node failed and will be started again", "err", err)
		s.publish(tailnet.Status{State: tailnet.Failed})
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

// serve runs one node until on ends, which is nil, or the node fails. Whatever
// it made is gone when it returns.
func (s *Service) serve(on wait.Deadline, h http.Handler) error {
	node, err := s.cfg.NewNode()
	if err != nil {
		return err
	}
	if err := node.Start(); err != nil {
		return err
	}
	defer func() {
		if err := node.Close(); err != nil {
			s.cfg.Log.Warn("closing the Tailscale node failed", "err", err)
		}
	}()
	var web Web
	defer func() {
		if web == nil {
			return
		}
		if err := web.Shutdown(wait.Shutdown.Start(s.cfg.Clock)); err != nil {
			s.cfg.Log.Warn("requests over Tailscale did not end within the shutdown budget", "err", err)
		}
	}()
	var (
		never     wait.Signal
		certified string    // the domain whose certificate was last checked
		checked   time.Time // and when
		linkless  int
		problems  []string
	)
	for on.Err() == nil {
		n, err := call(on, wait.TailnetCall, node.Status)
		if err != nil {
			return err
		}
		if !slices.Equal(n.Problems, problems) {
			problems = n.Problems
			s.cfg.Log.Info("Tailscale reports on the node", "backend", n.Backend, "problems", problems)
		}
		if n.Backend == tailnet.BackendNeedsLogin && n.SignInURL == "" {
			if linkless++; linkless >= linkPatience {
				linkless = 0
				if _, err := call(on, wait.TailnetCall, func(ctx context.Context) (struct{}, error) { return struct{}{}, node.SignIn(ctx) }); err != nil {
					return err
				}
			}
		} else {
			linkless = 0
		}
		if domain := n.Domain(); domain != "" && (domain != certified || s.cfg.Clock.Now().Sub(checked) >= certificateCheck) {
			if domain != certified {
				s.publish(tailnet.Status{State: tailnet.Starting})
			}
			_, err := call(on, wait.TailnetCertificate, func(ctx context.Context) (struct{}, error) { return struct{}{}, node.Certificate(ctx, domain) })
			switch {
			case err == nil:
			case domain != certified:
				return err
			default:
				// The one in use may be good for weeks yet.
				s.cfg.Log.Warn("checking the certificate failed", "err", err)
			}
			certified, checked = domain, s.cfg.Clock.Now()
			if web == nil {
				l, err := node.Listen()
				if err != nil {
					return err
				}
				web = s.cfg.Serve(l, h)
			}
		}
		if web != nil {
			if err := web.Wait(wait.TryOnly.Start(s.cfg.Clock)); !errors.Is(err, wait.ErrTimeout) {
				return errors.Join(errors.New("serving on the tailnet ended"), err)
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
	return nil
}

// call makes one call to the node under budget b.
func call[T any](on wait.Deadline, b wait.Budget, f func(context.Context) (T, error)) (T, error) {
	ctx, cancel := on.Within(b).Context()
	defer cancel()
	return f(ctx)
}
