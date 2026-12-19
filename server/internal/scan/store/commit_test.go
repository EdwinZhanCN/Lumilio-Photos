package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/upload"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// running makes a scan of the Repository and starts it.
func (w *world) running(repository id.ID) scan.Scan {
	w.t.Helper()
	q := must(w, scans.Request(repository, req(scan.TriggerManual, "")))
	b := must(w, scans.Begin(repository))
	if !b.Started || b.Scan.ID != q.Scan.ID {
		w.t.Fatalf("begin: %+v", b)
	}
	return *b.Scan
}

func seenFile(key string, size, mtime int64) scan.Seen {
	return scan.Seen{Path: key, Key: key, Kind: asset.File, Stat: asset.Stat{Size: size, MtimeNS: mtime, CheckedNS: 100}}
}

func (w *world) insertAsset(user owner.UserID, repository id.ID, name string) assetstoretest.Inserted {
	w.t.Helper()
	return must(w, func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repository, Name: name})
	})
}

func rowOf(e assetstore.Entry) scan.Row {
	return scan.Row{ID: e.ID, Revision: e.Revision, Path: e.Path, PathKey: e.PathKey, Kind: e.Kind, State: e.State, Stat: e.Stat, Bound: !e.AssetID.IsZero()}
}

// rowOfAt is the row of the entry at key in the Repository, named by the path
// a caller claims for it.
func rowOfAt(w *world, repository id.ID, key, claimed string) scan.Row {
	w.t.Helper()
	e, ok := w.entry(repository, key)
	if !ok {
		w.t.Fatalf("no live entry %s", key)
	}
	r := rowOf(e)
	r.Path, r.PathKey = claimed, claimed
	return r
}

func TestApplyDirectoryInsertsObservesAndAdvances(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	cursor := "dir"
	got := must(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan: s.ID, Cursor: &cursor,
		Writes: []scan.Write{
			{Event: asset.EntryOnA1FileAppeared, Seen: scan.Seen{Path: "dir", Key: "dir", Kind: asset.Directory, Stat: asset.Stat{MtimeNS: 1, CheckedNS: 1}}},
			{Event: asset.EntryOnA1FileAppeared, Seen: seenFile("dir/a.jpg", 10, 5), ParentKey: "dir"},
		},
		Counters: scan.Counters{Seen: 2, NewEntries: 2},
	}))
	if got.Scan.State != scan.ScanWalking || got.Scan.Counters.Seen != 2 || got.Scan.ResumeAfter == nil || *got.Scan.ResumeAfter != "dir" {
		t.Fatalf("scan = %+v", got.Scan)
	}
	d, ok := w.entry(w.r1, "dir")
	f, fok := w.entry(w.r1, "dir/a.jpg")
	if !ok || !fok || d.Kind != asset.Directory || d.State != asset.EntryPresent || f.State != asset.EntryPendingHash || f.ParentKey != "dir" || f.Stat.Size != 10 {
		t.Fatalf("entries: %+v %+v", d, f)
	}
	// A change observes the row; a stale revision is skipped, not an error.
	res := must(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan: s.ID,
		Writes: []scan.Write{
			{Event: asset.EntryOnA2TupleChanged, Row: ptr(rowOf(f)), Seen: seenFile("dir/a.jpg", 11, 6)},
			{Event: asset.EntryOnA2TupleChanged, Row: ptr(rowOf(f)), Seen: seenFile("dir/a.jpg", 12, 7)},
		},
		Counters: scan.Counters{Seen: 1, Changed: 1},
	}))
	if res.Stale != 1 {
		t.Errorf("stale = %d", res.Stale)
	}
	if f2, _ := w.entry(w.r1, "dir/a.jpg"); f2.Stat.Size != 11 || f2.Revision != f.Revision+1 {
		t.Errorf("after observe: %+v", f2)
	}
	if res.Scan.Counters.Changed != 1 || res.Scan.Counters.Seen != 3 {
		t.Errorf("counters: %+v", res.Scan.Counters)
	}
}

// gone is a row proven absent: the proof names the row's Repository, path and
// kind, as ScanFS.ProveAbsent mints it (a test mints its own, rule proof-mint).
func gone(repository id.ID, r scan.Row, ev asset.EntryEvent) scan.Gone {
	return scan.Gone{Row: r, Event: ev, Absent: proof.MintAbsence(repository, r.Path, r.Kind == asset.Directory)}
}

// bind is BindKnownContent in the transaction of a test: its one caller,
// upload/compose.BindKnown, is built later.
func bind(scope owner.Scope, k store.KnownContent) db.Write[store.KnownBound] {
	return func(tx db.Tx) (store.KnownBound, error) { return store.BindKnownContent(tx, scope, k) }
}

// dir inserts a live directory row.
func (w *world) dir(repository id.ID, path string) assetstore.Entry {
	w.t.Helper()
	parent := ""
	if i := len(path) - 1; i >= 0 {
		for ; i >= 0 && path[i] != '/'; i-- {
		}
		if i > 0 {
			parent = path[:i]
		}
	}
	return must(w, func(tx db.Tx) (assetstore.Entry, error) {
		return assetstore.Entries{}.Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: repository, Path: path, PathKey: path, ParentKey: parent,
			Kind: asset.Directory, State: asset.EntryPresent, Stat: asset.Stat{MtimeNS: 1, CheckedNS: 1},
		})
	})
}

func ptr[T any](v T) *T { return &v }

func TestApplyDirectoryOfANonRunningScanWritesNothing(t *testing.T) {
	w := newWorld(t)
	q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	_, err := do(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan:   q.Scan.ID,
		Writes: []scan.Write{{Event: asset.EntryOnA1FileAppeared, Seen: seenFile("a.jpg", 1, 1)}},
	}))
	if !scan.Refused(err) {
		t.Fatalf("queued scan: %v", err)
	}
	if n := w.count("repository_entries", "1 = 1"); n != 0 {
		t.Errorf("a refused batch wrote %d entries", n)
	}
	must(w, scans.Begin(w.r1))
	must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Done}))
	if _, err := do(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: q.Scan.ID})); !scan.Refused(err) {
		t.Fatalf("completed scan: %v", err)
	}
	if _, err := do(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: id.Nth(55555)})); !errors.Is(err, scan.ErrNotFound) {
		t.Fatalf("no scan: %v", err)
	}
}

func TestApplyDirectoryRejectsAnUnknownEvent(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	_, err := do(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: s.ID, Writes: []scan.Write{{Event: asset.EntryOnB1HashBound}}}))
	if !errors.Is(err, scan.ErrInvalid) {
		t.Fatalf("event: %v", err)
	}
	_, err = do(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: s.ID, Writes: []scan.Write{{Event: asset.EntryOnA2TupleChanged}}}))
	if !errors.Is(err, scan.ErrInvalid) {
		t.Fatalf("observe without a row: %v", err)
	}
}

func TestApplyDirectoryVanishCounts(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	sole := w.insertAsset(w.alice, w.r1, "sole.jpg")
	// The same Asset in the other Repository: a copy that is present elsewhere.
	w.insertAsset(w.alice, w.r1, "copy.jpg")
	must(w, func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "copy.jpg"})
	})
	se, _ := w.entry(w.r1, "sole.jpg")
	ce, _ := w.entry(w.r1, "copy.jpg")
	unbound := must(w, func(tx db.Tx) (assetstore.Entry, error) {
		return assetstore.Entries{}.Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "new.jpg", PathKey: "new.jpg", Kind: asset.File,
			State: asset.EntryPendingHash, Stat: asset.Stat{Size: 1, MtimeNS: 1},
		})
	})
	got := must(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan: s.ID, Gone: []scan.Gone{
			gone(w.r1, rowOf(se), asset.EntryOnA6VanishedSoleCopy), gone(w.r1, rowOf(ce), asset.EntryOnA6VanishedSoleCopy),
			gone(w.r1, rowOf(unbound), asset.EntryOnA6VanishedSoleCopy),
		},
	}))
	if got.Vanished.Missing != 1 || got.Vanished.Moved != 1 || got.Stale != 0 {
		t.Fatalf("vanished = %+v stale %d", got.Vanished, got.Stale)
	}
	if got.Scan.Counters.Missing != 1 || got.Scan.Counters.Moved != 1 {
		t.Fatalf("scan counters = %+v", got.Scan.Counters)
	}
	if m := w.count("repository_entries", "asset_id = ?1 AND state = 'missing'", sole.Asset.String()); m != 1 {
		t.Errorf("sole entry not missing")
	}
	if _, ok := w.entry(w.r1, "copy.jpg"); ok {
		t.Errorf("the copy's entry stays")
	}
	if _, ok := w.entry(w.r1, "new.jpg"); ok {
		t.Errorf("an unbound entry stays")
	}
	// A row that is gone already is stale, not an error.
	again := must(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: s.ID, Gone: []scan.Gone{gone(w.r1, rowOf(unbound), asset.EntryOnA6VanishedSoleCopy)}}))
	if again.Stale != 1 {
		t.Errorf("stale = %d", again.Stale)
	}
}

// sweepOf is a page of the vanished directory dir under its own proof.
func sweepOf(w *world, scanID id.ID, dir string, rows []scan.Row, cursor *string) store.SweepCommit {
	d := scan.Row{Path: dir, PathKey: dir, Kind: asset.Directory}
	return store.SweepCommit{Scan: scanID, Directory: d, Absent: proof.MintAbsence(w.r1, dir, true), Rows: rows, Cursor: cursor}
}

func TestSweepMarksAPageAndSetsSweeping(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	w.dir(w.r1, "gone")
	a := w.insertAsset(w.alice, w.r1, "gone/a.jpg")
	e, _ := w.entry(w.r1, "gone/a.jpg")
	cursor := "gone"
	got := must(w, commits.Sweep(sweepOf(w, s.ID, "gone", []scan.Row{rowOf(e)}, &cursor)))
	if got.Scan.State != scan.ScanSweeping || got.Vanished.Missing != 1 || got.Scan.Counters.Missing != 1 || *got.Scan.ResumeAfter != "gone" {
		t.Fatalf("sweep: %+v", got)
	}
	if n := w.count("repository_entries", "asset_id = ?1 AND state = 'missing'", a.Asset.String()); n != 1 {
		t.Errorf("missing entries = %d", n)
	}
	// An empty page still goes through the table and keeps the sweep.
	if got := must(w, commits.Sweep(sweepOf(w, s.ID, "gone", nil, nil))); got.Scan.State != scan.ScanSweeping {
		t.Errorf("empty sweep: %+v", got.Scan)
	}
	// The next directory commit walks again.
	if got := must(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: s.ID})); got.Scan.State != scan.ScanWalking {
		t.Errorf("after sweep: %+v", got.Scan)
	}
	q := must(w, scans.Request(w.r2, req(scan.TriggerManual, "")))
	queued := sweepOf(w, q.Scan.ID, "gone", nil, nil)
	queued.Absent = proof.MintAbsence(w.r2, "gone", true)
	if _, err := do(w, commits.Sweep(queued)); !scan.Refused(err) {
		t.Errorf("sweep of a queued scan: %v", err)
	}
}

// liveUnder is one page of the rows the sweep of a directory lists.
func (w *world) liveUnder(directory, before string, limit int64) []scan.Row {
	w.t.Helper()
	es := view(w, db.Read[[]assetstore.Entry](func(q db.Query) ([]assetstore.Entry, error) {
		return assetstore.Entries{}.LiveUnder(q, w.r1, directory, before, limit)
	}))
	var rows []scan.Row
	for _, e := range es {
		rows = append(rows, rowOf(e))
	}
	return rows
}

func paths(rows []scan.Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Path)
	}
	return out
}

// A vanished two-level subtree is swept in LiveUnder pages, children before
// their directory, the vanished directory's own row last; a page that ends
// before it leaves it live (amendment 449).
func TestSweepOfASubtreeLeavesTheDirectoryRowLast(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	w.dir(w.r1, "d")
	w.dir(w.r1, "d/sub")
	w.insertAsset(w.alice, w.r1, "d/sub/a.jpg")
	w.insertAsset(w.alice, w.r1, "d/b.jpg")
	// Neighbours that sort around the subtree are not in it.
	w.insertAsset(w.alice, w.r1, "d.jpg")
	w.insertAsset(w.alice, w.r1, "dx.jpg")

	page1 := w.liveUnder("d", "", 2)
	if got := paths(page1); len(got) != 2 || got[0] != "d/sub/a.jpg" || got[1] != "d/sub" {
		t.Fatalf("page 1 = %v", got)
	}
	// A page of the directory row alone, while a live row is below it, leaves it.
	dir, _ := w.entry(w.r1, "d")
	early := must(w, commits.Sweep(sweepOf(w, s.ID, "d", []scan.Row{rowOf(dir)}, nil)))
	if early.Stale != 1 || early.Vanished.Missing != 0 {
		t.Fatalf("the directory row went before its children: %+v", early)
	}
	if _, ok := w.entry(w.r1, "d"); !ok {
		t.Fatal("a directory row with live rows below it was swept")
	}
	cursor := "d/sub"
	one := must(w, commits.Sweep(sweepOf(w, s.ID, "d", page1, &cursor)))
	if one.Vanished.Missing != 1 || one.Stale != 0 {
		t.Fatalf("page 1: %+v", one)
	}
	if _, ok := w.entry(w.r1, "d"); !ok {
		t.Fatal("the directory row is live until its page")
	}
	page2 := w.liveUnder("d", "d/sub", 10)
	if got := paths(page2); len(got) != 2 || got[0] != "d/b.jpg" || got[1] != "d" {
		t.Fatalf("page 2 = %v", got)
	}
	two := must(w, commits.Sweep(sweepOf(w, s.ID, "d", page2, nil)))
	if two.Vanished.Missing != 1 || two.Stale != 0 || two.Scan.Counters.Missing != 2 {
		t.Fatalf("page 2: %+v", two)
	}
	if rest := w.liveUnder("d", "", 10); len(rest) != 0 {
		t.Fatalf("live rows left under d: %v", paths(rest))
	}
	for _, key := range []string{"d.jpg", "dx.jpg"} {
		if _, ok := w.entry(w.r1, key); !ok {
			t.Errorf("%s was swept with d", key)
		}
	}
}

func TestSweepRefusals(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	w.dir(w.r1, "d")
	w.insertAsset(w.alice, w.r1, "d/a.jpg")
	row, _ := w.entry(w.r1, "d/a.jpg")
	dirRow := scan.Row{Path: "d", PathKey: "d", Kind: asset.Directory}
	ok := store.SweepCommit{Scan: s.ID, Directory: dirRow, Absent: proof.MintAbsence(w.r1, "d", true), Rows: []scan.Row{rowOf(row)}}
	cases := map[string]func(*store.SweepCommit){
		"no proof":                func(c *store.SweepCommit) { c.Absent = proof.Absence{} },
		"a file proof":            func(c *store.SweepCommit) { c.Absent = proof.MintAbsence(w.r1, "d", false) },
		"another path":            func(c *store.SweepCommit) { c.Absent = proof.MintAbsence(w.r1, "e", true) },
		"another Repository":      func(c *store.SweepCommit) { c.Absent = proof.MintAbsence(w.r2, "d", true) },
		"a file as the directory": func(c *store.SweepCommit) { c.Directory.Kind = asset.File },
		"the whole Repository":    func(c *store.SweepCommit) { c.Directory.Path = "" },
		"a row outside":           func(c *store.SweepCommit) { c.Rows = []scan.Row{{Path: "dx", PathKey: "dx"}} },
	}
	for name, mut := range cases {
		c := ok
		mut(&c)
		if _, err := do(w, commits.Sweep(c)); !errors.Is(err, scan.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, ok := w.entry(w.r1, "d/a.jpg"); !ok {
		t.Error("a refused sweep wrote")
	}
	// A row that is inside the swept directory by the page's own words but that
	// the proof does not cover (the entry is another path of the Repository, or
	// of another Repository) is refused by MarkMissing, which refuses the whole
	// page: the valid row before it stays live and the scan is not advanced.
	w.insertAsset(w.alice, w.r1, "elsewhere/b.jpg")
	w.insertAsset(w.alice, w.r2, "d/c.jpg")
	for name, entry := range map[string]scan.Row{
		"an entry of another path":       rowOfAt(w, w.r1, "elsewhere/b.jpg", "d/b.jpg"),
		"an entry of another Repository": rowOfAt(w, w.r2, "d/c.jpg", "d/c.jpg"),
	} {
		c := ok
		c.Rows = []scan.Row{rowOf(row), entry}
		if _, err := do(w, commits.Sweep(c)); !errors.Is(err, assetstore.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
		if _, live := w.entry(w.r1, "d/a.jpg"); !live {
			t.Errorf("%s: the page was partly applied", name)
		}
	}
	if got := view(w, scans.Get(w.r1, s.ID)); got.State != scan.ScanWalking {
		t.Errorf("a refused page advanced the scan: %v", got.State)
	}
}

func TestApplyDirectoryRefusesBeforeAnyStatement(t *testing.T) {
	w := newWorld(t)
	file := w.insertAsset(w.alice, w.r1, "a.jpg")
	w.dir(w.r1, "d")
	fileRow, _ := w.entry(w.r1, "a.jpg")
	dirRow, _ := w.entry(w.r1, "d")
	valid := gone(w.r1, rowOf(fileRow), asset.EntryOnA6VanishedSoleCopy)
	insert := scan.Write{Event: asset.EntryOnA1FileAppeared, Seen: seenFile("n.jpg", 1, 1)}
	cases := map[string]store.DirectoryCommit{
		"a directory row gone":  {Gone: []scan.Gone{valid, gone(w.r1, rowOf(dirRow), asset.EntryOnA6VanishedSoleCopy)}},
		"a directory row as A8": {Gone: []scan.Gone{gone(w.r1, rowOf(dirRow), asset.EntryOnA8KindChanged)}},
		"a zero proof":          {Gone: []scan.Gone{{Row: rowOf(fileRow), Event: asset.EntryOnA6VanishedSoleCopy}}},
		"a hash event":          {Gone: []scan.Gone{{Row: rowOf(fileRow), Event: asset.EntryOnB1HashBound, Absent: valid.Absent}}},
		"no event":              {Gone: []scan.Gone{{Row: rowOf(fileRow), Absent: valid.Absent}}},
		"a vanish as a write":   {Writes: []scan.Write{{Event: asset.EntryOnA8KindChanged, Row: ptr(rowOf(fileRow))}}},
		"an A7 vanish":          {Gone: []scan.Gone{{Row: rowOf(fileRow), Event: asset.EntryOnA7VanishedDropped, Absent: valid.Absent}}},
		"an A6 write":           {Writes: []scan.Write{{Event: asset.EntryOnA6VanishedSoleCopy, Row: ptr(rowOf(fileRow))}}},
		"an observation no row": {Writes: []scan.Write{insert, {Event: asset.EntryOnA3Unchanged}}},
	}
	for name, c := range cases {
		// No scan has this id: a refusal that comes first is ErrInvalid, not
		// ErrNotFound, so it was made before the scan was read.
		c.Scan = id.Nth(55555)
		if _, err := do(w, commits.ApplyDirectory(c)); !errors.Is(err, scan.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := w.count("assets", "asset_id = ?1", file.Asset.String()) + w.count("repository_entries", "state = 'present'"); n != 3 {
		t.Errorf("a refused batch changed the catalog: %d", n)
	}
}

func TestApplyDirectorySurfacesAProofThatDoesNotCoverTheRow(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	w.insertAsset(w.alice, w.r1, "a.jpg")
	row, _ := w.entry(w.r1, "a.jpg")
	r := rowOf(row)
	for name, p := range map[string]proof.Absence{
		"another path":       proof.MintAbsence(w.r1, "b.jpg", false),
		"another Repository": proof.MintAbsence(w.r2, "a.jpg", false),
		"the other kind":     proof.MintAbsence(w.r1, "a.jpg", true),
	} {
		_, err := do(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: s.ID, Gone: []scan.Gone{{Row: r, Event: asset.EntryOnA6VanishedSoleCopy, Absent: p}}}))
		if !errors.Is(err, assetstore.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, ok := w.entry(w.r1, "a.jpg"); !ok {
		t.Error("an uncovered proof made the row missing")
	}
}

// A8: the path holds a directory now. The file row goes missing (a bound sole
// copy) under a proof of the file kind and the new directory is inserted at its
// key in the same batch.
func TestApplyDirectoryKindChange(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	in := w.insertAsset(w.alice, w.r1, "x")
	row, _ := w.entry(w.r1, "x")
	got := must(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan: s.ID,
		Gone: []scan.Gone{gone(w.r1, rowOf(row), asset.EntryOnA8KindChanged)},
		Writes: []scan.Write{{Event: asset.EntryOnA1FileAppeared,
			Seen: scan.Seen{Path: "x", Key: "x", Kind: asset.Directory, Stat: asset.Stat{MtimeNS: 1, CheckedNS: 1}}}},
		Counters: scan.Counters{Seen: 1, NewEntries: 1},
	}))
	if got.Vanished.Missing != 1 || got.Stale != 0 {
		t.Fatalf("applied: %+v", got)
	}
	if n := w.count("repository_entries", "asset_id = ?1 AND state = 'missing' AND kind = 'file'", in.Asset.String()); n != 1 {
		t.Errorf("the file row is not missing: %d", n)
	}
	if e, ok := w.entry(w.r1, "x"); !ok || e.Kind != asset.Directory || e.State != asset.EntryPresent {
		t.Fatalf("the new kind at its key: %+v", e)
	}
}

// A Gone whose row moved on is skipped, and so is the write at its path key;
// both are counted Stale (DESIGN 6.3).
func TestApplyDirectorySkipsTheWriteAtAStaleRowsKey(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	w.insertAsset(w.alice, w.r1, "x")
	w.insertAsset(w.alice, w.r1, "y.jpg")
	x, _ := w.entry(w.r1, "x")
	y, _ := w.entry(w.r1, "y.jpg")
	stale := rowOf(x)
	stale.Revision += 7
	got := must(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan: s.ID,
		Gone: []scan.Gone{gone(w.r1, stale, asset.EntryOnA8KindChanged)},
		Writes: []scan.Write{
			{Event: asset.EntryOnA1FileAppeared, Seen: scan.Seen{Path: "x", Key: "x", Kind: asset.Directory, Stat: asset.Stat{MtimeNS: 1, CheckedNS: 1}}},
			{Event: asset.EntryOnA1FileAppeared, Seen: seenFile("z.jpg", 1, 1)},
			{Event: asset.EntryOnA2TupleChanged, Row: ptr(rowOf(y)), Seen: seenFile("y.jpg", 5, 5)},
		},
	}))
	if got.Stale != 2 {
		t.Fatalf("stale = %d, want the row and the write at its key", got.Stale)
	}
	if e, ok := w.entry(w.r1, "x"); !ok || e.Kind != asset.File || e.State == asset.EntryMissing || e.Revision != x.Revision {
		t.Fatalf("the stale row changed or the new kind was inserted: %+v", e)
	}
	if n := w.count("repository_entries", "path_key = 'x'"); n != 1 {
		t.Errorf("rows at x = %d", n)
	}
	if _, ok := w.entry(w.r1, "z.jpg"); !ok {
		t.Error("a write at another key was skipped")
	}
	if e, _ := w.entry(w.r1, "y.jpg"); e.Stat.Size != 5 {
		t.Errorf("an observation at another key was skipped: %+v", e)
	}
	// A row that is not there at all is stale too, with its key's write.
	gone2 := rowOf(y)
	gone2.ID = id.Nth(31337)
	again := must(w, commits.ApplyDirectory(store.DirectoryCommit{
		Scan: s.ID, Gone: []scan.Gone{gone(w.r1, gone2, asset.EntryOnA6VanishedSoleCopy)},
		Writes: []scan.Write{{Event: asset.EntryOnA2TupleChanged, Row: ptr(gone2), Seen: seenFile("y.jpg", 9, 9)}},
	}))
	if again.Stale != 2 {
		t.Errorf("stale = %d, want the row and the write at its key", again.Stale)
	}
	if e, _ := w.entry(w.r1, "y.jpg"); e.Stat.Size != 5 {
		t.Errorf("the write at a vanished row's key was applied: %+v", e)
	}
}

func known(w *world, name string, seed string) store.KnownContent {
	return store.KnownContent{
		Repository: w.r1, Owner: w.alice, Path: "a/b/" + name, PathKey: "a/b/" + name, ParentKey: "a/b",
		Type: asset.Photo, MimeType: "image/jpeg", FullHash: assetstoretest.Hash(seed),
		Stat: asset.Stat{Size: 321, MtimeNS: 1000},
	}
}

func TestBindKnownMakesTheAssetAndItsDirectories(t *testing.T) {
	w := newWorld(t)
	s := w.running(w.r1)
	k := known(w, "x.jpg", "x")
	got := must(w, bind(owner.Of(w.alice), k))
	if !got.Created || got.Asset.IsZero() || got.Entry.IsZero() {
		t.Fatalf("bound: %+v", got)
	}
	e, ok := w.entry(w.r1, "a/b/x.jpg")
	if !ok || e.State != asset.EntryPresent || e.AssetID != got.Asset {
		t.Fatalf("entry: %+v", e)
	}
	// The file is recorded as checked now: its mtime is long past.
	if e.Stat.CheckedNS != w.now.UnixNano() {
		t.Errorf("checked_ns = %d, want now %d", e.Stat.CheckedNS, w.now.UnixNano())
	}
	for _, d := range []string{"a", "a/b"} {
		if de, ok := w.entry(w.r1, d); !ok || de.Kind != asset.Directory || de.State != asset.EntryPresent {
			t.Errorf("directory %s: %+v", d, de)
		}
	}
	// The Asset is activated: its stages are requested.
	if n := w.count("asset_pipeline_state", "asset_id = ?1", got.Asset.String()); n == 0 {
		t.Errorf("no stage requested")
	}
	// Hash progress goes to the latest started scan.
	cur := view(w, scans.Get(w.r1, s.ID))
	if cur.Counters.Hashed != 1 || cur.Counters.BytesHashed != 321 {
		t.Errorf("credit: %+v", cur.Counters)
	}
	// A repeated commit is idempotent: the same entry and Asset.
	again := must(w, bind(owner.Of(w.alice), k))
	if again.Created || again.Asset != got.Asset || again.Entry != got.Entry {
		t.Fatalf("again: %+v want %+v", again, got)
	}
	if n := w.count("assets", "owner_id = ?1", int64(w.alice)); n != 1 {
		t.Errorf("assets = %d", n)
	}
}

// A file whose mtime is within the racy window of now is recorded as checked
// past the window, so the next scan does not rehash it: the bump is the only
// thing that puts CheckedNS beyond the clock.
func TestBindKnownRecordsAFreshFileAsCheckedPastTheRacyWindow(t *testing.T) {
	w := newWorld(t)
	k := known(w, "fresh.jpg", "fresh")
	k.Stat.MtimeNS = w.now.Add(-time.Second).UnixNano()
	must(w, bind(owner.Of(w.alice), k))
	e, ok := w.entry(w.r1, "a/b/fresh.jpg")
	want := k.Stat.MtimeNS + scan.RacyGranularity.Nanoseconds() + 1
	if !ok || e.Stat.CheckedNS != want || e.Stat.CheckedNS <= w.now.UnixNano() {
		t.Fatalf("checked_ns = %d, want %d (now %d)", e.Stat.CheckedNS, want, w.now.UnixNano())
	}
}

func TestBindKnownReplacesTheContentOfALivePath(t *testing.T) {
	w := newWorld(t)
	first := must(w, bind(owner.Of(w.alice), known(w, "x.jpg", "one")))
	second := must(w, bind(owner.Of(w.alice), known(w, "x.jpg", "two")))
	// The in-place carry-over rule: no other entry, so the Asset is re-pointed.
	if second.Created || second.Asset != first.Asset || second.Content == first.Content {
		t.Fatalf("carry-over: first %+v second %+v", first, second)
	}
	if n := w.count("repository_entries", "path_key = 'a/b/x.jpg' AND state IN ('pending_hash','present')"); n != 1 {
		t.Errorf("live entries = %d", n)
	}
}

func TestBindKnownRefusals(t *testing.T) {
	w := newWorld(t)
	k := known(w, "x.jpg", "x")
	if _, err := do(w, bind(owner.Of(w.bob), k)); !errors.Is(err, scan.ErrInvalid) {
		t.Errorf("another owner's scope: %v", err)
	}
	if _, err := do(w, bind(owner.Scope{}, k)); !errors.Is(err, scan.ErrInvalid) {
		t.Errorf("the invalid scope: %v", err)
	}
	for name, mut := range map[string]func(*store.KnownContent){
		"no repository": func(k *store.KnownContent) { k.Repository = id.ID{} },
		"no owner":      func(k *store.KnownContent) { k.Owner = 0 },
		"short hash":    func(k *store.KnownContent) { k.FullHash = "abc" },
		"no mime":       func(k *store.KnownContent) { k.MimeType = "" },
		"bad type":      func(k *store.KnownContent) { k.Type = "X" },
		"no path":       func(k *store.KnownContent) { k.Path = "" },
		"negative size": func(k *store.KnownContent) { k.Stat.Size = -1 },
	} {
		bad := k
		mut(&bad)
		if _, err := do(w, bind(owner.Everyone(), bad)); !errors.Is(err, scan.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A path that is a directory in the catalog.
	must(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: w.running(w.r1).ID, Writes: []scan.Write{
		{Event: asset.EntryOnA1FileAppeared, Seen: scan.Seen{Path: "a", Key: "a", Kind: asset.Directory, Stat: asset.Stat{MtimeNS: 1, CheckedNS: 1}}},
	}}))
	d := known(w, "x.jpg", "d")
	d.Path, d.PathKey, d.ParentKey = "a", "a", ""
	if _, err := do(w, bind(owner.Of(w.alice), d)); err == nil {
		t.Errorf("bound a file over a directory")
	}
	if n := w.count("assets", "1 = 1"); n != 0 {
		t.Errorf("a refused bind wrote %d assets", n)
	}
}

func TestBindKnownCompletesTheStagingCommit(t *testing.T) {
	w := newWorld(t)
	k := known(w, "x.jpg", "x")
	commit := must(w, uploadstore.StagingCommits{}.Create(owner.System(), uploadstore.New{
		Repository: w.r1, Owner: w.alice, SourceKind: upload.SourceUpload, StagingPath: ".lumilio/work/uploads/s/x.jpg",
		OriginalFilename: "x.jpg", MimeType: "image/jpeg", FullHash: k.FullHash, FileSize: k.Stat.Size,
	}))
	must(w, uploadstore.StagingCommits{}.Claim(owner.System(), commit.Commit))
	must(w, uploadstore.StagingCommits{}.MarkOnDisk(owner.System(), commit.Commit, k.Path))
	k.Commit = commit.Commit
	got := must(w, bind(owner.Of(w.alice), k))
	c := view(w, uploadstore.StagingCommits{}.Get(owner.System(), commit.Commit))
	if c == nil || c.State != upload.StagingCompleted || c.Asset != got.Asset || c.Entry != got.Entry {
		t.Fatalf("staging commit: %+v", c)
	}
	// The bind restores nothing: the sidecar is upload/compose.BindKnown's, last.
	if n := w.count("assets", "asset_id = ?1 AND rating = 0 AND liked = 0", got.Asset.String()); n != 1 {
		t.Errorf("the bind set facts on the Asset")
	}
	if n := w.count("asset_tags", "asset_id = ?1", got.Asset.String()); n != 0 {
		t.Errorf("the bind restored %d tags", n)
	}
	if n := w.count("asset_sidecar_outbox", "asset_id = ?1 AND restored_revision IS NOT NULL", got.Asset.String()); n != 0 {
		t.Errorf("the bind marked a sidecar restored")
	}
}

func TestBindKnownRollsBackWhenTheStagingCommitRefuses(t *testing.T) {
	w := newWorld(t)
	k := known(w, "x.jpg", "x")
	k.Commit = id.Nth(424242) // no such commit
	if _, err := do(w, bind(owner.Of(w.alice), k)); err == nil {
		t.Fatal("completed a commit that does not exist")
	}
	if n := w.count("assets", "1 = 1") + w.count("repository_entries", "1 = 1"); n != 0 {
		t.Errorf("the bind survived a refused completion: %d rows", n)
	}
}

// The carry-over rule 2: a new Asset of another content at a path whose Asset
// has other present files inherits that Asset's user facts. BindKnownContent
// says from where (CopyFrom) and copies nothing: the copy of metadata, album
// memberships and tags is upload/compose.BindKnown's.
func TestBindKnownContentNamesTheAssetToCopyFromAndCopiesNothing(t *testing.T) {
	w := newWorld(t)
	// Asset A has two present entries; the path of one gets other content.
	first := must(w, bind(owner.Of(w.alice), known(w, "x.jpg", "one")))
	if !first.CopyFrom.IsZero() {
		t.Errorf("a first bind copies from %v", first.CopyFrom)
	}
	must(w, bind(owner.Of(w.alice), known(w, "copy.jpg", "one")))
	rating := int64(5)
	// The source has user tags too, so a copy would be seen on the new Asset.
	// (Album memberships are not reachable from the schema of scan-core.)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if err := (assetstore.Assets{}).SetRatingAndLiked(tx, first.Asset, &rating, true); err != nil {
			return struct{}{}, err
		}
		for _, name := range []string{"sea", "sky"} {
			if _, err := (assetstore.Tags{}).AddManual(tx, first.Asset, name); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}))
	if n := w.count("asset_tags", "asset_id = ?1 AND source = 'user'", first.Asset.String()); n != 2 {
		t.Fatalf("the source has %d user tags, want 2", n)
	}
	next := must(w, bind(owner.Of(w.alice), known(w, "x.jpg", "two")))
	if !next.Created || next.Asset == first.Asset || next.CopyFrom != first.Asset {
		t.Fatalf("a new Asset that copies from the first: %+v", next)
	}
	if n := w.count("assets", "asset_id = ?1 AND rating = 0 AND liked = 0", next.Asset.String()); n != 1 {
		t.Errorf("the bind copied user facts")
	}
	if n := w.count("asset_tags", "asset_id = ?1", next.Asset.String()); n != 0 {
		t.Errorf("the bind copied %d tags", n)
	}
}
