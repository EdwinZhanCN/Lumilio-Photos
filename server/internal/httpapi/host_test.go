package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

const hostToken = "0123456789abcdef0123456789abcdef"

func hostEdge(t *testing.T, token string, stop context.Context, routes ...HostRoute) http.Handler {
	t.Helper()
	cfg := baseConfig(newWorld())
	cfg.Stop = stop
	cfg.Web = fstest.MapFS{"index.html": {Data: []byte("<html>")}}
	cfg.Host = HostInterface{Token: token, Routes: routes}
	cfg.Origin.Resolve = func(f Facts) (Origin, error) {
		peer := netip.MustParseAddrPort(f.RemoteAddr).Addr()
		client := peer
		if len(f.XForwardedHost) > 0 {
			return Origin{PeerIP: peer, ClientIP: peer, ForwardedIgnored: true}, nil
		}
		if f.XForwardedFor != "" {
			client = netip.MustParseAddr(f.XForwardedFor)
		}
		return Origin{PeerIP: peer, ClientIP: client}, nil
	}
	return mustBind(t, cfg)
}

func hostRequest(h http.Handler, method, path, peer, authorization, forwardedFor, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = peer
	if authorization != "" {
		r.Header.Set("Authorization", authorization)
	}
	if forwardedFor != "" {
		r.Header.Set("X-Forwarded-For", forwardedFor)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestHostInterfaceAnswersThisComputerWithTheTokenOnly(t *testing.T) {
	calls := 0
	h := hostEdge(t, hostToken, nil, HostRoute{Method: "POST", Path: "/things/{id}", Handle: func(c *Call) (any, error) {
		calls++
		return map[string]string{"id": c.R.PathValue("id")}, nil
	}})
	const path, here, good = "/internal/v1/things/7", "127.0.0.1:5000", "Bearer " + hostToken
	for name, c := range map[string]struct {
		peer, auth, forwarded string
		status                int
	}{
		"this computer":            {here, good, "", 200},
		"this computer, IPv6":      {"[::1]:5000", good, "", 200},
		"another computer":         {"192.168.1.9:5000", good, "", 403},
		"another behind a proxy":   {here, good, "192.168.1.9", 403},
		"another without a token":  {"192.168.1.9:5000", "", "", 403},
		"no token":                 {here, "", "", 401},
		"a wrong token":            {here, good + "0", "", 401},
		"a prefix of the token":    {here, good[:len(good)-1], "", 401},
		"the token without Bearer": {here, hostToken, "", 401},
		"an empty token":           {here, "Bearer ", "", 401},
	} {
		before := calls
		rec := hostRequest(h, "POST", path, c.peer, c.auth, c.forwarded, "")
		if rec.Code != c.status || (calls > before) != (c.status == 200) {
			t.Errorf("%s: %d %s, handler ran %t", name, rec.Code, rec.Body, calls > before)
		}
		if c.status == 200 && strings.TrimSpace(rec.Body.String()) != `{"id":"7"}` {
			t.Errorf("%s: %s", name, rec.Body)
		}
	}
}

func TestHostInterfaceRefusesWhatAnUntrustedProxyForwards(t *testing.T) {
	h := hostEdge(t, hostToken, nil, HostRoute{Method: "GET", Path: "/things", Handle: func(*Call) (any, error) { return nil, nil }})
	r := httptest.NewRequest(http.MethodGet, "/internal/v1/things", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Authorization", "Bearer "+hostToken)
	r.Header.Set("X-Forwarded-Host", "photos.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestNoHostTokenNoHostInterface(t *testing.T) {
	ran := func(*Call) (any, error) {
		t.Error("the handler ran")
		return nil, nil
	}
	h := hostEdge(t, "", nil, HostRoute{Method: "POST", Path: "/things", Handle: ran}, HostRoute{Method: "GET", Path: "/things", Handle: ran})
	for _, method := range []string{"GET", "POST"} {
		for _, auth := range []string{"", "Bearer ", "Bearer " + hostToken} {
			if rec := hostRequest(h, method, "/internal/v1/things", "127.0.0.1:5000", auth, "", ""); rec.Code != 404 || rec.Header().Get("Content-Type") != problem.MediaType {
				t.Errorf("%s %q: %d %s", method, auth, rec.Code, rec.Body)
			}
		}
	}
}

func TestHostRouteAnswers(t *testing.T) {
	type in struct {
		Path string `json:"path"`
	}
	var got in
	h := hostEdge(t, hostToken, nil,
		HostRoute{Method: "POST", Path: "/decode", Handle: func(c *Call) (any, error) { return nil, DecodeHost(c, &got) }},
		HostRoute{Method: "POST", Path: "/conflict", Handle: func(*Call) (any, error) { return nil, problem.Refuse(problem.AboutConflict, errors.New("x")) }},
		HostRoute{Method: "POST", Path: "/fault", Handle: func(*Call) (any, error) { return nil, errors.New("secret cause") }},
	)
	for _, c := range []struct {
		path, body string
		status     int
	}{
		{"decode", `{"path":"/a"}`, 204},
		{"decode", `{"path":"/a","more":1}`, 400},
		{"decode", `{"path":"/a"}{}`, 400},
		{"decode", ``, 400},
		{"decode", `{"path":"` + strings.Repeat("a", maxHostBody) + `"}`, 413},
		{"conflict", ``, 409},
		{"fault", ``, 500},
	} {
		rec := hostRequest(h, "POST", "/internal/v1/"+c.path, "127.0.0.1:5000", "Bearer "+hostToken, "", c.body)
		if rec.Code != c.status || strings.Contains(rec.Body.String(), "secret cause") {
			t.Errorf("%s %.40s: %d %s, want %d", c.path, c.body, rec.Code, rec.Body, c.status)
		}
		if c.status >= 400 {
			var p struct {
				Status int `json:"status"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Status != c.status || rec.Header().Get("Content-Type") != problem.MediaType {
				t.Errorf("%s: not a Problem: %s", c.path, rec.Body)
			}
		}
	}
	if got.Path != "/a" {
		t.Errorf("decoded %+v", got)
	}
}

// A route that waits ends with the generation, not with its caller.
func TestHostRouteThatWaitsEndsWithTheGeneration(t *testing.T) {
	stop, cancel := context.WithCancel(context.Background())
	h := hostEdge(t, hostToken, stop, HostRoute{Method: "GET", Path: "/wait", Waits: true, Handle: func(c *Call) (any, error) {
		cancel()
		var never wait.Signal
		if err := never.Waiter().Wait(c.Deadline(wait.HostPoll)); !errors.Is(err, wait.ErrCancelled) {
			t.Errorf("the wait ended with %v", err)
		}
		return nil, nil
	}})
	if rec := hostRequest(h, "GET", "/internal/v1/wait", "127.0.0.1:5000", "Bearer "+hostToken, "", ""); rec.Code != 204 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
