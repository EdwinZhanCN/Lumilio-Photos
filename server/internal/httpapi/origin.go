package httpapi

import (
	"net/http"
	"net/netip"
)

// Facts are the parts of a request the origin policy reads, as the transport
// saw them. The policy itself is one pure function of the auth unit
// (auth.Origin, DESIGN 9.2); the router does not import it, so app wires it
// through OriginPolicy.
type Facts struct {
	RemoteAddr      string
	Host            string
	TLS             bool
	Origin          []string
	Referer         string
	SecFetchSite    string
	Forwarded       []string
	XForwardedProto []string
	XForwardedHost  []string
	XForwardedFor   string
}

// Origin is what the policy resolves for a request. Its fields are those of
// auth.OriginContext, so a conversion between the two is a plain one.
type Origin struct {
	PeerIP             netip.Addr
	ClientIP           netip.Addr
	TargetOrigin       string
	BrowserOrigin      string
	IsSecureContext    bool
	IsSecureForPasskey bool
	// ForwardedIgnored: the request's forwarded headers came from a peer that
	// is not a trusted proxy and were ignored.
	ForwardedIgnored bool
}

// OriginPolicy is the origin policy as the router uses it.
type OriginPolicy struct {
	// Resolve reads the facts of a request. Any error answers 400
	// about/bad-request before routing.
	Resolve func(Facts) (Origin, error)
	// Trusted is the TrustedOrigin guard: a non-nil error refuses with
	// auth/untrusted-origin. resolved is nil when no origin was resolved.
	Trusted func(f Facts, resolved *Origin) error
	// Normalize reads an origin for CORS: its normalized text, or an error.
	Normalize func(raw string) (string, error)
	// CORSAllowed reports whether a normalized origin may use credentials.
	CORSAllowed func(normalized string) bool
}

// WithoutProxy is handler on a listener that no reverse proxy can stand in
// front of: the forwarded headers of a request are the client's own words and
// are dropped, whatever the trusted proxies are.
func WithoutProxy(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"Forwarded", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Forwarded-For"} {
			r.Header.Del(name)
		}
		handler.ServeHTTP(w, r)
	})
}

func factsOf(r *http.Request) Facts {
	return Facts{
		RemoteAddr:      r.RemoteAddr,
		Host:            r.Host,
		TLS:             r.TLS != nil,
		Origin:          r.Header.Values("Origin"),
		Referer:         r.Header.Get("Referer"),
		SecFetchSite:    r.Header.Get("Sec-Fetch-Site"),
		Forwarded:       r.Header.Values("Forwarded"),
		XForwardedProto: r.Header.Values("X-Forwarded-Proto"),
		XForwardedHost:  r.Header.Values("X-Forwarded-Host"),
		XForwardedFor:   r.Header.Get("X-Forwarded-For"),
	}
}
