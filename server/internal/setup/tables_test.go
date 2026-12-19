package setup

import (
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// Every machine this package owns is compared with its file, cell by cell:
// the states, the events, and for each cell the next states and whether it
// refuses (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	tabletest.Conform(t, BootstrapTable)
	tabletest.Conform(t, PrimaryTable)
}

// observe is the facts after an event of setup-primary-state happened to the
// target. It is the model the table is checked against: every cell that does
// not refuse must be what AssessPrimary says of the facts after the event.
func observe(f PrimaryFacts, e PrimaryEvent) PrimaryFacts {
	switch e {
	case PrimaryOnMarkerWritten:
		f.Marker = MarkerValid
	case PrimaryOnMarkerCorrupted:
		f.Marker = MarkerCorrupt
	case PrimaryOnMarkerNewer:
		f.Marker = MarkerUnsupported
	case PrimaryOnFilesAdded:
		if f.Marker == MarkerAbsent {
			f.CanCreate = false
		}
	case PrimaryOnLayoutRemoved:
		if f.Marker == MarkerValid && !f.Registered && f.PrivateRoot == DirPresent {
			f.PrivateRoot = DirAbsent
		}
	case PrimaryOnLayoutRestored:
		if f.Marker == MarkerValid && !f.Registered {
			if f.PrivateRoot == DirAbsent {
				f.PrivateRoot = DirPresent
			}
			if f.Inbox == DirAbsent {
				f.Inbox = DirPresent
			}
		}
	case PrimaryOnRegistered:
		f.Marker, f.Registered = MarkerValid, true
	case PrimaryOnAccessLost:
		f.Access = AccessUnobservable
	}
	return f
}

// normalized keeps the facts the reader would read: the registration only for
// a valid marker, the layout only for a valid unregistered one, CanCreate only
// for an absent marker on supported storage.
func normalized(f PrimaryFacts) PrimaryFacts {
	if f.Marker != MarkerValid {
		f.Registered = false
	}
	if f.Marker != MarkerValid || f.Registered {
		f.PrivateRoot, f.Inbox = DirPresent, DirPresent
	}
	if f.Marker != MarkerAbsent || !f.Supported {
		f.CanCreate = false
	}
	return f
}

func allPrimaryFacts() []PrimaryFacts {
	var out []PrimaryFacts
	bools := []bool{false, true}
	for _, sup := range bools {
		for _, acc := range []PrimaryAccess{AccessUnobservable, AccessPresent, AccessAbsent} {
			for _, mk := range []MarkerReading{MarkerUnknown, MarkerAbsent, MarkerCorrupt, MarkerUnsupported, MarkerValid} {
				for _, can := range bools {
					for _, reg := range bools {
						for _, pr := range []DirReading{DirUnreadable, DirPresent, DirAbsent} {
							for _, in := range []DirReading{DirUnreadable, DirPresent, DirAbsent} {
								f := normalized(PrimaryFacts{Supported: sup, Access: acc, Marker: mk, CanCreate: can, Registered: reg, PrivateRoot: pr, Inbox: in})
								out = append(out, f)
							}
						}
					}
				}
			}
		}
	}
	return out
}

// The table and the function agree: from every fact set, after every event the
// table does not refuse, AssessPrimary names one of the cell's outcomes (or any
// state, for a recomputed cell). Every state is reached by some fact set.
func TestAssessPrimaryFollowsTheTable(t *testing.T) {
	reached := map[PrimaryState]bool{}
	for _, f := range allPrimaryFacts() {
		s, _ := AssessPrimary(f)
		reached[s] = true
		for _, e := range primaryTableEvents {
			outs, refusal := PrimaryTable.Step(s, e)
			if refusal != nil && len(outs) == 0 {
				continue
			}
			got, _ := AssessPrimary(normalized(observe(f, e)))
			ok := false
			for _, o := range outs {
				if o.Kind == table.Recomputed || (o.Kind == table.To && o.State == got) {
					ok = true
				}
			}
			if !ok {
				t.Errorf("facts %+v in %s after %s: AssessPrimary says %s, the cell allows %v", f, s, e, got, outs)
			}
		}
	}
	for _, s := range primaryTableStates {
		if !reached[s] {
			t.Errorf("no fact set assesses to %s", s)
		}
	}
}

// Only a valid, unregistered marker is ever adoptable, and the actions of a
// state always end with the fresh default (INV-03).
func TestPrimaryActionsAndAdoptability(t *testing.T) {
	for _, f := range allPrimaryFacts() {
		s, missing := AssessPrimary(f)
		acts := Actions(s)
		if acts[len(acts)-1] != ActionFreshElsewhere {
			t.Fatalf("%s: actions %v do not end with fresh_elsewhere", s, acts)
		}
		hasAdopt := false
		for _, a := range acts {
			hasAdopt = hasAdopt || a == ActionAdopt
		}
		if hasAdopt != Adoptable(s) {
			t.Fatalf("%s: adopt offered %v, Adoptable %v", s, hasAdopt, Adoptable(s))
		}
		if Adoptable(s) && (f.Marker != MarkerValid || f.Registered) {
			t.Fatalf("%+v is adoptable", f)
		}
		if (s == PrimaryLayoutRepairable) != (len(missing) > 0) {
			t.Fatalf("%s: missing %v", s, missing)
		}
		if s == PrimaryCreatable && (f.Marker != MarkerAbsent || !f.CanCreate) {
			t.Fatalf("%+v is creatable", f)
		}
	}
}

func TestAssessPrimaryOrder(t *testing.T) {
	base := PrimaryFacts{Supported: true, Access: AccessPresent, Marker: MarkerValid, PrivateRoot: DirPresent, Inbox: DirPresent}
	cases := []struct {
		name    string
		mutate  func(*PrimaryFacts)
		want    PrimaryState
		missing []string
	}{
		{"complete", func(*PrimaryFacts) {}, PrimaryAdoptable, nil},
		{"private root missing", func(f *PrimaryFacts) { f.PrivateRoot = DirAbsent }, PrimaryLayoutRepairable, []string{".lumilio"}},
		{"both missing, the old order", func(f *PrimaryFacts) { f.PrivateRoot, f.Inbox = DirAbsent, DirAbsent }, PrimaryLayoutRepairable, []string{".lumilio", "inbox"}},
		{"inbox unreadable", func(f *PrimaryFacts) { f.Inbox = DirUnreadable }, PrimaryUnavailable, nil},
		{"registered before layout", func(f *PrimaryFacts) { f.Registered, f.Inbox = true, DirUnreadable }, PrimaryRegistered, nil},
		{"unsupported storage first", func(f *PrimaryFacts) { f.Supported, f.Marker = false, MarkerCorrupt }, PrimaryUnavailable, nil},
		{"corrupt marker", func(f *PrimaryFacts) { f.Marker = MarkerCorrupt }, PrimaryMarkerInvalid, nil},
		{"newer marker", func(f *PrimaryFacts) { f.Marker = MarkerUnsupported }, PrimaryMarkerUnsupported, nil},
		{"marker unreadable", func(f *PrimaryFacts) { f.Marker = MarkerUnknown }, PrimaryUnavailable, nil},
		{"no marker, empty", func(f *PrimaryFacts) { f.Marker, f.Access, f.CanCreate = MarkerAbsent, AccessAbsent, true }, PrimaryCreatable, nil},
		{"no marker, files", func(f *PrimaryFacts) { f.Marker = MarkerAbsent }, PrimaryNonemptyUnmarked, nil},
		{"stat denied", func(f *PrimaryFacts) { f.Access = AccessUnobservable }, PrimaryUnavailable, nil},
	}
	for _, c := range cases {
		f := base
		c.mutate(&f)
		got, missing := AssessPrimary(f)
		if got != c.want || len(missing) != len(c.missing) {
			t.Errorf("%s: got %s %v, want %s %v", c.name, got, missing, c.want, c.missing)
			continue
		}
		for i := range missing {
			if missing[i] != c.missing[i] {
				t.Errorf("%s: missing %v, want %v", c.name, missing, c.missing)
			}
		}
	}
}
