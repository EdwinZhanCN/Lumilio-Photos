package app

import (
	"fmt"
	"net/netip"

	"lumilio.dev/server/internal/auth"
	authhttp "lumilio.dev/server/internal/auth/http"
	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
)

// The auth service unit (manifest batch 16) wires sign-in, the browser
// session, the second factors, passkeys and the users' routes, installs the
// origin policy and the verification of a Bearer access token that the router
// asks (app-core is built before auth-core and imports neither, DESIGN 9.2,
// amendment 432), and hands its *ops.Service to the later wirings through
// Provided (amendment 454): the media routes check a media token with it.
//
// Its schema is registered by schema_auth.go (asset-core, DESIGN 4.2: a -svc
// unit never registers one). It adds no startup step and no loop: the sessions
// are rows of the catalog, the rate limiter and the spent challenges are
// memories of the generation (DESIGN 6.4).
func init() {
	Register(Wiring{Unit: "auth-svc", Batch: 16, Wire: wireAuth})
}

func wireAuth(g *Gen) error {
	secret, err := statefs.LoadOrCreateSecretKey(g.Config.Auth.SecretKeyFile)
	if err != nil {
		return fmt.Errorf("initialize root secret key: %w", err)
	}
	origin := originConfig(g.Config)
	svc, err := authops.New(authops.Config{
		Catalog: authops.NewCatalog(g.Catalog.Reader, g.Foreground),
		Clock:   g.Clock,
		Auth:    g.Config.Auth,
		Secret:  secret,
		Origin:  origin,
		Log:     g.Logs.Named("auth"),
	})
	if err != nil {
		return err
	}
	if err := Provide(g, svc); err != nil {
		return err
	}
	g.SetOriginPolicy(originPolicy(origin, svc.NoteIgnoredForwarded))
	g.SetAuthenticate(func(dl wait.Deadline, token string) (httpapi.Principal, error) {
		u, err := svc.Authenticate(dl, token)
		if err != nil {
			return httpapi.Principal{}, err
		}
		return httpapi.Principal{User: u.ID, Admin: auth.IsAdminRole(string(u.Role))}, nil
	})
	g.Register(func(api *httpapi.API) { authhttp.Register(api, svc, svc) })
	return nil
}

// originConfig is what the origin policy reads of the manifest.
func originConfig(cfg config.Config) auth.OriginConfig {
	return auth.OriginConfig{
		PasskeyEnabled: cfg.Auth.Passkey.Enabled,
		TrustedProxies: cfg.Server.Proxy.TrustedCIDRs,
		CORSAllowed:    cfg.Server.CORSAllowedOrigins,
		Normalize:      config.NormalizeOrigin,
	}
}

// originPolicy is auth.Origin, auth.TrustedSessionOrigin and the CORS list with
// the configuration bound. A request whose forwarded headers were ignored is
// reported to ignored (nil reports nothing). The facts and the context of
// httpapi have the fields of the auth types, so each converts by a plain
// conversion.
func originPolicy(oc auth.OriginConfig, ignored func(peer netip.Addr, headers []string)) httpapi.OriginPolicy {
	return httpapi.OriginPolicy{
		Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
			r := auth.RequestFacts(f)
			o, err := auth.Origin(r, oc)
			if o.ForwardedIgnored && ignored != nil {
				ignored(o.PeerIP, auth.ForwardedHeaders(r))
			}
			return httpapi.Origin(o), err
		},
		Trusted: func(f httpapi.Facts, resolved *httpapi.Origin) error {
			var r *auth.OriginContext
			if resolved != nil {
				o := auth.OriginContext(*resolved)
				r = &o
			}
			return auth.TrustedSessionOrigin(auth.RequestFacts(f), r, oc)
		},
		Normalize: func(raw string) (string, error) {
			n, _, err := oc.Normalize(raw)
			return n, err
		},
		CORSAllowed: oc.IsCORSAllowed,
	}
}
