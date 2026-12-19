package auth

import (
	"errors"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

var t0 = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func activeUser() User {
	return User{ID: 7, Username: "alex", Role: RoleUser, IsActive: true, AuthVersion: 3}
}

func liveRow() TokenRow {
	return TokenRow{ID: 1, UserID: 7, SessionID: "s1", ExpiresAt: t0.Add(time.Hour), AuthVersion: 3, Assurance: AssurancePassword}
}

func TestTokenStateOf(t *testing.T) {
	row := liveRow()
	if TokenStateOf(row, t0) != TokActive {
		t.Error("a row before its expiry is active")
	}
	if TokenStateOf(row, row.ExpiresAt) != TokActive {
		t.Error("a row at its expiry is still active: only After counts")
	}
	if TokenStateOf(row, row.ExpiresAt.Add(time.Nanosecond)) != TokExpired {
		t.Error("a row past its expiry is expired")
	}
	row.Revoked = true
	if TokenStateOf(row, row.ExpiresAt.Add(time.Hour)) != TokRevoked {
		t.Error("revoked wins over expired")
	}
}

// Every guard of Refresh, in the order of service.go:304-377.
func TestDecideRefresh(t *testing.T) {
	type mod func(*RefreshFacts)
	cases := []struct {
		name string
		mod  mod
		want RefreshOutcome
		err  error
		from TokState
	}{
		{"unknown token", func(f *RefreshFacts) { f.Found = false }, RefreshUnknown, ErrTokenNotFound, TokNone},
		{"active row, eligible user", func(f *RefreshFacts) {}, RefreshRotate, nil, TokActive},
		{"revoked row is reuse", func(f *RefreshFacts) { f.Row.Revoked = true }, RefreshReuse, ErrInvalidToken, TokRevoked},
		{"revoked and expired is still reuse", func(f *RefreshFacts) { f.Row.Revoked = true; f.Row.ExpiresAt = t0.Add(-time.Hour) }, RefreshReuse, ErrInvalidToken, TokRevoked},
		{"expired row", func(f *RefreshFacts) { f.Row.ExpiresAt = t0.Add(-time.Second) }, RefreshRevokeRow, ErrExpiredToken, TokExpired},
		{"inactive user", func(f *RefreshFacts) { f.User.IsActive = false }, RefreshRevokeRow, ErrUserNotFound, TokActive},
		{"user missing", func(f *RefreshFacts) { f.UserFound = false }, RefreshRevokeRow, ErrUserNotFound, TokActive},
		{"password change pending", func(f *RefreshFacts) { f.User.PasswordChangeRequired = true }, RefreshRevokeRow, ErrPasswordChangeRequired, TokActive},
		{"stale auth_version", func(f *RefreshFacts) { f.User.AuthVersion = 4 }, RefreshRevokeRow, ErrInvalidToken, TokActive},
		{"expired beats inactive", func(f *RefreshFacts) { f.Row.ExpiresAt = t0.Add(-time.Second); f.User.IsActive = false }, RefreshRevokeRow, ErrExpiredToken, TokExpired},
	}
	for _, c := range cases {
		f := RefreshFacts{Found: true, Row: liveRow(), UserFound: true, User: activeUser(), Now: t0}
		c.mod(&f)
		got, err := DecideRefresh(f)
		if err != nil || got.Outcome != c.want || !errors.Is(got.Err, c.err) || got.From != c.from {
			t.Errorf("%s: %+v, %v", c.name, got, err)
		}
	}
	// A token no row has is the refusal of `(none)` x Refresh (amendment 507).
	got, _ := DecideRefresh(RefreshFacts{Now: t0})
	fromCell(t, got.Err, ErrTokenNotFound, "refresh-token-session", "(none)", "Refresh")
}

// refresh-token-session: every Refresh that finds a row leads to revoked, and
// a rotation happens only from an active row (RotateOnlyEligible). A session
// is never left with two usable rows: the plans that revoke the presented row
// are exactly the cells that say `-> revoked`.
func TestDecideRefreshFollowsTheTable(t *testing.T) {
	prop := func(revoked bool, expOff int16, active, flag bool, rowVer, userVer uint8) bool {
		f := RefreshFacts{
			Found: true, UserFound: true, Now: t0,
			Row:  TokenRow{Revoked: revoked, ExpiresAt: t0.Add(time.Duration(expOff) * time.Minute), AuthVersion: int64(rowVer % 3)},
			User: User{IsActive: active, PasswordChangeRequired: flag, AuthVersion: int64(userVer % 3)},
		}
		plan, err := DecideRefresh(f)
		if err != nil || plan.To != TokRevoked {
			return false
		}
		if plan.From != TokenStateOf(f.Row, t0) {
			return false
		}
		if !allows(TokTable, plan.From, TokRefresh, TokRevoked) {
			return false
		}
		if plan.Outcome == RefreshRotate {
			return plan.From == TokActive && active && !flag && rowVer%3 == userVer%3 && plan.Err == nil
		}
		return plan.Err != nil
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 2000}); err != nil {
		t.Fatal(err)
	}
}

func TestDecideLogoutAndReplaced(t *testing.T) {
	row := liveRow()
	for _, r := range []TokenRow{row, {Revoked: true}, {ExpiresAt: t0.Add(-time.Hour)}} {
		if p, err := DecideLogout(true, r, t0); err != nil || !p.RevokeSession || p.Err != nil {
			t.Errorf("a known token ends its whole session, whatever its state: %+v %v", p, err)
		}
	}
	p, err := DecideLogout(false, TokenRow{}, t0)
	if err != nil || p.RevokeSession {
		t.Errorf("an unknown token only clears the cookie: %+v %v", p, err)
	}
	fromCell(t, p.Err, ErrTokenNotFound, "refresh-token-session", "(none)", "Logout")

	for _, r := range []TokenRow{row, {ExpiresAt: t0.Add(-time.Hour)}} {
		if revoke, err := DecideReplaced(true, r, t0); !revoke || err != nil {
			t.Errorf("the replaced cookie's row is revoked: %v", err)
		}
	}
	revoked := row
	revoked.Revoked = true
	revoke, err := DecideReplaced(true, revoked, t0)
	if revoke {
		t.Error("a revoked replaced cookie is ignored")
	}
	fromCell(t, err, ErrTokenNotFound, "refresh-token-session", "revoked", "ReplacedByNewSession")
	revoke, err = DecideReplaced(false, TokenRow{}, t0)
	if revoke {
		t.Error("an unknown replaced cookie is ignored")
	}
	fromCell(t, err, ErrTokenNotFound, "refresh-token-session", "(none)", "ReplacedByNewSession")
}

// Issue is stepped from `(none)` (amendment 507): the new row is active, and
// is_revoked is written from that state.
func TestDecideIssueToken(t *testing.T) {
	s, err := DecideIssueToken()
	if err != nil || s != TokActive {
		t.Fatalf("issue = %q, %v", s, err)
	}
	if revoked, err := TokenColumns(s); err != nil || revoked {
		t.Errorf("active is written unrevoked: %v %v", revoked, err)
	}
	if _, err := TokenColumns(TokExpired); err == nil {
		t.Error("expired is derived, never written")
	}
	if _, err := TokenColumns(TokNone); err == nil {
		t.Error("(none) is no row")
	}
}

// fromCell holds an error to a refusal of a cell: sentinel joined with the
// *table.Refusal Step gives the cell (state, event) of machine.
func fromCell(t *testing.T, err, sentinel error, machine, state, event string) {
	t.Helper()
	var r *table.Refusal
	if !errors.Is(err, sentinel) || !errors.As(err, &r) || r.Machine != machine || r.State != state || r.Event != event {
		t.Errorf("err = %v, want %v from %s %s x %s", err, sentinel, machine, state, event)
	}
}

func TestAssurance(t *testing.T) {
	for _, a := range []Assurance{AssurancePassword, AssuranceMFA, AssurancePasskey} {
		if !a.Valid() {
			t.Errorf("%s", a)
		}
	}
	if Assurance("x").Valid() || Assurance("").Valid() {
		t.Error("only the three stored values")
	}
}
