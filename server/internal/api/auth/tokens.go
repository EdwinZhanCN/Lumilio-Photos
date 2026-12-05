package auth

import (
	"context"
	"errors"
	"net/http"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/danielgtaylor/huma/v2"
)

// CSRFTokenInput is the browser session whose CSRF proof is restored.
type CSRFTokenInput struct {
	RefreshCookie
}

// CSRFTokenOutput is the restored CSRF proof.
type CSRFTokenOutput struct {
	Body CSRFTokenDTO
}

// RefreshInput is the browser session to rotate.
type RefreshInput struct {
	RefreshCookie
	CSRFHeader
}

// LogoutInput is the browser session to end.
type LogoutInput struct {
	RefreshCookie
	CSRFHeader
}

// LogoutOutput clears the refresh cookie.
type LogoutOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"Expired refresh cookie"`
	Body      httpx.SuccessResponse
}

// MeOutput is the signed-in user.
type MeOutput struct {
	Body UserDTO
}

// MediaTokenOutput is a short-lived media token.
type MediaTokenOutput struct {
	Body MediaTokenDTO
}

func registerSession(api huma.API, deps Deps, s sessions) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/csrf",
		Summary:     "Get refresh-session CSRF token",
		Description: "Return a CSRF token bound to the current HttpOnly refresh cookie",
		Tags:        []string{"auth"},
		Success:     "CSRF token issued",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "No refresh-cookie session"},
		},
	}, func(ctx context.Context, input *CSRFTokenInput) (*CSRFTokenOutput, error) {
		// The refresh record is neither rotated nor read: refresh stays the
		// authoritative validation point.
		refreshToken, err := requireRefreshCookie(ctx, input.RefreshCookie)
		if err != nil {
			return nil, err
		}
		return &CSRFTokenOutput{Body: CSRFTokenDTO{CSRFToken: deps.Service.CSRFTokenForRefresh(refreshToken)}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/refresh",
		Summary:     "Refresh access token",
		Description: "Rotate the HttpOnly refresh cookie and issue a new access token. Requires X-CSRF-Token bound to the current cookie session.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "Token refreshed successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Invalid or expired refresh token"},
			{Status: http.StatusForbidden, Description: "Invalid CSRF token"},
			{Status: http.StatusTooManyRequests, Description: "Too many authentication attempts"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *RefreshInput) (*AuthOutput, error) {
		refreshToken, err := requireRefreshCookie(ctx, input.RefreshCookie)
		if err != nil {
			return nil, err
		}
		if err := s.requireCSRFToken(ctx, input.CSRFHeader, refreshToken); err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopeRefresh); err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowCredential(ctx, authRateScopeRefresh, refreshToken); err != nil {
			return nil, err
		}
		response, err := deps.Service.RefreshToken(ctx, refreshToken)
		if err != nil {
			if errors.Is(err, auth.ErrTokenNotFound) ||
				errors.Is(err, auth.ErrInvalidToken) ||
				errors.Is(err, auth.ErrExpiredToken) ||
				errors.Is(err, auth.ErrPasswordChangeRequired) {
				cleared := clearCookie(ctx)
				return nil, httpx.FailWith(ctx, problem.New(problem.SessionExpired, err), http.Header{"Set-Cookie": {cleared.String()}})
			}
			return nil, err
		}
		deps.RateLimiter.resetCredential(authRateScopeRefresh, refreshToken)
		return s.authResponse(ctx, input.RefreshCookie, response)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/logout",
		Summary:     "Logout user",
		Description: "Revoke and clear the current HttpOnly refresh-cookie session",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "Logout successful",
		Problems: []httpx.Problem{
			{Status: http.StatusForbidden, Description: "Invalid CSRF token"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *LogoutInput) (*LogoutOutput, error) {
		loggedOut := &LogoutOutput{
			SetCookie: []http.Cookie{clearCookie(ctx)},
			Body:      httpx.SuccessResponse{Message: "Logout successful"},
		}
		refreshToken, err := requireRefreshCookie(ctx, input.RefreshCookie)
		if err != nil {
			// Without a session there is nothing to revoke: clear the cookie.
			return loggedOut, nil
		}
		if err := s.requireCSRFToken(ctx, input.CSRFHeader, refreshToken); err != nil {
			return nil, err
		}
		if err := deps.Service.RevokeRefreshToken(ctx, refreshToken); err != nil && !errors.Is(err, auth.ErrTokenNotFound) {
			return nil, err
		}
		return loggedOut, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/me",
		Summary:     "Get current user",
		Description: "Get information about the currently authenticated user",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "User information retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		return &MeOutput{Body: ToUserDTO(*user)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/media-token",
		Summary:     "Get media access token",
		Description: "Generate a short-lived media token for image/video/audio URL authorization in browser media elements.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "Media token issued successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*MediaTokenOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		token, expiresAt, err := deps.Service.GenerateMediaToken(ctx, user.UserID)
		if err != nil {
			return nil, err
		}
		return &MediaTokenOutput{Body: MediaTokenDTO{Token: token, ExpiresAt: expiresAt}}, nil
	})
}
