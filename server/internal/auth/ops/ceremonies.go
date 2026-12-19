package ops

import (
	"time"

	"lumilio.dev/server/internal/auth"
)

// Ceremonies is the writer of `passkey-ceremony` (DESIGN 5.4): the begins,
// whose token carries the ceremony, and the reservation of a login token
// before its verification. A token is stateless and signed; the only memory is
// the spent ids, kept in the ledger of Challenges, as DESIGN 6.4 has one
// ledger for MFA and passkey challenges.
type Ceremonies struct {
	spent *Challenges
}

// NewCeremonies is the writer over the ledger of spent challenges.
func NewCeremonies(spent *Challenges) *Ceremonies { return &Ceremonies{spent: spent} }

// BeginLogin is BeginLogin of a new token, stepped from idle
// (auth.DecidePasskeyBegin): nil, or the cell's ErrPasskeyNotConfigured.
func (*Ceremonies) BeginLogin(f auth.PasskeyBeginFacts) error {
	_, err := auth.DecidePasskeyBegin(f)
	return err
}

// BeginEnroll is BeginEnroll of a new token, stepped from idle
// (auth.DecidePasskeyEnrollBegin): nil, or the cell's refusals in its order.
func (*Ceremonies) BeginEnroll(f auth.PasskeyEnrollBeginFacts) error {
	_, err := auth.DecidePasskeyEnrollBegin(f)
	return err
}

// Reserve is `login_challenge` x VerifyLoginOk before the transaction
// (amendments 426, 508): the reservation, or the cell's refusals of a token a
// success spent, one another verification holds and a full ledger.
func (c *Ceremonies) Reserve(id string, expires, now time.Time) error {
	return reserve(c.spent, passkeySpender, id, expires, now)
}

// Release is `login_challenge` x VerifyLoginBad: no session was issued.
func (c *Ceremonies) Release(id string) error { return release(c.spent, passkeySpender, id) }

// Commit keeps a reserved token spent: its session was issued.
func (c *Ceremonies) Commit(id string) { commit(c.spent, id) }
