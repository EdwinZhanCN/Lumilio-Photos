package ops

import (
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/table"
)

func TestTakesFollowsTheCell(t *testing.T) {
	if err := takes(auth.ChalTable, auth.ChalMfaPending, auth.ChalMFAVerifyOk, auth.ChalSessionIssued); err != nil {
		t.Fatalf("a named outcome: %v", err)
	}
	var ref *table.Refusal
	if err := takes(auth.ChalTable, auth.ChalSessionIssued, auth.ChalMFAVerifyOk, auth.ChalSessionIssued); !errors.As(err, &ref) {
		t.Fatalf("a refusing cell: %v", err)
	}
	err := takes(auth.ChalTable, auth.ChalMfaPending, auth.ChalMFAVerifyOk, auth.ChalAnonymous)
	if err == nil || errors.As(err, &ref) {
		t.Fatalf("an outcome the cell does not name: %v", err)
	}
}

func TestRefusedAsNeedsARefusingCell(t *testing.T) {
	as := errors.New("as")
	err := refusedAs(auth.ChalTable, auth.ChalSessionIssued, auth.ChalMFAVerifyOk, as)
	var ref *table.Refusal
	if !errors.Is(err, as) || !errors.As(err, &ref) {
		t.Fatalf("a refusing cell: %v", err)
	}
	err = refusedAs(auth.ChalTable, auth.ChalAnonymous, auth.ChalPasswordOkPlain, as)
	if err == nil || errors.Is(err, as) {
		t.Fatalf("a cell that does not refuse: %v", err)
	}
}

func TestSignCountRegression(t *testing.T) {
	cred := func(stored uint32) *webauthn.Credential {
		c := &webauthn.Credential{Authenticator: webauthn.Authenticator{SignCount: stored}}
		return c
	}
	for _, tc := range []struct {
		name             string
		stored, reported uint32
		want             bool
	}{
		{"moves forward", 4, 5, false},
		{"both zero", 0, 0, false},
		{"equal non-zero", 5, 5, false},
		{"lower", 5, 3, true},
		{"reset to zero", 5, 0, true},
	} {
		c := cred(tc.stored)
		c.Authenticator.UpdateCounter(tc.reported)
		if got := signCountRegressed(c, tc.reported); got != tc.want {
			t.Errorf("%s: regressed = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// rateTableWith is auth.RateTable with the cell of (from, event) replaced:
// the table of a test that holds the limiter to the cell it reads.
func rateTableWith(c table.Cell[auth.RateState, auth.RateEvent]) *table.Table[auth.RateState, auth.RateEvent] {
	t := auth.RateTable
	var cells []table.Cell[auth.RateState, auth.RateEvent]
	for _, s := range t.States() {
		for _, e := range t.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outcomes, refusal := t.Step(s, e)
			var to []auth.RateState
			for _, o := range outcomes {
				to = append(to, o.State)
			}
			var ref *table.Refusal
			switch {
			case errors.As(refusal, &ref) && len(to) == 0:
				cells = append(cells, table.Refuse[auth.RateState, auth.RateEvent](s, e, ref.Reason))
			case errors.As(refusal, &ref):
				cells = append(cells, table.Go(s, e, to...).OrRefuse(ref.Reason))
			default:
				cells = append(cells, table.Go(s, e, to...))
			}
		}
	}
	return table.New("auth-rate-limit-entry", t.States(), t.Events(), cells...)
}

var t0 = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func testLimiter(t *testing.T, maxEntries int, tbl *table.Table[auth.RateState, auth.RateEvent]) *RateLimiter {
	t.Helper()
	l, err := NewRateLimiter(config.AuthRateLimitConfig{IPAttempts: 2, SubjectAttempts: 2, Window: time.Minute, Lockout: time.Minute, MaxEntries: maxEntries}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	cell.Do(l.books, func(b *books) struct{} {
		b.table = tbl
		return struct{}{}
	})
	return l
}

func (l *RateLimiter) subjectState(key string) auth.RateState {
	return cell.Do(l.books, func(b *books) auth.RateState { return b.subject.State(key) })
}

// Every move of a call is stepped before the book is changed (DESIGN 5.3):
// a cell that refuses the key's own move, or the PruneOrEvict move of an
// entry a new key would evict, answers the table's error (not a rate-limit
// refusal) and leaves every entry as it was.
func TestRateLimitMovesAreSteppedFirst(t *testing.T) {
	var ref *table.Refusal
	// The key's own move.
	l := testLimiter(t, 4, rateTableWith(table.Refuse[auth.RateState, auth.RateEvent](auth.RateAbsent, auth.RateAllowWithinBudget, "test")))
	err := l.AllowNetwork(t0, ScopeLogin, netip.MustParseAddr("192.0.2.1"))
	if !errors.As(err, &ref) || ref.Event != string(auth.RateAllowWithinBudget) {
		t.Fatalf("refused own move: %v", err)
	}
	if n := cell.Do(l.books, func(b *books) int { return b.network.Len() }); n != 0 {
		t.Fatalf("a refused move wrote the book: %d entries", n)
	}
	if err := l.AllowCredential(t0, ScopeRefresh, "x"); !errors.As(err, &ref) {
		t.Fatalf("refused own move, subject book: %v", err)
	}
	if s := l.subjectState(l.digest(ScopeRefresh, "credential", "x")); s != auth.RateAbsent {
		t.Fatalf("a refused move wrote the subject book: %s", s)
	}
	// The eviction of another entry: a full book of one counting entry.
	l = testLimiter(t, 1, rateTableWith(table.Refuse[auth.RateState, auth.RateEvent](auth.RateCounting, auth.RatePruneOrEvict, "test")))
	a, b := l.digest(ScopeRefresh, "credential", "a"), l.digest(ScopeRefresh, "credential", "b")
	if err := l.AllowCredential(t0, ScopeRefresh, "a"); err != nil {
		t.Fatal(err)
	}
	err = l.AllowCredential(t0.Add(time.Second), ScopeRefresh, "b")
	if !errors.As(err, &ref) || ref.Event != string(auth.RatePruneOrEvict) || ref.State != string(auth.RateCounting) {
		t.Fatalf("refused eviction: %v", err)
	}
	if l.subjectState(a) != auth.RateCounting || l.subjectState(b) != auth.RateAbsent {
		t.Fatalf("a refused eviction changed the book: a %s, b %s", l.subjectState(a), l.subjectState(b))
	}
	// With the design's table the same calls evict a and admit b.
	l = testLimiter(t, 1, auth.RateTable)
	a, b = l.digest(ScopeRefresh, "credential", "a"), l.digest(ScopeRefresh, "credential", "b")
	if err := l.AllowCredential(t0, ScopeRefresh, "a"); err != nil {
		t.Fatal(err)
	}
	if err := l.AllowCredential(t0.Add(time.Second), ScopeRefresh, "b"); err != nil {
		t.Fatal(err)
	}
	if l.subjectState(a) != auth.RateAbsent || l.subjectState(b) != auth.RateCounting {
		t.Fatal("eviction")
	}
	for s, err := range resetSteps {
		if err != nil {
			t.Errorf("Reset from %s: %v", s, err)
		}
	}
}
