package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/api/httporigin"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/gin-gonic/gin"
)

// AuthHandler handles authentication-related HTTP requests
type AuthHandler struct {
	authService     *auth.Service
	rateLimiter     *AuthRateLimiter
	refreshTokenTTL time.Duration
	originPolicy    *httporigin.Policy
}

// NewAuthHandler creates a new authentication handler
func NewAuthHandler(authService *auth.Service, rateLimiter *AuthRateLimiter, refreshTokenTTL time.Duration, originPolicy *httporigin.Policy) *AuthHandler {
	return &AuthHandler{
		authService:     authService,
		rateLimiter:     rateLimiter,
		refreshTokenTTL: refreshTokenTTL,
		originPolicy:    originPolicy,
	}
}

// StartRegistration creates a staged registration session.
// @Summary Register a new account
// @Description Create a new account from a username and password and issue session tokens. MFA (TOTP/passkey) is optional and added afterwards.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body dto.RegistrationStartRequestDTO true "Registration data"
// @Success 200 {object} dto.AuthResponseDTO "Account created successfully"
// @Failure 400 {object} api.ProblemResponse "Invalid request data"
// @Failure 409 {object} api.ProblemResponse "User already exists"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/register/start [post]
func (h *AuthHandler) StartRegistration(c *gin.Context) {
	var req dto.RegistrationStartRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	response, err := h.authService.StartRegistration(c.Request.Context(), auth.RegistrationStartRequest{
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidUsernameFormat),
			errors.Is(err, auth.ErrWeakPassword):
			api.WriteProblem(c, api.BadRequest(err))
			return
		case errors.Is(err, auth.ErrUserAlreadyExists):
			api.WriteProblem(c, api.StatusProblem(http.StatusConflict, err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}

	h.writeAuthResponse(c, response)
}

// GetLoginOptions returns which login methods to offer for a username.
// @Summary Probe login options
// @Description Identifier-first capability probe. Always returns password:true for valid usernames; passkey:true only when the active account has at least one passkey. Does not reveal TOTP enrollment. Unknown and inactive usernames match the password-only shape.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body dto.LoginOptionsRequestDTO true "Username to probe"
// @Success 200 {object} dto.LoginOptionsResponseDTO "Login options for the username"
// @Failure 400 {object} api.ProblemResponse "Invalid request data"
// @Failure 429 {object} api.ProblemResponse "Too many authentication attempts"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/login/options [post]
func (h *AuthHandler) GetLoginOptions(c *gin.Context) {
	if !h.allowAuthNetwork(c, authRateScopeLoginOptions) {
		return
	}

	var req dto.LoginOptionsRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}

	options, err := h.authService.GetLoginOptions(c.Request.Context(), req.Username)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidUsernameFormat) {
			api.WriteProblem(c, api.BadRequest(err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}

	response := dto.ToLoginOptionsResponseDTO(options)
	if h.originPolicy == nil {
		response.Passkey = false
	} else if resolved, ok := api.RequestOriginContext(c); !ok {
		response.Passkey = false
	} else {
		available, _ := h.originPolicy.PasskeyAvailability(resolved)
		response.Passkey = response.Passkey && available
	}
	api.JSONOK(c, response)
}

// GetBrowserCapabilities reports deployment/browser facts without consulting
// account state, so it is safe before username entry.
// @Summary Get browser authentication capabilities
// @Description Report whether this request origin can use passkeys for the configured canonical origin.
// @Tags auth
// @Produce json
// @Success 200 {object} dto.BrowserCapabilitiesDTO "Browser capabilities"
// @Router /api/v1/auth/browser-capabilities [get]
func (h *AuthHandler) GetBrowserCapabilities(c *gin.Context) {
	resolved, ok := api.RequestOriginContext(c)
	if !ok || h.originPolicy == nil {
		api.WriteProblem(c, api.BadRequest(errors.New("request origin policy was not resolved")))
		return
	}
	available, reason := h.originPolicy.PasskeyAvailability(resolved)
	api.JSONOK(c, dto.BrowserCapabilitiesDTO{
		CurrentOrigin:            resolved.BrowserOrigin,
		PasskeyAvailable:         available,
		PasskeyUnavailableReason: string(reason),
		InsecureTransport:        !resolved.IsSecureContext,
	})
}

// Login handles user authentication
// @Summary Login user
// @Description Authenticate user with username and password. Returns an MFA challenge instead of session tokens when TOTP is enabled.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body dto.LoginRequestDTO true "Login credentials"
// @Success 200 {object} dto.AuthResponseDTO "Login successful"
// @Failure 400 {object} api.ProblemResponse "Invalid request data"
// @Failure 401 {object} api.ProblemResponse "Invalid credentials"
// @Failure 429 {object} api.ProblemResponse "Too many authentication attempts"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	if !h.allowAuthNetwork(c, authRateScopeLogin) {
		return
	}

	var req dto.LoginRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if !h.allowAuthUsername(c, authRateScopeLogin, req.Username) {
		return
	}

	authResponse, err := h.authService.Login(c.Request.Context(), auth.LoginRequest{
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		if errors.Is(err, auth.ErrUserNotFound) || errors.Is(err, auth.ErrInvalidPassword) {
			api.WriteProblem(c, api.KnownProblem(problem.InvalidCredentials, err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}

	h.resetAuthUsername(authRateScopeLogin, req.Username)
	h.writeAuthResponse(c, authResponse)
}

// CompleteRequiredPasswordChange exchanges a single-purpose challenge for a
// normal authenticated session after the user chooses a permanent password.
// @Summary Complete required password change
// @Description Replace a temporary reset password using the short-lived token returned by login.
// @Tags auth
// @Accept json
// @Produce json
// @Param request body dto.CompleteRequiredPasswordChangeRequestDTO true "Password change payload"
// @Success 200 {object} dto.AuthResponseDTO "Password changed and session issued"
// @Failure 400 {object} api.ProblemResponse "Invalid password"
// @Failure 401 {object} api.ProblemResponse "Invalid or expired password change token"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/password-change/complete [post]
func (h *AuthHandler) CompleteRequiredPasswordChange(c *gin.Context) {
	var req dto.CompleteRequiredPasswordChangeRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	response, err := h.authService.CompleteRequiredPasswordChange(c.Request.Context(), req.PasswordChangeToken, req.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrWeakPassword):
			api.WriteProblem(c, api.BadRequest(err))
		case errors.Is(err, auth.ErrInvalidPasswordChangeToken):
			api.WriteProblem(c, api.Unauthorized(err))
		default:
			api.WriteProblem(c, api.Internal(err))
		}
		return
	}
	h.writeAuthResponse(c, response)
}

// RefreshToken handles JWT token refresh
// @Summary Refresh access token
// @Description Rotate the HttpOnly refresh cookie and issue a new access token. Requires X-CSRF-Token bound to the current cookie session.
// @Tags auth
// @Produce json
// @Success 200 {object} dto.AuthResponseDTO "Token refreshed successfully"
// @Failure 403 {object} api.ProblemResponse "Invalid CSRF token"
// @Failure 401 {object} api.ProblemResponse "Invalid or expired refresh token"
// @Failure 429 {object} api.ProblemResponse "Too many authentication attempts"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/refresh [post]
func (h *AuthHandler) RefreshToken(c *gin.Context) {
	refreshToken, ok := h.requireRefreshCookie(c)
	if !ok {
		return
	}
	if !h.requireCSRFToken(c, refreshToken) {
		return
	}
	if !h.allowAuthNetwork(c, authRateScopeRefresh) {
		return
	}
	if !h.allowAuthOpaqueSubject(c, authRateScopeRefresh, refreshToken) {
		return
	}

	authResponse, err := h.authService.RefreshToken(c.Request.Context(), refreshToken)
	if err != nil {
		if errors.Is(err, auth.ErrTokenNotFound) ||
			errors.Is(err, auth.ErrInvalidToken) ||
			errors.Is(err, auth.ErrExpiredToken) ||
			errors.Is(err, auth.ErrPasswordChangeRequired) {
			h.clearAuthCookies(c)
			api.WriteProblem(c, api.KnownProblem(problem.SessionExpired, err))
			return
		}
		api.WriteProblem(c, api.Internal(err))
		return
	}

	h.resetAuthOpaqueSubject(authRateScopeRefresh, refreshToken)
	h.writeAuthResponse(c, authResponse)
}

// Logout handles user logout
// @Summary Logout user
// @Description Revoke and clear the current HttpOnly refresh-cookie session
// @Tags auth
// @Produce json
// @Success 200 {object} api.SuccessResponse "Logout successful"
// @Failure 403 {object} api.ProblemResponse "Invalid CSRF token"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	refreshToken, err := c.Cookie(refreshCookieName)
	if errors.Is(err, http.ErrNoCookie) || strings.TrimSpace(refreshToken) == "" {
		h.clearAuthCookies(c)
		api.JSONOK(c, api.SuccessResponse{Message: "Logout successful"})
		return
	}
	if err != nil {
		api.WriteProblem(c, api.BadRequest(err))
		return
	}
	if !h.requireCSRFToken(c, refreshToken) {
		return
	}

	err = h.authService.RevokeRefreshToken(c.Request.Context(), refreshToken)
	if err != nil {
		if !errors.Is(err, auth.ErrTokenNotFound) {
			api.WriteProblem(c, api.Internal(err))
			return
		}
	}

	h.clearAuthCookies(c)
	api.JSONOK(c, api.SuccessResponse{Message: "Logout successful"})
}

// Me returns the current authenticated user's information
// @Summary Get current user
// @Description Get information about the currently authenticated user
// @Tags auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.UserDTO "User information retrieved successfully"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/me [get]
func (h *AuthHandler) Me(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	api.JSONOK(c, dto.ToUserDTO(*user))
}

// GetMediaToken issues a short-lived token that can be attached to media URLs.
// @Summary Get media access token
// @Description Generate a short-lived media token for image/video/audio URL authorization in browser media elements.
// @Tags auth
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.MediaTokenDTO "Media token issued successfully"
// @Failure 401 {object} api.ProblemResponse "Unauthorized"
// @Failure 500 {object} api.ProblemResponse "Internal server error"
// @Router /api/v1/auth/media-token [get]
func (h *AuthHandler) GetMediaToken(c *gin.Context) {
	user, ok := requireCurrentUser(c)
	if !ok {
		return
	}

	token, expiresAt, err := h.authService.GenerateMediaToken(c.Request.Context(), user.UserID)
	if err != nil {
		api.WriteProblem(c, api.Internal(err))
		return
	}

	api.JSONOK(c, dto.MediaTokenDTO{
		Token:     token,
		ExpiresAt: expiresAt,
	})
}

// AuthMiddleware validates JWT tokens and sets user context
func (h *AuthHandler) AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := h.authenticateRequest(c)
		if err != nil {
			api.WriteProblem(c, api.KnownProblem(problem.SessionExpired, err))
			c.Abort()
			return
		}

		h.setUserContext(c, user)
		c.Next()
	}
}

// OptionalAuthMiddleware validates JWT tokens if present but doesn't require them
func (h *AuthHandler) OptionalAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}

		user, err := h.authenticateRequest(c)
		if err != nil {
			c.Next()
			return
		}

		h.setUserContext(c, user)

		c.Next()
	}
}

func (h *AuthHandler) RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := requireAdminUser(c); !ok {
			c.Abort()
			return
		}
		c.Next()
	}
}

func (h *AuthHandler) authenticateRequest(c *gin.Context) (*auth.UserResponse, error) {
	authHeader := c.GetHeader("Authorization")
	if authHeader == "" {
		return nil, errors.New("authorization header is required")
	}

	tokenParts := strings.Split(authHeader, " ")
	if len(tokenParts) != 2 || tokenParts[0] != "Bearer" {
		return nil, errors.New("invalid authorization header format")
	}

	return h.authService.AuthenticateAccessToken(c.Request.Context(), tokenParts[1])
}

func (h *AuthHandler) setUserContext(c *gin.Context, user *auth.UserResponse) {
	c.Set("current_user", user)
	c.Set("user_id", user.UserID)
	c.Set("username", user.Username)
	c.Set("user_role", user.Role)
	c.Set("user_permissions", user.Permissions)
	c.Request = c.Request.WithContext(httpx.WithPrincipal(c.Request.Context(), user))
}
