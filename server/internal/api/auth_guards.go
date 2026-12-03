package api

import (
	"context"
	"errors"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/gin-gonic/gin"
)

// CurrentUserKey and UserIDKey are the gin context keys under which the
// authentication guards store the signed-in user for the gin handlers that
// have not moved to Huma; Huma operations read [httpx.Principal].
const (
	CurrentUserKey = "current_user"
	UserIDKey      = "user_id"
)

// AccessTokenAuthenticator verifies a Bearer access token.
type AccessTokenAuthenticator interface {
	AuthenticateAccessToken(ctx context.Context, token string) (*auth.UserResponse, error)
}

// AuthGuards implements the authentication guards every route runs: a
// required session, an optional one, and the administrator check.
type AuthGuards struct {
	authenticator AccessTokenAuthenticator
}

// NewAuthGuards builds the guards over the access-token verifier.
func NewAuthGuards(authenticator AccessTokenAuthenticator) *AuthGuards {
	return &AuthGuards{authenticator: authenticator}
}

// AuthMiddleware requires a valid Bearer access token and answers
// auth/session-expired without one.
func (g *AuthGuards) AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := g.authenticate(c)
		if err != nil {
			WriteProblem(c, KnownProblem(problem.SessionExpired, err))
			c.Abort()
			return
		}
		setPrincipal(c, user)
		c.Next()
	}
}

// OptionalAuthMiddleware attaches the signed-in user when the request carries
// a valid Bearer access token and lets every other request through.
func (g *AuthGuards) OptionalAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Authorization") == "" {
			c.Next()
			return
		}
		if user, err := g.authenticate(c); err == nil {
			setPrincipal(c, user)
		}
		c.Next()
	}
}

// RequireAdmin follows AuthMiddleware and answers
// auth/authentication-required or auth/permission-denied unless the
// signed-in user is an administrator.
func (g *AuthGuards) RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := httpx.Principal(c.Request.Context())
		if !ok {
			WriteProblem(c, KnownProblem(problem.AuthenticationRequired, errors.New("user not found in context")))
			c.Abort()
			return
		}
		if !auth.IsAdminRole(user.Role) {
			WriteProblem(c, KnownProblem(problem.PermissionDenied, errors.New("admin access required")))
			c.Abort()
			return
		}
		c.Next()
	}
}

func (g *AuthGuards) authenticate(c *gin.Context) (*auth.UserResponse, error) {
	authHeader := c.GetHeader("Authorization")
	if authHeader == "" {
		return nil, errors.New("authorization header is required")
	}
	tokenParts := strings.Split(authHeader, " ")
	if len(tokenParts) != 2 || tokenParts[0] != "Bearer" {
		return nil, errors.New("invalid authorization header format")
	}
	return g.authenticator.AuthenticateAccessToken(c.Request.Context(), tokenParts[1])
}

func setPrincipal(c *gin.Context, user *auth.UserResponse) {
	c.Set(CurrentUserKey, user)
	c.Set(UserIDKey, user.UserID)
	c.Request = c.Request.WithContext(httpx.WithPrincipal(c.Request.Context(), user))
}
