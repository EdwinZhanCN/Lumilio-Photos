package receipt

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

func TestTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, Table) }

// Every creation event leads only from (none) to pending; every row that
// exists refuses it (PRIMARY KEY).
func TestCreationOnlyFromNone(t *testing.T) {
	for _, k := range Kinds {
		ev, ok := CreateEvent(k)
		if !ok {
			t.Fatalf("no creation event for %s", k)
		}
		outs, refusal := Table.Step(None, ev)
		if len(outs) != 1 || outs[0].State != Pending || refusal != nil {
			t.Errorf("%s: (none) x %s = %v, %v", k, ev, outs, refusal)
		}
		for _, s := range []State{Pending, Completed, Failed} {
			if _, r := Table.Step(s, ev); r == nil {
				t.Errorf("%s: %s x %s is not refused", k, s, ev)
			}
		}
	}
	if _, ok := CreateEvent("nope"); ok {
		t.Error("an unknown kind has a creation event")
	}
}

// Invariant: a settled receipt is final. No settle event on any kind moves a
// completed or failed receipt, and a failed one is never completed even when
// everything later applies (E11).
func TestTerminalStatesAreAbsorbing(t *testing.T) {
	for _, from := range []State{Completed, Failed} {
		for _, ev := range Table.Events() {
			for _, k := range Kinds {
				to, err := Settle(from, k, ev)
				if err == nil {
					t.Errorf("%s x %s on %s settled to %s", from, ev, k, to)
				}
				if to != from {
					t.Errorf("%s x %s on %s changed state to %s", from, ev, k, to)
				}
			}
		}
	}
}

// Invariant: whatever Settle returns agrees with the table, and the kind
// guard is exactly Settles.
func TestSettleAgreesWithTableAndKinds(t *testing.T) {
	for _, ev := range Table.Events() {
		for _, k := range Kinds {
			to, err := Settle(Pending, k, ev)
			guard := false
			for _, a := range Settles(ev) {
				guard = guard || a == k
			}
			switch {
			case !guard:
				if !errors.Is(err, ErrKind) || to != Pending {
					t.Errorf("%s on %s: want ErrKind, got %v, %v", ev, k, to, err)
				}
			case tosOf(Pending, ev) > 1:
				// A cell with several next states is decided with its facts
				// (amendment 491: today only E12).
				if !errors.Is(err, ErrNeedsFacts) || to != Pending {
					t.Errorf("%s on %s: want ErrNeedsFacts, got %v, %v", ev, k, to, err)
				}
			case err != nil:
				t.Errorf("%s on %s refused in pending: %v", ev, k, err)
			default:
				outs, _ := Table.Step(Pending, ev)
				found := false
				for _, o := range outs {
					found = found || (o.Kind == table.To && o.State == to)
				}
				if !found || !to.Terminal() {
					t.Errorf("%s on %s -> %s is not a terminal outcome of the cell", ev, k, to)
				}
			}
		}
	}
}

func TestSettleTargets(t *testing.T) {
	cases := []struct {
		ev   Event
		kind Kind
		to   State
	}{
		{OnE7IngestDoneOk, KindIngest, Completed},
		{OnE8IngestDoneTerminal, KindIngest, Failed},
		{OnE9BackupDone, KindBackup, Completed},
		{OnE10LinkedStageTerminal, KindReprocess, Failed},
		{OnE10LinkedStageTerminal, KindRetry, Failed},
		{OnE10LinkedStageTerminal, KindReindex, Failed},
		{OnE11LinkedStagesApplied, KindRetry, Completed},
		{OnE13ReindexTerminalFailure, KindReindex, Failed},
		{OnE14RebuildScopesPublished, KindRebuild, Completed},
	}
	for _, c := range cases {
		if to, err := Settle(Pending, c.kind, c.ev); err != nil || to != c.to {
			t.Errorf("%s on %s = %s, %v; want %s", c.ev, c.kind, to, err, c.to)
		}
	}
	// E12's cell has two next states: the generic settle refuses to pick one.
	if to, err := Settle(Pending, KindReindex, OnE12ReindexLastPage); !errors.Is(err, ErrNeedsFacts) || to != Pending {
		t.Errorf("E12 on reindex = %s, %v; want pending, ErrNeedsFacts", to, err)
	}
	for _, c := range []struct {
		ev   Event
		kind Kind
	}{
		{OnE7IngestDoneOk, KindBackup},
		{OnE11LinkedStagesApplied, KindIngest},
		{OnE11LinkedStagesApplied, KindRebuild},
		{OnE12ReindexLastPage, KindRetry},
		{OnE14RebuildScopesPublished, KindReindex},
	} {
		if _, err := Settle(Pending, c.kind, c.ev); !errors.Is(err, ErrKind) {
			t.Errorf("%s on %s: %v, want ErrKind", c.ev, c.kind, err)
		}
	}
}

// tosOf counts the To outcomes of a cell.
func tosOf(from State, ev Event) int {
	outs, _ := Table.Step(from, ev)
	n := 0
	for _, o := range outs {
		if o.Kind == table.To {
			n++
		}
	}
	return n
}

// E12 is decided by the outstanding-links fact alone (amendment 491): pending
// stays pending while a link is outstanding and completes otherwise; a settled
// or absent receipt is the table's refusal; another kind is ErrKind; and every
// state returned is a To outcome of the cell.
func TestSettleLastPage(t *testing.T) {
	for _, c := range []struct {
		outstanding bool
		to          State
	}{{true, Pending}, {false, Completed}} {
		to, err := SettleLastPage(Pending, KindReindex, c.outstanding)
		if err != nil || to != c.to {
			t.Errorf("pending, outstanding=%v: %s, %v; want %s", c.outstanding, to, err, c.to)
		}
	}
	for _, from := range []State{None, Completed, Failed} {
		for _, outstanding := range []bool{true, false} {
			to, err := SettleLastPage(from, KindReindex, outstanding)
			_, refusal := Table.Step(from, OnE12ReindexLastPage)
			if refusal == nil {
				t.Fatalf("%s x E12 has no refusal in the table", from)
			}
			if err == nil || err.Error() != refusal.Error() || to != from {
				t.Errorf("%s, outstanding=%v: %s, %v; want the refusal %v and no change", from, outstanding, to, err, refusal)
			}
		}
	}
	for _, k := range Kinds {
		if k == KindReindex {
			continue
		}
		for _, outstanding := range []bool{true, false} {
			if to, err := SettleLastPage(Pending, k, outstanding); !errors.Is(err, ErrKind) || to != Pending {
				t.Errorf("%s, outstanding=%v: %s, %v; want ErrKind", k, outstanding, to, err)
			}
		}
	}
	for _, from := range []State{None, Pending, Completed, Failed} {
		for _, k := range Kinds {
			for _, outstanding := range []bool{true, false} {
				to, err := SettleLastPage(from, k, outstanding)
				if err != nil {
					if to != from {
						t.Errorf("%s %s outstanding=%v: refused but moved to %s", from, k, outstanding, to)
					}
					continue
				}
				outs, _ := Table.Step(from, OnE12ReindexLastPage)
				found := false
				for _, o := range outs {
					found = found || (o.Kind == table.To && o.State == to)
				}
				if !found {
					t.Errorf("%s %s outstanding=%v -> %s is not an outcome of the cell", from, k, outstanding, to)
				}
			}
		}
	}
}

// Events that touch no row (E15 to E19) never settle anything.
func TestNonWriteEventsSettleNothing(t *testing.T) {
	for _, ev := range []Event{OnE15DuplicateOrLateSettle, OnE16RestartOrCrash, OnE17QueueDbReplaced, OnE18LinkedAssetPurged, OnE19LinkedAssetInactive} {
		for _, k := range Kinds {
			if _, err := Settle(Pending, k, ev); err == nil {
				t.Errorf("%s settled a %s receipt", ev, k)
			}
		}
		for _, s := range []State{None, Pending, Completed, Failed} {
			outs, _ := Table.Step(s, ev)
			for _, o := range outs {
				if o.Kind == table.To && o.State != s && ev != OnE15DuplicateOrLateSettle {
					t.Errorf("%s moves %s to %s", ev, s, o.State)
				}
			}
		}
	}
}

func TestApplied(t *testing.T) {
	if Applied(Completed, 1, 0) != 1 || Applied(Failed, 1, 0) != 0 || Applied(Failed, 3, 2) != 2 {
		t.Error("applied version rule")
	}
}

func TestKindValid(t *testing.T) {
	for _, k := range Kinds {
		if !k.Valid() {
			t.Errorf("%s invalid", k)
		}
	}
	if Kind("x").Valid() || Kind("").Valid() {
		t.Error("unknown kind valid")
	}
}
