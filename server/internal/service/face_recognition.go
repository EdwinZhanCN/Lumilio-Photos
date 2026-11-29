package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
)

// Face recognition is incremental DBSCAN. Its owner-wide vector reads run on
// the query-only pool before the writer transaction, as a
// [FaceRecognitionPlan]. The transaction decides from that plan and from
// bounded, keyed re-reads of what changed since: the current cluster of every
// planned face, and the faces inserted after the plan's high-water id. SQLite's
// single writer orders the decisions, so no lock is taken and a stale plan
// never names a cluster that no longer holds its face.

const (
	// faceNeighborLimit bounds the neighbours a plan keeps per face; the core
	// decision needs faceRecognitionMinFaces-1 of them.
	faceNeighborLimit = 16
	// faceRecentLimit bounds the faces inserted after a plan that its
	// transaction re-reads.
	faceRecentLimit = 128
)

// FaceRecognitionPlan is the neighbourhood of the faces one recognition
// decides, read on the query-only pool before its writer transaction.
type FaceRecognitionPlan struct {
	scope faceClusterScope
	// replaced is the asset whose faces the transaction replaces; its old
	// faces are no one's neighbours.
	replaced  uuid.UUID
	highWater int64
	faces     []plannedFace
}

// plannedFace is one face the transaction decides: a face of the applied
// result (index >= 0) or an existing unclustered face (id > 0).
type plannedFace struct {
	id         int32
	index      int
	embedding  []float32
	confidence float64
	size       int64
	neighbors  map[int32]float32
}

type recognitionMode int

const (
	// recognizeAll decides core faces, then joins the rest (face apply).
	recognizeAll recognitionMode = iota
	// recognizeCore decides only core faces and defers the rest (rebuild).
	recognizeCore
	// recognizeJoin only joins a face to its nearest cluster (rebuild).
	recognizeJoin
)

type recognitionOutcome struct {
	created, joined []int32
	deferred        bool
}

// PlanFaceRecognition reads, before the writer transaction, the
// neighbourhood of an asset's detected faces and of the unclustered faces
// near them.
func (s *faceService) PlanFaceRecognition(ctx context.Context, assetID uuid.UUID, faces *homenative.Faces) (*FaceRecognitionPlan, error) {
	if faces == nil {
		return nil, errors.New("face result payload is required")
	}
	asset, err := s.queries.GetAssetByID(ctx, assetID)
	if errors.Is(err, sql.ErrNoRows) {
		// A deleted asset's result is stale; its transaction never decides.
		return s.newRecognitionPlan(ctx, faceClusterScope{}, assetID)
	} else if err != nil {
		return nil, fmt.Errorf("load asset for face recognition plan: %w", err)
	}
	plan, err := s.newRecognitionPlan(ctx, faceClusterScope{OwnerID: cloneInt32Ptr(asset.OwnerID), EmbeddingModel: normalizedName(&faces.Space)}, assetID)
	if err != nil {
		return nil, err
	}
	pending := map[int32]repo.ListFaceNeighborsRow{}
	for index, face := range faces.Faces {
		box, err := faceBoundingBox(face.Box)
		if err != nil || len(face.Embedding) == 0 || face.Confidence < faceRecognitionMinScore {
			continue
		}
		planned := plannedFace{index: index, embedding: face.Embedding, confidence: float64(face.Confidence), size: int64(int32(box.GetArea()))}
		rows, err := s.planNeighbors(ctx, plan, &planned)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.ClusterID == 0 {
				pending[row.ID] = row
			}
		}
	}
	ids := make([]int32, 0, len(pending))
	for id := range pending {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		row := pending[id]
		planned := plannedFace{id: id, index: -1, embedding: row.Embedding.Slice(), confidence: row.Confidence, size: derefInt64(row.FaceSize)}
		if _, err := s.planNeighbors(ctx, plan, &planned); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// planExistingFace plans one unclustered face for a rebuild step.
func (s *faceService) planExistingFace(ctx context.Context, scope faceClusterScope, item repo.FaceItem) (*FaceRecognitionPlan, error) {
	plan, err := s.newRecognitionPlan(ctx, scope, uuid.Nil)
	if err != nil {
		return nil, err
	}
	planned := plannedFace{id: item.ID, index: -1, embedding: item.Embedding.Slice(), confidence: item.Confidence, size: derefInt64(item.FaceSize)}
	if _, err := s.planNeighbors(ctx, plan, &planned); err != nil {
		return nil, err
	}
	return plan, nil
}

// newRecognitionPlan reads the high-water id first, so every face the plan's
// neighbour reads miss has a larger id.
func (s *faceService) newRecognitionPlan(ctx context.Context, scope faceClusterScope, replaced uuid.UUID) (*FaceRecognitionPlan, error) {
	highWater, err := s.queries.GetFaceItemHighWater(ctx)
	if err != nil {
		return nil, fmt.Errorf("read face high-water id: %w", err)
	}
	return &FaceRecognitionPlan{scope: scope, replaced: replaced, highWater: highWater}, nil
}

// planNeighbors reads a face's nearest neighbours and, when none of them is
// clustered, its nearest clustered neighbour, then adds the face to the plan.
func (s *faceService) planNeighbors(ctx context.Context, plan *FaceRecognitionPlan, face *plannedFace) ([]repo.ListFaceNeighborsRow, error) {
	query := dbtypes.NewVector(face.embedding)
	minFaceSize := int64(0)
	rows, err := s.queries.ListFaceNeighbors(ctx, repo.ListFaceNeighborsParams{
		EmbeddingQuery: query, ID: face.id, AssetID: plan.replaced,
		OwnerID: plan.scope.OwnerID, EmbeddingModel: plan.scope.EmbeddingModel,
		MinConfidence: float64(faceRecognitionMinScore), MinFaceSize: &minFaceSize,
		MinSimilarity: 1 - faceRecognitionMaxDistance, Limit: faceNeighborLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("list face neighbours: %w", err)
	}
	face.neighbors = make(map[int32]float32, len(rows)+1)
	clustered := false
	for _, row := range rows {
		face.neighbors[row.ID] = clampSimilarity32(float32(row.Similarity))
		clustered = clustered || row.ClusterID != 0
	}
	if !clustered {
		nearest, err := s.queries.GetNearestAssignedFaceCluster(ctx, repo.GetNearestAssignedFaceClusterParams{
			EmbeddingQuery: query, ID: face.id, AssetID: plan.replaced,
			OwnerID: plan.scope.OwnerID, EmbeddingModel: plan.scope.EmbeddingModel,
			MinConfidence: float64(faceRecognitionMinScore), MinFaceSize: &minFaceSize,
			MinSimilarity: 1 - faceRecognitionMaxDistance,
		})
		if err == nil {
			face.neighbors[nearest.FaceID] = clampSimilarity32(float32(nearest.Similarity))
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("find nearest clustered face: %w", err)
		}
	}
	plan.faces = append(plan.faces, *face)
	return rows, nil
}

// recognizePlannedTx decides a plan inside the writer transaction. created
// holds the faces the transaction inserted, by their index in the result. The
// reads here are keyed or bounded: the planned faces, their neighbours'
// clusters, and at most faceRecentLimit faces inserted after the plan.
func (s *faceService) recognizePlannedTx(ctx context.Context, q *repo.Queries, plan *FaceRecognitionPlan, created []repo.FaceItem, mode recognitionMode) (recognitionOutcome, error) {
	var outcome recognitionOutcome
	nodes := map[int32]*plannedFace{}
	candidates := make([]*plannedFace, 0, len(plan.faces))
	for i := range plan.faces {
		face := plan.faces[i]
		if face.index >= 0 {
			if face.index >= len(created) {
				continue
			}
			face.id = created[face.index].ID
		} else if _, err := q.GetFaceItemByID(ctx, face.id); errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return outcome, fmt.Errorf("load planned face %d: %w", face.id, err)
		}
		// A retried transaction reuses the plan, so its edges stay its own.
		neighbors := make(map[int32]float32, len(face.neighbors))
		for id, similarity := range face.neighbors {
			neighbors[id] = similarity
		}
		face.neighbors = neighbors
		nodes[face.id] = &face
		candidates = append(candidates, &face)
	}
	minFaceSize := int64(0)
	recent, err := q.ListFaceItemsAfter(ctx, repo.ListFaceItemsAfterParams{
		AfterID: int32(plan.highWater), OwnerID: plan.scope.OwnerID, EmbeddingModel: plan.scope.EmbeddingModel,
		MinConfidence: float64(faceRecognitionMinScore), MinFaceSize: &minFaceSize, Limit: faceRecentLimit,
	})
	if err != nil {
		return outcome, fmt.Errorf("list faces inserted after the recognition plan: %w", err)
	}
	for _, row := range recent {
		if _, ok := nodes[row.ID]; ok {
			continue
		}
		// The plan never saw this face, so its neighbour count is a lower
		// bound: only the faces this transaction knows.
		face := &plannedFace{id: row.ID, index: -1, embedding: row.Embedding.Slice(), confidence: row.Confidence, size: derefInt64(row.FaceSize), neighbors: map[int32]float32{}}
		nodes[row.ID] = face
		if row.ClusterID == 0 && mode == recognizeAll {
			candidates = append(candidates, face)
		}
	}
	linkRecognitionNodes(nodes)

	ids := make([]int32, 0, len(nodes)*2)
	for id, face := range nodes {
		ids = append(ids, id)
		for neighbor := range face.neighbors {
			ids = append(ids, neighbor)
		}
	}
	memberships, err := q.GetFaceClusterMembershipsByFaceIDs(ctx, ids)
	if err != nil {
		return outcome, fmt.Errorf("load face cluster memberships: %w", err)
	}
	clusterOf := make(map[int32]int32, len(memberships))
	for _, membership := range memberships {
		clusterOf[membership.FaceID] = membership.ClusterID
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.confidence != right.confidence {
			return left.confidence > right.confidence
		}
		if left.size != right.size {
			return left.size > right.size
		}
		return left.id < right.id
	})
	nearest := func(face *plannedFace) (int32, float32) {
		var cluster, bestFace int32
		best := float32(-1)
		for neighbor, similarity := range face.neighbors {
			if id := clusterOf[neighbor]; id != 0 && (similarity > best || similarity == best && neighbor < bestFace) {
				cluster, bestFace, best = id, neighbor, similarity
			}
		}
		return cluster, best
	}
	assign := func(face *plannedFace, clusterID int32, similarity float32) error {
		if _, err := q.AssignFaceClusterMemberExclusive(ctx, repo.AssignFaceClusterMemberExclusiveParams{
			ClusterID: clusterID, FaceID: face.id, SimilarityScore: float64(similarity), Confidence: float64(similarity), IsManual: false,
		}); err != nil {
			return fmt.Errorf("assign face cluster member: %w", err)
		}
		clusterOf[face.id] = clusterID
		return nil
	}
	deferred := make([]*plannedFace, 0, len(candidates))
	for _, face := range candidates {
		if clusterOf[face.id] != 0 {
			continue
		}
		if mode == recognizeJoin || len(face.neighbors)+1 < faceRecognitionMinFaces {
			deferred = append(deferred, face)
			continue
		}
		if clusterID, similarity := nearest(face); clusterID != 0 {
			if err := assign(face, clusterID, similarity); err != nil {
				return outcome, err
			}
			outcome.joined = append(outcome.joined, clusterID)
			continue
		}
		cluster, err := q.CreateFaceCluster(ctx, repo.CreateFaceClusterParams{
			OwnerID: cloneInt32Ptr(plan.scope.OwnerID), RepresentativeFaceID: int64Ptr(int64(face.id)), ConfidenceScore: face.confidence,
		})
		if err != nil {
			return outcome, fmt.Errorf("create face cluster: %w", err)
		}
		if err := assign(face, cluster.ClusterID, 1); err != nil {
			return outcome, err
		}
		outcome.created = append(outcome.created, cluster.ClusterID)
	}
	if mode == recognizeCore {
		outcome.deferred = len(deferred) > 0
		return outcome, nil
	}
	for _, face := range deferred {
		if clusterID, similarity := nearest(face); clusterOf[face.id] == 0 && clusterID != 0 {
			if err := assign(face, clusterID, similarity); err != nil {
				return outcome, err
			}
			outcome.joined = append(outcome.joined, clusterID)
		}
	}
	return outcome, nil
}

// linkRecognitionNodes adds the neighbour edges a plan could not read: those
// to a face of the applied result or to a face inserted after the plan. Every
// node is a planned or a recent face, so the work is bounded.
func linkRecognitionNodes(nodes map[int32]*plannedFace) {
	list := make([]*plannedFace, 0, len(nodes))
	for _, face := range nodes {
		list = append(list, face)
	}
	minSimilarity := 1 - faceRecognitionMaxDistance
	for i, left := range list {
		for _, right := range list[i+1:] {
			// A planned edge may be known on one side only; the relation
			// is symmetric.
			similarity, known := left.neighbors[right.id]
			if !known {
				similarity, known = right.neighbors[left.id]
			}
			if !known {
				if computed := cosineSimilarity(left.embedding, right.embedding); computed >= minSimilarity {
					similarity, known = float32(computed), true
				}
			}
			if known {
				left.neighbors[right.id] = similarity
				right.neighbors[left.id] = similarity
			}
		}
	}
}

func derefInt64(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}
