package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/danielgtaylor/huma/v2"
)

// VerifySecurityInput is the proof of recent account security.
type VerifySecurityInput struct {
	Body SecurityVerificationRequestDTO
}

// VerifySecurityOutput is the one-time security proof.
type VerifySecurityOutput struct {
	Body SecurityVerificationResponseDTO
}

// VerifyMFAInput completes a pending MFA login.
type VerifyMFAInput struct {
	RefreshCookie
	Body VerifyMFARequestDTO
}

// MFAStatusOutput is an account's MFA status.
type MFAStatusOutput struct {
	Body MFAStatusDTO
}

// DisableTOTPOutput is the MFA status after TOTP is disabled, with the
// browser session the change reissued.
type DisableTOTPOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
	Body      MFAStatusDTO
}

// BeginTOTPSetupInput is the security proof that admits a TOTP setup.
type BeginTOTPSetupInput struct {
	Body TOTPSetupRequestDTO
}

// BeginTOTPSetupOutput is the TOTP secret to enroll.
type BeginTOTPSetupOutput struct {
	Body TOTPSetupResponseDTO
}

// EnableTOTPInput is the first TOTP code of a setup.
type EnableTOTPInput struct {
	RefreshCookie
	Body EnableTOTPRequestDTO
}

// DisableTOTPInput is the security proof that admits disabling TOTP.
type DisableTOTPInput struct {
	RefreshCookie
	Body DisableTOTPRequestDTO
}

// RegenerateRecoveryCodesInput is the security proof that admits new
// recovery codes.
type RegenerateRecoveryCodesInput struct {
	RefreshCookie
	Body RegenerateRecoveryCodesRequestDTO
}

// RecoveryCodesOutput is a fresh set of recovery codes, with the browser
// session the mutation reissued.
type RecoveryCodesOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
	Body      RecoveryCodesResponseDTO
}

func registerMFA(api huma.API, deps Deps, s sessions) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/security/verify",
		Summary:     "Verify recent account security",
		Description: "Create a one-time security proof for a TOTP, recovery-code, or passkey mutation.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth, httpx.TrustedOrigin},
		Success:     "Security proof created",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Invalid security verification"},
		},
	}, func(ctx context.Context, input *VerifySecurityInput) (*VerifySecurityOutput, error) {
		// Password-only accounts prove the current password; MFA-enabled
		// accounts also prove possession of TOTP or a recovery code.
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopeSecurityVerify); err != nil {
			return nil, err
		}
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		subject := strconv.FormatInt(int64(user.UserID), 10)
		if err := deps.RateLimiter.allowCredential(ctx, authRateScopeSecurityVerify, subject); err != nil {
			return nil, err
		}
		response, err := deps.Service.VerifySecurity(ctx, user.UserID, auth.SecurityVerificationInput{
			CurrentPassword: input.Body.CurrentPassword,
			Code:            input.Body.Code,
			Method:          input.Body.Method,
			Purpose:         input.Body.Purpose,
		})
		if err != nil {
			if errors.Is(err, auth.ErrInvalidCurrentSecret) ||
				errors.Is(err, auth.ErrInvalidSecurityProof) ||
				errors.Is(err, auth.ErrInvalidMFACode) {
				return nil, httpx.Fail(ctx, problem.New(problem.MFAInvalid, err))
			}
			return nil, err
		}
		deps.RateLimiter.resetCredential(authRateScopeSecurityVerify, subject)
		return &VerifySecurityOutput{Body: ToSecurityVerificationResponseDTO(response)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/verify",
		Summary:     "Verify MFA challenge",
		Description: "Verify a pending MFA login challenge with a TOTP code or recovery code.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.TrustedOrigin},
		Success:     "MFA verification successful",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Invalid or expired MFA challenge"},
			{Status: http.StatusTooManyRequests, Description: "Too many authentication attempts"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *VerifyMFAInput) (*AuthOutput, error) {
		if err := deps.RateLimiter.allowNetwork(ctx, authRateScopeMFAVerify); err != nil {
			return nil, err
		}
		if err := deps.RateLimiter.allowCredential(ctx, authRateScopeMFAVerify, input.Body.MFAToken); err != nil {
			return nil, err
		}
		response, err := deps.Service.VerifyLoginMFA(ctx, auth.VerifyMFARequest{
			MFAToken: input.Body.MFAToken,
			Code:     input.Body.Code,
			Method:   input.Body.Method,
		})
		if err != nil {
			if errors.Is(err, auth.ErrInvalidMFAToken) ||
				errors.Is(err, auth.ErrExpiredMFAToken) ||
				errors.Is(err, auth.ErrInvalidMFACode) ||
				errors.Is(err, auth.ErrUserNotFound) ||
				errors.Is(err, auth.ErrMFANotEnabled) {
				return nil, httpx.Fail(ctx, problem.New(problem.MFAInvalid, err))
			}
			return nil, err
		}
		deps.RateLimiter.resetCredential(authRateScopeMFAVerify, input.Body.MFAToken)
		return s.authResponse(ctx, input.RefreshCookie, response)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/mfa",
		Summary:     "Get MFA status",
		Description: "Get the authenticated user's MFA status, including TOTP enablement and remaining recovery codes.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "MFA status retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*MFAStatusOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		status, err := deps.Service.GetMFAStatus(ctx, user.UserID)
		if err != nil {
			return nil, err
		}
		return &MFAStatusOutput{Body: ToMFAStatusDTO(status)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/totp/setup",
		Summary:     "Begin TOTP setup",
		Description: "Generate a new TOTP secret and setup token for the authenticated user.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "TOTP setup created successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *BeginTOTPSetupInput) (*BeginTOTPSetupOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.BeginTOTPSetup(ctx, user.UserID, input.Body.SecurityToken)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidSecurityProof) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			}
			return nil, err
		}
		return &BeginTOTPSetupOutput{Body: ToTOTPSetupResponseDTO(response)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/totp/enable",
		Summary:     "Enable TOTP",
		Description: "Verify a TOTP setup code and enable TOTP MFA for the authenticated user.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "TOTP enabled successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid setup token or verification code"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *EnableTOTPInput) (*RecoveryCodesOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.EnableTOTP(ctx, user.UserID, auth.EnableTOTPInput{
			SetupToken: input.Body.SetupToken,
			Code:       input.Body.Code,
		})
		if err != nil {
			if errors.Is(err, auth.ErrInvalidMFAToken) ||
				errors.Is(err, auth.ErrExpiredMFAToken) ||
				errors.Is(err, auth.ErrInvalidMFACode) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		return recoveryCodes(ctx, s, input.RefreshCookie, response)
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/totp/disable",
		Summary:     "Disable TOTP",
		Description: "Disable TOTP MFA and invalidate recovery codes for the authenticated user.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "TOTP disabled successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "MFA is not enabled"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized or incorrect password"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *DisableTOTPInput) (*DisableTOTPOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.DisableTOTP(ctx, user.UserID, input.Body.SecurityToken)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidSecurityProof):
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			case errors.Is(err, auth.ErrMFANotEnabled):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		body := ToMFAStatusResponseDTO(response)
		setCookie, csrfToken, err := s.session(ctx, input.RefreshCookie, response.Session)
		if err != nil {
			return nil, err
		}
		if body.Session != nil {
			body.Session.CSRFToken = csrfToken
		}
		return &DisableTOTPOutput{SetCookie: setCookie, Body: body}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/mfa/recovery-codes/regenerate",
		Summary:     "Regenerate recovery codes",
		Description: "Generate a fresh set of recovery codes for the authenticated user.",
		Tags:        []string{"auth"},
		Guards:      []httpx.Guard{httpx.Auth},
		Success:     "Recovery codes regenerated successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "MFA is not enabled"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized or incorrect password"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *RegenerateRecoveryCodesInput) (*RecoveryCodesOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		response, err := deps.Service.RegenerateRecoveryCodes(ctx, user.UserID, input.Body.SecurityToken)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidSecurityProof):
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			case errors.Is(err, auth.ErrMFANotEnabled):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		return recoveryCodes(ctx, s, input.RefreshCookie, response)
	})
}

func recoveryCodes(ctx context.Context, s sessions, current RefreshCookie, response auth.RecoveryCodesResponse) (*RecoveryCodesOutput, error) {
	body := ToRecoveryCodesResponseDTO(response)
	setCookie, csrfToken, err := s.session(ctx, current, response.Session)
	if err != nil {
		return nil, err
	}
	if body.Session != nil {
		body.Session.CSRFToken = csrfToken
	}
	return &RecoveryCodesOutput{SetCookie: setCookie, Body: body}, nil
}
