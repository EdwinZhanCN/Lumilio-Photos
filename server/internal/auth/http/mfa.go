package http

import (
	nethttp "net/http"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// The second factors (legacy: server/internal/api/auth/mfa.go).
func registerMFA(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/security/verify",
		Summary:     "Verify recent account security",
		Description: "Create a one-time security proof for a TOTP, recovery-code, or passkey mutation.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Security proof created",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Invalid security verification"),
		},
	}, write(writes, verifySecurity))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/verify",
		Summary:     "Verify MFA challenge",
		Description: "Verify a pending MFA login challenge with a TOTP code or recovery code.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "MFA verification successful",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Invalid or expired MFA challenge"),
			documented(nethttp.StatusTooManyRequests, "Too many authentication attempts"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, verifyMFA))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/auth/mfa",
		Summary:     "Get MFA status",
		Description: "Get the authenticated user's MFA status, including TOTP enablement and remaining recovery codes.",
		Tags:        authTags,
		Access:      httpapi.Read,
		Success:     "MFA status retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, mfaStatus))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/totp/setup",
		Summary:     "Begin TOTP setup",
		Description: "Generate a new TOTP secret and setup token for the authenticated user.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "TOTP setup created successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, beginTOTP))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/totp/enable",
		Summary:     "Enable TOTP",
		Description: "Verify a TOTP setup code and enable TOTP MFA for the authenticated user.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "TOTP enabled successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid setup token or verification code"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, enableTOTP))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/totp/disable",
		Summary:     "Disable TOTP",
		Description: "Disable TOTP MFA and invalidate recovery codes for the authenticated user.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "TOTP disabled successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "MFA is not enabled"),
			documented(nethttp.StatusUnauthorized, "Unauthorized or incorrect password"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, disableTOTP))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/auth/mfa/recovery-codes/regenerate",
		Summary:     "Regenerate recovery codes",
		Description: "Generate a fresh set of recovery codes for the authenticated user.",
		Tags:        authTags,
		Access:      httpapi.Write,
		Success:     "Recovery codes regenerated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "MFA is not enabled"),
			documented(nethttp.StatusUnauthorized, "Unauthorized or incorrect password"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, regenerateRecovery))
}

// verifySecurity proves recent account security: password-only accounts
// prove the current password; MFA-enabled accounts also prove possession of
// TOTP or a recovery code.
func verifySecurity(writes Writes, c *httpapi.Call, in *VerifySecurityInput) (*VerifySecurityOutput, error) {
	if err := allowNetwork(writes, c, ops.ScopeSecurityVerify); err != nil {
		return nil, err
	}
	subject := subjectOf(c)
	if err := allowCredential(writes, ops.ScopeSecurityVerify, subject); err != nil {
		return nil, err
	}
	proof, err := writes.VerifySecurity(c.Deadline(wait.WriteForeground), c.Principal.User, ops.SecurityInput{
		CurrentPassword: in.Body.CurrentPassword, Code: in.Body.Code, Method: in.Body.Method, Purpose: in.Body.Purpose,
	})
	switch {
	case is(err, auth.ErrInvalidCurrentSecret, auth.ErrInvalidSecurityProof, auth.ErrInvalidMFACode):
		return nil, about(problem.AuthMFAInvalid, err)
	case err != nil:
		return nil, err
	}
	writes.Limiter().ResetCredential(ops.ScopeSecurityVerify, subject)
	return &VerifySecurityOutput{Body: SecurityVerificationResponseDTO{SecurityToken: proof.Token, ExpiresAt: proof.ExpiresAt.UTC()}}, nil
}

func verifyMFA(writes Writes, c *httpapi.Call, in *VerifyMFAInput) (*AuthOutput, error) {
	if err := allowNetwork(writes, c, ops.ScopeMFAVerify); err != nil {
		return nil, err
	}
	if err := allowCredential(writes, ops.ScopeMFAVerify, in.Body.MFAToken); err != nil {
		return nil, err
	}
	s, err := writes.VerifyLoginMFA(c.Deadline(wait.WriteForeground), in.Body.MFAToken, in.Body.Code, in.Body.Method)
	switch {
	case is(err, auth.ErrInvalidMFAToken, auth.ErrExpiredMFAToken, auth.ErrInvalidMFACode, auth.ErrUserNotFound, auth.ErrMFANotEnabled):
		return nil, about(problem.AuthMFAInvalid, err)
	case err != nil:
		return nil, err
	}
	writes.Limiter().ResetCredential(ops.ScopeMFAVerify, in.Body.MFAToken)
	return authResponse(writes, c, in.RefreshCookie, s)
}

func mfaStatus(reads Reads, c *httpapi.Call, _ *struct{}) (*MFAStatusOutput, error) {
	st, err := reads.MFAStatus(c.Deadline(wait.ReadSnapshot), c.Principal.User)
	if err != nil {
		return nil, err
	}
	return &MFAStatusOutput{Body: mfaStatusDTO(st)}, nil
}

func beginTOTP(writes Writes, c *httpapi.Call, in *BeginTOTPSetupInput) (*BeginTOTPSetupOutput, error) {
	r, err := writes.BeginTOTPSetup(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.SecurityToken)
	switch {
	case is(err, auth.ErrInvalidSecurityProof):
		return nil, about(problem.AboutUnauthorized, err)
	case err != nil:
		return nil, err
	}
	return &BeginTOTPSetupOutput{Body: TOTPSetupResponseDTO{
		SetupToken: r.SetupToken, Secret: r.Secret, Issuer: r.Issuer, AccountName: r.AccountName,
		OtpAuthURI: r.OTPAuthURI, ExpiresAt: r.ExpiresAt.UTC(),
	}}, nil
}

// recoveryCodes is the answer of a change that issues recovery codes, with
// the session it reissued (legacy: mfa.go:322-333).
func recoveryCodes(writes Writes, c *httpapi.Call, cookie RefreshCookie, r ops.RecoveryCodes) (*RecoveryCodesOutput, error) {
	session, setCookie, err := nested(writes, c, cookie, r.Session)
	if err != nil {
		return nil, err
	}
	return &RecoveryCodesOutput{SetCookie: setCookie, Body: RecoveryCodesResponseDTO{
		RecoveryCodes: append(httpapi.List[string](nil), r.Codes...), GeneratedAt: r.GeneratedAt.UTC(),
		Status: mfaStatusDTO(r.Status), Session: session,
	}}, nil
}

func enableTOTP(writes Writes, c *httpapi.Call, in *EnableTOTPInput) (*RecoveryCodesOutput, error) {
	r, err := writes.EnableTOTP(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.SetupToken, in.Body.Code)
	switch {
	case is(err, auth.ErrInvalidMFAToken, auth.ErrExpiredMFAToken, auth.ErrInvalidMFACode):
		return nil, about(problem.AboutBadRequest, err)
	case err != nil:
		return nil, err
	}
	return recoveryCodes(writes, c, in.RefreshCookie, r)
}

func disableTOTP(writes Writes, c *httpapi.Call, in *DisableTOTPInput) (*DisableTOTPOutput, error) {
	r, err := writes.DisableTOTP(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.SecurityToken)
	switch {
	case is(err, auth.ErrInvalidSecurityProof):
		return nil, about(problem.AboutUnauthorized, err)
	case is(err, auth.ErrMFANotEnabled):
		return nil, about(problem.AboutBadRequest, err)
	case err != nil:
		return nil, err
	}
	body := mfaStatusDTO(r.Status)
	session, setCookie, err := nested(writes, c, in.RefreshCookie, r.Session)
	if err != nil {
		return nil, err
	}
	body.Session = session
	return &DisableTOTPOutput{SetCookie: setCookie, Body: body}, nil
}

func regenerateRecovery(writes Writes, c *httpapi.Call, in *RegenerateRecoveryCodesInput) (*RecoveryCodesOutput, error) {
	r, err := writes.RegenerateRecoveryCodes(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.SecurityToken)
	switch {
	case is(err, auth.ErrInvalidSecurityProof):
		return nil, about(problem.AboutUnauthorized, err)
	case is(err, auth.ErrMFANotEnabled):
		return nil, about(problem.AboutBadRequest, err)
	case err != nil:
		return nil, err
	}
	return recoveryCodes(writes, c, in.RefreshCookie, r)
}
