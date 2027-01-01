package compose_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/compose"
	sharestore "lumilio.dev/server/internal/share/store"
)

func newLink(hash string) sharestore.NewLink {
	return sharestore.NewLink{TokenHash: []byte(hash), TokenSeed: []byte("seed"), Title: "Event", ExpiresInDays: 7}
}

func rows(w *world) int {
	return view(w, db.Read[int](func(q db.Query) (int, error) {
		var n int
		return n, q.Row(`SELECT count(*) FROM share_links`).Scan(&n)
	}))
}

func TestCreateResolvedWritesAnAssetSnapshotLink(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo(w.alice), w.photo(w.alice)
	ids := []id.ID{a.Asset, b.Asset}
	l := must(w, compose.CreateResolved(w.alice, newLink("h1"), ids, "event:42"))
	if l.Owner != w.alice || l.SourceKind != share.SourceAssetSnapshot || l.SourceRef == nil || *l.SourceRef != "event:42" || len(l.AssetIDs) != 2 {
		t.Errorf("link = %+v", l)
	}
	g := view(w, sharestore.Links{}.Resolve([]byte("h1"), w.now))
	if g.Link().ID != l.ID || !g.Link().Has(a.Asset) || !g.Link().Has(b.Asset) {
		t.Errorf("the minted hash does not resolve to the link: %+v", g.Link())
	}
}

func TestCreateResolvedRefusesTooManyAndNoneWithNoRow(t *testing.T) {
	w := newWorld(t)
	many := make([]id.ID, share.MaxAssets+1)
	for i := range many {
		many[i] = id.Nth(uint64(i + 10))
	}
	if _, err := do(w, compose.CreateResolved(w.alice, newLink("h2"), many, "event:1")); !errors.Is(err, share.ErrTooLarge) {
		t.Errorf("5001 = %v", err)
	}
	if _, err := do(w, compose.CreateResolved(w.alice, newLink("h3"), nil, "event:1")); !errors.Is(err, share.ErrSourceEmpty) {
		t.Errorf("none = %v", err)
	}
	if n := rows(w); n != 0 {
		t.Errorf("%d rows written", n)
	}
}

// The link is part of the caller's transaction: a later failure leaves none.
func TestCreateResolvedIsAtomicWithTheCallersTransaction(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	boom := errors.New("later statement failed")
	_, err := do(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if _, err := compose.CreateResolved(w.alice, newLink("h4"), []id.ID{a.Asset}, "event:1")(tx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, boom
	}))
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if n := rows(w); n != 0 {
		t.Errorf("%d rows written", n)
	}
}
