// Package auth is the HTTP transport of accounts: registration, password and
// passkey sign-in, MFA challenges, browser sessions, account security
// (TOTP, recovery codes, passkeys), and user administration, registered on
// Huma through [server/internal/api/httpx] and calling
// [server/internal/auth.Service] and [server/internal/auth.UserService].
//
// Browser sessions: access tokens are short-lived Bearer credentials. The
// refresh credential is the host-only HttpOnly lumilio_refresh cookie scoped
// to /api/v1/auth ([RefreshCookie]) and is never returned in JSON. Each
// session creation or rotation returns a CSRF proof bound to that refresh
// credential; refresh and logout require it in X-CSRF-Token ([CSRFHeader]),
// and GET /api/v1/auth/csrf recovers it for an existing cookie session.
// Every operation that issues a session installs it through one writer, so
// cookie, CSRF, and replacement semantics cannot drift between operations:
// the cookie is SameSite=Lax for a same-site browser and SameSite=None with
// Secure for a cross-site one over HTTPS, and the session it replaces is
// revoked. Operations that create, rotate, or destroy a cookie session run
// the trusted-origin guard.
//
// Sign-in attempts are rate limited per client address and per subject
// (username or opaque credential) by [RateLimiter], whose keys are keyed
// hashes that cannot be correlated across processes; a limited attempt is
// answered with auth/rate-limited and Retry-After.
package auth
