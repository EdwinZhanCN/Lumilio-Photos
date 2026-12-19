package ops

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/golang-jwt/jwt/v5"

	"lumilio.dev/server/internal/auth"
)

// The signed tokens of the unit, with the claims of the old server's
// (legacy: server/internal/auth/service.go:105-125, mfa.go:96-103,
// passkeys.go:78-86, password_change.go:23-28), so that a token it signed
// still opens. A challenge and a password-change token carry a `jti`, which
// the old ones did not: the id the spent-challenge ledger keeps (DESIGN 6.4).
const (
	tokenIssuer          = "lumilio-photos"
	mediaTokenScope      = "media"
	mfaPurposeLogin      = "mfa_login"
	passkeyPurposeLogin  = "passkey_login"
	passkeyPurposeEnroll = "passkey_enroll"
	passwordChangeScope  = "required_password_change"
	csrfPrefix           = "v1."
)

type accessClaims struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	AuthVersion int64  `json:"auth_version"`
	jwt.RegisteredClaims
}

type mediaClaims struct {
	UserID      int64  `json:"user_id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	Scope       string `json:"scope"`
	AuthVersion int64  `json:"auth_version"`
	jwt.RegisteredClaims
}

type mfaClaims struct {
	UserID      int64    `json:"user_id"`
	Username    string   `json:"username,omitempty"`
	AuthVersion int64    `json:"auth_version"`
	Purpose     string   `json:"purpose"`
	Methods     []string `json:"methods,omitempty"`
	jwt.RegisteredClaims
}

type passkeyClaims struct {
	Purpose     string               `json:"purpose"`
	Origin      string               `json:"origin"`
	UserID      int64                `json:"user_id,omitempty"`
	Username    string               `json:"username,omitempty"`
	AuthVersion int64                `json:"auth_version"`
	SessionData webauthn.SessionData `json:"session_data"`
	jwt.RegisteredClaims
}

type passwordChangeClaims struct {
	UserID      int64  `json:"user_id"`
	AuthVersion int64  `json:"auth_version"`
	Purpose     string `json:"purpose"`
	jwt.RegisteredClaims
}

func (s *Service) registered(subject string, ttl time.Duration, jti string) jwt.RegisteredClaims {
	now := s.Now()
	return jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Issuer:    tokenIssuer,
		Subject:   subject,
		ID:        jti,
	}
}

func (s *Service) sign(claims jwt.Claims, key []byte) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
}

// parse reads a signed token with the service's clock. Any HMAC method is
// accepted, as the old parser did.
func (s *Service) parse(token string, claims jwt.Claims, key []byte) (*jwt.Token, error) {
	p := jwt.NewParser(
		jwt.WithTimeFunc(s.Now),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg(), jwt.SigningMethodHS384.Alg(), jwt.SigningMethodHS512.Alg()}),
	)
	return p.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return key, nil })
}

func isTimeRefusal(err error) bool {
	return errors.Is(err, jwt.ErrTokenExpired) || errors.Is(err, jwt.ErrTokenNotValidYet)
}

func (s *Service) accessToken(u auth.User) (string, time.Time, error) {
	c := accessClaims{
		UserID: int64(u.ID), Username: u.Username, Role: string(u.Role), AuthVersion: u.AuthVersion,
		RegisteredClaims: s.registered(strconv.FormatInt(int64(u.ID), 10), s.cfg.Auth.AccessTokenTTL, ""),
	}
	tok, err := s.sign(&c, s.jwtKey)
	return tok, c.ExpiresAt.Time, err
}

func (s *Service) parseAccess(token string) (*accessClaims, error) {
	c := &accessClaims{}
	t, err := s.parse(token, c, s.jwtKey)
	if err != nil {
		return nil, fmt.Errorf("error parsing token: %w", err)
	}
	if !t.Valid {
		return nil, auth.ErrInvalidToken
	}
	return c, nil
}

func (s *Service) mediaToken(u auth.User) (string, time.Time, error) {
	c := mediaClaims{
		UserID: int64(u.ID), Username: u.Username, Role: string(u.Role), Scope: mediaTokenScope, AuthVersion: u.AuthVersion,
		RegisteredClaims: s.registered(strconv.FormatInt(int64(u.ID), 10), s.cfg.Auth.MediaTokenTTL, ""),
	}
	tok, err := s.sign(&c, s.mediaKey)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign media token: %w", err)
	}
	return tok, c.ExpiresAt.Time, nil
}

// mfaChallenge is the token of a password that needs its second factor.
func (s *Service) mfaChallenge(u auth.User, methods []string) (string, error) {
	jti, err := randomHex(16)
	if err != nil {
		return "", err
	}
	c := mfaClaims{
		UserID: int64(u.ID), Username: u.Username, AuthVersion: u.AuthVersion, Purpose: mfaPurposeLogin, Methods: methods,
		RegisteredClaims: s.registered(strconv.FormatInt(int64(u.ID), 10), auth.LoginMFAChallengeTTL, jti),
	}
	return s.sign(&c, s.mfaKey)
}

func (s *Service) parseMFAChallenge(token string) (*mfaClaims, error) {
	c := &mfaClaims{}
	t, err := s.parse(token, c, s.mfaKey)
	switch {
	case err != nil && isTimeRefusal(err):
		return nil, auth.ErrExpiredMFAToken
	case err != nil, !t.Valid, c.Purpose != mfaPurposeLogin:
		return nil, auth.ErrInvalidMFAToken
	}
	return c, nil
}

func (s *Service) passwordChangeToken(u auth.User) (string, error) {
	jti, err := randomHex(16)
	if err != nil {
		return "", err
	}
	c := passwordChangeClaims{
		UserID: int64(u.ID), AuthVersion: u.AuthVersion, Purpose: passwordChangeScope,
		RegisteredClaims: s.registered(strconv.FormatInt(int64(u.ID), 10), auth.PasswordChangeTokenTTL, jti),
	}
	tok, err := s.sign(&c, s.passwordChangeKey)
	if err != nil {
		return "", fmt.Errorf("sign password change token: %w", err)
	}
	return tok, nil
}

func (s *Service) parsePasswordChange(token string) (*passwordChangeClaims, error) {
	c := &passwordChangeClaims{}
	p := jwt.NewParser(jwt.WithTimeFunc(s.Now), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	t, err := p.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return s.passwordChangeKey, nil })
	if err != nil || !t.Valid || c.Purpose != passwordChangeScope || c.UserID <= 0 {
		return nil, auth.ErrInvalidPasswordChangeToken
	}
	return c, nil
}

func (s *Service) passkeyChallenge(c passkeyClaims) (string, error) {
	jti, err := randomHex(16)
	if err != nil {
		return "", err
	}
	c.RegisteredClaims = s.registered(c.Username, auth.PasskeyChallengeTTL, jti)
	return s.sign(&c, s.passkeyKey)
}

func (s *Service) parsePasskeyChallenge(token, purpose string) (*passkeyClaims, error) {
	c := &passkeyClaims{}
	t, err := s.parse(token, c, s.passkeyKey)
	switch {
	case err != nil && isTimeRefusal(err):
		return nil, auth.ErrExpiredPasskeyChallenge
	case err != nil, !t.Valid, c.Purpose != purpose:
		return nil, auth.ErrInvalidPasskeyChallenge
	}
	return c, nil
}

// CSRFToken is the proof bound to one refresh session: a versioned MAC of the
// refresh credential, which the browser's script may hold without learning
// the credential (legacy: server/internal/auth/service.go:196-218).
func (s *Service) CSRFToken(refreshToken string) string {
	return csrfPrefix + base64.RawURLEncoding.EncodeToString(s.csrfMAC(refreshToken))
}

func (s *Service) csrfMAC(refreshToken string) []byte {
	mac := hmac.New(sha256.New, s.csrfKey)
	_, _ = mac.Write([]byte("lumilio.refresh.csrf.v1\x00"))
	_, _ = mac.Write([]byte(refreshToken))
	return mac.Sum(nil)
}

// ValidCSRFToken verifies the binding in constant time.
func (s *Service) ValidCSRFToken(refreshToken, csrf string) bool {
	if refreshToken == "" || !strings.HasPrefix(csrf, csrfPrefix) {
		return false
	}
	provided, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(csrf, csrfPrefix))
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	return hmac.Equal(provided, s.csrfMAC(refreshToken))
}
