package app

import (
	"net/netip"
	"runtime"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/logging"
)

func TestReachableAt(t *testing.T) {
	for listen, want := range map[string]struct {
		address string
		port    uint16
		ok      bool
	}{
		":6680": {"", 6680, true}, "0.0.0.0:6680": {"", 6680, true}, "[::]:80": {"", 80, true}, "192.168.1.5:6680": {"192.168.1.5", 6680, true},
		"127.0.0.1:6680": {}, "localhost:6680": {}, "[::1]:6680": {}, "[fd00::5]:6680": {}, "6680": {}, ":http": {}, ":0": {},
	} {
		address, port, ok := reachableAt(listen)
		if ok != want.ok {
			t.Errorf("%s: reachable %t, want %t", listen, ok, want.ok)
			continue
		}
		var wanted netip.Addr
		if want.address != "" {
			wanted = netip.MustParseAddr(want.address)
		}
		if ok && (address != wanted || port != want.port) {
			t.Errorf("%s: %v port %d", listen, address, port)
		}
	}
}

// Who announces the server: itself on Linux, unless its host does the mDNS or
// nobody else reaches it.
func TestServerAnnouncerLoop(t *testing.T) {
	for _, c := range []struct {
		listen   string
		external bool
		want     bool
	}{{":6680", false, runtime.GOOS == "linux"}, {":6680", true, false}, {"127.0.0.1:6680", false, false}} {
		clk := clock.NewFake(time.Unix(0, 0))
		g := &Gen{Clock: clk, IDs: id.Random(), Logs: &logging.Runtime{}, externalMDNS: c.external}
		g.Config.Server.Listen = c.listen
		if err := wireServerAnnouncer(g); err != nil {
			t.Fatal(err)
		}
		if got := len(g.loops) == 1; got != c.want {
			t.Errorf("%s, external %t: announces %t, want %t", c.listen, c.external, got, c.want)
		}
	}
}
