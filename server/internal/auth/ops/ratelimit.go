package ops

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/table"
)

// The scopes of the limited operations, the old server's names (legacy:
// server/internal/api/auth/ratelimit.go:17-24).
const (
	ScopeLoginOptions   = "login_options"
	ScopeLogin          = "login"
	ScopePasskeyOptions = "passkey_options"
	ScopePasskeyVerify  = "passkey_verify"
	ScopeMFAVerify      = "mfa_verify"
	ScopeRefresh        = "refresh"
	ScopeSecurityVerify = "security_verify"
	ScopeRegister       = "register"
)

// books is the value of the limiter's cell: the two books and the table
// every move of theirs is stepped through first (auth.RateTable; a test may
// hold the limiter to another).
type books struct {
	network, subject auth.RateBook
	table            *table.Table[auth.RateState, auth.RateEvent]
}

// RateLimiter applies independent network and subject policies at the
// authentication boundary: the machine auth-rate-limit-entry in two bounded
// books held by one cell (DESIGN 6.4). Keys are keyed hashes of the scope, the
// dimension and the value, so the books hold no username and no token.
type RateLimiter struct {
	books *cell.Cell[books]
	key   [32]byte
	log   *slog.Logger
}

// NewRateLimiter builds the limiter of the `[auth.rate_limit]` section. The
// key of the hashes is random per generation, as the old limiter's was per
// process.
func NewRateLimiter(cfg config.AuthRateLimitConfig, log *slog.Logger) (*RateLimiter, error) {
	network, err := auth.NewRateBook(auth.RatePolicy{Attempts: cfg.IPAttempts, Window: cfg.Window, Lockout: cfg.Lockout, MaxEntries: cfg.MaxEntries})
	if err != nil {
		return nil, err
	}
	subject, err := auth.NewRateBook(auth.RatePolicy{Attempts: cfg.SubjectAttempts, Window: cfg.Window, Lockout: cfg.Lockout, MaxEntries: cfg.MaxEntries})
	if err != nil {
		return nil, err
	}
	l := &RateLimiter{books: cell.New(books{network: *network, subject: *subject, table: auth.RateTable}), log: log}
	k, err := randomBytes(len(l.key))
	if err != nil {
		return nil, fmt.Errorf("generate authentication rate-limit key: %w", err)
	}
	copy(l.key[:], k)
	return l, nil
}

func (l *RateLimiter) digest(scope, dimension, value string) string {
	m := hmac.New(sha256.New, l.key[:])
	_, _ = m.Write([]byte(scope + "\x00" + dimension + "\x00" + value))
	return hex.EncodeToString(m.Sum(nil))
}

// AllowNetwork admits one attempt of scope from the client address, or answers
// the auth/rate-limited refusal. An unresolved address is "unknown".
func (l *RateLimiter) AllowNetwork(now time.Time, scope string, client netip.Addr) error {
	address := "unknown"
	if client.IsValid() {
		address = client.String()
	}
	key := l.digest(scope, "network", address)
	m := cell.Do(l.books, func(b *books) rateMove {
		c := b.network.Plan(key, now)
		if err := c.Takes(b.table); err != nil {
			return rateMove{err: err}
		}
		b.network.Apply(c)
		return rateMove{decision: c.Decision}
	})
	return l.limited(scope, "network", key, m)
}

// AllowUsername admits one attempt of scope for a username, compared without
// case or surrounding space.
func (l *RateLimiter) AllowUsername(now time.Time, scope, username string) error {
	return l.allowSubject(now, scope, "username", strings.ToLower(strings.TrimSpace(username)))
}

// AllowCredential admits one attempt of scope for an opaque credential: a
// refresh token, a challenge, a user.
func (l *RateLimiter) AllowCredential(now time.Time, scope, value string) error {
	return l.allowSubject(now, scope, "credential", strings.TrimSpace(value))
}

func (l *RateLimiter) allowSubject(now time.Time, scope, dimension, value string) error {
	key := l.digest(scope, dimension, value)
	m := cell.Do(l.books, func(b *books) rateMove {
		c := b.subject.Plan(key, now)
		if err := c.Takes(b.table); err != nil {
			return rateMove{err: err}
		}
		b.subject.Apply(c)
		return rateMove{decision: c.Decision}
	})
	return l.limited(scope, dimension, key, m)
}

// ResetUsername and ResetCredential forget the attempts of a subject that has
// just succeeded.
func (l *RateLimiter) ResetUsername(scope, username string) {
	l.resetSubject(scope, "username", strings.ToLower(strings.TrimSpace(username)))
}

func (l *RateLimiter) ResetCredential(scope, value string) {
	l.resetSubject(scope, "credential", strings.TrimSpace(value))
}

func (l *RateLimiter) resetSubject(scope, dimension, value string) {
	key := l.digest(scope, dimension, value)
	err := cell.Do(l.books, func(b *books) error {
		if err := resetSteps[b.subject.State(key)]; err != nil {
			return err
		}
		b.subject.Reset(key)
		return nil
	})
	if err != nil {
		// Every row of Reset leads to absent; a refusal is a table that
		// changed under the code, logged rather than answered, since the
		// success it follows has already been answered.
		l.log.Error("authentication rate limit reset refused", "operation", "auth.rate_limit", "scope", scope, "dimension", dimension, "key_digest", key, "error", err)
	}
}

// resetSteps is the step of Reset from each state of auth-rate-limit-entry to
// absent, taken once: a cell body cannot call this package's takes, so it reads the
// step of the state it finds here before it forgets the entry.
var resetSteps = stepsTo(auth.RateTable, auth.RateReset, auth.RateAbsent)

// stepsTo is takes(t, s, event, to) for every state s of t.
func stepsTo[S, E comparable](t *table.Table[S, E], event E, to S) map[S]error {
	m := map[S]error{}
	for _, s := range t.States() {
		m[s] = takes(t, s, event, to)
	}
	return m
}

// rateMove is one call of a book: its decision, or the error of the step
// that refused one of its moves. The book plans the call without changing
// itself (the key's own move and the PruneOrEvict move of every entry a new
// key drops); each move is stepped through the table, and only when every
// cell names its target is the plan applied (DESIGN 5.3). A refused move
// leaves the book as it was and answers the table's error, so no transition
// a cell does not name admits an attempt.
type rateMove struct {
	decision auth.RateDecision
	err      error
}

func (l *RateLimiter) limited(scope, dimension, digest string, m rateMove) error {
	if m.err != nil {
		return fmt.Errorf("authentication rate limit: %w", m.err)
	}
	d := m.decision
	if d.Allowed {
		return nil
	}
	seconds := d.RetryAfterSeconds()
	l.log.Warn("authentication request rate limited",
		"operation", "auth.rate_limit", "scope", scope, "dimension", dimension,
		"key_digest", digest, "retry_after_seconds", seconds)
	return problem.RateLimited(errors.New("authentication rate limit exceeded"), seconds)
}
