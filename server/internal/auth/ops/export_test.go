package ops

import (
	"strconv"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/clock"
)

// Seams of the tests: what a signed token and a code are made of.
var (
	TOTPCode     = totpCode
	TOTPStep     = totpStep
	NewRecovery  = newRecoverySet
	HashPassword = hashPassword
)

func (s *Service) MFAChallenge(u auth.User, methods []string) (string, error) {
	return s.mfaChallenge(u, methods)
}

func (s *Service) PasswordChangeToken(u auth.User) (string, error) { return s.passwordChangeToken(u) }

func (s *Service) AccessToken(u auth.User) (string, time.Time, error) { return s.accessToken(u) }

func (s *Service) Seal(secret string) ([]byte, error) { return s.box.Encrypt(secret) }

func (s *Service) RelyingPartyOrigin(origin string) (string, error) {
	_, normalized, err := s.relyingParty(origin)
	return normalized, err
}

func (s *Service) Clock() clock.Clock { return s.cfg.Clock }

// MediaTokenWithScope is a token of the media key whose scope is as given.
func (s *Service) MediaTokenWithScope(u auth.User, scope string) (string, error) {
	c := mediaClaims{
		UserID: int64(u.ID), Username: u.Username, Role: string(u.Role), Scope: scope, AuthVersion: u.AuthVersion,
		RegisteredClaims: s.registered(strconv.FormatInt(int64(u.ID), 10), s.cfg.Auth.MediaTokenTTL, ""),
	}
	return s.sign(&c, s.mediaKey)
}
