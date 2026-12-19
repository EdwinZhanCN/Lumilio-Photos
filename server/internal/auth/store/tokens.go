package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/db"
)

// RefreshTokens is the only writer of refresh_tokens: machine
// refresh-token-session (DESIGN 5.4). A token is a row; a session is the set
// of rows that share a session_id (amendment 131).
type RefreshTokens struct{}

func tokenByValue(q db.Query, token string) (auth.TokenRow, bool, error) {
	r, err := selectRefreshToken(q, selectRefreshTokenParams{Token: token})
	if errors.Is(err, db.ErrNoRows) {
		return auth.TokenRow{}, false, nil
	}
	if err != nil {
		return auth.TokenRow{}, false, err
	}
	return auth.TokenRow{
		ID: r.TokenID, UserID: auth.UserID(r.UserID), SessionID: r.SessionID, ExpiresAt: r.ExpiresAt.Time,
		Revoked: r.IsRevoked == 1, AuthVersion: r.AuthVersion, Assurance: auth.Assurance(r.Assurance),
	}, true, nil
}

// Issue is a new session's first token.
type Issue struct {
	User        auth.UserID
	Token       string // 32 random bytes, hex
	TTL         time.Duration
	AuthVersion int64
	Assurance   auth.Assurance
}

// Issue inserts a new row in a new session: `(none)` x Issue (amendment
// 507), not a transition of an existing row.
func (RefreshTokens) Issue(p Issue) db.Write[auth.TokenRow] {
	return func(tx db.Tx) (auth.TokenRow, error) {
		return insertToken(tx, p, tx.NewID().String())
	}
}

// insertToken is `(none)` x Issue: the row is inserted in the state the cell
// names, and its state is derived again from the values bound to the insert
// (not read back), which must be that state (DESIGN 5.2 item 7, amendment 442).
func insertToken(tx db.Tx, p Issue, session string) (auth.TokenRow, error) {
	if !p.Assurance.Valid() {
		return auth.TokenRow{}, errors.New("auth: unknown assurance " + string(p.Assurance))
	}
	to, err := auth.DecideIssueToken()
	if err != nil {
		return auth.TokenRow{}, err
	}
	revoked, err := auth.TokenColumns(to)
	if err != nil {
		return auth.TokenRow{}, err
	}
	now := tx.Now()
	rid, err := insertRefreshToken(tx, insertRefreshTokenParams{
		UserID: int64(p.User), Token: p.Token, SessionID: session, ExpiresAt: db.TimeOf(now.Add(p.TTL)),
		CreatedAt: db.TimeOf(now), AuthVersion: p.AuthVersion, Assurance: string(p.Assurance), IsRevoked: b2i(revoked),
	})
	if err != nil {
		return auth.TokenRow{}, err
	}
	row := auth.TokenRow{ID: rid, UserID: p.User, SessionID: session, ExpiresAt: now.Add(p.TTL).UTC().Truncate(time.Microsecond),
		Revoked: revoked, AuthVersion: p.AuthVersion, Assurance: p.Assurance}
	if got := auth.TokenStateOf(row, now); got != to {
		return auth.TokenRow{}, fmt.Errorf("auth: refresh-token-session: (none) x Issue wrote a row that is %s, not %s", got, to)
	}
	return row, nil
}

// Revoke is `ReplacedByNewSession` (and RevokeUninstalledSession): the
// presented row alone is revoked, not its session, because the row the
// request just issued is of the same session. A token no row has (`(none)`)
// and a revoked row refuse with auth.ErrTokenNotFound, which the cells say is
// ignored: it reports false and no error.
func (RefreshTokens) Revoke(token string) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		row, found, err := tokenByValue(tx, token)
		if err != nil {
			return false, err
		}
		revoke, err := auth.DecideReplaced(found, row, tx.Now())
		if errors.Is(err, auth.ErrTokenNotFound) {
			return false, nil // the cell's refusal, ignored
		}
		if err != nil || !revoke {
			return false, err
		}
		return true, revokeToken(tx, revokeTokenParams{TokenID: row.ID})
	}
}

// RevokeAllForUser is the event `RevokeAllForUser`: every unrevoked row of the
// user is revoked. It changes nothing when there is none.
func (RefreshTokens) RevokeAllForUser(user auth.UserID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, revokeAll(tx, user) }
}

func revokeAll(tx db.Tx, user auth.UserID) error {
	return revokeAllTokens(tx, revokeAllTokensParams{UserID: int64(user)})
}

// Rotation is a refresh: the presented token and the successor's.
type Rotation struct {
	Presented string
	Next      string // 32 random bytes, hex
	TTL       time.Duration
}

// Rotated is the answer of a refresh. Plan.Outcome says what was written; it
// is the caller's to answer Plan.Err when it is not nil. A refusal is a
// result and not an error of the write, because the write has committed
// something (the revoked row, or the reuse revocation) that must not roll
// back.
type Rotated struct {
	Plan auth.RefreshPlan
	User auth.User
	// Next is the successor row, set only for RefreshRotate.
	Next auth.TokenRow
}

// Refresh is the event `Refresh` of one row, in one transaction (E191): it
// reads the presented row and its user, decides (auth.DecideRefresh), and
// then revokes the row and inserts its successor in the same session, or
// revokes the row and refuses, or, for a revoked row, revokes every unrevoked
// row of the user (reuse detection). A second refresh of the same cookie,
// concurrent or later, finds the row revoked and takes the reuse cell.
//
// TODO(port): U15 (amendment 132): the refresh keeps its request's deadline,
// so a reuse revocation whose client goes away while queued is withdrawn;
// the old server revoked on a cleanup context.
func (RefreshTokens) Refresh(p Rotation) db.Write[Rotated] {
	return func(tx db.Tx) (Rotated, error) {
		row, found, err := tokenByValue(tx, p.Presented)
		if err != nil {
			return Rotated{}, err
		}
		f := auth.RefreshFacts{Found: found, Row: row, Now: tx.Now()}
		if found {
			if f.User, f.UserFound, err = userByID(tx, row.UserID); err != nil {
				return Rotated{}, err
			}
		}
		plan, err := auth.DecideRefresh(f)
		if err != nil {
			return Rotated{}, err
		}
		out := Rotated{Plan: plan, User: f.User}
		switch plan.Outcome {
		case auth.RefreshUnknown:
		case auth.RefreshReuse:
			err = revokeAll(tx, row.UserID)
		case auth.RefreshRevokeRow:
			err = revokeRow(tx, row.ID, plan.To)
		case auth.RefreshRotate:
			if err = revokeRow(tx, row.ID, plan.To); err == nil {
				out.Next, err = insertToken(tx, Issue{User: row.UserID, Token: p.Next, TTL: p.TTL,
					AuthVersion: f.User.AuthVersion, Assurance: row.Assurance}, row.SessionID)
			}
		}
		return out, err
	}
}

// revokeRow writes the `-> revoked` of a Refresh cell: to is the state the
// decision read from Step.
func revokeRow(tx db.Tx, id int64, to auth.TokState) error {
	if to != auth.TokRevoked {
		return errors.New("auth: refresh-token-session: Refresh leads to " + string(to) + ", not revoked")
	}
	return revokeToken(tx, revokeTokenParams{TokenID: id})
}

// Ended is the answer of a logout.
type Ended struct {
	// Revoked is the number of rows the logout revoked.
	Revoked int64
	// Plan.Err is auth.ErrTokenNotFound for a token no row has, which the
	// caller ignores: the answer is 200 with the cookie cleared.
	Plan auth.LogoutPlan
}

// Logout is the event `Logout`: in one transaction, every unrevoked row of
// the presented row's session is revoked, whatever state the presented row is
// in, so a logout whose cookie a refresh has just rotated still ends the
// session (amendment 131, I-2). Its caller submits it on a deadline started
// from `Cleanup`, not on the request's (amendment 132): the store cannot
// choose that, the ops function does.
func (RefreshTokens) Logout(token string) db.Write[Ended] {
	return func(tx db.Tx) (Ended, error) {
		row, found, err := tokenByValue(tx, token)
		if err != nil {
			return Ended{}, err
		}
		plan, err := auth.DecideLogout(found, row, tx.Now())
		if err != nil {
			return Ended{}, err
		}
		if !plan.RevokeSession {
			return Ended{Plan: plan}, nil
		}
		n, err := revokeSession(tx, revokeSessionParams{SessionID: row.SessionID})
		if err != nil {
			return Ended{}, err
		}
		return Ended{Revoked: n, Plan: plan}, nil
	}
}

// ByToken reads the row of a token in any state, for the tests of a caller and
// for the CSRF check that needs only to know the row exists.
func (RefreshTokens) ByToken(token string) db.Read[TokenLookup] {
	return func(q db.Query) (TokenLookup, error) {
		r, found, err := tokenByValue(q, token)
		return TokenLookup{Row: r, Found: found}, err
	}
}

// TokenLookup is a token lookup that says whether there was a row.
type TokenLookup struct {
	Row   auth.TokenRow
	Found bool
}
