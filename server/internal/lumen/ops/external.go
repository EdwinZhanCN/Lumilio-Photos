package ops

import (
	"bufio"
	"cmp"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/gorilla/websocket"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
)

const (
	maxExternalNodes = 256
	// feedPath is where the SDK's broker resolver looks, under its URL.
	feedPath      = "/v1/nodes/watch"
	sourceBroker  = "broker"
	sourceMDNS    = "mdns"
	feedWriteTime = 5 * time.Second
)

// External is the Lumi nodes that the process that started the server found
// with its own mDNS and reported, in place of the SDK's mDNS. The SDK takes
// nodes that change while it runs from one kind of source only, a broker it
// connects to over WebSocket, so External is that broker: an http.Handler the
// wiring serves on a loopback listener of its own, for the SDK alone.
type External struct {
	deploymentID string
	clock        clock.Clock
	log          *slog.Logger
	state        *cell.Cell[externalState]
	changed      wait.Signal
}

type externalState struct {
	// known is false until the first report: the source is starting, not
	// without nodes.
	known  bool
	nodes  []lumen.FoundNode
	closed bool
}

// NewExternal makes an empty set.
func NewExternal(deploymentID string, c clock.Clock, log *slog.Logger) *External {
	return &External{deploymentID: deploymentID, clock: c, log: log, state: cell.New(externalState{})}
}

// Replace makes nodes the whole set. It leaves out, and logs, a node the SDK
// could not use and one whose identity another has: the SDK drops a set with
// either whole, and what one device on the network announces must not hide the
// others. Of two with one identity the first by name and address stays.
func (e *External) Replace(nodes []lumen.FoundNode) {
	nodes = slices.Clone(nodes)
	slices.SortFunc(nodes, func(a, b lumen.FoundNode) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Address, b.Address))
	})
	var kept []lumen.FoundNode
	seen := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		id := discovery.ParseNodeIdentity(n.Name, e.deploymentID)
		var why string
		switch {
		case id.IsZero():
			why = "it has no name"
		case seen[id.Key()]:
			why = "another node has its name"
		case !isHostPort(n.Address):
			why = "its address is not host:port"
		case len(kept) == maxExternalNodes:
			why = "there are too many"
		default:
			seen[id.Key()] = true
			kept = append(kept, n)
			continue
		}
		e.log.Warn("left out a Lumi node the host found", "name", n.Name, "address", n.Address, "reason", why)
	}
	changed := cell.Do(e.state, func(s *externalState) bool {
		if s.known && slices.EqualFunc(s.nodes, kept, sameFoundNode) {
			return false
		}
		s.known, s.nodes = true, kept
		return true
	})
	if changed {
		e.changed.Notify()
	}
}

func sameFoundNode(a, b lumen.FoundNode) bool {
	return a.Name == b.Name && a.Address == b.Address && maps.Equal(a.Txt, b.Txt)
}

func isHostPort(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || strings.TrimSpace(host) == "" {
		return false
	}
	p, err := strconv.ParseUint(port, 10, 16)
	return err == nil && p != 0
}

// Close ends every connection ServeHTTP holds, and those that come later.
func (e *External) Close() {
	cell.Do(e.state, func(s *externalState) struct{} { s.closed = true; return struct{}{} })
	e.changed.Notify()
}

type feedNode struct {
	NodeID  string            `json:"node_id"`
	Address string            `json:"address"`
	Txt     map[string]string `json:"txt,omitempty"`
}

type feedSnapshot struct {
	Type  string     `json:"type"`
	Nodes []feedNode `json:"nodes"`
}

// ServeHTTP is the broker's one route: it upgrades to a WebSocket and writes
// the whole set on it, now and whenever it changes. Whatever names an Origin is
// a page in a browser on this computer, which has no business here.
func (e *External) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != feedPath {
		http.NotFound(w, r)
		return
	}
	changes := e.changed.Waiter()
	up := websocket.Upgrader{
		HandshakeTimeout: feedWriteTime,
		CheckOrigin:      func(r *http.Request) bool { return len(r.Header.Values("Origin")) == 0 },
	}
	conn, err := up.Upgrade(hijacker{w}, r, nil)
	if err != nil {
		return // answered by Upgrade
	}
	defer func() { _ = conn.Close() }()
	for fresh := true; ; {
		s := cell.Do(e.state, func(s *externalState) externalState { return *s })
		if s.closed {
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(feedWriteTime))
		if s.known && fresh {
			err = conn.WriteJSON(snapshotOf(s.nodes))
		} else {
			err = conn.WriteMessage(websocket.PingMessage, nil)
		}
		if err != nil {
			return
		}
		// The wait ends now and then so that a write finds out that the SDK
		// has gone.
		fresh = changes.Wait(wait.HostPoll.Start(e.clock)) == nil
	}
}

// hijacker lets the upgrade take the connection over from a writer of the
// transport, which gives it up only through its Unwrap.
type hijacker struct{ http.ResponseWriter }

func (h hijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(h.ResponseWriter).Hijack()
}

func snapshotOf(nodes []lumen.FoundNode) feedSnapshot {
	out := feedSnapshot{Type: "snapshot", Nodes: make([]feedNode, 0, len(nodes))}
	for _, n := range nodes {
		out.Nodes = append(out.Nodes, feedNode{NodeID: n.Name, Address: n.Address, Txt: n.Txt})
	}
	return out
}
