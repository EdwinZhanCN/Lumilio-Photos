package ops

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/edwinzhancn/lumen-sdk/pkg/discovery"
	"github.com/gorilla/websocket"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/lumen"
)

// serveExternal serves e and returns its URL.
func serveExternal(t *testing.T, e *External) string {
	t.Helper()
	srv := httptest.NewServer(e)
	t.Cleanup(func() { e.Close(); srv.Close() })
	return srv.URL
}

// The SDK's own resolver reads what a host reports: each node when it comes,
// and its end when a later report lacks it.
func TestExternalNodesReachTheSDK(t *testing.T) {
	e := NewExternal("home", clock.NewFake(time.Unix(0, 0)), slog.New(slog.DiscardHandler))
	url := serveExternal(t, e)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, err := discovery.NewBrokerResolverWithDeployment(url, "home", nil).Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	report := func(nodes ...lumen.FoundNode) {
		t.Helper()
		e.Replace(nodes)
	}
	expect := func(kind discovery.NodeEventType, name, address string) {
		t.Helper()
		ev := <-events
		if ev.Type != kind || ev.Resolved.Identity.NodeID != name || (address != "" && ev.Resolved.Endpoint() != address) {
			t.Fatalf("event = %v %+v, want %v %s at %s", ev.Type, ev.Resolved, kind, name, address)
		}
	}
	report(lumen.FoundNode{Name: "home-attic", Address: "192.168.1.9:50051", Txt: map[string]string{"v": "2"}})
	expect(discovery.NodeDiscovered, "attic", "192.168.1.9:50051")
	report(lumen.FoundNode{Name: "home-attic", Address: "192.168.1.10:50051"})
	expect(discovery.NodeDiscovered, "attic", "192.168.1.10:50051")
	report()
	expect(discovery.NodeExpired, "attic", "")
}

// Before the first report there is no set to send: the source is starting, not
// without nodes.
func TestExternalSendsNothingBeforeTheFirstReport(t *testing.T) {
	e := NewExternal("home", clock.NewFake(time.Unix(0, 0)), slog.New(slog.DiscardHandler))
	url := serveExternal(t, e)
	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+feedPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close(); _ = conn.Close() }()
	pinged := false
	conn.SetPingHandler(func(string) error {
		pinged = true
		e.Replace(nil)
		return nil
	})
	_, raw, err := conn.ReadMessage()
	if err != nil || !pinged || strings.TrimSpace(string(raw)) != `{"type":"snapshot","nodes":[]}` {
		t.Fatalf("first message = %s, %v (pinged %t)", raw, err, pinged)
	}
	e.Close()
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("the connection outlived Close")
	}
}

// One node the SDK could not use takes no other with it, and of two with one
// identity the same one stays whatever order they come in.
func TestExternalLeavesOutWhatTheSDKWouldDropTheSetFor(t *testing.T) {
	attic := lumen.FoundNode{Name: "attic", Address: "192.168.1.9:50051"}
	double := lumen.FoundNode{Name: "home-attic", Address: "192.168.1.10:50051"}
	bad := []lumen.FoundNode{
		{Address: attic.Address}, {Name: "a", Address: "192.168.1.9"}, {Name: "b", Address: "192.168.1.9:0"},
		{Name: "c", Address: ":50051"}, {Name: "d", Address: "192.168.1.9:grpc"},
	}
	for _, set := range [][]lumen.FoundNode{append(bad, attic, double), append([]lumen.FoundNode{double, attic}, bad...)} {
		e := NewExternal("home", clock.NewFake(time.Unix(0, 0)), slog.New(slog.DiscardHandler))
		e.Replace(set)
		if got := e.state; cell.Do(got, func(s *externalState) int { return len(s.nodes) }) != 1 ||
			cell.Do(got, func(s *externalState) string { return s.nodes[0].Name }) != "attic" {
			t.Errorf("kept %+v", cell.Do(got, func(s *externalState) []lumen.FoundNode { return s.nodes }))
		}
	}
	many := make([]lumen.FoundNode, maxExternalNodes+1)
	for i := range many {
		many[i] = lumen.FoundNode{Name: fmt.Sprintf("n%d", i), Address: attic.Address}
	}
	e := NewExternal("home", clock.NewFake(time.Unix(0, 0)), slog.New(slog.DiscardHandler))
	e.Replace(many)
	if n := cell.Do(e.state, func(s *externalState) int { return len(s.nodes) }); n != maxExternalNodes {
		t.Errorf("kept %d of %d", n, len(many))
	}
}

// Only the SDK reads the set: not a page in a browser, and no other path.
func TestExternalAnswersTheSDKOnly(t *testing.T) {
	e := NewExternal("home", clock.NewFake(time.Unix(0, 0)), slog.New(slog.DiscardHandler))
	url := serveExternal(t, e)
	_, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(url, "http")+feedPath, http.Header{"Origin": {strings.Replace(url, "127.0.0.1", "localhost", 1)}, "Host": {strings.TrimPrefix(strings.Replace(url, "127.0.0.1", "localhost", 1), "http://")}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a page's connection: %v, %+v", err, resp)
	}
	_ = resp.Body.Close()
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/nodes", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("another path: %d", rec.Code)
	}
}

// What came through the host is shown as mDNS, and the server's own mDNS and a
// hub are off.
func TestExternalStandsInForMDNS(t *testing.T) {
	cfg := staticCfg(clock.NewFake(time.Unix(0, 0)))
	cfg.Lumen.DiscoveryMDNSEnabled = true
	cfg.ExternalURL = "http://127.0.0.1:1"
	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var sources []string
	for _, b := range d.Snapshot().Backends {
		sources = append(sources, b.Source)
	}
	if strings.Join(sources, " ") != "mdns static" {
		t.Fatalf("sources = %v", sources)
	}
}
