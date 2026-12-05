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

// StartRegistrationInput is the account to create.
type StartRegistrationInput struct {
	RefreshCookie
	Body RegistrationStartRequestDTO
}

// LoginOptionsInput is the username to probe.
type LoginOptionsInput struct {
	Body LoginOptionsRequestDTO
}

// LoginOptionsOutput is the login methods to offer.
type LoginOptionsOutput struct {
	Body LoginOptionsResponseDTO
}

// BrowserCapabilitiesOutput is what this browser origin can use.
type BrowserCapabilitiesOutput struct {
	Body BrowserCapabilitiesDTO
}

// LoginInput is a password sign-in.
type LoginInput struct {
	RefreshCookie
	Body LoginRequestDTO
}

// CompleteRequiredPasswordChangeInput is the permanent password chosen after
// an administrator reset.
type CompleteRequiredPasswordChangeInput struct {
	RefreshCookie
	Body CompleteRequiredPasswordChangeRequestDTO
}

func registerSignIn(api huma.API, deps Deps, s sessions) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/register/start",
		Summary:     "Register a new account",
		Description: "Create a new account from a username and password and issue session tokens. MFA (TOTP/passkey) is optional and added afterwards.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "Account created successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusConflict, Description: "User already exists"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *StartRegistrationInput) (*AuthOutput, error) {
		response, err := deps.Service.StartRegistration(ctx, auth.RegistrationStartRequest{
			Username: input.Body.Username,
			Password: input.Body.Password,
		})
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidUsernameFormat), errors.Is(err, auth.ErrWeakPassword):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			case errors.Is(err, auth.ErrUserAlreadyExists):
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			}
			return nil, err
		}
		return s.authResponse(ctx, input.RefreshCookie, response)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login/options",
		Summary:     "Probe login options",
		Description: "Identifier-first capability probe. Always returns password:true for valid usernames; passkey:true only when the active account has at least one passkey. Does not reveal TOTP enrollment. Unknown and inactive usernames match the password-only shape.",
		Tags:        []string{"auth"},
		Success:     "Login options for the username",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusTooManyRequests, Description: "Too many authentication attempts"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *LoginOptionsInput) (*LoginOptionsOutput, error) {
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopeLoginOptions); err != nil {
			return nil, err
		}
		options, err := deps.Service.GetLoginOptions(ctx, input.Body.Username)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidUsernameFormat) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		response := ToLoginOptionsResponseDTO(options)
		if deps.OriginPolicy == nil {
			response.Passkey = false
		} else if resolved, ok := httpx.RequestOrigin(ctx); !ok {
			response.Passkey = false
		} else {
			available, _ := deps.OriginPolicy.PasskeyAvailability(resolved)
			response.Passkey = response.Passkey && available
		}
		return &LoginOptionsOutput{Body: response}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/browser-capabilities",
		Summary:     "Get browser authentication capabilities",
		Description: "Report whether this request origin can use passkeys for the configured canonical origin.",
		Tags:        []string{"auth"},
		Success:     "Browser capabilities",
	}, func(ctx context.Context, _ *struct{}) (*BrowserCapabilitiesOutput, error) {
		resolved, ok := httpx.RequestOrigin(ctx)
		if !ok || deps.OriginPolicy == nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("request origin policy was not resolved")))
		}
		available, reason := deps.OriginPolicy.PasskeyAvailability(resolved)
		return &BrowserCapabilitiesOutput{Body: BrowserCapabilitiesDTO{
			CurrentOrigin:            resolved.BrowserOrigin,
			PasskeyAvailable:         available,
			PasskeyUnavailableReason: string(reason),
			InsecureTransport:        !resolved.IsSecureContext,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Login user",
		Description: "Authenticate user with username and password. Returns an MFA challenge instead of session tokens when TOTP is enabled.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "Login successful",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Invalid credentials"},
			{Status: http.StatusTooManyRequests, Description: "Too many authentication attempts"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *LoginInput) (*AuthOutput, error) {
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopeLogin); err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowUsername(ctx, authRateScopeLogin, input.Body.Username); err != nil {
			return nil, err
		}
		response, err := deps.Service.Login(ctx, auth.LoginRequest{
			Username: input.Body.Username,
			Password: input.Body.Password,
		})
		if err != nil {
			if errors.Is(err, auth.ErrUserNotFound) || errors.Is(err, auth.ErrInvalidPassword) {
				return nil, httpx.Fail(ctx, problem.New(problem.InvalidCredentials, err))
			}
			return nil, err
		}
		deps.RateLimiter.resetUsername(authRateScopeLogin, input.Body.Username)
		return s.authResponse(ctx, input.RefreshCookie, response)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/password-change/complete",
		Summary:     "Complete required password change",
		Description: "Replace a temporary reset password using the short-lived token returned by login.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "Password changed and session issued",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid password"},
			{Status: http.StatusUnauthorized, Description: "Invalid or expired password change token"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *CompleteRequiredPasswordChangeInput) (*AuthOutput, error) {
		response, err := deps.Service.CompleteRequiredPasswordChange(ctx, input.Body.PasswordChangeToken, input.Body.NewPassword)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrWeakPassword):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			case errors.Is(err, auth.ErrInvalidPasswordChangeToken):
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			}
			return nil, err
		}
		return s.authResponse(ctx, input.RefreshCookie, response)
	})
}
