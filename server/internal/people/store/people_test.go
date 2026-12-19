package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/store"
)

var sys = owner.System()

// Replace inserts a result and its faces; the counters follow by trigger; the
// largest face is the primary; a purge of the Asset cascades to the faces and
// the memberships, and the counter of the person follows.
func TestReplaceAndCascade(t *testing.T) {
	w := newWorld(t)
	in := w.ins(w.alice, "a.jpg")
	r := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0), face(sq(50, 50, 30), 0.8, 1))
	if len(r.Faces) != 2 || r.Faces[0] >= r.Faces[1] {
		t.Fatalf("faces = %v", r.Faces)
	}
	if n := w.count(`SELECT total_faces FROM face_results WHERE asset_id = ?1`, in.Asset.String()); n != 2 {
		t.Errorf("total_faces = %d", n)
	}
	rows := view(w, faces.OfAsset(owner.Of(w.alice), in.Asset))
	if len(rows) != 2 || rows[0].ID != r.Faces[1] || !rows[0].Primary || rows[1].Primary {
		t.Errorf("rows = %+v", rows)
	}
	if got, ok := people.ParseBox(rows[1].Box); !ok || got != sq(0, 0, 10) {
		t.Errorf("stored box = %s", rows[1].Box)
	}
	p := w.person(w.alice, r.Faces[0], r.Faces[1])
	if n := w.count(`SELECT member_count FROM face_clusters WHERE cluster_id = ?1`, int64(p)); n != 2 {
		t.Errorf("member_count = %d", n)
	}
	// A re-detection with one face less: the automatic membership of the old
	// faces is gone, the person is empty and Refresh deletes it.
	r2 := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0))
	if len(r2.Touched) != 1 || r2.Touched[0] != p {
		t.Errorf("touched = %v", r2.Touched)
	}
	if n := w.count(`SELECT count(*) FROM face_cluster_members`); n != 0 {
		t.Errorf("members after re-detect = %d", n)
	}
	must(w, clusters.Refresh(sys, r2.Touched))
	if n := w.count(`SELECT count(*) FROM face_clusters`); n != 0 {
		t.Errorf("an emptied person survived: %d", n)
	}
	if r2.Faces[0] <= r.Faces[1] {
		t.Errorf("a face id was reused: %v after %v", r2.Faces, r.Faces)
	}
	// A purge of the Asset takes the result and the faces with it.
	r3 := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0))
	w.person(w.alice, r3.Faces[0])
	w.purge(in)
	if n := w.count(`SELECT (SELECT count(*) FROM face_results) + (SELECT count(*) FROM face_items) + (SELECT count(*) FROM face_cluster_members)`); n != 0 {
		t.Errorf("rows left after a purge: %d", n)
	}
	if n := w.count(`SELECT member_count FROM face_clusters`); n != 0 {
		t.Errorf("member_count after a purge = %d", n)
	}
}

// INV-25: a manual assignment survives a re-detection by IoU; an overlap under
// 0.5 surfaces as an automatic member scored by it; automatic assignments are
// not carried.
func TestManualAssignmentSurvivesRedetection(t *testing.T) {
	w := newWorld(t)
	in := w.ins(w.alice, "a.jpg")
	r := w.detect(w.alice, in.Asset, face(sq(0, 0, 100), 0.9, 0), face(sq(300, 0, 100), 0.9, 1))
	pa := w.person(w.alice, r.Faces[0])
	pb := w.person(w.alice, r.Faces[1])
	// The user moves the second face into person A: a manual member.
	must(w, members.Move(owner.Of(w.alice), r.Faces[1], pa))
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(pb)); n != 0 {
		t.Fatalf("the emptied person was not deleted")
	}
	r2 := w.detect(w.alice, in.Asset,
		face(sq(5, 5, 100), 0.9, 0),   // overlaps the old automatic face: nothing is carried
		face(sq(305, 0, 100), 0.9, 1)) // overlaps the manual face by far more than 0.5
	if len(r2.Carried) != 1 || r2.Carried[0].Face != 1 || !r2.Carried[0].Manual || r2.Carried[0].Cluster != pa {
		t.Fatalf("carried = %+v", r2.Carried)
	}
	if n := w.count(`SELECT is_manual FROM face_cluster_members WHERE face_id = ?1`, int64(r2.Faces[1])); n != 1 {
		t.Errorf("the carried face is not manual")
	}
	if n := w.count(`SELECT count(*) FROM face_cluster_members WHERE face_id = ?1`, int64(r2.Faces[0])); n != 0 {
		t.Errorf("an automatic assignment was carried")
	}
	// A weak overlap alone becomes an automatic member scored by its IoU.
	r3 := w.detect(w.alice, in.Asset, face(sq(380, 0, 100), 0.9, 2))
	if len(r3.Carried) != 1 || r3.Carried[0].Manual {
		t.Fatalf("weak carry = %+v", r3.Carried)
	}
	if n := w.count(`SELECT is_manual FROM face_cluster_members WHERE face_id = ?1`, int64(r3.Faces[0])); n != 0 {
		t.Errorf("a weak carry is manual")
	}
	if n := w.count(`SELECT abs(similarity_score - ?2) < 1e-9 FROM face_cluster_members WHERE face_id = ?1`, int64(r3.Faces[0]), r3.Carried[0].IoU); n != 1 {
		t.Errorf("the weak carry is not scored by its IoU")
	}
	// Faces of no overlap carry nothing and the person is emptied.
	r4 := w.detect(w.alice, in.Asset, face(sq(900, 900, 10), 0.9, 3))
	if len(r4.Carried) != 0 || len(r4.Touched) != 1 {
		t.Errorf("no overlap: %+v", r4)
	}
}

// Apply during a rebuild: the fence refuses, a stale fence is removed by the
// apply that saw its rebuild end, and a refusal changes nothing.
func TestApplyAndTheRebuildFence(t *testing.T) {
	w := newWorld(t)
	aid := w.photo(w.alice, "a.jpg")
	f1 := people.Fence{Rebuild: id.Nth(41)}
	f2 := people.Fence{Rebuild: id.Nth(42)}
	must(w, fence.Set(sys, f1))
	refuses(w, "apply under a fence", w.apply(aid), people.ErrRebuildRunning)
	refuses(w, "apply that saw another rebuild end", w.apply(aid, f2), people.ErrRebuildRunning)
	if got := view(w, fence.Get(sys)); got == nil || *got != f1 {
		t.Fatalf("fence = %v", got)
	}
	// The apply that saw it ended removes it and proceeds, in one transaction.
	must(w, w.apply(aid, f1))
	if got := view(w, fence.Get(sys)); got != nil {
		t.Errorf("a stale fence stayed: %v", got)
	}
	if n := w.count(`SELECT count(*) FROM face_items`); n != 1 {
		t.Errorf("the apply did not land: %d", n)
	}
	// A later rebuild replaces whatever fence there is; a clear is keyed.
	must(w, fence.Set(sys, f1))
	must(w, fence.Set(sys, f2))
	if must(w, fence.Clear(sys, f1)) {
		t.Error("the late clear of the first rebuild removed the second's fence")
	}
	if got := view(w, fence.Get(sys)); got == nil || *got != f2 {
		t.Errorf("fence = %v", got)
	}
	if !must(w, fence.Clear(sys, f2)) {
		t.Error("the owner's clear did nothing")
	}
	must(w, fence.Set(sys, f1))
	if must(w, fence.ClearAll(owner.Of(w.alice))) || view(w, fence.Get(sys)) == nil {
		t.Error("a user cleared the fence")
	}
	if !must(w, fence.ClearAll(sys)) || view(w, fence.Get(sys)) != nil {
		t.Error("startup did not clear the fence")
	}
}

// Faces.Exists is the any-state re-read of the rebuild's publish (DESIGN 6.6,
// amendment 564): a face of a trashed Asset is there, a face a re-detection
// or a purge deleted is not, and an unknown id is not.
func TestFaceExistsInAnyState(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	in := w.ins(w.alice, "a.jpg")
	old := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0)).Faces[0]
	if !view(w, faces.Exists(as, old)) {
		t.Fatal("a face of an active Asset is not there")
	}
	cur := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0)).Faces[0]
	if view(w, faces.Exists(as, old)) {
		t.Error("a face a re-detection deleted is there")
	}
	w.trash(in)
	if !view(w, faces.Exists(as, cur)) {
		t.Error("a face of a trashed Asset is not there")
	}
	if view(w, faces.Exists(as, cur+1000)) {
		t.Error("an unknown face is there")
	}
	gone := w.ins(w.alice, "b.jpg")
	pf := w.detect(w.alice, gone.Asset, face(sq(0, 0, 10), 0.9, 1)).Faces[0]
	w.purge(gone)
	if view(w, faces.Exists(owner.System(), pf)) {
		t.Error("a face of a purged Asset is there")
	}
}

func TestReplaceRefusals(t *testing.T) {
	w := newWorld(t)
	aid := w.photo(w.alice, "a.jpg")
	w.detect(w.alice, aid, face(sq(0, 0, 10), 0.9, 0))
	bad := face(people.Box{X1: 5, X2: 5}, 0.9, 0)
	nocrop := face(sq(0, 0, 10), 0.9, 0)
	nocrop.Crop = people.Crop{}
	for name, res := range map[string]store.FaceResult{
		"invalid box": {Model: "m", Repository: w.repo[w.alice], Faces: []store.NewFace{bad}},
		"no crop":     {Model: "m", Repository: w.repo[w.alice], Faces: []store.NewFace{nocrop}},
		"no repo":     {Model: "m", Faces: []store.NewFace{face(sq(0, 0, 10), 0.9, 0)}},
	} {
		refuses(w, name, faces.Replace(sys, aid, res), people.ErrInvalid)
	}
	refuses(w, "unknown asset", faces.Replace(sys, id.Nth(99), store.FaceResult{Model: "m", Repository: w.repo[w.alice]}), people.ErrNotFound)
	refuses(w, "another owner's asset", faces.Replace(owner.Of(w.bob), aid, store.FaceResult{Model: "m", Repository: w.repo[w.bob]}), people.ErrNotFound)
}

// The references and triggers of followers.tsv are in the schema with the
// actions the old schema had.
func TestSchemaFollowers(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct{ table, from, to, action string }{
		{"face_cluster_members", "cluster_id", "face_clusters", "CASCADE"},
		{"face_cluster_members", "face_id", "face_items", "CASCADE"},
		{"face_clusters", "owner_id", "users", "CASCADE"},
		{"face_clusters", "representative_face_id", "face_items", "SET NULL"},
		{"face_items", "asset_id", "face_results", "CASCADE"},
		{"face_items", "repository_id", "repositories", "CASCADE"},
		{"face_results", "asset_id", "assets", "CASCADE"},
	} {
		if n := w.count(`SELECT count(*) FROM pragma_foreign_key_list(?1) WHERE "from" = ?2 AND "table" = ?3 AND on_delete = ?4`, c.table, c.from, c.to, c.action); n != 1 {
			t.Errorf("%s.%s -> %s ON DELETE %s is not declared", c.table, c.from, c.to, c.action)
		}
	}
	for _, name := range []string{"face_cluster_members_count_delete", "face_cluster_members_count_insert", "face_items_count_delete", "face_items_count_insert"} {
		if n := w.count(`SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = ?1`, name); n != 1 {
			t.Errorf("trigger %s is missing", name)
		}
	}
	// A deleted face leaves its person: the representative is set to NULL.
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 10), 0.9, 0))
	p := w.person(w.alice, r.Faces[0])
	w.exec(`DELETE FROM face_items WHERE id = ?1`, int64(r.Faces[0]))
	if n := w.count(`SELECT representative_face_id IS NULL AND member_count = 0 FROM face_clusters WHERE cluster_id = ?1`, int64(p)); n != 1 {
		t.Error("the cascade did not detach the face from its person")
	}
}

// A face result for an Asset with no active occurrence is refused before any
// write (service.go:417-420).
func TestReplaceRefusesAssetWithoutLocation(t *testing.T) {
	w := newWorld(t)
	in := w.ins(w.alice, "t.jpg")
	w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0))
	w.trash(in)
	before := w.snapshot()
	_, err := do(w, w.apply(in.Asset))
	if !errors.Is(err, people.ErrNoActiveLocation) || errors.Is(err, people.ErrInvalid) {
		t.Errorf("trashed asset: %v", err)
	}
	if w.snapshot() != before {
		t.Error("a refused result changed the catalog")
	}
}

// memberTableWith is people.MemberTable with cell in place of its own; the
// original is restored when the test ends.
func memberTableWith(t *testing.T, cell table.Cell[people.MemberState, people.MemberEvent]) {
	t.Helper()
	orig := people.MemberTable
	t.Cleanup(func() { people.MemberTable = orig })
	var cells []table.Cell[people.MemberState, people.MemberEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == cell.From && e == cell.Event {
				cells = append(cells, cell)
				continue
			}
			outs, refusal := orig.Step(s, e)
			c := table.Cell[people.MemberState, people.MemberEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				c.Refuses, c.Reason = true, r.Reason
			}
			cells = append(cells, c)
		}
	}
	people.MemberTable = table.New("face-cluster-membership", orig.States(), orig.Events(), cells...)
}

// Each inserted face is stepped (none) x detect (amendment 514): the state of
// the new row is the cell's. A cell that refuses refuses the apply with its
// own refusal, and a cell naming a state the insert cannot write (a
// membership) is ErrTarget; either way nothing is written.
func TestReplaceStepsEachNewFaceFromNone(t *testing.T) {
	w := newWorld(t)
	aid := w.photo(w.alice, "a.jpg")
	w.detect(w.alice, aid, face(sq(0, 0, 10), 0.9, 0))

	memberTableWith(t, table.Refuse[people.MemberState, people.MemberEvent](people.MemberNone, people.MemDetect, "test"))
	before := w.snapshot()
	_, err := do(w, w.apply(aid))
	var r *table.Refusal
	if !errors.As(err, &r) || r.Machine != people.MemberTable.Name() || r.State != string(people.MemberNone) || r.Event != string(people.MemDetect) {
		t.Errorf("a refusing (none) x detect: %v", err)
	}
	if w.snapshot() != before {
		t.Error("a refused detect changed the catalog")
	}

	memberTableWith(t, table.Go(people.MemberNone, people.MemDetect, people.MemberAutomatic))
	if _, err := do(w, w.apply(aid)); !errors.Is(err, people.ErrTarget) {
		t.Errorf("(none) x detect -> automatic: %v", err)
	}
	if w.snapshot() != before {
		t.Error("a detect the insert cannot apply changed the catalog")
	}
}
