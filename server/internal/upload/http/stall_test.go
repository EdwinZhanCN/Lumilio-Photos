package http

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	nethttp "net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	serverconfig "lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// shiftClock is real time, or real time less twice BodyStallWindow once
// behind is set: every deadline bodyEdge sets from then on is already past,
// so the next read of the connection fails on it at once, whatever bytes the
// client sent or whether it closed its side. No sleep and no retry.
type shiftClock struct {
	clock.Clock
	behind atomic.Bool
}

func newShiftClock(behind bool) *shiftClock {
	c := &shiftClock{Clock: clock.System()}
	c.behind.Store(behind)
	return c
}

func (c *shiftClock) Now() time.Time {
	now := c.Clock.Now()
	if c.behind.Load() {
		now = now.Add(-2 * httpapi.BodyStallWindow)
	}
	return now
}

// serveTransport serves h through httpapi.StartTransport, the module's one
// http.Server with bodyEdge outermost, on clk, and stops it at the test's
// end. The transport's own run group and shutdown deadline are on real time.
func serveTransport(t *testing.T, h nethttp.Handler, clk clock.Clock) string {
	t.Helper()
	sys := clock.System()
	group := run.NewGroup(sys)
	d := wait.Shutdown.Start(sys)
	tr, err := httpapi.StartTransport(group, d, serverconfig.ServerConfig{
		Listen: "127.0.0.1:0", TLS: serverconfig.TLSConfig{Mode: serverconfig.TLSModeOff},
	}, h, clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tr.Shutdown(d); err != nil {
			t.Errorf("shutdown: %v", err)
		}
		if err := tr.Wait(d); err != nil {
			t.Errorf("wait: %v", err)
		}
	})
	return tr.Addrs()[0].String()
}

// stallBoundary is the boundary of every form these tests write by hand.
const stallBoundary = "stalled"

// rawPost writes, on a fresh connection to addr, a POST of path as the given
// caller ("" for none) whose header declares a multipart body of declared
// bytes, then sent (a prefix of that body), then closes the client's write
// half: the rest of the body never comes. It reads the answer and decodes its
// Problem.
func rawPost(t *testing.T, addr, path, as string, declared int, sent []byte) (int, problemBody) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// A bound on the test's own connection, so a server that never answers
	// fails the test rather than hanging it; every answer here is at once.
	_ = conn.SetDeadline(clock.System().Now().Add(30 * time.Second))
	auth := ""
	if as != "" {
		auth = "Authorization: Bearer " + as + "\r\n"
	}
	head := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: photos.test\r\n%sContent-Type: multipart/form-data; boundary=%s\r\n"+
		"Content-Length: %d\r\n\r\n", path, auth, stallBoundary, declared)
	if _, err := io.WriteString(conn, head); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(sent); err != nil {
		t.Fatal(err)
	}
	if err := conn.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	res, err := nethttp.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	var p problemBody
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("%d %q: %v", res.StatusCode, body, err)
	}
	return res.StatusCode, p
}

type problemBody struct {
	Status int    `json:"status"`
	Type   string `json:"type"`
}

// tree is the parts of the Repository's tree an upload can leave: staged
// files and quarantine.
func (r *limitRig) tree() (staged, quarantined map[string]bool) {
	r.t.Helper()
	staged, quarantined = map[string]bool{}, map[string]bool{}
	for name := range r.under(workUploads) {
		staged[name] = true
	}
	for name := range r.under(quarantineDir) {
		quarantined[name] = true
	}
	return staged, quarantined
}

// Amendments 569 and 570 (DESIGN 9.1): the single upload reads its own body
// under bodyEdge's stall rule, and a body that stalls answers 408
// about/request-timeout. Through the real transport, on a clock behind real
// time, the first read of the body fails on its deadline; nothing is staged
// and nothing quarantined. On real time the same request meets the half-close
// instead and answers a bad request, which proves the 408 is the deadline's
// and not the missing body's. An anonymous caller's body is never read
// (amendment 571): 401 auth/authentication-required on either clock.
func TestAStalledSingleUploadIsARequestTimeout(t *testing.T) {
	const declared = 512 << 10
	for _, c := range []struct {
		name   string
		as     string
		behind bool
		status int
		typ    string
	}{
		{"signed in, past every deadline", "alice", true, nethttp.StatusRequestTimeout, "about:blank"},
		{"anonymous, past every deadline", "", true, nethttp.StatusUnauthorized, authenticationRequired},
		{"signed in, on real time", "alice", false, nethttp.StatusBadRequest, "about:blank"},
		{"anonymous, on real time", "", false, nethttp.StatusUnauthorized, authenticationRequired},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newLimitRig(t)
			staged, quarantined := r.tree()
			addr := serveTransport(t, r.h, newShiftClock(c.behind))
			status, p := rawPost(t, addr, "/api/v1/assets", c.as, declared, nil)
			if status != c.status || p.Status != c.status || p.Type != c.typ {
				t.Fatalf("%d %+v", status, p)
			}
			r.settled()
			if s, q := r.tree(); len(s) != len(staged) || len(q) != len(quarantined) {
				t.Errorf("staged %v (was %v), quarantined %v (was %v)", s, staged, q, quarantined)
			}
		})
	}
}

// stalledBatch is a batch body cut inside its second file: single_A's file
// whole, a repository_id field naming the primary Repository (so the batch
// reads that Repository again, by its id, between the two files), and the
// header and first bytes of single_B's file. declared is the length its header
// states, 512 KiB past what is sent.
func stalledBatch(t *testing.T) (sent []byte, declared int) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err := w.SetBoundary(stallBoundary); err != nil {
		t.Fatal(err)
	}
	fw, _ := w.CreateFormFile("single_"+sessionA, "small.jpg")
	_, _ = fw.Write([]byte("first"))
	_ = w.WriteField("repository_id", id.Nth(1000).String())
	fw, _ = w.CreateFormFile("single_"+sessionB, "big.jpg")
	_, _ = fw.Write([]byte("partial"))
	return buf.Bytes(), buf.Len() + 512<<10
}

// Amendments 569 and 570 (DESIGN 9.1): a batch whose body stalls inside a
// part answers 408 about/request-timeout. The clock falls behind real time
// when the batch reads the Repository named by the repository_id field, on
// the request's goroutine between single_A's recorded part and single_B's, so
// the stall comes while single_B is being staged. The service's cleanup ran
// and nothing waited on the request's ended context: single_B's partial file
// is removed, nothing is quarantined, single_A's recorded part stays, and
// single_B's claim was released,
// so the same part sent again is accepted. On real time the same body meets
// the half-close instead and is not a 408 (the end of the client's side
// cancels the request's context as a stall does, and the batch answers what it
// answers to a truncated body, which amendments 569 and 570 do not change).
func TestAStalledBatchIsARequestTimeoutAndItsPartIsCleanedUp(t *testing.T) {
	for _, c := range []struct {
		name  string
		shift bool
	}{
		{"behind from the second Repository read", true},
		{"on real time", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			clk := newShiftClock(false)
			var shifted atomic.Bool
			r := newLimitRigWith(t, func() {
				if c.shift {
					clk.behind.Store(true)
				}
				shifted.Store(true)
			})
			addr := serveTransport(t, r.h, clk)
			sent, declared := stalledBatch(t)
			status, p := rawPost(t, addr, "/api/v1/assets/batch", "alice", declared, sent)
			if !shifted.Load() {
				t.Fatal("the batch never read the Repository by its id")
			}
			if c.shift {
				if status != nethttp.StatusRequestTimeout || p.Status != status || p.Type != "about:blank" {
					t.Fatalf("%d %+v", status, p)
				}
			} else {
				if status == nethttp.StatusRequestTimeout || p.Status == nethttp.StatusRequestTimeout {
					t.Fatalf("on real time: %d %+v", status, p)
				}
				return
			}
			r.settled()
			staged, quarantined := r.tree()
			if len(quarantined) != 0 {
				t.Errorf("quarantined %v", quarantined)
			}
			if !staged[workUploads+sessionA+"/small.jpg"] {
				t.Errorf("the recorded part is gone: %v", staged)
			}
			for name := range staged {
				if strings.HasSuffix(name, "/big.jpg") {
					t.Errorf("the stalled part's staging stays: %s", name)
				}
			}

			rec := postForm(r.h, "/api/v1/assets/batch", "alice", mpart{"single_" + sessionB, "big.jpg", "whole"})
			var out BatchUploadResponseDTO
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Results) != 1 ||
				!out.Results[0].Success || out.Results[0].SessionID != sessionB {
				t.Fatalf("the part sent again: %d %s", rec.Code, rec.Body)
			}
		})
	}
}
