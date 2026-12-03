package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"server/config"
	"server/internal/api/httporigin"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

func newAuthService(t *testing.T) *auth.Service {
	t.Helper()
	service, err := auth.New(nil, nil, nil, config.AuthConfig{
		SecretKeyFile: filepath.Join(t.TempDir(), "lumilio-secret"),
	})
	require.NoError(t, err)
	return service
}

// newTestAPI registers the operations with deps; every request carries
// origin, as the origin policy middleware would resolve it.
func newTestAPI(t *testing.T, deps Deps, origin *httporigin.RequestContext) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		if origin != nil {
			ctx = huma.WithContext(ctx, httpx.WithRequestOrigin(ctx.Context(), *origin))
		}
		next(ctx)
	})
	Register(api, deps)
	return api
}

func resolvedOrigin(target, browser string) *httporigin.RequestContext {
	return &httporigin.RequestContext{
		PeerIP:        netip.MustParseAddr("127.0.0.1"),
		ClientIP:      netip.MustParseAddr("203.0.113.42"),
		TargetOrigin:  target,
		BrowserOrigin: browser,
	}
}

func TestInstallUsesHttpOnlyRefreshCookieAndOmitsCredential(t *testing.T) {
	service := newAuthService(t)
	s := sessions{service: service, refreshTokenTTL: time.Hour}
	ctx := httpx.WithRequestOrigin(context.Background(), *resolvedOrigin("http://192.168.1.20:6680", "http://192.168.1.20:6680"))

	output, err := s.authResponse(ctx, RefreshCookie{}, &auth.Response{
		AccessToken:  "short-lived-access",
		RefreshToken: "long-lived-refresh",
	})
	require.NoError(t, err)

	require.Len(t, output.SetCookie, 1)
	setCookie := output.SetCookie[0].String()
	require.Contains(t, setCookie, "lumilio_refresh=long-lived-refresh")
	require.Contains(t, setCookie, "Path=/api/v1/auth")
	require.Contains(t, setCookie, "HttpOnly")
	require.Contains(t, setCookie, "SameSite=Lax")
	require.NotContains(t, setCookie, "Secure")

	body, err := json.Marshal(output.Body)
	require.NoError(t, err)
	require.Equal(t, "short-lived-access", output.Body.AccessToken)
	require.NotEmpty(t, output.Body.CSRFToken)
	require.NotContains(t, string(body), "long-lived-refresh")
	require.NotContains(t, string(body), "refreshToken")
	require.True(t, service.ValidateCSRFToken("long-lived-refresh", output.Body.CSRFToken))
}

func TestInstallUsesSecureNoneCookieForHTTPSCrossSiteSession(t *testing.T) {
	s := sessions{service: newAuthService(t), refreshTokenTTL: time.Hour}
	ctx := httpx.WithRequestOrigin(context.Background(), *resolvedOrigin("https://api.photos.example", "https://ui.example.test"))

	output, err := s.authResponse(ctx, RefreshCookie{}, &auth.Response{
		AccessToken:  "short-lived-access",
		RefreshToken: "long-lived-refresh",
	})
	require.NoError(t, err)
	setCookie := output.SetCookie[0].String()
	require.Contains(t, setCookie, "Secure")
	require.Contains(t, setCookie, "SameSite=None")
}

func TestAuthResponseWithoutSessionSetsNoCookie(t *testing.T) {
	s := sessions{service: newAuthService(t), refreshTokenTTL: time.Hour}
	output, err := s.authResponse(context.Background(), RefreshCookie{}, &auth.Response{RequiresMFA: true, MFAToken: "challenge"})
	require.NoError(t, err)
	require.Empty(t, output.SetCookie)
	require.Empty(t, output.Body.CSRFToken)
	require.True(t, output.Body.RequiresMFA)
}

func TestGetCSRFTokenRequiresRefreshCookieAndBindsResponse(t *testing.T) {
	service := newAuthService(t)
	api := newTestAPI(t, Deps{Service: service}, nil)

	t.Run("missing cookie", func(t *testing.T) {
		response := api.Get("/api/v1/auth/csrf")
		require.Equal(t, http.StatusUnauthorized, response.Code)
		require.Equal(t, problem.MediaType, response.Header().Get("Content-Type"))
		var payload problem.Details
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
		require.Equal(t, problem.SessionExpired.Type, payload.Type)
		require.Equal(t, http.StatusUnauthorized, payload.Status)
		require.Regexp(t, `^urn:lumilio:problem:[0-9a-f]{32}$`, payload.Instance)
	})

	t.Run("bound token", func(t *testing.T) {
		response := api.Get("/api/v1/auth/csrf", "Cookie: lumilio_refresh=refresh-a")
		require.Equal(t, http.StatusOK, response.Code)
		var payload map[string]string
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
		require.True(t, service.ValidateCSRFToken("refresh-a", payload["csrfToken"]))
		require.False(t, service.ValidateCSRFToken("refresh-b", payload["csrfToken"]))
	})
}

func TestRefreshRejectsMissingAndTamperedCSRFTokens(t *testing.T) {
	service := newAuthService(t)
	api := newTestAPI(t, Deps{Service: service}, resolvedOrigin("http://localhost:6680", "http://localhost:6680"))
	valid := service.CSRFTokenForRefresh("refresh-a")

	for name, value := range map[string]string{
		"missing":  "",
		"tampered": valid + "x",
		"other":    service.CSRFTokenForRefresh("refresh-b"),
	} {
		t.Run(name, func(t *testing.T) {
			headers := []any{"Cookie: lumilio_refresh=refresh-a"}
			if value != "" {
				headers = append(headers, "X-CSRF-Token: "+value)
			}
			response := api.Post("/api/v1/auth/refresh", headers...)
			require.Equal(t, http.StatusForbidden, response.Code)
		})
	}
}

func TestLogoutWithoutSessionClearsTheCookie(t *testing.T) {
	api := newTestAPI(t, Deps{Service: newAuthService(t)}, resolvedOrigin("http://localhost:6680", "http://localhost:6680"))
	response := api.Post("/api/v1/auth/logout")
	require.Equal(t, http.StatusOK, response.Code)
	setCookie := response.Header().Get("Set-Cookie")
	require.Contains(t, setCookie, "lumilio_refresh=")
	require.Contains(t, setCookie, "Max-Age=0")
	require.JSONEq(t, `{"message":"Logout successful"}`, response.Body.String())
}

func TestLoginOptionsRejectInvalidAndMissingUsernames(t *testing.T) {
	api := newTestAPI(t, Deps{Service: newAuthService(t)}, nil)

	for name, body := range map[string]any{
		"invalid": map[string]string{"username": "ab"},
		"missing": map[string]string{},
	} {
		t.Run(name, func(t *testing.T) {
			response := api.Post("/api/v1/auth/login/options", body)
			require.Equal(t, http.StatusBadRequest, response.Code)
			require.NotContains(t, response.Body.String(), "totp")
			require.NotContains(t, response.Body.String(), "passkey")
		})
	}
}

func TestBrowserCapabilitiesUseResolvedOriginPolicy(t *testing.T) {
	policy, err := httporigin.New(config.ServerConfig{
		TLS: config.TLSConfig{Mode: config.TLSModeOff},
	}, config.PasskeyConfig{Enabled: true, Name: "Lumilio Photos"})
	require.NoError(t, err)

	tests := map[string]struct {
		resolved httporigin.RequestContext
		want     BrowserCapabilitiesDTO
	}{
		"Desktop local": {
			resolved: httporigin.RequestContext{
				PeerIP:             netip.MustParseAddr("127.0.0.1"),
				ClientIP:           netip.MustParseAddr("127.0.0.1"),
				TargetOrigin:       "http://localhost:6680",
				BrowserOrigin:      "http://localhost:6680",
				IsSecureContext:    true,
				IsSecureForPasskey: true,
			},
			want: BrowserCapabilitiesDTO{CurrentOrigin: "http://localhost:6680", PasskeyAvailable: true},
		},
		"Desktop LAN HTTP remote browser": {
			resolved: httporigin.RequestContext{
				PeerIP:          netip.MustParseAddr("192.168.1.30"),
				ClientIP:        netip.MustParseAddr("192.168.1.30"),
				TargetOrigin:    "http://192.168.1.20:6680",
				BrowserOrigin:   "http://192.168.1.20:6680",
				IsSecureContext: false,
			},
			want: BrowserCapabilitiesDTO{
				CurrentOrigin:            "http://192.168.1.20:6680",
				PasskeyUnavailableReason: "secure_origin_required",
				InsecureTransport:        true,
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			api := newTestAPI(t, Deps{OriginPolicy: policy}, &test.resolved)
			response := api.Get("/api/v1/auth/browser-capabilities")
			require.Equal(t, http.StatusOK, response.Code)
			var got BrowserCapabilitiesDTO
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &got))
			require.Equal(t, test.want, got)
		})
	}
}

func TestPasskeyCeremoniesRequireASecureOrigin(t *testing.T) {
	api := newTestAPI(t, Deps{Service: newAuthService(t)}, resolvedOrigin("http://192.168.1.20:6680", "http://192.168.1.20:6680"))
	response := api.Post("/api/v1/auth/passkeys/login/options", map[string]string{"username": "alice"})
	var payload problem.Details
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
	require.Equal(t, problem.PasskeyUnavailable.Type, payload.Type)
	require.Equal(t, problem.PasskeyUnavailable.Status, response.Code)
}
