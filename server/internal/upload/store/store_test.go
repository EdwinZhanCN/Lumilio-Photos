package store_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/store"
)

var commits = store.StagingCommits{}

var sys = owner.System()

type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	n          int
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, pipelinestore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	reg := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = reg("alice"), reg("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	mk := func(n uint64, path string) id.ID {
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		return r.ID
	}
	w.r1, w.r2 = mk(2001, "/data/one"), mk(2002, "/data/two")
	return w
}

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}
func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := do(w, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}
func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(sql, args...)
		return struct{}{}, err
	}))
}

func (w *world) count(table, where string, args ...any) int {
	w.t.Helper()
	return view(w, db.Read[int](func(q db.Query) (int, error) {
		var n int
		err := q.Row("SELECT COUNT(*) FROM "+table+" WHERE "+where, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) newCommit(user owner.UserID, repo id.ID) store.Created {
	w.t.Helper()
	w.n++
	return must(w, commits.Create(sys, w.spec(user, repo)))
}

func (w *world) spec(user owner.UserID, repo id.ID) store.New {
	w.n++
	return store.New{
		Repository: repo, Owner: user, SourceKind: upload.SourceUpload,
		StagingPath: fmt.Sprintf(".lumilio/work/uploads/s%d/a.jpg", w.n), OriginalFilename: "a.jpg", MimeType: "image/jpeg",
		FullHash: assetstoretest.Hash(fmt.Sprintf("c%d", w.n)), FileSize: 1234,
	}
}

func (w *world) get(cid id.ID) upload.StagingCommit {
	w.t.Helper()
	c := view(w, commits.Get(sys, cid))
	if c == nil {
		w.t.Fatalf("commit %s has no row", cid)
	}
	return *c
}

// force puts a row into a state the way the history of its events would have
// left it, so a cell can be asked from every state.
func (w *world) force(cid id.ID, s upload.StagingState) {
	w.t.Helper()
	switch s {
	case upload.StagingPrepared, upload.StagingCommitting, upload.StagingCommitted:
		w.exec("UPDATE repository_staging_commits SET status = ?2 WHERE commit_id = ?1", cid.String(), string(s))
	case upload.StagingQuarantined:
		w.exec("UPDATE repository_staging_commits SET status = 'quarantined', failure_code = 'source_missing', failure_detail = 'first' WHERE commit_id = ?1", cid.String())
	case upload.StagingNoRow:
		w.t.Fatal("a row is never forced to no row")
	case upload.StagingCompleted:
		a := w.photo(w.alice, w.r1)
		w.exec("UPDATE repository_staging_commits SET status = 'completed', entry_id = ?2, asset_id = ?3, completed_at = 1 WHERE commit_id = ?1",
			cid.String(), a.Entry.String(), a.Asset.String())
	}
}

func (w *world) photo(user owner.UserID, repo id.ID) assetstoretest.Inserted {
	w.t.Helper()
	w.n++
	var in assetstoretest.Inserted
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{
			Owner: user, Repository: repo, Name: fmt.Sprintf("d/p%d.jpg", w.n), Seed: fmt.Sprintf("seed-%d", w.n), Type: asset.Photo,
		})
		return struct{}{}, err
	}))
	return in
}

var fileStat = asset.Stat{Size: 1000, MtimeNS: 1_700_000_000_000_000_000, CheckedNS: 1_700_000_000_000_000_000}

// bound is what an ingest makes: an entry bound to its Asset through the
// pipeline's Bind, which makes the media item and requests the stages.
func (w *world) bound(user owner.UserID, repo id.ID) assetstoretest.Inserted {
	w.t.Helper()
	w.n++
	name := fmt.Sprintf("in/u%d.jpg", w.n)
	var out assetstoretest.Inserted
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		e, err := (assetstore.Entries{}).Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: repo, Path: name, PathKey: strings.ToLower(name), ParentKey: "in",
			Kind: asset.File, Stat: fileStat, State: asset.EntryPendingHash,
		})
		if err != nil {
			return struct{}{}, err
		}
		b, err := pipelinestore.Bind(tx, assetstore.Binding{
			Owner: user, Content: assetstore.Content{FullHash: assetstoretest.Hash(name), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: name, Existing: &assetstore.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: fileStat},
		})
		out = assetstoretest.Inserted{Asset: b.Asset, Entry: b.Entry, MediaItem: b.MediaItem, Content: b.Content}
		return struct{}{}, err
	}))
	return out
}

func TestCreateAndEnqueue(t *testing.T) {
	w := newWorld(t)
	n := w.spec(w.alice, w.r1)
	n.FullHash = "ABCDEF" + n.FullHash[6:]
	n.QuickFingerprint, n.QuickVersion = "qf", "v1"
	made := must(w, commits.Create(sys, n))
	c := w.get(made.Commit)
	if c.State != upload.StagingPrepared || c.Owner != w.alice || c.Repository != w.r1 || c.FullHash != "abcdef"+n.FullHash[6:] ||
		c.QuickFingerprint != "qf" || c.QuickFingerprintVersion != "v1" || !c.CreatedAt.Equal(w.now) || !c.UpdatedAt.Equal(w.now) ||
		c.TargetPath != "" || !c.Entry.IsZero() || !c.CompletedAt.IsZero() {
		t.Fatalf("created row: %+v", c)
	}
	if !made.Receipt.IsZero() || w.count("catalog_operation_receipts", "1 = 1") != 0 {
		t.Fatal("Create wrote a receipt")
	}

	// Enqueue writes the row and its ingest receipt in one transaction.
	up := must(w, commits.Enqueue(sys, w.spec(w.alice, w.r1)))
	rcpt, found, err := catalogtestReceipt(w, up.Receipt)
	if err != nil || !found || rcpt.Kind != receipt.KindIngest || rcpt.State != receipt.Pending || rcpt.Subject != up.Commit.String() {
		t.Fatalf("receipt: %+v %v %v", rcpt, found, err)
	}
	if got := w.get(up.Commit); got.State != upload.StagingPrepared {
		t.Fatalf("enqueued: %+v", got)
	}

	// A cloud source has no ingest receipt; bad input writes nothing.
	cloud := w.spec(w.alice, w.r1)
	cloud.SourceKind = upload.SourceCloud
	if _, err := do(w, commits.Enqueue(sys, cloud)); !errors.Is(err, upload.ErrInvalid) {
		t.Errorf("Enqueue of a cloud source: %v", err)
	}
	before := w.count("repository_staging_commits", "1 = 1")
	bad := []store.New{}
	for _, f := range []func(*store.New){
		func(n *store.New) { n.Repository = id.ID{} }, func(n *store.New) { n.Owner = 0 },
		func(n *store.New) { n.StagingPath = " " }, func(n *store.New) { n.FullHash = "short" },
		func(n *store.New) { n.SourceKind = "scan" }, func(n *store.New) { n.FileSize = -1 },
		func(n *store.New) { n.MimeType = "" }, func(n *store.New) { n.OriginalFilename = "" },
	} {
		n := w.spec(w.alice, w.r1)
		f(&n)
		bad = append(bad, n)
	}
	for i, n := range bad {
		if _, err := do(w, commits.Create(sys, n)); !errors.Is(err, upload.ErrInvalid) {
			t.Errorf("bad input %d: %v", i, err)
		}
	}
	if w.count("repository_staging_commits", "1 = 1") != before {
		t.Error("a refused create wrote a row")
	}
	// A failing receipt rolls the row back with it: an unknown owner.
	ghost := w.spec(owner.UserID(999), w.r1)
	if _, err := do(w, commits.Enqueue(sys, ghost)); err == nil {
		t.Error("an unknown owner was accepted")
	}
	if w.count("repository_staging_commits", "1 = 1") != before {
		t.Error("a failed enqueue left a row")
	}
}

func catalogtestReceipt(w *world, rid id.ID) (receipt.Receipt, bool, error) {
	var r receipt.Receipt
	var found bool
	var err error
	_, werr := do(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		r, found, err = receiptstore.Get(tx, rid)
		return struct{}{}, err
	}))
	if werr != nil {
		return r, found, werr
	}
	return r, found, err
}

func TestTheWholeWalk(t *testing.T) {
	w := newWorld(t)
	cid := w.newCommit(w.alice, w.r1).Commit
	w.now = w.now.Add(time.Minute)
	w.d.SetNow(w.now)
	c := must(w, commits.Claim(sys, cid))
	if c.State != upload.StagingCommitting || !c.UpdatedAt.Equal(w.now) {
		t.Fatalf("claim: %+v", c)
	}
	c = must(w, commits.SetTarget(sys, cid, "inbox/a.jpg"))
	if c.State != upload.StagingCommitting || c.TargetPath != "inbox/a.jpg" {
		t.Fatalf("set-target: %+v", c)
	}
	c = must(w, commits.SetTarget(sys, cid, "inbox/a-2.jpg")) // a re-pick after a collision
	if c.TargetPath != "inbox/a-2.jpg" {
		t.Fatalf("re-pick: %+v", c)
	}
	c = must(w, commits.MarkOnDisk(sys, cid, "inbox/a-2.jpg"))
	if c.State != upload.StagingCommitted {
		t.Fatalf("mark-on-disk: %+v", c)
	}
	// A crash after the move: the pending receipt re-drives claim, which
	// regresses committed to committing.
	if c = must(w, commits.Claim(sys, cid)); c.State != upload.StagingCommitting {
		t.Fatalf("re-claim: %+v", c)
	}
	must(w, commits.MarkOnDisk(sys, cid, "inbox/a-2.jpg"))
	a := w.photo(w.alice, w.r1)
	w.now = w.now.Add(time.Minute)
	w.d.SetNow(w.now)
	c = must(w, commits.Complete(sys, cid, a.Entry, a.Asset))
	if c.State != upload.StagingCompleted || c.Entry != a.Entry || c.Asset != a.Asset || !c.CompletedAt.Equal(w.now) || c.FailureCode != "" {
		t.Fatalf("complete: %+v", c)
	}
	// Idempotent re-complete.
	if c2 := must(w, commits.Complete(sys, cid, a.Entry, a.Asset)); c2.State != upload.StagingCompleted {
		t.Fatalf("re-complete: %+v", c2)
	}
	// Nothing leaves completed.
	for name, err := range map[string]error{
		"claim":      second(do(w, commits.Claim(sys, cid))),
		"set-target": second(do(w, commits.SetTarget(sys, cid, "x"))),
		"mark":       second(do(w, commits.MarkOnDisk(sys, cid, "x"))),
		"quarantine": second(do(w, commits.Quarantine(sys, cid, "f", upload.FailSourceMissing, ""))),
	} {
		if !upload.Refused(err) {
			t.Errorf("completed x %s: %v", name, err)
		}
	}
	if got := w.get(cid); got.State != upload.StagingCompleted {
		t.Fatalf("a refusal changed the row: %+v", got)
	}
}

func second[T any](_ T, err error) error { return err }

// Every cell of the five stored events, from every stored state, as the table
// says: the store takes an outcome the cell names and leaves the row alone
// when the cell refuses (DESIGN 5.3).
func TestStoreFollowsTheTableCellByCell(t *testing.T) {
	w := newWorld(t)
	asset := w.photo(w.alice, w.r1)
	type call struct {
		ev  upload.StagingEvent
		run func(cid id.ID) (upload.StagingCommit, error)
	}
	calls := []call{
		{upload.StagingOnClaim, func(cid id.ID) (upload.StagingCommit, error) { return do(w, commits.Claim(sys, cid)) }},
		{upload.StagingOnSetTarget, func(cid id.ID) (upload.StagingCommit, error) { return do(w, commits.SetTarget(sys, cid, "t")) }},
		{upload.StagingOnMarkOnDisk, func(cid id.ID) (upload.StagingCommit, error) { return do(w, commits.MarkOnDisk(sys, cid, "t")) }},
		{upload.StagingOnComplete, func(cid id.ID) (upload.StagingCommit, error) {
			return do(w, commits.Complete(sys, cid, asset.Entry, asset.Asset))
		}},
		{upload.StagingOnQuarantine, func(cid id.ID) (upload.StagingCommit, error) {
			return do(w, commits.Quarantine(sys, cid, "failed/x", upload.FailTargetConflict, "second"))
		}},
	}
	for _, from := range []upload.StagingState{upload.StagingPrepared, upload.StagingCommitting, upload.StagingCommitted, upload.StagingQuarantined, upload.StagingCompleted} {
		for _, c := range calls {
			cid := w.newCommit(w.alice, w.r1).Commit
			w.force(cid, from)
			before := w.get(cid)
			got, err := c.run(cid)
			outs, refusal := upload.StagingTable.Step(from, c.ev)
			var names []upload.StagingState
			for _, o := range outs {
				names = append(names, o.State)
			}
			if len(names) == 0 {
				if refusal == nil || !upload.Refused(err) {
					t.Errorf("%v x %v: want a refusal, got %v", from, c.ev, err)
				}
				if after := w.get(cid); after != before {
					t.Errorf("%v x %v: a refused event changed the row", from, c.ev)
				}
				continue
			}
			if err != nil {
				t.Errorf("%v x %v: %v", from, c.ev, err)
				continue
			}
			if upload.Take(upload.StagingTable, from, c.ev, got.State) != nil {
				t.Errorf("%v x %v: the row went to %v, which the cell does not name", from, c.ev, got.State)
			}
		}
	}
}

// create is stepped like every other event (DESIGN 5.3, amendment 443): from
// (no row) the row is written in the cell's state, and an id that already has
// a row answers the refusal of that row's create cell and writes nothing.
func TestCreateFollowsTheTable(t *testing.T) {
	w := newWorld(t)
	made := must(w, commits.Create(sys, w.spec(w.alice, w.r1)))
	outs, _ := upload.StagingTable.Step(upload.StagingNoRow, upload.StagingOnCreate)
	if len(outs) != 1 || w.get(made.Commit).State != outs[0].State {
		t.Fatalf("(no row) x create: the row reads %v, the cell names %v", w.get(made.Commit).State, outs)
	}
	for _, from := range []upload.StagingState{upload.StagingPrepared, upload.StagingCommitting, upload.StagingCommitted, upload.StagingQuarantined, upload.StagingCompleted} {
		cid := w.newCommit(w.alice, w.r1).Commit
		w.force(cid, from)
		before := w.get(cid)
		rows := w.count("repository_staging_commits", "1 = 1")
		_, err := do(w, store.CreateAt(cid, w.spec(w.bob, w.r2)))
		_, refusal := upload.StagingTable.Step(from, upload.StagingOnCreate)
		var want, got *table.Refusal
		if !errors.As(refusal, &want) || !errors.As(err, &got) || *got != *want {
			t.Errorf("%v x create: %v, want the cell's refusal %v", from, err, want)
		}
		if w.get(cid) != before || w.count("repository_staging_commits", "1 = 1") != rows {
			t.Errorf("%v x create: a refused create wrote", from)
		}
	}
}

func TestQuarantineKeepsFirstFailure(t *testing.T) {
	w := newWorld(t)
	cid := w.newCommit(w.alice, w.r1).Commit
	c := must(w, commits.Quarantine(sys, cid, "failed/a", upload.FailUnsupportedMedia, "text"))
	if c.State != upload.StagingQuarantined || c.StagingPath != "failed/a" || c.FailureCode != upload.FailUnsupportedMedia || c.FailureDetail != "text" {
		t.Fatalf("quarantine: %+v", c)
	}
	if _, err := do(w, commits.Quarantine(sys, cid, "failed/b", upload.FailSourceMissing, "later")); !upload.Refused(err) {
		t.Fatalf("second quarantine: %v", err)
	}
	if got := w.get(cid); got.FailureCode != upload.FailUnsupportedMedia || got.StagingPath != "failed/a" {
		t.Fatalf("first failure lost: %+v", got)
	}
	if _, err := do(w, commits.Quarantine(sys, cid, "", upload.FailSourceMissing, "")); !errors.Is(err, upload.ErrInvalid) {
		t.Errorf("no path: %v", err)
	}
	if _, err := do(w, commits.Quarantine(sys, cid, "f", "weird", "")); !errors.Is(err, upload.ErrInvalid) {
		t.Errorf("unknown code: %v", err)
	}
	// A quarantined commit is no longer pending: its bytes are in failed/.
	paths := view(w, db.Read[[]string](func(q db.Query) ([]string, error) { return store.PendingStagingPaths(q, w.r1) }))
	if len(paths) != 0 {
		t.Errorf("pending paths: %v", paths)
	}
}

func TestNoRow(t *testing.T) {
	w := newWorld(t)
	ghost := id.Nth(777)
	for name, err := range map[string]error{
		"claim":      second(do(w, commits.Claim(sys, ghost))),
		"set-target": second(do(w, commits.SetTarget(sys, ghost, "t"))),
		"mark":       second(do(w, commits.MarkOnDisk(sys, ghost, "t"))),
		"complete":   second(do(w, commits.Complete(sys, ghost, id.Nth(1), id.Nth(2)))),
		"quarantine": second(do(w, commits.Quarantine(sys, ghost, "f", upload.FailSourceMissing, ""))),
	} {
		if !errors.Is(err, store.ErrNotFound) || !upload.Refused(err) {
			t.Errorf("%s of no row: %v", name, err)
		}
	}
	if c := view(w, commits.Get(sys, ghost)); c != nil {
		t.Errorf("Get of no row: %+v", c)
	}
}

func TestPendingStagingPaths(t *testing.T) {
	w := newWorld(t)
	want := map[upload.StagingState]bool{
		upload.StagingPrepared: true, upload.StagingCommitting: true, upload.StagingCommitted: true,
		upload.StagingQuarantined: false, upload.StagingCompleted: false,
	}
	paths := map[string]bool{}
	for s, pending := range want {
		c := w.newCommit(w.alice, w.r1).Commit
		w.force(c, s)
		if pending {
			paths[w.get(c).StagingPath] = true
		}
	}
	other := w.newCommit(w.bob, w.r2).Commit // another Repository
	got := view(w, db.Read[[]string](func(q db.Query) ([]string, error) { return store.PendingStagingPaths(q, w.r1) }))
	if len(got) != len(paths) {
		t.Fatalf("pending: %v, want %v", got, paths)
	}
	for _, p := range got {
		if !paths[p] {
			t.Errorf("unexpected %s", p)
		}
	}
	got2 := view(w, db.Read[[]string](func(q db.Query) ([]string, error) { return store.PendingStagingPaths(q, w.r2) }))
	if len(got2) != 1 || got2[0] != w.get(other).StagingPath {
		t.Errorf("repository 2: %v", got2)
	}
}

// The foreign keys are the old schema's (followers.tsv M:1237, 1238, 1251,
// 1252): the row goes with its Repository, the owner is never deleted, a
// purged entry or Asset leaves the completed row with NULL.
func TestForeignKeys(t *testing.T) {
	w := newWorld(t)
	got := map[string]string{}
	view(w, db.Read[struct{}](func(q db.Query) (struct{}, error) {
		rows := q.Rows(`SELECT "from", "table", on_delete FROM pragma_foreign_key_list('repository_staging_commits')`)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var from, table, onDelete string
			if err := rows.Scan(&from, &table, &onDelete); err != nil {
				return struct{}{}, err
			}
			got[from] = table + " " + onDelete
		}
		return struct{}{}, rows.Err()
	}))
	want := map[string]string{
		"repository_id": "repositories CASCADE", "owner_id": "users NO ACTION",
		"entry_id": "repository_entries SET NULL", "asset_id": "assets SET NULL",
	}
	for col, w := range want {
		if got[col] != w {
			t.Errorf("%s -> %q, want %q", col, got[col], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("foreign keys: %v", got)
	}

	// A purge of the entry (and so of its Asset) leaves the completed row.
	done := w.newCommit(w.alice, w.r1).Commit
	must(w, commits.Claim(sys, done))
	a := w.photo(w.alice, w.r1)
	must(w, commits.Complete(sys, done, a.Entry, a.Asset))
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if _, err := assetstoretest.Trash(tx, a); err != nil { // only a trashed entry is purged
			return struct{}{}, err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{a.Entry}})
		return struct{}{}, err
	}))
	if c := w.get(done); c.State != upload.StagingCompleted || !c.Entry.IsZero() || !c.Asset.IsZero() {
		t.Errorf("after the purge: %+v", c)
	}
}

// Every read of the store is the caller's owner's (INV-07): another owner
// finds nothing of alice's upload, and a commit is only ever read by id.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	mine := must(w, commits.Enqueue(sys, w.spec(w.alice, w.r1)))
	theirs := must(w, commits.Enqueue(sys, w.spec(w.bob, w.r1)))
	for _, c := range []struct {
		user owner.UserID
		ids  []id.ID
		want []string
	}{
		{w.alice, []id.ID{mine.Receipt, theirs.Receipt}, []string{mine.Receipt.String()}},
		{w.bob, []id.ID{mine.Receipt, theirs.Receipt}, []string{theirs.Receipt.String()}},
		{owner.UserID(0), []id.ID{mine.Receipt, theirs.Receipt}, nil},
		{owner.UserID(-1), []id.ID{mine.Receipt, theirs.Receipt}, nil},
	} {
		got := view(w, store.OperationStatuses(owner.Of(c.user), c.ids))
		var ids []string
		for _, o := range got {
			ids = append(ids, o.ReceiptID)
		}
		if strings.Join(ids, ",") != strings.Join(c.want, ",") {
			t.Errorf("user %d sees %v, want %v", c.user, ids, c.want)
		}
	}
	// A row of another owner reads as not found and is not written; the
	// owner's own scope and the system scope succeed.
	alice, bob := owner.Of(w.alice), owner.Of(w.bob)
	if c := view(w, commits.Get(bob, mine.Commit)); c != nil {
		t.Errorf("bob read alice's commit: %+v", c)
	}
	if c := view(w, commits.Get(alice, mine.Commit)); c == nil || c.Owner != w.alice {
		t.Errorf("alice's own Get: %+v", c)
	}
	if c := view(w, commits.Get(owner.Scope{}, mine.Commit)); c != nil {
		t.Errorf("the invalid scope read a commit: %+v", c)
	}
	if _, err := do(w, commits.Claim(bob, mine.Commit)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bob's Claim of alice's commit: %v", err)
	}
	if got := w.get(mine.Commit); got.State != upload.StagingPrepared {
		t.Errorf("a refused Claim wrote the row: %s", got.State)
	}
	if c := must(w, commits.Claim(alice, mine.Commit)); c.State != upload.StagingCommitting {
		t.Errorf("alice's own Claim: %s", c.State)
	}
	a := w.bound(w.alice, w.r1)
	if _, err := do(w, commits.Complete(bob, mine.Commit, a.Entry, a.Asset)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bob's Complete of alice's commit: %v", err)
	}
	if _, err := do(w, commits.Quarantine(bob, mine.Commit, "failed/x", upload.FailSourceMissing, "")); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bob's Quarantine of alice's commit: %v", err)
	}
	if got := w.get(mine.Commit); got.State != upload.StagingCommitting {
		t.Errorf("a refused write changed the row: %s", got.State)
	}
	if c := must(w, commits.Complete(alice, mine.Commit, a.Entry, a.Asset)); c.State != upload.StagingCompleted {
		t.Errorf("alice's own Complete: %s", c.State)
	}
	if c := must(w, commits.Quarantine(sys, theirs.Commit, "failed/x", upload.FailSourceMissing, "")); c.State != upload.StagingQuarantined {
		t.Errorf("the system scope's Quarantine: %s", c.State)
	}
	if _, err := do(w, commits.Create(bob, w.spec(w.alice, w.r1))); !errors.Is(err, upload.ErrInvalid) {
		t.Errorf("bob created a commit for alice: %v", err)
	}
	// The row is written as its owner: a commit made for bob names bob.
	if c := w.get(theirs.Commit); c.Owner != w.bob {
		t.Errorf("owner of bob's commit: %d", c.Owner)
	}
}

func TestOperationStatuses(t *testing.T) {
	w := newWorld(t)
	statuses := func(user owner.UserID, ids ...id.ID) []upload.Operation {
		return view(w, store.OperationStatuses(owner.Of(user), ids))
	}
	enqueue := func(user owner.UserID) store.Created {
		return must(w, commits.Enqueue(sys, w.spec(user, w.r1)))
	}
	settle := func(c store.Created, code string) {
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			_, err := receiptstore.SettleIngest(tx, c.Receipt, c.Commit, code)
			return struct{}{}, err
		}))
	}
	// The ingest creates the Asset: committing, then complete with the Asset.
	ingest := func(c store.Created, user owner.UserID) assetstoretest.Inserted {
		a := w.bound(user, w.r1)
		must(w, commits.Claim(sys, c.Commit))
		must(w, commits.Complete(sys, c.Commit, a.Entry, a.Asset))
		return a
	}
	stages := pipelinestore.Stages{}
	identity := func(a assetstoretest.Inserted) pipelinestore.Identity {
		f := view(w, stages.Facts(a.Asset, pipeline.Analyze, w.now))
		return pipelinestore.Identity{Asset: a.Asset, Fence: a.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: f.Row.Desired}
	}
	analyze := func(a assetstoretest.Inserted) {
		must(w, stages.Acknowledge(pipelinestore.Ack{Identity: identity(a)}))
	}
	analyzeFails := func(a assetstoretest.Inserted) {
		must(w, stages.FailWrite(pipelinestore.Failed{Identity: identity(a), Previous: 0}))
	}

	// pending receipt: pending.
	first := enqueue(w.alice)
	got := statuses(w.alice, first.Receipt)
	if len(got) != 1 || got[0].Status != upload.StatusPending || got[0].Filename != "a.jpg" || got[0].ReceiptID != first.Receipt.String() {
		t.Fatalf("pending: %+v", got)
	}
	// completed receipt, Asset active in its media item, first analyze not run: pending (INV-12, I-7).
	a := ingest(first, w.alice)
	settle(first, "")
	if got = statuses(w.alice, first.Receipt); got[0].Status != upload.StatusPending {
		t.Fatalf("completed before listed: %+v", got)
	}
	// the first analyze applies: completed.
	analyze(a)
	if got = statuses(w.alice, first.Receipt); got[0].Status != upload.StatusCompleted {
		t.Fatalf("listed: %+v", got)
	}
	// the Asset leaves active (E5): reads listed, so completed, with or without the analyze.
	second := enqueue(w.alice)
	b := ingest(second, w.alice)
	settle(second, "")
	if got = statuses(w.alice, second.Receipt); got[0].Status != upload.StatusPending {
		t.Fatalf("second before: %+v", got)
	}
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { _, err := assetstoretest.Trash(tx, b); return struct{}{}, err }))
	if got = statuses(w.alice, second.Receipt); got[0].Status != upload.StatusCompleted {
		t.Fatalf("trashed asset: %+v", got)
	}
	// ... and returns to active before its first analyze (E7): pending again.
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		e, err := (assetstore.Entries{}).Get(tx, b.Entry)
		if err != nil {
			return struct{}{}, err
		}
		_, err = (assetstore.Entries{}).Restore(tx, assetstore.RestoreCommit{Entry: b.Entry, Path: e.Path, PathKey: strings.ToLower(e.Path), ParentKey: "in", Stat: fileStat})
		return struct{}{}, err
	}))
	if got = statuses(w.alice, second.Receipt); got[0].Status != upload.StatusPending {
		t.Fatalf("returned to active: %+v", got)
	}
	// a failure row of the analyze also lists it.
	analyzeFails(b)
	if got = statuses(w.alice, second.Receipt); got[0].Status != upload.StatusCompleted {
		t.Fatalf("failed analyze: %+v", got)
	}
	// a failed receipt: failed, whether or not anything is listed.
	third := enqueue(w.alice)
	must(w, commits.Quarantine(sys, third.Commit, "failed/x", upload.FailUnsupportedMedia, "bad"))
	settle(third, receipt.CodeStagingQuarantined)
	if got = statuses(w.alice, third.Receipt); got[0].Status != upload.StatusFailed {
		t.Fatalf("failed: %+v", got)
	}
	// order of ids kept; unknown, other-owner and non-ingest receipts left out.
	unknown := id.Nth(4242)
	bobs := enqueue(w.bob)
	got = statuses(w.alice, third.Receipt, unknown, bobs.Receipt, first.Receipt)
	if len(got) != 2 || got[0].ReceiptID != third.Receipt.String() || got[1].ReceiptID != first.Receipt.String() {
		t.Fatalf("selection: %+v", got)
	}
	if got = statuses(w.bob, bobs.Receipt, first.Receipt); len(got) != 1 || got[0].ReceiptID != bobs.Receipt.String() {
		t.Fatalf("owner scope: %+v", got)
	}
	other := id.Nth(4343)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, receiptstore.Create(tx, other, receipt.KindReprocess, "x")
	}))
	if got = statuses(w.alice, other); len(got) != 0 {
		t.Fatalf("a reprocess receipt: %+v", got)
	}
}

// upload-operation-status E9 (amendment 501): the staging commit goes with its
// Repository while the receipt stays; the owner's read joins it to nothing and
// the status is derived again as (none): the upload is left out, whatever the
// receipt's state.
func TestOperationStatusAfterTheRepositoryGoes(t *testing.T) {
	w := newWorld(t)
	pending := must(w, commits.Enqueue(sys, w.spec(w.alice, w.r2)))
	failed := must(w, commits.Enqueue(sys, w.spec(w.alice, w.r2)))
	must(w, commits.Quarantine(sys, failed.Commit, "failed/x", upload.FailUnsupportedMedia, "bad"))
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := receiptstore.SettleIngest(tx, failed.Receipt, failed.Commit, receipt.CodeStagingQuarantined)
		return struct{}{}, err
	}))
	kept := must(w, commits.Enqueue(sys, w.spec(w.alice, w.r1)))
	ids := []id.ID{pending.Receipt, failed.Receipt, kept.Receipt}
	before := view(w, store.OperationStatuses(owner.Of(w.alice), ids))
	if len(before) != 3 || before[0].Status != upload.StatusPending || before[1].Status != upload.StatusFailed {
		t.Fatalf("before: %+v", before)
	}
	// The one function that deletes a Repository has one caller built later
	// (storage/compose.RemoveRepository, DESIGN 6.3), so the cascade is
	// written here as the database runs it: the Repository's staging commits
	// go (repository_id ON DELETE CASCADE, held by TestForeignKeys), nothing
	// deletes a receipt.
	w.exec("DELETE FROM repository_staging_commits WHERE repository_id = ?1", w.r2.String())
	if n := w.count("catalog_operation_receipts", "receipt_id IN (?1, ?2)", pending.Receipt.String(), failed.Receipt.String()); n != 2 {
		t.Fatalf("receipts: %d, want both kept", n)
	}
	after := view(w, store.OperationStatuses(owner.Of(w.alice), ids))
	if len(after) != 1 || after[0].ReceiptID != kept.Receipt.String() || after[0].Status != upload.StatusPending {
		t.Fatalf("after: %+v", after)
	}
}
