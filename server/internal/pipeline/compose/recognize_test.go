package compose_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
)

func face(x float32, conf float64, emb ...float32) peoplestore.NewFace {
	return peoplestore.NewFace{
		Box: people.Box{X1: x, Y1: 0, X2: x + 10, Y2: 10}, Confidence: conf, Embedding: emb,
		Crop: people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"},
	}
}

// enrichFaces commits an enrichment of in whose only part is faces, at the
// generation the enrich row wants now.
func (w *world) enrichFaces(in assetstoretest.Inserted, fs ...peoplestore.NewFace) (pipeline.Outcome, error) {
	w.t.Helper()
	return writeErr(w, compose.Enrich(compose.Enrichment{Identity: w.identity(in, pipeline.Enrich),
		Faces: &peoplestore.FaceResult{Model: "m", Space: "space", Repository: w.repo, Faces: fs}}))
}

func (w *world) reenrich(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, stages.Request(pipelinestore.Request{Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Enrich},
		Version: pipeline.Version, Class: pipeline.Background}))
}

// people is each person of the catalog as "members:representative-is-a-member".
func (w *world) people() string {
	return w.text(`SELECT group_concat(member_count || ':' || (SELECT COUNT(*) FROM face_cluster_members m
		WHERE m.cluster_id = c.cluster_id) || ':' || (representative_face_id IN (SELECT face_id FROM face_cluster_members m
		WHERE m.cluster_id = c.cluster_id)), '|') FROM face_clusters c`)
}

// Three faces of one person in one photo found one person and join it, in the
// apply's transaction (recognize-create, recognize-assign, then the refresh of
// what it touched: legacy people/service.go:326-335).
func TestEnrichmentRecognizesTheNewFaces(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	out, err := w.enrichFaces(in, face(0, 0.9, 1, 0, 0, 0), face(20, 0.95, 0.9, 0.1, 0, 0), face(40, 0.8, 0.95, 0.05, 0, 0))
	if err != nil || out != pipeline.Applied {
		t.Fatalf("outcome %s, %v", out, err)
	}
	if got := w.people(); got != "3:3:1" {
		t.Errorf("people %q, want one person of three members, its count refreshed and its cover a member", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM face_cluster_members WHERE is_manual = 0`); n != 3 {
		t.Errorf("%d automatic members, want 3", n)
	}
	if s := w.state(in, pipeline.Enrich); s != pipeline.StageApplied {
		t.Errorf("enrich is %s", s)
	}

	// A face of another photo near them is a core face (the three are its
	// neighbours) and joins the person of its nearest neighbour; one far from
	// every face stays unclustered.
	other, _ := w.asset("b.jpg", asset.Photo)
	if _, err := w.enrichFaces(other, face(0, 0.9, 1, 0.02, 0, 0), face(20, 0.9, 0, 0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "4:4:1" {
		t.Errorf("people %q, want the one person with four members", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM face_items fi LEFT JOIN face_cluster_members m ON m.face_id = fi.id WHERE m.face_id IS NULL`); n != 1 {
		t.Errorf("%d unclustered faces, want the far one", n)
	}

	// A face below the recognition score is no candidate.
	low, _ := w.asset("c.jpg", asset.Photo)
	if _, err := w.enrichFaces(low, face(0, 0.5, 1, 0, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "4:4:1" {
		t.Errorf("people %q after a face below the score", got)
	}
}

// A re-detection that finds no face empties the person its old faces were in:
// the refresh deletes it (emptied) and leaves the other person alone; one that
// replaces every face of a person with a lone face empties that person too
// (DESIGN 5.3; legacy service.go:333-334, :493-497).
func TestEnrichmentRefreshesThePeopleARedetectionEmptied(t *testing.T) {
	w := newWorld(t)
	a, _ := w.asset("a.jpg", asset.Photo)
	b, _ := w.asset("b.jpg", asset.Photo)
	if _, err := w.enrichFaces(a, face(0, 0.9, 1, 0, 0, 0), face(20, 0.9, 0.95, 0.05, 0, 0), face(40, 0.9, 0.9, 0.1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.enrichFaces(b, face(0, 0.9, 0, 0, 1, 0), face(20, 0.9, 0, 0, 0.95, 0.05), face(40, 0.9, 0, 0, 0.9, 0.1)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "3:3:1|3:3:1" {
		t.Fatalf("people %q, want two of three", got)
	}
	w.reenrich(a)
	if _, err := w.enrichFaces(a); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "3:3:1" {
		t.Errorf("people %q, want the emptied person gone and the other kept", got)
	}
	// b again with one face: its person loses all three old faces and is
	// emptied, and the lone new face has no neighbour to found a person with.
	w.reenrich(b)
	if _, err := w.enrichFaces(b, face(0, 0.9, 0, 0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "" {
		t.Errorf("people %q: a lone face founds no person and the old one is emptied", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM face_items`); n != 1 {
		t.Errorf("%d faces, want 1", n)
	}
}

// A face with fewer than people.MinFaces-1 neighbours is deferred, and joins
// the person of its nearest neighbour once the core faces are decided; an
// existing face in no person that is a neighbour of a new face is planned too
// (promoted), and is decided like the new ones (legacy: recognition.go
// PlanFaceRecognition pending faces, recognizePlannedTx deferred loop).
// u, of an earlier photo, is alone and in no person. The new photo has d, near
// u only, decided first (best confidence) and so deferred; c2 and c3, near u
// and each other, are core: c2 founds a person, c3 joins it; u, linked to all
// three, is core and joins it through c2; last d joins it through u.
func TestEnrichmentJoinsDeferredFacesAndPromotesUnclusteredOnes(t *testing.T) {
	w := newWorld(t)
	a, _ := w.asset("a.jpg", asset.Photo)
	if _, err := w.enrichFaces(a, face(0, 0.8, 1, 0, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "" {
		t.Fatalf("people %q, want none: a lone face founds no person", got)
	}
	b, _ := w.asset("b.jpg", asset.Photo)
	if _, err := w.enrichFaces(b, face(0, 0.99, 0.6, 0, 0.8, 0), face(20, 0.9, 0.8, -0.6, 0, 0), face(40, 0.9, 0.8, 0, -0.6, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "4:4:1" {
		t.Errorf("people %q, want one person of the four faces", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM face_items fi LEFT JOIN face_cluster_members m ON m.face_id = fi.id WHERE m.face_id IS NULL`); n != 0 {
		t.Errorf("%d unclustered faces, want none: u promoted, d joined after the core faces", n)
	}
	// d joined through u at their similarity, 0.6.
	if n := w.count(`SELECT COUNT(*) FROM face_cluster_members m JOIN face_items fi ON fi.id = m.face_id
		WHERE fi.confidence = 0.99 AND abs(m.similarity_score - 0.6) < 1e-6 AND m.is_manual = 0`); n != 1 {
		t.Errorf("the deferred face is not an automatic member at its similarity to u (%d rows)", n)
	}
}

// A person that loses some members to a re-detection and keeps others is
// refreshed: its member count is recounted and its representative is chosen
// again among the members it kept (DESIGN 5.3; legacy service.go:333-334,
// cleanupAffectedClustersWithQueries).
func TestEnrichmentRecountsAPersonThatKeepsMembersElsewhere(t *testing.T) {
	w := newWorld(t)
	a, _ := w.asset("a.jpg", asset.Photo)
	b, _ := w.asset("b.jpg", asset.Photo)
	if _, err := w.enrichFaces(a, face(0, 0.95, 1, 0, 0, 0), face(20, 0.95, 0.95, 0.05, 0, 0), face(40, 0.95, 0.9, 0.1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.enrichFaces(b, face(0, 0.9, 1, 0.02, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "4:4:1" {
		t.Fatalf("people %q, want one person of four", got)
	}
	w.reenrich(a)
	if _, err := w.enrichFaces(a); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "1:1:1" {
		t.Errorf("people %q, want the person kept with its one member counted and as its representative", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM face_clusters c JOIN face_items fi ON fi.id = c.representative_face_id
		WHERE fi.confidence = 0.9`); n != 1 {
		t.Error("the representative is not the face of b.jpg")
	}
}

// A manual assignment carried over to a new face lands before recognition, so
// recognition sees that face as in its person, a person to join and never a
// face to decide (legacy service.go:322-324). x.jpg's three faces found a
// person; the user moves a.jpg's lone face into it; a.jpg is detected again
// with that face in the same place and two near it: the carried face stays a
// manual member, and the two join its person instead of founding one with it.
func TestEnrichmentRecognitionJoinsTheCarriedOverPerson(t *testing.T) {
	w := newWorld(t)
	x, _ := w.asset("x.jpg", asset.Photo)
	if _, err := w.enrichFaces(x, face(0, 0.9, 0, 0, 1, 0), face(20, 0.9, 0, 0, 0.95, 0.05), face(40, 0.9, 0, 0, 0.9, 0.1)); err != nil {
		t.Fatal(err)
	}
	a, _ := w.asset("a.jpg", asset.Photo)
	if _, err := w.enrichFaces(a, face(0, 0.9, 1, 0, 0, 0)); err != nil {
		t.Fatal(err)
	}
	scope := owner.Of(w.alice)
	xs := view(w, peoplestore.Faces{}.OfAsset(scope, x.Asset))
	as := view(w, peoplestore.Faces{}.OfAsset(scope, a.Asset))
	if len(xs) != 3 || xs[0].Cluster == 0 || len(as) != 1 || as[0].Cluster != 0 {
		t.Fatalf("faces of x %+v, of a %+v", xs, as)
	}
	person := xs[0].Cluster
	must(w, peoplestore.Members{}.Move(scope, as[0].ID, person))
	if got := w.people(); got != "4:4:1" {
		t.Fatalf("people %q after the move", got)
	}
	w.reenrich(a)
	if _, err := w.enrichFaces(a, face(0, 0.8, 1, 0, 0, 0), face(20, 0.95, 0.95, 0.05, 0, 0), face(40, 0.9, 0.9, 0.1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	if got := w.people(); got != "6:6:1" {
		t.Errorf("people %q, want the one person with x's three faces and a's three", got)
	}
	for _, f := range view(w, peoplestore.Faces{}.OfAsset(scope, a.Asset)) {
		if f.Cluster != person {
			t.Errorf("face %d of a.jpg is in %d, want the carried-over person %d", f.ID, f.Cluster, person)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM face_cluster_members WHERE is_manual = 1`); n != 1 {
		t.Errorf("%d manual members, want the carried face", n)
	}
}

// A refusal of the face apply rolls the whole enrichment back: no part, no
// face and no acknowledgement is written (the payload's crops, legacy
// service.go:233-237), and the refusal keeps its identity through the
// wrapping.
func TestEnrichmentFaceRefusalWritesNothing(t *testing.T) {
	w := newWorld(t)
	in, _ := w.asset("a.jpg", asset.Photo)
	before := w.digest()
	bad := face(0, 0.9, 1, 0, 0, 0)
	bad.Crop = people.Crop{}
	_, err := writeErr(w, compose.Enrich(compose.Enrichment{Identity: w.identity(in, pipeline.Enrich),
		PHash: &compose.Embedding{Type: "phash", Model: "m", Vector: make([]float32, 64), Primary: true},
		Faces: &peoplestore.FaceResult{Model: "m", Space: "space", Repository: w.repo, Faces: []peoplestore.NewFace{bad}}}))
	if !errors.Is(err, people.ErrInvalid) {
		t.Fatalf("err %v, want people.ErrInvalid through the wrapping", err)
	}
	if w.digest() != before {
		t.Error("a refused face part left writes behind")
	}
	if n := w.count(`SELECT COUNT(*) FROM face_items`); n != 0 {
		t.Errorf("%d faces", n)
	}

	if s := w.state(in, pipeline.Enrich); s == pipeline.StageApplied {
		t.Error("a refused face part acknowledged the stage")
	}
}
