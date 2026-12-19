package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// admitCase is one add of the fixture admitFixture writes: the default 1001
// at /data and the external 1002 at /mnt/e.
type admitCase struct {
	name     string
	n        uint64
	path     string
	markedAt string
	sentinel error  // the refusal's sentinel; nil with state "" admits
	state    string // the instance's state the cell is stepped in
	conflict []string
	found    bool // admitted with the instance's own row at the path
}

var admitCases = []admitCase{
	// Another row holds the path: first, before the overlap the held path also is.
	{name: "held by default, no row", n: 1500, path: "/data", sentinel: storage.ErrStorageLocationInvalid, state: "(none)"},
	{name: "held by external, no row", n: 1500, path: "/mnt/e", sentinel: storage.ErrStorageLocationInvalid, state: "(none)"},
	{name: "held by default, external id", n: 1002, path: "/data", sentinel: storage.ErrStorageLocationInvalid, state: "external"},
	{name: "held by external, default id", n: 1001, path: "/mnt/e", sentinel: storage.ErrStorageLocationInvalid, state: "default"},
	// The instance's own row at the path: admitted, answered unchanged.
	{name: "own default", n: 1001, path: "/data", found: true},
	{name: "own external", n: 1002, path: "/mnt/e", found: true},
	// The overlap, before the identity registered elsewhere.
	{name: "overlap, no row", n: 1500, path: "/data/sub", sentinel: storage.ErrStorageLocationOverlap, state: "(none)"},
	{name: "overlap, external id", n: 1002, path: "/data/sub", sentinel: storage.ErrStorageLocationOverlap, state: "external"},
	{name: "overlap, default id", n: 1001, path: "/mnt/e/in", sentinel: storage.ErrStorageLocationOverlap, state: "default"},
	// The identity registered elsewhere: relocate, none while the registered
	// root still carries the marker.
	{name: "identity elsewhere", n: 1002, path: "/mnt/f", state: "external", conflict: []string{"relocate"}},
	{name: "identity elsewhere, still marked", n: 1002, path: "/mnt/f", markedAt: "/mnt/e", state: "external", conflict: []string{}},
	{name: "identity elsewhere, marked at the new path", n: 1002, path: "/mnt/f", markedAt: "/mnt/f", state: "external", conflict: []string{"relocate"}},
	{name: "default identity elsewhere", n: 1001, path: "/srv/d", state: "default", conflict: []string{"relocate"}},
	// No row, a free path: an insert to come.
	{name: "free path", n: 1500, path: "/mnt/g"},
}

func admitFixture(t *testing.T) *catalogtest.DB {
	t.Helper()
	d := open(t)
	defaultLocation(t, d)
	externalLocation(t, d, 1002, "/mnt/e")
	return d
}

func (c admitCase) location() store.NewLocation {
	return store.NewLocation{ID: id.Nth(c.n), Name: "x", Path: c.path, MarkedAt: c.markedAt}
}

func (c admitCase) refuses() bool { return c.state != "" }

// checkRefusal says err is c's refusal: the sentinel (or the conflict) joined
// with the add-external cell's refusal in c.state.
func (c admitCase) checkRefusal(t *testing.T, err error) {
	t.Helper()
	refusedIn(t, err, c.sentinel, c.state)
	var conflict *storage.LocationConflictError
	isConflict := errors.As(err, &conflict)
	if (c.conflict != nil) != isConflict {
		t.Fatalf("%s: err = %v, conflict wanted: %v", c.name, err, c.conflict != nil)
	}
	if isConflict && (conflict.LocationID != id.Nth(c.n).String() || conflict.RequestedPath != c.path || len(conflict.Actions) != len(c.conflict) ||
		(len(c.conflict) == 1 && conflict.Actions[0] != c.conflict[0])) {
		t.Fatalf("%s: conflict = %+v, want actions %v", c.name, conflict, c.conflict)
	}
}

// AdmitExternal answers each refusal of the instance's add-external cell in
// the cell's order, or admits (amendment 535). It cannot write: its type is a
// db.Read, whose db.Query has no Exec.
func TestAdmitExternalRefusalsInTheCellsOrder(t *testing.T) {
	d := admitFixture(t)
	for _, c := range admitCases {
		got, err := catalogtest.Read(t, d, locs.AdmitExternal(c.location()))
		switch {
		case c.refuses():
			c.checkRefusal(t, err)
		case err != nil:
			t.Fatalf("%s: admit = %v", c.name, err)
		case got.Found != c.found:
			t.Fatalf("%s: admit found = %v, want %v", c.name, got.Found, c.found)
		case c.found && (got.Location.ID != id.Nth(c.n) || got.Location.Path != c.path):
			t.Fatalf("%s: admitted row = %+v", c.name, got.Location)
		}
	}
}

// The free path's admission is `(none)` x add-external, not a constant
// (DESIGN.md:531-536): a cell that refuses is refused by both the admit and
// the add, and a cell that leads elsewhere inserts that kind.
func TestAdmitExternalFreePathStepsTheNoneCell(t *testing.T) {
	free := store.NewLocation{ID: id.Nth(1500), Name: "x", Path: "/mnt/g"}
	t.Run("refused", func(t *testing.T) {
		d := admitFixture(t)
		withLocationKindCell(t, table.Refuse[storage.LocationKind, storage.LocationKindEvent](storage.LocationKindNone, storage.LocationKindOnAddExternal, "swapped"))
		_, aerr := catalogtest.Read(t, d, locs.AdmitExternal(free))
		swappedRefusal(t, aerr, "(none)")
		_, werr := catalogtest.Write(t, d, locs.AddExternal(free))
		swappedRefusal(t, werr, "(none)")
	})
	t.Run("another kind", func(t *testing.T) {
		d := open(t)
		withLocationKindCell(t, table.Go(storage.LocationKindNone, storage.LocationKindOnAddExternal, storage.LocationKindDefault))
		if got, err := catalogtest.Read(t, d, locs.AdmitExternal(free)); err != nil || got.Found {
			t.Fatalf("admit = %+v, %v", got, err)
		}
		added, err := catalogtest.Write(t, d, locs.AddExternal(free))
		if err != nil || !added.Created || added.Location.Kind != storage.LocationKindDefault {
			t.Fatalf("add = %+v, %v; want a created default row", added, err)
		}
	})
}

// The instance's own row at the path is admitted by its kind's add-external
// cell (DESIGN.md:531-536): a cell that refuses refuses the admit and the add.
func TestAdmitExternalOwnRowStepsItsKindsCell(t *testing.T) {
	for _, c := range []struct {
		kind storage.LocationKind
		n    uint64
		path string
	}{{storage.LocationKindDefault, 1001, "/data"}, {storage.LocationKindExternal, 1002, "/mnt/e"}} {
		t.Run(string(c.kind), func(t *testing.T) {
			d := admitFixture(t)
			withLocationKindCell(t, table.Refuse[storage.LocationKind, storage.LocationKindEvent](c.kind, storage.LocationKindOnAddExternal, "swapped"))
			own := store.NewLocation{ID: id.Nth(c.n), Name: "x", Path: c.path}
			_, aerr := catalogtest.Read(t, d, locs.AdmitExternal(own))
			swappedRefusal(t, aerr, string(c.kind))
			_, werr := catalogtest.Write(t, d, locs.AddExternal(own))
			swappedRefusal(t, werr, string(c.kind))
		})
	}
}

// swappedRefusal says err is the swapped add-external cell's refusal in state.
func swappedRefusal(t *testing.T, err error, state string) {
	t.Helper()
	var r *table.Refusal
	if !errors.As(err, &r) || r.Machine != "storage-location-kind" || r.Event != "add-external" || r.State != state || r.Reason != "swapped" {
		t.Fatalf("err = %v, want the swapped storage-location-kind %s x add-external refusal", err, state)
	}
}

// withLocationKindCell replaces one cell of storage.LocationKindTable until
// the test ends, to show that a store function takes its outcome from the
// cell. No test of this package runs in parallel.
func withLocationKindCell(t *testing.T, c table.Cell[storage.LocationKind, storage.LocationKindEvent]) {
	t.Helper()
	orig := storage.LocationKindTable
	var cells []table.Cell[storage.LocationKind, storage.LocationKindEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[storage.LocationKind, storage.LocationKindEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			cells = append(cells, cell)
		}
	}
	storage.LocationKindTable = table.New("storage-location-kind", orig.States(), orig.Events(), cells...)
	t.Cleanup(func() { storage.LocationKindTable = orig })
}

// AdmitExternal and AddExternal share one decision: on the same rows, each
// case is refused by both with the same refusal, or admitted by both, the
// instance's own row answered by both and an insert by AddExternal only.
func TestAdmitExternalAndAddExternalAgree(t *testing.T) {
	for _, c := range admitCases {
		t.Run(c.name, func(t *testing.T) {
			d := admitFixture(t)
			admitted, aerr := catalogtest.Read(t, d, locs.AdmitExternal(c.location()))
			added, werr := catalogtest.Write(t, d, locs.AddExternal(c.location()))
			if (aerr == nil) != (werr == nil) {
				t.Fatalf("admit = %v, add = %v", aerr, werr)
			}
			if aerr != nil {
				var ar, wr *table.Refusal
				if aerr.Error() != werr.Error() || !errors.As(aerr, &ar) || !errors.As(werr, &wr) || *ar != *wr {
					t.Fatalf("admit = %v, add = %v", aerr, werr)
				}
				var ac, wc *storage.LocationConflictError
				if errors.As(aerr, &ac) != errors.As(werr, &wc) || (ac != nil && !sameConflict(ac, wc)) {
					t.Fatalf("conflicts differ: admit %+v, add %+v", ac, wc)
				}
				c.checkRefusal(t, werr)
				return
			}
			if admitted.Found == added.Created {
				t.Fatalf("admit found = %v, add created = %v", admitted.Found, added.Created)
			}
			if admitted.Found && !sameLocations([]storage.Location{admitted.Location}, []storage.Location{added.Location}) {
				t.Fatalf("admit answered %+v, add %+v", admitted.Location, added.Location)
			}
			if !added.Created && added.Location.Path != c.path {
				t.Fatalf("add = %+v", added)
			}
		})
	}
}

func sameLocations(a, b []storage.Location) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.ID != y.ID || x.Name != y.Name || x.Path != y.Path || x.Kind != y.Kind || x.Status != y.Status ||
			x.MountFingerprint != y.MountFingerprint || !x.CreatedAt.Equal(y.CreatedAt) || !x.UpdatedAt.Equal(y.UpdatedAt) {
			return false
		}
	}
	return true
}

func sameConflict(a, b *storage.LocationConflictError) bool {
	if a.LocationID != b.LocationID || a.RegisteredPath != b.RegisteredPath || a.RequestedPath != b.RequestedPath || len(a.Actions) != len(b.Actions) {
		return false
	}
	for i := range a.Actions {
		if a.Actions[i] != b.Actions[i] {
			return false
		}
	}
	return true
}
