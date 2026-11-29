package service

import (
	"context"
	"fmt"
	"testing"

	"server/internal/catalog"
	"server/internal/catalog/repo"
	"server/internal/foundation/testutil"
	"server/internal/storage"
	"server/internal/storage/artifact"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
)

// These tests pin the ordering that replaced clusterRebuildMu: a recognition
// plan is read before the writer transaction, and the transaction decides
// against the clusters and faces that exist when it runs. Each scenario
// commits writes between a plan and its transaction; a transaction that
// trusted its plan would lose an assignment or build a duplicate cluster.

const recognitionTestModel = "fixture-face-v1"

type recognitionFixture struct {
	t          *testing.T
	ctx        context.Context
	database   *catalog.DB
	service    *faceService
	repository uuid.UUID
	assets     map[string]uuid.UUID
}

func newRecognitionFixture(t *testing.T) *recognitionFixture {
	t.Helper()
	ctx := context.Background()
	database := openFaceClusteringDatabase(t, ctx)
	return &recognitionFixture{
		t: t, ctx: ctx, database: database,
		service:    NewFaceService(database.Queries, storage.NewRepositoryFSFactory(nil, nil), database.Writer).(*faceService),
		repository: seedFaceClusteringRepository(t, ctx, database),
		assets:     map[string]uuid.UUID{},
	}
}

// result is a one-face detection of asset name with the given embedding.
func (f *recognitionFixture) result(name string, confidence float32, embedding ...float32) (uuid.UUID, *homenative.Faces) {
	f.t.Helper()
	assetID, ok := f.assets[name]
	if !ok {
		assetID = uuid.New()
		if _, err := testutil.InsertAssetOccurrence(f.ctx, f.database.SQL, testutil.AssetOccurrenceParams{
			AssetID: assetID, RepositoryID: f.repository, OwnerID: 1, Filename: name + ".jpg", MIMEType: "image/jpeg", FileSize: 1,
		}); err != nil {
			f.t.Fatal(err)
		}
		f.assets[name] = assetID
	}
	return assetID, &homenative.Faces{Space: recognitionTestModel, Faces: []homenative.Face{{
		Box: homenative.Box{X: 0, Y: 0, Width: 100, Height: 100}, Confidence: confidence, Embedding: embedding,
	}}}
}

func (f *recognitionFixture) plan(assetID uuid.UUID, faces *homenative.Faces) *FaceRecognitionPlan {
	f.t.Helper()
	plan, err := f.service.PlanFaceRecognition(f.ctx, assetID, faces)
	if err != nil {
		f.t.Fatal(err)
	}
	return plan
}

// apply commits a face result the way the commit coordinator does, in one
// writer transaction, and returns the face it created.
func (f *recognitionFixture) apply(assetID uuid.UUID, faces *homenative.Faces, plan *FaceRecognitionPlan) int32 {
	f.t.Helper()
	crops := &FaceCrops{RepositoryID: f.repository}
	for index := range faces.Faces {
		crops.Artifacts = append(crops.Artifacts, artifact.Identity{SourceFence: assetID.String(), Stage: artifact.StageFaces, PipelineVersion: faceCropVersion, Name: fmt.Sprintf("%d.webp", index)})
	}
	tx, err := f.database.SQL.BeginTx(f.ctx, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback()
	if err := f.service.ApplyFaceResultsTx(f.ctx, tx, assetID, faces, crops, plan, 1); err != nil {
		f.t.Fatalf("apply face result: %v", err)
	}
	if err := tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	items, err := f.database.Queries.GetFaceItemsByAsset(f.ctx, assetID)
	if err != nil || len(items) != 1 {
		f.t.Fatalf("faces of the applied asset = %d (%v), want 1", len(items), err)
	}
	return items[0].ID
}

func (f *recognitionFixture) detect(name string, confidence float32, embedding ...float32) int32 {
	f.t.Helper()
	assetID, faces := f.result(name, confidence, embedding...)
	return f.apply(assetID, faces, f.plan(assetID, faces))
}

func (f *recognitionFixture) clusterOf(faceID int32) int32 {
	f.t.Helper()
	cluster, _, _ := faceMembership(f.t, f.ctx, f.database, faceID)
	return cluster
}

func (f *recognitionFixture) requireOneCluster(what string, faceIDs ...int32) int32 {
	f.t.Helper()
	cluster := f.clusterOf(faceIDs[0])
	for _, faceID := range faceIDs {
		if got := f.clusterOf(faceID); got == 0 || got != cluster {
			f.t.Fatalf("%s: face %d is in cluster %d, face %d in %d; want one cluster", what, faceID, got, faceIDs[0], cluster)
		}
	}
	return cluster
}

// Three photos of one new person are planned before any of them commits, as
// concurrent enrichment workers do. Each plan sees no neighbour; only the
// re-read of the faces inserted after the plan lets the third transaction
// see the person.
func TestConcurrentlyPlannedFacesOfOneNewPersonFormOneCluster(t *testing.T) {
	f := newRecognitionFixture(t)
	type pending struct {
		asset uuid.UUID
		faces *homenative.Faces
		plan  *FaceRecognitionPlan
	}
	var planned []pending
	for index, embedding := range [][]float32{{1, 0, 0}, {0.99, 0.1, 0}, {0.98, 0, 0.1}} {
		assetID, faces := f.result(fmt.Sprintf("a%d", index), 0.95, embedding...)
		planned = append(planned, pending{assetID, faces, f.plan(assetID, faces)})
	}
	ids := make([]int32, 0, len(planned))
	for _, p := range planned {
		ids = append(ids, f.apply(p.asset, p.faces, p.plan))
	}
	f.requireOneCluster("concurrently planned faces of one person", ids...)
}

// A person correction lands between a face's plan and its transaction: the
// face's neighbours move into another person, whose former cluster is
// deleted. The face joins the cluster its neighbours are in now.
func TestFaceApplyJoinsTheClusterItsNeighboursAreInWhenItCommits(t *testing.T) {
	f := newRecognitionFixture(t)
	a := []int32{f.detect("a0", 0.95, 1, 0, 0), f.detect("a1", 0.95, 0.99, 0.1, 0), f.detect("a2", 0.95, 0.98, 0, 0.1)}
	source := f.requireOneCluster("person A", a...)
	owner := int32(1)
	target, err := f.database.Queries.CreateFaceCluster(f.ctx, repo.CreateFaceClusterParams{OwnerID: &owner, ConfidenceScore: 1, IsConfirmed: true})
	if err != nil {
		t.Fatal(err)
	}

	assetID, faces := f.result("a3", 0.95, 0.97, 0.1, 0.1)
	plan := f.plan(assetID, faces)
	if err := f.service.MergePeople(f.ctx, target.ClusterID, []int32{source}, nil); err != nil {
		t.Fatal(err)
	}
	joined := f.apply(assetID, faces, plan)
	if got := f.requireOneCluster("merged person and the new face", append(a, joined)...); got != target.ClusterID {
		t.Fatalf("new face joined cluster %d, want the merge target %d", got, target.ClusterID)
	}
}

// A rebuild and face applies interleave at every point the old lock
// excluded: an apply between the reset and the rebuild's recognition, and a
// correction and a re-detection between a rebuild step's plan and its
// transaction. Nothing is lost, nothing is duplicated, and every correction
// stands.
func TestClusterRebuildAndFaceApplyInterleaveWithoutLostOrDuplicateAssignments(t *testing.T) {
	f := newRecognitionFixture(t)
	a := []int32{f.detect("a0", 0.95, 1, 0, 0), f.detect("a1", 0.95, 0.99, 0.1, 0), f.detect("a2", 0.95, 0.98, 0, 0.1)}
	b1 := f.detect("b1", 0.99, 0, 1, 0)
	b2 := f.detect("b2", 0.95, 0.1, 0.99, 0)
	b3 := f.detect("b3", 0.95, 0, 0.98, 0.1)
	f.requireOneCluster("person A", a...)
	f.requireOneCluster("person B", b1, b2, b3)
	// Person C is a user's correction: one face, assigned by hand.
	owner := int32(1)
	people, err := f.database.Queries.CreateFaceCluster(f.ctx, repo.CreateFaceClusterParams{OwnerID: &owner, ConfidenceScore: 1, IsConfirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	c1 := f.detect("c1", 0.95, 0, 0, 1)
	if err := f.service.MoveFace(f.ctx, c1, people.ClusterID, nil); err != nil {
		t.Fatal(err)
	}

	var a3, b3Redetected int32
	f.service.afterRebuildReset = func() {
		// Every derived membership is gone; a new photo of person A arrives.
		a3 = f.detect("a3", 0.95, 0.97, 0.1, 0.1)
	}
	// The rebuild steps through b1, b2, and b3, most confident first.
	steps := 0
	f.service.beforeRebuildPublish = func() {
		switch steps++; steps {
		case 1:
			// b1 was planned while b2 and b3 were unclustered; now the
			// user moves b2 into person C.
			if err := f.service.MoveFace(f.ctx, b2, people.ClusterID, nil); err != nil {
				t.Error(err)
			}
		case 3:
			// b3 was planned, then its photo is re-detected: the planned
			// face is gone and a new one takes its place.
			b3Redetected = f.detect("b3", 0.95, 0, 0.98, 0.1)
		}
	}
	if _, err := f.service.RebuildFaceClusters(f.ctx, uuid.NullUUID{}, nil); err != nil {
		t.Fatalf("rebuild interleaved with face applies: %v", err)
	}

	f.requireOneCluster("person A, with the photo applied during the rebuild", append(a, a3)...)
	if got := f.requireOneCluster("person B, after the correction moved b2", b1, b2, b3Redetected, c1); got != people.ClusterID {
		t.Fatalf("person B is cluster %d, want the corrected person %d", got, people.ClusterID)
	}
	for _, faceID := range []int32{b2, c1} {
		if _, manual, _ := faceMembership(t, f.ctx, f.database, faceID); !manual {
			t.Fatalf("face %d lost its manual assignment in the rebuild", faceID)
		}
	}
	var clusters, unclustered int
	if err := f.database.SQL.QueryRowContext(f.ctx, `SELECT count(*) FROM face_clusters`).Scan(&clusters); err != nil {
		t.Fatal(err)
	}
	if err := f.database.SQL.QueryRowContext(f.ctx, `SELECT count(*) FROM face_items WHERE id NOT IN (SELECT face_id FROM face_cluster_members)`).Scan(&unclustered); err != nil {
		t.Fatal(err)
	}
	if clusters != 2 || unclustered != 0 {
		t.Fatalf("after the rebuild: %d clusters and %d unclustered faces, want 2 and 0", clusters, unclustered)
	}
}
