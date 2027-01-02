package store_test

import (
	"slices"
	"strings"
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

// A mirror takes what the records say, for this Repository alone.
func TestStudioMirror(t *testing.T) {
	w := newWorld(t)
	a, b, c, d := w.insertIn(w.r1, "a.jpg", "a"), w.insertIn(w.r1, "b.jpg", "b"), w.insertIn(w.r1, "c.jpg", "c"), w.insertIn(w.r2, "d.jpg", "d")
	edit := func(in assetstoretest.Inserted, at time.Time) sidecar.StudioEdit {
		return sidecar.StudioEdit{Asset: in.Asset, EditedAt: at}
	}
	save := func(in assetstoretest.Inserted, repo id.ID) {
		must(w, studio.Save(sidecar.StudioEdit{Asset: in.Asset, Repository: repo, EditedAt: w.now}, true))
	}
	first := w.now
	save(b, w.r1)
	save(c, w.r1)
	save(d, w.r2)
	w.tick(time.Minute)
	gone := sidecar.StudioEdit{Asset: id.Nth(77777), EditedAt: first}
	must(w, studio.Mirror(w.r1, store.Found{Asked: w.now, Edits: []sidecar.StudioEdit{edit(a, first.Add(-time.Hour)), gone}, Unread: []id.ID{c.Asset}}))
	got := w.edited(owner.Everyone(), id.ID{})
	slices.SortFunc(got[:2], func(x, y id.ID) int { return strings.Compare(x.String(), y.String()) })
	if !slices.Equal(got, []id.ID{c.Asset, d.Asset, a.Asset}) {
		t.Errorf("mirrored %v, want the unread c, d of the other Repository and a", got)
	}
	// Of two Repositories' records of one Asset the last edited is listed.
	w.tick(time.Minute)
	must(w, studio.Mirror(w.r1, store.Found{Asked: w.now, Edits: []sidecar.StudioEdit{edit(d, first.Add(-time.Hour))}}))
	if got := w.edited(owner.Everyone(), id.ID{}); !slices.Equal(got, []id.ID{d.Asset}) {
		t.Errorf("listed %v", got)
	}
	if p := view(w, studio.List(owner.Everyone(), store.EditedQuery{Limit: 5})); !p.Assets[0].EditedAt.Equal(first) {
		t.Errorf("the older record won: %v", p.Assets[0].EditedAt)
	}
}

// A save while the records are read has the last word, whatever the clock of the
// record says: a mirror neither brings back what was reset nor drops what was
// saved.
func TestStudioSaveWinsOverAMirrorThatReadBefore(t *testing.T) {
	w := newWorld(t)
	a, b := w.insertIn(w.r1, "a.jpg", "a"), w.insertIn(w.r1, "b.jpg", "b")
	edit := func(in assetstoretest.Inserted, at time.Time) sidecar.StudioEdit {
		return sidecar.StudioEdit{Asset: in.Asset, Repository: w.r1, EditedAt: at}
	}
	ahead := w.now.Add(24 * time.Hour)
	must(w, studio.Save(edit(a, ahead), true))
	w.tick(time.Minute)
	read := store.Found{Asked: w.now, Edits: []sidecar.StudioEdit{edit(a, ahead)}}
	stamped := w.now.Add(-time.Second)
	w.tick(time.Second)
	must(w, studio.Save(edit(a, w.now), false))
	must(w, studio.Save(edit(b, stamped), true))
	must(w, studio.Mirror(w.r1, read))
	want := []id.ID{b.Asset}
	if got := w.edited(owner.Everyone(), id.ID{}); !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
	w.tick(time.Minute)
	must(w, studio.Mirror(w.r1, store.Found{Asked: w.now, Edits: []sidecar.StudioEdit{edit(b, stamped)}}))
	if got := w.edited(owner.Everyone(), id.ID{}); !slices.Equal(got, want) {
		t.Errorf("after the next scan %v, want %v", got, want)
	}
	if n := w.count("SELECT COUNT(*) FROM studio_edits"); n != 1 {
		t.Errorf("%d rows after the reset record was read", n)
	}
}
