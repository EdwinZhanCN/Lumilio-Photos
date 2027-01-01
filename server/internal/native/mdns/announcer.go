package mdns

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

const (
	// announcements are sent on an interface when it appears, apart by
	// betweenAnnouncements (RFC 6762, section 8.3).
	announcements        = 2
	betweenAnnouncements = time.Second
	// refreshLinks is how long a new interface, or a new address, can go
	// unannounced.
	refreshLinks = 15 * time.Second
	// multicastPause is the least time between two times one record goes to
	// everyone on an interface (section 6).
	multicastPause = time.Second
	maxPacket      = 9000
)

var group = netip.AddrPortFrom(netip.AddrFrom4([4]byte{224, 0, 0, 251}), 5353)

// Link is a network interface and its IPv4 addresses.
type Link struct {
	Index    int
	Name     string
	Prefixes []netip.Prefix
}

func (l Link) addrs() []netip.Addr {
	out := make([]netip.Addr, 0, len(l.Prefixes))
	for _, p := range l.Prefixes {
		out = append(out, p.Addr())
	}
	return out
}

// socket is the multicast DNS port of this computer.
type socket interface {
	// Join receives what is sent to the group on an interface, Leave no more.
	Join(link int) error
	Leave(link int) error
	// Read waits for a packet until a time, then answers
	// os.ErrDeadlineExceeded, as it does at once after Interrupt.
	Read(buf []byte, until time.Time) (n, link int, from netip.AddrPort, err error)
	Interrupt()
	Write(packet []byte, link int, to netip.AddrPort) error
	Close() error
}

// Config is what an Announcer is made from.
type Config struct {
	Service Service
	// Address is the only address the server answers on; the zero Addr is every
	// one.
	Address netip.Addr
	Clock   clock.Clock
	Log     *slog.Logger
}

// Announcer announces one service while it runs.
type Announcer struct {
	cfg   Config
	open  func() (socket, error)
	links func() ([]Link, error)
	on    map[int]*announced
	// warned is the last warning, which is said once while it lasts.
	warned string
}

// announced is a link the service is announced on.
type announced struct {
	link Link
	// left counts the announcements still to send.
	left int
	// sent is when a record last went to everyone.
	sent map[record]time.Time
}

type record struct {
	name string
	kind uint16
}

func recordOf(rr dns.RR) record { return record{rr.Header().Name, rr.Header().Rrtype} }

// New makes an Announcer for the physical interfaces of this computer.
func New(cfg Config) *Announcer {
	return &Announcer{cfg: cfg, open: openSocket, links: physicalLinks}
}

// Run announces the service until stop, then takes it back. Without the port
// it says so and returns: nothing else of the server depends on it.
func (a *Announcer) Run(stop wait.Deadline) {
	s, err := a.open()
	if err != nil {
		a.cfg.Log.Warn("the server is not announced on the local network", "error", err)
		return
	}
	defer func() { _ = s.Close() }()
	ctx, cancel := stop.Context()
	defer cancel()
	defer context.AfterFunc(ctx, s.Interrupt)()

	a.on = make(map[int]*announced)
	buf := make([]byte, maxPacket)
	refresh := a.cfg.Clock.Now()
	for ctx.Err() == nil {
		now := a.cfg.Clock.Now()
		if !now.Before(refresh) {
			a.refresh(s)
			refresh = now.Add(refreshLinks)
		}
		until := refresh
		for _, l := range a.on {
			if l.left > 0 {
				a.sendAll(s, l, a.cfg.Service.announcement(l.link.addrs(), false))
				l.left--
			}
			if next := now.Add(betweenAnnouncements); l.left > 0 && next.Before(until) {
				until = next
			}
		}
		for {
			n, link, from, err := s.Read(buf, until)
			if errors.Is(err, os.ErrDeadlineExceeded) {
				break
			}
			if err != nil {
				a.cfg.Log.Warn("the server is no longer announced on the local network", "error", err)
				return
			}
			a.answer(s, buf[:n], link, from)
		}
	}
	for _, l := range a.on {
		a.send(s, l.link, a.cfg.Service.announcement(l.link.addrs(), true), group)
	}
}

// refresh follows the interfaces: it joins new ones, leaves those that are
// gone and announces again where the addresses changed.
func (a *Announcer) refresh(s socket) {
	links, err := a.links()
	if err != nil {
		a.warn("read the network interfaces", "", err)
		return
	}
	links = a.served(links)
	changed, failed := false, false
	for index, have := range a.on {
		if !slices.ContainsFunc(links, func(l Link) bool { return l.Index == index && l.Name == have.link.Name }) {
			_ = s.Leave(index) // the system left it when the interface went
			delete(a.on, index)
			changed = true
		}
	}
	for _, l := range links {
		have := a.on[l.Index]
		if have != nil && slices.Equal(have.link.Prefixes, l.Prefixes) {
			continue
		}
		if have == nil {
			if err := s.Join(l.Index); err != nil {
				a.warn("join the multicast group", l.Name, err)
				failed = true
				continue
			}
		}
		a.on[l.Index] = &announced{link: l, left: announcements, sent: make(map[record]time.Time)}
		changed = true
	}
	if !failed {
		a.warned = ""
	}
	if changed {
		names := make([]string, 0, len(a.on))
		for _, l := range a.on {
			names = append(names, l.link.Name)
		}
		slices.Sort(names)
		a.cfg.Log.Info("announcing the server on the local network", "interfaces", strings.Join(names, " "), "port", a.cfg.Service.Port)
	}
}

// warn says what fails at every refresh once.
func (a *Announcer) warn(what, link string, err error) {
	if text := what + link + err.Error(); text != a.warned {
		a.warned = text
		a.cfg.Log.Warn(what, "interface", link, "error", err)
	}
}

// served is links with only the addresses the server answers on.
func (a *Announcer) served(links []Link) []Link {
	var out []Link
	for _, l := range links {
		l.Prefixes = slices.DeleteFunc(slices.Clone(l.Prefixes), func(p netip.Prefix) bool {
			return a.cfg.Address.IsValid() && p.Addr() != a.cfg.Address
		})
		if len(l.Prefixes) != 0 {
			out = append(out, l)
		}
	}
	return out
}

// answer answers a packet that came in on an interface from a neighbour there.
func (a *Announcer) answer(s socket, packet []byte, link int, from netip.AddrPort) {
	l := a.on[link]
	if l == nil || !slices.ContainsFunc(l.link.Prefixes, func(p netip.Prefix) bool { return p.Contains(from.Addr()) }) {
		return
	}
	q := new(dns.Msg)
	if q.Unpack(packet) != nil {
		return
	}
	legacy := from.Port() != group.Port()
	reply := a.cfg.Service.reply(q, l.link.addrs(), legacy)
	if reply == nil {
		return
	}
	if legacy || wantsUnicast(q) {
		a.send(s, l.link, reply, from)
		return
	}
	// The one who asks heard what went to everyone just now.
	now := a.cfg.Clock.Now()
	reply = without(reply, func(rr dns.RR) bool {
		at, ok := l.sent[recordOf(rr)]
		return ok && now.Sub(at) < multicastPause
	})
	if reply != nil {
		a.sendAll(s, l, reply)
	}
}

// sendAll sends m to everyone on the link.
func (a *Announcer) sendAll(s socket, l *announced, m *dns.Msg) {
	now := a.cfg.Clock.Now()
	for _, rr := range slices.Concat(m.Answer, m.Extra) {
		l.sent[recordOf(rr)] = now
	}
	a.send(s, l.link, m, group)
}

func (a *Announcer) send(s socket, l Link, m *dns.Msg, to netip.AddrPort) {
	packet, err := m.Pack()
	if err == nil {
		err = s.Write(packet, l.Index, to)
	}
	if err != nil {
		a.cfg.Log.Debug("multicast DNS not sent", "interface", l.Name, "error", err)
	}
}
