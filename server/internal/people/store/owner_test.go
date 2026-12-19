package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/store"
)

// TestOwnerScope reads and writes as the other owner and as the invalid scope
// (INV-07): every function of the store finds nothing of alice's and changes
// nothing. Everyone and System are the administrator's and the pipeline's
// scopes and see every owner, as the old nil owner did; they are checked at the
// end.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	in := w.ins(w.alice, "a.jpg")
	r := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0), face(sq(50, 0, 10), 0.9, 1))
	p := w.person(w.alice, r.Faces[0])
	p2 := w.person(w.alice, r.Faces[1])
	bobP, bobF := w.onePerson(w.bob, "bob.jpg")
	before := w.snapshot()

	for _, sc := range []owner.Scope{owner.Of(w.bob), {}} {
		denied := map[string]error{
			"get":    func() error { _, e := look(w, clusters.Get(sc, p, id.ID{})); return e }(),
			"faces":  func() error { _, e := look(w, clusters.Faces(sc, p, id.ID{}, 10, 0)); return e }(),
			"crop":   func() error { _, e := look(w, clusters.Crop(sc, p, r.Faces[0], id.ID{})); return e }(),
			"rename": func() error { _, e := do(w, clusters.Rename(sc, p, "x")); return e }(),
			"hide":   func() error { _, e := do(w, clusters.SetHidden(sc, p, true)); return e }(),
			"cover":  func() error { _, e := do(w, clusters.SetCover(sc, p, r.Faces[0])); return e }(),
			"merge":  func() error { _, e := do(w, clusters.Merge(sc, p, []people.ClusterID{p2})); return e }(),
			"merge into": func() error {
				_, e := do(w, clusters.Merge(sc, bobP, []people.ClusterID{p}))
				return e
			}(),
			"create":   func() error { _, e := do(w, clusters.Create(sc, w.alice, r.Faces[0], 0.5)); return e }(),
			"assign":   func() error { _, e := do(w, members.Assign(sc, p, r.Faces[1], 0.5)); return e }(),
			"move":     func() error { _, e := do(w, members.Move(sc, r.Faces[1], p)); return e }(),
			"move bob": func() error { _, e := do(w, members.Move(sc, bobF, p)); return e }(),
			"remove":   func() error { _, e := do(w, members.Remove(sc, p, r.Faces[0])); return e }(),
			"replace": func() error {
				_, e := do(w, faces.Replace(sc, in.Asset, store.FaceResult{Model: "m", Repository: w.repo[w.alice]}))
				return e
			}(),
		}
		for name, err := range denied {
			if err == nil {
				t.Errorf("scope %v: %s was served", sc, name)
			} else if !errors.Is(err, people.ErrNotFound) {
				t.Errorf("scope %v: %s: %v", sc, name, err)
			}
		}
		if page := view(w, clusters.List(sc, store.ListQuery{IncludeHidden: true})); sc != owner.Of(w.bob) && page.Total != 0 {
			t.Errorf("scope %v lists %d people", sc, page.Total)
		} else if sc == owner.Of(w.bob) && (page.Total != 1 || page.People[0].ID != bobP) {
			t.Errorf("bob lists %+v", page)
		}
		if rows := view(w, faces.OfAsset(sc, in.Asset)); len(rows) != 0 {
			t.Errorf("scope %v reads alice's faces", sc)
		}
		if view(w, faces.Exists(sc, r.Faces[0])) {
			t.Errorf("scope %v sees alice's face exist", sc)
		}
		if n := must(w, clusters.SweepEmpty(sc, false)); n != 0 {
			t.Errorf("scope %v swept %d", sc, n)
		}
		must(w, clusters.Refresh(sc, []people.ClusterID{p, p2}))
		if _, isUser := sc.User(); !isUser {
			// A user's reset acts on the user's own faces, which is its job.
			if n := must(w, members.ResetAutomatic(sc, id.ID{})); n != 0 {
				t.Errorf("the invalid scope reset %d", n)
			}
		}
		if len(view(w, members.Assignments(sc, id.ID{}))) > 1 {
			t.Errorf("scope %v reads alice's assignments", sc)
		}
		if sc == (owner.Scope{}) {
			if _, err := do(w, fence.Set(sc, people.Fence{Rebuild: id.Nth(1)})); err == nil {
				t.Error("the invalid scope set the fence")
			}
		}
		if after := w.snapshot(); after != before {
			t.Errorf("scope %v: a refused call changed the catalog:\n%s\n%s", sc, before, after)
		}
	}
	// The owner still sees everything; Everyone and System see every owner.
	if got := view(w, clusters.Get(as, p, id.ID{})); got.ID != p {
		t.Error("the owner lost a person")
	}
	for _, sc := range []owner.Scope{owner.Everyone(), owner.System()} {
		if page := view(w, clusters.List(sc, store.ListQuery{})); page.Total != 3 {
			t.Errorf("scope %v lists %d people", sc, page.Total)
		}
	}
	for _, sc := range []owner.Scope{as, owner.Everyone(), owner.System()} {
		if !view(w, faces.Exists(sc, r.Faces[0])) {
			t.Errorf("scope %v does not see alice's face exist", sc)
		}
	}
	if view(w, faces.Exists(as, bobF)) {
		t.Error("alice sees bob's face exist")
	}
	if _, err := look(w, clusters.Get(as, bobP, id.ID{})); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("alice read bob's person: %v", err)
	}
}
