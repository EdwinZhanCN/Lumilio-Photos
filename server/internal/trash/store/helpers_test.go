package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

var (
	ops      = store.Operations{}
	ret      = store.Retention{}
	listings = store.Listings{}
)

// world is a catalog with two users and two Repositories.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	now        time.Time
	n          int
	trashN     uint64
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		eventstore.Schema, pipelinestore.Schema, sidecarstore.Schema, store.Schema)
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

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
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

func look[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := look(w, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) run(f func(tx db.Tx) error) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
}

// photo is a present, bound entry and its Asset of a user, in a Repository.
func (w *world) photo(user owner.UserID, repo id.ID) assetstoretest.Inserted {
	w.t.Helper()
	w.n++
	return w.named(user, repo, fmt.Sprintf("d/p%d.jpg", w.n), fmt.Sprintf("seed-%d", w.n))
}

func (w *world) named(user owner.UserID, repo id.ID, name, seed string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repo, Name: name, Seed: seed, Type: asset.Photo})
		return err
	})
	return in
}

// selection is the Delete a request for the Assets decides and begins, as the
// ops do: facts, the decision, the content identity and the journal.
func (w *world) beginDelete(scope owner.Scope, assets ...id.ID) (trash.DeletePlan, trash.OperationRow) {
	w.t.Helper()
	plan, row, err := w.tryBeginDelete(scope, store.Actor{Name: "web:user:1"}, assets...)
	if err != nil {
		w.t.Fatalf("begin delete: %v", err)
	}
	return plan, row
}

func (w *world) tryBeginDelete(scope owner.Scope, actor store.Actor, assets ...id.ID) (trash.DeletePlan, trash.OperationRow, error) {
	w.t.Helper()
	ids := trash.UniqueIDs(assets)
	facts := view(w, listings.DeleteFacts(scope, ids))
	plan, err := trash.DecideDelete(trash.DeleteFacts{Assets: facts, DeletedAt: w.now, NewID: func() id.ID { w.trashN++; return id.Nth(70000 + w.trashN) }})
	if err != nil {
		return plan, trash.OperationRow{}, err
	}
	var contents []id.ID
	for _, m := range plan.Moves {
		contents = append(contents, m.ContentID)
	}
	identity := view(w, listings.Content(contents))
	for i, m := range plan.Moves {
		plan.Moves[i].HashAlgorithm, plan.Moves[i].ContentHash = identity[m.ContentID].Algorithm, identity[m.ContentID].Hash
	}
	row, err := do(w, ops.BeginDelete(actor, plan))
	return plan, row, err
}

func (w *world) keys(plan trash.DeletePlan) []store.TrashedMove {
	var out []store.TrashedMove
	for _, m := range plan.Moves {
		out = append(out, store.TrashedMove{TrashMove: m, PathKey: lower(m.Path), ParentKey: "d"})
	}
	return out
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// trashed runs a whole Delete: begin, advance, commit.
func (w *world) trashed(scope owner.Scope, assets ...id.ID) (trash.DeletePlan, trash.OperationRow) {
	w.t.Helper()
	plan, row := w.beginDelete(scope, assets...)
	must(w, ops.Advance(row.OperationID))
	must(w, ops.CommitTrash(store.CommitTrashIn{OperationID: row.OperationID, By: trash.ByRun, Moves: w.keys(plan), DeletedAt: plan.DeletedAt}))
	return plan, view(w, ops.ByID(row.OperationID))
}

func (w *world) entry(eid id.ID) assetstore.Entry {
	w.t.Helper()
	var e assetstore.Entry
	w.run(func(tx db.Tx) error {
		var err error
		e, err = (assetstore.Entries{}).Get(tx, eid)
		return err
	})
	return e
}

func (w *world) entryGone(eid id.ID) bool {
	w.t.Helper()
	gone := false
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Get(tx, eid)
		gone = errors.Is(err, assetstore.ErrNotFound)
		return nil
	})
	return gone
}

func (w *world) assetState(aid id.ID) asset.LifecycleState {
	w.t.Helper()
	var s asset.LifecycleState
	w.run(func(tx db.Tx) error {
		var err error
		s, err = (assetstore.Assets{}).Lifecycle(tx, aid)
		return err
	})
	return s
}

func (w *world) count(table, where string, args ...any) int {
	w.t.Helper()
	return view(w, db.Read[int](func(q db.Query) (int, error) {
		var n int
		err := q.Row("SELECT COUNT(*) FROM "+table+" WHERE "+where, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) audits(action string) int {
	return w.count("lifecycle_audit_events", "action = ?1", action)
}
