package http

import (
	nethttp "net/http"

	"lumilio.dev/server/internal/httpapi/dto"
)

// The inputs and outputs of the operations, as the old server declared them
// (legacy: server/internal/api/auth/auth.go:29-35, session.go:20-32,
// signin.go, tokens.go, mfa.go, passkeys.go, users.go).

// RefreshCookie is the browser session a request carries: the HttpOnly
// refresh cookie. An operation that issues a session reads it to revoke the
// session it replaces.
type RefreshCookie struct {
	RefreshToken string `cookie:"lumilio_refresh" doc:"HttpOnly refresh credential of the current browser session"`
}

// CSRFHeader is the CSRF proof bound to the refresh cookie, which refresh and
// logout require.
type CSRFHeader struct {
	CSRFToken string `header:"X-CSRF-Token" doc:"CSRF proof bound to the refresh cookie"`
}

// AuthOutput is the response of an operation that may issue a browser
// session: the session's refresh cookie, and the tokens or the next
// challenge in the body.
type AuthOutput struct {
	SetCookie []nethttp.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the issued session"`
	Body      AuthResponseDTO
}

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
	SetCookie []nethttp.Cookie `header:"Set-Cookie" doc:"Expired refresh cookie"`
	Body      dto.SuccessResponse
}

// MeOutput is the signed-in user.
type MeOutput struct {
	Body UserDTO
}

// MediaTokenOutput is a short-lived media token.
type MediaTokenOutput struct {
	Body MediaTokenDTO
}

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
	SetCookie []nethttp.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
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
	SetCookie []nethttp.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
	Body      RecoveryCodesResponseDTO
}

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
	SetCookie []nethttp.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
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
	SetCookie []nethttp.Cookie `header:"Set-Cookie" doc:"HttpOnly refresh cookie of the reissued session"`
	Body      PasskeyMutationResponseDTO
}

// UpdateMyProfileInput is the signed-in user's profile change.
type UpdateMyProfileInput struct {
	Body UpdateOwnProfileRequestDTO
}

// UserOutput is one user.
type UserOutput struct {
	Body UserDTO
}

// ChangeMyPasswordInput is the signed-in user's password change.
type ChangeMyPasswordInput struct {
	Body ChangePasswordRequestDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body dto.SuccessResponse
}

// UpdateUserInput is an administrator's change to a user.
type UpdateUserInput struct {
	ID   int `path:"id" doc:"User ID"`
	Body AdminUpdateUserRequestDTO
}

// ResetUserAccessInput names the user whose access is reset.
type ResetUserAccessInput struct {
	ID int `path:"id" doc:"User ID"`
}

// ResetUserAccessOutput is the temporary password and the factors cleared.
type ResetUserAccessOutput struct {
	Body ResetAccessResponseDTO
}
