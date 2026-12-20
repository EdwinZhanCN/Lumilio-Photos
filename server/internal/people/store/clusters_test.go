package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/store"
)

// onePerson is a person of alice with one face on its own Asset.
func (w *world) onePerson(user owner.UserID, name string) (people.ClusterID, people.FaceID) {
	w.t.Helper()
	r := w.detect(user, w.photo(user, name), face(sq(0, 0, 50), 0.9, 0))
	return w.person(user, r.Faces[0]), r.Faces[0]
}

func TestCreateGetList(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	p1, f1 := w.onePerson(w.alice, "a.jpg")
	r := w.detect(w.alice, w.photo(w.alice, "b.jpg"), face(sq(0, 0, 50), 0.9, 0), face(sq(100, 0, 50), 0.8, 0))
	p2 := w.person(w.alice, r.Faces...)
	p3, _ := w.onePerson(w.alice, "c.jpg")

	got := view(w, clusters.Get(as, p1, id.ID{}))
	if got.ID != p1 || got.Name != nil || got.IsConfirmed || got.IsHidden || got.MemberCount != 1 || got.AssetCount != 1 || got.CoverFace != f1 || got.RepresentativeAsset.IsZero() {
		t.Errorf("person = %+v", got)
	}
	if got.State() != people.PersonAuto {
		t.Errorf("state = %v", got.State())
	}
	// More members first, then the newest; a confirmed person before both.
	page := view(w, clusters.List(as, store.ListQuery{}))
	if page.Total != 3 || len(page.People) != 3 || page.People[0].ID != p2 || page.People[1].ID != p3 || page.People[2].ID != p1 {
		t.Errorf("order = %+v", page)
	}
	must(w, clusters.Rename(as, p1, "Ann"))
	page = view(w, clusters.List(as, store.ListQuery{}))
	if page.People[0].ID != p1 || page.People[0].Name == nil || *page.People[0].Name != "Ann" {
		t.Errorf("confirmed first: %+v", page.People[0])
	}
	// Hidden people are left out unless asked for; the page is clamped.
	must(w, clusters.SetHidden(as, p2, true))
	if page = view(w, clusters.List(as, store.ListQuery{})); page.Total != 2 {
		t.Errorf("hidden listed: %d", page.Total)
	}
	q := store.ListQuery{}
	q.IncludeHidden = true
	q.Limit, q.Offset = 1, -5
	if page = view(w, clusters.List(as, q)); page.Total != 3 || len(page.People) != 1 {
		t.Errorf("include hidden: %+v", page)
	}
	// A Repository filter keeps the people with a face there.
	q = store.ListQuery{}
	q.Repository = w.repo[w.bob]
	if page = view(w, clusters.List(as, q)); page.Total != 0 || len(page.People) != 0 {
		t.Errorf("other repository: %+v", page)
	}
	q.Repository = w.repo[w.alice]
	if page = view(w, clusters.List(as, q)); page.Total != 2 {
		t.Errorf("own repository: %+v", page)
	}
	// A person with no active face is not served, though its row exists.
	in := w.ins(w.alice, "gone.jpg")
	r = w.detect(w.alice, in.Asset, face(sq(0, 0, 50), 0.9, 0))
	p4 := w.person(w.alice, r.Faces[0])
	w.trash(in)
	if _, err := look(w, clusters.Get(as, p4, id.ID{})); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("a person with no active face: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(p4)); n != 1 {
		t.Error("the row is gone")
	}
}

func TestRenameCells(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	p, _ := w.onePerson(w.alice, "a.jpg")
	// auto -> confirmed, the name trimmed; confirmed -> confirmed, replaced.
	must(w, clusters.Rename(as, p, "  Ann "))
	got := view(w, clusters.Get(as, p, id.ID{}))
	if got.Name == nil || *got.Name != "Ann" || !got.IsConfirmed || got.State() != people.PersonConfirmed {
		t.Errorf("after rename: %+v", got)
	}
	must(w, clusters.Rename(as, p, "Anna"))
	if got = view(w, clusters.Get(as, p, id.ID{})); *got.Name != "Anna" {
		t.Errorf("renamed again: %+v", got)
	}
	// Hidden stays hidden: auto-hidden -> confirmed-hidden.
	q, _ := w.onePerson(w.alice, "b.jpg")
	must(w, clusters.SetHidden(as, q, true))
	must(w, clusters.Rename(as, q, "Bo"))
	if got = view(w, clusters.Get(as, q, id.ID{})); got.State() != people.PersonConfirmedHidden {
		t.Errorf("hidden rename: %v", got.State())
	}
	refuses(w, "blank name", clusters.Rename(as, p, "  "), people.ErrInvalid)
	refusesByCell(w, "absent person", clusters.Rename(as, 9999, "x"), people.ErrNotFound,
		personCell(people.PersonAbsent, people.PerRename))
	// A row of an owner the scope does not see is Absent (amendment 560); the
	// blank name is refused before the person is read.
	bobP, _ := w.onePerson(w.bob, "bob.jpg")
	refusesByCell(w, "another owner's person", clusters.Rename(as, bobP, "x"), people.ErrNotFound,
		personCell(people.PersonAbsent, people.PerRename))
	refuses(w, "blank name of an absent person", clusters.Rename(as, 9999, " "), people.ErrInvalid)
}

// A live person whose every face is on a trashed Asset is not seen by the
// person read: rename steps its own state's cell, whose refusal is the 404,
// and the row is unchanged (amendment 560).
func TestRenameUnreadPersonByCell(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	for _, s := range []people.PersonState{people.PersonAuto, people.PersonAutoHidden, people.PersonConfirmed, people.PersonConfirmedHidden} {
		in := w.ins(w.alice, string(s)+".jpg")
		p := w.person(w.alice, w.detect(w.alice, in.Asset, face(sq(0, 0, 50), 0.9, 0)).Faces[0])
		if s.Confirmed() {
			must(w, clusters.Rename(as, p, "Ann"))
		}
		if s.Hidden() {
			must(w, clusters.SetHidden(as, p, true))
		}
		w.trash(in)
		refusesByCell(w, fmt.Sprintf("rename %v with no active face", s), clusters.Rename(as, p, "Bo"), people.ErrNotFound,
			personCell(s, people.PerRename))
		refuses(w, fmt.Sprintf("blank rename %v with no active face", s), clusters.Rename(as, p, ""), people.ErrInvalid)
	}
}

func TestHideCells(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	hiddenAt := func(p people.ClusterID) any {
		return w.count(`SELECT COALESCE(hidden_at, 0) FROM face_clusters WHERE cluster_id = ?1`, int64(p))
	}
	updatedAt := func(p people.ClusterID) int64 {
		return w.count(`SELECT updated_at FROM face_clusters WHERE cluster_id = ?1`, int64(p))
	}
	for _, confirmed := range []bool{false, true} {
		p, _ := w.onePerson(w.alice, fmt.Sprintf("a%v.jpg", confirmed))
		if confirmed {
			must(w, clusters.Rename(as, p, "Ann"))
		}
		must(w, clusters.SetHidden(as, p, false)) // unhide of a shown person: idempotent
		if hiddenAt(p) != int64(0) {
			t.Errorf("unhide set hidden_at")
		}
		must(w, clusters.SetHidden(as, p, true))
		first := hiddenAt(p)
		if first == int64(0) || view(w, clusters.Get(as, p, id.ID{})).State() != people.PersonOf(true, confirmed, true) {
			t.Errorf("hide of confirmed=%v: %v", confirmed, first)
		}
		w.tick(time.Second)
		updated := updatedAt(p)
		// A repeated hide keeps hidden_at and refreshes updated_at (QUESTIONS
		// E180; amendment 562).
		must(w, clusters.SetHidden(as, p, true))
		if hiddenAt(p) != first {
			t.Errorf("a repeated hide of confirmed=%v rewrote hidden_at", confirmed)
		}
		if updatedAt(p) == updated {
			t.Errorf("a repeated hide of confirmed=%v did not refresh updated_at", confirmed)
		}
		if view(w, clusters.Get(as, p, id.ID{})).State() != people.PersonOf(true, confirmed, true) {
			t.Errorf("a repeated hide of confirmed=%v changed the state", confirmed)
		}
		must(w, clusters.SetHidden(as, p, false))
		if hiddenAt(p) != int64(0) || view(w, clusters.Get(as, p, id.ID{})).State() != people.PersonOf(true, confirmed, false) {
			t.Errorf("unhide of confirmed=%v", confirmed)
		}
	}
	refuses(w, "hide an absent person", clusters.SetHidden(as, 77, true), people.ErrNotFound)
	refuses(w, "unhide an absent person", clusters.SetHidden(as, 77, false), people.ErrNotFound)
}

func TestSetCover(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 50), 0.9, 0), face(sq(100, 0, 20), 0.5, 1))
	p := w.person(w.alice, r.Faces...)
	if got := view(w, clusters.Get(as, p, id.ID{})); got.CoverFace != r.Faces[0] {
		t.Fatalf("cover = %d", got.CoverFace)
	}
	must(w, clusters.SetCover(as, p, r.Faces[1]))
	if got := view(w, clusters.Get(as, p, id.ID{})); got.CoverFace != r.Faces[1] {
		t.Errorf("cover after set = %d", got.CoverFace)
	}
	if n := w.count(`SELECT confidence_score = 0.5 FROM face_clusters WHERE cluster_id = ?1`, int64(p)); n != 1 {
		t.Errorf("score not taken from the face")
	}
	_, other := w.onePerson(w.alice, "b.jpg")
	refusesByCell(w, "face of another person", clusters.SetCover(as, p, other), people.ErrNotFound,
		personCell(people.PersonAuto, people.PerSetCover))
	refusesByCell(w, "unclustered face", clusters.SetCover(as, p, w.detect(w.alice, w.photo(w.alice, "u.jpg"), face(sq(0, 0, 10), 0.9, 0)).Faces[0]), people.ErrNotFound,
		personCell(people.PersonAuto, people.PerSetCover))
	refuses(w, "unknown face", clusters.SetCover(as, p, 9999), people.ErrNotFound)
	refuses(w, "absent person", clusters.SetCover(as, 9999, r.Faces[0]), people.ErrNotFound)
}

func TestMerge(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	target, tf := w.onePerson(w.alice, "t.jpg")
	must(w, clusters.Rename(as, target, "Target"))
	must(w, clusters.SetHidden(as, target, true))
	s1, f1 := w.onePerson(w.alice, "s1.jpg")
	s2, f2 := w.onePerson(w.alice, "s2.jpg")
	bobP, _ := w.onePerson(w.bob, "bob.jpg")

	refuses(w, "absent target", clusters.Merge(as, 9999, []people.ClusterID{s1}), people.ErrNotFound)
	refuses(w, "absent source", clusters.Merge(as, target, []people.ClusterID{s1, 9999}), people.ErrNotFound)
	refuses(w, "another owner's source", clusters.Merge(as, target, []people.ClusterID{s1, bobP}), people.ErrNotFound)
	// No source left: the target's own merge-target cell's refusal (amendment
	// 561); an absent target is its 404 first.
	refusesByCell(w, "no source", clusters.Merge(as, target, nil), people.ErrMergeNoSource,
		personCell(people.PersonConfirmedHidden, people.PerMergeTarget))
	refusesByCell(w, "only the target and repeats", clusters.Merge(as, target, []people.ClusterID{target, target}), people.ErrMergeNoSource,
		personCell(people.PersonConfirmedHidden, people.PerMergeTarget))
	refusesByCell(w, "no source into an absent target", clusters.Merge(as, 9999, nil), people.ErrNotFound,
		personCell(people.PersonAbsent, people.PerMergeTarget))
	refusesByCell(w, "no source into an auto target", clusters.Merge(as, s1, []people.ClusterID{s1}), people.ErrMergeNoSource,
		personCell(people.PersonAuto, people.PerMergeTarget))
	if errors.Is(people.ErrMergeNoSource, people.ErrInvalid) {
		t.Error("the merge-into-self sentinel wraps ErrInvalid")
	}
	// Even an administrator may not fold one owner's person into another's.
	refusesByCell(w, "cross owner", clusters.Merge(owner.Everyone(), target, []people.ClusterID{bobP}), people.ErrCrossOwner,
		personCell(people.PersonAuto, people.PerMergeSource))

	m := must(w, clusters.Merge(as, target, []people.ClusterID{s1, s1, s2, target}))
	if len(m.Sources) != 2 {
		t.Errorf("sources = %v", m.Sources)
	}
	got := view(w, clusters.Get(as, target, id.ID{}))
	if got.MemberCount != 3 || got.Name == nil || *got.Name != "Target" || got.State() != people.PersonConfirmedHidden {
		t.Errorf("merged = %+v", got)
	}
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id IN (?1, ?2)`, int64(s1), int64(s2)); n != 0 {
		t.Errorf("sources left: %d", n)
	}
	for _, f := range []people.FaceID{f1, f2} {
		if n := w.count(`SELECT is_manual FROM face_cluster_members WHERE face_id = ?1 AND cluster_id = ?2`, int64(f), int64(target)); n != 1 {
			t.Errorf("face %d is not a manual member of the target", f)
		}
	}
	if n := w.count(`SELECT is_manual FROM face_cluster_members WHERE face_id = ?1`, int64(tf)); n != 0 {
		t.Errorf("the target's own member became manual")
	}
	if n := w.count(`SELECT member_count FROM face_clusters WHERE cluster_id = ?1`, int64(target)); n != 3 {
		t.Errorf("member_count = %d", n)
	}
}

func TestRefreshAndSweep(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 10), 0.9, 0), face(sq(100, 0, 60), 0.6, 1))
	p := w.person(w.alice, r.Faces...)
	// The representative is the primary face (the larger one), whatever its confidence.
	if n := w.count(`SELECT representative_face_id FROM face_clusters WHERE cluster_id = ?1`, int64(p)); n != int64(r.Faces[1]) {
		t.Errorf("representative = %d, want the primary %d", n, r.Faces[1])
	}
	// Emptied people go, named or not; an empty cluster that is gone or that
	// the scope does not see is left alone.
	named, nf := w.onePerson(w.alice, "n.jpg")
	must(w, clusters.Rename(as, named, "Named"))
	must(w, members.Remove(as, named, nf))
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(named)); n != 0 {
		t.Errorf("a named person emptied by a removal survived")
	}
	must(w, clusters.Refresh(sys, []people.ClusterID{9999, p}))
	// SweepEmpty: after recognition the confirmed ones are spared, the reset
	// deletes every empty one.
	emptyAuto := must(w, clusters.Create(sys, w.alice, r.Faces[0], 0.5))
	emptyConf := must(w, clusters.Create(sys, w.alice, r.Faces[0], 0.5))
	w.exec(`UPDATE face_clusters SET is_confirmed = 1 WHERE cluster_id = ?1`, int64(emptyConf))
	if n := must(w, clusters.SweepEmpty(owner.Of(w.bob), false)); n != 0 {
		t.Errorf("bob swept alice's clusters: %d", n)
	}
	if n := must(w, clusters.SweepEmpty(sys, true)); n != 1 {
		t.Errorf("sweep spared-confirmed deleted %d", n)
	}
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(emptyAuto)) != 0 || w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(emptyConf)) != 1 {
		t.Error("the sweep spared the wrong one")
	}
	// The spared one keeps its state: confirmed x rebuild-sweep -> confirmed,
	// and confirmed-hidden the same (amendment 497).
	w.exec(`UPDATE face_clusters SET is_hidden = 1 WHERE cluster_id = ?1`, int64(emptyConf))
	if n := must(w, clusters.SweepEmpty(sys, true)); n != 0 {
		t.Errorf("sweep spared-confirmed deleted %d confirmed-hidden", n)
	}
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1 AND is_confirmed = 1 AND is_hidden = 1`, int64(emptyConf)); n != 1 {
		t.Error("the spared confirmed-hidden person changed")
	}
	if n := must(w, clusters.SweepEmpty(sys, false)); n != 1 {
		t.Errorf("reset sweep deleted %d", n)
	}
	refuses(w, "create for an owner the scope does not see", clusters.Create(owner.Of(w.bob), w.alice, r.Faces[0], 0.5), people.ErrNotFound)
}

func TestFacesAndCrop(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	in := w.ins(w.alice, "a.jpg")
	r := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0), face(sq(100, 0, 60), 0.6, 1))
	p := w.person(w.alice, r.Faces...)
	must(w, members.Move(as, r.Faces[0], p)) // already there: no write
	page := view(w, clusters.Faces(as, p, id.ID{}, 0, 0))
	if page.Total != 2 || len(page.Faces) != 2 || page.Faces[0].ID != r.Faces[1] || !page.Faces[0].IsRepresentative || page.Faces[1].IsRepresentative {
		t.Fatalf("faces = %+v", page)
	}
	if f := page.Faces[0]; f.Asset != in.Asset || !f.HasCrop || f.IsManual || f.Filename != "a.jpg" || f.UploadTime == nil {
		t.Errorf("face = %+v", f)
	}
	if page = view(w, clusters.Faces(as, p, id.ID{}, 1, 1)); len(page.Faces) != 1 || page.Total != 2 || page.Faces[0].ID != r.Faces[0] {
		t.Errorf("second page = %+v", page)
	}
	c := view(w, clusters.Crop(as, p, r.Faces[0], id.ID{}))
	if c.Face != r.Faces[0] || c.Repository != w.repo[w.alice] || c.Crop != (people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"}) {
		t.Errorf("crop = %+v", c)
	}
	if _, err := look(w, clusters.Crop(as, p, 9999, id.ID{})); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("crop of a non-member: %v", err)
	}
	if _, err := look(w, clusters.Faces(as, 9999, id.ID{}, 0, 0)); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("faces of an absent person: %v", err)
	}
}

// Each list has the bounds of its old handler: people 24 of 100, faces 60 of 200.
func TestPageBounds(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	for i := range 101 {
		w.onePerson(w.alice, fmt.Sprintf("p%d.jpg", i))
	}
	page := view(w, clusters.List(as, store.ListQuery{}))
	if page.Total != 101 || len(page.People) != people.PeoplePageDefault || people.PeoplePageDefault != 24 {
		t.Errorf("default page = %d of %d", len(page.People), page.Total)
	}
	if page = view(w, clusters.List(as, store.ListQuery{Limit: 1000})); len(page.People) != people.PeoplePageMax || people.PeoplePageMax != 100 {
		t.Errorf("over-max page = %d", len(page.People))
	}

	var fs []store.NewFace
	for i := range 201 {
		fs = append(fs, face(sq(float32(i), 0, 10), 0.9, 0))
	}
	r := w.detect(w.alice, w.photo(w.alice, "crowd.jpg"), fs...)
	p := w.person(w.alice, r.Faces...)
	fp := view(w, clusters.Faces(as, p, id.ID{}, 0, 0))
	if fp.Total != 201 || len(fp.Faces) != people.FacesPageDefault || people.FacesPageDefault != 60 {
		t.Errorf("default faces page = %d of %d", len(fp.Faces), fp.Total)
	}
	if fp = view(w, clusters.Faces(as, p, id.ID{}, 1000, 0)); len(fp.Faces) != people.FacesPageMax || people.FacesPageMax != 200 {
		t.Errorf("over-max faces page = %d", len(fp.Faces))
	}
}
