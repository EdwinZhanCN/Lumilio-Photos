// Package http is the HTTP edge of the auth unit: sign-in and the browser
// session, the second factors, passkeys, the security proofs and the users of
// the account pages, registered through huma as the old server registered
// them (DESIGN 9.1, amendment 483; legacy: server/internal/api/auth). huma has
// already checked the parameters, the body and the gates of gates.tsv; a
// handler reads the origin and the refresh cookie, asks the rate limiter
// where the old handler did, calls the operations of internal/auth/ops and
// maps what they refuse to the contract's Problems.
package http

import (
	"errors"
	nethttp "net/http"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// Reads is what the Read operations ask. Its production value is
// *ops.Service, one of the counted sites of DESIGN 9.3 (U21): its reads are
// on the generation's reader, not the request's, until the check
// `read-handlers` converts the nine together.
type Reads interface {
	PasskeyAvailability(browserOrigin string) (bool, auth.PasskeyUnavailableReason)
	CSRFToken(refreshToken string) string
	User(dl wait.Deadline, id auth.UserID) (compose.View, error)
	MediaToken(dl wait.Deadline, id auth.UserID) (string, time.Time, error)
	MFAStatus(dl wait.Deadline, id auth.UserID) (auth.MFAStatus, error)
	ListPasskeys(dl wait.Deadline, id auth.UserID) ([]ops.PasskeySummary, error)
}

// Writes is what the Write operations ask: the limiter, the browser session
// and the operations that sign in, rotate, revoke and change an account.
type Writes interface {
	Limiter() *ops.RateLimiter
	Now() time.Time
	RefreshTokenTTL() time.Duration

	CSRFToken(refreshToken string) string
	ValidCSRFToken(refreshToken, csrf string) bool
	Register(dl wait.Deadline, username, password string) (*ops.Session, error)
	Login(dl wait.Deadline, username, password string) (*ops.Session, error)
	LoginOptions(dl wait.Deadline, username string) (auth.LoginOptions, error)
	Refresh(dl wait.Deadline, token string) (*ops.Session, error)
	Logout(token string) error
	Replace(previous, issued string) error
	Discard(issued string) error
	CompletePasswordChange(dl wait.Deadline, token, newPassword string) (*ops.Session, error)

	VerifySecurity(dl wait.Deadline, id auth.UserID, in ops.SecurityInput) (ops.Proof, error)
	VerifyLoginMFA(dl wait.Deadline, token, code, method string) (*ops.Session, error)
	BeginTOTPSetup(dl wait.Deadline, id auth.UserID, securityToken string) (ops.TOTPSetup, error)
	EnableTOTP(dl wait.Deadline, id auth.UserID, setupToken, code string) (ops.RecoveryCodes, error)
	DisableTOTP(dl wait.Deadline, id auth.UserID, securityToken string) (ops.StatusResult, error)
	RegenerateRecoveryCodes(dl wait.Deadline, id auth.UserID, securityToken string) (ops.RecoveryCodes, error)

	BeginPasskeyLogin(dl wait.Deadline, username, origin string) (ops.PasskeyOptions, error)
	VerifyPasskeyLogin(dl wait.Deadline, challengeToken string, credential []byte, origin string) (*ops.Session, error)
	BeginPasskeyEnrollment(dl wait.Deadline, id auth.UserID, origin string) (ops.PasskeyOptions, error)
	VerifyPasskeyEnrollment(dl wait.Deadline, id auth.UserID, challengeToken string, credential []byte, securityToken, origin string) (ops.PasskeyEnrolled, error)
	DeletePasskey(dl wait.Deadline, id auth.UserID, passkeyID int64, securityToken string) (ops.StatusResult, error)

	UpdateOwnProfile(dl wait.Deadline, id auth.UserID, e ops.ProfileEdit) (compose.View, error)
	AdminUpdateUser(dl wait.Deadline, actor, target auth.UserID, e ops.UserEdit) (compose.View, error)
	ChangePassword(dl wait.Deadline, id auth.UserID, current, next string) error
	ResetAccess(dl wait.Deadline, actor, target auth.UserID) (ops.ResetResult, error)
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

const (
	refreshCookieName = "lumilio_refresh"
	refreshCookiePath = "/api/v1/auth"
)

var (
	authTags  = []string{"auth"}
	usersTags = []string{"users"}
)

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register adds the authentication, MFA, passkey and user operations to api
// (legacy: server/internal/api/auth/auth.go:38-50). Their gates are
// gates.tsv's. A GET is a Read operation; every other is a Write, since the
// old handlers rotate, revoke and issue.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	registerSignIn(api, reads, writes)
	registerSession(api, reads, writes)
	registerMFA(api, reads, writes)
	registerPasskeys(api, reads, writes)
	registerUsers(api, writes)
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- the refresh cookie and the CSRF proof ----

// requireCookie is the refresh credential, or auth/session-expired: no
// cookie is cleared, as none is a session (legacy: session.go:110-117).
func requireCookie(cookie RefreshCookie) (string, error) {
	if strings.TrimSpace(cookie.RefreshToken) == "" {
		return "", problem.Refuse(problem.AuthSessionExpired, errors.New("refresh cookie is missing or empty"))
	}
	return cookie.RefreshToken, nil
}

// requireCSRF is the 403 of a proof that is not bound to the cookie.
func requireCSRF(writes Writes, header CSRFHeader, refresh string) error {
	if !writes.ValidCSRFToken(refresh, strings.TrimSpace(header.CSRFToken)) {
		return problem.Refuse(problem.AboutForbidden, errors.New("invalid CSRF token"))
	}
	return nil
}

// cookiePolicy chooses SameSite and Secure of the refresh cookie from the
// request's resolved origin (auth.CookiePolicy).
func cookiePolicy(c *httpapi.Call) (nethttp.SameSite, bool, error) {
	mode, secure, err := auth.CookiePolicy(auth.OriginContext(c.Origin))
	if mode == auth.SameSiteNone {
		return nethttp.SameSiteNoneMode, secure, err
	}
	return nethttp.SameSiteLaxMode, secure, err
}

// clearCookie is the expired refresh cookie that ends the browser session.
func clearCookie(c *httpapi.Call) nethttp.Cookie {
	sameSite, secure, _ := cookiePolicy(c)
	return nethttp.Cookie{
		Name: refreshCookieName, Value: "", Path: refreshCookiePath, MaxAge: -1,
		Expires: time.Unix(1, 0).UTC(), HttpOnly: true, Secure: secure, SameSite: sameSite,
	}
}

// install is the refresh cookie of a newly issued session and the CSRF proof
// bound to it. The cookie the request carried is revoked; when the session
// cannot be installed it is revoked instead, so no session is issued that the
// browser cannot hold (legacy: server/internal/api/auth/session.go:44-76).
func install(writes Writes, c *httpapi.Call, previous, issued string) (nethttp.Cookie, string, error) {
	sameSite, secure, err := cookiePolicy(c)
	if err != nil {
		_ = writes.Discard(issued)
		return nethttp.Cookie{}, "", problem.Refuse(problem.AboutBadRequest, err)
	}
	if err := writes.Replace(previous, issued); err != nil {
		return nethttp.Cookie{}, "", err
	}
	ttl := writes.RefreshTokenTTL()
	cookie := nethttp.Cookie{
		Name: refreshCookieName, Value: issued, Path: refreshCookiePath, MaxAge: int(ttl.Seconds()),
		Expires: writes.Now().Add(ttl).UTC(), HttpOnly: true, Secure: secure, SameSite: sameSite,
	}
	return cookie, writes.CSRFToken(issued), nil
}

// session installs the session an operation issued, if any, and returns its
// cookies and CSRF proof (legacy: session.go:96-108).
func session(writes Writes, c *httpapi.Call, current RefreshCookie, s *ops.Session) ([]nethttp.Cookie, string, error) {
	if !s.Issued() {
		return nil, "", nil
	}
	cookie, csrf, err := install(writes, c, strings.TrimSpace(current.RefreshToken), s.RefreshToken)
	if err != nil {
		return nil, "", err
	}
	return []nethttp.Cookie{cookie}, csrf, nil
}

// authResponse is the answer of an operation that may issue a session: when
// the session carries a refresh credential its cookie is installed and the
// CSRF proof goes in the body (legacy: session.go:78-94).
func authResponse(writes Writes, c *httpapi.Call, cookie RefreshCookie, s *ops.Session) (*AuthOutput, error) {
	out := &AuthOutput{}
	if body := sessionDTO(s); body != nil {
		out.Body = *body
	}
	setCookie, csrf, err := session(writes, c, cookie, s)
	if err != nil {
		return nil, err
	}
	out.Body.CSRFToken, out.SetCookie = csrf, setCookie
	return out, nil
}

// nested is the session a security mutation reissued, with its proof, and
// its cookies.
func nested(writes Writes, c *httpapi.Call, cookie RefreshCookie, s *ops.Session) (*AuthResponseDTO, []nethttp.Cookie, error) {
	body := sessionDTO(s)
	setCookie, csrf, err := session(writes, c, cookie, s)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		body.CSRFToken = csrf
	}
	return body, setCookie, nil
}

func is(err error, targets ...error) bool {
	for _, t := range targets {
		if errors.Is(err, t) {
			return true
		}
	}
	return false
}

func about(code problem.Code, err error) error { return problem.Refuse(code, err) }

// ---- the limiter ----

func allowNetwork(writes Writes, c *httpapi.Call, scope string) error {
	return writes.Limiter().AllowNetwork(writes.Now(), scope, c.Origin.ClientIP)
}

func allowUsername(writes Writes, scope, username string) error {
	return writes.Limiter().AllowUsername(writes.Now(), scope, username)
}

func allowCredential(writes Writes, scope, value string) error {
	return writes.Limiter().AllowCredential(writes.Now(), scope, value)
}

// ---- sign-in (legacy: server/internal/api/auth/signin.go) ----

func registerSignIn(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/register/start",
		Summary:     "Register a new account",
		Description: "Create a new account from a username and password and issue session tokens. The first account is the administrator; afterwards registration is closed unless the administrator opens it in the system settings. MFA (TOTP/passkey) is optional and added afterwards.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Account created successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusForbidden, "Registration is closed"),
			documented(nethttp.StatusConflict, "User already exists"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, registerStart))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/login/options",
		Summary:     "Probe login options",
		Description: "Identifier-first capability probe. Always returns password:true for valid usernames; passkey:true only when the active account has at least one passkey. Does not reveal TOTP enrollment. Unknown and inactive usernames match the password-only shape.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Login options for the username",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, loginOptions))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/auth/browser-capabilities",
		Summary:     "Get browser authentication capabilities",
		Description: "Report whether this request origin can use passkeys for the configured canonical origin.",
		Tags:        authTags,
		Access:      httpapi.Read,
		Success:     "Browser capabilities",
	}, read(reads, browserCapabilities))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Login user",
		Description: "Authenticate user with username and password. Returns an MFA challenge instead of session tokens when TOTP is enabled.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Login successful",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Invalid credentials"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, login))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/password-change/complete",
		Summary:     "Complete required password change",
		Description: "Replace a temporary reset password using the short-lived token returned by login.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Password changed and session issued",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid password"),
			documented(nethttp.StatusUnauthorized, "Invalid or expired password change token"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, completePasswordChange))
}

func registerStart(writes Writes, c *httpapi.Call, in *StartRegistrationInput) (*AuthOutput, error) {
	if err := allowNetwork(writes, c, ops.ScopeRegister); err != nil {
		return nil, err
	}
	s, err := writes.Register(c.Deadline(wait.WriteForeground), in.Body.Username, in.Body.Password)
	switch {
	case is(err, auth.ErrInvalidUsernameFormat, auth.ErrWeakPassword):
		return nil, about(problem.AboutBadRequest, err)
	case is(err, auth.ErrRegistrationClosed):
		return nil, about(problem.AuthRegistrationClosed, err)
	case is(err, auth.ErrUserAlreadyExists):
		return nil, about(problem.AboutConflict, err)
	case err != nil:
		return nil, err
	}
	return authResponse(writes, c, in.RefreshCookie, s)
}

func loginOptions(writes Writes, c *httpapi.Call, in *LoginOptionsInput) (*LoginOptionsOutput, error) {
	if err := allowNetwork(writes, c, ops.ScopeLoginOptions); err != nil {
		return nil, err
	}
	o, err := writes.LoginOptions(c.Deadline(wait.ReadSnapshot), in.Body.Username)
	switch {
	case is(err, auth.ErrInvalidUsernameFormat):
		return nil, about(problem.AboutBadRequest, err)
	case err != nil:
		return nil, err
	}
	// The passkey is offered only where the origin can use one (legacy:
	// signin.go:103-110, PasskeyAvailability of the resolved origin).
	return &LoginOptionsOutput{Body: LoginOptionsResponseDTO{Password: o.Password, Passkey: o.Passkey && c.Origin.IsSecureForPasskey}}, nil
}

func browserCapabilities(reads Reads, c *httpapi.Call, _ *struct{}) (*BrowserCapabilitiesOutput, error) {
	available, reason := reads.PasskeyAvailability(c.Origin.BrowserOrigin)
	return &BrowserCapabilitiesOutput{Body: BrowserCapabilitiesDTO{
		CurrentOrigin: c.Origin.BrowserOrigin, PasskeyAvailable: available,
		PasskeyUnavailableReason: string(reason), InsecureTransport: !c.Origin.IsSecureContext,
	}}, nil
}

func login(writes Writes, c *httpapi.Call, in *LoginInput) (*AuthOutput, error) {
	if err := allowNetwork(writes, c, ops.ScopeLogin); err != nil {
		return nil, err
	}
	if err := allowUsername(writes, ops.ScopeLogin, in.Body.Username); err != nil {
		return nil, err
	}
	s, err := writes.Login(c.Deadline(wait.WriteForeground), in.Body.Username, in.Body.Password)
	switch {
	case is(err, auth.ErrUserNotFound, auth.ErrInvalidPassword):
		return nil, about(problem.AuthInvalidCredentials, err)
	case err != nil:
		return nil, err
	}
	writes.Limiter().ResetUsername(ops.ScopeLogin, in.Body.Username)
	return authResponse(writes, c, in.RefreshCookie, s)
}

func completePasswordChange(writes Writes, c *httpapi.Call, in *CompleteRequiredPasswordChangeInput) (*AuthOutput, error) {
	s, err := writes.CompletePasswordChange(c.Deadline(wait.WriteForeground), in.Body.PasswordChangeToken, in.Body.NewPassword)
	switch {
	case is(err, auth.ErrWeakPassword):
		return nil, about(problem.AboutBadRequest, err)
	case is(err, auth.ErrInvalidPasswordChangeToken):
		return nil, about(problem.AboutUnauthorized, err)
	case err != nil:
		return nil, err
	}
	return authResponse(writes, c, in.RefreshCookie, s)
}

// ---- the browser session (legacy: server/internal/api/auth/tokens.go) ----

func registerSession(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/auth/csrf",
		Summary:     "Get refresh-session CSRF token",
		Description: "Return a CSRF token bound to the current HttpOnly refresh cookie",
		Tags:        authTags,
		Access:      httpapi.Read,
		Success:     "CSRF token issued",
		Problems:    []httpapi.Problem{documented(nethttp.StatusUnauthorized, "No refresh-cookie session")},
	}, read(reads, csrf))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/refresh",
		Summary:     "Refresh access token",
		Description: "Rotate the HttpOnly refresh cookie and issue a new access token. Requires X-CSRF-Token bound to the current cookie session.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Token refreshed successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Invalid or expired refresh token"),
			documented(nethttp.StatusForbidden, "Invalid CSRF token"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
			documented(nethttp.StatusServiceUnavailable, "The catalog is busy and the cookie was not rotated, so it can be presented again"),
		},
	}, write(writes, refresh))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/logout",
		Summary:     "Logout user",
		Description: "Revoke and clear the current HttpOnly refresh-cookie session",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Logout successful",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusForbidden, "Invalid CSRF token"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, logout))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Get current user",
		Description: "Get information about the currently authenticated user",
		Tags:        authTags,
		Access:      httpapi.Read,
		Success:     "User information retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, me))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/auth/media-token",
		Summary:     "Get media access token",
		Description: "Generate a short-lived media token for image/video/audio URL authorization in browser media elements.",
		Tags:        authTags,
		Access:      httpapi.Read,
		Success:     "Media token issued successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, mediaToken))
}

func csrf(reads Reads, _ *httpapi.Call, in *CSRFTokenInput) (*CSRFTokenOutput, error) {
	// The refresh record is neither rotated nor read: refresh stays the
	// authoritative validation point.
	refresh, err := requireCookie(in.RefreshCookie)
	if err != nil {
		return nil, err
	}
	return &CSRFTokenOutput{Body: CSRFTokenDTO{CSRFToken: reads.CSRFToken(refresh)}}, nil
}

func refresh(writes Writes, c *httpapi.Call, in *RefreshInput) (*AuthOutput, error) {
	token, err := requireCookie(in.RefreshCookie)
	if err != nil {
		return nil, err
	}
	if err := requireCSRF(writes, in.CSRFHeader, token); err != nil {
		return nil, err
	}
	if err := allowNetwork(writes, c, ops.ScopeRefresh); err != nil {
		return nil, err
	}
	if err := allowCredential(writes, ops.ScopeRefresh, token); err != nil {
		return nil, err
	}
	s, err := writes.Refresh(c.Deadline(wait.WriteForeground), token)
	switch {
	case is(err, auth.ErrTokenNotFound, auth.ErrInvalidToken, auth.ErrExpiredToken, auth.ErrPasswordChangeRequired,
		auth.ErrUserNotFound):
		// A session that cannot be refreshed, a deactivated or deleted user's
		// included, is session-expired, and the refusal clears the cookie.
		cleared := clearCookie(c)
		c.W.Header().Add("Set-Cookie", cleared.String())
		return nil, about(problem.AuthSessionExpired, err)
	case errors.Is(err, wait.ErrTimeout):
		return nil, problem.Refuse(problem.CatalogBusy, err)
	case err != nil:
		return nil, err
	}
	writes.Limiter().ResetCredential(ops.ScopeRefresh, token)
	// The rotation has revoked the presented cookie.
	return authResponse(writes, c, RefreshCookie{}, s)
}

func logout(writes Writes, c *httpapi.Call, in *LogoutInput) (*LogoutOutput, error) {
	loggedOut := &LogoutOutput{
		SetCookie: []nethttp.Cookie{clearCookie(c)},
		Body:      dto.SuccessResponse{Message: "Logout successful"},
	}
	token := in.RefreshToken
	if strings.TrimSpace(token) == "" {
		// Without a session there is nothing to revoke: clear the cookie.
		return loggedOut, nil
	}
	if err := requireCSRF(writes, in.CSRFHeader, token); err != nil {
		return nil, err
	}
	if err := writes.Logout(token); err != nil {
		return nil, err
	}
	return loggedOut, nil
}

func me(reads Reads, c *httpapi.Call, _ *struct{}) (*MeOutput, error) {
	v, err := reads.User(c.Deadline(wait.ReadSnapshot), c.Principal.User)
	if err != nil {
		return nil, err
	}
	return &MeOutput{Body: userDTO(v)}, nil
}

func mediaToken(reads Reads, c *httpapi.Call, _ *struct{}) (*MediaTokenOutput, error) {
	token, expires, err := reads.MediaToken(c.Deadline(wait.ReadSnapshot), c.Principal.User)
	if err != nil {
		return nil, err
	}
	return &MediaTokenOutput{Body: MediaTokenDTO{Token: token, ExpiresAt: expires.UTC()}}, nil
}

// subjectOf is the rate-limit subject of a signed-in user's security proof.
func subjectOf(c *httpapi.Call) string { return strconv.FormatInt(int64(c.Principal.User), 10) }
