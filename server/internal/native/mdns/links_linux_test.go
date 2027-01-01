package mdns

import (
	"os"
	"path/filepath"
	"testing"
)

// The interfaces of a NAS that runs containers and a VPN, as its sysfs has
// them: a card has a device, a bridge or a bond has a link to what it is over.
func TestIsPhysical(t *testing.T) {
	sys := t.TempDir()
	for name, c := range map[string]struct {
		kind    string
		entries []string
	}{
		"eth0": {"", []string{"device"}}, "wlan0": {"wlan", []string{"device"}}, "eth1": {"", []string{"device", "upper_bond0"}},
		"bond0": {"bond", []string{"lower_eth1"}}, "br0": {"bridge", []string{"lower_eth0", "lower_vnet0"}}, "br0.10": {"vlan", []string{"lower_br0"}},
		"lo": {}, "docker0": {"bridge", []string{"lower_veth1a2b"}}, "br-4f2e": {"bridge", []string{"lower_veth3c4d"}},
		"veth1a2b": {"", []string{"upper_docker0"}}, "veth3c4d": {}, "vnet0": {}, "tun0": {}, "wg0": {"wireguard", nil}, "tailscale0": {},
		"flannel.1": {"vxlan", []string{"lower_eth0"}}, "cni0": {"bridge", []string{"lower_flannel.1"}}, "loop0": {"bridge", []string{"lower_loop0"}},
	} {
		for _, e := range append(c.entries, "") {
			if err := os.MkdirAll(filepath.Join(sys, name, e), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		uevent := "INTERFACE=" + name + "\nIFINDEX=2\n"
		if c.kind != "" {
			uevent = "DEVTYPE=" + c.kind + "\n" + uevent
		}
		if err := os.WriteFile(filepath.Join(sys, name, "uevent"), []byte(uevent), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{
		"eth0": true, "wlan0": true, "eth1": true, "bond0": true, "br0": true, "br0.10": true,
		"lo": false, "docker0": false, "br-4f2e": false, "veth1a2b": false, "vnet0": false, "tun0": false, "wg0": false,
		"tailscale0": false, "flannel.1": false, "cni0": false, "loop0": false, "gone0": false,
	} {
		if got := isPhysical(sys, name); got != want {
			t.Errorf("%s: %t, want %t", name, got, want)
		}
	}
}
