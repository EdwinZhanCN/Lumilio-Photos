package mdns

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const sysClassNet = "/sys/class/net"

// physicalLinks are the interfaces that are up, reach a network with
// multicast, and are hardware or stand on it, with their IPv4 addresses.
func physicalLinks() ([]Link, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	const need = net.FlagUp | net.FlagRunning | net.FlagBroadcast | net.FlagMulticast
	var out []Link
	for _, i := range interfaces {
		if i.Flags&need != need || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || !isPhysical(sysClassNet, i.Name) {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue // it went meanwhile
		}
		l := Link{Index: i.Index, Name: i.Name}
		for _, addr := range addrs {
			if p, err := netip.ParsePrefix(addr.String()); err == nil && p.Addr().Is4() {
				l.Prefixes = append(l.Prefixes, p)
			}
		}
		if len(l.Prefixes) != 0 {
			out = append(out, l)
		}
	}
	return out, nil
}

// isPhysical reports whether the interface has a device behind it, as an
// Ethernet or Wi-Fi card does, or is a bridge, a bond or a VLAN over one that
// has: a NAS often has its address on a bridge. docker0 is a bridge over veth
// pairs, which have none; nor have VPN tunnels, and a VXLAN is one, though it
// names the card it goes out by.
func isPhysical(classNet, name string) bool {
	return standsOnDevice(classNet, name, 4)
}

func standsOnDevice(classNet, name string, depth int) bool {
	dir := filepath.Join(classNet, name)
	if _, err := os.Stat(filepath.Join(dir, "device")); err == nil {
		return true
	}
	if depth == 0 || !carriesLowerNetwork(dir) {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		lower, ok := strings.CutPrefix(e.Name(), "lower_")
		return ok && standsOnDevice(classNet, lower, depth-1)
	})
}

// carriesLowerNetwork reports whether the interface is of a kind that is on the
// same network as the one below it.
func carriesLowerNetwork(dir string) bool {
	uevent, err := os.ReadFile(filepath.Join(dir, "uevent"))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(strings.Split(string(uevent), "\n"), func(line string) bool {
		kind, ok := strings.CutPrefix(line, "DEVTYPE=")
		return ok && slices.Contains([]string{"bridge", "bond", "vlan"}, kind)
	})
}
