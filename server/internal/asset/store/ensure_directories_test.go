package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

type dirRow struct {
	path, parent, kind, state string
	bound                     bool
	size, checked             int64
}

// dirRows lists the rows of a Repository at a key, oldest first.
func dirRows(w *world, repo id.ID, key string) []dirRow {
	return read(w, func(q db.Query) ([]dirRow, error) {
		rs := q.Rows(`SELECT path, parent_key, kind, state, asset_id IS NOT NULL, size, stat_checked_ns
			FROM repository_entries WHERE repository_id = ?1 AND path_key = ?2 ORDER BY rowid`, repo.String(), key)
		defer func() { _ = rs.Close() }()
		var out []dirRow
		for rs.Next() {
			var r dirRow
			if err := rs.Scan(&r.path, &r.parent, &r.kind, &r.state, &r.bound, &r.size, &r.checked); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rs.Err()
	})
}

func (w *world) ensure(repo id.ID, path, key string) (int, error) {
	var n int
	err := w.write(func(tx db.Tx) (err error) { n, err = entries.EnsureDirectories(tx, repo, path, key); return })
	return n, err
}

// B7 (none): every ancestor, outermost first, gets a present unbound directory
// row with no stat tuple and its parent key; the file's own row is not made;
// a second call writes nothing.
func TestEnsureDirectoriesInsertsEveryAncestor(t *testing.T) {
	w := newWorld(t)
	n, err := w.ensure(w.r1, "A/b/C/f.jpg", "a/b/c/f.jpg")
	if err != nil || n != 3 {
		t.Fatalf("ensure = %d, %v", n, err)
	}
	for _, c := range []struct{ key, path, parent string }{{"a", "A", ""}, {"a/b", "A/b", "a"}, {"a/b/c", "A/b/C", "a/b"}} {
		rows := dirRows(w, w.r1, c.key)
		want := dirRow{path: c.path, parent: c.parent, kind: "directory", state: "present"}
		if len(rows) != 1 || rows[0] != want {
			t.Errorf("%s = %+v, want %+v", c.key, rows, want)
		}
	}
	if rows := dirRows(w, w.r1, "a/b/c/f.jpg"); len(rows) != 0 {
		t.Errorf("the file got a row: %+v", rows)
	}
	if rows := dirRows(w, w.r2, "a"); len(rows) != 0 {
		t.Errorf("another repository got rows: %+v", rows)
	}
	if n, err := w.ensure(w.r1, "A/b/C/f.jpg", "a/b/c/f.jpg"); err != nil || n != 0 {
		t.Errorf("second call = %d, %v", n, err)
	}
	// A file at the top has no ancestor.
	if n, err := w.ensure(w.r1, "top.jpg", "top.jpg"); err != nil || n != 0 {
		t.Errorf("top-level file = %d, %v", n, err)
	}
}

// B7 on pending_hash and present: a live row of any kind stands, nothing is
// written, and the walk of the ancestors above it still goes on. B7 on
// missing, unsupported, trashed: a directory row is inserted beside it.
func TestEnsureDirectoriesLeavesLiveRowsAndPassesOthers(t *testing.T) {
	w := newWorld(t)
	w.must(func(tx db.Tx) error {
		// "x" is a live pending_hash file, "y" a present directory.
		if _, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "x", PathKey: "x",
			Kind: asset.File, Stat: stat(1, 1), State: asset.EntryPendingHash}); err != nil {
			return err
		}
		_, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "y", PathKey: "y",
			Kind: asset.Directory, Stat: stat(7, 1), State: asset.EntryPresent})
		return err
	})
	if n, err := w.ensure(w.r1, "x/z.jpg", "x/z.jpg"); err != nil || n != 0 {
		t.Errorf("under a live file row = %d, %v", n, err)
	}
	if rows := dirRows(w, w.r1, "x"); len(rows) != 1 || rows[0].kind != "file" || rows[0].state != "pending_hash" {
		t.Errorf("x = %+v", rows)
	}
	// The existing directory keeps its stat tuple; the deeper ancestor is made.
	if n, err := w.ensure(w.r1, "y/w/f.jpg", "y/w/f.jpg"); err != nil || n != 1 {
		t.Errorf("under a live directory = %d, %v", n, err)
	}
	// stat(7, 1) stored size 7 and checked 2; present x B7 is no write, so an UPDATE would show.
	if rows := dirRows(w, w.r1, "y"); len(rows) != 1 || rows[0].size != 7 || rows[0].checked != 2 {
		t.Errorf("y = %+v", rows)
	}

	// An unsupported, a trashed and a missing row are not live: a directory row is inserted beside each.
	un := entryRow(t, w, "u")
	w.must(func(tx db.Tx) error { return entries.Unsupported(tx, un.ID, un.Revision, stat(9, 9)) })
	w.bindAt(w.alice, w.r1, "t", "trashed", asset.EntryOnC4AdoptInsert, asset.EntryTrashed)
	for _, c := range []struct{ key, state string }{{"u", "unsupported"}, {"t", "trashed"}} {
		if rows := dirRows(w, w.r1, c.key); len(rows) != 1 || rows[0].state != c.state {
			t.Fatalf("setup %s: %+v", c.key, rows)
		}
		if n, err := w.ensure(w.r1, c.key+"/f.jpg", c.key+"/f.jpg"); err != nil || n != 1 {
			t.Errorf("beside a %s row = %d, %v", c.state, n, err)
		}
		rows := dirRows(w, w.r1, c.key)
		if len(rows) != 2 || rows[0].state != c.state || rows[1].kind != "directory" || rows[1].state != "present" {
			t.Errorf("%s = %+v", c.key, rows)
		}
	}

	in := w.photo(w.alice, w.r1, "m")
	w.must(func(tx db.Tx) error {
		_, err := vanish(tx, in.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	if rows := dirRows(w, w.r1, "m"); len(rows) != 1 || rows[0].state != "missing" {
		t.Fatalf("setup: %+v", rows)
	}
	if n, err := w.ensure(w.r1, "m/f.jpg", "m/f.jpg"); err != nil || n != 1 {
		t.Errorf("beside a missing row = %d, %v", n, err)
	}
	rows := dirRows(w, w.r1, "m")
	if len(rows) != 2 || rows[0].state != "missing" || rows[1].kind != "directory" || rows[1].state != "present" {
		t.Errorf("m = %+v", rows)
	}
}

// A pair that does not split into the same number of names, an empty path or
// key, and an empty name are refused before any statement.
func TestEnsureDirectoriesRefusesBadPairs(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct{ path, key string }{
		{"", ""}, {"a/b/f", ""}, {"", "a/b/f"}, {"a/b/f", "a/f"}, {"a/f", "a/b/f"}, {"a//f", "a//f"}, {"a/f/", "a/f/"}, {"/a/f", "/a/f"},
	} {
		n, err := w.ensure(w.r1, c.path, c.key)
		if !errors.Is(err, store.ErrInvalid) || n != 0 {
			t.Errorf("%q/%q = %d, %v", c.path, c.key, n, err)
		}
	}
	if err := w.write(func(tx db.Tx) error {
		_, err := entries.EnsureDirectories(tx, id.ID{}, "a/f", "a/f")
		return err
	}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("no repository: %v", err)
	}
	if rows := dirRows(w, w.r1, "a"); len(rows) != 0 {
		t.Errorf("a refusal wrote: %+v", rows)
	}
}

// Entries.Insert refuses B7: an ancestor row is made only by EnsureDirectories.
func TestInsertRefusesB7(t *testing.T) {
	w := newWorld(t)
	err := w.write(func(tx db.Tx) error {
		_, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnB7AncestorDirectoryEnsured, Repository: w.r1, Path: "d", PathKey: "d",
			Kind: asset.Directory, State: asset.EntryPresent})
		return err
	})
	if !errors.Is(err, store.ErrInvalid) {
		t.Errorf("insert B7: %v", err)
	}
	if rows := dirRows(w, w.r1, "d"); len(rows) != 0 {
		t.Errorf("wrote: %+v", rows)
	}
}

func (w *world) knownBind(repo id.ID, path, key string, known bool) error {
	return w.write(func(tx db.Tx) error {
		e, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: repo, Path: path, PathKey: key,
			Kind: asset.File, Stat: stat(1000, 1), State: asset.EntryPendingHash})
		if err != nil {
			return err
		}
		_, err = store.Bind(tx, store.Binding{
			Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash(path), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "f.jpg",
			Existing: &store.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: stat(1000, 1), Known: known},
		})
		return err
	})
}

// A B4 bind (Existing.Known) ensures the ancestors of the bound row; a B1 bind
// (the hash pass) does not.
func TestBindKnownEnsuresDirectories(t *testing.T) {
	w := newWorld(t)
	if err := w.knownBind(w.r1, "Up/2024/f.jpg", "up/2024/f.jpg", true); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"up", "up/2024"} {
		if rows := dirRows(w, w.r1, k); len(rows) != 1 || rows[0].kind != "directory" || rows[0].state != "present" || rows[0].bound {
			t.Errorf("%s = %+v", k, rows)
		}
	}
	if err := w.knownBind(w.r2, "Up/2024/f.jpg", "up/2024/f.jpg", false); err != nil {
		t.Fatal(err)
	}
	if rows := dirRows(w, w.r2, "up"); len(rows) != 0 {
		t.Errorf("a B1 bind made directory rows: %+v", rows)
	}
}

// A B4 bind given as a new bound insert (Binding.New) ensures the ancestors too.
func TestBindNewKnownEnsuresDirectories(t *testing.T) {
	w := newWorld(t)
	w.must(func(tx db.Tx) error {
		_, err := store.Bind(tx, store.Binding{
			Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash("new-known"), Size: 5}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "f.jpg",
			New: &store.NewEntry{Event: asset.EntryOnB4KnownContentBind, Repository: w.r1, Path: "Up/2024/f.jpg", PathKey: "up/2024/f.jpg",
				Kind: asset.File, Stat: stat(5, 5), State: asset.EntryPresent},
		})
		return err
	})
	for _, k := range []string{"up", "up/2024"} {
		if rows := dirRows(w, w.r1, k); len(rows) != 1 || rows[0].kind != "directory" || rows[0].state != "present" || rows[0].bound {
			t.Errorf("%s = %+v", k, rows)
		}
	}
}

// A B4 bind whose row's path and key do not split alike is refused with the
// bind's whole transaction (nothing is bound).
func TestBindKnownRefusesMismatchedKey(t *testing.T) {
	w := newWorld(t)
	err := w.knownBind(w.r1, "a/b/f.jpg", "a/f.jpg", true)
	if !errors.Is(err, store.ErrInvalid) {
		t.Errorf("bind = %v", err)
	}
	if rows := dirRows(w, w.r1, "a"); len(rows) != 0 {
		t.Errorf("wrote: %+v", rows)
	}
}
