package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"server/config"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/api/ratelimit"

	"go.uber.org/zap"
)

const (
	authRateScopeLoginOptions   = "login_options"
	authRateScopeLogin          = "login"
	authRateScopePasskeyOptions = "passkey_options"
	authRateScopePasskeyVerify  = "passkey_verify"
	authRateScopeMFAVerify      = "mfa_verify"
	authRateScopeRefresh        = "refresh"
	authRateScopeSecurityVerify = "security_verify"
)

// RateLimiter applies independent network and subject policies at the HTTP
// authentication boundary. Keys are hashed before entering the bounded stores.
// A nil RateLimiter admits every attempt.
type RateLimiter struct {
	network *ratelimit.Limiter
	subject *ratelimit.Limiter
	logger  *zap.Logger
	key     [32]byte
}

// NewRateLimiter constructs the authentication limiter from immutable
// runtime configuration.
func NewRateLimiter(cfg config.AuthRateLimitConfig, logger *zap.Logger) (*RateLimiter, error) {
	network, err := ratelimit.New(ratelimit.Policy{
		Attempts:   cfg.IPAttempts,
		Window:     cfg.Window,
		Lockout:    cfg.Lockout,
		MaxEntries: cfg.MaxEntries,
	})
	if err != nil {
		return nil, err
	}
	subject, err := ratelimit.New(ratelimit.Policy{
		Attempts:   cfg.SubjectAttempts,
		Window:     cfg.Window,
		Lockout:    cfg.Lockout,
		MaxEntries: cfg.MaxEntries,
	})
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	limiter := &RateLimiter{network: network, subject: subject, logger: logger}
	if _, err := rand.Read(limiter.key[:]); err != nil {
		return nil, fmt.Errorf("generate authentication rate-limit key: %w", err)
	}
	return limiter, nil
}

// allowNetwork admits one attempt of scope from the request's client
// address, or returns the auth/rate-limited Problem to answer with.
func (l *RateLimiter) allowNetwork(ctx context.Context, scope string) error {
	if l == nil {
		return nil
	}
	address := "unknown"
	if resolved, ok := httpx.RequestOrigin(ctx); ok && resolved.ClientIP.IsValid() {
		address = resolved.ClientIP.String()
	}
	key := l.digest(scope, "network", address)
	if decision := l.network.Allow(key); !decision.Allowed {
		return l.limited(ctx, scope, "network", key, decision.RetryAfter)
	}
	return nil
}

// allowUsername admits one attempt of scope for a username, compared without
// case or surrounding space.
func (l *RateLimiter) allowUsername(ctx context.Context, scope, username string) error {
	return l.allowSubject(ctx, scope, "username", normalizedUsername(username))
}

// allowCredential admits one attempt of scope for an opaque credential, such
// as a refresh token or an MFA challenge.
func (l *RateLimiter) allowCredential(ctx context.Context, scope, value string) error {
	return l.allowSubject(ctx, scope, "credential", strings.TrimSpace(value))
}

func (l *RateLimiter) allowSubject(ctx context.Context, scope, dimension, value string) error {
	if l == nil {
		return nil
	}
	key := l.digest(scope, dimension, value)
	if decision := l.subject.Allow(key); !decision.Allowed {
		return l.limited(ctx, scope, dimension, key, decision.RetryAfter)
	}
	return nil
}

// resetUsername and resetCredential forget the attempts of a subject that
// has just succeeded.
func (l *RateLimiter) resetUsername(scope, username string) {
	l.resetSubject(scope, "username", normalizedUsername(username))
}

func (l *RateLimiter) resetCredential(scope, value string) {
	l.resetSubject(scope, "credential", strings.TrimSpace(value))
}

func (l *RateLimiter) resetSubject(scope, dimension, value string) {
	if l == nil {
		return
	}
	l.subject.Reset(l.digest(scope, dimension, value))
}

func (l *RateLimiter) limited(ctx context.Context, scope, dimension, digest string, retryAfter time.Duration) error {
	seconds := int64((retryAfter + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	l.logger.Warn("authentication request rate limited",
		zap.String("operation", "auth.rate_limit"),
		zap.String("scope", scope),
		zap.String("dimension", dimension),
		zap.String("key_digest", digest),
		zap.Int64("retry_after_seconds", seconds),
	)
	return httpx.Fail(ctx, problem.NewRateLimited(errors.New("authentication rate limit exceeded"), seconds))
}

func normalizedUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func (l *RateLimiter) digest(scope, dimension, value string) string {
	digest := hmac.New(sha256.New, l.key[:])
	_, _ = digest.Write([]byte(scope + "\x00" + dimension + "\x00" + value))
	return hex.EncodeToString(digest.Sum(nil))
}
