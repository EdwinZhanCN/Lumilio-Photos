package music

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The two state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("music-track-designation", func(t *testing.T) { tabletest.Conform(t, DesignationTable) })
	t.Run("music-playback-session", func(t *testing.T) { tabletest.Conform(t, SessionTable) })
}

// Invariant: take never produces a state a cell does not name. For every
// (state, event, wanted state): a taken event ends in the wanted state only when
// it is an outcome, an unlisted want on a cell that leaves the state is ignored,
// and a cell with no outcome answers with its refusal.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	checkTake(t, DesignationTable)
	checkTake(t, SessionTable)
}

func checkTake[S, E comparable](t *testing.T, tbl *table.Table[S, E]) {
	t.Helper()
	for _, from := range tbl.States() {
		for _, ev := range tbl.Events() {
			outs, refusal := tbl.Step(from, ev)
			member := map[S]bool{}
			for _, o := range outs {
				if o.Kind == table.To {
					member[o.State] = true
				}
			}
			for _, want := range tbl.States() {
				to, err := take(tbl, from, ev, want)
				switch {
				case member[want]:
					if err != nil || to != want {
						t.Errorf("%s: %v x %v -> %v: got %v, %v", tbl.Name(), from, ev, want, to, err)
					}
				case err == nil:
					if to != from || !member[from] {
						t.Errorf("%s: %v x %v -> %v accepted as %v but the cell does not leave the state", tbl.Name(), from, ev, want, to)
					}
				default:
					var ref *table.Refusal
					if len(outs) == 0 && !errors.As(err, &ref) {
						t.Errorf("%s: %v x %v -> %v: a cell with no outcome gave %v, not its refusal", tbl.Name(), from, ev, want, err)
					}
					if len(outs) > 0 && !errors.Is(err, ErrTarget) && refusal == nil {
						t.Errorf("%s: %v x %v -> %v: unexpected %v", tbl.Name(), from, ev, want, err)
					}
				}
			}
		}
	}
}

func TestDesignationDecisions(t *testing.T) {
	cases := []struct {
		from  DesignationState
		want  Designation
		stale bool
		to    DesignationState
		err   error
	}{
		{DesignationMusic, Other, false, DesignationOther, nil},
		{DesignationMusic, Music, false, DesignationMusic, nil},
		{DesignationOther, Music, false, DesignationMusic, nil},
		{DesignationOther, Other, false, DesignationOther, nil},
		{DesignationAbsent, Other, false, DesignationAbsent, ErrNotFound},
		{DesignationAbsent, Music, false, DesignationAbsent, ErrNotFound},
		{DesignationMusic, "podcast", false, DesignationMusic, ErrInvalid},
		// The revision fence [G1] (amendment 496): a stale revision on a
		// present track is the cell's refusal, ErrConflict, from returned.
		{DesignationMusic, Other, true, DesignationMusic, ErrConflict},
		{DesignationMusic, Music, true, DesignationMusic, ErrConflict},
		{DesignationOther, Music, true, DesignationOther, ErrConflict},
		{DesignationOther, Other, true, DesignationOther, ErrConflict},
		// An absent track is ErrNotFound, stale or not; an invalid designation
		// is ErrInvalid before the fence.
		{DesignationAbsent, Other, true, DesignationAbsent, ErrNotFound},
		{DesignationAbsent, Music, true, DesignationAbsent, ErrNotFound},
		{DesignationMusic, "podcast", true, DesignationMusic, ErrInvalid},
	}
	for _, c := range cases {
		to, err := DecideSetDesignation(c.from, c.want, c.stale)
		if to != c.to || !errors.Is(err, c.err) {
			t.Errorf("set %v -> %v (stale %v): got %v, %v; want %v, %v", c.from, c.want, c.stale, to, err, c.to, c.err)
		}
		var ref *table.Refusal
		if c.stale && errors.Is(c.err, ErrConflict) {
			if !errors.As(err, &ref) {
				t.Errorf("set %v -> %v stale: %v carries no *table.Refusal", c.from, c.want, err)
			} else if ref.Machine != DesignationTable.Name() || ref.State != string(c.from) {
				t.Errorf("set %v -> %v stale: refusal of %s x %s", c.from, c.want, ref.State, ref.Event)
			}
		}
		if errors.Is(c.err, ErrConflict) && errors.Is(err, ErrNotFound) {
			t.Errorf("set %v -> %v stale: a present track answered not found", c.from, c.want)
		}
	}
	// Every set cell of a present state carries the fence's refusal beside its
	// target, and so does patch-track (amendment 496).
	for _, from := range []DesignationState{DesignationMusic, DesignationOther} {
		for _, ev := range []DesignationEvent{DesOnSetMusic, DesOnSetOther, DesOnPatchTrack} {
			outs, refusal := DesignationTable.Step(from, ev)
			if len(outs) == 0 || refusal == nil {
				t.Errorf("%v x %v: outcomes %v, refusal %v", from, ev, outs, refusal)
			}
		}
	}
	// A reset returns every present track to music and refuses an absent one.
	for _, from := range []DesignationState{DesignationMusic, DesignationOther} {
		if to, err := DecideReset(from); to != DesignationMusic || err != nil {
			t.Errorf("reset %v: got %v, %v", from, to, err)
		}
	}
	if _, err := DecideReset(DesignationAbsent); !errors.Is(err, ErrNotFound) {
		t.Errorf("reset of an absent track: %v", err)
	}
	// A sync keeps `other` even when the merge chose music (the cell's one outcome).
	if to, err := DecideSync(DesignationOther, Music); to != DesignationOther || err != nil {
		t.Errorf("sync other x music: %v, %v", to, err)
	}
	if to, err := DecideSync(DesignationMusic, Music); to != DesignationMusic || err != nil {
		t.Errorf("sync music x music: %v, %v", to, err)
	}
	if to, err := DecideSync(DesignationOther, Other); to != DesignationOther || err != nil {
		t.Errorf("sync other x other: %v, %v", to, err)
	}
	if to, err := DecideSync(DesignationMusic, Other); to != DesignationOther || err != nil {
		t.Errorf("sync music x other: %v, %v", to, err)
	}
	if to, err := DecideSync(DesignationAbsent, Music); to != DesignationAbsent || err != nil {
		t.Errorf("sync of an absent track: %v, %v", to, err)
	}
}

func TestSessionDecisions(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		status  string
		expires time.Time
		want    SessionState
	}{
		{"active", now.Add(time.Second), SessionActive},
		{"active", now, SessionLapsed},
		{"active", now.Add(-time.Hour), SessionLapsed},
		{"expired", now.Add(time.Hour), SessionExpired},
		{"deleted", now.Add(time.Hour), SessionDeleted},
	}
	for _, c := range cases {
		got := SessionOf(true, c.status, c.expires, now)
		if got != c.want {
			t.Errorf("SessionOf(%s, %v) = %v, want %v", c.status, c.expires.Sub(now), got, c.want)
		}
		err := DecideList(got)
		if (got == SessionActive) != (err == nil) || (err != nil && !errors.Is(err, ErrPlaybackExpired)) {
			t.Errorf("list in %v: %v", got, err)
		}
		if to, write, err := DecideExpire(got); to != SessionExpired || !write || err != nil {
			t.Errorf("expire in %v: %v, %v, %v", got, to, write, err)
		}
	}
}

// Invariant (INV-60): a session is a bounded snapshot. The expiry is the
// creation instant plus the TTL, a source over the limit is refused, and a
// page is never wider than the maximum.
func TestPlaybackSnapshotIsBounded(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if got := ExpiryOf(now); got.Sub(now) != 30*time.Minute {
		t.Errorf("TTL = %v", got.Sub(now))
	}
	if CheckPlaybackSize(MaxPlaybackEntries) != nil || !errors.Is(CheckPlaybackSize(MaxPlaybackEntries+1), ErrPlaybackTooLarge) {
		t.Error("the size limit is 10000 entries")
	}
	for limit := -3; limit < 500; limit++ {
		for _, off := range []int{-5, 0, 7, 1 << 20} {
			l, o := ClampPage(limit, off)
			if l < 1 || l > MaxPageSize || o < 0 {
				t.Fatalf("ClampPage(%d, %d) = %d, %d", limit, off, l, o)
			}
		}
	}
}

// The (none) row (amendment 537): an id with no session of the owner is
// (none) whatever the other facts say; its ListEntries and ExpireRequest cells
// refuse, and the refusal is ErrNotFound (never ErrPlaybackExpired) carrying
// the cell's *table.Refusal; the POST's own session is the CreateAnother cell's
// one target, active. Every other cell of the row leaves (none) as it is.
func TestSessionNoneRow(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, status := range []string{"", "active", "expired", "deleted"} {
		if got := SessionOf(false, status, now.Add(time.Hour), now); got != SessionNone {
			t.Errorf("SessionOf(no row, %q) = %v", status, got)
		}
	}
	fromNone := func(err error, ev SessionEvent) {
		t.Helper()
		var ref *table.Refusal
		if !errors.Is(err, ErrNotFound) || errors.Is(err, ErrPlaybackExpired) || !errors.As(err, &ref) {
			t.Fatalf("%v from (none): %v", ev, err)
		}
		if ref.Machine != SessionTable.Name() || ref.State != string(SessionNone) || ref.Event != string(ev) {
			t.Errorf("%v from (none): refusal of %s x %s", ev, ref.State, ref.Event)
		}
	}
	fromNone(DecideList(SessionNone), SessionOnListEntries)
	to, write, err := DecideExpire(SessionNone)
	fromNone(err, SessionOnExpireRequest)
	if to != SessionNone || write {
		t.Errorf("expire from (none) moved to %v, write %v", to, write)
	}
	if to, err := DecideCreate(); to != SessionActive || err != nil {
		t.Errorf("create: %v, %v", to, err)
	}
	for _, ev := range []SessionEvent{SessionOnTTLElapses, SessionOnServerRestart, SessionOnOwnerRemoved} {
		outs, refusal := SessionTable.Step(SessionNone, ev)
		if refusal != nil || len(outs) != 1 || outs[0].Kind != table.To || outs[0].State != SessionNone {
			t.Errorf("(none) x %v: %v, %v", ev, outs, refusal)
		}
	}
	// A present session is never ErrNotFound.
	for _, s := range []SessionState{SessionActive, SessionLapsed, SessionExpired, SessionDeleted} {
		if err := DecideList(s); errors.Is(err, ErrNotFound) {
			t.Errorf("list in %v: %v", s, err)
		}
		if _, _, err := DecideExpire(s); err != nil {
			t.Errorf("expire in %v: %v", s, err)
		}
	}
	// Only the stored statuses are written; lapsed is derived and (none) is no row.
	for _, s := range []SessionState{SessionNone, SessionLapsed} {
		if _, err := StoredStatus(s); !errors.Is(err, ErrTarget) {
			t.Errorf("StoredStatus(%v): %v", s, err)
		}
	}
	for _, s := range []SessionState{SessionActive, SessionExpired, SessionDeleted} {
		if got, err := StoredStatus(s); got != string(s) || err != nil {
			t.Errorf("StoredStatus(%v) = %q, %v", s, got, err)
		}
	}
}
