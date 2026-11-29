package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"server/config"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	passkeyChallengeTTL           = 10 * time.Minute
	passkeyTokenPurposeLogin      = "passkey_login"
	passkeyTokenPurposeEnroll     = "passkey_enroll"
	defaultPasskeyBytes           = 32
	defaultPasskeyCredentialLabel = "Passkey"
)

var (
	ErrInvalidPasskeyChallenge   = errors.New("invalid passkey challenge")
	ErrExpiredPasskeyChallenge   = errors.New("expired passkey challenge")
	ErrPasskeyNotConfigured      = errors.New("passkey is not configured")
	ErrPasskeyCredentialNotFound = errors.New("passkey credential not found")
	// ErrTOTPRequiredForPasskey enforces the invariant that a passkey can only
	// exist alongside TOTP — so every passkey account always has a usable
	// password + TOTP fallback and no factor-less bypass can occur.
	ErrTOTPRequiredForPasskey = errors.New("totp must be enabled before adding a passkey")
)

type RegistrationStartRequest struct {
	Username string `json:"username" binding:"required,min=3,max=50"`
	Password string `json:"password" binding:"required,min=6"`
}

type PasskeyOptionsResponse struct {
	Options        any    `json:"options"`
	ChallengeToken string `json:"challenge_token"`
}

type PasskeyCredentialSummary struct {
	PasskeyID  int        `json:"passkey_id"`
	Label      string     `json:"label"`
	Transports []string   `json:"transports,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

type PasskeyListResponse struct {
	Credentials []PasskeyCredentialSummary `json:"credentials"`
	Total       int                        `json:"total"`
}

type PasskeyEnrollmentResponse struct {
	Credential PasskeyCredentialSummary `json:"credential"`
	Session    *AuthResponse            `json:"session,omitempty"`
}

type passkeyChallengeClaims struct {
	Purpose     string               `json:"purpose"`
	Origin      string               `json:"origin"`
	UserID      int                  `json:"user_id,omitempty"`
	Username    string               `json:"username,omitempty"`
	AuthVersion int64                `json:"auth_version"`
	SessionData webauthn.SessionData `json:"session_data"`
	jwt.RegisteredClaims
}

type webAuthnUser struct {
	id          []byte
	username    string
	displayName string
	credentials []webauthn.Credential
}

func (u webAuthnUser) WebAuthnID() []byte {
	return u.id
}

func (u webAuthnUser) WebAuthnName() string {
	return u.username
}

func (u webAuthnUser) WebAuthnDisplayName() string {
	if strings.TrimSpace(u.displayName) == "" {
		return u.username
	}
	return u.displayName
}

func (u webAuthnUser) WebAuthnCredentials() []webauthn.Credential {
	return append([]webauthn.Credential(nil), u.credentials...)
}

// StartRegistration creates a new account from a username and password and
// immediately logs it in. MFA (TOTP and/or passkey) is fully optional and is
// added afterwards via the authenticated enrollment endpoints.
func (s *AuthService) StartRegistration(ctx context.Context, req RegistrationStartRequest) (*AuthResponse, error) {
	username, err := normalizeUsername(req.Username)
	if err != nil {
		return nil, err
	}

	passwordHash, err := bcryptPassword(req.Password)
	if err != nil {
		return nil, err
	}

	userHandle, err := randomOpaqueBytes(defaultPasskeyBytes)
	if err != nil {
		return nil, fmt.Errorf("generate webauthn user handle: %w", err)
	}

	var (
		createdUser repo.User
		finalRole   UserRole
	)
	if err := s.withTx(ctx, func(q *repo.Queries) error {
		if _, err := q.GetUserByUsername(ctx, username); err == nil {
			return ErrUserAlreadyExists
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check username availability: %w", err)
		}

		// First account becomes the admin; everyone after is a regular user.
		role, err := determineRegistrationRole(ctx, q, string(UserRoleAdmin))
		if err != nil {
			return err
		}
		finalRole = role

		user, err := q.CreateUser(ctx, repo.CreateUserParams{
			Username:           username,
			Password:           passwordHash,
			DisplayName:        username,
			Role:               string(role),
			WebauthnUserHandle: userHandle,
		})
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
		createdUser = user

		// The first account is the Host Owner. Resolving after the insert keeps
		// later registrations from ever claiming a legacy ownerless repository.
		hostOwnerID, ownerErr := q.GetHostOwnerID(ctx)
		if ownerErr != nil {
			return fmt.Errorf("resolve repository host owner: %w", ownerErr)
		}
		if ownerErr := q.SetUnownedRepositoryHostOwner(ctx, &hostOwnerID); ownerErr != nil {
			return fmt.Errorf("set repository host owner: %w", ownerErr)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	response, err := s.generateAuthResponse(ctx, createdUser)
	if err != nil {
		return nil, err
	}
	response.BootstrapAdmin = finalRole == UserRoleAdmin
	return response, nil
}

func (s *AuthService) BeginPasskeyLogin(ctx context.Context, username string, origin string) (PasskeyOptionsResponse, error) {
	userRecord, user, err := s.getUserForPasskey(ctx, username)
	if err != nil {
		return PasskeyOptionsResponse{}, err
	}

	wa, normalizedOrigin, err := s.newWebAuthnForOrigin(origin)
	if err != nil {
		return PasskeyOptionsResponse{}, err
	}

	assertion, sessionData, err := wa.BeginLogin(
		user,
		webauthn.WithUserVerification(protocol.VerificationRequired),
	)
	if err != nil {
		return PasskeyOptionsResponse{}, ErrPasskeyNotConfigured
	}

	challengeToken, err := s.issuePasskeyChallenge(passkeyChallengeClaims{
		Purpose:     passkeyTokenPurposeLogin,
		Origin:      normalizedOrigin,
		UserID:      int(userRecord.UserID),
		Username:    userRecord.Username,
		AuthVersion: userRecord.AuthVersion,
		SessionData: *sessionData,
	}, passkeyChallengeTTL)
	if err != nil {
		return PasskeyOptionsResponse{}, fmt.Errorf("issue passkey challenge: %w", err)
	}

	return PasskeyOptionsResponse{
		Options:        assertion,
		ChallengeToken: challengeToken,
	}, nil
}

func (s *AuthService) VerifyPasskeyLogin(ctx context.Context, challengeToken string, credentialJSON []byte, origin string) (*AuthResponse, error) {
	challenge, err := s.parsePasskeyChallenge(challengeToken, passkeyTokenPurposeLogin)
	if err != nil {
		return nil, err
	}

	userRecord, err := s.getActiveUserByID(ctx, challenge.UserID)
	if err != nil {
		return nil, ErrPasskeyNotConfigured
	}
	if userRecord.AuthVersion != challenge.AuthVersion {
		return nil, ErrInvalidPasskeyChallenge
	}
	status, err := s.getMFAStatusByUserID(ctx, userRecord.UserID)
	if err != nil {
		return nil, err
	}
	if !status.TOTPEnabled || status.PasskeyCount == 0 {
		return nil, ErrPasskeyNotConfigured
	}

	passkeys, err := s.queries.ListUserWebAuthnCredentials(ctx, userRecord.UserID)
	if err != nil {
		return nil, fmt.Errorf("load passkeys: %w", err)
	}
	if len(passkeys) == 0 {
		return nil, ErrPasskeyNotConfigured
	}

	wa, err := s.newWebAuthnForChallenge(challenge, origin)
	if err != nil {
		return nil, err
	}

	parsed, err := protocol.ParseCredentialRequestResponseBytes(credentialJSON)
	if err != nil {
		return nil, ErrInvalidPasskeyChallenge
	}

	validatedCredential, err := wa.ValidateLogin(userToWebAuthnUser(userRecord, passkeys), challenge.SessionData, parsed)
	if err != nil {
		return nil, ErrInvalidPasskeyChallenge
	}

	if _, err := s.queries.UpdateUserWebAuthnCredentialUsage(ctx, credentialToUsageParams(userRecord.UserID, *validatedCredential)); err != nil {
		return nil, fmt.Errorf("update passkey usage: %w", err)
	}

	lastLogin, err := s.updateUserLastLogin(ctx, userRecord.UserID)
	if err == nil {
		userRecord.LastLogin = lastLogin
	}

	return s.generateAuthResponseWithAssurance(ctx, userRecord, "passkey")
}

func (s *AuthService) BeginPasskeyEnrollment(ctx context.Context, userID int, origin string) (PasskeyOptionsResponse, error) {
	userRecord, err := s.getActiveUserByID(ctx, userID)
	if err != nil {
		return PasskeyOptionsResponse{}, err
	}

	// A passkey may only be added once TOTP is enabled, so every passkey account
	// keeps a password + TOTP fallback.
	if enabled, err := s.userHasTOTP(ctx, userRecord.UserID); err != nil {
		return PasskeyOptionsResponse{}, err
	} else if !enabled {
		return PasskeyOptionsResponse{}, ErrTOTPRequiredForPasskey
	}

	passkeys, err := s.queries.ListUserWebAuthnCredentials(ctx, userRecord.UserID)
	if err != nil {
		return PasskeyOptionsResponse{}, fmt.Errorf("load passkeys: %w", err)
	}

	wa, normalizedOrigin, err := s.newWebAuthnForOrigin(origin)
	if err != nil {
		return PasskeyOptionsResponse{}, err
	}

	user := userToWebAuthnUser(userRecord, passkeys)
	creation, sessionData, err := wa.BeginRegistration(
		user,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(webauthn.Credentials(user.WebAuthnCredentials()).CredentialDescriptors()),
		webauthn.WithExtensions(map[string]any{"credProps": true}),
	)
	if err != nil {
		return PasskeyOptionsResponse{}, fmt.Errorf("begin passkey enrollment: %w", err)
	}

	challengeToken, err := s.issuePasskeyChallenge(passkeyChallengeClaims{
		Purpose:     passkeyTokenPurposeEnroll,
		Origin:      normalizedOrigin,
		UserID:      userID,
		Username:    userRecord.Username,
		AuthVersion: userRecord.AuthVersion,
		SessionData: *sessionData,
	}, passkeyChallengeTTL)
	if err != nil {
		return PasskeyOptionsResponse{}, fmt.Errorf("issue passkey enrollment challenge: %w", err)
	}

	return PasskeyOptionsResponse{
		Options:        creation,
		ChallengeToken: challengeToken,
	}, nil
}

func (s *AuthService) VerifyPasskeyEnrollment(ctx context.Context, userID int, challengeToken string, credentialJSON []byte, securityToken string, origin string) (PasskeyEnrollmentResponse, error) {
	challenge, err := s.parsePasskeyChallenge(challengeToken, passkeyTokenPurposeEnroll)
	if err != nil {
		return PasskeyEnrollmentResponse{}, err
	}
	if challenge.UserID != userID {
		return PasskeyEnrollmentResponse{}, ErrInvalidPasskeyChallenge
	}

	userRecord, err := s.getActiveUserByID(ctx, userID)
	if err != nil {
		return PasskeyEnrollmentResponse{}, err
	}
	if userRecord.AuthVersion != challenge.AuthVersion {
		return PasskeyEnrollmentResponse{}, ErrInvalidPasskeyChallenge
	}

	if enabled, err := s.userHasTOTP(ctx, userRecord.UserID); err != nil {
		return PasskeyEnrollmentResponse{}, err
	} else if !enabled {
		return PasskeyEnrollmentResponse{}, ErrTOTPRequiredForPasskey
	}

	passkeys, err := s.queries.ListUserWebAuthnCredentials(ctx, userRecord.UserID)
	if err != nil {
		return PasskeyEnrollmentResponse{}, fmt.Errorf("load passkeys: %w", err)
	}

	wa, err := s.newWebAuthnForChallenge(challenge, origin)
	if err != nil {
		return PasskeyEnrollmentResponse{}, err
	}

	parsed, err := protocol.ParseCredentialCreationResponseBytes(credentialJSON)
	if err != nil {
		return PasskeyEnrollmentResponse{}, ErrInvalidPasskeyChallenge
	}

	credential, err := wa.CreateCredential(userToWebAuthnUser(userRecord, passkeys), challenge.SessionData, parsed)
	if err != nil {
		return PasskeyEnrollmentResponse{}, ErrInvalidPasskeyChallenge
	}

	var (
		row         repo.UserWebauthnCredential
		updatedUser repo.User
	)
	if err := s.withTx(ctx, func(q *repo.Queries) error {
		if err := s.consumeSecurityVerification(ctx, q, userRecord, securityToken, securityPurposePasskeyMutation); err != nil {
			return err
		}
		var err error
		row, err = q.CreateUserWebAuthnCredential(ctx, credentialToCreateParams(userRecord.UserID, *credential))
		if err != nil {
			return fmt.Errorf("create passkey: %w", err)
		}
		updatedUser, err = q.IncrementUserAuthVersion(ctx, userRecord.UserID)
		if err != nil {
			return fmt.Errorf("advance authentication version: %w", err)
		}
		if err := q.RevokeUserRefreshTokens(ctx, userRecord.UserID); err != nil {
			return fmt.Errorf("revoke prior sessions: %w", err)
		}
		return nil
	}); err != nil {
		return PasskeyEnrollmentResponse{}, err
	}

	summary, err := passkeySummaryFromRow(row, len(passkeys)+1)
	if err != nil {
		return PasskeyEnrollmentResponse{}, err
	}
	session, err := s.generateAuthResponseWithAssurance(ctx, updatedUser, "mfa")
	if err != nil {
		return PasskeyEnrollmentResponse{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return PasskeyEnrollmentResponse{Credential: summary, Session: session}, nil
}

func (s *AuthService) ListPasskeys(ctx context.Context, userID int) (PasskeyListResponse, error) {
	if _, err := s.getActiveUserByID(ctx, userID); err != nil {
		return PasskeyListResponse{}, err
	}
	if _, err := s.getMFAStatusByUserID(ctx, int32(userID)); err != nil {
		return PasskeyListResponse{}, err
	}

	rows, err := s.queries.ListUserWebAuthnCredentialSummaries(ctx, int32(userID))
	if err != nil {
		return PasskeyListResponse{}, fmt.Errorf("list passkeys: %w", err)
	}

	items := make([]PasskeyCredentialSummary, 0, len(rows))
	for i, row := range rows {
		item, err := passkeySummaryFromListRow(row, i+1)
		if err != nil {
			return PasskeyListResponse{}, err
		}
		items = append(items, item)
	}

	return PasskeyListResponse{
		Credentials: items,
		Total:       len(items),
	}, nil
}

func (s *AuthService) DeletePasskey(ctx context.Context, userID int, passkeyID int, securityToken string) (MFAStatusResponse, error) {
	user, err := s.getActiveUserByID(ctx, userID)
	if err != nil {
		return MFAStatusResponse{}, err
	}
	status, err := s.getMFAStatusByUserID(ctx, user.UserID)
	if err != nil {
		return MFAStatusResponse{}, err
	}
	if !status.TOTPEnabled || status.PasskeyCount == 0 {
		return MFAStatusResponse{}, ErrPasskeyNotConfigured
	}

	var updatedUser repo.User
	if err := s.withTx(ctx, func(q *repo.Queries) error {
		if err := s.consumeSecurityVerification(ctx, q, user, securityToken, securityPurposePasskeyMutation); err != nil {
			return err
		}
		rowsAffected, err := q.DeleteUserWebAuthnCredential(ctx, repo.DeleteUserWebAuthnCredentialParams{
			UserID:                   int32(userID),
			UserWebauthnCredentialID: int64(passkeyID),
		})
		if err != nil {
			return fmt.Errorf("delete passkey: %w", err)
		}
		if rowsAffected == 0 {
			return ErrPasskeyCredentialNotFound
		}
		updatedUser, err = q.IncrementUserAuthVersion(ctx, user.UserID)
		if err != nil {
			return fmt.Errorf("advance authentication version: %w", err)
		}
		if err := q.RevokeUserRefreshTokens(ctx, user.UserID); err != nil {
			return fmt.Errorf("revoke prior sessions: %w", err)
		}
		return nil
	}); err != nil {
		return MFAStatusResponse{}, err
	}

	status, err = s.getMFAStatusByUserID(ctx, user.UserID)
	if err != nil {
		return MFAStatusResponse{}, err
	}
	session, err := s.generateAuthResponseWithAssurance(ctx, updatedUser, "mfa")
	if err != nil {
		return MFAStatusResponse{}, fmt.Errorf("issue replacement session: %w", err)
	}
	return MFAStatusResponse{Status: status, Session: session}, nil
}

// userHasTOTP reports whether the user has an active TOTP credential.
func (s *AuthService) userHasTOTP(ctx context.Context, userID int32) (bool, error) {
	status, err := s.getMFAStatusByUserID(ctx, userID)
	if err != nil {
		return false, err
	}
	return status.TOTPEnabled, nil
}

func (s *AuthService) getUserForPasskey(ctx context.Context, username string) (repo.User, webAuthnUser, error) {
	user, err := s.queries.GetUserByUsername(ctx, strings.ToLower(strings.TrimSpace(username)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return repo.User{}, webAuthnUser{}, ErrPasskeyNotConfigured
		}
		return repo.User{}, webAuthnUser{}, fmt.Errorf("get user by username: %w", err)
	}
	if !user.IsActive {
		return repo.User{}, webAuthnUser{}, ErrPasskeyNotConfigured
	}
	if enabled, err := s.userHasTOTP(ctx, user.UserID); err != nil {
		return repo.User{}, webAuthnUser{}, err
	} else if !enabled {
		return repo.User{}, webAuthnUser{}, ErrPasskeyNotConfigured
	}

	rows, err := s.queries.ListUserWebAuthnCredentials(ctx, user.UserID)
	if err != nil {
		return repo.User{}, webAuthnUser{}, fmt.Errorf("list user passkeys: %w", err)
	}
	if len(rows) == 0 {
		return repo.User{}, webAuthnUser{}, ErrPasskeyNotConfigured
	}

	return user, userToWebAuthnUser(user, rows), nil
}

func determineRegistrationRole(ctx context.Context, q *repo.Queries, desiredRole string) (UserRole, error) {
	role := normalizeUserRole(desiredRole)
	if role != UserRoleAdmin {
		return UserRoleUser, nil
	}

	count, err := q.CountUsers(ctx)
	if err != nil {
		return UserRoleUser, fmt.Errorf("count users: %w", err)
	}
	if count == 0 {
		return UserRoleAdmin, nil
	}

	return UserRoleUser, nil
}

func userToWebAuthnUser(user repo.User, rows []repo.UserWebauthnCredential) webAuthnUser {
	credentials := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		credentials = append(credentials, passkeyRowToCredential(row))
	}

	displayName := strings.TrimSpace(user.DisplayName)
	if displayName == "" {
		displayName = user.Username
	}

	return webAuthnUser{
		id:          cloneByteSlice(user.WebauthnUserHandle),
		username:    user.Username,
		displayName: displayName,
		credentials: credentials,
	}
}

func passkeyRowToCredential(row repo.UserWebauthnCredential) webauthn.Credential {
	return webauthn.Credential{
		ID:              cloneByteSlice(row.CredentialID),
		PublicKey:       cloneByteSlice(row.PublicKey),
		AttestationType: row.AttestationType,
		Transport:       decodeCredentialTransports(row.Transports),
		Flags: webauthn.CredentialFlags{
			UserPresent:    row.UserPresent,
			UserVerified:   row.UserVerified,
			BackupEligible: row.BackupEligible,
			BackupState:    row.BackupState,
		},
		Authenticator: webauthn.Authenticator{
			AAGUID:    cloneByteSlice(row.Aaguid),
			SignCount: uint32(row.SignCount),
		},
	}
}

func credentialToCreateParams(userID int32, credential webauthn.Credential) repo.CreateUserWebAuthnCredentialParams {
	return repo.CreateUserWebAuthnCredentialParams{
		CredentialID:    cloneByteSlice(credential.ID),
		UserID:          userID,
		PublicKey:       cloneByteSlice(credential.PublicKey),
		SignCount:       int64(credential.Authenticator.SignCount),
		Transports:      encodeCredentialTransports(credential.Transport),
		AttestationType: credential.AttestationType,
		Aaguid:          cloneByteSlice(credential.Authenticator.AAGUID),
		UserPresent:     credential.Flags.UserPresent,
		UserVerified:    credential.Flags.UserVerified,
		BackupEligible:  credential.Flags.BackupEligible,
		BackupState:     credential.Flags.BackupState,
	}
}

func credentialToUsageParams(userID int32, credential webauthn.Credential) repo.UpdateUserWebAuthnCredentialUsageParams {
	return repo.UpdateUserWebAuthnCredentialUsageParams{
		UserID:         userID,
		CredentialID:   cloneByteSlice(credential.ID),
		SignCount:      int64(credential.Authenticator.SignCount),
		Transports:     encodeCredentialTransports(credential.Transport),
		UserPresent:    credential.Flags.UserPresent,
		UserVerified:   credential.Flags.UserVerified,
		BackupEligible: credential.Flags.BackupEligible,
		BackupState:    credential.Flags.BackupState,
	}
}

func encodeCredentialTransports(transports []protocol.AuthenticatorTransport) dbtypes.Strings {
	values := make([]string, 0, len(transports))
	for _, transport := range transports {
		values = append(values, string(transport))
	}
	return dbtypes.Strings(values)
}

func decodeCredentialTransports(values dbtypes.Strings) []protocol.AuthenticatorTransport {
	if len(values) == 0 {
		return nil
	}

	transports := make([]protocol.AuthenticatorTransport, 0, len(values))
	for _, value := range values {
		transports = append(transports, protocol.AuthenticatorTransport(value))
	}
	return transports
}

func passkeySummaryFromRow(row repo.UserWebauthnCredential, ordinal int) (PasskeyCredentialSummary, error) {
	transports, err := decodeTransportLabels(row.Transports)
	if err != nil {
		return PasskeyCredentialSummary{}, err
	}

	return PasskeyCredentialSummary{
		PasskeyID:  int(row.UserWebauthnCredentialID),
		Label:      fmt.Sprintf("%s %d", defaultPasskeyCredentialLabel, ordinal),
		Transports: transports,
		CreatedAt:  row.CreatedAt.Time,
		LastUsedAt: optionalDBTimestamp(row.LastUsedAt),
	}, nil
}

func passkeySummaryFromListRow(row repo.ListUserWebAuthnCredentialSummariesRow, ordinal int) (PasskeyCredentialSummary, error) {
	transports, err := decodeTransportLabels(row.Transports)
	if err != nil {
		return PasskeyCredentialSummary{}, err
	}

	return PasskeyCredentialSummary{
		PasskeyID:  int(row.UserWebauthnCredentialID),
		Label:      fmt.Sprintf("%s %d", defaultPasskeyCredentialLabel, ordinal),
		Transports: transports,
		CreatedAt:  row.CreatedAt.Time,
		LastUsedAt: optionalDBTimestamp(row.LastUsedAt),
	}, nil
}

func decodeTransportLabels(values dbtypes.Strings) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	return append([]string(nil), values...), nil
}

func (s *AuthService) issuePasskeyChallenge(claims passkeyChallengeClaims, ttl time.Duration) (string, error) {
	now := time.Now()
	claims.RegisteredClaims = jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Issuer:    "lumilio-photos",
		Subject:   claims.Username,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.passkeyTokenSecret)
}

func (s *AuthService) parsePasskeyChallenge(tokenString string, expectedPurpose string) (*passkeyChallengeClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &passkeyChallengeClaims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.passkeyTokenSecret, nil
	})
	if err != nil {
		switch {
		case errors.Is(err, jwt.ErrTokenExpired), errors.Is(err, jwt.ErrTokenNotValidYet):
			return nil, ErrExpiredPasskeyChallenge
		default:
			return nil, ErrInvalidPasskeyChallenge
		}
	}

	claims, ok := token.Claims.(*passkeyChallengeClaims)
	if !ok || !token.Valid || claims.Purpose != expectedPurpose {
		return nil, ErrInvalidPasskeyChallenge
	}

	return claims, nil
}

func (s *AuthService) newWebAuthnForOrigin(origin string) (*webauthn.WebAuthn, string, error) {
	if !s.passkeyEnabled {
		return nil, "", ErrPasskeyNotConfigured
	}
	normalizedOrigin, _, err := config.NormalizeOrigin(origin)
	if err != nil {
		return nil, "", ErrPasskeyNotConfigured
	}
	parsed, err := url.Parse(normalizedOrigin)
	if err != nil {
		return nil, "", ErrPasskeyNotConfigured
	}
	host := parsed.Hostname()
	if parsed.Scheme == "http" && !isPasskeyLoopbackHost(host) {
		return nil, "", ErrPasskeyNotConfigured
	}
	if parsed.Scheme == "https" && net.ParseIP(host) != nil {
		return nil, "", ErrPasskeyNotConfigured
	}

	instance, err := webauthn.New(&webauthn.Config{
		RPID:          host,
		RPDisplayName: s.passkeyName,
		RPOrigins:     []string{normalizedOrigin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, "", ErrPasskeyNotConfigured
	}
	return instance, normalizedOrigin, nil
}

func (s *AuthService) newWebAuthnForChallenge(challenge *passkeyChallengeClaims, origin string) (*webauthn.WebAuthn, error) {
	wa, normalizedOrigin, err := s.newWebAuthnForOrigin(origin)
	if err != nil {
		return nil, ErrInvalidPasskeyChallenge
	}
	parsed, err := url.Parse(normalizedOrigin)
	if err != nil ||
		challenge.Origin != normalizedOrigin ||
		challenge.SessionData.RelyingPartyID != parsed.Hostname() {
		return nil, ErrInvalidPasskeyChallenge
	}
	return wa, nil
}

func isPasskeyLoopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost")
}

func cloneByteSlice(value []byte) []byte {
	if len(value) == 0 {
		return nil
	}
	cloned := make([]byte, len(value))
	copy(cloned, value)
	return cloned
}

func randomOpaqueBytes(length int) ([]byte, error) {
	value := make([]byte, length)
	if _, err := rand.Read(value); err != nil {
		return nil, err
	}
	return value, nil
}

func bcryptPassword(password string) (string, error) {
	if err := validatePasswordPolicy(password); err != nil {
		return "", err
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hashedPassword), nil
}
