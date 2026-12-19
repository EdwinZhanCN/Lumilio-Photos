package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/store"
)

// TestOwnerScope reads as the other owner and as the invalid scope (INV-07):
// every function that reads an Asset's owner finds nothing of alice's. Everyone
// and System are the administrator's and the pipeline's scopes and see every
// owner, as the old nil owner did. The writes of this store have no owner (the
// tables carry none): they run as the pipeline, and a refusal of one changes
// nothing, which the other tests hold.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	w.saveOCR(a, "secret")
	w.put(a, "m", vec(1, 0))
	space := view(w, embeddings.Default(search.EmbeddingSemantic)).ID
	before := w.snapshot()

	for _, sc := range []owner.Scope{owner.Of(w.bob), {}} {
		if got := view(w, ocr.Get(sc, a)); got != nil {
			t.Errorf("scope %v reads alice's OCR result: %+v", sc, got)
		}
		if got := view(w, ocr.Documents(sc, []id.ID{a})); len(got) != 0 {
			t.Errorf("scope %v reads alice's OCR documents: %+v", sc, got)
		}
		if got := view(w, ocr.DocumentsAfter(sc, id.ID{}, 10)); len(got) != 0 {
			t.Errorf("scope %v walks alice's OCR documents: %+v", sc, got)
		}
		if _, err := readOf(w, embeddings.Query(sc, a)); !errors.Is(err, search.ErrEmbeddingMissing) {
			t.Errorf("scope %v reads alice's query vector: %v", sc, err)
		}
		if got := view(w, embeddings.Nearest(sc, store.NearestQuery{Space: space, Vector: vec(1, 0), Limit: 10})); len(got) != 0 {
			t.Errorf("scope %v finds alice's vectors: %+v", sc, got)
		}
	}
	for _, sc := range []owner.Scope{owner.Of(w.alice), owner.Everyone(), owner.System()} {
		if got := view(w, ocr.Get(sc, a)); got == nil || len(got.Items) != 1 {
			t.Errorf("scope %v: %+v", sc, got)
		}
		if got := view(w, ocr.Documents(sc, []id.ID{a})); len(got) != 1 {
			t.Errorf("scope %v: %+v", sc, got)
		}
		if got := view(w, embeddings.Nearest(sc, store.NearestQuery{Space: space, Vector: vec(1, 0), Limit: 10})); len(got) != 1 {
			t.Errorf("scope %v: %+v", sc, got)
		}
	}
	if w.snapshot() != before {
		t.Error("a read changed the catalog")
	}
}
