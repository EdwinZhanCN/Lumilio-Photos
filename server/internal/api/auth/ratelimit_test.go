package auth

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"server/config"
	"server/internal/api/httporigin"
	"server/internal/api/httpx"

	"github.com/danielgtaylor/huma/v2"
)

func TestRateLimiterAnswersRetryAfterAndRecoversAfterReset(t *testing.T) {
	limiter, err := NewRateLimiter(config.AuthRateLimitConfig{
		IPAttempts:      100,
		SubjectAttempts: 1,
		Window:          time.Minute,
		Lockout:         time.Minute,
		MaxEntries:      10,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := limiter.allowUsername(ctx, authRateScopeLogin, " ExampleUser "); err != nil {
		t.Fatalf("first attempt was denied: %v", err)
	}
	err = limiter.allowUsername(ctx, authRateScopeLogin, "exampleuser")
	var statusErr huma.StatusError
	if !errors.As(err, &statusErr) || statusErr.GetStatus() != http.StatusTooManyRequests {
		t.Fatalf("second attempt = %v, want 429", err)
	}
	var headersErr huma.HeadersError
	if !errors.As(err, &headersErr) || headersErr.GetHeaders().Get("Retry-After") != "60" {
		t.Fatalf("Retry-After of %v is not 60", err)
	}

	limiter.resetUsername(authRateScopeLogin, "EXAMPLEUSER")
	if err := limiter.allowUsername(ctx, authRateScopeLogin, "exampleuser"); err != nil {
		t.Fatalf("attempt after reset was denied: %v", err)
	}
}

func TestRateLimiterKeysTheResolvedClientAddress(t *testing.T) {
	limiter, err := NewRateLimiter(config.AuthRateLimitConfig{
		IPAttempts:      1,
		SubjectAttempts: 1,
		Window:          time.Minute,
		Lockout:         time.Minute,
		MaxEntries:      10,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	from := func(address string) context.Context {
		return httpx.WithRequestOrigin(context.Background(), httporigin.RequestContext{
			PeerIP:   netip.MustParseAddr("127.0.0.1"),
			ClientIP: netip.MustParseAddr(address),
		})
	}
	if err := limiter.allowNetwork(from("203.0.113.42"), authRateScopeLogin); err != nil {
		t.Fatal(err)
	}
	if err := limiter.allowNetwork(from("203.0.113.43"), authRateScopeLogin); err != nil {
		t.Fatalf("another client address shared the budget: %v", err)
	}
	if err := limiter.allowNetwork(from("203.0.113.42"), authRateScopeLogin); err == nil {
		t.Fatal("the same client address was allowed twice")
	}
}

func TestNilRateLimiterAdmitsEveryAttempt(t *testing.T) {
	var limiter *RateLimiter
	if err := limiter.allowNetwork(context.Background(), authRateScopeLogin); err != nil {
		t.Fatal(err)
	}
	limiter.resetCredential(authRateScopeRefresh, "token")
}

func TestRateKeyDoesNotContainSensitiveValue(t *testing.T) {
	const secret = "sensitive-refresh-token"
	limiter, err := NewRateLimiter(config.AuthRateLimitConfig{
		IPAttempts:      1,
		SubjectAttempts: 1,
		Window:          time.Minute,
		Lockout:         time.Minute,
		MaxEntries:      1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	key := limiter.digest(authRateScopeRefresh, "credential", secret)
	if key == secret || len(key) != 64 {
		t.Fatalf("unexpected key = %q", key)
	}
}

func TestRateKeysCannotBeCorrelatedAcrossProcesses(t *testing.T) {
	cfg := config.AuthRateLimitConfig{
		IPAttempts:      1,
		SubjectAttempts: 1,
		Window:          time.Minute,
		Lockout:         time.Minute,
		MaxEntries:      1,
	}
	first, err := NewRateLimiter(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewRateLimiter(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.digest(authRateScopeLogin, "username", "exampleuser") == second.digest(authRateScopeLogin, "username", "exampleuser") {
		t.Fatal("independent limiter instances produced a correlatable subject key")
	}
}
