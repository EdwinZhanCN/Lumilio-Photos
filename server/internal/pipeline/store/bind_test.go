package store_test

import (
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/store"
)

var fileStat = asset.Stat{Size: 1000, MtimeNS: 1_700_000_000_000_000_000, CheckedNS: 1_700_000_000_000_000_000}

func mime(t asset.Type) string {
	switch t {
	case asset.Video:
		return "video/mp4"
	case asset.Audio:
		return "audio/mpeg"
	case asset.Photo:
	}
	return "image/jpeg"
}

// bind is the hash pass's bind of a new file in a Repository, through the
// pipeline's Bind.
func (w *world) bind(repo id.ID, name, seed string, typ asset.Type) store.Bound {
	w.t.Helper()
	var out store.Bound
	w.run(func(tx db.Tx) error {
		e, err := (assetstore.Entries{}).Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: repo, Path: name, PathKey: strings.ToLower(name),
			Kind: asset.File, Stat: fileStat, State: asset.EntryPendingHash,
		})
		if err != nil {
			return err
		}
		out, err = store.Bind(tx, assetstore.Binding{
			Owner: w.alice, Content: assetstore.Content{FullHash: assetstoretest.Hash(seed), Size: 1000}, Type: typ,
			MimeType: mime(typ), OriginalFilename: name, Existing: &assetstore.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: fileStat},
		})
		return err
	})
	return out
}

func (w *world) stageSet(a id.ID) []pipeline.Stage {
	w.t.Helper()
	var out []pipeline.Stage
	for _, f := range view(w, stages.ForAsset(a, w.now)) {
		out = append(out, f.Row.Stage)
	}
	return out
}

// Activation: a bind of a new Asset makes its media item and requests the
// stages of its type at the background class, and the Asset is processing.
func TestBindActivatesTheAsset(t *testing.T) {
	w := newWorld(t)
	for typ, want := range map[asset.Type][]pipeline.Stage{
		asset.Photo: {pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich},
		asset.Video: {pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich, pipeline.Transcode},
		asset.Audio: {pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich, pipeline.Transcode},
	} {
		b := w.bind(w.r1, "f-"+string(typ), "seed-"+string(typ), typ)
		if !b.Created || b.MediaItem.IsZero() {
			t.Fatalf("%s: %+v", typ, b.Bound)
		}
		if !slices.Equal(b.Requested, want) {
			t.Errorf("%s requested %v, want %v", typ, b.Requested, want)
		}
		got := w.stageSet(b.Asset)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s has rows %v", typ, got)
		}
		for _, f := range view(w, stages.ForAsset(b.Asset, w.now)) {
			if f.Row.Priority != pipeline.Background || f.Row.Desired != 1 || f.Row.Fence != b.Content || f.Row.Version != pipeline.Version || w.stateOf(b.Asset, f.Row.Stage) != pipeline.StagePending {
				t.Errorf("%s %+v", typ, f.Row)
			}
		}
		if s := w.text(`SELECT json_extract(status, '$.state') FROM assets WHERE asset_id = ?1`, b.Asset.String()); s != "processing" {
			t.Errorf("%s status %s", typ, s)
		}
	}
}

func (w *world) stateOf(a id.ID, s pipeline.Stage) pipeline.StageState {
	w.t.Helper()
	return view(w, stages.State(a, s, w.now))
}

// A second entry of the same content (a copy in another Repository) finds every
// stage there and requests nothing; a stage that is missing is requested alone.
func TestBindRequestsOnlyWhatIsMissing(t *testing.T) {
	w := newWorld(t)
	first := w.bind(w.r1, "a.jpg", "same", asset.Photo)
	if len(first.Requested) != 3 {
		t.Fatalf("%v", first.Requested)
	}
	for _, s := range first.Requested {
		w.ack(store.Ack{Identity: store.Identity{Asset: first.Asset, Fence: first.Content, Stage: s, Version: pipeline.Version, Desired: 1}})
	}
	before := w.snapshot()
	copyOf := w.bind(w.r2, "copy.jpg", "same", asset.Photo)
	if copyOf.Asset != first.Asset || len(copyOf.Requested) != 0 {
		t.Errorf("copy: %+v requested %v", copyOf.Bound, copyOf.Requested)
	}
	after := w.snapshot()
	// Only the entry changed: no stage row, no status, no timestamp moved.
	if before != after {
		t.Errorf("a bind that finds every stage changed the stage rows or the status:\n%s\n%s", before, after)
	}
	w.exec(`DELETE FROM asset_pipeline_state WHERE asset_id = ?1 AND stage = 'derivatives'`, first.Asset.String())
	third := w.bind(w.r1, "third.jpg", "same", asset.Photo)
	if !slices.Equal(third.Requested, []pipeline.Stage{pipeline.Derivatives}) {
		t.Errorf("missing stage: %v", third.Requested)
	}
	if f := view(w, stages.Facts(first.Asset, pipeline.Analyze, w.now)); f.Row.Desired != 1 || f.Row.Applied != 1 {
		t.Errorf("an applied stage was requested again: %+v", f.Row)
	}
}

// A re-point of an Asset to new content (the scan's re-hash) is activated too:
// the stages of the old content reset to the new one.
func TestBindResetsStagesOfOtherContent(t *testing.T) {
	w := newWorld(t)
	first := w.bind(w.r1, "a.jpg", "v1", asset.Photo)
	for _, s := range first.Requested {
		w.ack(store.Ack{Identity: store.Identity{Asset: first.Asset, Fence: first.Content, Stage: s, Version: pipeline.Version, Desired: 1}})
	}
	var next store.Bound
	w.run(func(tx db.Tx) error {
		e, err := (assetstore.Entries{}).Get(tx, first.Entry)
		if err != nil {
			return err
		}
		st := asset.Stat{Size: 1000, MtimeNS: e.Stat.MtimeNS + 1, CheckedNS: e.Stat.CheckedNS + 1}
		e, err = (assetstore.Entries{}).Observe(tx, first.Entry, 0, asset.EntryOnA2TupleChanged, assetstore.Observation{Stat: st})
		if err != nil {
			return err
		}
		next, err = store.Bind(tx, assetstore.Binding{
			Owner: w.alice, Content: assetstore.Content{FullHash: assetstoretest.Hash("v2"), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "a.jpg", Existing: &assetstore.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: st},
		})
		return err
	})
	if next.Asset != first.Asset || next.Content == first.Content {
		t.Fatalf("the Asset was not re-pointed: %+v", next.Bound)
	}
	if len(next.Requested) != 3 {
		t.Fatalf("requested %v", next.Requested)
	}
	for _, f := range view(w, stages.ForAsset(first.Asset, w.now)) {
		if f.Row.Fence != next.Content || f.Row.Desired != 2 || f.Row.Applied != 1 || w.stateOf(first.Asset, f.Row.Stage) != pipeline.StagePending {
			t.Errorf("%+v", f.Row)
		}
	}
	// The outcome of the first generation is stale: the source moved.
	old := store.Identity{Asset: first.Asset, Fence: first.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1}
	if got := unchanged(w, "old generation", stages.Acknowledge(store.Ack{Identity: old})); got != pipeline.Stale {
		t.Errorf("%s", got)
	}
}

// A stage of another pipeline version resets the Asset's stages.
func TestBindResetsStagesOfAnotherVersion(t *testing.T) {
	w := newWorld(t)
	first := w.bind(w.r1, "a.jpg", "v1", asset.Photo)
	w.exec(`UPDATE asset_pipeline_state SET pipeline_version = 'asset-v0' WHERE asset_id = ?1 AND stage = 'enrich'`, first.Asset.String())
	again := w.bind(w.r2, "b.jpg", "v1", asset.Photo)
	if len(again.Requested) != 3 {
		t.Errorf("requested %v", again.Requested)
	}
	if f := view(w, stages.Facts(first.Asset, pipeline.Enrich, w.now)); f.Row.Version != pipeline.Version || f.Row.Desired != 2 {
		t.Errorf("%+v", f.Row)
	}
}

// A bind that inserts its entry (the known-content bind of an upload) activates
// when the entry is present; the trash commit's fallback row, which is trashed,
// activates nothing (legacy: ApplyAssetActivationTx returns unless the entry is
// present).
func TestBindOfAnInsertedEntry(t *testing.T) {
	w := newWorld(t)
	insert := func(name, seed string, state asset.EntryState, event asset.EntryEvent) store.Bound {
		w.t.Helper()
		var out store.Bound
		w.run(func(tx db.Tx) error {
			n := assetstore.NewEntry{Event: event, Repository: w.r1, Path: name, PathKey: strings.ToLower(name), Kind: asset.File, Stat: fileStat, State: state}
			if state == asset.EntryTrashed {
				n.TrashID = tx.NewID()
			}
			var err error
			out, err = store.Bind(tx, assetstore.Binding{
				Owner: w.alice, Content: assetstore.Content{FullHash: assetstoretest.Hash(seed), Size: 1000}, Type: asset.Photo,
				MimeType: "image/jpeg", OriginalFilename: name, New: &n,
			})
			return err
		})
		return out
	}
	present := insert("up.jpg", "up", asset.EntryPresent, asset.EntryOnB4KnownContentBind)
	if len(present.Requested) != 3 || w.stateOf(present.Asset, pipeline.Analyze) != pipeline.StagePending {
		t.Errorf("present insert requested %v", present.Requested)
	}
	trashed := insert("gone.jpg", "gone", asset.EntryTrashed, asset.EntryOnC1TrashCommit)
	if len(trashed.Requested) != 0 || len(w.stageSet(trashed.Asset)) != 0 {
		t.Errorf("trashed insert requested %v", trashed.Requested)
	}
}

// Activate's guard: nothing is requested for a missing entry, an entry that is
// not present, or an unbound one; the good case requests the stages once.
func TestActivateGuard(t *testing.T) {
	w := newWorld(t)
	activate := func(entry id.ID) []pipeline.Stage {
		var got []pipeline.Stage
		w.run(func(tx db.Tx) error {
			var err error
			got, err = store.Activate(tx, entry)
			return err
		})
		return got
	}
	none := func(name string, in assetstoretest.Inserted, got []pipeline.Stage) {
		t.Helper()
		if len(got) != 0 {
			t.Errorf("%s: requested %v", name, got)
		}
		if in.Asset.IsZero() {
			return
		}
		if rows := w.stageSet(in.Asset); len(rows) != 0 {
			t.Errorf("%s: stage rows %v", name, rows)
		}
	}

	none("missing entry", assetstoretest.Inserted{}, activate(id.Nth(999999)))

	entries := assetstore.Entries{}
	// Present rows that left the present state: trashed (C1), missing (A6) and
	// pending_hash (A2, a changed stat); each keeps its Asset and content.
	trashed := w.asset("trashed.jpg", asset.Photo)
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, trashed); return err })
	none("trashed", trashed, activate(trashed.Entry))

	gone := w.asset("gone.jpg", asset.Photo)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.MarkMissing(tx, proof.MintAbsence(w.r1, "gone.jpg", false), gone.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	none("missing", gone, activate(gone.Entry))

	changed := w.asset("changed.jpg", asset.Photo)
	w.run(func(tx db.Tx) error {
		st := fileStat
		st.MtimeNS++
		_, err := entries.Observe(tx, changed.Entry, 0, asset.EntryOnA2TupleChanged, assetstore.Observation{Stat: st})
		return err
	})
	none("pending_hash", changed, activate(changed.Entry))

	// A row the walk inserted and the hash pass has not bound: no Asset yet.
	var fresh id.ID
	w.run(func(tx db.Tx) error {
		e, err := entries.Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "fresh.jpg", PathKey: "fresh.jpg",
			Kind: asset.File, Stat: fileStat, State: asset.EntryPendingHash,
		})
		fresh = e.ID
		return err
	})
	none("unbound", assetstoretest.Inserted{}, activate(fresh))
	if n := w.count(`SELECT count(*) FROM asset_pipeline_state`); n != 0 {
		t.Errorf("%d stage rows after refused activations", n)
	}

	// Not tested here: an entry whose Asset has other content. asset/store keeps
	// the two in step (a re-hash with another live or trashed entry of the Asset
	// makes a new Asset), and only asset/store may write either table (rule
	// one-writer), so a storage test cannot make the state the guard defends.

	good := w.asset("good.jpg", asset.Photo)
	got := activate(good.Entry)
	want := []pipeline.Stage{pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich}
	if !slices.Equal(got, want) {
		t.Fatalf("good case requested %v, want %v", got, want)
	}
	rows := w.stageSet(good.Asset)
	slices.Sort(rows)
	slices.Sort(want)
	if !slices.Equal(rows, want) {
		t.Errorf("good case rows %v", rows)
	}
	if again := activate(good.Entry); len(again) != 0 {
		t.Errorf("second activation requested %v", again)
	}
}
