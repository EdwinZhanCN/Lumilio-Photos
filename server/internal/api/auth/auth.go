package auth

import (
	"net/http"
	"time"

	"server/internal/api/httporigin"
	"server/internal/auth"

	"github.com/danielgtaylor/huma/v2"
	"go.uber.org/zap"
)

// Deps are what the authentication and user operations call. They are used
// only when a request arrives, so the spec export registers with a zero
// Deps.
type Deps struct {
	Service *auth.Service
	Users   auth.UserService
	// RateLimiter is nil when authentication attempts are not limited.
	RateLimiter     *RateLimiter
	RefreshTokenTTL time.Duration
	// OriginPolicy decides whether a browser origin may use passkeys.
	OriginPolicy *httporigin.Policy
	// SecurityLog records administrator access resets.
	SecurityLog *zap.Logger
}

// AuthOutput is the response of an operation that may issue a browser
// session: the session's refresh cookie, and the tokens or the next
// challenge in the body.
type AuthOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the issued session"`
	Body      AuthResponseDTO
}

// Register adds the authentication, MFA, passkey, and user operations to
// api.
func Register(api huma.API, deps Deps) {
	if deps.SecurityLog == nil {
		deps.SecurityLog = zap.NewNop()
	}
	s := sessions{service: deps.Service, refreshTokenTTL: deps.RefreshTokenTTL}
	registerSignIn(api, deps, s)
	registerSession(api, deps, s)
	registerMFA(api, deps, s)
	registerPasskeys(api, deps, s)
	registerUsers(api, deps)
}
