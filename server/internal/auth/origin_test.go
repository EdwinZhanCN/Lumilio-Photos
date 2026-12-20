package auth

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

// normalize is a stand-in for config.NormalizeOrigin: scheme and host
// lower-cased, default port dropped, nothing else allowed.
func normalize(raw string) (string, *url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Path != "" || u.User != nil {
		return "", nil, errors.New("bad origin")
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	out := strings.ToLower(u.Scheme) + "://" + host
	if strings.Contains(host, ":") {
		out = strings.ToLower(u.Scheme) + "://[" + host + "]"
	}
	if port != "" {
		out += ":" + port
	}
	nu, _ := url.Parse(out)
	return out, nu, nil
}

func originCfg() OriginConfig {
	return OriginConfig{
		PasskeyEnabled: true,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		CORSAllowed:    []string{"https://app.example.com"},
		Normalize:      normalize,
	}
}

func TestOriginResolvesTargetAndClient(t *testing.T) {
	c := originCfg()
	got, err := Origin(RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "Photos.Local:8080"}, c)
	if err != nil || got.TargetOrigin != "http://photos.local:8080" || got.BrowserOrigin != got.TargetOrigin || got.ClientIP != netip.MustParseAddr("192.168.1.5") {
		t.Fatalf("%+v %v", got, err)
	}
	if got.IsSecureContext || got.IsSecureForPasskey {
		t.Fatal("http on a non-localhost host is not a secure context")
	}
	got, err = Origin(RequestFacts{RemoteAddr: "127.0.0.1:1", Host: "localhost:8080", Origin: []string{"http://localhost:8080"}}, c)
	if err != nil || !got.IsSecureContext || !got.IsSecureForPasskey {
		t.Fatalf("localhost is secure: %+v %v", got, err)
	}
	got, err = Origin(RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "x", TLS: true}, c)
	if err != nil || got.TargetOrigin != "https://x" {
		t.Fatalf("%+v %v", got, err)
	}
}

// A trusted proxy's forwarded host and scheme name the target origin:
// Forwarded first, then X-Forwarded-*, the first valid candidate of each.
func TestOriginBelievesForwardedHeadersFromATrustedProxy(t *testing.T) {
	c := originCfg()
	r := RequestFacts{RemoteAddr: "10.1.1.1:1", Host: "internal:8080",
		XForwardedProto: []string{"https"}, XForwardedHost: []string{"photos.example.com"}}
	got, err := Origin(r, c)
	if err != nil || got.TargetOrigin != "https://photos.example.com" {
		t.Fatalf("a trusted proxy's X-Forwarded-* is read: %+v %v", got, err)
	}
	r.Forwarded = []string{`for=1.2.3.4;proto=http;host="forwarded.example.com"`}
	got, _ = Origin(r, c)
	if got.TargetOrigin != "http://forwarded.example.com" {
		t.Fatalf("Forwarded wins over X-Forwarded-*: %+v", got)
	}
	r.XForwardedHost = []string{"bad host!, good.example.com"}
	r.Forwarded = nil
	got, _ = Origin(r, c)
	if got.TargetOrigin != "https://good.example.com" {
		t.Fatalf("the first valid candidate is taken: %+v", got)
	}
}

// A peer outside the trusted proxies cannot name the scheme or the host of the
// request (ADR 6.4): its Forwarded, X-Forwarded-Proto and X-Forwarded-Host are
// ignored, and the target origin is the connection's own scheme and Host.
func TestOriginIgnoresForwardedHeadersFromAnUntrustedPeer(t *testing.T) {
	c := originCfg()
	spoof := func(r RequestFacts) RequestFacts {
		r.Forwarded = []string{`for=1.2.3.4;proto=https;host="evil.example"`}
		r.XForwardedProto = []string{"https"}
		r.XForwardedHost = []string{"evil.example"}
		r.XForwardedFor = "1.2.3.4"
		return r
	}
	for _, tc := range []struct {
		name string
		r    RequestFacts
		want string
	}{
		{"LAN peer over http", spoof(RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "192.168.1.2:6680"}), "http://192.168.1.2:6680"},
		{"LAN peer with only X-Forwarded-*", RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "192.168.1.2:6680",
			XForwardedProto: []string{"https"}, XForwardedHost: []string{"evil.example"}}, "http://192.168.1.2:6680"},
		{"LAN peer with only Forwarded", RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "192.168.1.2:6680",
			Forwarded: []string{`proto=https;host=evil.example`}}, "http://192.168.1.2:6680"},
		{"public peer over TLS", spoof(RequestFacts{RemoteAddr: "203.0.113.9:1", Host: "photos.example.com", TLS: true}), "https://photos.example.com"},
	} {
		got, err := Origin(tc.r, c)
		if err != nil || got.TargetOrigin != tc.want || got.ClientIP != got.PeerIP {
			t.Errorf("%s: %+v %v, want target %s and the peer as client", tc.name, got, err, tc.want)
		}
	}

	// On plain HTTP the same-origin refresh cookie stays Lax and not Secure
	// (ADR 6.5), whatever scheme an untrusted peer claims.
	lan := spoof(RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "192.168.1.2:6680", Origin: []string{"http://192.168.1.2:6680"}})
	got, err := Origin(lan, c)
	if err != nil {
		t.Fatal(err)
	}
	if mode, secure, err := CookiePolicy(got); mode != SameSiteLax || secure || err != nil {
		t.Errorf("cookie on LAN http: %v secure=%v %v", mode, secure, err)
	}
	if got.IsSecureContext || got.IsSecureForPasskey {
		t.Errorf("a claimed https does not make LAN http a secure context: %+v", got)
	}

	// A page of another site cannot pass the session-origin gate by naming its
	// own host and scheme in forwarded headers.
	evil := spoof(RequestFacts{RemoteAddr: "192.168.1.5:5000", Host: "192.168.1.2:6680", Origin: []string{"https://evil.example"}})
	got, _ = Origin(evil, c)
	if err := TrustedSessionOrigin(evil, &got, c); !errors.Is(err, ErrUntrustedOrigin) {
		t.Errorf("a spoofed target origin passed the session-origin gate: %+v %v", got, err)
	}
}

// The context says when forwarded headers were ignored: any of the four,
// from a peer outside the trusted proxies. A trusted proxy's, a blank
// header and a request without one are not ignored ones.
func TestOriginSaysWhenForwardedHeadersWereIgnored(t *testing.T) {
	c := originCfg()
	for _, tc := range []struct {
		name    string
		r       RequestFacts
		ignored bool
		headers []string
	}{
		{"untrusted, none", RequestFacts{RemoteAddr: "192.168.1.5:1", Host: "h"}, false, nil},
		{"untrusted, blank", RequestFacts{RemoteAddr: "192.168.1.5:1", Host: "h", Forwarded: []string{" "}, XForwardedFor: " "}, false, nil},
		{"untrusted, X-Forwarded-For only", RequestFacts{RemoteAddr: "192.168.1.5:1", Host: "h", XForwardedFor: "1.2.3.4"}, true, []string{"X-Forwarded-For"}},
		{"untrusted, Forwarded and X-Forwarded-Host", RequestFacts{RemoteAddr: "192.168.1.5:1", Host: "h",
			Forwarded: []string{"proto=https"}, XForwardedHost: []string{"x"}}, true, []string{"Forwarded", "X-Forwarded-Host"}},
		{"trusted proxy", RequestFacts{RemoteAddr: "10.1.1.1:1", Host: "h", XForwardedProto: []string{"https"}}, false, []string{"X-Forwarded-Proto"}},
	} {
		got, err := Origin(tc.r, c)
		if err != nil || got.ForwardedIgnored != tc.ignored {
			t.Errorf("%s: %+v %v, want ignored=%v", tc.name, got, err, tc.ignored)
		}
		if h := ForwardedHeaders(tc.r); strings.Join(h, ",") != strings.Join(tc.headers, ",") {
			t.Errorf("%s: headers %q, want %q", tc.name, h, tc.headers)
		}
	}
}

// When a session-changing request's origin is not the target and its
// forwarded headers were ignored, the refusal names both origins, the peer
// and the fix; otherwise it is the bare refusal. Either way it is refused.
func TestTrustedSessionOriginNamesTheProxyFix(t *testing.T) {
	c := originCfg()
	behind := RequestFacts{RemoteAddr: "172.18.0.5:41000", Host: "photos.example.com",
		Origin: []string{"https://photos.example.com"}, XForwardedProto: []string{"https"}}
	got, err := Origin(behind, c)
	if err != nil || got.TargetOrigin != "http://photos.example.com" {
		t.Fatalf("%+v %v", got, err)
	}
	err = TrustedSessionOrigin(behind, &got, c)
	want := "request origin is not trusted: origin https://photos.example.com is not the target origin http://photos.example.com; " +
		"the X-Forwarded-Proto headers from 172.18.0.5 were ignored because it is not a trusted proxy; " +
		"if it is your reverse proxy, add its address to server.proxy.trusted_cidrs (lumilio-server config init --trusted-proxy <cidr>)"
	if !errors.Is(err, ErrUntrustedOrigin) || err.Error() != want {
		t.Errorf("behind an untrusted proxy:\n got %v\nwant %s", err, want)
	}

	plain := RequestFacts{RemoteAddr: "192.168.1.5:1", Host: "photos.example.com", Origin: []string{"https://evil.example"}}
	got, _ = Origin(plain, c)
	if err := TrustedSessionOrigin(plain, &got, c); !errors.Is(err, ErrUntrustedOrigin) || err.Error() != ErrUntrustedOrigin.Error() {
		t.Errorf("a stranger without forwarded headers gets the bare refusal: %v", err)
	}

	same := RequestFacts{RemoteAddr: "192.168.1.5:1", Host: "photos.example.com", Origin: []string{"http://photos.example.com"}, XForwardedFor: "1.2.3.4"}
	got, _ = Origin(same, c)
	if err := TrustedSessionOrigin(same, &got, c); err != nil {
		t.Errorf("an ignored header does not refuse a same-origin request: %v", err)
	}
}

func TestOriginClientIPOnlyFromTrustedProxies(t *testing.T) {
	c := originCfg()
	r := RequestFacts{RemoteAddr: "10.1.1.1:1", Host: "h", XForwardedFor: "198.51.100.7, 10.2.2.2"}
	got, err := Origin(r, c)
	if err != nil || got.ClientIP != netip.MustParseAddr("198.51.100.7") || got.PeerIP != netip.MustParseAddr("10.1.1.1") {
		t.Fatalf("%+v %v", got, err)
	}
	r.RemoteAddr = "203.0.113.9:1"
	if got, _ = Origin(r, c); got.ClientIP != netip.MustParseAddr("203.0.113.9") {
		t.Fatalf("an untrusted peer's X-Forwarded-For is ignored: %+v", got)
	}
	r.RemoteAddr, r.XForwardedFor = "10.1.1.1:1", "not-an-ip"
	if got, _ = Origin(r, c); got.ClientIP != netip.MustParseAddr("10.1.1.1") {
		t.Fatalf("an unparseable chain is not believed: %+v", got)
	}
	for form, want := range map[string]string{
		"198.51.100.7:":      "198.51.100.7",
		"198.51.100.7:abc":   "198.51.100.7",
		"198.51.100.7:70000": "198.51.100.7",
		"[198.51.100.7]:80":  "198.51.100.7",
		"[2001:db8::1]:443":  "2001:db8::1",
	} {
		r.XForwardedFor = form
		if got, _ = Origin(r, c); got.ClientIP != netip.MustParseAddr(want) {
			t.Fatalf("%q: %+v", form, got)
		}
	}
	r.RemoteAddr, r.XForwardedFor = "10.1.1.1:", "198.51.100.7"
	if got, err = Origin(r, c); err != nil || got.PeerIP != netip.MustParseAddr("10.1.1.1") {
		t.Fatalf("a peer with an empty port: %+v %v", got, err)
	}
	r.RemoteAddr = "10.1.1.1:1"
	r.XForwardedFor = "::ffff:198.51.100.7"
	if got, _ = Origin(r, c); got.ClientIP != netip.MustParseAddr("198.51.100.7") {
		t.Fatalf("v4-mapped addresses are unmapped: %+v", got)
	}
}

func TestOriginRefusals(t *testing.T) {
	c := originCfg()
	if _, err := Origin(RequestFacts{RemoteAddr: "nonsense", Host: "h"}, c); !errors.Is(err, ErrInvalidPeerAddress) {
		t.Errorf("peer: %v", err)
	}
	if _, err := Origin(RequestFacts{RemoteAddr: "1.2.3.4:1", Host: ""}, c); !errors.Is(err, ErrInvalidTargetOrigin) {
		t.Errorf("target: %v", err)
	}
	for _, origin := range [][]string{{""}, {"null"}, {"https://a.example, https://b.example"}, {"a", "b"}, {"ftp://x"}} {
		if _, err := Origin(RequestFacts{RemoteAddr: "1.2.3.4:1", Host: "h", Origin: origin}, c); !errors.Is(err, ErrInvalidBrowserOrigin) {
			t.Errorf("origin %q: %v", origin, err)
		}
	}
}

func TestPasskeyAvailability(t *testing.T) {
	c := originCfg()
	cases := []struct {
		origin string
		ok     bool
		why    PasskeyUnavailableReason
	}{
		{"https://photos.example.com", true, ""},
		{"http://localhost:8080", true, ""},
		{"http://photos.example.com", false, PasskeyUnavailableSecureOriginRequired},
		{"http://192.168.1.2", false, PasskeyUnavailableSecureOriginRequired},
		{"https://192.168.1.2", false, PasskeyUnavailableDomainRequired},
		{"https://[::1]", false, PasskeyUnavailableDomainRequired},
		{"nonsense", false, PasskeyUnavailableInvalidOrigin},
	}
	for _, tc := range cases {
		ok, why := PasskeyAvailability(tc.origin, c)
		if ok != tc.ok || why != tc.why {
			t.Errorf("%s: %v %q", tc.origin, ok, why)
		}
	}
	c.PasskeyEnabled = false
	if ok, why := PasskeyAvailability("https://photos.example.com", c); ok || why != PasskeyUnavailableDisabled {
		t.Errorf("disabled: %v %q", ok, why)
	}
}

func TestCookiePolicy(t *testing.T) {
	cases := []struct {
		name            string
		target, browser string
		mode            SameSiteMode
		secure          bool
		err             error
	}{
		{"same site over http", "http://h:8080", "http://h:8080", SameSiteLax, false, nil},
		{"same site over https", "https://h", "https://h", SameSiteLax, true, nil},
		{"cross site over https", "https://api.example.com", "https://app.example.com", SameSiteNone, true, nil},
		{"cross site over http", "http://api.example.com", "https://app.example.com", SameSiteNone, true, ErrCrossSiteNeedsHTTPS},
		{"scheme differs", "https://h", "http://h", SameSiteNone, true, nil},
	}
	for _, c := range cases {
		mode, secure, err := CookiePolicy(OriginContext{TargetOrigin: c.target, BrowserOrigin: c.browser})
		if mode != c.mode || secure != c.secure || !errors.Is(err, c.err) {
			t.Errorf("%s: %v %v %v", c.name, mode, secure, err)
		}
	}
	if _, _, err := CookiePolicy(OriginContext{}); err == nil {
		t.Error("an unresolved target is an error")
	}
}

func TestTrustedSessionOrigin(t *testing.T) {
	c := originCfg()
	res := &OriginContext{TargetOrigin: "https://photos.example.com"}
	cases := []struct {
		name string
		r    RequestFacts
		res  *OriginContext
		ok   bool
	}{
		{"no origin, no referer", RequestFacts{}, res, true},
		{"cross-site fetch with nothing to verify", RequestFacts{SecFetchSite: "Cross-Site"}, res, false},
		{"same-site fetch with nothing to verify", RequestFacts{SecFetchSite: "same-site"}, res, true},
		{"origin is the target", RequestFacts{Origin: []string{"https://photos.example.com"}}, res, true},
		{"origin is on the credentialed list", RequestFacts{Origin: []string{"https://app.example.com"}}, res, true},
		{"origin is a stranger", RequestFacts{Origin: []string{"https://evil.example"}}, res, false},
		{"origin cannot be read", RequestFacts{Origin: []string{"nonsense"}}, res, false},
		{"unresolved request", RequestFacts{Origin: []string{"https://photos.example.com"}}, nil, false},
		{"referer stands in for origin", RequestFacts{Referer: "https://photos.example.com/page?x=1"}, res, true},
		{"referer of a stranger", RequestFacts{Referer: "https://evil.example/page"}, res, false},
		{"referer that is not a URL", RequestFacts{Referer: "/relative"}, res, false},
	}
	for _, tc := range cases {
		if err := TrustedSessionOrigin(tc.r, tc.res, c); (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrUntrustedOrigin)) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
