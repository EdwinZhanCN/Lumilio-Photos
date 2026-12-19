package auth

import "time"

// UsedLedger remembers the challenge tokens (login-challenge MFA tokens and
// passkey-ceremony tokens) that a success has spent, until each would have
// expired anyway. It is what makes "a challenge is single-use per successful
// verification" true of a stateless signed token: the accepted open items of
// `login-challenge` (session_issued x MFAVerifyOk) and `passkey-ceremony`
// (completed x VerifyLoginOk). A pure value like RateBook; its one holder
// keeps it in a cell.Cell (DESIGN 6.4).
type UsedLedger struct {
	max  int
	used map[string]time.Time // token id -> the instant it expires
}

// NewUsedLedger builds an empty ledger that holds at most limit tokens.
func NewUsedLedger(limit int) *UsedLedger {
	if limit <= 0 {
		limit = 1
	}
	return &UsedLedger{max: limit, used: make(map[string]time.Time)}
}

// Len is the number of tokens the ledger remembers.
func (l *UsedLedger) Len() int { return len(l.used) }

// Spent reports whether id was spent and has not yet expired.
func (l *UsedLedger) Spent(id string, now time.Time) bool {
	exp, ok := l.used[id]
	return ok && now.Before(exp)
}

// Spend records id as used until expires. It reports false, recording
// nothing, when id was already spent, or when the ledger is full of tokens
// that have not expired.
//
// The bound is the capacity given to NewUsedLedger (config Auth.RateLimit
// MaxEntries); a full ledger fails closed, since evicting an unexpired token
// would let it be replayed. The caller answers `auth/rate-limited` with
// RetryAfter (DESIGN 6.4, amendment 426).
func (l *UsedLedger) Spend(id string, expires, now time.Time) bool {
	if l.Spent(id, now) {
		return false
	}
	for k, exp := range l.used {
		if !now.Before(exp) {
			delete(l.used, k)
		}
	}
	if len(l.used) >= l.max {
		return false
	}
	l.used[id] = expires
	return true
}

// Release forgets id: the reservation Spend took is given back when no
// session was issued.
func (l *UsedLedger) Release(id string) { delete(l.used, id) }

// RetryAfter is the time until the earliest held entry that has not expired
// does; zero when none is held.
func (l *UsedLedger) RetryAfter(now time.Time) time.Duration {
	var earliest time.Duration
	for _, exp := range l.used {
		if d := exp.Sub(now); d > 0 && (earliest == 0 || d < earliest) {
			earliest = d
		}
	}
	return earliest
}
