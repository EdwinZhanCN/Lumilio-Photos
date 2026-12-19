package http

import (
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
)

// The DTOs of the contract, field for field and tag for tag the old
// server's (legacy: server/internal/api/auth/types.go, mfa_types.go,
// passkey_types.go, users_types.go). A list the old server encoded is an
// httpapi.List (INV-73); the shared SuccessResponse is internal/httpapi/dto's.

// LoginRequestDTO represents the request structure for user login.
type LoginRequestDTO struct {
	Username string `json:"username" minLength:"1"`
	Password string `json:"password" minLength:"1"`
}

// LoginOptionsRequestDTO is the identifier-first probe before password/passkey UI.
type LoginOptionsRequestDTO struct {
	Username string `json:"username" minLength:"1"`
}

// LoginOptionsResponseDTO reports which login methods the client should
// offer. Unknown/inactive usernames intentionally match the password-only
// shape; TOTP is never included.
type LoginOptionsResponseDTO struct {
	Password bool `json:"password" example:"true"`
	Passkey  bool `json:"passkey" example:"false"`
}

// BrowserCapabilitiesDTO is what the request's browser origin can use.
type BrowserCapabilitiesDTO struct {
	CurrentOrigin            string `json:"current_origin" example:"http://192.168.1.20:6680"`
	PasskeyAvailable         bool   `json:"passkey_available" example:"false"`
	PasskeyUnavailableReason string `json:"passkey_unavailable_reason,omitempty" enum:"disabled,secure_origin_required,domain_required,invalid_request_origin"`
	InsecureTransport        bool   `json:"insecure_transport" example:"true"`
}

// CompleteRequiredPasswordChangeRequestDTO is the permanent password chosen
// after an administrator reset.
type CompleteRequiredPasswordChangeRequestDTO struct {
	PasswordChangeToken string `json:"password_change_token" minLength:"1"`
	NewPassword         string `json:"new_password" minLength:"1"`
}

// UserDTO represents user information.
type UserDTO struct {
	UserID        int                  `json:"user_id"`
	Username      string               `json:"username"`
	DisplayName   string               `json:"display_name"`
	AvatarAssetID *string              `json:"avatar_asset_id,omitempty"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	IsActive      bool                 `json:"is_active"`
	LastLogin     *time.Time           `json:"last_login,omitempty"`
	Role          string               `json:"role"`
	Permissions   httpapi.List[string] `json:"permissions"`
}

// AuthResponseDTO represents the response structure for authentication
// operations.
type AuthResponseDTO struct {
	User                   *UserDTO             `json:"user,omitempty"`
	AccessToken            string               `json:"token,omitempty"`
	CSRFToken              string               `json:"csrfToken,omitempty"`
	ExpiresAt              *time.Time           `json:"expiresAt,omitempty"`
	RequiresMFA            bool                 `json:"requires_mfa"`
	MFAToken               string               `json:"mfa_token,omitempty"`
	MFAMethods             httpapi.List[string] `json:"mfa_methods,omitempty"`
	BootstrapAdmin         bool                 `json:"bootstrap_admin,omitempty"`
	RequiresPasswordChange bool                 `json:"requires_password_change"`
	PasswordChangeToken    string               `json:"password_change_token,omitempty"`
}

// CSRFTokenDTO is the CSRF proof bound to the refresh cookie.
type CSRFTokenDTO struct {
	CSRFToken string `json:"csrfToken"`
}

// MediaTokenDTO is a short-lived media token.
type MediaTokenDTO struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// VerifyMFARequestDTO completes a pending MFA login.
type VerifyMFARequestDTO struct {
	MFAToken string `json:"mfa_token" minLength:"1"`
	Code     string `json:"code" minLength:"1"`
	Method   string `json:"method" enum:"totp,recovery_code"`
}

// MFAStatusDTO is an account's MFA status.
type MFAStatusDTO struct {
	TOTPEnabled              bool                 `json:"totp_enabled"`
	PasskeyCount             int                  `json:"passkey_count"`
	RecoveryCodesRemaining   int                  `json:"recovery_codes_remaining"`
	RecoveryCodesGeneratedAt *time.Time           `json:"recovery_codes_generated_at,omitempty"`
	AvailableMethods         httpapi.List[string] `json:"available_methods,omitempty"`
	Session                  *AuthResponseDTO     `json:"session,omitempty"`
}

// SecurityVerificationRequestDTO is the proof of recent account security.
type SecurityVerificationRequestDTO struct {
	CurrentPassword string `json:"current_password" minLength:"1"`
	Code            string `json:"code,omitempty"`
	Method          string `json:"method,omitempty" enum:"totp,recovery_code"`
	Purpose         string `json:"purpose" enum:"totp_setup,totp_disable,recovery_regenerate,passkey_mutation"`
}

// SecurityVerificationResponseDTO is the one-time security proof.
type SecurityVerificationResponseDTO struct {
	SecurityToken string    `json:"security_token"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// TOTPSetupResponseDTO is the TOTP secret to enroll.
type TOTPSetupResponseDTO struct {
	SetupToken  string    `json:"setup_token"`
	Secret      string    `json:"secret"`
	Issuer      string    `json:"issuer"`
	AccountName string    `json:"account_name"`
	OtpAuthURI  string    `json:"otpauth_uri"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// TOTPSetupRequestDTO is the security proof that admits a TOTP setup.
type TOTPSetupRequestDTO struct {
	SecurityToken string `json:"security_token" minLength:"1"`
}

// EnableTOTPRequestDTO is the first TOTP code of a setup.
type EnableTOTPRequestDTO struct {
	SetupToken string `json:"setup_token" minLength:"1"`
	Code       string `json:"code" minLength:"1"`
}

// DisableTOTPRequestDTO is the security proof that admits disabling TOTP.
type DisableTOTPRequestDTO struct {
	SecurityToken string `json:"security_token" minLength:"1"`
}

// RegenerateRecoveryCodesRequestDTO is the security proof that admits new
// recovery codes.
type RegenerateRecoveryCodesRequestDTO struct {
	SecurityToken string `json:"security_token" minLength:"1"`
}

// RecoveryCodesResponseDTO is a fresh set of recovery codes.
type RecoveryCodesResponseDTO struct {
	RecoveryCodes httpapi.List[string] `json:"recovery_codes"`
	GeneratedAt   time.Time            `json:"generated_at"`
	Status        MFAStatusDTO         `json:"status"`
	Session       *AuthResponseDTO     `json:"session,omitempty"`
}

// RegistrationStartRequestDTO is the account to create.
type RegistrationStartRequestDTO struct {
	Username string `json:"username" minLength:"3" maxLength:"50"`
	Password string `json:"password" minLength:"6"`
}

// PasskeyOptionsRequestDTO is the username of a passkey login.
type PasskeyOptionsRequestDTO struct {
	Username string `json:"username,omitempty"`
}

// PasskeyOptionsResponseDTO is a WebAuthn ceremony's options.
type PasskeyOptionsResponseDTO struct {
	Options        any    `json:"options"`
	ChallengeToken string `json:"challenge_token"`
}

// PasskeyVerifyRequestDTO is a passkey login assertion.
type PasskeyVerifyRequestDTO struct {
	ChallengeToken string `json:"challenge_token" minLength:"1"`
	Credential     any    `json:"credential"`
}

// PasskeyEnrollmentVerifyRequestDTO is a passkey enrollment response.
type PasskeyEnrollmentVerifyRequestDTO struct {
	ChallengeToken string `json:"challenge_token" minLength:"1"`
	Credential     any    `json:"credential"`
	SecurityToken  string `json:"security_token" minLength:"1"`
}

// PasskeyDeleteRequestDTO is the security proof that admits deleting a
// passkey.
type PasskeyDeleteRequestDTO struct {
	SecurityToken string `json:"security_token" minLength:"1"`
}

// PasskeyEnrollmentResponseDTO is the enrolled passkey.
type PasskeyEnrollmentResponseDTO struct {
	Credential PasskeyCredentialSummaryDTO `json:"credential"`
	Session    *AuthResponseDTO            `json:"session,omitempty"`
}

// PasskeyMutationResponseDTO is the MFA status after a passkey change.
type PasskeyMutationResponseDTO struct {
	Status  MFAStatusDTO     `json:"status"`
	Session *AuthResponseDTO `json:"session,omitempty"`
}

// PasskeyCredentialSummaryDTO is one enrolled passkey.
type PasskeyCredentialSummaryDTO struct {
	PasskeyID  int                  `json:"passkey_id"`
	Label      string               `json:"label"`
	Transports httpapi.List[string] `json:"transports,omitempty"`
	CreatedAt  time.Time            `json:"created_at"`
	LastUsedAt *time.Time           `json:"last_used_at,omitempty"`
}

// PasskeyListResponseDTO is the signed-in user's passkeys.
type PasskeyListResponseDTO struct {
	Credentials httpapi.List[PasskeyCredentialSummaryDTO] `json:"credentials"`
	Total       int                                       `json:"total"`
}

// UpdateOwnProfileRequestDTO is the signed-in user's profile change.
type UpdateOwnProfileRequestDTO struct {
	DisplayName   *string `json:"display_name,omitempty" example:"Alex Chen"`
	AvatarAssetID *string `json:"avatar_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// AdminUpdateUserRequestDTO is an administrator's change to a user.
type AdminUpdateUserRequestDTO struct {
	Username      *string `json:"username,omitempty" example:"alex"`
	DisplayName   *string `json:"display_name,omitempty" example:"Alex Chen"`
	AvatarAssetID *string `json:"avatar_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Role          *string `json:"role,omitempty" enum:"admin,user" example:"admin"`
	IsActive      *bool   `json:"is_active,omitempty" example:"true"`
}

// ChangePasswordRequestDTO is the signed-in user's password change.
type ChangePasswordRequestDTO struct {
	CurrentPassword string `json:"current_password" minLength:"1"`
	NewPassword     string `json:"new_password" minLength:"6"`
}

// ResetAccessResponseDTO is the temporary password and the factors cleared.
type ResetAccessResponseDTO struct {
	TemporaryPassword string `json:"temporary_password"`
	ClearedPasskeys   bool   `json:"cleared_passkeys"`
	ClearedTOTP       bool   `json:"cleared_totp"`
}

func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func userDTO(v compose.View) UserDTO {
	u := v.User
	d := UserDTO{
		UserID: int(u.ID), Username: u.Username, DisplayName: u.ShownName(),
		CreatedAt: u.CreatedAt.UTC(), UpdatedAt: u.UpdatedAt.UTC(), IsActive: u.IsActive,
		LastLogin: optTime(u.LastLogin), Role: string(auth.NormalizeRole(string(u.Role))),
		Permissions: auth.PermissionsForRole(auth.NormalizeRole(string(u.Role))),
	}
	if v.Avatar != "" {
		a := v.Avatar
		d.AvatarAssetID = &a
	}
	return d
}

func mfaStatusDTO(s auth.MFAStatus) MFAStatusDTO {
	return MFAStatusDTO{
		TOTPEnabled: s.TOTPEnabled, PasskeyCount: s.PasskeyCount, RecoveryCodesRemaining: s.RecoveryCodesRemaining,
		RecoveryCodesGeneratedAt: optTime(s.RecoveryCodesGeneratedAt),
		AvailableMethods:         append(httpapi.List[string](nil), s.AvailableMethods...),
	}
}

// sessionDTO is the body of an answer that may issue a session. The CSRF proof
// of an issued session is added by the install of its cookie.
func sessionDTO(s *ops.Session) *AuthResponseDTO {
	if s == nil {
		return nil
	}
	d := &AuthResponseDTO{
		AccessToken: s.AccessToken, RequiresMFA: s.RequiresMFA, MFAToken: s.MFAToken,
		MFAMethods:     append(httpapi.List[string](nil), s.MFAMethods...),
		BootstrapAdmin: s.BootstrapAdmin, RequiresPasswordChange: s.RequiresPasswordChange,
		PasswordChangeToken: s.PasswordChangeToken,
	}
	if s.User != nil {
		u := userDTO(*s.User)
		d.User = &u
	}
	if !s.ExpiresAt.IsZero() {
		e := s.ExpiresAt
		d.ExpiresAt = &e
	}
	return d
}

func passkeySummaryDTO(p ops.PasskeySummary) PasskeyCredentialSummaryDTO {
	return PasskeyCredentialSummaryDTO{
		PasskeyID: int(p.ID), Label: p.Label, Transports: append(httpapi.List[string](nil), p.Transports...),
		CreatedAt: p.CreatedAt.UTC(), LastUsedAt: optTime(p.LastUsedAt),
	}
}
