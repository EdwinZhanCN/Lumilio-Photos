package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
)

const (
	refreshCookieName = "lumilio_refresh"
	refreshCookiePath = "/api/v1/auth"
)

// RefreshCookie is the browser session a request carries: the HttpOnly
// refresh cookie. An operation that issues a session reads it to revoke the
// session it replaces.
type RefreshCookie struct {
	RefreshToken string `cookie:"lumilio_refresh" doc:"HttpOnly refresh credential of the current browser session"`
}

// CSRFHeader is the CSRF proof bound to the refresh cookie, which refresh and
// logout require.
type CSRFHeader struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"CSRF proof bound to the refresh cookie"`
}

// sessions installs, rotates, and ends browser sessions. Every response that
// creates or rotates a session goes through install, so cookie, CSRF, and
// replacement semantics cannot drift between operations.
type sessions struct {
	service         *auth.Service
	refreshTokenTTL time.Duration
}

// install sets the refresh cookie of a newly issued session and returns the
// CSRF proof bound to it. A previous session cookie the request carried is
// revoked; when the session cannot be installed it is revoked instead.
func (s sessions) install(ctx context.Context, previous string, response *auth.Response) (http.Cookie, string, error) {
	sameSite, secure, err := cookiePolicy(ctx)
	if err != nil {
		_ = s.service.RevokeRefreshToken(ctx, response.RefreshToken)
		return http.Cookie{}, "", httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	if previous != "" && previous != response.RefreshToken {
		if revokeErr := s.service.RevokeRefreshToken(ctx, previous); revokeErr != nil &&
			!errors.Is(revokeErr, auth.ErrTokenNotFound) {
			_ = s.service.RevokeRefreshToken(ctx, response.RefreshToken)
			return http.Cookie{}, "", revokeErr
		}
	}
	cookie := http.Cookie{
		Name:     refreshCookieName,
		Value:    response.RefreshToken,
		Path:     refreshCookiePath,
		MaxAge:   int(s.refreshTokenTTL.Seconds()),
		Expires:  time.Now().Add(s.refreshTokenTTL).UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	}
	return cookie, s.service.CSRFTokenForRefresh(response.RefreshToken), nil
}

// authResponse is the body and cookies of an operation that may issue a
// session: when response carries a refresh token, its cookie is installed
// and the CSRF proof goes in the body.
func (s sessions) authResponse(ctx context.Context, cookie RefreshCookie, response *auth.Response) (*AuthOutput, error) {
	output := &AuthOutput{}
	if payload := ToAuthResponseDTO(response); payload != nil {
		output.Body = *payload
	}
	setCookie, csrfToken, err := s.session(ctx, cookie, response)
	if err != nil {
		return nil, err
	}
	output.Body.CSRFToken = csrfToken
	output.SetCookie = setCookie
	return output, nil
}

// session installs the session a security mutation issued, if any, and
// returns its cookies and CSRF proof.
func (s sessions) session(ctx context.Context, current RefreshCookie, response *auth.Response) ([]http.Cookie, string, error) {
	if response == nil || response.RefreshToken == "" {
		return nil, "", nil
	}
	cookie, csrfToken, err := s.install(ctx, strings.TrimSpace(current.RefreshToken), response)
	if err != nil {
		return nil, "", err
	}
	return []http.Cookie{cookie}, csrfToken, nil
}

// requireRefreshCookie returns the request's refresh credential, or the
// auth/session-expired Problem.
func requireRefreshCookie(ctx context.Context, cookie RefreshCookie) (string, error) {
	if strings.TrimSpace(cookie.RefreshToken) == "" {
		return "", httpx.Fail(ctx, problem.New(problem.SessionExpired, errors.New("refresh cookie is missing or empty")))
	}
	return cookie.RefreshToken, nil
}

// requireCSRFToken answers the about:blank 403 unless the request's CSRF
// proof is bound to refreshToken.
func (s sessions) requireCSRFToken(ctx context.Context, header CSRFHeader, refreshToken string) error {
	if !s.service.ValidateCSRFToken(refreshToken, strings.TrimSpace(header.CSRFToken)) {
		return httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("invalid CSRF token")))
	}
	return nil
}

// clearCookie ends the browser session's refresh cookie.
func clearCookie(ctx context.Context) http.Cookie {
	sameSite, secure, _ := cookiePolicy(ctx)
	return http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     refreshCookiePath,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0).UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
	}
}

// cookiePolicy chooses SameSite and Secure from the request's resolved
// origin: Lax for a same-site browser, None (and HTTPS) for a cross-site one.
func cookiePolicy(ctx context.Context) (http.SameSite, bool, error) {
	resolved, ok := httpx.RequestOrigin(ctx)
	if !ok {
		return http.SameSiteLaxMode, false, errors.New("request origin policy was not resolved")
	}
	target, err := url.Parse(resolved.TargetOrigin)
	if err != nil {
		return http.SameSiteLaxMode, false, errors.New("invalid resolved target origin")
	}
	origin, err := url.Parse(resolved.BrowserOrigin)
	if err != nil {
		return http.SameSiteLaxMode, target.Scheme == "https", errors.New("invalid resolved browser origin")
	}
	if sameCookieSite(origin, target) {
		return http.SameSiteLaxMode, target.Scheme == "https", nil
	}
	if target.Scheme != "https" {
		return http.SameSiteNoneMode, true, errors.New("cross-site cookie session requires HTTPS")
	}
	return http.SameSiteNoneMode, true, nil
}

func sameCookieSite(origin, target *url.URL) bool {
	return strings.EqualFold(origin.Scheme, target.Scheme) &&
		strings.EqualFold(origin.Hostname(), target.Hostname())
}
