-- name: SelectUserByID :one
SELECT user_id, username, password, created_at, updated_at, is_active, last_login, display_name, role, webauthn_user_handle, auth_version, password_change_required FROM users WHERE user_id = ?1;

-- name: SelectUserByUsername :one
-- The name is already auth.LookupUsername'd.
SELECT user_id, username, password, created_at, updated_at, is_active, last_login, display_name, role, webauthn_user_handle, auth_version, password_change_required FROM users WHERE username = ?1;

-- name: SelectOldestActiveAdmin :one
-- The break-glass target when no name is given.
SELECT user_id, username, password, created_at, updated_at, is_active, last_login, display_name, role, webauthn_user_handle, auth_version, password_change_required FROM users WHERE role = 'admin' AND is_active = 1 ORDER BY created_at ASC, user_id ASC LIMIT 1;

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: ListUsers :many
-- A page ordered created_at DESC, user_id DESC.
-- param limit: int64
-- param offset: int64
SELECT user_id, username, password, created_at, updated_at, is_active, last_login, display_name, role, webauthn_user_handle, auth_version, password_change_required FROM users ORDER BY created_at DESC, user_id DESC LIMIT ?1 OFFSET ?2;

-- name: CountActiveAdmins :one
SELECT COUNT(*) FROM users WHERE role = 'admin' AND is_active = 1;

-- name: InsertUser :execlastid
-- (none) x Register: is_active and password_change_required are the cell's state (amendment 507).
INSERT INTO users (username, password, display_name, role, webauthn_user_handle, created_at, updated_at, is_active, password_change_required) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?6, ?7, ?8);

-- name: RecordLogin :exec
-- Login (and a second factor accepted): last_login only.
UPDATE users SET last_login = ?2, updated_at = ?2 WHERE user_id = ?1;

-- name: UpdateDisplayName :execresult
UPDATE users SET display_name = ?2, updated_at = ?3 WHERE user_id = ?1;

-- name: AdminUpdateUser :exec
UPDATE users SET username = ?2, display_name = ?3, role = ?4, is_active = ?5, updated_at = ?6 WHERE user_id = ?1;

-- name: ReplacePassword :exec
-- OwnPasswordChange and CompletePasswordChange: the flag is cleared.
UPDATE users SET password = ?2, password_change_required = 0, auth_version = auth_version + 1, updated_at = ?3 WHERE user_id = ?1;

-- name: ResetPassword :exec
-- ResetAccess and BreakGlassReset: the flag is set.
UPDATE users SET password = ?2, password_change_required = 1, auth_version = auth_version + 1, updated_at = ?3 WHERE user_id = ?1;

-- name: BumpAuthVersion :execresult
UPDATE users SET auth_version = auth_version + 1, updated_at = ?2 WHERE user_id = ?1;

-- name: CountTOTPCredentials :one
SELECT COUNT(*) FROM user_mfa_totp_credentials WHERE user_id = ?1;

-- name: CountPasskeys :one
SELECT COUNT(*) FROM user_webauthn_credentials WHERE user_id = ?1;

-- name: CountUnusedRecoveryCodes :one
SELECT COUNT(*) FROM user_mfa_recovery_codes WHERE user_id = ?1 AND used_at IS NULL;

-- name: RecoveryCodesGeneratedAt :one
SELECT created_at FROM user_mfa_recovery_codes WHERE user_id = ?1 ORDER BY created_at DESC LIMIT 1;

-- name: TotpCredential :one
SELECT secret_ciphertext, last_used_counter FROM user_mfa_totp_credentials WHERE user_id = ?1;

-- name: TotpLastUsedCounter :one
SELECT last_used_counter FROM user_mfa_totp_credentials WHERE user_id = ?1;

-- name: UseTOTPStep :execresult
-- Only a step newer than the last one used is recorded.
UPDATE user_mfa_totp_credentials SET last_used_at = ?3, updated_at = ?3, last_used_counter = ?2 WHERE user_id = ?1 AND last_used_counter < ?2;

-- name: UpsertTOTPCredential :exec
-- EnableOk: the credential is inserted or its secret replaced.
INSERT INTO user_mfa_totp_credentials (user_id, secret_ciphertext, enabled_at, created_at, updated_at, last_used_counter) VALUES (?1, ?2, ?3, ?3, ?3, ?4) ON CONFLICT (user_id) DO UPDATE SET secret_ciphertext = excluded.secret_ciphertext, enabled_at = excluded.enabled_at, updated_at = excluded.updated_at, last_used_at = NULL, credential_version = user_mfa_totp_credentials.credential_version + 1, last_used_counter = excluded.last_used_counter;

-- name: DeleteTOTPCredential :exec
DELETE FROM user_mfa_totp_credentials WHERE user_id = ?1;

-- name: RecoveryCodeUsedAt :one
SELECT used_at FROM user_mfa_recovery_codes WHERE user_id = ?1 AND code_hash = ?2;

-- name: ConsumeRecoveryCode :execresult
UPDATE user_mfa_recovery_codes SET used_at = ?3 WHERE user_id = ?1 AND code_hash = ?2 AND used_at IS NULL;

-- name: DeleteRecoveryCodes :exec
DELETE FROM user_mfa_recovery_codes WHERE user_id = ?1;

-- name: InsertRecoveryCode :exec
-- (none) x ReplaceSet: used_at is the cell's state, NULL for unused (amendment 507).
INSERT INTO user_mfa_recovery_codes (user_id, code_hash, created_at, used_at) VALUES (?1, ?2, ?3, ?4);

-- name: ListRecoveryCodes :many
-- The stored codes of a user, each stepped by ReplaceSet before the set is deleted.
SELECT recovery_code_id, used_at FROM user_mfa_recovery_codes WHERE user_id = ?1 ORDER BY recovery_code_id;

-- name: ListPasskeys :many
-- Oldest first.
SELECT user_webauthn_credential_id, credential_id, public_key, sign_count, transports, attestation_type, aaguid, user_present, user_verified, backup_eligible, backup_state, created_at, last_used_at FROM user_webauthn_credentials WHERE user_id = ?1 ORDER BY created_at ASC, user_webauthn_credential_id ASC;

-- name: PasskeyByRowID :one
SELECT user_webauthn_credential_id, credential_id, public_key, sign_count, transports, attestation_type, aaguid, user_present, user_verified, backup_eligible, backup_state, created_at, last_used_at FROM user_webauthn_credentials WHERE user_webauthn_credential_id = ?1;

-- name: CountUserPasskey :one
-- Whether the id names a passkey of the user: read before the delete, so the
-- delete cannot miss (amendment 486).
SELECT COUNT(*) FROM user_webauthn_credentials WHERE user_id = ?1 AND user_webauthn_credential_id = ?2;

-- name: InsertPasskey :execlastid
INSERT INTO user_webauthn_credentials (credential_id, user_id, public_key, sign_count, transports, attestation_type, aaguid, user_present, user_verified, backup_eligible, backup_state, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12);

-- name: DeletePasskey :exec
DELETE FROM user_webauthn_credentials WHERE user_id = ?1 AND user_webauthn_credential_id = ?2;

-- name: DeletePasskeys :exec
DELETE FROM user_webauthn_credentials WHERE user_id = ?1;

-- name: UpdatePasskeyUse :execresult
UPDATE user_webauthn_credentials SET sign_count = ?3, transports = ?4, user_present = ?5, user_verified = ?6, backup_eligible = ?7, backup_state = ?8, last_used_at = ?9 WHERE user_id = ?1 AND credential_id = ?2;

-- name: ProofByTokenHash :one
SELECT verification_id, user_id, auth_version, purpose, expires_at, consumed_at FROM auth_security_verifications WHERE token_hash = ?1 AND user_id = ?2;

-- name: MarkProofConsumed :execresult
UPDATE auth_security_verifications SET consumed_at = ?2 WHERE verification_id = ?1 AND consumed_at IS NULL;

-- name: InsertProof :exec
-- (none) x Issue: consumed_at is the cell's state, NULL for issued (amendment 507).
INSERT INTO auth_security_verifications (verification_id, token_hash, user_id, auth_version, purpose, created_at, expires_at, consumed_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8);

-- name: SelectRefreshToken :one
SELECT token_id, user_id, token, session_id, expires_at, is_revoked, auth_version, assurance FROM refresh_tokens WHERE token = ?1;

-- name: InsertRefreshToken :execlastid
-- (none) x Issue: is_revoked is the cell's state (amendment 507).
INSERT INTO refresh_tokens (user_id, token, session_id, expires_at, created_at, auth_version, assurance, is_revoked) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8);

-- name: RevokeToken :exec
-- One row: ReplacedByNewSession, or a -> revoked cell of Refresh.
UPDATE refresh_tokens SET is_revoked = 1 WHERE token_id = ?1;

-- name: RevokeAllTokens :exec
UPDATE refresh_tokens SET is_revoked = 1 WHERE user_id = ?1 AND is_revoked = 0;

-- name: RevokeSession :execrows
UPDATE refresh_tokens SET is_revoked = 1 WHERE session_id = ?1 AND is_revoked = 0;

-- name: EnrollmentByID :one
SELECT user_id, secret_ciphertext, auth_version, expires_at, consumed_at FROM pending_totp_enrollments WHERE enrollment_id = ?1;

-- name: DeleteEnrollments :exec
DELETE FROM pending_totp_enrollments WHERE user_id = ?1;

-- name: InsertEnrollment :exec
-- (none) x BeginSetupAgain: consumed_at is the cell's state, NULL for pending (amendment 507).
INSERT INTO pending_totp_enrollments (enrollment_id, user_id, secret_ciphertext, auth_version, created_at, expires_at, consumed_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7);

-- name: ListEnrollments :many
-- The setups of a user, each stepped by BeginSetupAgain before they are deleted.
SELECT enrollment_id, auth_version, expires_at, consumed_at FROM pending_totp_enrollments WHERE user_id = ?1 ORDER BY enrollment_id;

-- name: ConsumeEnrollment :execresult
UPDATE pending_totp_enrollments SET consumed_at = ?2 WHERE enrollment_id = ?1 AND consumed_at IS NULL;
