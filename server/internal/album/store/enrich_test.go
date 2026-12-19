package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
)

// An enrichment request is the one stage request of pipeline/store, at the
// interactive class, for the content the Asset has.
func TestRequestEnrichRequestsTheEnrichStageInteractively(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo(w.alice, "a.jpg"), w.photo(w.alice, "b.jpg")
	sc := owner.Of(w.alice)

	n := must(w, albums.RequestEnrich(sc, []store.Candidate{{Asset: a.Asset, Content: a.Content, Photo: true}, {Asset: b.Asset, Content: b.Content, Photo: true}}))
	if n != 2 {
		t.Fatalf("requested %d", n)
	}
	type row struct {
		desired, priority int64
		version, content  string
	}
	read := func(in id.ID) row {
		var r row
		w.run(func(tx dbTx) error {
			return tx.Row(`SELECT desired_version, priority, pipeline_version, source_content_id FROM asset_pipeline_state WHERE asset_id = ?1 AND stage = 'enrich'`, in.String()).
				Scan(&r.desired, &r.priority, &r.version, &r.content)
		})
		return r
	}
	got := read(a.Asset)
	if got.desired != 1 || got.priority != int64(pipeline.Interactive) || got.version != pipeline.Version || got.content != a.Content.String() {
		t.Fatalf("stage row = %+v", got)
	}
	// A second request is a new generation of the same stage.
	must(w, albums.RequestEnrich(sc, []store.Candidate{{Asset: a.Asset, Content: a.Content, Photo: true}}))
	if got = read(a.Asset); got.desired != 2 {
		t.Fatalf("second request = %+v", got)
	}
	if got = read(b.Asset); got.desired != 1 {
		t.Fatalf("an untouched Asset = %+v", got)
	}
	// Nothing to request is nothing; an invalid scope and an unknown Asset are refused.
	if n := must(w, albums.RequestEnrich(sc, nil)); n != 0 {
		t.Fatalf("requested %d of nothing", n)
	}
	if _, err := do(w, albums.RequestEnrich(owner.Scope{}, []store.Candidate{{Asset: a.Asset, Content: a.Content}})); !errors.Is(err, store_ErrScope) {
		t.Fatalf("invalid scope: %v", err)
	}
	if _, err := do(w, albums.RequestEnrich(sc, []store.Candidate{{Asset: a.Asset, Content: a.Content}, {Asset: id.Nth(99), Content: a.Content}})); err == nil {
		t.Fatal("an unknown Asset was requested")
	}
	// The failed batch rolled back whole: a's request of that batch is not there.
	if got = read(a.Asset); got.desired != 2 {
		t.Fatalf("a refused batch moved the stage: %+v", got)
	}
}

func TestEnrichCandidateReadsAnAssetTheScopeSees(t *testing.T) {
	w := newWorld(t)
	pic, song := w.photo(w.alice, "a.jpg"), w.insert(w.alice, w.r1, "s.mp3", "AUDIO")
	sc := owner.Of(w.alice)
	c := view(w, albums.EnrichCandidate(sc, pic.Asset))
	if c.Asset != pic.Asset || c.Content != pic.Content || !c.Photo {
		t.Fatalf("photo = %+v", c)
	}
	if c = view(w, albums.EnrichCandidate(sc, song.Asset)); c.Photo {
		t.Fatalf("audio is a photo: %+v", c)
	}
	// A trashed Asset is still read (any lifecycle state), another user's is not.
	w.trash(pic)
	if c = view(w, albums.EnrichCandidate(sc, pic.Asset)); c.Asset != pic.Asset {
		t.Fatalf("trashed = %+v", c)
	}
	for name, s := range map[string]owner.Scope{"bob": owner.Of(w.bob), "invalid": {}} {
		if _, err := catalogRead(w, albums.EnrichCandidate(s, song.Asset)); !errors.Is(err, assetstore.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := catalogRead(w, albums.EnrichCandidate(owner.Everyone(), id.Nth(99))); !errors.Is(err, assetstore.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}
