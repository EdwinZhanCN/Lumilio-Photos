package ops

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
)

// A peer's ignored forwarded headers are warned about once, with the peer,
// the headers and the fix; after MaxForwardedNoticePeers peers one line says
// the warnings stop, and nothing more is written.
func TestForwardedNoticesWarnOncePerPeer(t *testing.T) {
	var buf bytes.Buffer
	n := NewForwardedNotices(slog.New(slog.NewTextHandler(&buf, nil)))
	peer := netip.MustParseAddr("172.18.0.5")
	n.Note(peer, []string{"X-Forwarded-Proto", "X-Forwarded-For"})
	n.Note(peer, []string{"X-Forwarded-Proto"})
	out := buf.String()
	if strings.Count(out, "\n") != 1 || !strings.Contains(out, "peer=172.18.0.5") ||
		!strings.Contains(out, `headers="X-Forwarded-Proto, X-Forwarded-For"`) ||
		!strings.Contains(out, "server.proxy.trusted_cidrs (lumilio-server config init --trusted-proxy <cidr>)") {
		t.Fatalf("one warning with the peer, its headers and the fix:\n%s", out)
	}

	buf.Reset()
	for i := 1; i < MaxForwardedNoticePeers; i++ {
		n.Note(netip.MustParseAddr(fmt.Sprintf("192.168.0.%d", i)), []string{"Forwarded"})
	}
	if got := strings.Count(buf.String(), "\n"); got != MaxForwardedNoticePeers-1 {
		t.Fatalf("each new peer up to the bound is warned about: %d lines", got)
	}
	buf.Reset()
	n.Note(netip.MustParseAddr("192.168.1.1"), []string{"Forwarded"})
	n.Note(netip.MustParseAddr("192.168.1.2"), []string{"Forwarded"})
	n.Note(peer, []string{"Forwarded"})
	if out := buf.String(); strings.Count(out, "\n") != 1 || !strings.Contains(out, "no further peer is logged") {
		t.Fatalf("past the bound, one line says the warnings stop:\n%s", out)
	}
}
