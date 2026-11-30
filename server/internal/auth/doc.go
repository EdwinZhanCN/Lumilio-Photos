// Package auth is the authentication and account capability: sign-in,
// sessions, MFA, passkeys, roles, and user management.
//
// [Service] (built by [New]) signs and verifies the short-lived access token
// ([JWTClaims]), rotates the refresh session it stores in the catalog, binds a
// CSRF proof to that session ([Service.CSRFTokenForRefresh]), and signs media
// URLs ([Service.GenerateMediaToken]). Every signing and encryption key is
// derived from the configured root secret under its own scope. A successful
// sign-in answers a [Response]: a session, a one-use MFA challenge, or a
// required password change. [Service.Login] and [Service.VerifyLoginMFA] are
// the password and TOTP steps; [Service.BeginPasskeyLogin] and
// [Service.VerifyPasskeyLogin] the passkey ones. [Service.StartRegistration]
// creates an account, and the first account becomes the administrator.
//
// MFA is optional, but a passkey exists only alongside TOTP
// ([ErrTOTPRequiredForPasskey]), so every passkey account keeps a password and
// TOTP fallback. Changing a factor ([Service.BeginTOTPSetup],
// [Service.DisableTOTP], [Service.RegenerateRecoveryCodes],
// [Service.VerifyPasskeyEnrollment], [Service.DeletePasskey]) first needs a
// purpose-bound proof from [Service.VerifySecurity]. A committed change bumps
// the user's auth version, which invalidates every prior session and pending
// challenge.
// Usernames, display names, and passwords follow one credential policy
// ([ErrInvalidUsernameFormat], [ErrInvalidDisplayName], [ErrWeakPassword]).
//
// [UserService] (built by [NewUserService]) reads and edits accounts: profiles,
// the administrator's user list and role changes ([UserRole],
// [PermissionsForRole]), password changes, access resets, and the operator's
// break-glass reset. It never disables the last active administrator
// ([ErrCannotDisableLastAdmin]).
package auth
