package people

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The three state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("person-cluster", func(t *testing.T) { tabletest.Conform(t, PersonTable) })
	t.Run("face-cluster-membership", func(t *testing.T) { tabletest.Conform(t, MemberTable) })
	t.Run("people-rebuild", func(t *testing.T) { tabletest.Conform(t, RebuildTable) })
}

func refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// refusedBy reports err carrying the refusal of the cell (from, ev).
func refusedBy[S, E comparable](err error, from S, ev E) bool {
	var r *table.Refusal
	return errors.As(err, &r) && r.State == fmt.Sprint(from) && r.Event == fmt.Sprint(ev)
}

// Invariant: take never produces a state a cell does not name.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	checkTake(t, PersonTable)
	checkTake(t, MemberTable)
	checkTake(t, RebuildTable)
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
				case len(outs) == 0 && !refused(err):
					t.Errorf("%s: %v x %v -> %v: a cell with no outcome gave %v, not its refusal", tbl.Name(), from, ev, want, err)
				case len(outs) > 0 && !errors.Is(err, ErrTarget) && refusal == nil:
					t.Errorf("%s: %v x %v -> %v: unexpected %v", tbl.Name(), from, ev, want, err)
				}
			}
		}
	}
}

var personStates = []PersonState{PersonAbsent, PersonAuto, PersonAutoHidden, PersonConfirmed, PersonConfirmedHidden}

func TestPersonOf(t *testing.T) {
	cases := []struct {
		found, conf, hid bool
		want             PersonState
	}{
		{false, false, false, PersonAbsent}, {false, true, true, PersonAbsent},
		{true, false, false, PersonAuto}, {true, false, true, PersonAutoHidden},
		{true, true, false, PersonConfirmed}, {true, true, true, PersonConfirmedHidden},
	}
	for _, c := range cases {
		if got := PersonOf(c.found, c.conf, c.hid); got != c.want {
			t.Errorf("PersonOf(%v,%v,%v) = %v, want %v", c.found, c.conf, c.hid, got, c.want)
		}
	}
}

// One case per outcome of each cell of the rename, hide, unhide and set-cover
// columns.
func TestPersonDecisions(t *testing.T) {
	for _, from := range personStates {
		// rename, cell by cell: Absent is the 404 whatever the read; a live row
		// the person read sees is confirmed, one it does not see steps its own
		// cell's refusal and stays (amendment 560).
		to, name, err := DecideRename(from, true, "  Ann  ")
		if from == PersonAbsent {
			if !errors.Is(err, ErrNotFound) || !refusedBy(err, from, PerRename) || to != from {
				t.Errorf("rename absent: %v, %v", to, err)
			}
		} else if want := PersonOf(true, true, from.Hidden()); err != nil || to != want || name != "Ann" {
			t.Errorf("rename %v: %v %q %v, want %v", from, to, name, err, want)
		}
		if to, name, err = DecideRename(from, false, "Ann"); !errors.Is(err, ErrNotFound) || !refusedBy(err, from, PerRename) || to != from || name != "" {
			t.Errorf("rename %v the person read does not see: %v %q %v", from, to, name, err)
		}
		// A blank name is refused from the request alone, before the read: no
		// cell's outcome.
		for _, readable := range []bool{true, false} {
			if _, _, err := DecideRename(from, readable, " \t"); !errors.Is(err, ErrInvalid) || refused(err) {
				t.Errorf("rename %v blank (readable=%v): %v", from, readable, err)
			}
		}
		for _, hidden := range []bool{true, false} {
			to, err := DecideHide(from, hidden)
			if from == PersonAbsent {
				if !errors.Is(err, ErrNotFound) || to != from {
					t.Errorf("hide=%v absent: %v, %v", hidden, to, err)
				}
				continue
			}
			if want := PersonOf(true, from.Confirmed(), hidden); err != nil || to != want {
				t.Errorf("hide=%v %v: %v, %v want %v", hidden, from, to, err, want)
			}
		}
		to, err = DecideSetCover(from, true)
		if from == PersonAbsent {
			if !errors.Is(err, ErrNotFound) || to != from {
				t.Errorf("cover absent: %v, %v", to, err)
			}
		} else if err != nil || to != from {
			t.Errorf("cover %v: %v, %v", from, to, err)
		}
		if to, err = DecideSetCover(from, false); !errors.Is(err, ErrNotFound) || !refused(err) || to != from {
			t.Errorf("cover of a non-member of %v: %v, %v", from, to, err)
		}
		if to, err = DecideRecognizeCreate(from); from == PersonAbsent {
			if err != nil || to != PersonAuto {
				t.Errorf("create: %v, %v", to, err)
			}
		} else if !refused(err) || to != from {
			t.Errorf("create over %v: %v, %v", from, to, err)
		}
	}
}

func TestDecideMerge(t *testing.T) {
	a, b := owner.UserID(1), owner.UserID(2)
	live := func(s PersonState, o owner.UserID) MergePerson { return MergePerson{State: s, Owner: o} }
	cases := []struct {
		name    string
		target  MergePerson
		sources []MergePerson
		want    error
	}{
		{"every live pair", live(PersonConfirmed, a), []MergePerson{live(PersonAuto, a), live(PersonAutoHidden, a), live(PersonConfirmedHidden, a)}, nil},
		{"target absent", live(PersonAbsent, a), []MergePerson{live(PersonAuto, a)}, ErrNotFound},
		{"source absent", live(PersonAuto, a), []MergePerson{live(PersonAbsent, a)}, ErrNotFound},
		{"source of another owner", live(PersonAuto, a), []MergePerson{live(PersonAuto, b)}, ErrCrossOwner},
		{"absent source before a cross-owner one", live(PersonAuto, a), []MergePerson{live(PersonAbsent, b), live(PersonAuto, b)}, ErrNotFound},
		{"cross-owner source before an absent one", live(PersonAuto, a), []MergePerson{live(PersonConfirmedHidden, b), live(PersonAbsent, a)}, ErrCrossOwner},
		{"no source", live(PersonAuto, a), nil, ErrMergeNoSource},
	}
	for _, c := range cases {
		to, err := DecideMerge(c.target, c.sources)
		if !errors.Is(err, c.want) || to != c.target.State {
			t.Errorf("%s: %v, %v", c.name, to, err)
		}
	}
	// A cross-owner source steps its merge-source cell's refusal (amendment
	// 497), whatever live state it is in.
	for _, s := range []PersonState{PersonAuto, PersonAutoHidden, PersonConfirmed, PersonConfirmedHidden} {
		if _, err := DecideMerge(live(PersonConfirmed, a), []MergePerson{live(s, b)}); !errors.Is(err, ErrCrossOwner) || !refused(err) {
			t.Errorf("cross-owner source %v: %v", s, err)
		}
	}
	// No source left: each live target steps its own merge-target cell's
	// refusal as ErrMergeNoSource (amendment 561); an absent target is its 404
	// first.
	for _, s := range []PersonState{PersonAuto, PersonAutoHidden, PersonConfirmed, PersonConfirmedHidden} {
		if to, err := DecideMerge(live(s, a), nil); !errors.Is(err, ErrMergeNoSource) || !refusedBy(err, s, PerMergeTarget) || to != s {
			t.Errorf("no source into %v: %v, %v", s, to, err)
		}
	}
	if _, err := DecideMerge(live(PersonAbsent, a), nil); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrMergeNoSource) || !refusedBy(err, PersonAbsent, PerMergeTarget) {
		t.Errorf("no source into an absent target: %v", err)
	}
	if errors.Is(ErrMergeNoSource, ErrInvalid) {
		t.Error("the merge-into-self sentinel must not wrap ErrInvalid")
	}
	if !errors.Is(ErrCrossOwner, ErrInvalid) {
		t.Error("a cross-owner merge is a 400")
	}
}

func TestEmptiedAndSweep(t *testing.T) {
	for _, from := range personStates {
		if got, err := DecideEmptied(from, 3); err != nil || got != from {
			t.Errorf("a person with members left %v: %v, %v", from, got, err)
		}
		if got, err := DecideEmptied(from, 0); err != nil || got != PersonAbsent {
			t.Errorf("an emptied %v stayed: %v, %v", from, got, err)
		}
		if got, err := DecideSweep(from, 0, false); err != nil || got != PersonAbsent {
			t.Errorf("the reset kept an empty %v: %v, %v", from, got, err)
		}
		want := PersonAbsent
		if from.Confirmed() {
			want = from
		}
		if got, err := DecideSweep(from, 0, true); err != nil || got != want {
			t.Errorf("the sweep of an empty %v gave %v, %v", from, got, err)
		}
		for _, spare := range []bool{false, true} {
			if got, err := DecideSweep(from, 1, spare); err != nil || got != from {
				t.Errorf("the sweep deleted a person with members: %v spare=%v: %v, %v", from, spare, got, err)
			}
		}
	}
}

// cellsWith is every cell of orig, those of cells in place of the original's.
func cellsWith[S, E comparable](orig *table.Table[S, E], cells ...table.Cell[S, E]) []table.Cell[S, E] {
	var all []table.Cell[S, E]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			replaced := false
			for _, c := range cells {
				if c.From == s && c.Event == e {
					all, replaced = append(all, c), true
				}
			}
			if replaced {
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[S, E]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			all = append(all, cell)
		}
	}
	return all
}

// The state of an emptied person and of a re-detected face is the cell's, not
// a shortcut of the decision: a cell that refuses makes the decision refuse
// (DESIGN 5.3, amendment 441).
func TestEmptiedAndRedetectStepTheirCells(t *testing.T) {
	var cells []table.Cell[PersonState, PersonEvent]
	for _, from := range personStates {
		cells = append(cells, table.Refuse[PersonState, PersonEvent](from, PerEmptied, "test"))
	}
	person := PersonTable
	t.Cleanup(func() { PersonTable = person })
	PersonTable = table.New("person-cluster", person.States(), person.Events(), cellsWith(person, cells...)...)
	for _, from := range personStates {
		if got, err := DecideEmptied(from, 0); !refused(err) || got != from {
			t.Errorf("emptied %v with a refusing cell: %v, %v", from, got, err)
		}
		if got, err := DecideEmptied(from, 1); err != nil || got != from {
			t.Errorf("a person with members met emptied: %v, %v", got, err)
		}
	}
	var mcells []table.Cell[MemberState, MemberEvent]
	for _, from := range []MemberState{MemberUnclustered, MemberAutomatic, MemberManual} {
		mcells = append(mcells, table.Refuse[MemberState, MemberEvent](from, MemRedetect, "test"))
	}
	member := MemberTable
	t.Cleanup(func() { MemberTable = member })
	MemberTable = table.New("face-cluster-membership", member.States(), member.Events(), cellsWith(member, mcells...)...)
	for _, from := range []MemberState{MemberUnclustered, MemberAutomatic, MemberManual} {
		if got, err := DecideRedetect(from); !refused(err) || got != from {
			t.Errorf("redetect %v with a refusing cell: %v, %v", from, got, err)
		}
	}
}

func TestMemberDecisions(t *testing.T) {
	states := []MemberState{MemberNone, MemberUnclustered, MemberAutomatic, MemberManual, MemberGone}
	for _, from := range states {
		isMember := from == MemberAutomatic || from == MemberManual
		// (none)'s cells other than detect and repository-delete are Gone's
		// refusals (amendment 514).
		gone := from == MemberGone || from == MemberNone

		// recognize-assign: a manual member stays manual, the rest becomes automatic.
		wantAssign := MemberAutomatic
		if from == MemberManual {
			wantAssign = MemberManual
		}
		to, err := DecideAssign(from)
		if gone && (err == nil || to != from) || !gone && (err != nil || to != wantAssign) {
			t.Errorf("assign %v: %v, %v", from, to, err)
		}

		// move, cell by cell over the facts: Gone and (none) are the 404 whatever
		// they are; a live face the lookup does not find is its cell's 404, then
		// one of another owner its cell's ErrCrossOwner, both before the early
		// return of a face already in the target (amendment 560).
		for _, f := range moveFacts() {
			to, write, err := DecideMove(from, f)
			switch {
			case gone:
				if !errors.Is(err, ErrNotFound) || !refusedBy(err, from, MemMove) || write || to != from {
					t.Errorf("move %v %+v: %v %v %v", from, f, to, write, err)
				}
			case !f.Readable:
				if !errors.Is(err, ErrNotFound) || errors.Is(err, ErrCrossOwner) || !refusedBy(err, from, MemMove) || write || to != from {
					t.Errorf("move %v the lookup does not find %+v: %v %v %v", from, f, to, write, err)
				}
			case !f.SameOwner:
				if !errors.Is(err, ErrCrossOwner) || errors.Is(err, ErrNotFound) || !refusedBy(err, from, MemMove) || write || to != from {
					t.Errorf("move %v of another owner %+v: %v %v %v", from, f, to, write, err)
				}
			case f.SameCluster && isMember:
				// Into the person the face is in: no write, the flag kept.
				if err != nil || write || to != from {
					t.Errorf("move %v within its cluster: %v %v %v", from, to, write, err)
				}
			default:
				if err != nil || !write || to != MemberManual {
					t.Errorf("move %v %+v: %v %v %v", from, f, to, write, err)
				}
			}
		}

		// remove: a member of the named person becomes unclustered; a member
		// of another person steps its own cell's refusal and stays (amendment
		// 497); Unclustered and Gone are not found either way.
		to, err = DecideRemove(from, true)
		if isMember && (err != nil || to != MemberUnclustered) || !isMember && (!errors.Is(err, ErrNotFound) || !refused(err) || to != from) {
			t.Errorf("remove %v of the named person: %v, %v", from, to, err)
		}
		if to, err = DecideRemove(from, false); !errors.Is(err, ErrNotFound) || !refused(err) || to != from {
			t.Errorf("remove %v not of the named person: %v, %v", from, to, err)
		}

		// merge of a source's members.
		to, err = DecideMemberMerge(from)
		if isMember && (err != nil || to != MemberManual) || !isMember && !errors.Is(err, ErrNotFound) {
			t.Errorf("merge %v: %v, %v", from, to, err)
		}

		// redetect: the face row goes, member or not; a gone face is refused.
		to, err = DecideRedetect(from)
		if gone && !refused(err) || !gone && (err != nil || to != MemberGone) {
			t.Errorf("redetect %v: %v, %v", from, to, err)
		}

		// rebuild-reset: automatic goes, manual and unclustered stay, gone is refused.
		to, err = DecideReset(from)
		wantReset := from
		if from == MemberAutomatic {
			wantReset = MemberUnclustered
		}
		if gone && err == nil || !gone && (err != nil || to != wantReset) {
			t.Errorf("reset %v: %v, %v", from, to, err)
		}

		// carry-over onto a new face is a cell of the unclustered row only.
		for _, manual := range []bool{true, false} {
			to, err := DecideCarry(from, manual)
			want := MemberAutomatic
			if manual {
				want = MemberManual
			}
			if from == MemberUnclustered && (err != nil || to != want) {
				t.Errorf("carry %v manual=%v: %v, %v", from, manual, to, err)
			}
			if isMember && (err != nil || to != from) {
				t.Errorf("carry %v manual=%v: %v, %v", from, manual, to, err)
			}
			if gone && err == nil {
				t.Errorf("carry onto a gone face: %v", to)
			}
		}
	}
	for _, c := range []struct {
		face, member, manual bool
		want                 MemberState
	}{{false, false, false, MemberGone}, {false, true, true, MemberGone}, {true, false, false, MemberUnclustered}, {true, true, false, MemberAutomatic}, {true, true, true, MemberManual}} {
		if got := MemberOf(c.face, c.member, c.manual); got != c.want {
			t.Errorf("MemberOf(%v,%v,%v) = %v", c.face, c.member, c.manual, got)
		}
	}
}

// moveFacts is every combination of the facts a move reads.
func moveFacts() []MoveFacts {
	var out []MoveFacts
	for _, r := range []bool{false, true} {
		for _, o := range []bool{false, true} {
			for _, c := range []bool{false, true} {
				out = append(out, MoveFacts{Readable: r, SameOwner: o, SameCluster: c})
			}
		}
	}
	return out
}

// The refusals of move, rename and merge-target are their cells', not
// sentinels of the decision: a live cell without a refusal makes the decision
// ErrTarget instead (amendments 560, 561).
func TestRefusalsStepTheirCells(t *testing.T) {
	member := MemberTable
	t.Cleanup(func() { MemberTable = member })
	MemberTable = table.New("face-cluster-membership", member.States(), member.Events(), cellsWith(member,
		table.Go(MemberUnclustered, MemMove, MemberManual),
		table.Go(MemberAutomatic, MemMove, MemberManual, MemberAutomatic),
		table.Go(MemberManual, MemMove, MemberManual))...)
	for _, from := range []MemberState{MemberUnclustered, MemberAutomatic, MemberManual} {
		for _, f := range []MoveFacts{{Readable: false, SameOwner: true}, {Readable: true, SameOwner: false}} {
			if to, write, err := DecideMove(from, f); !errors.Is(err, ErrTarget) || refused(err) || write || to != from {
				t.Errorf("move %v %+v with a cell that does not refuse: %v %v %v", from, f, to, write, err)
			}
		}
	}

	person := PersonTable
	t.Cleanup(func() { PersonTable = person })
	var cells []table.Cell[PersonState, PersonEvent]
	live := []PersonState{PersonAuto, PersonAutoHidden, PersonConfirmed, PersonConfirmedHidden}
	for _, s := range live {
		cells = append(cells,
			table.Go(s, PerRename, PersonOf(true, true, s.Hidden())),
			table.Go(s, PerMergeTarget, s))
	}
	PersonTable = table.New("person-cluster", person.States(), person.Events(), cellsWith(person, cells...)...)
	for _, s := range live {
		if to, _, err := DecideRename(s, false, "Ann"); !errors.Is(err, ErrTarget) || refused(err) || to != s {
			t.Errorf("rename %v unread with a cell that does not refuse: %v, %v", s, to, err)
		}
		if to, err := DecideMerge(MergePerson{State: s, Owner: 1}, nil); !errors.Is(err, ErrTarget) || refused(err) || to != s {
			t.Errorf("merge into %v with no source and a cell that does not refuse: %v, %v", s, to, err)
		}
	}
}

// detect: a new face row is (none) x detect -> Unclustered; an existing face
// is not changed (amendment 514).
func TestDecideDetect(t *testing.T) {
	want := map[MemberState]MemberState{
		MemberNone: MemberUnclustered, MemberUnclustered: MemberUnclustered,
		MemberAutomatic: MemberAutomatic, MemberManual: MemberManual, MemberGone: MemberGone,
	}
	for _, from := range MemberTable.States() {
		w, ok := want[from]
		if !ok {
			t.Fatalf("no expectation for %v", from)
		}
		if got, err := DecideDetect(from); err != nil || got != w {
			t.Errorf("detect %v: %v, %v; want %v", from, got, err, w)
		}
	}
}

// The state of a detected face is the (none) x detect cell's, never a constant
// of the decision: a cell that refuses makes the decision refuse, a cell that
// names another state gives that state, and a cell of two outcomes is
// ErrTarget (DESIGN 5.3, amendment 514).
func TestDetectStepsItsCell(t *testing.T) {
	member := MemberTable
	t.Cleanup(func() { MemberTable = member })
	with := func(c table.Cell[MemberState, MemberEvent]) {
		MemberTable = table.New("face-cluster-membership", member.States(), member.Events(), cellsWith(member, c)...)
	}

	with(table.Refuse[MemberState, MemberEvent](MemberNone, MemDetect, "test"))
	if got, err := DecideDetect(MemberNone); !refused(err) || got != MemberNone {
		t.Errorf("detect with a refusing cell: %v, %v", got, err)
	}
	var r *table.Refusal
	if _, err := DecideDetect(MemberNone); !errors.As(err, &r) || r.State != string(MemberNone) || r.Event != string(MemDetect) {
		t.Errorf("the refusal is not the (none) x detect cell's: %v", err)
	}

	with(table.Go(MemberNone, MemDetect, MemberAutomatic))
	if got, err := DecideDetect(MemberNone); err != nil || got != MemberAutomatic {
		t.Errorf("detect with a cell -> automatic: %v, %v", got, err)
	}

	with(table.Go(MemberNone, MemDetect, MemberUnclustered, MemberAutomatic))
	if got, err := DecideDetect(MemberNone); !errors.Is(err, ErrTarget) || got != MemberNone {
		t.Errorf("detect with a cell of two outcomes: %v, %v", got, err)
	}

	with(table.Go(MemberNone, MemDetect, MemberUnclustered).OrDelete())
	if got, err := DecideDetect(MemberNone); !errors.Is(err, ErrTarget) || got != MemberNone {
		t.Errorf("detect with a cell that may delete: %v, %v", got, err)
	}
}

func TestRebuildDecisions(t *testing.T) {
	for _, from := range []RebuildState{RebuildIdle, RebuildDone, RebuildFailed} {
		if to, err := DecideRebuildStart(from); err != nil || to != RebuildLoading {
			t.Errorf("start over %v: %v, %v", from, to, err)
		}
	}
	for _, from := range []RebuildState{RebuildLoading, RebuildResetting, RebuildRecognizing, RebuildRefreshing} {
		if to, err := DecideRebuildStart(from); !errors.Is(err, ErrConflict) || to != from {
			t.Errorf("start over %v: %v, %v", from, to, err)
		}
		if to, err := StepRebuild(from, RebError, RebuildFailed); err != nil || to != RebuildFailed {
			t.Errorf("error in %v: %v, %v", from, to, err)
		}
	}
	chain := []struct {
		from RebuildState
		ev   RebuildEvent
		to   RebuildState
	}{
		{RebuildLoading, RebLoadOk, RebuildResetting},
		{RebuildResetting, RebResetOk, RebuildRecognizing},
		{RebuildRecognizing, RebScopeRecognized, RebuildRecognizing},
		{RebuildRecognizing, RebScopeRecognized, RebuildRefreshing},
		{RebuildRefreshing, RebRefreshOk, RebuildDone},
		// No candidate face: no sub-scope, recognizing goes to done (amendment 497).
		{RebuildRecognizing, RebRefreshOk, RebuildDone},
		// The result's reads after the last refresh fail (amendment 497).
		{RebuildDone, RebError, RebuildFailed},
	}
	for _, c := range chain {
		if to, err := StepRebuild(c.from, c.ev, c.to); err != nil || to != c.to {
			t.Errorf("%v x %v: %v, %v", c.from, c.ev, to, err)
		}
	}
	if _, err := StepRebuild(RebuildIdle, RebLoadOk, RebuildResetting); !refused(err) {
		t.Errorf("load-ok with no call: %v", err)
	}
}

func TestDecideApply(t *testing.T) {
	f1 := Fence{Rebuild: id.Nth(1)}
	f2 := Fence{Rebuild: id.Nth(2)}
	cases := []struct {
		name  string
		fence *Fence
		ended []Fence
		want  Apply
		err   error
	}{
		{"no fence", nil, nil, Apply{}, nil},
		{"fence of a running rebuild", &f1, nil, Apply{}, ErrRebuildRunning},
		{"fence of an ended rebuild", &f1, []Fence{f1}, Apply{ClearStale: true}, nil},
		{"an ended rebuild is not the fence's", &f2, []Fence{f1}, Apply{}, ErrRebuildRunning},
		{"an ended rebuild among others", &f2, []Fence{f1, f2}, Apply{ClearStale: true}, nil},
	}
	for _, c := range cases {
		got, err := DecideApply(c.fence, c.ended)
		if got != c.want || !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %v, %v", c.name, got, err)
		}
	}
}

// rng is a small deterministic generator for the property tests.
type rng struct{ s uint64 }

func newRng(seed uint64) *rng { return &rng{s: seed*2862933555777941757 + 3037000493} }

func (r *rng) Intn(n int) int {
	r.s = r.s*6364136223846793005 + 1442695040888963407
	return int((r.s >> 33) % uint64(n))
}

func randBox(r *rng) Box {
	x, y := float32(r.Intn(100)), float32(r.Intn(100))
	return Box{x, y, x + 1 + float32(r.Intn(60)), y + 1 + float32(r.Intn(60))}
}

// Property: IoU is symmetric, within [0, 1], 1 for a box with itself and 0
// for disjoint boxes.
func TestIoUProperties(t *testing.T) {
	r := newRng(1)
	for i := 0; i < 2000; i++ {
		a, b := randBox(r), randBox(r)
		v := IoU(a, b)
		if v < 0 || v > 1 || v != IoU(b, a) {
			t.Fatalf("IoU(%v,%v) = %v", a, b, v)
		}
		if math.Abs(IoU(a, a)-1) > 1e-9 {
			t.Fatalf("IoU(a,a) = %v", IoU(a, a))
		}
	}
	if IoU(Box{0, 0, 10, 10}, Box{10, 0, 20, 10}) != 0 || IoU(Box{0, 0, 10, 10}, Box{20, 20, 30, 30}) != 0 {
		t.Error("touching or disjoint boxes overlap")
	}
	if v := IoU(Box{0, 0, 10, 10}, Box{5, 0, 15, 10}); math.Abs(v-50.0/150.0) > 1e-9 {
		t.Errorf("half overlap = %v", v)
	}
}

// Property (INV-25): for any assignments and any re-detected faces, a face
// takes at most one assignment, an assignment lands on at most one face, a
// carried pair overlaps, it is manual exactly from IoU 0.5, and an assignment
// whose box is re-detected unchanged stays manual.
func TestCarryOverProperties(t *testing.T) {
	r := newRng(2)
	for i := 0; i < 500; i++ {
		var as []Assignment
		for a := 0; a < r.Intn(5); a++ {
			as = append(as, Assignment{Cluster: ClusterID(a + 1), Box: randBox(r)})
		}
		var faces []Box
		for f := 0; f < r.Intn(6); f++ {
			faces = append(faces, randBox(r))
		}
		ok := make([]bool, len(faces))
		for f := range ok {
			ok[f] = r.Intn(5) != 0
		}
		out := CarryOver(as, faces, ok)
		usedF, usedA := map[int]bool{}, map[int]bool{}
		for _, c := range out {
			if usedF[c.Face] || usedA[c.Assignment] {
				t.Fatalf("a face or assignment taken twice: %+v", out)
			}
			usedF[c.Face], usedA[c.Assignment] = true, true
			if !ok[c.Face] {
				t.Fatalf("carried onto a face with no box")
			}
			if iou := IoU(as[c.Assignment].Box, faces[c.Face]); iou <= 0 || iou != c.IoU || c.Manual != (iou >= MatchIoU) || c.Cluster != as[c.Assignment].Cluster {
				t.Fatalf("bad carry %+v", c)
			}
			if c.Manual && c.Score() != 1 || !c.Manual && c.Score() != c.IoU {
				t.Fatalf("bad score %+v", c)
			}
		}
	}
	// A box re-detected exactly is carried as manual.
	box := Box{10, 10, 60, 60}
	out := CarryOver([]Assignment{{Cluster: 7, Box: box}}, []Box{{200, 200, 250, 250}, box}, []bool{true, true})
	if len(out) != 1 || out[0].Face != 1 || !out[0].Manual || out[0].Cluster != 7 {
		t.Errorf("exact re-detection: %+v", out)
	}
	// A weak overlap is surfaced as an automatic member scored by its IoU.
	out = CarryOver([]Assignment{{Cluster: 7, Box: box}}, []Box{{40, 40, 90, 90}}, []bool{true})
	if len(out) != 1 || out[0].Manual || out[0].Score() != out[0].IoU {
		t.Errorf("weak overlap: %+v", out)
	}
	// The best pair goes first: two assignments over one face, the closer wins.
	out = CarryOver([]Assignment{{Cluster: 1, Box: Box{0, 0, 10, 10}}, {Cluster: 2, Box: Box{1, 1, 11, 11}}}, []Box{{1, 1, 11, 11}}, []bool{true})
	if len(out) != 1 || out[0].Cluster != 2 {
		t.Errorf("best pair: %+v", out)
	}
}

func TestBoxJSONRoundTripAndLegacyKeys(t *testing.T) {
	b := Box{10, 20, 40, 80}
	got, ok := ParseBox(b.JSON())
	if !ok || got != b {
		t.Errorf("round trip: %v %v", got, ok)
	}
	if got, ok := ParseBox([]byte(`{"x1":1,"y1":2,"x2":3,"y2":4}`)); !ok || got != (Box{1, 2, 3, 4}) {
		t.Errorf("corners: %v %v", got, ok)
	}
	if _, ok := ParseBox([]byte(`{"x":1}`)); ok {
		t.Error("a partial box parsed")
	}
	if _, ok := ParseBox([]byte(`nope`)); ok {
		t.Error("garbage parsed")
	}
}

func TestVectorFormulas(t *testing.T) {
	if CosDistance([]float32{1, 0}, []float32{1, 0}) != 0 || CosDistance([]float32{1, 0}, []float32{0, 1}) != 1 {
		t.Error("cos distance of unit vectors")
	}
	if CosDistance(nil, nil) != 1 || CosDistance([]float32{0, 0}, []float32{1, 0}) != 1 || CosDistance([]float32{1}, []float32{1, 0}) != 1 {
		t.Error("a zero or mismatched vector is distance 1")
	}
	if CosineSimilarity([]float32{1, 0}, []float32{-1, 0}) != 0 || CosineSimilarity(nil, nil) != 0 {
		t.Error("similarity is clamped at 0")
	}
	if ClampSimilarity(1.5) != 1 || ClampSimilarity(-1) != 0 || ClampSimilarity(0.25) != 0.25 {
		t.Error("clamp")
	}
	if !IsCandidate([]float32{1}, 0.7) || IsCandidate([]float32{1}, 0.69) || IsCandidate(nil, 0.9) {
		t.Error("candidate")
	}
}

func TestRepresentativeOrderIsTotal(t *testing.T) {
	r := newRng(3)
	for i := 0; i < 1000; i++ {
		mk := func(n int) Candidate {
			return Candidate{ID: FaceID(n), Primary: r.Intn(2) == 0, Conf: float64(r.Intn(3)) / 2, Size: int64(r.Intn(3))}
		}
		a, b := mk(1), mk(2)
		if BetterRepresentative(a, b) == BetterRepresentative(b, a) {
			t.Fatalf("not a strict order: %+v %+v", a, b)
		}
	}
}

func TestSetsAndNames(t *testing.T) {
	if got := MergeSet(1, []ClusterID{2, 1, 3, 2}); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("MergeSet = %v", got)
	}
	if got := UniqueClusters([]ClusterID{3, 1, 3, 2}); len(got) != 3 || got[0] != 1 || got[2] != 3 {
		t.Errorf("UniqueClusters = %v", got)
	}
	blank, ann := " ", " Ann "
	if NormalizeName(nil) != nil || NormalizeName(&blank) != nil || *NormalizeName(&ann) != "Ann" {
		t.Error("NormalizeName")
	}
}
