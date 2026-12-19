package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

func record(n uint64, name, seed string, at time.Time) store.AdoptRecord {
	return store.AdoptRecord{
		TrashID: id.Nth(8000 + n), OriginalPath: "d/" + name, PathKey: "d/" + name, ParentKey: "d",
		HashAlgorithm: asset.HashAlgorithm, ContentHash: assetstoretest.Hash(seed), Size: 1000, MtimeNS: 1_700_000_000_000_000_000,
		DeletedAt: at, Type: asset.Photo, MimeType: "image/jpeg",
	}
}

// H2: a record this catalog never wrote is adopted held, with the time of the
// record; a known trash id and one a running journal names are skipped; a
// missing row of the same Asset at the path is superseded (C5).
func TestAdoptInherited(t *testing.T) {
	w := newWorld(t)
	at := w.now.Add(-48 * time.Hour)
	in := store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{record(1, "a.jpg", "adopt-a", at), record(2, "b.jpg", "adopt-b", at)}}
	got := must(w, ret.Adopt(owner.System(), in))
	if got.Adopted != 2 || len(got.Known) != 0 || len(got.Running) != 0 {
		t.Fatalf("adopt %+v", got)
	}
	rows := view(w, listings.Trashed(owner.Of(w.alice), w.r1, store.Cursor{}, 10))
	if len(rows) != 2 {
		t.Fatalf("two trashed entries: %+v", rows)
	}
	for _, r := range rows {
		if r.Retention.Hold != trash.HoldInherited || !r.Retention.TrashedAt.Equal(at) || r.Candidate.State != asset.EntryTrashed {
			t.Fatalf("adopted row %+v", r)
		}
		if w.assetState(r.Candidate.Asset) != asset.LifecycleTrashed {
			t.Fatal("an adopted Asset is trashed")
		}
	}
	// Held entries are listed by the holds read and never by the expiry.
	if held := view(w, ret.Held(owner.Of(w.alice), id.ID{})); len(held) != 2 {
		t.Fatalf("held: %v", held)
	}
	if exp := view(w, listings.Expired(owner.System(), w.r1, w.now, store.Cursor{}, 10)); len(exp) != 0 {
		t.Fatalf("a held entry is never expired: %+v", exp)
	}
	// The same records again are known; the rebuild is idempotent.
	again := must(w, ret.Adopt(owner.System(), in))
	if again.Adopted != 0 || len(again.Known) != 2 {
		t.Fatalf("second adopt %+v", again)
	}
	// A record a running journal names is the catalog's own Delete: skipped.
	c := w.photo(w.alice, w.r1)
	plan, _ := w.beginDelete(owner.Of(w.alice), c.Asset)
	racing := record(3, "c.jpg", "adopt-c", at)
	racing.TrashID = plan.Moves[0].TrashID
	got = must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{racing}}))
	if got.Adopted != 0 || len(got.Running) != 1 {
		t.Fatalf("a running journal's trash id: %+v", got)
	}
	// A hash this catalog cannot hold is skipped, not adopted.
	odd := record(4, "d.jpg", "adopt-d", at)
	odd.HashAlgorithm = "sha1"
	if got = must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{odd}})); len(got.Skipped) != 1 {
		t.Fatalf("odd record: %+v", got)
	}
	// A scope that does not see the owner adopts nothing for it.
	if _, err := do(w, ret.Adopt(owner.Of(w.bob), in)); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("another user's scope: %v", err)
	}
}

// C5: a row a scan marked missing at the adopted path is superseded by the
// trashed row, and the Asset keeps an entry throughout.
func TestAdoptSupersedesMissing(t *testing.T) {
	w := newWorld(t)
	a := w.named(w.alice, w.r1, "d/a.jpg", "adopt-a")
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.MarkMissing(tx, proof.MintAbsence(w.r1, "d/a.jpg", false), a.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	got := must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{record(1, "a.jpg", "adopt-a", w.now)}}))
	if got.Adopted != 1 || !w.entryGone(a.Entry) {
		t.Fatalf("adopt %+v, missing row gone: %v", got, w.entryGone(a.Entry))
	}
	if w.count("repository_entries", "asset_id = ?1", a.Asset.String()) != 1 || w.assetState(a.Asset) != asset.LifecycleTrashed {
		t.Fatal("the Asset keeps one trashed entry")
	}
}

// H3: accepting retention lifts the hold of the selected Assets' held files or
// of one Repository's, restarts the clock and audits once; it releases nothing
// twice and nothing outside the scope.
func TestAcceptRetention(t *testing.T) {
	w := newWorld(t)
	at := w.now.Add(-100 * 24 * time.Hour)
	must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{record(1, "a.jpg", "acc-a", at), record(2, "b.jpg", "acc-b", at)}}))
	must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r2, Owner: w.bob, Records: []store.AdoptRecord{record(3, "c.jpg", "acc-c", at)}}))
	rows := view(w, listings.Trashed(owner.System(), id.ID{}, store.Cursor{}, 10))
	if len(rows) != 3 {
		t.Fatalf("rows %+v", rows)
	}
	var a1 id.ID
	for _, r := range rows {
		if r.Path == "d/a.jpg" {
			a1 = r.Candidate.Asset
		}
	}
	if _, err := do(w, ret.Accept(owner.Of(w.alice), store.AcceptIn{})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("an acceptance names something: %v", err)
	}
	// By Asset; bob's Asset is outside alice's scope.
	var bobs id.ID
	for _, r := range rows {
		if r.Path == "d/c.jpg" {
			bobs = r.Candidate.Asset
		}
	}
	got := must(w, ret.Accept(owner.Of(w.alice), store.AcceptIn{Assets: []id.ID{a1, bobs}, Actor: store.Actor{Name: "web:user:1"}, Confirmation: trash.ConfirmationExplicit}))
	if got.Entries != 1 {
		t.Fatalf("accepted %+v", got)
	}
	if held := view(w, ret.Held(owner.Of(w.alice), id.ID{})); len(held) != 1 {
		t.Fatalf("one of alice's files is still held: %v", held)
	}
	for _, x := range view(w, listings.TrashedOf(owner.Of(w.alice), []id.ID{a1})) {
		if x.Retention.Hold != "" || !x.Retention.TrashedAt.Equal(w.now) {
			t.Fatalf("an accepted file's clock restarts now: %+v", x.Retention)
		}
	}
	if w.count("lifecycle_audit_events", "action = 'trash_hold_released' AND target_type = 'asset' AND confirmation_type = 'explicit_lifecycle_action' AND details LIKE '%\"entries\":1%'") != 1 {
		t.Fatal("one audit row for the acceptance")
	}
	// The same Asset again releases nothing and audits nothing.
	if got = must(w, ret.Accept(owner.Of(w.alice), store.AcceptIn{Assets: []id.ID{a1}})); got.Entries != 0 || w.audits("trash_hold_released") != 1 {
		t.Fatalf("second acceptance %+v", got)
	}
	// By Repository: every held file of r1 in alice's scope, audited against the Repository.
	if got = must(w, ret.Accept(owner.Of(w.alice), store.AcceptIn{Repository: w.r1})); got.Entries != 1 {
		t.Fatalf("by repository %+v", got)
	}
	if w.count("lifecycle_audit_events", "action = 'trash_hold_released' AND target_type = 'repository' AND target_id = ?1", w.r1.String()) != 1 {
		t.Fatal("the repository acceptance is audited against the repository")
	}
	// An accepted file expires by the clock now.
	w.tick(31 * 24 * time.Hour)
	cut := w.now.Add(-30 * 24 * time.Hour)
	if exp := view(w, listings.Expired(owner.System(), w.r1, cut, store.Cursor{}, 10)); len(exp) != 2 {
		t.Fatalf("both accepted files are due after the window: %+v", exp)
	}
	if exp := view(w, listings.Expired(owner.System(), w.r2, cut, store.Cursor{}, 10)); len(exp) != 0 {
		t.Fatalf("bob's file is still held: %+v", exp)
	}
}

// INV-07: every function that reads or writes through a scope sees only the
// Assets of its owner; the invalid scope sees nothing and says so.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.bob, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	w.trashed(owner.Of(w.bob), b.Asset)
	both := []id.ID{a.Asset, b.Asset}
	for name, fn := range map[string]func(owner.Scope) (int, error){
		"TrashedOf": func(s owner.Scope) (int, error) {
			r, err := look(w, listings.TrashedOf(s, both))
			return len(r), err
		},
		"Trashed": func(s owner.Scope) (int, error) {
			r, err := look(w, listings.Trashed(s, id.ID{}, store.Cursor{}, 10))
			return len(r), err
		},
		"Expired": func(s owner.Scope) (int, error) {
			r, err := look(w, listings.Expired(s, w.r1, w.now.Add(time.Hour), store.Cursor{}, 10))
			return len(r), err
		},
		"Restorable": func(s owner.Scope) (int, error) {
			r, err := look(w, listings.Restorable(s, both))
			return len(r), err
		},
		"DeleteFacts": func(s owner.Scope) (int, error) {
			r, err := look(w, listings.DeleteFacts(s, both))
			n := 0
			for _, f := range r {
				n += len(f.Entries)
			}
			return n, err
		},
	} {
		if n, err := fn(owner.Of(w.alice)); err != nil || n != 1 {
			t.Errorf("%s as alice: %d, %v", name, n, err)
		}
		if n, err := fn(owner.Of(w.bob)); err != nil || n != 1 {
			t.Errorf("%s as bob: %d, %v", name, n, err)
		}
		if n, err := fn(owner.System()); err != nil || n != 2 {
			t.Errorf("%s as system: %d, %v", name, n, err)
		}
		if n, err := fn(owner.Everyone()); err != nil || n != 2 {
			t.Errorf("%s as everyone: %d, %v", name, n, err)
		}
		if _, err := fn(owner.Scope{}); !errors.Is(err, store.ErrScope) {
			t.Errorf("%s with the invalid scope: %v", name, err)
		}
	}
	if _, err := look(w, listings.MissingOf(owner.Scope{}, both)); !errors.Is(err, store.ErrScope) {
		t.Errorf("MissingOf with the invalid scope: %v", err)
	}
	if _, err := look(w, listings.MissingIn(owner.Scope{}, w.r1, id.ID{}, 1)); !errors.Is(err, store.ErrScope) {
		t.Errorf("MissingIn with the invalid scope: %v", err)
	}
	if _, err := look(w, ret.Held(owner.Scope{}, id.ID{})); !errors.Is(err, store.ErrScope) {
		t.Errorf("Held with the invalid scope: %v", err)
	}
	if _, err := do(w, ret.Accept(owner.Scope{}, store.AcceptIn{Assets: both})); !errors.Is(err, store.ErrScope) {
		t.Errorf("Accept with the invalid scope: %v", err)
	}
	// Bob cannot select alice's Asset to delete: it has no file in his scope.
	c := w.photo(w.alice, w.r1)
	if _, _, err := w.tryBeginDelete(owner.Of(w.bob), store.Actor{}, c.Asset); err == nil {
		t.Error("a user begins the Delete of another user's Asset")
	} else {
		var rej *trash.Rejection
		if !errors.As(err, &rej) || rej.Reason != trash.ReasonAssetMissing {
			t.Errorf("another user's Asset is asset_missing: %v", err)
		}
	}
	// A purge writes through the candidates it is given, which a scoped listing made.
	rows := view(w, listings.Trashed(owner.Of(w.bob), id.ID{}, store.Cursor{}, 10))
	out := must(w, store.Purges{}.Batch(store.PurgeIn{Entries: candidates(rows), Action: store.ActionEmptyTrash}))
	if len(out.Purged) != 1 || w.entry(a.Entry).State != asset.EntryTrashed || !w.entryGone(b.Entry) {
		t.Fatalf("bob empties his trash only: %+v", out)
	}
}

// The tables hold the invariants their CHECKs state: a Delete journal is never
// at catalog_committed, the pairs of (status, phase) are the machines' states,
// a hold is the one value.
func TestSchemaChecks(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	insert := func(kind, status, phase string) error {
		return w.writeErr(func(tx db.Tx) error {
			_, err := tx.Exec(`INSERT INTO trash_operations (operation_id, request_id, kind, payload_hash, payload, actor, target_id, phase, status, created_at, updated_at)
				VALUES (?1, ?1, ?2, ?3, '{}', 'x', ?4, ?5, ?6, 1, 1)`, tx.NewID().String(), kind, assetstoretest.Hash("p"), a.Asset.String(), phase, status)
			return err
		})
	}
	ok := [][3]string{
		{"trash_assets", "running", "prepared"}, {"trash_assets", "running", "filesystem_applied"},
		{"restore_assets", "running", "catalog_committed"}, {"trash_assets", "completed", "completed"}, {"restore_assets", "rolled_back", "failed"},
	}
	for _, c := range ok {
		if err := insert(c[0], c[1], c[2]); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	bad := [][3]string{
		{"trash_assets", "running", "catalog_committed"}, {"trash_assets", "completed", "prepared"}, {"restore_assets", "running", "failed"},
		{"restore_assets", "failed", "rollback_required"}, {"other", "running", "prepared"},
	}
	for _, c := range bad {
		if err := insert(c[0], c[1], c[2]); err == nil {
			t.Errorf("%v was accepted", c)
		}
	}
	err := w.writeErr(func(tx db.Tx) error {
		_, err := tx.Exec(`INSERT INTO trash_retention (entry_id, trashed_at, trash_hold) VALUES (?1, 1, 'other')`, a.Entry.String())
		return err
	})
	if err == nil {
		t.Error("a hold other than inherited was accepted")
	}
	// A retention row names an entry that exists.
	err = w.writeErr(func(tx db.Tx) error {
		_, err := tx.Exec(`INSERT INTO trash_retention (entry_id, trashed_at) VALUES (?1, 1)`, id.Nth(5).String())
		return err
	})
	if err == nil {
		t.Error("a retention row of no entry was accepted")
	}
}

// Amendment 446: a record's Facts are applied to the Asset its bind made, in
// the adopt transaction; a nil Facts writes none.
func TestAdoptAppliesSidecarFacts(t *testing.T) {
	w := newWorld(t)
	at := w.now.Add(-48 * time.Hour)
	with := record(1, "a.jpg", "facts-a", at)
	rating := 4
	with.Facts = &sidecar.Record{
		Content:   sidecar.Content{HashAlgorithm: with.HashAlgorithm, ContentHash: with.ContentHash, Size: with.Size},
		Facts:     sidecar.Facts{Rating: &rating, Liked: true, Tags: []string{"sea", " sand"}},
		UpdatedAt: at,
	}
	without := record(2, "b.jpg", "facts-b", at)
	got := must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{with, without}}))
	if got.Adopted != 2 {
		t.Fatalf("adopt %+v", got)
	}
	rows := view(w, listings.Trashed(owner.Of(w.alice), w.r1, store.Cursor{}, 10))
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	for _, r := range rows {
		a := r.Candidate.Asset
		tags := w.count("asset_tags", "asset_id = ?1 AND source = 'user'", a.String())
		if r.TrashID == with.TrashID {
			if w.count("assets", "asset_id = ?1 AND rating = 4 AND liked = 1", a.String()) != 1 || tags != 2 {
				t.Fatalf("facts of the adopted record: tags %d", tags)
			}
			if w.count("tags", "tag_name = ' sand'") != 1 {
				t.Fatal("a tag is taken under the name the sidecar has")
			}
		} else if w.count("assets", "asset_id = ?1 AND COALESCE(rating, 0) = 0 AND liked = 0", a.String()) != 1 || tags != 0 {
			t.Fatalf("a record with no Facts writes none (tags %d)", tags)
		}
	}
}

// Amendment 500, trash-retention (none) x H1 -> expired: a recovery commits a
// journal with the request's deleted_at, so a Delete whose Repository stayed
// offline longer than the retention is committed expired, and the next expiry
// lists it at once; the same commit with an unknown retention (0 days) writes
// the same row.
func TestLateRecoveryCommitIsExpiredAtOnce(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	plan, row := w.beginDelete(owner.Of(w.alice), a.Asset)
	requested := plan.DeletedAt
	w.tick(31 * 24 * time.Hour)
	c := must(w, ops.CommitTrash(store.CommitTrashIn{
		OperationID: row.OperationID, By: trash.ByRecover, Moves: w.keys(plan), DeletedAt: requested, RetentionDays: 30,
	}))
	if c.Trashed != 1 {
		t.Fatalf("late recovery commit %+v", c)
	}
	r := view(w, ret.Get(a.Entry))
	if r == nil || !r.TrashedAt.Equal(requested) || r.Hold != "" {
		t.Fatalf("the row keeps the request's time: %+v", r)
	}
	if st := trash.RetentionStateOf(r, w.now, 30); st != trash.RetentionExpired {
		t.Fatalf("the row derives %s", st)
	}
	exp := view(w, listings.Expired(owner.System(), w.r1, w.now.Add(-30*24*time.Hour), store.Cursor{}, 10))
	if len(exp) != 1 || exp[0].Candidate.Entry != a.Entry {
		t.Fatalf("the next expiry lists it: %+v", exp)
	}

	// A commit within the retention derives retained, and one whose caller
	// does not know the retention writes the same row.
	b := w.photo(w.alice, w.r1)
	plan, row = w.beginDelete(owner.Of(w.alice), b.Asset)
	must(w, ops.Advance(row.OperationID))
	must(w, ops.CommitTrash(store.CommitTrashIn{OperationID: row.OperationID, By: trash.ByRun, Moves: w.keys(plan), DeletedAt: plan.DeletedAt}))
	if r := view(w, ret.Get(b.Entry)); r == nil || !r.TrashedAt.Equal(plan.DeletedAt) || trash.RetentionStateOf(r, w.now, 30) != trash.RetentionRetained {
		t.Fatalf("an on-time commit: %+v", r)
	}
}
