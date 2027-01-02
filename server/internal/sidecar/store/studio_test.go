package store_test

import (
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/store"
)

var studio = store.Studio{}

// edited is the listed Assets of a scope and a Repository, in order.
func (w *world) edited(sc owner.Scope, repository id.ID) []id.ID {
	w.t.Helper()
	p := view(w, studio.List(sc, store.EditedQuery{Repository: repository, Limit: 50}))
	var out []id.ID
	for _, a := range p.Assets {
		out = append(out, a.Asset)
	}
	if int64(len(out)) != p.Total {
		w.t.Errorf("total %d of %v", p.Total, out)
	}
	return out
}

func TestStudioListFollowsSaves(t *testing.T) {
	w := newWorld(t)
	a, b := w.insertIn(w.r1, "a.jpg", "a"), w.insertIn(w.r2, "b.jpg", "b")
	save := func(in assetstoretest.Inserted, repo id.ID, edited bool) {
		t.Helper()
		w.tick(time.Second)
		must(w, studio.Save(sidecar.StudioEdit{Asset: in.Asset, Repository: repo, EditedAt: w.now}, edited))
	}
	all := owner.Everyone()
	save(a, w.r1, true)
	save(b, w.r2, true)
	if got := w.edited(all, id.ID{}); !slices.Equal(got, []id.ID{b.Asset, a.Asset}) {
		t.Errorf("last edited first: %v", got)
	}
	save(a, w.r1, true)
	p := view(w, studio.List(owner.Of(w.alice), store.EditedQuery{Limit: 1}))
	if len(p.Assets) != 1 || p.Total != 2 || p.Assets[0] != (store.Edited{Asset: a.Asset, OriginalFilename: "a.jpg", EditedAt: w.now}) {
		t.Errorf("first page %+v", p)
	}
	if got := w.edited(all, w.r2); !slices.Equal(got, []id.ID{b.Asset}) {
		t.Errorf("of one Repository: %v", got)
	}
	if got := w.edited(owner.Of(w.alice+1), id.ID{}); len(got) != 0 {
		t.Errorf("another user's: %v", got)
	}
	save(a, w.r1, false)
	if got := w.edited(all, id.ID{}); !slices.Equal(got, []id.ID{b.Asset}) {
		t.Errorf("after a reset: %v", got)
	}
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, b); return err })
	if got := w.edited(all, id.ID{}); len(got) != 0 {
		t.Errorf("in the trash: %v", got)
	}
}

// A mirror takes what the records say, for this Repository alone, and leaves a
// record saved since it was read.
func TestStudioMirror(t *testing.T) {
	w := newWorld(t)
	a, b, c, d := w.insertIn(w.r1, "a.jpg", "a"), w.insertIn(w.r1, "b.jpg", "b"), w.insertIn(w.r1, "c.jpg", "c"), w.insertIn(w.r2, "d.jpg", "d")
	edit := func(in assetstoretest.Inserted, repo id.ID, at time.Time) sidecar.StudioEdit {
		return sidecar.StudioEdit{Asset: in.Asset, Repository: repo, EditedAt: at}
	}
	before := w.now
	must(w, studio.Save(edit(b, w.r1, before), true))
	must(w, studio.Save(edit(d, w.r2, before), true))
	w.tick(time.Minute)
	asked := w.now
	w.tick(time.Second)
	must(w, studio.Save(edit(c, w.r1, w.now), true))
	gone := sidecar.StudioEdit{Asset: id.Nth(77777), Repository: w.r1, EditedAt: before}
	must(w, studio.Mirror(w.r1, asked, []sidecar.StudioEdit{edit(a, w.r1, before.Add(-time.Hour)), edit(c, w.r1, before), gone}))
	if got := w.edited(owner.Everyone(), id.ID{}); !slices.Equal(got, []id.ID{c.Asset, d.Asset, a.Asset}) {
		t.Errorf("mirrored %v, want c, d and a", got)
	}
	must(w, studio.Mirror(w.r1, asked, nil))
	if got := w.edited(owner.Everyone(), id.ID{}); !slices.Equal(got, []id.ID{c.Asset, d.Asset}) {
		t.Errorf("after the records went: %v", got)
	}
}
