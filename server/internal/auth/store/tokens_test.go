package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
)

var tokens store.RefreshTokens

func rotate(t *testing.T, d *catalogtest.DB, presented, next string) store.Rotated {
	t.Helper()
	return write(t, d, tokens.Refresh(store.Rotation{Presented: presented, Next: next, TTL: ttl}))
}

func TestIssueMakesANewSession(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	a := issue(t, d, u, "a")
	b := issue(t, d, u, "b")
	if a.SessionID == b.SessionID || a.SessionID == "" || a.UserID != u.ID || a.Revoked || !a.ExpiresAt.Equal(epoch.Add(ttl)) {
		t.Fatalf("%+v %+v", a, b)
	}
	if auth.TokenStateOf(a, epoch) != auth.TokActive {
		t.Fatal("a new row is active")
	}
	if _, err := catalogtest.Write(t, d, tokens.Issue(store.Issue{User: u.ID, Token: "c", TTL: ttl, Assurance: "bogus"})); err == nil {
		t.Fatal("assurance is one of three")
	}
	if _, err := catalogtest.Write(t, d, tokens.Issue(store.Issue{User: u.ID, Token: "a", TTL: ttl, Assurance: auth.AssurancePassword})); err == nil {
		t.Fatal("a token is unique")
	}
}

func TestRefreshRotates(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	first := write(t, d, tokens.Issue(store.Issue{User: u.ID, Token: "t1", TTL: ttl, AuthVersion: u.AuthVersion, Assurance: auth.AssuranceMFA}))
	d.SetNow(epoch.Add(time.Hour))
	got := rotate(t, d, "t1", "t2")
	if got.Plan.Outcome != auth.RefreshRotate || got.Plan.Err != nil || got.Next.SessionID != first.SessionID || got.Next.Assurance != auth.AssuranceMFA {
		t.Fatalf("%+v", got)
	}
	if !revoked(t, d, "t1") || revoked(t, d, "t2") {
		t.Fatal("the presented row is revoked and the successor is active")
	}
	if !got.Next.ExpiresAt.Equal(epoch.Add(time.Hour + ttl)) {
		t.Fatalf("the successor's life starts at the rotation: %v", got.Next.ExpiresAt)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens WHERE is_revoked = 0"); n != 1 {
		t.Fatalf("one live row per session, got %d", n)
	}
}

func TestRefreshRefusals(t *testing.T) {
	type setup func(t *testing.T, d *catalogtest.DB, u auth.User)
	cases := []struct {
		name    string
		setup   setup
		now     time.Duration
		outcome auth.RefreshOutcome
		err     error
		live    int64 // unrevoked rows of the user afterwards
	}{
		{"unknown token", nil, 0, auth.RefreshUnknown, auth.ErrTokenNotFound, 2},
		{"expired row", nil, ttl + time.Second, auth.RefreshRevokeRow, auth.ErrExpiredToken, 1},
		{"disabled user", func(t *testing.T, d *catalogtest.DB, u auth.User) {
			off := false
			write(t, d, users.AdminUpdate(1, u.ID, auth.UserEdit{IsActive: &off}))
		}, 0, auth.RefreshRevokeRow, auth.ErrUserNotFound, 1},
		{"password change pending", func(t *testing.T, d *catalogtest.DB, u auth.User) {
			// a reset revokes every row, so issue the row being refreshed after it
			write(t, d, users.ResetAccess(1, u.ID, "temp"))
			issue(t, d, u, "pending")
		}, 0, auth.RefreshRevokeRow, auth.ErrPasswordChangeRequired, 0},
		{"revoked row is reuse", func(t *testing.T, d *catalogtest.DB, u auth.User) {
			write(t, d, tokens.Revoke("t1"))
		}, 0, auth.RefreshReuse, auth.ErrInvalidToken, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := open(t)
			register(t, d, "admin")
			u := register(t, d, "bob")
			issue(t, d, u, "t1")
			issue(t, d, u, "other-browser")
			if c.setup != nil {
				c.setup(t, d, u)
			}
			d.SetNow(epoch.Add(c.now))
			presented := "t1"
			switch c.name {
			case "unknown token":
				presented = "nope"
			case "password change pending":
				presented = "pending"
			}
			got := rotate(t, d, presented, "next")
			if got.Plan.Outcome != c.outcome || !errors.Is(got.Plan.Err, c.err) {
				t.Fatalf("%+v", got.Plan)
			}
			if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens WHERE user_id = ?1 AND is_revoked = 0 AND token <> 'next'", int64(u.ID)); n != c.live {
				t.Fatalf("live rows of the user = %d, want %d", n, c.live)
			}
			if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens WHERE token = 'next'"); n != 0 {
				t.Fatal("a refused refresh issues nothing")
			}
		})
	}
}

func TestRefreshWithStaleAuthVersionRevokesTheRow(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "t1")
	// Move the user's version without revoking, as no store function does:
	// the guard is defence in depth (TLA model, reading 7).
	if _, err := catalogtest.Write(t, d, func(tx db.Tx) (int64, error) {
		_, err := tx.Exec("UPDATE users SET auth_version = auth_version + 1 WHERE user_id = ?1", int64(u.ID))
		return 0, err
	}); err != nil {
		t.Fatal(err)
	}
	got := rotate(t, d, "t1", "t2")
	if got.Plan.Outcome != auth.RefreshRevokeRow || !errors.Is(got.Plan.Err, auth.ErrInvalidToken) || !revoked(t, d, "t1") {
		t.Fatalf("%+v", got.Plan)
	}
}

// A concurrent duplicate refresh is reuse for the loser (E191): the second
// presentation of a cookie finds it revoked, and every row of the user,
// the winner's successor included, ends.
func TestRefreshOfARotatedCookieIsReuse(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "t1")
	issue(t, d, u, "bystander")
	rotate(t, d, "t1", "t2")
	got := rotate(t, d, "t1", "t3")
	if got.Plan.Outcome != auth.RefreshReuse || !errors.Is(got.Plan.Err, auth.ErrInvalidToken) {
		t.Fatalf("%+v", got.Plan)
	}
	if !revoked(t, d, "t2") || !revoked(t, d, "bystander") {
		t.Fatal("reuse detection ends every session of the user")
	}
	if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens"); n != 3 {
		t.Fatalf("rows are never deleted: %d", n)
	}
}

// Amendment 131, I-2: a logout whose cookie a refresh has just rotated still
// ends the session, and does not end another browser's.
func TestLogoutEndsTheWholeSession(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "t1")
	issue(t, d, u, "other-browser")
	rotate(t, d, "t1", "t2")
	got := write(t, d, tokens.Logout("t1")) // the cookie jar still held t1
	if got.Plan.Err != nil || got.Revoked != 1 || !revoked(t, d, "t2") {
		t.Fatalf("%+v", got)
	}
	if revoked(t, d, "other-browser") {
		t.Fatal("a logout ends one browser session, not the user's others")
	}
	again := write(t, d, tokens.Logout("t2"))
	if again.Plan.Err != nil || again.Revoked != 0 {
		t.Fatalf("logout again is still an answer, with nothing left to revoke: %+v", again)
	}
	none := write(t, d, tokens.Logout("never-issued"))
	if !errors.Is(none.Plan.Err, auth.ErrTokenNotFound) || none.Revoked != 0 {
		t.Fatalf("%+v", none)
	}
}

func TestLogoutOfAnExpiredRow(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "t1")
	d.SetNow(epoch.Add(2 * ttl))
	if got := write(t, d, tokens.Logout("t1")); got.Revoked != 1 || !revoked(t, d, "t1") {
		t.Fatalf("an expired row is still revoked by a logout: %+v", got)
	}
}

func TestRevokeOneRowAndAll(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	issue(t, d, u, "t1")
	rotate(t, d, "t1", "t2")
	if write(t, d, tokens.Revoke("t1")) || write(t, d, tokens.Revoke("nope")) {
		t.Fatal("a revoked or unknown replaced cookie is ignored")
	}
	if !write(t, d, tokens.Revoke("t2")) || !revoked(t, d, "t2") {
		t.Fatal("the replaced cookie's row is revoked")
	}
	issue(t, d, u, "a")
	issue(t, d, u, "b")
	write(t, d, tokens.RevokeAllForUser(u.ID))
	if n := count(t, d, "SELECT COUNT(*) FROM refresh_tokens WHERE is_revoked = 0"); n != 0 {
		t.Fatalf("%d live rows", n)
	}
	write(t, d, tokens.RevokeAllForUser(u.ID)) // no row: no change, no error
}

// Over any sequence of refreshes, logouts and revokes of two browsers, a
// session never has two live rows (OneLivePerFamily) and a logout leaves
// none (NoLiveRowAfterLogout).
func TestSessionInvariantsOverSequences(t *testing.T) {
	d := open(t)
	u := register(t, d, "alex")
	jar := map[string]string{"b1": "", "b2": ""}
	n := 0
	fresh := func() string { n++; return fmt.Sprintf("tok%d", n) }
	for _, b := range []string{"b1", "b2"} {
		jar[b] = fresh()
		issue(t, d, u, jar[b])
	}
	steps := []struct{ who, op string }{
		{"b1", "refresh"}, {"b2", "refresh"}, {"b1", "refresh"}, {"b1", "logout"}, {"b2", "refresh"},
		{"b2", "logout"}, {"b2", "refresh"},
	}
	for i, s := range steps {
		cookie := jar[s.who]
		switch s.op {
		case "refresh":
			next := fresh()
			if got := rotate(t, d, cookie, next); got.Plan.Outcome == auth.RefreshRotate {
				jar[s.who] = next
			}
		case "logout":
			write(t, d, tokens.Logout(cookie))
			for _, sid := range liveSessions(t, d) {
				if sid == sessionOf(t, d, cookie) {
					t.Fatalf("step %d: a live row of the logged-out session", i)
				}
			}
		}
		seen := map[string]bool{}
		for _, sid := range liveSessions(t, d) {
			if seen[sid] {
				t.Fatalf("step %d: two live rows in session %s", i, sid)
			}
			seen[sid] = true
		}
	}
}

func liveSessions(t *testing.T, d *catalogtest.DB) []string {
	t.Helper()
	return read(t, d, func(q db.Query) ([]string, error) {
		rows := q.Rows("SELECT session_id FROM refresh_tokens WHERE is_revoked = 0")
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, rows.Err()
	})
}

func sessionOf(t *testing.T, d *catalogtest.DB, token string) string {
	t.Helper()
	return read(t, d, tokens.ByToken(token)).Row.SessionID
}
