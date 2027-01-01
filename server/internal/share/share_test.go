package share

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The state table is compared with its machine file cell by cell (DESIGN 5.3).
func TestTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, Table) }

var t0 = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func has(outs []table.Outcome[State], s State) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == s {
			return true
		}
	}
	return false
}

// Invariant: take never produces a state a cell does not name, and a cell with
// no outcome only refuses.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	for _, from := range Table.States() {
		for _, ev := range Table.Events() {
			outs, refusal := Table.Step(from, ev)
			for _, want := range Table.States() {
				to, err := take(Table, from, ev, want)
				switch {
				case has(outs, want):
					if err != nil || to != want {
						t.Errorf("%v x %v -> %v: got %v, %v", from, ev, want, to, err)
					}
				case err == nil:
					t.Errorf("%v x %v -> %v accepted as %v but the cell does not name %v", from, ev, want, to, want)
				case len(outs) == 0 && !Refused(err):
					t.Errorf("%v x %v -> %v: no outcome but %v", from, ev, want, err)
				case len(outs) > 0 && !errors.Is(err, ErrTarget) && refusal == nil:
					t.Errorf("%v x %v -> %v: unexpected %v", from, ev, want, err)
				}
			}
		}
	}
}

func TestStateOfPartition(t *testing.T) {
	cases := []struct {
		status  string
		expires time.Time
		want    State
	}{
		{StatusActive, t0.Add(time.Second), Active},
		{StatusActive, t0, Expired}, // an expiry that is not after now has passed
		{StatusActive, t0.Add(-time.Hour), Expired},
		{StatusRevoked, t0.Add(time.Hour), Revoked},
		{StatusRevoked, t0.Add(-time.Hour), Revoked}, // revoked is tried first
	}
	for _, c := range cases {
		if got := StateOf(c.status, c.expires, t0); got != c.want {
			t.Errorf("StateOf(%s, %v) = %v, want %v", c.status, c.expires.Sub(t0), got, c.want)
		}
	}
}

func TestClampAndExpiry(t *testing.T) {
	for in, want := range map[int]int{-5: 30, 0: 30, 1: 1, 30: 30, 365: 365, 366: 365, 1 << 20: 365} {
		if got := ClampDays(in); got != want {
			t.Errorf("ClampDays(%d) = %d, want %d", in, got, want)
		}
	}
	if got := ExpiryOf(t0, 0); !got.Equal(t0.Add(30 * 24 * time.Hour)) {
		t.Errorf("ExpiryOf default = %v", got)
	}
	// an expired link counts from now, a live one from its expiry
	if got := ExtendedExpiry(t0.Add(-time.Hour), t0, 2); !got.Equal(t0.Add(48 * time.Hour)) {
		t.Errorf("extend expired = %v", got)
	}
	if got := ExtendedExpiry(t0.Add(time.Hour), t0, 2); !got.Equal(t0.Add(49 * time.Hour)) {
		t.Errorf("extend live = %v", got)
	}
}

func TestCheckSnapshot(t *testing.T) {
	for n, want := range map[int]error{0: ErrSourceEmpty, 1: nil, MaxAssets: nil, MaxAssets + 1: ErrTooLarge} {
		if got := CheckSnapshot(n); !errors.Is(got, want) {
			t.Errorf("CheckSnapshot(%d) = %v, want %v", n, got, want)
		}
	}
}

// Decisions: every pair through its function lands in a state the cell names,
// or refuses with the error of the old code; no pair is exempt.
func TestDecisionsStayInTheirCells(t *testing.T) {
	for _, from := range Table.States() {
		for _, after := range Table.States() {
			for name, f := range map[string]struct {
				ev Event
				f  func() (State, error)
			}{
				"extend":   {OnExtend, func() (State, error) { return DecideExtend(from, after) }},
				"settings": {OnUpdateSettings, func() (State, error) { return DecideSettings(from, after) }},
				"ttl":      {OnTTLElapses, func() (State, error) { return DecideTTLElapses(from, after) }},
			} {
				to, err := f.f()
				outs, _ := Table.Step(from, f.ev)
				if err != nil {
					if !Refused(err) && !errors.Is(err, ErrTarget) {
						t.Errorf("%s(%v,%v): %v", name, from, after, err)
					}
					continue
				}
				if !has(outs, to) || to != after {
					t.Errorf("%s(%v,%v) -> %v is not the wanted state of the cell", name, from, after, to)
				}
			}
		}
		for _, names := range []bool{false, true} {
			to, err := DecideAssetPurged(from, names)
			outs, _ := Table.Step(from, OnAssetPurged)
			if err != nil || !has(outs, to) {
				t.Errorf("purged(%v,%v) -> %v, %v", from, names, to, err)
			}
			if names && from != None && to != Deleted { // an absent instance names no Asset
				t.Errorf("purged(%v,true) = %v", from, to)
			}
		}
		for ev, f := range map[Event]func(State) (State, error){OnRevoke: DecideRevoke, OnDelete: DecideDelete, OnServerRestart: DecideRestart} {
			to, err := f(from)
			outs, _ := Table.Step(from, ev)
			if err != nil {
				if !Refused(err) {
					t.Errorf("%v(%v): %v", ev, from, err)
				}
				continue
			}
			if !has(outs, to) {
				t.Errorf("%v(%v) -> %v is not in the cell", ev, from, to)
			}
		}
		if err := DecideAccess(from); (err == nil) != (from == Active) {
			t.Errorf("access(%v) = %v", from, err)
		}
	}
}

func TestRefusalsAreTheOldErrors(t *testing.T) {
	if _, err := DecideDelete(Active); !errors.Is(err, ErrNotDeletable) || !Refused(err) {
		t.Errorf("delete of active: %v", err)
	}
	for _, f := range []func() error{
		func() error { return DecideAccess(Deleted) },
		func() error { return DecideAccess(Expired) },
		func() error { return DecideAccess(Revoked) },
		func() error { _, err := DecideRevoke(Deleted); return err },
		func() error { _, err := DecideExtend(Deleted, Deleted); return err },
		func() error { _, err := DecideSettings(Deleted, Deleted); return err },
		func() error { _, err := DecideDelete(Deleted); return err },
	} {
		if err := f(); !errors.Is(err, ErrNotFound) {
			t.Errorf("want ErrNotFound, got %v", err)
		}
	}
	if err := DecideAccess(Deleted); errors.Is(err, ErrExpired) || errors.Is(err, ErrRevoked) {
		t.Errorf("access of an unknown link: %v", err)
	}
	if !errors.Is(DecideAccess(Expired), ErrExpired) || !errors.Is(DecideAccess(Revoked), ErrRevoked) {
		t.Errorf("access of an expired and a revoked link: %v, %v", DecideAccess(Expired), DecideAccess(Revoked))
	}
	if to, err := DecideCreate(); err != nil || to != Active {
		t.Errorf("create: %v, %v", to, err)
	}
}

// Property: for any stored link and any later instant at which its state
// changed, the state derived then is a state TTLElapses names for the state derived before; no stored status
// and clock reach a state the table does not.
func TestClockOnlyMovesAlongTTLElapses(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 99))
	for i := 0; i < 5000; i++ {
		status := StatusActive
		if r.IntN(3) == 0 {
			status = StatusRevoked
		}
		expires := t0.Add(time.Duration(r.IntN(2000)-1000) * time.Second)
		before := t0.Add(time.Duration(r.IntN(2000)-1000) * time.Second)
		after := before.Add(time.Duration(r.IntN(2000)) * time.Second)
		from, to := StateOf(status, expires, before), StateOf(status, expires, after)
		if from == to {
			continue // the expiry did not pass between the two instants
		}
		if got, err := DecideTTLElapses(from, to); err != nil || got != to {
			t.Fatalf("%s expires %v: %v at %v then %v at %v: %v, %v", status, expires, from, before, to, after, got, err)
		}
	}
}

// Property: extending any stored link, whatever its state and days, is a step
// of the table to the state derived again from the new expiry, and an
// extension of a link that is not revoked leaves it active.
func TestExtendIsDerivedAgain(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 99))
	for i := 0; i < 5000; i++ {
		status := StatusActive
		if r.IntN(3) == 0 {
			status = StatusRevoked
		}
		expires := t0.Add(time.Duration(r.IntN(4000)-2000) * time.Hour)
		days := r.IntN(800) - 100
		from := StateOf(status, expires, t0)
		next := ExtendedExpiry(expires, t0, days)
		after := StateOf(status, next, t0)
		to, err := DecideExtend(from, after)
		if err != nil {
			t.Fatalf("extend %v -> %v: %v", from, after, err)
		}
		if !next.After(t0) {
			t.Fatalf("extension %v of %v is not in the future", next, expires)
		}
		if (status == StatusActive) != (to == Active) {
			t.Fatalf("status %s extended to %v", status, to)
		}
	}
}
