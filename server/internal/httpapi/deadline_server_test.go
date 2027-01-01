package httpapi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
)

// rawClient writes requests by hand on one connection to a real net/http
// server and reads its answers.
type rawClient struct {
	t  *testing.T
	c  *net.TCPConn
	br *bufio.Reader
}

func dialRaw(t *testing.T, srv *httptest.Server) *rawClient {
	t.Helper()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	// A bound on the test's own connection, so a server that never answers
	// fails the test rather than hanging it; no answer here takes more than
	// a moment.
	_ = c.SetDeadline(clock.System().Now().Add(30 * time.Second))
	return &rawClient{t: t, c: c.(*net.TCPConn), br: bufio.NewReader(c)}
}

// head writes a request's header declaring a body of length bytes.
func (rc *rawClient) head(method, path string, length int, header ...string) {
	rc.t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: photos.test\r\nContent-Length: %d\r\n", method, path, length)
	for i := 0; i+1 < len(header); i += 2 {
		fmt.Fprintf(&b, "%s: %s\r\n", header[i], header[i+1])
	}
	b.WriteString("\r\n")
	if _, err := io.WriteString(rc.c, b.String()); err != nil {
		rc.t.Fatal(err)
	}
}

// stall writes a request's header declaring a body of length bytes and
// then closes the client's write half: no byte of the body ever comes, and
// a server read that no deadline cuts meets the end at once.
func (rc *rawClient) stall(method, path string, length int, header ...string) {
	rc.t.Helper()
	rc.head(method, path, length, header...)
	if err := rc.c.CloseWrite(); err != nil {
		rc.t.Fatal(err)
	}
}

// whole writes a whole request.
func (rc *rawClient) whole(method, path string, body []byte, header ...string) {
	rc.t.Helper()
	rc.head(method, path, len(body), header...)
	if _, err := rc.c.Write(body); err != nil {
		rc.t.Fatal(err)
	}
}

// answer reads one answer whole.
func (rc *rawClient) answer() (*http.Response, []byte) {
	rc.t.Helper()
	res, err := http.ReadResponse(rc.br, nil)
	if err != nil {
		rc.t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		rc.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res, body
}

func problemType(t *testing.T, body []byte) (string, float64) {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("%v: %q", err, body)
	}
	typ, _ := p["type"].(string)
	status, _ := p["status"].(float64)
	return typ, status
}

// serveReal runs h behind newHTTPServer on clk, as the Config of an
// httptest server.
func serveReal(t *testing.T, h http.Handler, clk clock.Clock) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	srv.Config = newHTTPServer("", h, clk)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// The one test through a real net/http server (DESIGN 9.1, amendment 570):
// the production chain (net/http's writer, bodyEdge, gin's writer, huma)
// carries every deadline. With the clock behind real time by twice
// BodyStallWindow every d bodyEdge sets is already past, so the first
// connection read fails at once on it; a request whose deadline never
// reached the connection meets the half-close instead and answers an
// unexpected end, not 408. No sleep.
func TestBodyDeadlineThroughARealServer(t *testing.T) {
	w := newWorld()
	w.ready = true
	byKey := byKeyOf(t)
	assets := byKey["POST /api/v1/assets"]
	albums := byKey["POST /api/v1/albums"]
	login := byKey["POST /api/v1/auth/login/options"]
	seen := cell.New[[]ownRead](nil)
	var jsonCalls atomic.Int32
	cfg := baseConfig(w,
		uploadOp(assets, -1, seen),
		func(api *API) {
			Register(api, Operation{Method: albums.Method, Path: albums.Path, Access: accessOf(albums), Status: http.StatusNoContent},
				func(*Call, *bodyInput) (*none, error) { jsonCalls.Add(1); return nil, nil })
			Register(api, Operation{Method: login.Method, Path: login.Path, Access: accessOf(login), Status: http.StatusNoContent, BodyReadTimeout: time.Nanosecond},
				func(*Call, *bodyInput) (*none, error) { jsonCalls.Add(1); return nil, nil })
		})
	cfg.Web = fstest.MapFS{"index.html": {Data: []byte(strings.Repeat("x", 8<<10))}}
	h := mustBind(t, cfg)
	const declared = 512 << 10
	behind := serveReal(t, h, clock.NewFake(clock.System().Now().Add(-2*BodyStallWindow)))

	t.Run("a: a body the operation reads itself stalls", func(t *testing.T) {
		rc := dialRaw(t, behind)
		rc.stall(assets.Method, assets.Path, declared, "Authorization", "Bearer user", "Content-Type", "application/octet-stream")
		res, body := rc.answer()
		got := last(t, seen)
		typ, status := problemType(t, body)
		if res.StatusCode != http.StatusRequestTimeout || typ != "about:blank" || status != 408 || !got.stalled || got.n != 0 {
			t.Fatalf("%d %s, %+v", res.StatusCode, body, got)
		}
	})
	t.Run("b: a body huma reads is past d", func(t *testing.T) {
		rc := dialRaw(t, behind)
		rc.stall(albums.Method, albums.Path, declared, "Authorization", "Bearer user", "Content-Type", "application/json")
		res, body := rc.answer()
		typ, status := problemType(t, body)
		if res.StatusCode != http.StatusRequestTimeout || typ != "about:blank" || status != 408 || jsonCalls.Load() != 0 {
			t.Fatalf("%d %s, %d calls", res.StatusCode, body, jsonCalls.Load())
		}
	})
	t.Run("e: full duplex, no discard at header commit", func(t *testing.T) {
		// The SPA fallback writes 8 KiB without reading the body. Without
		// full duplex net/http would discard at commit, meet the half-close
		// and answer Connection: close; with it the answer goes out whole
		// and the discard after return runs under the past d.
		rc := dialRaw(t, behind)
		rc.stall(http.MethodGet, "/photos", 100<<10)
		res, body := rc.answer()
		if res.StatusCode != http.StatusOK || len(body) != 8<<10 || res.Close {
			t.Fatalf("%d, %d bytes, close %v", res.StatusCode, len(body), res.Close)
		}
	})

	onTime := serveReal(t, h, clock.System())
	t.Run("c: huma's whole-body deadline is meterWriter's bound", func(t *testing.T) {
		// The bound passes only after the server has set it, so the client's
		// half stays open: a half-close could be met first.
		rc := dialRaw(t, onTime)
		rc.head(login.Method, login.Path, declared, "Content-Type", "application/json")
		res, body := rc.answer()
		typ, status := problemType(t, body)
		if res.StatusCode != http.StatusRequestTimeout || typ != "about:blank" || status != 408 || jsonCalls.Load() != 0 {
			t.Fatalf("%d %s, %d calls", res.StatusCode, body, jsonCalls.Load())
		}
	})
	t.Run("d: whole bodies are not cut and the connection is reused", func(t *testing.T) {
		rc := dialRaw(t, onTime)
		upload := []byte(strings.Repeat("u", 200<<10))
		rc.whole(assets.Method, assets.Path, upload, "Authorization", "Bearer user", "Content-Type", "application/octet-stream")
		res, body := rc.answer()
		got := last(t, seen)
		if res.StatusCode != http.StatusNoContent || got.stalled || got.n != int64(len(upload)) {
			t.Fatalf("upload: %d %s, %+v", res.StatusCode, body, got)
		}
		for i := range 2 {
			rc.whole(albums.Method, albums.Path, []byte(`{"x":"a"}`), "Authorization", "Bearer user", "Content-Type", "application/json")
			res, body = rc.answer()
			if res.StatusCode != http.StatusNoContent || res.Close {
				t.Fatalf("json %d: %d %s, close %v", i, res.StatusCode, body, res.Close)
			}
		}
		if jsonCalls.Load() != 2 {
			t.Fatalf("%d calls", jsonCalls.Load())
		}
	})
}
