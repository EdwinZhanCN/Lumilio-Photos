-- The tables of the auth unit (DESIGN 6.3): accounts, sessions, MFA, passkeys
-- and security proofs. Times are INTEGER microseconds UTC; the identifiers of
-- proofs and setups are lower-case UUID text; a user id is the contract's
-- integer. The followers of later units (avatars, owned rows) reference
-- users(user_id); nothing here names a later unit.

CREATE TABLE users (
    user_id INTEGER PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    is_active INTEGER NOT NULL DEFAULT 1 CHECK (is_active IN (0, 1)),
    last_login INTEGER, -- go:db.Time
    display_name TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    webauthn_user_handle BLOB NOT NULL,
    auth_version INTEGER NOT NULL DEFAULT 0 CHECK (auth_version >= 0),
    password_change_required INTEGER NOT NULL DEFAULT 0 CHECK (password_change_required IN (0, 1))
) STRICT;

CREATE INDEX idx_users_role ON users (role);
CREATE UNIQUE INDEX idx_users_webauthn_user_handle ON users (webauthn_user_handle);

-- session_id is the browser session a row belongs to: every issue but a
-- rotation sets a new one, a rotation copies its presented row's
-- (amendment 131).
CREATE TABLE refresh_tokens (
    token_id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    token TEXT NOT NULL UNIQUE,
    session_id TEXT NOT NULL CHECK (session_id = lower(session_id) AND length(session_id) = 36),
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    is_revoked INTEGER NOT NULL DEFAULT 0 CHECK (is_revoked IN (0, 1)),
    auth_version INTEGER NOT NULL DEFAULT 0 CHECK (auth_version >= 0),
    assurance TEXT NOT NULL DEFAULT 'password' CHECK (assurance IN ('password', 'mfa', 'passkey'))
) STRICT;

CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens (user_id);
CREATE INDEX idx_refresh_tokens_session_id ON refresh_tokens (session_id);
CREATE INDEX idx_refresh_tokens_user_version ON refresh_tokens (user_id, auth_version, is_revoked);

CREATE TABLE auth_security_verifications (
    verification_id TEXT PRIMARY KEY CHECK (verification_id = lower(verification_id) AND length(verification_id) = 36),
    token_hash TEXT NOT NULL UNIQUE CHECK (length(token_hash) = 64),
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    auth_version INTEGER NOT NULL CHECK (auth_version >= 0),
    purpose TEXT NOT NULL CHECK (purpose IN ('totp_setup', 'totp_disable', 'recovery_regenerate', 'passkey_mutation')),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL CHECK (expires_at > created_at),
    consumed_at INTEGER,
    CHECK (consumed_at IS NULL OR consumed_at >= created_at)
) STRICT;

CREATE TABLE pending_totp_enrollments (
    enrollment_id TEXT PRIMARY KEY CHECK (enrollment_id = lower(enrollment_id) AND length(enrollment_id) = 36),
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    secret_ciphertext BLOB NOT NULL,
    auth_version INTEGER NOT NULL CHECK (auth_version >= 0),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL CHECK (expires_at > created_at),
    consumed_at INTEGER,
    CHECK (consumed_at IS NULL OR consumed_at >= created_at)
) STRICT;

CREATE TABLE user_mfa_totp_credentials (
    user_id INTEGER PRIMARY KEY REFERENCES users(user_id) ON DELETE CASCADE,
    secret_ciphertext BLOB NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    enabled_at INTEGER NOT NULL,
    last_used_at INTEGER,
    credential_version INTEGER NOT NULL DEFAULT 1 CHECK (credential_version > 0),
    last_used_counter INTEGER NOT NULL DEFAULT -1 CHECK (last_used_counter >= -1)
) STRICT;

CREATE TABLE user_mfa_recovery_codes (
    recovery_code_id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    used_at INTEGER,
    UNIQUE (user_id, code_hash)
) STRICT;

CREATE TABLE user_webauthn_credentials (
    user_webauthn_credential_id INTEGER PRIMARY KEY,
    credential_id BLOB NOT NULL UNIQUE,
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    public_key BLOB NOT NULL,
    sign_count INTEGER NOT NULL DEFAULT 0,
    transports TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(transports) AND json_type(transports) = 'array'), -- go:db.Strings
    attestation_type TEXT NOT NULL DEFAULT 'none',
    aaguid BLOB,
    user_present INTEGER NOT NULL DEFAULT 0 CHECK (user_present IN (0, 1)),
    user_verified INTEGER NOT NULL DEFAULT 0 CHECK (user_verified IN (0, 1)),
    backup_eligible INTEGER NOT NULL DEFAULT 0 CHECK (backup_eligible IN (0, 1)),
    backup_state INTEGER NOT NULL DEFAULT 0 CHECK (backup_state IN (0, 1)),
    created_at INTEGER NOT NULL,
    last_used_at INTEGER
) STRICT;

CREATE INDEX idx_user_webauthn_credentials_user_id ON user_webauthn_credentials (user_id);

CREATE INDEX idx_auth_security_verifications_lookup
    ON auth_security_verifications (user_id, auth_version, purpose, expires_at, consumed_at);

CREATE INDEX idx_pending_totp_enrollments_expires_at ON pending_totp_enrollments (expires_at);
CREATE INDEX idx_pending_totp_enrollments_user_id ON pending_totp_enrollments (user_id, auth_version, consumed_at);
CREATE UNIQUE INDEX idx_pending_totp_enrollments_active_user ON pending_totp_enrollments (user_id) WHERE consumed_at IS NULL;

CREATE INDEX idx_user_mfa_recovery_codes_unused ON user_mfa_recovery_codes (user_id) WHERE used_at IS NULL;
CREATE INDEX idx_user_mfa_recovery_codes_user_id ON user_mfa_recovery_codes (user_id);
