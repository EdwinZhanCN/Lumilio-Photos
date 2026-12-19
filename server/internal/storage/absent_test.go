package storage

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
)

// cellOf reads one cell of a table: its `-> state` outcomes, whether it
// deletes, and whether it refuses.
func cellOf[S, E comparable](t *table.Table[S, E], s S, e E) (to []S, deletes, refuses bool) {
	outs, refusal := t.Step(s, e)
	for _, o := range outs {
		switch o.Kind {
		case table.To:
			to = append(to, o.State)
		case table.Deleted:
			deletes = true
		case table.Recomputed:
		}
	}
	return to, deletes, refusal != nil
}

var errFact = errors.New("the fact that selects the refusal")

// checkAbsent holds StepAbsent to every `(none)` cell of a table, no event
// exempt: a refusing cell answers notFound joined with a refusal of the
// `(none)` row, a `-> (none)` cell answers nil, any other cell an error that
// is neither.
func checkAbsent[S, E comparable](t *testing.T, tb *table.Table[S, E], none S, notFound error) {
	t.Helper()
	for _, ev := range tb.Events() {
		to, deletes, refuses := cellOf(tb, none, ev)
		err := StepAbsent(tb, none, ev, notFound)
		var r *table.Refusal
		switch {
		case refuses && len(to) == 0 && !deletes:
			if !errors.Is(err, notFound) || !errors.As(err, &r) || r.State != "(none)" || r.Event != fmt.Sprint(ev) {
				t.Errorf("%s (none) x %v = %v, want %v joined with the cell's refusal", tb.Name(), ev, err, notFound)
			}
		case !refuses && !deletes && len(to) == 1 && to[0] == none:
			if err != nil {
				t.Errorf("%s (none) x %v = %v, want nil (no row, nothing written)", tb.Name(), ev, err)
			}
		default:
			if err == nil || errors.Is(err, notFound) {
				t.Errorf("%s (none) x %v takes the event, yet StepAbsent = %v", tb.Name(), ev, err)
			}
		}
	}
}

func TestStepAbsentHoldsEveryNoneCell(t *testing.T) {
	checkAbsent(t, LocationKindTable, LocationKindNone, ErrStorageLocationNotFound)
	checkAbsent(t, LocationStatusTable, LocationStatusNone, ErrStorageLocationNotFound)
	checkAbsent(t, ReachabilityTable, ReachNone, ErrRepositoryNotFound)
	checkAbsent(t, HostActionTable, HostActionNone, ErrHostActionNotFound)
}

// The creating events of the three machines insert the state their `(none)`
// cell names, and the fact a cell refuses on selects its refusal.
func TestStepCreateOfEveryCreatingEvent(t *testing.T) {
	cases := []struct {
		name    string
		create  func(error) (string, error)
		want    string
		refuses bool
	}{
		{"kind ensure-default", wrap(LocationKindTable, LocationKindNone, LocationKindOnEnsureDefault), "default", true},
		{"kind add-external", wrap(LocationKindTable, LocationKindNone, LocationKindOnAddExternal), "external", true},
		{"kind replace-unused-default", wrap(LocationKindTable, LocationKindNone, LocationKindOnReplaceUnusedDefault), "default", true},
		{"status register", wrap(LocationStatusTable, LocationStatusNone, LocationStatusOnRegister), "active", false},
		{"reachability create", wrap(ReachabilityTable, ReachNone, ReachOnCreate), "active", true},
		{"host-action N Create", wrap(HostActionTable, HostActionNone, HostActionOnNCreate), "pending", false},
	}
	for _, c := range cases {
		got, err := c.create(nil)
		if err != nil || got != c.want {
			t.Errorf("%s = %q, %v; want %q", c.name, got, err, c.want)
		}
		_, err = c.create(errFact)
		var r *table.Refusal
		switch {
		case c.refuses && (!errors.Is(err, errFact) || !errors.As(err, &r) || r.State != "(none)"):
			t.Errorf("%s with the fact = %v, want the fact joined with the (none) cell's refusal", c.name, err)
		case !c.refuses && (err == nil || errors.Is(err, errFact)):
			t.Errorf("%s with the fact = %v, want an error that is not the fact: the cell has no refusal", c.name, err)
		}
	}
	// An event whose (none) cell refuses inserts nothing.
	if _, err := StepCreate(LocationKindTable, LocationKindNone, LocationKindOnDelete, nil); err == nil {
		t.Error("(none) x delete inserted a row")
	}
	if _, err := StepCreate(ReachabilityTable, ReachNone, ReachOnCrashRestart, nil); err == nil {
		t.Error("(none) x crash-restart inserted a row")
	}
}

func wrap[S ~string, E comparable](tb *table.Table[S, E], none S, ev E) func(error) (string, error) {
	return func(refuse error) (string, error) {
		s, err := StepCreate(tb, none, ev, refuse)
		return string(s), err
	}
}

// path-cutover and reconnect-commit: every row of the machine, with and
// without the fact. The maintenance row moves without it and refuses with
// it; every other row refuses either way with its own refusal, never the
// fact's (amendment 504).
func TestStepToCutoverAndReconnectCommit(t *testing.T) {
	for _, s := range ReachabilityTable.States() {
		to, _, refuses := cellOf(ReachabilityTable, s, ReachOnPathCutover)
		leads := len(to) == 1 && to[0] == ReachMaintenance
		for _, fact := range []error{nil, errFact} {
			err := StepTo(ReachabilityTable, s, ReachOnPathCutover, ReachMaintenance, fact)
			switch {
			case leads && fact == nil:
				if err != nil {
					t.Errorf("%s x path-cutover = %v", s, err)
				}
			case leads:
				if !refuses || !errors.Is(err, errFact) || !Refused(err) {
					t.Errorf("%s x path-cutover with another row at the path = %v", s, err)
				}
			default:
				if !Refused(err) || errors.Is(err, errFact) {
					t.Errorf("%s x path-cutover = %v, want the row's own refusal", s, err)
				}
			}
		}
		if s == ReachMaintenance && (!leads || !refuses) {
			t.Errorf("maintenance x path-cutover is not `-> maintenance ; refused`")
		}
	}
	for _, s := range LocationStatusTable.States() {
		to, _, refuses := cellOf(LocationStatusTable, s, LocationStatusOnReconnectCommit)
		leads := len(to) == 1 && to[0] == LocationStatusActive
		for _, fact := range []error{nil, errFact} {
			err := StepTo(LocationStatusTable, s, LocationStatusOnReconnectCommit, LocationStatusActive, fact)
			switch {
			case leads && fact == nil:
				if err != nil {
					t.Errorf("%s x reconnect-commit = %v", s, err)
				}
			case leads:
				if !refuses || !errors.Is(err, errFact) || !Refused(err) {
					t.Errorf("%s x reconnect-commit with another Location at the path = %v", s, err)
				}
			default:
				if !Refused(err) || errors.Is(err, errFact) {
					t.Errorf("%s x reconnect-commit = %v, want the row's own refusal", s, err)
				}
			}
		}
		if s == LocationStatusMaintenance && (!leads || !refuses) {
			t.Errorf("maintenance x reconnect-commit is not `-> active ; refused`")
		}
	}
	// A cell that leads to the target but has no refusal does not answer the fact.
	if err := StepTo(LocationStatusTable, LocationStatusOffline, LocationStatusOnRegister, LocationStatusActive, errFact); err == nil || errors.Is(err, errFact) {
		t.Errorf("offline x register with a fact = %v", err)
	}
}

func TestStepDeleteSelectsTheRefusal(t *testing.T) {
	if err := StepDelete(LocationKindTable, LocationKindExternal, LocationKindOnDelete, nil); err != nil {
		t.Errorf("external x delete = %v", err)
	}
	if err := StepDelete(LocationKindTable, LocationKindExternal, LocationKindOnDelete, errFact); !errors.Is(err, errFact) || !Refused(err) {
		t.Errorf("external x delete with a child = %v", err)
	}
	if err := StepDelete(LocationKindTable, LocationKindDefault, LocationKindOnDelete, nil); !Refused(err) {
		t.Errorf("default x delete = %v", err)
	}
	if err := StepDelete(LocationStatusTable, LocationStatusOffline, LocationStatusOnDelete, errFact); err == nil || errors.Is(err, errFact) {
		t.Errorf("offline x delete has no refusal, yet answered %v", err)
	}
}

// The two outcomes of `default` x replace-unused-default and `(none)` x
// replace-unused-default are two cells: the delete of the old row and the
// insert of the fresh one (amendment 504), refused at a path another row
// holds (amendment 505).
func TestReplaceUnusedDefaultIsTwoCells(t *testing.T) {
	to, deletes, _ := cellOf(LocationKindTable, LocationKindDefault, LocationKindOnReplaceUnusedDefault)
	if len(to) != 0 || !deletes {
		t.Errorf("default x replace-unused-default = %v, deletes %v; want the delete only", to, deletes)
	}
	to, deletes, refuses := cellOf(LocationKindTable, LocationKindNone, LocationKindOnReplaceUnusedDefault)
	if len(to) != 1 || to[0] != LocationKindDefault || deletes || !refuses {
		t.Errorf("(none) x replace-unused-default = %v, %v, %v; want -> default ; refused", to, deletes, refuses)
	}
}

func TestPathsOverlap(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"/mnt/a", "/mnt/a", true},
		{"/mnt/a", "/mnt/a/b", true},
		{"/mnt/a/b", "/mnt/a", true},
		{"/mnt/a", "/mnt/ab", false},
		{"/mnt/ab", "/mnt/a", false},
		{"/mnt/a", "/mnt/b", false},
		{"/mnt/a/..x", "/mnt/a", true},
		{"/", "/mnt", true},
	}
	for _, c := range cases {
		if got := PathsOverlap(c.a, c.b); got != c.want {
			t.Errorf("PathsOverlap(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestPathsOverlapUncleanPaths(t *testing.T) {
	if !PathsOverlap("/mnt/a/", "/mnt/a/b") || PathsOverlap("/mnt/a/../b", "/mnt/a") || !PathsOverlap("/mnt/./a", "/mnt/a") {
		t.Error("paths are compared cleaned")
	}
}
