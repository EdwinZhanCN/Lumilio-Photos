package ops

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
)

// The rows of the startup decision tables of lifecycle-operation that this
// unit implements, one cell each.
func TestDecideRename(t *testing.T) {
	rid, other := id.Nth(1), id.Nth(2)
	cases := []struct {
		name string
		f    renameFacts
		want journal.Verdict
	}{
		{"row gone", renameFacts{}, journal.CannotDecide},
		{"marker not valid", renameFacts{RowFound: true, RowName: "a"}, journal.CannotDecide},
		{"marker of another repository", renameFacts{RowFound: true, MarkerValid: true, MarkerID: other, RowName: "a", MarkerName: "b"}, journal.CannotDecide},
		{"old on both", renameFacts{RowFound: true, MarkerValid: true, MarkerID: rid, RowName: "a", MarkerName: "a"}, journal.RollForward},
		{"new on the marker only", renameFacts{RowFound: true, MarkerValid: true, MarkerID: rid, RowName: "a", MarkerName: "b"}, journal.RollForward},
		{"new on the row only", renameFacts{RowFound: true, MarkerValid: true, MarkerID: rid, RowName: "b", MarkerName: "a"}, journal.RollForward},
		{"new on both", renameFacts{RowFound: true, MarkerValid: true, MarkerID: rid, RowName: "b", MarkerName: "b"}, journal.Finished},
	}
	for _, c := range cases {
		if got := decideRename(c.f, rid, "b"); got.Verdict != c.want {
			t.Errorf("%s: verdict %d, want %d (%s)", c.name, got.Verdict, c.want, got.Reason)
		}
	}
}

func TestDecideDetach(t *testing.T) {
	if got := decideDetach(false); got.Verdict != journal.Finished {
		t.Errorf("row gone: %d", got.Verdict)
	}
	if got := decideDetach(true); got.Verdict != journal.RollBack {
		t.Errorf("row present: %d", got.Verdict)
	}
}

func TestValidateName(t *testing.T) {
	long := make([]rune, 81)
	for i := range long {
		long[i] = 'a'
	}
	for name, ok := range map[string]bool{
		"Holiday": true, "Familie é": true, "": false, " lead": false, "trail ": false, "tab\there": false,
		string(long): false, string(long[:80]): true, "bad\xff": false,
	} {
		if err := ValidateName(name); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestDecideCreate(t *testing.T) {
	cases := []struct {
		name string
		f    createFacts
		want journal.Verdict
	}{
		{"row, marker and path agree", createFacts{RowFound: true, PathEqual: true, MarkerValid: true, MarkerOf: true}, journal.Finished},
		{"row present, marker of another identity", createFacts{RowFound: true, PathEqual: true, MarkerValid: true}, journal.CannotDecide},
		{"row present, no valid marker", createFacts{RowFound: true, PathEqual: true}, journal.CannotDecide},
		{"row present at another path", createFacts{RowFound: true, MarkerValid: true, MarkerOf: true}, journal.CannotDecide},
		{"no row, another identity at the target", createFacts{MarkerValid: true}, journal.CannotDecide},
		{"no row, our marker", createFacts{MarkerValid: true, MarkerOf: true}, journal.RollBack},
		{"no row, no marker", createFacts{}, journal.RollBack},
	}
	for _, c := range cases {
		if got := decideCreate(c.f); got.Verdict != c.want {
			t.Errorf("%s: %d (%s), want %d", c.name, got.Verdict, got.Reason, c.want)
		}
	}
}

func TestDecideRegister(t *testing.T) {
	cases := []struct {
		name string
		f    registerFacts
		want journal.Verdict
	}{
		{"row, marker and path agree", registerFacts{RowFound: true, PathEqual: true, MarkerValid: true, MarkerOf: true}, journal.Finished},
		{"row present, marker does not match", registerFacts{RowFound: true, PathEqual: true, MarkerValid: true}, journal.CannotDecide},
		{"row at another path", registerFacts{RowFound: true, MarkerValid: true, MarkerOf: true}, journal.CannotDecide},
		{"no row, marker present", registerFacts{MarkerValid: true, MarkerOf: true}, journal.RollBack},
		{"no row, previous identity in the marker (a copy)", registerFacts{MarkerValid: true}, journal.RollBack},
		{"no row, no marker", registerFacts{}, journal.RollBack},
	}
	for _, c := range cases {
		if got := decideRegister(c.f); got.Verdict != c.want {
			t.Errorf("%s: %d (%s), want %d", c.name, got.Verdict, got.Reason, c.want)
		}
	}
}

func TestDecideReconnect(t *testing.T) {
	cases := []struct {
		name  string
		found bool
		row   string
		want  journal.Verdict
	}{
		{"row at the new path", true, "/new", journal.RollForward},
		{"row at the old path", true, "/old", journal.RollBack},
		{"row at neither", true, "/elsewhere", journal.CannotDecide},
		{"row gone", false, "", journal.CannotDecide},
	}
	for _, c := range cases {
		if got := decideReconnect(c.found, c.row, "/old", "/new"); got.Verdict != c.want {
			t.Errorf("%s: %d (%s), want %d", c.name, got.Verdict, got.Reason, c.want)
		}
	}
}

// The marker row and the rows of the relocation's recovery (legacy
// lifecycle_operation.go:825-881; amendment 480), one cell each.
func TestDecideLocationMove(t *testing.T) {
	cases := []struct {
		name string
		f    locationMoveFacts
		want journal.Verdict
	}{
		{"row 1: undo pending, at the old path, over a missing marker", locationMoveFacts{UndoPending: true, RowFound: true, AtOld: true}, journal.RollBack},
		{"row 1: undo pending, at the old path, marker there", locationMoveFacts{UndoPending: true, MarkerOf: true, RowFound: true, AtOld: true}, journal.RollBack},
		{"row 2: undo pending, at the new path, over a missing marker", locationMoveFacts{UndoPending: true, RowFound: true, AtNew: true}, journal.CannotDecide},
		{"row 2: undo pending, at the new path", locationMoveFacts{UndoPending: true, MarkerOf: true, RowFound: true, AtNew: true}, journal.CannotDecide},
		{"row 2: undo pending, not registered", locationMoveFacts{UndoPending: true, MarkerOf: true}, journal.CannotDecide},
		{"row 2: undo pending, at neither path", locationMoveFacts{UndoPending: true, MarkerOf: true, RowFound: true}, journal.CannotDecide},
		{"the new root's marker is not the Location's, the row at the old path", locationMoveFacts{RowFound: true, AtOld: true}, journal.CannotDecide},
		{"the new root's marker is not the Location's, the row at the new path", locationMoveFacts{RowFound: true, AtNew: true}, journal.CannotDecide},
		{"marker, no row", locationMoveFacts{MarkerOf: true}, journal.CannotDecide},
		{"marker, the row at the new path", locationMoveFacts{MarkerOf: true, RowFound: true, AtNew: true}, journal.Finished},
		{"marker, the row at the old path", locationMoveFacts{MarkerOf: true, RowFound: true, AtOld: true}, journal.RollForward},
		{"marker, the row elsewhere", locationMoveFacts{MarkerOf: true, RowFound: true}, journal.CannotDecide},
	}
	for _, c := range cases {
		if got := decideLocationMove(c.f); got.Verdict != c.want {
			t.Errorf("%s: %d (%s), want %d", c.name, got.Verdict, got.Reason, c.want)
		}
	}
}

// The old rejectOverlappingStorageLocationExcept (legacy :1243-1257).
func TestOverlapping(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	locs := []storage.Location{{ID: a, Path: "/mnt/a"}, {ID: b, Path: "/mnt/b/deep"}}
	cases := []struct {
		name   string
		path   string
		except id.ID
		clash  bool
	}{
		{"equal", "/mnt/a", id.ID{}, true},
		{"inside one", "/mnt/a/x", id.ID{}, true},
		{"holding one", "/mnt/b", id.ID{}, true},
		{"a sibling with the same prefix", "/mnt/ab", id.ID{}, false},
		{"itself excepted", "/mnt/a", a, false},
		{"inside itself excepted", "/mnt/a/x", a, false},
		{"another one is still checked", "/mnt/a", b, true},
		{"apart", "/srv/a", id.ID{}, false},
	}
	for _, c := range cases {
		err := overlapping(locs, c.path, c.except)
		if (err != nil) != c.clash || (err != nil && !errors.Is(err, storage.ErrStorageLocationOverlap)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
