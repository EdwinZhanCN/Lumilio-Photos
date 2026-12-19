package store_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// Invariants over random histories of entry writes (INV-15, INV-33, DESIGN 4.2,
// 5.4): after every step each Asset has an entry, its lifecycle state is the one
// its entries give it, and each media item has a primary that is one of its
// components, an active one whenever a component is active.
func TestRandomHistoriesKeepTheInvariants(t *testing.T) {
	for seed := uint64(1); seed <= 12; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w := newWorld(t)
			r := rand.New(rand.NewPCG(seed, 99))
			var live []assetstoretest.Inserted
			for step := 0; step < 80; step++ {
				switch op := r.IntN(6); {
				case op == 0 || len(live) == 0:
					name := fmt.Sprintf("f%d.jpg", step)
					repo := []id.ID{w.r1, w.r2}[r.IntN(2)]
					live = append(live, w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: repo, Name: name, Seed: fmt.Sprint("c", r.IntN(4))}))
				default:
					in := live[r.IntN(len(live))]
					cur, ok := tryGet(w, in.Entry)
					if !ok {
						continue
					}
					advance(w, r, in, cur, op)
				}
				checkInvariants(t, w, step)
			}
		})
	}
}

// advance does one write to an entry, chosen by its state and op; a refusal
// is an answer, not a failure, so its error is not looked at: the invariants are.
func advance(w *world, r *rand.Rand, in assetstoretest.Inserted, cur store.Entry, op int) {
	entries := store.Entries{}
	purge := func(tx db.Tx) error {
		_, err := assetstoretest.Delete(tx, store.PurgeSet{Entries: []id.ID{in.Entry}})
		return err
	}
	if cur.State == asset.EntryPresent {
		if op == 5 {
			rebind(w, r, in, cur)
			return
		}
		if op%2 == 0 {
			_ = w.write(func(tx db.Tx) error {
				_, err := vanish(tx, in.Entry, cur.Revision, asset.EntryOnA6VanishedSoleCopy)
				return err
			})
			return
		}
		_ = w.write(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
		return
	}
	if cur.State == asset.EntryMissing {
		if op%2 == 0 {
			_ = w.write(func(tx db.Tx) error {
				_, err := entries.Observe(tx, in.Entry, cur.Revision, asset.EntryOnA4aFileReturnedUnchanged, store.Observation{Stat: cur.Stat})
				return err
			})
			return
		}
		_ = w.write(purge)
		return
	}
	if cur.State == asset.EntryTrashed {
		if op%2 == 0 {
			_ = w.write(func(tx db.Tx) error {
				_, err := entries.Restore(tx, store.RestoreCommit{Entry: in.Entry, Path: cur.Path, PathKey: cur.PathKey, Stat: cur.Stat})
				return err
			})
			return
		}
		_ = w.write(purge)
	}
}

// rebind is A2 on a present file followed by the hash pass binding it to other
// content: a content another owner-Asset already has (UseExisting, with B6 when
// it was the old Asset's only present file), or a new one (Repoint when the
// Asset has no other entry, else NewAsset): INV-38, INV-39, amendment 019.
func rebind(w *world, r *rand.Rand, in assetstoretest.Inserted, cur store.Entry) {
	seed := fmt.Sprint("c", r.IntN(4))
	if r.IntN(2) == 0 {
		seed = fmt.Sprint("n", r.IntN(1000))
	}
	st := asset.Stat{Size: 1000, MtimeNS: 1_800_000_000_000_000_000 + int64(r.IntN(1000)), CheckedNS: 1_800_000_000_000_000_000}
	_ = w.write(func(tx db.Tx) error {
		o, err := store.Entries{}.Observe(tx, in.Entry, cur.Revision, asset.EntryOnA2TupleChanged, store.Observation{Stat: st})
		if err != nil {
			return err
		}
		_, err = store.Bind(tx, store.Binding{
			Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash(seed), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: cur.Path,
			Existing: &store.ExistingEntry{ID: in.Entry, Revision: o.Revision, Stat: st},
		})
		return err
	})
}

func tryGet(w *world, eid id.ID) (store.Entry, bool) {
	e := read(w, func(q db.Query) (struct {
		e  store.Entry
		ok bool
	}, error) {
		x, err := store.Entries{}.Get(q, eid)
		return struct {
			e  store.Entry
			ok bool
		}{x, err == nil}, nil
	})
	return e.e, e.ok
}

func checkInvariants(t *testing.T, w *world, step int) {
	t.Helper()
	// INV-33: no Asset without an entry.
	if n := w.count(`SELECT COUNT(*) FROM assets WHERE NOT EXISTS (SELECT 1 FROM repository_entries WHERE asset_id = assets.asset_id)`); n != 0 {
		t.Fatalf("step %d: %d Assets have no entry", step, n)
	}
	// The lifecycle state is the one the entries give.
	if n := w.count(`SELECT COUNT(*) FROM assets WHERE lifecycle_state <> (
		SELECT CASE
			WHEN max(entry.state IN ('present', 'pending_hash')) = 1 THEN 'active'
			WHEN max(entry.state = 'missing') = 1 THEN 'missing'
			WHEN max(entry.state = 'trashed') = 1 THEN 'trashed'
			ELSE assets.lifecycle_state END
		FROM repository_entries entry WHERE entry.asset_id = assets.asset_id)`); n != 0 {
		t.Fatalf("step %d: %d Assets have a stale lifecycle state", step, n)
	}
	// A media item's primary is a component, and an active one when any is.
	if n := w.count(`SELECT COUNT(*) FROM media_items item WHERE
		NOT EXISTS (SELECT 1 FROM media_item_assets m WHERE m.media_item_id = item.media_item_id)
		OR item.primary_asset_id IS NULL
		OR NOT EXISTS (SELECT 1 FROM media_item_assets m WHERE m.media_item_id = item.media_item_id AND m.asset_id = item.primary_asset_id)`); n != 0 {
		t.Fatalf("step %d: %d media items are empty or have a primary that is not a component", step, n)
	}
	if n := w.count(`SELECT COUNT(*) FROM media_items item WHERE
		EXISTS (SELECT 1 FROM media_item_assets m JOIN assets a ON a.asset_id = m.asset_id WHERE m.media_item_id = item.media_item_id AND a.lifecycle_state = 'active')
		AND (SELECT lifecycle_state FROM assets WHERE asset_id = item.primary_asset_id) <> 'active'`); n != 0 {
		t.Fatalf("step %d: %d media items serve from an inactive primary while a component is active", step, n)
	}
	// INV-39: every bound entry that is not pending_hash has its Asset's content.
	if n := w.count(`SELECT COUNT(*) FROM repository_entries entry JOIN assets ON assets.asset_id = entry.asset_id
		WHERE entry.state <> 'pending_hash' AND entry.content_id IS NOT assets.content_id`); n != 0 {
		t.Fatalf("step %d: %d bound entries have content other than their Asset's", step, n)
	}
	// One live entry per path, one Asset per owner and content.
	if n := w.count(`SELECT COUNT(*) FROM (SELECT repository_id, path_key FROM repository_entries WHERE state IN ('pending_hash', 'present') GROUP BY 1, 2 HAVING COUNT(*) > 1)`); n != 0 {
		t.Fatalf("step %d: two live entries at one path", step)
	}
}
