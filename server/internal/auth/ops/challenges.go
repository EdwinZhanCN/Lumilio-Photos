package ops

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/table"
)

// ErrChallengeSpent is a challenge token that a verification has already
// spent, or that another verification holds. The caller answers it as its own
// invalid-challenge refusal.
var ErrChallengeSpent = errors.New("auth: the challenge was already used")

// spent is the value of the cell: the ledger of the spent token ids and the
// ids a verification holds now (reserved, no session issued yet).
type spent struct {
	ledger auth.UsedLedger
	held   map[string]struct{}
}

// Challenges is the memory of the login MFA challenges and passkey challenges
// that a success has spent, in one cell (DESIGN 6.4, amendment 426): a signed
// token is single-use per successful verification. The capacity is the limit
// the old server put on each of its auth memories; a full ledger refuses
// rather than evict, since an evicted entry could be replayed. It is the
// writer of `login-challenge` (DESIGN 5.4); `passkey-ceremony`'s writer,
// Ceremonies, keeps its spent tokens in the same ledger, as DESIGN 6.4 has one
// ledger for both kinds.
type Challenges struct {
	book *cell.Cell[spent]
}

// NewChallenges makes an empty ledger of at most limit entries.
func NewChallenges(limit int) *Challenges {
	return &Challenges{book: cell.New(spent{ledger: *auth.NewUsedLedger(limit), held: map[string]struct{}{}})}
}

// spender is a machine whose verification spends a token of the ledger: the
// state of a token not spent (pending), the state once a success spent it
// (done), the column of a success and the column of a failure.
type spender[S, E comparable] struct {
	t       *table.Table[S, E]
	pending S
	done    S
	ok, bad E
}

// The two machines of the ledger.
var (
	loginSpender = spender[auth.ChalState, auth.ChalEvent]{
		t: auth.ChalTable, pending: auth.ChalMfaPending, done: auth.ChalSessionIssued,
		ok: auth.ChalMFAVerifyOk, bad: auth.ChalMFAVerifyBad,
	}
	passkeySpender = spender[auth.PkState, auth.PkEvent]{
		t: auth.PkTable, pending: auth.PkLoginChallenge, done: auth.PkCompleted,
		ok: auth.PkVerifyLoginOk, bad: auth.PkVerifyLoginBad,
	}
)

// The answers a reservation can meet in the cell; which one is decided by the
// ledger, and the error of each by Step, outside the cell body, which is a
// leaf (DESIGN 6.4).
const (
	reserved = iota
	spentBySuccess
	heldByAnother
	ledgerFull
	notTaken
)

type reservation struct {
	at    int
	retry time.Duration
}

// reserve is the success column of a token's verification, taken in one cell
// step before the transaction that checks the proof (DESIGN 6.4): a token a
// success has spent is `done`, whose cell refuses (challenge already used);
// from `pending` the cell's refusals are a token another verification holds
// and a full ledger (amendments 426, 508), tried in that order. The
// reservation itself is an operation of the ledger, not an outcome of the
// cell: the held token is still `pending` (release gives it back, commit
// keeps it spent), so the step read first is the one the success it makes
// room for would take, `pending` x ok `-> done`, and a reservation for a
// success the table does not take is never written. The step is read before
// the cell, since the table is a constant and the cell body cannot call it.
func reserve[S, E comparable](c *Challenges, m spender[S, E], id string, expires, now time.Time) error {
	step := takes(m.t, m.pending, m.ok, m.done)
	got := cell.Do(c.book, func(b *spent) reservation {
		_, held := b.held[id]
		switch {
		case b.ledger.Spent(id, now) && !held:
			return reservation{at: spentBySuccess}
		case b.ledger.Spent(id, now):
			return reservation{at: heldByAnother}
		case step != nil:
			return reservation{at: notTaken}
		case !b.ledger.Spend(id, expires, now):
			return reservation{at: ledgerFull, retry: b.ledger.RetryAfter(now)}
		}
		b.held[id] = struct{}{}
		return reservation{at: reserved}
	})
	switch got.at {
	case spentBySuccess:
		return refusedAs(m.t, m.done, m.ok, ErrChallengeSpent)
	case heldByAnother:
		return refusedAs(m.t, m.pending, m.ok, ErrChallengeSpent)
	case notTaken:
		return step
	case ledgerFull:
		full := problem.RateLimited(errors.New("too many challenges are being verified"), auth.RateDecision{RetryAfter: got.retry}.RetryAfterSeconds())
		return refusedAs(m.t, m.pending, m.ok, full)
	}
	return nil
}

// release is the failure column of a verification that holds its
// reservation: no session was issued, so the token is `pending` again and its
// id is forgotten (DESIGN 6.4). The step is taken before the cell, as the
// reservation's is.
func release[S, E comparable](c *Challenges, m spender[S, E], id string) error {
	if err := takes(m.t, m.pending, m.bad, m.pending); err != nil {
		return err
	}
	cell.Do(c.book, func(b *spent) struct{} {
		b.ledger.Release(id)
		delete(b.held, id)
		return struct{}{}
	})
	return nil
}

// commit ends the hold of a verification that issued its session: the
// success took the token to `done` (the step reserve read), and the ledger
// keeps its id spent until the token expires.
func commit(c *Challenges, id string) {
	cell.Do(c.book, func(b *spent) struct{} {
		delete(b.held, id)
		return struct{}{}
	})
}

// Reserve takes the id of a login MFA challenge for the verification about to
// run (`login-challenge` x MFAVerifyOk): refused as ErrChallengeSpent when it
// was spent or is held, as auth/rate-limited with the time until the earliest
// held entry expires when the ledger is full. Release gives it back when no
// session is issued, Commit keeps it spent when one is.
func (c *Challenges) Reserve(id string, expires, now time.Time) error {
	return reserve(c, loginSpender, id, expires, now)
}

// Release is `mfa_pending` x MFAVerifyBad: the challenge may be tried again.
func (c *Challenges) Release(id string) error { return release(c, loginSpender, id) }

// Commit keeps a reserved challenge spent: its session was issued.
func (c *Challenges) Commit(id string) { commit(c, id) }

// verified runs a verification under the reservation of a token: the hold is
// committed when f issues its session, released otherwise. A failure of the
// release is answered beside f's refusal.
func verified[T any](reserveErr error, rel func() error, com func(), f func() (T, error)) (T, error) {
	var zero T
	if reserveErr != nil {
		return zero, reserveErr
	}
	out, err := f()
	if err != nil {
		if rerr := rel(); rerr != nil {
			return zero, errors.Join(err, fmt.Errorf("release the challenge: %w", rerr))
		}
		return zero, err
	}
	com()
	return out, nil
}
