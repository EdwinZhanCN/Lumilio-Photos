package store_test

import (
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/store"
)

func TestAssign(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 10), 0.9, 0), face(sq(50, 0, 10), 0.9, 1))
	p := w.person(w.alice, r.Faces[0])
	rq := w.detect(w.alice, w.photo(w.alice, "q.jpg"), face(sq(0, 0, 10), 0.9, 2), face(sq(50, 0, 10), 0.9, 3))
	q, qf := w.person(w.alice, rq.Faces...), rq.Faces[0]
	// unclustered -> automatic, scored by the similarity.
	must(w, members.Assign(sys, p, r.Faces[1], 0.8))
	if n := w.count(`SELECT is_manual = 0 AND similarity_score = 0.8 AND confidence = 0.8 FROM face_cluster_members WHERE face_id = ?1`, int64(r.Faces[1])); n != 1 {
		t.Errorf("assigned member is wrong")
	}
	// manual stays manual, scores keep the larger, the cluster is overwritten.
	must(w, members.Move(as, qf, p))
	must(w, members.Assign(sys, q, qf, 0.2))
	if n := w.count(`SELECT is_manual = 1 AND cluster_id = ?2 AND similarity_score = 1 FROM face_cluster_members WHERE face_id = ?1`, int64(qf), int64(q)); n != 1 {
		t.Errorf("a manual member lost its flag or its score")
	}
	refuses(w, "unknown face", members.Assign(sys, p, 9999, 0.5), people.ErrNotFound)
	refuses(w, "unknown person", members.Assign(sys, 9999, r.Faces[1], 0.5), people.ErrNotFound)
	bobP, _ := w.onePerson(w.bob, "bob.jpg")
	refuses(w, "face of another owner", members.Assign(sys, bobP, r.Faces[1], 0.5), people.ErrCrossOwner)
}

func TestMove(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	src, f := w.onePerson(w.alice, "a.jpg")
	dst, _ := w.onePerson(w.alice, "b.jpg")
	bobP, bobF := w.onePerson(w.bob, "bob.jpg")

	// automatic -> manual in the target, the emptied source deleted.
	m := must(w, members.Move(as, f, dst))
	if !m.Wrote || m.Source != src || m.Target != dst {
		t.Errorf("moved = %+v", m)
	}
	if n := w.count(`SELECT is_manual = 1 AND cluster_id = ?2 AND similarity_score = 1 AND confidence = 1 FROM face_cluster_members WHERE face_id = ?1`, int64(f), int64(dst)); n != 1 {
		t.Errorf("moved member is wrong")
	}
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(src)); n != 0 {
		t.Errorf("the emptied source survived")
	}
	// Already in the target: no write, the flag is kept (here: manual).
	before := w.snapshot()
	if m = must(w, members.Move(as, f, dst)); m.Wrote || w.snapshot() != before {
		t.Errorf("a move within the target wrote: %+v", m)
	}
	// An automatic member already in the target keeps its flag too.
	r := w.detect(w.alice, w.photo(w.alice, "c.jpg"), face(sq(0, 0, 10), 0.9, 2))
	must(w, members.Assign(sys, dst, r.Faces[0], 0.7))
	if m = must(w, members.Move(as, r.Faces[0], dst)); m.Wrote {
		t.Errorf("wrote for an automatic member of the target")
	}
	if n := w.count(`SELECT is_manual FROM face_cluster_members WHERE face_id = ?1`, int64(r.Faces[0])); n != 0 {
		t.Errorf("a no-op move changed the flag")
	}
	// An unclustered face moves in as a manual member and has no source.
	u := w.detect(w.alice, w.photo(w.alice, "d.jpg"), face(sq(0, 0, 10), 0.9, 3)).Faces[0]
	if m = must(w, members.Move(as, u, dst)); !m.Wrote || m.Source != 0 {
		t.Errorf("unclustered move = %+v", m)
	}

	refuses(w, "unknown target", members.Move(as, u, 9999), people.ErrNotFound)
	refuses(w, "unknown face", members.Move(as, 9999, dst), people.ErrNotFound)
	refuses(w, "another owner's target", members.Move(as, u, bobP), people.ErrNotFound)
	// A face the scope does not see is its own cell's 404 (amendment 560).
	refusesByCell(w, "another owner's face", members.Move(as, bobF, dst), people.ErrNotFound,
		memberCell(people.MemberAutomatic, people.MemMove))
	// Even an administrator may not move one owner's face into another's
	// person: the face's own cell's ErrCrossOwner (amendment 560).
	refusesByCell(w, "cross owner, automatic", members.Move(owner.Everyone(), bobF, dst), people.ErrCrossOwner,
		memberCell(people.MemberAutomatic, people.MemMove))
	bobU := w.detect(w.bob, w.photo(w.bob, "bu.jpg"), face(sq(0, 0, 10), 0.9, 0)).Faces[0]
	refusesByCell(w, "cross owner, unclustered", members.Move(owner.Everyone(), bobU, dst), people.ErrCrossOwner,
		memberCell(people.MemberUnclustered, people.MemMove))
	_, bobM := w.onePerson(w.bob, "bm.jpg")
	must(w, members.Move(owner.Of(w.bob), bobM, bobP))
	refusesByCell(w, "cross owner, manual", members.Move(owner.Everyone(), bobM, dst), people.ErrCrossOwner,
		memberCell(people.MemberManual, people.MemMove))
}

// A face the correction lookup does not find (on an Asset that is not active,
// or with no Repository) is its own cell's 404 in each live state; the lookup
// comes before the owner check, and both before the early return of a face
// already in the target (amendment 560, service.go:822-843).
func TestMoveRefusalsByCell(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	dst, _ := w.onePerson(w.alice, "dst.jpg")

	in := w.ins(w.alice, "t.jpg")
	r := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0), face(sq(50, 0, 10), 0.9, 1), face(sq(100, 0, 10), 0.9, 2))
	unc, auto, man := r.Faces[0], r.Faces[1], r.Faces[2]
	other, _ := w.onePerson(w.alice, "o.jpg")
	must(w, members.Assign(sys, other, auto, 0.7))
	must(w, members.Move(as, man, other))
	w.trash(in)
	for _, c := range []struct {
		face  people.FaceID
		state people.MemberState
	}{{unc, people.MemberUnclustered}, {auto, people.MemberAutomatic}, {man, people.MemberManual}} {
		refusesByCell(w, fmt.Sprintf("%v face of a trashed asset", c.state), members.Move(as, c.face, dst), people.ErrNotFound,
			memberCell(c.state, people.MemMove))
		// Already in the target: the lookup's 404 still comes first.
		refusesByCell(w, fmt.Sprintf("%v face of a trashed asset into its own person", c.state), members.Move(as, c.face, other), people.ErrNotFound,
			memberCell(c.state, people.MemMove))
	}

	// No Repository: the lookup finds no face either.
	nr := w.detect(w.alice, w.photo(w.alice, "nr.jpg"), face(sq(0, 0, 10), 0.9, 0)).Faces[0]
	w.exec(`UPDATE face_items SET repository_id = NULL WHERE id = ?1`, int64(nr))
	refusesByCell(w, "face with no repository", members.Move(as, nr, dst), people.ErrNotFound,
		memberCell(people.MemberUnclustered, people.MemMove))

	// The 404 before ErrCrossOwner: bob's face on a trashed Asset, moved by an
	// administrator into alice's person.
	bin := w.ins(w.bob, "bt.jpg")
	bf := w.detect(w.bob, bin.Asset, face(sq(0, 0, 10), 0.9, 0)).Faces[0]
	w.trash(bin)
	refusesByCell(w, "another owner's face of a trashed asset", members.Move(owner.Everyone(), bf, dst), people.ErrNotFound,
		memberCell(people.MemberUnclustered, people.MemMove))

	// ErrCrossOwner before the early return: bob's face already a member of
	// alice's person.
	bm := w.detect(w.bob, w.photo(w.bob, "bm.jpg"), face(sq(0, 0, 10), 0.9, 0)).Faces[0]
	w.exec(`INSERT INTO face_cluster_members (cluster_id, face_id, similarity_score, confidence, is_manual, created_at) VALUES (?1, ?2, 1, 1, 1, 0)`,
		int64(dst), int64(bm))
	refusesByCell(w, "another owner's face already in the target", members.Move(owner.Everyone(), bm, dst), people.ErrCrossOwner,
		memberCell(people.MemberManual, people.MemMove))
}

func TestRemove(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 10), 0.9, 0), face(sq(50, 0, 10), 0.9, 1))
	p := w.person(w.alice, r.Faces...)
	other, of := w.onePerson(w.alice, "o.jpg")

	// automatic -> unclustered; the person stays with its other member.
	must(w, members.Remove(as, p, r.Faces[0]))
	if n := w.count(`SELECT count(*) FROM face_cluster_members WHERE face_id = ?1`, int64(r.Faces[0])); n != 0 {
		t.Errorf("membership stayed")
	}
	if n := w.count(`SELECT count(*) FROM face_items WHERE id = ?1`, int64(r.Faces[0])); n != 1 {
		t.Errorf("the face was deleted")
	}
	if got := view(w, clusters.Get(as, p, id.ID{})); got.MemberCount != 1 {
		t.Errorf("members = %d", got.MemberCount)
	}
	// manual -> unclustered: the manual flag is lost with the membership; the
	// emptied person goes.
	must(w, members.Move(as, r.Faces[1], other))
	must(w, members.Remove(as, other, r.Faces[1]))
	must(w, members.Remove(as, other, of))
	if n := w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(other)); n != 0 {
		t.Errorf("an emptied person survived")
	}
	// An unclustered face and a face of another person are not members.
	q, _ := w.onePerson(w.alice, "q.jpg")
	refuses(w, "not a member", members.Remove(as, q, r.Faces[0]), people.ErrNotFound)
	refuses(w, "absent person", members.Remove(as, 9999, r.Faces[0]), people.ErrNotFound)
	refuses(w, "unknown face", members.Remove(as, q, 9999), people.ErrNotFound)

	// A face of person B removed through person A steps its own cell
	// (automatic or manual x remove), whose refusal is the 404; B keeps it
	// (amendment 497, service.go:870-877).
	b, bf := w.onePerson(w.alice, "b.jpg")
	refusesByCell(w, "automatic member of another person", members.Remove(as, q, bf), people.ErrNotFound,
		memberCell(people.MemberAutomatic, people.MemRemove))
	must(w, members.Move(as, r.Faces[0], b))
	refusesByCell(w, "manual member of another person", members.Remove(as, q, r.Faces[0]), people.ErrNotFound,
		memberCell(people.MemberManual, people.MemRemove))
	if n := w.count(`SELECT count(*) FROM face_cluster_members WHERE cluster_id = ?1`, int64(b)); n != 2 {
		t.Errorf("person B has %d members, want 2", n)
	}
}

func TestResetAutomaticKeepsManual(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 10), 0.9, 0), face(sq(50, 0, 10), 0.9, 1))
	auto := w.person(w.alice, r.Faces[0])
	keep := w.person(w.alice, r.Faces[1])
	r2 := w.detect(w.alice, w.photo(w.alice, "b.jpg"), face(sq(0, 0, 10), 0.9, 2))
	must(w, members.Move(as, r2.Faces[0], keep))
	bobP, _ := w.onePerson(w.bob, "bob.jpg")

	if n := must(w, members.ResetAutomatic(owner.Of(w.alice), id.Nth(77))); n != 0 {
		t.Errorf("a Repository with no files reset %d", n)
	}
	if n := must(w, members.ResetAutomatic(owner.Of(w.alice), w.repo[w.alice])); n != 2 {
		t.Errorf("reset %d automatic memberships", n)
	}
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(auto)) != 0 {
		t.Error("the emptied person survived the reset")
	}
	if w.count(`SELECT count(*) FROM face_cluster_members WHERE cluster_id = ?1 AND is_manual = 1`, int64(keep)) != 1 {
		t.Error("the manual member did not survive")
	}
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(bobP)) != 1 {
		t.Error("alice's reset touched bob's person")
	}
	// A confirmed empty person is deleted by the reset too.
	conf := must(w, clusters.Create(sys, w.alice, r.Faces[0], 0.5))
	w.exec(`UPDATE face_clusters SET is_confirmed = 1 WHERE cluster_id = ?1`, int64(conf))
	must(w, members.ResetAutomatic(owner.Everyone(), id.ID{}))
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(conf)) != 0 {
		t.Error("a confirmed empty person survived the reset")
	}
}

func TestReads(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	in := w.ins(w.alice, "a.jpg")
	r := w.detect(w.alice, in.Asset, face(sq(0, 0, 10), 0.9, 0), face(sq(50, 0, 10), 0.95, 0), face(sq(80, 0, 10), 0.4, 0))
	p := w.person(w.alice, r.Faces[0])
	w.detect(w.bob, w.photo(w.bob, "bob.jpg"), face(sq(0, 0, 10), 0.9, 0))

	if hw := view(w, faces.HighWater(sys)); hw != people.FaceID(4) {
		t.Errorf("high water = %d", hw)
	}
	as2 := view(w, members.Assignments(as, id.ID{}))
	if len(as2) != 1 || as2[0] != (store.Assignment{Face: r.Faces[0], Cluster: p}) {
		t.Errorf("assignments = %+v", as2)
	}
	if len(view(w, members.Assignments(as, id.Nth(5)))) != 0 {
		t.Error("assignments of an empty Repository")
	}
	of := view(w, members.ClustersOf(as, r.Faces))
	if len(of) != 1 || of[r.Faces[0]] != p {
		t.Errorf("clusters of = %v", of)
	}
	if len(view(w, members.ClustersOf(owner.Of(w.bob), r.Faces))) != 0 {
		t.Error("bob read alice's memberships")
	}
	// Vectors: owner, space and thresholds select; ids come ascending.
	f := store.VectorFilter{Owner: w.alice, Space: "space", MinConf: float64(people.MinScore)}
	vs := view(w, faces.Vectors(sys, f))
	if len(vs) != 2 || vs[0].ID != r.Faces[0] || vs[1].ID != r.Faces[1] || vs[0].Cluster != p || vs[1].Cluster != 0 || len(vs[0].Embedding) != 4 {
		t.Errorf("vectors = %+v", vs)
	}
	f.Clustered = true
	if vs = view(w, faces.Vectors(sys, f)); len(vs) != 1 {
		t.Errorf("clustered vectors = %+v", vs)
	}
	f = store.VectorFilter{Owner: w.alice, Space: "space", MinConf: 0.7, After: r.Faces[0], Exclude: 0, Limit: 1}
	if vs = view(w, faces.Vectors(sys, f)); len(vs) != 1 || vs[0].ID != r.Faces[1] {
		t.Errorf("after = %+v", vs)
	}
	f = store.VectorFilter{Owner: w.alice, Space: "space", MinConf: 0.7, ExcludeAsset: in.Asset}
	if vs = view(w, faces.Vectors(sys, f)); len(vs) != 0 {
		t.Errorf("exclude asset = %+v", vs)
	}
	if vs = view(w, faces.Vectors(sys, store.VectorFilter{Owner: w.alice, Space: "other"})); len(vs) != 0 {
		t.Errorf("another space = %+v", vs)
	}
	if vs = view(w, faces.Vectors(owner.Of(w.bob), store.VectorFilter{Owner: w.alice, Space: "space"})); len(vs) != 0 {
		t.Errorf("bob read alice's vectors")
	}
	un := view(w, faces.Unclustered(sys, w.alice, "space", store.ScopeFilter{MinConf: 0.7}))
	if len(un) != 1 || un[0].ID != r.Faces[1] {
		t.Errorf("unclustered = %+v", un)
	}
	cands := view(w, faces.Candidates(sys, store.ScopeFilter{MinConf: 0.7}))
	if len(cands) != 3 || cands[0].Owner != w.alice || cands[2].Owner != w.bob || cands[0].Space != "space" {
		t.Errorf("candidates = %+v", cands)
	}
	if cands = view(w, faces.Candidates(as, store.ScopeFilter{MinConf: 0.7, Repository: w.repo[w.alice]})); len(cands) != 2 {
		t.Errorf("alice's candidates = %+v", cands)
	}
	if _, err := look(w, faces.OfAsset(sys, in.Asset)); err != nil {
		t.Error(err)
	}
	if rows := view(w, faces.OfAsset(owner.Of(w.bob), in.Asset)); len(rows) != 0 {
		t.Error("bob read alice's faces")
	}
	refuses(w, "bob replaced alice's faces", faces.Replace(owner.Of(w.bob), in.Asset, store.FaceResult{Model: "m", Space: "space", Repository: w.repo[w.alice],
		Faces: []store.NewFace{face(sq(0, 0, 10), 0.9, 0)}}), people.ErrNotFound)
}

// The reset's empty-person sweep is narrowed to the scope's owners (TODO(port)
// at ResetAutomatic): another owner's empty person is left.
func TestResetAutomaticNarrowsToOwner(t *testing.T) {
	w := newWorld(t)
	r := w.detect(w.alice, w.photo(w.alice, "a.jpg"), face(sq(0, 0, 10), 0.9, 0))
	emptyAlice := must(w, clusters.Create(sys, w.alice, r.Faces[0], 0.5))
	emptyBob := must(w, clusters.Create(sys, w.bob, r.Faces[0], 0.5))
	must(w, members.ResetAutomatic(owner.Of(w.alice), id.ID{}))
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(emptyAlice)) != 0 {
		t.Error("alice's empty person survived her reset")
	}
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(emptyBob)) != 1 {
		t.Error("alice's reset deleted bob's empty person")
	}
	must(w, members.ResetAutomatic(owner.Of(w.bob), id.ID{}))
	if w.count(`SELECT count(*) FROM face_clusters WHERE cluster_id = ?1`, int64(emptyBob)) != 0 {
		t.Error("bob's empty person survived his reset")
	}
}
