package mdns

import (
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/miekg/dns"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// fakeSocket is a network whose every Read is one step of the test: it gets
// how long the announcer would wait, and returns a packet or nothing.
type fakeSocket struct {
	clock *clock.Fake
	steps []func() *arrived
	stop  func()
	did   []string
}

type arrived struct {
	packet []byte
	link   int
	from   string
}

func (f *fakeSocket) Join(link int) error {
	f.did = append(f.did, fmt.Sprint("join ", link))
	return nil
}

func (f *fakeSocket) Leave(link int) error {
	f.did = append(f.did, fmt.Sprint("leave ", link))
	return nil
}

func (f *fakeSocket) Read(buf []byte, until time.Time) (int, int, netip.AddrPort, error) {
	if len(f.steps) == 0 {
		f.stop()
		return 0, 0, netip.AddrPort{}, os.ErrDeadlineExceeded
	}
	step := f.steps[0]
	f.steps = f.steps[1:]
	if step != nil {
		if p := step(); p != nil {
			return copy(buf, p.packet), p.link, netip.MustParseAddrPort(p.from), nil
		}
	}
	f.did = append(f.did, fmt.Sprint("wait ", until.Sub(f.clock.Now())))
	f.clock.Advance(until.Sub(f.clock.Now()))
	return 0, 0, netip.AddrPort{}, os.ErrDeadlineExceeded
}

func (f *fakeSocket) Interrupt() {}

func (f *fakeSocket) Write(packet []byte, link int, to netip.AddrPort) error {
	m := new(dns.Msg)
	if err := m.Unpack(packet); err != nil {
		return err
	}
	what := "announce"
	switch {
	case m.Answer[0].Header().Ttl == 0:
		what = "goodbye"
	case m.Answer[0].Header().Name == metaQuery:
		what = "types"
	case len(m.Extra) != 0:
		what = "answer"
	}
	f.did = append(f.did, fmt.Sprintf("%s on %d to %s", what, link, to))
	return nil
}

func (f *fakeSocket) Close() error { f.did = append(f.did, "close"); return nil }

// announce runs an announcer over links through steps and returns what it did.
func announce(t *testing.T, only string, links func() []Link, steps func(f *fakeSocket) []func() *arrived) []string {
	t.Helper()
	fk := clock.NewFake(time.Unix(1000, 0))
	g := run.NewGroup(fk)
	f := &fakeSocket{clock: fk, stop: g.Stop}
	f.steps = steps(f)
	cfg := Config{Service: attic, Clock: fk, Log: slog.New(slog.DiscardHandler)}
	if only != "" {
		cfg.Address = netip.MustParseAddr(only)
	}
	a := New(cfg)
	a.open = func() (socket, error) { return f, nil }
	a.links = func() ([]Link, error) { return links(), nil }
	g.Go("announcer", a.Run)
	if _, err := g.Wait(wait.Quiesce.Start(clock.System())); err != nil {
		t.Fatal(err)
	}
	return f.did
}

func link(index int, name string, prefixes ...string) Link {
	l := Link{Index: index, Name: name}
	for _, p := range prefixes {
		l.Prefixes = append(l.Prefixes, netip.MustParsePrefix(p))
	}
	return l
}

const toGroup = " to 224.0.0.251:5353"

func packed(t *testing.T, unicast bool) []byte {
	t.Helper()
	q := ask("_lumilio._tcp.local.", dns.TypePTR)
	if unicast {
		q.Question[0].Qclass |= cacheFlush
	}
	b, err := q.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// It says so twice when it comes, and takes it back when it goes.
func TestAnnounceAndGoodbye(t *testing.T) {
	got := announce(t, "", func() []Link { return []Link{link(2, "eth0", "192.168.1.5/24")} },
		func(*fakeSocket) []func() *arrived { return []func() *arrived{nil, nil} })
	want := []string{"join 2", "announce on 2" + toGroup, "wait 1s", "announce on 2" + toGroup, "wait 14s", "goodbye on 2" + toGroup, "close"}
	if !slices.Equal(got, want) {
		t.Errorf("did %q\nwant %q", got, want)
	}
}

func TestInterfacesComeAndGo(t *testing.T) {
	links := []Link{link(2, "eth0", "192.168.1.5/24")}
	got := announce(t, "", func() []Link { return links }, func(*fakeSocket) []func() *arrived {
		return []func() *arrived{nil, func() *arrived {
			links = []Link{link(3, "wlan0", "10.0.0.5/8")}
			return nil
		}, nil, nil, func() *arrived {
			links = []Link{link(3, "wlan0", "10.0.0.6/8")}
			return nil
		}, nil}
	})
	want := []string{
		"join 2", "announce on 2" + toGroup, "wait 1s", "announce on 2" + toGroup, "wait 14s",
		"leave 2", "join 3", "announce on 3" + toGroup, "wait 1s", "announce on 3" + toGroup, "wait 14s",
		"wait 15s", "announce on 3" + toGroup, "wait 1s", "announce on 3" + toGroup, "goodbye on 3" + toGroup, "close",
	}
	if !slices.Equal(got, want) {
		t.Errorf("did %q\nwant %q", got, want)
	}
}

// A server that listens on one address is announced with that one, where it is.
func TestOnlyTheAddressTheServerListensOn(t *testing.T) {
	links := []Link{link(2, "eth0", "192.168.1.5/24"), link(3, "wlan0", "10.0.0.5/8")}
	got := announce(t, "10.0.0.5", func() []Link { return links }, func(*fakeSocket) []func() *arrived { return nil })
	if want := []string{"join 3", "announce on 3" + toGroup, "goodbye on 3" + toGroup, "close"}; !slices.Equal(got, want) {
		t.Errorf("did %q\nwant %q", got, want)
	}
}

func TestWhoGetsAnAnswer(t *testing.T) {
	question, private := packed(t, false), packed(t, true)
	types, err := ask(metaQuery, dns.TypePTR).Pack()
	if err != nil {
		t.Fatal(err)
	}
	later := func(f *fakeSocket, packet []byte, from string) func() *arrived {
		return func() *arrived {
			f.clock.Advance(time.Second)
			return &arrived{packet, 2, from}
		}
	}
	arrive := func(packet []byte, link int, from string) func() *arrived {
		return func() *arrived { return &arrived{packet, link, from} }
	}
	got := announce(t, "", func() []Link { return []Link{link(2, "eth0", "192.168.1.5/24")} }, func(f *fakeSocket) []func() *arrived {
		return []func() *arrived{
			arrive(question, 2, "192.168.1.7:5353"), // heard the announcement
			arrive(types, 2, "192.168.1.7:5353"),
			nil,
			later(f, question, "192.168.1.7:5353"),
			arrive(question, 2, "192.168.1.8:5353"), // heard the last one
			later(f, types, "192.168.1.7:5353"),
			arrive(question, 2, "192.168.1.7:5353"), // another record than the last
			arrive(private, 2, "192.168.1.7:5353"),
			arrive(question, 2, "192.168.1.7:41000"), // a plain DNS client
			arrive(question, 2, "172.17.0.2:41000"),  // no neighbour on this link
			arrive(question, 9, "192.168.1.7:5353"),  // a link it is not announced on
			arrive([]byte("x"), 2, "192.168.1.7:5353"),
		}
	})
	want := []string{
		"join 2", "announce on 2" + toGroup, "types on 2" + toGroup, "wait 1s", "announce on 2" + toGroup,
		"answer on 2" + toGroup, "types on 2" + toGroup, "answer on 2" + toGroup,
		"answer on 2 to 192.168.1.7:5353", "answer on 2 to 192.168.1.7:41000",
		"goodbye on 2" + toGroup, "close",
	}
	if !slices.Equal(got, want) {
		t.Errorf("did %q\nwant %q", got, want)
	}
}
