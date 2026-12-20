// Package ops is the operations of the auth-svc unit: sign-in and the browser
// session, the second factors, passkeys, the security proofs, the users of the
// account pages and the administrator's management of them. Every transaction
// body is a function of auth/store or auth/compose; this package decides what
// is read before and what is issued after it (DESIGN 3.2). The memories that
// cannot wait (the rate limiter, the spent challenges, the peers warned about
// for ignored forwarded headers) are cells (DESIGN 6.4),
// and their writers (RateLimiter, Challenges, Ceremonies) step every change
// through the machine's table.
package ops

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	Clock   clock.Clock
	// Auth is the `[auth]` section of the manifest: the lifetimes of the
	// tokens, the passkey name and the rate limits.
	Auth config.AuthConfig
	// Secret is the root secret of the key file (statefs.LoadOrCreateSecretKey);
	// every key of the unit derives from it.
	Secret string
	// Origin is the origin policy's configuration, which also says whether a
	// browser origin may use passkeys.
	Origin auth.OriginConfig
	Log    *slog.Logger
}

// The scopes of the derived keys, the old server's (legacy:
// server/internal/auth/service.go:173-179), so a token or a sealed TOTP secret
// of the old server still opens.
const (
	scopeJWT            = "jwt.signing.v1"
	scopeMFA            = "mfa.signing.v1"
	scopePasskey        = "passkey.signing.v1"
	scopeMedia          = "media.url.signing.v1"
	scopePasswordChange = "password.change.signing.v1"
	scopeCSRF           = "csrf.refresh.binding.v1"
	scopeMFAEncryption  = "mfa.encryption.v1"
)

// Service is the unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger

	jwtKey, mfaKey, passkeyKey, mediaKey, passwordChangeKey, csrfKey []byte
	box                                                              *statefs.Box

	limiter    *RateLimiter
	challenges *Challenges
	ceremonies *Ceremonies
	forwarded  *ForwardedNotices
}

// New returns the service. It refuses a configuration the old server refused:
// a limiter policy that is not positive, a passkey with no display name.
func New(cfg Config) (*Service, error) {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if strings.TrimSpace(cfg.Secret) == "" {
		return nil, errors.New("auth: the root secret is empty")
	}
	if cfg.Auth.Passkey.Enabled && strings.TrimSpace(cfg.Auth.Passkey.Name) == "" {
		return nil, errors.New("passkey display name is required")
	}
	box, err := statefs.NewBox(cfg.Secret, scopeMFAEncryption)
	if err != nil {
		return nil, fmt.Errorf("initialize mfa encryption: %w", err)
	}
	limiter, err := NewRateLimiter(cfg.Auth.RateLimit, log)
	if err != nil {
		return nil, err
	}
	challenges := NewChallenges(cfg.Auth.RateLimit.MaxEntries)
	return &Service{
		cfg: cfg, log: log, box: box,
		jwtKey:            statefs.DeriveScopedSecret(cfg.Secret, scopeJWT),
		mfaKey:            statefs.DeriveScopedSecret(cfg.Secret, scopeMFA),
		passkeyKey:        statefs.DeriveScopedSecret(cfg.Secret, scopePasskey),
		mediaKey:          statefs.DeriveScopedSecret(cfg.Secret, scopeMedia),
		passwordChangeKey: statefs.DeriveScopedSecret(cfg.Secret, scopePasswordChange),
		csrfKey:           statefs.DeriveScopedSecret(cfg.Secret, scopeCSRF),
		limiter:           limiter,
		challenges:        challenges,
		ceremonies:        NewCeremonies(challenges),
		forwarded:         NewForwardedNotices(log),
	}, nil
}

// Limiter is the unit's rate limiter, which the http package asks before an
// operation that is limited.
func (s *Service) Limiter() *RateLimiter { return s.limiter }

// RefreshTokenTTL is the lifetime of a refresh cookie.
func (s *Service) RefreshTokenTTL() time.Duration { return s.cfg.Auth.RefreshTokenTTL }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.cfg.Clock.Now() }

// Cleanup is a deadline that the end of a request does not withdraw: the
// revoke of a logout and the cookie installs whose failure must undo a session
// (amendment 132; legacy: server/internal/auth/service.go:474-477).
func (s *Service) Cleanup() wait.Deadline { return wait.Cleanup.Start(s.cfg.Clock) }

// NoteIgnoredForwarded tells the operator, once per peer, that the forwarded
// headers of a peer outside the trusted proxies were ignored, and how to
// trust it (ForwardedNotices).
func (s *Service) NoteIgnoredForwarded(peer netip.Addr, headers []string) {
	s.forwarded.Note(peer, headers)
}

// PasskeyAvailability is the origin policy's answer for a browser origin.
func (s *Service) PasskeyAvailability(browserOrigin string) (bool, auth.PasskeyUnavailableReason) {
	return auth.PasskeyAvailability(browserOrigin, s.cfg.Origin)
}

// randomHex is n random bytes as hex.
func randomHex(n int) (string, error) {
	b, err := randomBytes(n)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}
