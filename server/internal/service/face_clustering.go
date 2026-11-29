package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// faceClusterScope is the cluster identity partition: clusters span
// repositories (the product intent — one person across all storage
// locations) but never owners or embedding models.
type faceClusterScope struct {
	OwnerID        *int32
	EmbeddingModel *string
}

func faceClusterScopeKey(scope faceClusterScope) string {
	parts := []string{"owner", "nil", "model", "nil"}
	if scope.OwnerID != nil {
		parts[1] = fmt.Sprintf("%d", *scope.OwnerID)
	}
	if scope.EmbeddingModel != nil {
		parts[3] = strings.TrimSpace(*scope.EmbeddingModel)
	}
	return strings.Join(parts, ":")
}

func collectFaceClusteringScopes(rows []repo.GetFaceClusteringCandidatesRow) []faceClusterScope {
	scopes := make([]faceClusterScope, 0)
	seen := make(map[string]struct{})
	for _, row := range rows {
		scope := faceClusterScope{
			OwnerID:        cloneInt32Ptr(row.OwnerID),
			EmbeddingModel: normalizedName(row.EmbeddingModel),
		}
		key := faceClusterScopeKey(scope)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		scopes = append(scopes, scope)
	}
	sort.Slice(scopes, func(i, j int) bool {
		return faceClusterScopeKey(scopes[i]) < faceClusterScopeKey(scopes[j])
	})
	return scopes
}

// resetFaceClusterScope deletes the scope's derived memberships in one short
// writer transaction. Manual memberships stay in place, so a correction
// committed before, during, or after the reset is kept. The vector work runs
// after this transaction has released SQLite's writer.
func (s *faceService) resetFaceClusterScope(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32) error {
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationFaceClusterResetScope, nil)
	if err != nil {
		return fmt.Errorf("begin face rebuild reset: %w", err)
	}
	defer tx.Rollback()
	q := s.queries.WithTx(tx.Raw())
	if err := q.DeleteAutomaticFaceClusterMembersForScope(ctx, repo.DeleteAutomaticFaceClusterMembersForScopeParams{
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
	}); err != nil {
		return fmt.Errorf("delete derived face cluster memberships: %w", err)
	}
	if err := q.DeleteEmptyFaceClusters(ctx); err != nil {
		return fmt.Errorf("delete empty face clusters after reset: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit face rebuild reset: %w", err)
	}
	return nil
}

// recognizePendingFacesConvergently recognizes the scope's unclustered faces,
// one face per writer transaction: its plan is read on the query-only pool,
// then decided in the transaction against the current clusters. A face that a
// concurrent face apply or correction clustered meanwhile is skipped, and a
// face the apply inserted after the plan is a neighbour, so the rebuild and a
// face apply never undo or duplicate each other.
func (s *faceService) recognizePendingFacesConvergently(
	ctx context.Context,
	scope faceClusterScope,
	selectRepositoryID uuid.NullUUID,
) (int, map[int32]struct{}, error) {
	minFaceSize := int64(0)
	pending, err := s.queries.GetUnclusteredFacesInScope(ctx, repo.GetUnclusteredFacesInScopeParams{
		RepositoryID:   selectRepositoryID,
		OwnerID:        scope.OwnerID,
		EmbeddingModel: scope.EmbeddingModel,
		MinConfidence:  float64(faceRecognitionMinScore),
		MinFaceSize:    &minFaceSize,
	})
	if err != nil {
		return 0, nil, fmt.Errorf("load pending face recognition candidates: %w", err)
	}

	created := 0
	reused := make(map[int32]struct{})
	deferred := make([]repo.FaceItem, 0, len(pending))
	for _, mode := range []recognitionMode{recognizeCore, recognizeJoin} {
		faces := pending
		if mode == recognizeJoin {
			faces = deferred
		}
		for _, item := range faces {
			outcome, err := s.publishPendingFace(ctx, item, scope, mode)
			if err != nil {
				return created, reused, err
			}
			created += len(outcome.created)
			for _, clusterID := range outcome.joined {
				reused[clusterID] = struct{}{}
			}
			if outcome.deferred {
				deferred = append(deferred, item)
			}
		}
	}
	if err := s.queries.DeleteEmptyUnconfirmedFaceClusters(ctx); err != nil {
		return created, reused, fmt.Errorf("delete empty face clusters: %w", err)
	}
	return created, reused, nil
}

func (s *faceService) publishPendingFace(ctx context.Context, item repo.FaceItem, scope faceClusterScope, mode recognitionMode) (recognitionOutcome, error) {
	plan, err := s.planExistingFace(ctx, scope, item)
	if err != nil {
		return recognitionOutcome{}, err
	}
	if s.beforeRebuildPublish != nil {
		s.beforeRebuildPublish()
	}
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationFaceClusterPublishPending, nil)
	if err != nil {
		return recognitionOutcome{}, fmt.Errorf("begin bounded face publish: %w", err)
	}
	defer tx.Rollback()
	outcome, err := s.recognizePlannedTx(ctx, s.queries.WithTx(tx.Raw()), plan, nil, mode)
	if err != nil {
		return recognitionOutcome{}, err
	}
	for _, clusterID := range uniqueClusterIDs(append(outcome.created, outcome.joined...)) {
		if err := refreshFaceClusterRepresentativeTx(ctx, tx.Raw(), clusterID); err != nil {
			return recognitionOutcome{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return recognitionOutcome{}, fmt.Errorf("commit bounded face publish: %w", err)
	}
	return outcome, nil
}

func refreshFaceClusterRepresentativeTx(ctx context.Context, tx *sql.Tx, clusterID int32) error {
	var faceID int64
	var confidence float64
	err := tx.QueryRowContext(ctx, `
SELECT fi.id, fi.confidence
FROM face_cluster_members AS member
JOIN face_items AS fi ON fi.id = member.face_id
WHERE member.cluster_id = ?
ORDER BY fi.is_primary DESC, fi.confidence DESC,
         COALESCE(fi.face_size, 0) DESC, fi.id ASC
LIMIT 1`, clusterID).Scan(&faceID, &confidence)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM face_clusters WHERE cluster_id = ?`, clusterID); err != nil {
			return fmt.Errorf("delete empty face cluster %d: %w", clusterID, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("select face cluster representative %d: %w", clusterID, err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE face_clusters
SET representative_face_id = ?, confidence_score = ?,
    member_count = (SELECT count(*) FROM face_cluster_members WHERE cluster_id = ?),
    updated_at = CAST(unixepoch('subsec') * 1000000 AS INTEGER)
WHERE cluster_id = ?`, faceID, confidence, clusterID, clusterID); err != nil {
		return fmt.Errorf("refresh face cluster representative %d: %w", clusterID, err)
	}
	return nil
}

func (s *faceService) refreshFaceClusterBounded(ctx context.Context, clusterID int32) error {
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationFaceClusterRefresh, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := refreshFaceClusterRepresentativeTx(ctx, tx.Raw(), clusterID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *faceService) RebuildFaceClusters(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32) (FaceClusterRebuildResult, error) {
	startedAt := time.Now()
	result := FaceClusterRebuildResult{
		Algorithm:    "immich-dbscan-sequential-v1",
		RepositoryID: optionalUUIDToString(repositoryID),
	}

	minFaceSize := int64(0)
	candidateRows, err := s.queries.GetFaceClusteringCandidates(ctx, repo.GetFaceClusteringCandidatesParams{
		RepositoryID:  repositoryID,
		OwnerID:       ownerID,
		MinConfidence: float64(faceRecognitionMinScore),
		MinFaceSize:   &minFaceSize,
	})
	if err != nil {
		return result, fmt.Errorf("load face clustering candidates: %w", err)
	}
	result.CandidateFaces = len(candidateRows)
	scopes := collectFaceClusteringScopes(candidateRows)

	priorAssignments, err := s.queries.GetFaceClusterAssignmentsForScope(ctx, repo.GetFaceClusterAssignmentsForScopeParams{
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
	})
	if err != nil {
		return result, fmt.Errorf("load prior face cluster assignments: %w", err)
	}
	affectedClusters := make(map[int32]struct{}, len(priorAssignments))
	for _, assignment := range priorAssignments {
		affectedClusters[assignment.ClusterID] = struct{}{}
	}

	if err := s.resetFaceClusterScope(ctx, repositoryID, ownerID); err != nil {
		return result, err
	}
	if s.afterRebuildReset != nil {
		s.afterRebuildReset()
	}
	createdClusters := 0
	reusedClusters := make(map[int32]struct{})
	for _, scope := range scopes {
		created, reused, err := s.recognizePendingFacesConvergently(ctx, scope, repositoryID)
		if err != nil {
			return result, err
		}
		createdClusters += created
		for clusterID := range reused {
			reusedClusters[clusterID] = struct{}{}
			affectedClusters[clusterID] = struct{}{}
		}
	}
	// A cluster that retained only out-of-scope members might receive no new
	// assignment, but its former representative may have belonged to the reset
	// slice. Refresh each affected cluster in an independently yielding writer
	// turn so large repositories never recreate one monolithic transaction.
	for clusterID := range affectedClusters {
		if err := s.refreshFaceClusterBounded(ctx, clusterID); err != nil {
			return result, err
		}
	}

	assignments, err := s.queries.GetFaceClusterAssignmentsForScope(ctx, repo.GetFaceClusterAssignmentsForScopeParams{
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
	})
	if err != nil {
		return result, fmt.Errorf("load rebuilt face cluster assignments: %w", err)
	}
	result.ClusteredFaces = len(assignments)
	result.NoiseFaces = result.CandidateFaces - result.ClusteredFaces

	clusterCount, err := s.queries.CountPeopleScoped(ctx, repo.CountPeopleScopedParams{
		RepositoryID:  repositoryID,
		OwnerID:       ownerID,
		IncludeHidden: true,
	})
	if err != nil {
		return result, fmt.Errorf("count rebuilt face clusters: %w", err)
	}
	result.ClustersTotal = int(clusterCount)
	result.ClustersCreated = createdClusters
	result.ClustersReused = len(reusedClusters)
	result.DurationMs = time.Since(startedAt).Milliseconds()
	return result, nil
}

func cosineSimilarity(left, right []float32) float64 {
	if len(left) == 0 || len(left) != len(right) {
		return 0
	}
	dot := 0.0
	leftNorm := 0.0
	rightNorm := 0.0
	for i := range left {
		l := float64(left[i])
		r := float64(right[i])
		dot += l * r
		leftNorm += l * l
		rightNorm += r * r
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	similarity := dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
	return math.Max(0, math.Min(1, similarity))
}

func clampSimilarity32(value float32) float32 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

func cloneInt32Ptr(value *int32) *int32 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
