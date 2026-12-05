package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/danielgtaylor/huma/v2"
)

// BeginPasskeyLoginInput is the username of a passkey login.
type BeginPasskeyLoginInput struct {
	Body PasskeyOptionsRequestDTO
}

// PasskeyOptionsOutput is a WebAuthn ceremony's options.
type PasskeyOptionsOutput struct {
	Body PasskeyOptionsResponseDTO
}

// VerifyPasskeyLoginInput is a passkey login assertion.
type VerifyPasskeyLoginInput struct {
	RefreshCookie
	Body PasskeyVerifyRequestDTO
}

// PasskeyListOutput is the signed-in user's passkeys.
type PasskeyListOutput struct {
	Body PasskeyListResponseDTO
}

// VerifyPasskeyEnrollmentInput is a passkey enrollment response.
type VerifyPasskeyEnrollmentInput struct {
	RefreshCookie
	Body PasskeyEnrollmentVerifyRequestDTO
}

// PasskeyEnrollmentOutput is the enrolled passkey, with the browser session
// the enrollment reissued.
type PasskeyEnrollmentOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
	Body      PasskeyEnrollmentResponseDTO
}

// DeletePasskeyInput names the passkey to delete.
type DeletePasskeyInput struct {
	ID int `path:"id" doc:"Passkey ID"`
	RefreshCookie
	Body PasskeyDeleteRequestDTO
}

// PasskeyMutationOutput is the MFA status after a passkey change, with the
// browser session the change reissued.
type PasskeyMutationOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
	Body      PasskeyMutationResponseDTO
}

func registerPasskeys(api huma.API, deps Deps, s sessions) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/passkeys/login/options",
		Summary:     "Begin passkey login",
		Description: "Create WebAuthn login options for a username-first passkey login flow.",
		Tags:        []string{"auth"},
		Success:     "Passkey login options created successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Invalid credentials"},
			{Status: http.StatusTooManyRequests, Description: "Too many authentication attempts"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *BeginPasskeyLoginInput) (*PasskeyOptionsOutput, error) {
		origin, err := passkeyOrigin(ctx)
		if err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopePasskeyOptions); err != nil {
			return nil, err
		}
		if strings.TrimSpace(input.Body.Username) == "" {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("username is required")))
		}
		if err := deps.RateLimiter.allowUsername(ctx, authRateScopePasskeyOptions, input.Body.Username); err != nil {
			return nil, err
		}
		response, err := deps.Service.BeginPasskeyLogin(ctx, input.Body.Username, origin)
		if err != nil {
			if errors.Is(err, auth.ErrPasskeyNotConfigured) || errors.Is(err, auth.ErrUserNotFound) {
				return nil, httpx.Fail(ctx, problem.New(problem.InvalidCredentials, err))
			}
			return nil, err
		}
		deps.RateLimiter.resetUsername(authRateScopePasskeyOptions, input.Body.Username)
		return &PasskeyOptionsOutput{Body: ToPasskeyOptionsResponseDTO(response)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/passkeys/login/verify",
		Summary:     "Verify passkey login",
		Description: "Verify a passkey login assertion and issue session tokens.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "Passkey login verified successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Invalid credentials"},
			{Status: http.StatusTooManyRequests, Description: "Too many authentication attempts"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *VerifyPasskeyLoginInput) (*AuthOutput, error) {
		origin, err := passkeyOrigin(ctx)
		if err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopePasskeyVerify); err != nil {
			return nil, err
		}
		credential, err := credentialJSON(ctx, input.Body.Credential)
		if err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowCredential(ctx, authRateScopePasskeyVerify, input.Body.ChallengeToken); err != nil {
			return nil, err
		}
		response, err := deps.Service.VerifyPasskeyLogin(ctx, input.Body.ChallengeToken, credential, origin)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidPasskeyChallenge) ||
				errors.Is(err, auth.ErrExpiredPasskeyChallenge) ||
				errors.Is(err, auth.ErrPasskeyNotConfigured) ||
				errors.Is(err, auth.ErrUserNotFound) {
				return nil, httpx.Fail(ctx, problem.New(problem.InvalidCredentials, err))
			}
			return nil, err
		}
		deps.RateLimiter.resetCredential(authRateScopePasskeyVerify, input.Body.ChallengeToken)
		return s.authResponse(ctx, input.RefreshCookie, response)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/mfa/passkeys",
		Summary:     "List passkeys",
		Description: "List the authenticated user's enrolled passkeys.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "Passkeys retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*PasskeyListOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.ListPasskeys(ctx, user.UserID)
		if err != nil {
			return nil, err
		}
		return &PasskeyListOutput{Body: ToPasskeyListResponseDTO(response)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/passkeys/options",
		Summary:     "Begin passkey enrollment",
		Description: "Create WebAuthn registration options to add a new passkey to the authenticated account.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "Passkey enrollment options created successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "TOTP is not enabled, or passkeys are unavailable for this browser origin"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*PasskeyOptionsOutput, error) {
		origin, err := passkeyOrigin(ctx)
		if err != nil {
			return nil, err
		}
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.BeginPasskeyEnrollment(ctx, user.UserID, origin)
		if err != nil {
			if errors.Is(err, auth.ErrTOTPRequiredForPasskey) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		return &PasskeyOptionsOutput{Body: ToPasskeyOptionsResponseDTO(response)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/passkeys/verify",
		Summary:     "Verify passkey enrollment",
		Description: "Verify a passkey enrollment response and attach the new passkey to the authenticated account.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "Passkey enrolled successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid or expired challenge"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *VerifyPasskeyEnrollmentInput) (*PasskeyEnrollmentOutput, error) {
		origin, err := passkeyOrigin(ctx)
		if err != nil {
			return nil, err
		}
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		credential, err := credentialJSON(ctx, input.Body.Credential)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.VerifyPasskeyEnrollment(ctx, user.UserID, input.Body.ChallengeToken, credential, input.Body.SecurityToken, origin)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidPasskeyChallenge),
				errors.Is(err, auth.ErrExpiredPasskeyChallenge),
				errors.Is(err, auth.ErrTOTPRequiredForPasskey):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			case errors.Is(err, auth.ErrInvalidSecurityProof):
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			}
			return nil, err
		}
		body := ToPasskeyEnrollmentResponseDTO(response)
		setCookie, csrfToken, err := s.session(ctx, input.RefreshCookie, response.Session)
		if err != nil {
			return nil, err
		}
		if body.Session != nil {
			body.Session.CSRFToken = csrfToken
		}
		return &PasskeyEnrollmentOutput{SetCookie: setCookie, Body: body}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/auth/mfa/passkeys/{id}",
		Summary:     "Delete passkey",
		Description: "Delete one enrolled passkey for the authenticated user.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "Passkey deleted successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusNotFound, Description: "Passkey not found"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *DeletePasskeyInput) (*PasskeyMutationOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.DeletePasskey(ctx, user.UserID, input.ID, input.Body.SecurityToken)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrPasskeyCredentialNotFound):
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			case errors.Is(err, auth.ErrInvalidSecurityProof):
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			}
			return nil, err
		}
		body := ToPasskeyMutationResponseDTO(response)
		setCookie, csrfToken, err := s.session(ctx, input.RefreshCookie, response.Session)
		if err != nil {
			return nil, err
		}
		if body.Session != nil {
			body.Session.CSRFToken = csrfToken
		}
		return &PasskeyMutationOutput{SetCookie: setCookie, Body: body}, nil
	})
}

// passkeyOrigin returns the browser origin of a passkey ceremony, or the
// auth/passkey-unavailable Problem when the origin cannot use passkeys.
func passkeyOrigin(ctx context.Context) (string, error) {
	resolved, ok := httpx.RequestOrigin(ctx)
	if !ok || !resolved.IsSecureForPasskey {
		return "", httpx.Fail(ctx, problem.New(problem.PasskeyUnavailable, errors.New("passkey is unavailable for this browser origin")))
	}
	return resolved.BrowserOrigin, nil
}

// credentialJSON is the WebAuthn credential the browser returned, which the
// request must carry.
func credentialJSON(ctx context.Context, credential any) ([]byte, error) {
	if credential == nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("credential is required")))
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return encoded, nil
}
