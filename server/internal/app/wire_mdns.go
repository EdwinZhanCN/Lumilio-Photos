package app

import (
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"

	"lumilio.dev/server/internal/native/mdns"
)

// serviceType is what an app looks for. That what answers is a Lumilio server
// this app can use is for GET /api/server to say.
const serviceType = "_lumilio._tcp"

// On Linux the server announces itself on the local network. On macOS and
// Windows the desktop app does it for the server it runs, with the system's own
// service.
func init() {
	Register(Wiring{Unit: "server-announcer", Batch: 31, Wire: wireServerAnnouncer})
}

func wireServerAnnouncer(g *Gen) error {
	address, port, reachable := reachableAt(g.Config.Server.Listen)
	if runtime.GOOS != "linux" || g.externalMDNS || !reachable {
		return nil
	}
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = "Lumilio Photos"
	}
	random := g.IDs.New().Hex()
	a := mdns.New(mdns.Config{
		Service: mdns.Service{Type: serviceType, Name: name, ID: random[len(random)-8:], Port: port},
		Address: address, Clock: g.Clock, Log: g.Logs.Named("mdns"),
	})
	return g.Loop("server-announcer", a.Run)
}

// reachableAt reads where the server listens: on one address, or on every one,
// the zero Addr. ok is false when no other computer reaches it there over IPv4.
func reachableAt(listen string) (address netip.Addr, port uint16, ok bool) {
	host, p, err := net.SplitHostPort(listen)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	n, err := strconv.ParseUint(p, 10, 16)
	if err != nil || n == 0 {
		return netip.Addr{}, 0, false
	}
	if host == "" {
		return netip.Addr{}, uint16(n), true
	}
	address, err = netip.ParseAddr(host)
	address = address.Unmap()
	switch {
	case err != nil: // a name, such as localhost
		return netip.Addr{}, 0, false
	case address.IsUnspecified():
		return netip.Addr{}, uint16(n), true
	}
	return address, uint16(n), address.Is4() && !address.IsLoopback()
}
