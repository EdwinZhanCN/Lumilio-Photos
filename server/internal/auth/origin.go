package auth

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// The origin policy (DESIGN 9.2): which origin passkeys are offered for,
// whether the refresh cookie is Secure and which site it is for, which
// forwarded headers are believed, and whether a session-changing request
// comes from a trusted origin. One pure function reads every one of them.
// Forwarded headers are believed only from a peer inside the trusted proxies;
// from any other peer they are ignored, and the context says so, so the
// server can tell the operator how to trust a proxy (IgnoredForwardedAdvice).

var (
	ErrInvalidPeerAddress   = errors.New("invalid immediate peer address")
	ErrInvalidTargetOrigin  = errors.New("invalid request target origin")
	ErrInvalidBrowserOrigin = errors.New("invalid browser origin")
)

// OriginNormalizer reads an origin: its normalized text and its URL, or an
// error. `config.NormalizeOrigin` is one; the IDNA of the host is why this
// package takes it as a value and does not carry it.
type OriginNormalizer func(raw string) (string, *url.URL, error)

// OriginConfig is what the policy reads of the manifest.
type OriginConfig struct {
	PasskeyEnabled bool
	// TrustedProxies are the prefixes whose peers' forwarded headers are read:
	// Forwarded, X-Forwarded-Proto and X-Forwarded-Host for the target origin,
	// X-Forwarded-For for the client address. Any other peer's are ignored.
	TrustedProxies []netip.Prefix
	// CORSAllowed are the normalized origins credentialed requests may come from.
	CORSAllowed []string
	Normalize   OriginNormalizer
}

// RequestFacts are the parts of a request the policy reads, as the transport
// saw them.
type RequestFacts struct {
	RemoteAddr      string // the peer, "ip" or "ip:port"
	Host            string
	TLS             bool
	Origin          []string // every Origin header value
	Referer         string
	SecFetchSite    string
	Forwarded       []string
	XForwardedProto []string
	XForwardedHost  []string
	XForwardedFor   string
}

// OriginContext is what the policy resolves for a request.
type OriginContext struct {
	PeerIP             netip.Addr
	ClientIP           netip.Addr
	TargetOrigin       string
	BrowserOrigin      string
	IsSecureContext    bool
	IsSecureForPasskey bool
	// ForwardedIgnored: the request carried Forwarded or X-Forwarded-*
	// headers and its peer is not a trusted proxy, so they were ignored.
	ForwardedIgnored bool
}

// PasskeyUnavailableReason says why passkeys are not offered.
type PasskeyUnavailableReason string

const (
	PasskeyUnavailableDisabled             PasskeyUnavailableReason = "disabled"
	PasskeyUnavailableSecureOriginRequired PasskeyUnavailableReason = "secure_origin_required"
	PasskeyUnavailableDomainRequired       PasskeyUnavailableReason = "domain_required"
	PasskeyUnavailableInvalidOrigin        PasskeyUnavailableReason = "invalid_request_origin"
)

// Origin resolves the facts of one request: the peer and client address, the
// origin the request was made to, the browser's origin, and whether passkeys
// are offered for it. When the peer is a trusted proxy, the target origin
// comes from its forwarded headers and the client address from its
// X-Forwarded-For; from any other peer they are ignored, and the target
// origin is the connection's own scheme and Host.
func Origin(r RequestFacts, c OriginConfig) (OriginContext, error) {
	peer, err := parseAddr(r.RemoteAddr)
	if err != nil {
		return OriginContext{}, fmt.Errorf("%w: %w", ErrInvalidPeerAddress, err)
	}
	proxied := c.trusted(peer)
	ignored := !proxied && len(ForwardedHeaders(r)) > 0
	target, err := targetOrigin(r, proxied, c)
	if err != nil {
		return OriginContext{PeerIP: peer, ClientIP: peer, ForwardedIgnored: ignored}, err
	}
	ctx := OriginContext{PeerIP: peer, ClientIP: peer, TargetOrigin: target, ForwardedIgnored: ignored}
	if proxied {
		ctx.ClientIP = forwardedClientIP(r.XForwardedFor, peer, c)
	}
	ctx.BrowserOrigin = ctx.TargetOrigin
	if len(r.Origin) != 0 {
		if len(r.Origin) != 1 {
			return ctx, ErrInvalidBrowserOrigin
		}
		raw := strings.TrimSpace(r.Origin[0])
		if raw == "" || strings.EqualFold(raw, "null") || strings.Contains(raw, ",") {
			return ctx, ErrInvalidBrowserOrigin
		}
		normalized, _, err := c.Normalize(raw)
		if err != nil {
			return ctx, fmt.Errorf("%w: %w", ErrInvalidBrowserOrigin, err)
		}
		ctx.BrowserOrigin = normalized
	}
	_, browserURL, _ := c.Normalize(ctx.BrowserOrigin)
	ctx.IsSecureContext = browserURL != nil &&
		(browserURL.Scheme == "https" || (browserURL.Scheme == "http" && browserURL.Hostname() == "localhost"))
	ctx.IsSecureForPasskey, _ = PasskeyAvailability(ctx.BrowserOrigin, c)
	return ctx, nil
}

// PasskeyAvailability says whether passkeys are offered for a browser origin:
// they are enabled, and the origin is https on a domain name, or http on
// localhost.
func PasskeyAvailability(browserOrigin string, c OriginConfig) (bool, PasskeyUnavailableReason) {
	if !c.PasskeyEnabled {
		return false, PasskeyUnavailableDisabled
	}
	_, u, err := c.Normalize(browserOrigin)
	if err != nil || u == nil {
		return false, PasskeyUnavailableInvalidOrigin
	}
	host := u.Hostname()
	switch u.Scheme {
	case "http":
		if host == "localhost" {
			return true, ""
		}
		return false, PasskeyUnavailableSecureOriginRequired
	case "https":
		if _, err := netip.ParseAddr(host); err == nil {
			return false, PasskeyUnavailableDomainRequired
		}
		return true, ""
	}
	return false, PasskeyUnavailableSecureOriginRequired
}

// ForwardedHeaders names the forwarded headers a request carries with a
// value, in a fixed order: Forwarded, X-Forwarded-Proto, X-Forwarded-Host,
// X-Forwarded-For.
func ForwardedHeaders(r RequestFacts) []string {
	var names []string
	present := func(name string, values ...string) {
		for _, v := range values {
			if strings.TrimSpace(v) != "" {
				names = append(names, name)
				return
			}
		}
	}
	present("Forwarded", r.Forwarded...)
	present("X-Forwarded-Proto", r.XForwardedProto...)
	present("X-Forwarded-Host", r.XForwardedHost...)
	present("X-Forwarded-For", r.XForwardedFor)
	return names
}

// IgnoredForwardedAdvice is the operator's diagnosis of forwarded headers
// ignored from peer: what was ignored, why, and how to trust the peer if it
// is the reverse proxy in front of the server.
func IgnoredForwardedAdvice(peer netip.Addr, headers []string) string {
	return fmt.Sprintf("the %s headers from %s were ignored because it is not a trusted proxy; "+
		"if it is your reverse proxy, add its address to server.proxy.trusted_cidrs "+
		"(lumilio-server config init --trusted-proxy <cidr>)", strings.Join(headers, ", "), peer)
}

// IsCORSAllowed reports whether a browser origin is on the credentialed list.
func (c OriginConfig) IsCORSAllowed(origin string) bool {
	normalized, _, err := c.Normalize(origin)
	if err != nil {
		return false
	}
	for _, allowed := range c.CORSAllowed {
		if allowed == normalized {
			return true
		}
	}
	return false
}

// SameSiteMode is the SameSite attribute of the refresh cookie.
type SameSiteMode int

const (
	SameSiteLax SameSiteMode = iota
	SameSiteNone
)

// ErrCrossSiteNeedsHTTPS is the refusal of a cross-site cookie session on a
// plain-http target (answered 400).
var ErrCrossSiteNeedsHTTPS = errors.New("cross-site cookie session requires HTTPS")

// CookiePolicy chooses SameSite and Secure of the refresh cookie from the
// resolved origin: Lax for a browser on the target's own scheme and host
// (Secure when the target is https), None and Secure for a cross-site one,
// which an http target refuses.
func CookiePolicy(o OriginContext) (SameSiteMode, bool, error) {
	target, err := url.Parse(o.TargetOrigin)
	if err != nil || o.TargetOrigin == "" {
		return SameSiteLax, false, errors.New("invalid resolved target origin")
	}
	origin, err := url.Parse(o.BrowserOrigin)
	if err != nil {
		return SameSiteLax, target.Scheme == "https", errors.New("invalid resolved browser origin")
	}
	if strings.EqualFold(origin.Scheme, target.Scheme) && strings.EqualFold(origin.Hostname(), target.Hostname()) {
		return SameSiteLax, target.Scheme == "https", nil
	}
	if target.Scheme != "https" {
		return SameSiteNone, true, ErrCrossSiteNeedsHTTPS
	}
	return SameSiteNone, true, nil
}

// ErrUntrustedOrigin is the refusal of the TrustedOrigin gate
// (`auth/untrusted-origin`).
var ErrUntrustedOrigin = errors.New("request origin is not trusted")

// TrustedSessionOrigin is the gate of the routes that create, rotate or end a
// browser session: a request with no Origin and no Referer passes unless the
// browser says it is cross-site; one that has either must be from the target
// origin or from a configured credentialed origin. resolved is nil when the
// origin policy could not resolve the request. When the origin is not the
// target and the request's forwarded headers were ignored, the refusal names
// both origins and carries IgnoredForwardedAdvice: an HTTPS proxy that is not
// trusted is the usual cause.
func TrustedSessionOrigin(r RequestFacts, resolved *OriginContext, c OriginConfig) error {
	origin := ""
	if len(r.Origin) > 0 {
		origin = strings.TrimSpace(r.Origin[0])
	}
	if origin == "" {
		if referer := strings.TrimSpace(r.Referer); referer != "" {
			parsed, err := url.Parse(referer)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				return ErrUntrustedOrigin
			}
			origin = (&url.URL{Scheme: parsed.Scheme, Host: parsed.Host}).String()
		}
	}
	if origin == "" {
		if strings.EqualFold(strings.TrimSpace(r.SecFetchSite), "cross-site") {
			return ErrUntrustedOrigin
		}
		return nil
	}
	normalized, _, err := c.Normalize(origin)
	if err != nil || resolved == nil {
		return ErrUntrustedOrigin
	}
	if normalized != resolved.TargetOrigin && !c.IsCORSAllowed(normalized) {
		if resolved.ForwardedIgnored {
			return fmt.Errorf("%w: origin %s is not the target origin %s; %s", ErrUntrustedOrigin,
				normalized, resolved.TargetOrigin, IgnoredForwardedAdvice(resolved.PeerIP, ForwardedHeaders(r)))
		}
		return ErrUntrustedOrigin
	}
	return nil
}

func (c OriginConfig) trusted(a netip.Addr) bool {
	for _, p := range c.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func parseAddr(value string) (netip.Addr, error) {
	value = strings.TrimSpace(value)
	if a, err := netip.ParseAddr(value); err == nil {
		return a.Unmap(), nil
	}
	// As the old server: any host:port that net.SplitHostPort accepts, the
	// port unchecked (legacy: httporigin/policy.go:parseRemoteAddr).
	host, err := splitHostPort(value)
	if err != nil {
		return netip.Addr{}, err
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, err
	}
	return a.Unmap(), nil
}

// targetOrigin is the origin the request was made to: the connection's scheme
// and Host, or, when proxied (the peer is a trusted proxy), the scheme and host
// its Forwarded or X-Forwarded-* headers name, Forwarded first.
func targetOrigin(r RequestFacts, proxied bool, c OriginConfig) (string, error) {
	scheme, host := "", ""
	if proxied {
		valid := func(v string) bool { _, _, err := c.Normalize("http://" + strings.TrimSpace(v)); return err == nil }
		scheme = forwardedParameter(r.Forwarded, "proto", validScheme)
		if scheme == "" {
			scheme = firstCandidate(r.XForwardedProto, validScheme)
		}
		host = forwardedParameter(r.Forwarded, "host", valid)
		if host == "" {
			host = firstCandidate(r.XForwardedHost, valid)
		}
	}
	if scheme == "" {
		scheme = "http"
		if r.TLS {
			scheme = "https"
		}
	}
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	normalized, _, err := c.Normalize(strings.ToLower(scheme) + "://" + host)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidTargetOrigin, err)
	}
	return normalized, nil
}

func validScheme(v string) bool { return strings.EqualFold(v, "http") || strings.EqualFold(v, "https") }

func firstCandidate(lines []string, valid func(string) bool) string {
	for _, line := range lines {
		for _, cand := range strings.Split(line, ",") {
			cand = strings.TrimSpace(cand)
			if valid(cand) {
				return cand
			}
		}
	}
	return ""
}

func forwardedParameter(lines []string, wanted string, valid func(string) bool) string {
	for _, line := range lines {
		for _, element := range strings.Split(line, ",") {
			for _, parameter := range strings.Split(element, ";") {
				name, value, found := strings.Cut(parameter, "=")
				if !found || !strings.EqualFold(strings.TrimSpace(name), wanted) {
					continue
				}
				value, err := unquoteForwarded(strings.TrimSpace(value))
				if err == nil && valid(value) {
					return value
				}
			}
		}
	}
	return ""
}

func unquoteForwarded(value string) (string, error) {
	if !strings.HasPrefix(value, `"`) {
		if strings.ContainsAny(value, " \t\"") {
			return "", errors.New("invalid token")
		}
		return value, nil
	}
	return strconv.Unquote(value)
}

// forwardedClientIP walks X-Forwarded-For from the right and answers the
// first address that is not a trusted proxy; a header that does not parse is
// not believed.
func forwardedClientIP(header string, peer netip.Addr, c OriginConfig) netip.Addr {
	raw := strings.TrimSpace(header)
	if raw == "" {
		return peer
	}
	parts := strings.Split(raw, ",")
	chain := make([]netip.Addr, 0, len(parts)+1)
	for _, part := range parts {
		a, err := parseAddr(part)
		if err != nil {
			return peer
		}
		chain = append(chain, a)
	}
	chain = append(chain, peer)
	for i := len(chain) - 1; i >= 0; i-- {
		if !c.trusted(chain[i]) {
			return chain[i]
		}
	}
	return chain[0]
}

// splitHostPort is net.SplitHostPort without its port: the host of "host:port"
// or "[host]:port", the port being any text. The package is pure, so the
// standard library's own rules are written out here.
func splitHostPort(hostport string) (string, error) {
	var host, rest string
	if strings.HasPrefix(hostport, "[") {
		end := strings.IndexByte(hostport, ']')
		if end < 0 {
			return "", errors.New("missing ']' in address")
		}
		if end+1 == len(hostport) || hostport[end+1] != ':' {
			return "", errors.New("missing port in address")
		}
		host, rest = hostport[1:end], hostport[end+2:]
		if strings.ContainsAny(host, "[]") {
			return "", errors.New("unexpected bracket in host")
		}
	} else {
		i := strings.LastIndexByte(hostport, ':')
		if i < 0 {
			return "", errors.New("missing port in address")
		}
		host, rest = hostport[:i], hostport[i+1:]
		if strings.Contains(host, ":") {
			return "", errors.New("too many colons in address")
		}
		if strings.ContainsAny(host, "[]") {
			return "", errors.New("unexpected bracket in host")
		}
	}
	if strings.ContainsAny(rest, "[]") {
		return "", errors.New("unexpected bracket in port")
	}
	return host, nil
}
