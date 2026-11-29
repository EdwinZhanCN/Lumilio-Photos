package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/artifact"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
)

const (
	faceRecognitionMinScore    = float32(0.70)
	faceRecognitionMaxDistance = float64(0.50)
	faceRecognitionMinFaces    = 3
	faceCropPaddingMultiplier  = float32(0.12)
	faceCropQuality            = 85
)

// FaceService defines face detection and recognition related operations interface.
type FaceService interface {
	ApplyFaceResultsTx(ctx context.Context, tx *sql.Tx, assetID uuid.UUID, faces *homenative.Faces, crops *FaceCrops, processingTimeMs int) error
	GetFaceResults(ctx context.Context, assetID uuid.UUID) (*FaceResultWithItems, error)
	SearchAssetsByFaceID(ctx context.Context, faceID string, limit, offset int) ([]repo.Asset, error)
	SearchAssetsByFaceCluster(ctx context.Context, clusterID int32, limit, offset int) ([]repo.Asset, error)
	DeleteFaceResults(ctx context.Context, assetID uuid.UUID) error
	GetFaceStats(ctx context.Context) ([]dbtypes.FaceStats, error)
	GetUnclusteredFaces(ctx context.Context, minConfidence float32, limit int) ([]repo.FaceItem, error)
	FindSimilarFaces(ctx context.Context, embeddingVector []float32, faceID int32, minSimilarity float32, limit int) ([]SimilarFace, error)
	UpdateFaceEmbedding(ctx context.Context, faceID int32, embedding []float32, modelID string) (*repo.FaceItem, error)
	ConvertToJSONMetadata(ctx context.Context, assetID uuid.UUID) (*dbtypes.FaceResultMeta, error)
	ListPeople(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32, includeHidden bool, limit, offset int) ([]Person, int64, error)
	GetPerson(ctx context.Context, clusterID int32, repositoryID uuid.NullUUID, ownerID *int32) (*Person, error)
	RenamePerson(ctx context.Context, clusterID int32, name string) (*repo.FaceCluster, error)
	RebuildFaceClusters(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32) (FaceClusterRebuildResult, error)
	ListPersonFaces(ctx context.Context, clusterID int32, repositoryID uuid.NullUUID, ownerID *int32, limit, offset int) ([]PersonFace, int64, error)
	GetPersonFaceCrop(ctx context.Context, clusterID, faceID int32, repositoryID uuid.NullUUID, ownerID *int32) (*PersonFaceCrop, error)
	// Person mutations take no repository filter: a person is not
	// repository-scoped, and authorization is an equality check on the
	// cluster's structural owner (nil ownerID = admin).
	MergePeople(ctx context.Context, targetClusterID int32, sourceClusterIDs []int32, ownerID *int32) error
	MoveFace(ctx context.Context, faceID, targetClusterID int32, ownerID *int32) error
	RemoveFaceFromPerson(ctx context.Context, faceID, clusterID int32, ownerID *int32) error
	SetPersonCover(ctx context.Context, clusterID, faceID int32, ownerID *int32) error
	SetPersonHidden(ctx context.Context, clusterID int32, hidden bool, ownerID *int32) (*Person, error)
}

// ErrPeopleCrossOwner is returned when a correction would produce a cluster
// whose members belong to different owners (violates the whole-entity
// ownership rule), e.g. an admin merging two users' people.
var ErrPeopleCrossOwner = errors.New("people belong to different owners")

// ErrFaceClusterRebuildInProgress is returned when face results cannot be
// applied inside a catalog transaction while a cluster rebuild runs.
var ErrFaceClusterRebuildInProgress = errors.New("face clusters are being rebuilt")

// FaceResultWithItems contains face results and detailed face items.
type FaceResultWithItems struct {
	Result *repo.FaceResult
	Items  []repo.FaceItem
}

// SimilarFace represents a face with similarity score.
type SimilarFace struct {
	repo.FaceItem
	Similarity float32
}

// Person is the service-level representation of a face cluster exposed as a person.
type Person struct {
	PersonID    int32
	Name        *string
	IsConfirmed bool
	IsHidden    bool
	HiddenAt    *time.Time
	MemberCount int64
	AssetCount  int64
	// CoverFaceID is the face whose crop is the person's cover, if any.
	CoverFaceID           *int32
	RepresentativeAssetID *string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// PersonFace is a UI-safe view of a single face that belongs to a person.
// It intentionally omits embeddings, bounding boxes, pose angles and any
// demographic attributes.
type PersonFace struct {
	FaceID           int32
	AssetID          string
	Confidence       float32
	IsRepresentative bool
	IsManual         bool
	HasCrop          bool
	Filename         string
	TakenTime        *time.Time
	UploadTime       *time.Time
}

// PersonFaceCrop names a single face crop artifact for media serving.
type PersonFaceCrop struct {
	FaceID       int32
	RepositoryID string
	Artifact     artifact.Identity
}

// FaceClusterRebuildResult summarizes a full people-cluster rebuild.
type FaceClusterRebuildResult struct {
	Algorithm       string
	RepositoryID    *string
	CandidateFaces  int
	ClusteredFaces  int
	NoiseFaces      int
	ClustersCreated int
	ClustersReused  int
	ClustersTotal   int
	DurationMs      int64
}

type faceService struct {
	queries           *repo.Queries
	writer            *catalogtx.Writer
	files             *storage.RepositoryFSFactory
	clusterRebuildMu  sync.RWMutex
	afterRebuildReset func()
}

// NewFaceService creates face service instance. Clustering mutations run in
// named writer transactions, or straight on queries when writer is nil.
func NewFaceService(queries *repo.Queries, files *storage.RepositoryFSFactory, writer *catalogtx.Writer) FaceService {
	return &faceService{
		queries: queries,
		writer:  writer,
		files:   files,
	}
}

func (s *faceService) withTx(ctx context.Context, fn func(*repo.Queries) error) error {
	if s.writer == nil {
		return fn(s.queries)
	}

	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationFaceMutation, nil)
	if err != nil {
		return fmt.Errorf("begin face clustering transaction: %w", err)
	}
	defer tx.Rollback()

	if err := fn(s.queries.WithTx(tx.Raw())); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit face clustering transaction: %w", err)
	}
	return nil
}

// ApplyFaceResultsTx persists face facts in a caller-owned catalog
// transaction. The crops were published before it opened. The coordinator
// supplies the transaction so the face result and its fenced stage
// acknowledgement share one commit boundary.
func (s *faceService) ApplyFaceResultsTx(ctx context.Context, tx *sql.Tx, assetID uuid.UUID, faces *homenative.Faces, crops *FaceCrops, processingTimeMs int) error {
	if tx == nil {
		return errors.New("face result transaction is required")
	}
	// The caller already holds SQLite's only writer, and a cluster rebuild
	// holds this lock while it waits for that writer. Waiting here would
	// deadlock; refuse instead so the enrichment publication is retried.
	if !s.clusterRebuildMu.TryRLock() {
		return ErrFaceClusterRebuildInProgress
	}
	defer s.clusterRebuildMu.RUnlock()
	return s.applyFaceResultsTx(ctx, s.queries.WithTx(tx), assetID, faces, crops, processingTimeMs)
}

// FaceCrops are the published crops of one face result, one per detected
// face in order, and the repository whose artifacts hold them.
type FaceCrops struct {
	RepositoryID uuid.UUID
	Artifacts    []artifact.Identity
}

// PublishFaceCrops cuts every detected face out of the source image and
// publishes it as an immutable faces artifact of the asset's content. It runs
// before the catalog transaction: a crop whose result never commits is an
// unreferenced artifact the artifact cleaner reclaims.
func PublishFaceCrops(ctx context.Context, files *storage.RepositoryFSFactory, repository repo.Repository, contentID uuid.UUID, faces *homenative.Faces, imageData []byte) (*FaceCrops, error) {
	if faces == nil {
		return nil, fmt.Errorf("face result payload is required")
	}
	if files == nil {
		return nil, fmt.Errorf("face repository filesystem is unavailable")
	}
	crops := &FaceCrops{RepositoryID: repository.RepoID, Artifacts: make([]artifact.Identity, 0, len(faces.Faces))}
	if len(faces.Faces) == 0 {
		return crops, nil
	}
	repositoryFS, err := files.OpenContext(ctx, repository)
	if err != nil {
		return nil, err
	}
	defer repositoryFS.Close()
	store, err := artifact.NewStore(repositoryFS)
	if err != nil {
		return nil, err
	}
	for i, face := range faces.Faces {
		bbox, err := faceBoundingBox(face.Box)
		if err != nil {
			return nil, fmt.Errorf("face %d: %w", i, err)
		}
		bboxJSON, err := bbox.SerializeToJSON()
		if err != nil {
			return nil, fmt.Errorf("face %d: serialize bounding box: %w", i, err)
		}
		cropBytes, err := encodeFaceCrop(imageData, bbox)
		if err != nil {
			return nil, fmt.Errorf("face %d: %w", i, err)
		}
		box := sha256.Sum256(bboxJSON)
		identity := artifact.Identity{
			SourceFence:     contentID.String(),
			Stage:           artifact.StageFaces,
			PipelineVersion: faceCropVersion,
			Name:            fmt.Sprintf("%d-%s.webp", i, hex.EncodeToString(box[:6])),
		}
		if _, err := store.Publish(ctx, identity, bytes.NewReader(cropBytes)); err != nil {
			return nil, fmt.Errorf("publish face crop %d: %w", i, err)
		}
		crops.Artifacts = append(crops.Artifacts, identity)
	}
	return crops, nil
}

// faceCropVersion fences how a crop is cut and encoded. Raise it when that
// changes so earlier crops are not adopted.
const faceCropVersion = "1"

func (s *faceService) applyFaceResultsTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, faces *homenative.Faces, crops *FaceCrops, processingTimeMs int) error {
	if faces == nil {
		return fmt.Errorf("face result payload is required")
	}
	if crops == nil || len(crops.Artifacts) != len(faces.Faces) {
		return fmt.Errorf("face result has no published crop for every face")
	}
	_, asset, err := s.resolveAssetRepositoryWithQueries(ctx, queries, assetID)
	if err != nil {
		return err
	}

	// A user's manual person assignments survive a re-detection of changed
	// content (#223 in-place carry-over): they are captured before the old
	// faces go and re-applied to the new faces before emptied people are
	// dissolved.
	manualAssignments, err := captureManualFaceAssignments(ctx, queries, assetID)
	if err != nil {
		return err
	}
	affectedClusters, err := s.cleanupExistingFaceStateWithQueries(ctx, queries, assetID)
	if err != nil {
		return err
	}

	processingTimePtr := int64(processingTimeMs)
	if _, err := queries.CreateFaceResult(ctx, repo.CreateFaceResultParams{
		AssetID:          assetID,
		ModelID:          faces.Model.GetId(),
		TotalFaces:       int64(len(faces.Faces)),
		ProcessingTimeMs: &processingTimePtr,
	}); err != nil {
		return fmt.Errorf("failed to create face result: %w", err)
	}

	primaryFaceIndex := largestFaceIndex(faces.Faces)
	createdItems := make([]repo.FaceItem, 0, len(faces.Faces))

	for i, face := range faces.Faces {
		faceItemMeta, err := s.convertLumenFaceToDBFace(face, i)
		if err != nil {
			return fmt.Errorf("failed to convert face %d: %w", i, err)
		}

		boundingBoxJSON, err := faceItemMeta.BoundingBox.SerializeToJSON()
		if err != nil {
			return fmt.Errorf("failed to serialize bounding box for face %d: %w", i, err)
		}

		var landmarksJSON []byte
		if faceItemMeta.Landmarks != nil {
			landmarksJSON, err = faceItemMeta.Landmarks.SerializeToJSON()
			if err != nil {
				return fmt.Errorf("failed to serialize landmarks for face %d: %w", i, err)
			}
		}

		var embeddingVector dbtypes.Vector
		if len(face.Embedding) > 0 {
			embeddingVector = dbtypes.NewVector(face.Embedding)
		}

		isPrimary := i == primaryFaceIndex

		crop := crops.Artifacts[i]

		createdItem, err := queries.CreateFaceItem(ctx, repo.CreateFaceItemParams{
			AssetID:        assetID,
			FaceID:         nil,
			BoundingBox:    dbtypes.JSON(boundingBoxJSON),
			Confidence:     float64(face.Confidence),
			AgeGroup:       nil,
			Gender:         nil,
			Ethnicity:      nil,
			Expression:     nil,
			FaceSize:       int64Ptr(int64(faceItemMeta.FaceSize)),
			CropFence:      &crop.SourceFence,
			CropVersion:    &crop.PipelineVersion,
			CropName:       &crop.Name,
			Embedding:      embeddingVector,
			EmbeddingModel: &faces.Space,
			IsPrimary:      isPrimary,
			QualityScore:   nil,
			BlurScore:      nil,
			PoseAngles:     dbtypes.JSON(landmarksJSON),
			RepositoryID:   crops.RepositoryID,
		})
		if err != nil {
			return fmt.Errorf("failed to create face item %d: %w", i, err)
		}
		createdItems = append(createdItems, createdItem)
	}

	if err := s.recognizePendingFacesForAssetWithQueries(ctx, queries, *asset, createdItems); err != nil {
		return fmt.Errorf("recognize pending faces: %w", err)
	}
	reapplied, err := reapplyManualFaceAssignments(ctx, queries, manualAssignments, createdItems)
	if err != nil {
		return err
	}
	return s.cleanupAffectedClustersWithQueries(ctx, queries, uniqueClusterIDs(append(affectedClusters, reapplied...)))
}

func uniqueClusterIDs(ids []int32) []int32 {
	seen := make(map[int32]bool, len(ids))
	out := make([]int32, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func largestFaceIndex(faces []homenative.Face) int {
	if len(faces) == 0 {
		return 0
	}

	bestIndex := 0
	bestArea := float32(-1)
	for i, face := range faces {
		bbox, err := faceBoundingBox(face.Box)
		if err != nil {
			continue
		}
		area := bbox.GetArea()
		if area > bestArea {
			bestArea = area
			bestIndex = i
		}
	}

	return bestIndex
}

func (s *faceService) convertLumenFaceToDBFace(lumenFace homenative.Face, index int) (*dbtypes.FaceItemMeta, error) {
	boundingBox, err := faceBoundingBox(lumenFace.Box)
	if err != nil {
		return nil, err
	}

	var landmarks *dbtypes.FaceLandmarks
	if len(lumenFace.Landmarks) > 0 {
		landmarks = &dbtypes.FaceLandmarks{Points: make([]float32, 0, 2*len(lumenFace.Landmarks))}
		for _, point := range lumenFace.Landmarks {
			landmarks.Points = append(landmarks.Points, point[0], point[1])
		}
	}

	faceSize := int32(boundingBox.GetArea())

	return &dbtypes.FaceItemMeta{
		ID:          int32(index),
		BoundingBox: boundingBox,
		Confidence:  lumenFace.Confidence,
		Landmarks:   landmarks,
		Embedding:   lumenFace.Embedding,
		FaceSize:    faceSize,
		CreatedAt:   time.Now(),
	}, nil
}

// faceBoundingBox converts a detected face's origin-and-size box into the
// corner form the catalog stores.
func faceBoundingBox(box homenative.Box) (*dbtypes.FaceBoundingBox, error) {
	if box.Width <= 0 || box.Height <= 0 {
		return nil, fmt.Errorf("invalid bounding box %+v", box)
	}
	return &dbtypes.FaceBoundingBox{X1: box.X, Y1: box.Y, X2: box.X + box.Width, Y2: box.Y + box.Height}, nil
}

func (s *faceService) resolveAssetRepository(ctx context.Context, assetID uuid.UUID) (repo.Repository, *repo.Asset, error) {
	return s.resolveAssetRepositoryWithQueries(ctx, s.queries, assetID)
}

func (s *faceService) resolveAssetRepositoryWithQueries(ctx context.Context, queries *repo.Queries, assetID uuid.UUID) (repo.Repository, *repo.Asset, error) {
	asset, err := queries.GetAssetByID(ctx, assetID)
	if err != nil {
		return repo.Repository{}, nil, fmt.Errorf("failed to load asset for face processing: %w", err)
	}
	if s.files == nil {
		return repo.Repository{}, nil, fmt.Errorf("face repository filesystem is unavailable")
	}
	occurrence, err := queries.GetPreferredActiveAssetOccurrence(ctx, assetID)
	if err != nil {
		return repo.Repository{}, nil, fmt.Errorf("asset %s has no active location: %w", assetID, err)
	}

	repository, err := queries.GetRepository(ctx, occurrence.RepositoryID)
	if err != nil {
		return repo.Repository{}, nil, fmt.Errorf("failed to resolve repository for asset %s: %w", assetID, err)
	}

	return repository, &asset, nil
}

func (s *faceService) cleanupExistingFaceState(ctx context.Context, assetID uuid.UUID) ([]int32, error) {
	return s.cleanupExistingFaceStateWithQueries(ctx, s.queries, assetID)
}

// cleanupExistingFaceStateWithQueries removes an asset's face facts. Their
// crops stay: they are immutable artifacts the artifact cleaner reclaims
// once nothing references them, and an unchanged re-detection reuses them.
func (s *faceService) cleanupExistingFaceStateWithQueries(ctx context.Context, queries *repo.Queries, assetID uuid.UUID) ([]int32, error) {
	existingItems, err := queries.GetFaceItemsByAsset(ctx, assetID)
	if err != nil {
		return nil, fmt.Errorf("failed to load existing face items: %w", err)
	}

	affectedClusterIDs, err := s.collectAffectedClusterIDsWithQueries(ctx, queries, existingItems)
	if err != nil {
		return nil, err
	}

	if err := queries.DeleteFaceResultByAsset(ctx, assetID); err != nil {
		return nil, fmt.Errorf("failed to delete existing face result: %w", err)
	}
	if err := queries.DeleteFaceItemsByAsset(ctx, assetID); err != nil {
		return nil, fmt.Errorf("failed to delete existing face items: %w", err)
	}

	return affectedClusterIDs, nil
}

func (s *faceService) collectAffectedClusterIDs(ctx context.Context, items []repo.FaceItem) ([]int32, error) {
	return s.collectAffectedClusterIDsWithQueries(ctx, s.queries, items)
}

func (s *faceService) collectAffectedClusterIDsWithQueries(ctx context.Context, queries *repo.Queries, items []repo.FaceItem) ([]int32, error) {
	clusterIDs := make(map[int32]struct{})
	for _, item := range items {
		cluster, err := queries.GetFaceClusterByFaceID(ctx, item.ID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, fmt.Errorf("failed to load cluster for face %d: %w", item.ID, err)
		}
		clusterIDs[cluster.ClusterID] = struct{}{}
	}

	ids := make([]int32, 0, len(clusterIDs))
	for id := range clusterIDs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (s *faceService) cleanupAffectedClusters(ctx context.Context, clusterIDs []int32) error {
	return s.cleanupAffectedClustersWithQueries(ctx, s.queries, clusterIDs)
}

func (s *faceService) cleanupAffectedClustersWithQueries(ctx context.Context, queries *repo.Queries, clusterIDs []int32) error {
	for _, clusterID := range clusterIDs {
		if err := s.refreshClusterRepresentativeWithQueries(ctx, queries, clusterID); err != nil {
			return err
		}
	}
	return nil
}

func (s *faceService) createClusterForFaceWithQueries(ctx context.Context, q *repo.Queries, item repo.FaceItem, ownerID *int32, name *string, confirmed bool) (*repo.FaceCluster, error) {
	cluster, err := q.CreateFaceCluster(ctx, repo.CreateFaceClusterParams{
		OwnerID:              cloneInt32Ptr(ownerID),
		ClusterName:          normalizedName(name),
		RepresentativeFaceID: int64Ptr(int64(item.ID)),
		ConfidenceScore:      item.Confidence,
		IsConfirmed:          confirmed,
	})
	if err != nil {
		return nil, fmt.Errorf("create face cluster: %w", err)
	}

	if _, err := q.AssignFaceClusterMemberExclusive(ctx, repo.AssignFaceClusterMemberExclusiveParams{
		ClusterID:       cluster.ClusterID,
		FaceID:          item.ID,
		SimilarityScore: 1.0,
		Confidence:      1.0,
		IsManual:        false,
	}); err != nil {
		return nil, fmt.Errorf("create initial face cluster member: %w", err)
	}

	if err := s.refreshClusterRepresentativeWithQueries(ctx, q, cluster.ClusterID); err != nil {
		return nil, err
	}

	refreshed, err := q.GetFaceClusterByID(ctx, cluster.ClusterID)
	if err != nil {
		return nil, fmt.Errorf("reload face cluster: %w", err)
	}
	return &refreshed, nil
}

func (s *faceService) refreshClusterRepresentative(ctx context.Context, clusterID int32) error {
	return s.refreshClusterRepresentativeWithQueries(ctx, s.queries, clusterID)
}

func (s *faceService) refreshClusterRepresentativeWithQueries(ctx context.Context, q *repo.Queries, clusterID int32) error {
	members, err := q.GetFaceClusterMembers(ctx, clusterID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("failed to load cluster members: %w", err)
	}

	if len(members) == 0 {
		if err := q.DeleteFaceCluster(ctx, clusterID); err != nil {
			return fmt.Errorf("failed to delete empty face cluster %d: %w", clusterID, err)
		}
		return nil
	}

	sort.SliceStable(members, func(i, j int) bool {
		leftPrimary := members[i].IsPrimary
		rightPrimary := members[j].IsPrimary
		if leftPrimary != rightPrimary {
			return leftPrimary
		}
		if members[i].Confidence != members[j].Confidence {
			return members[i].Confidence > members[j].Confidence
		}

		leftSize := int64(0)
		if members[i].FaceSize != nil {
			leftSize = *members[i].FaceSize
		}
		rightSize := int64(0)
		if members[j].FaceSize != nil {
			rightSize = *members[j].FaceSize
		}
		if leftSize != rightSize {
			return leftSize > rightSize
		}

		return members[i].ID < members[j].ID
	})

	representativeID := int64(members[0].ID)
	confidenceScore := members[0].Confidence
	if _, err := q.UpdateFaceClusterRepresentative(ctx, repo.UpdateFaceClusterRepresentativeParams{
		ClusterID:            clusterID,
		RepresentativeFaceID: &representativeID,
		ConfidenceScore:      &confidenceScore,
	}); err != nil {
		return fmt.Errorf("failed to refresh face cluster representative: %w", err)
	}

	return nil
}

func isClusterCandidate(item repo.FaceItem) bool {
	if item.Embedding == nil || len(item.Embedding.Slice()) == 0 {
		return false
	}
	if item.Confidence < float64(faceRecognitionMinScore) {
		return false
	}
	return true
}

// encodeFaceCrop uses the same display orientation as the inference tensor.
func encodeFaceCrop(imageData []byte, bbox *dbtypes.FaceBoundingBox) ([]byte, error) {
	if bbox == nil {
		return nil, fmt.Errorf("bounding box is required")
	}
	for _, coordinate := range []float32{bbox.X1, bbox.Y1, bbox.X2, bbox.Y2} {
		if math.IsNaN(float64(coordinate)) || math.IsInf(float64(coordinate), 0) {
			return nil, fmt.Errorf("face crop coordinates must be finite")
		}
	}
	if bbox.X2 <= bbox.X1 || bbox.Y2 <= bbox.Y1 {
		return nil, fmt.Errorf("face crop bounds must have positive area")
	}
	if len(imageData) == 0 {
		return nil, fmt.Errorf("face crop source image is empty")
	}

	img, err := vips.NewImageFromBuffer(imageData)
	if err != nil {
		return nil, fmt.Errorf("decode face crop source: %w", err)
	}
	defer img.Close()
	if err := img.AutoRotate(); err != nil {
		return nil, fmt.Errorf("orient face crop source: %w", err)
	}

	srcW := img.Width()
	srcH := img.Height()
	if srcW <= 0 || srcH <= 0 {
		return nil, fmt.Errorf("invalid face crop source image dimensions")
	}

	left, top, width, height := clampFaceCropBounds(bbox, srcW, srcH)
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("invalid face crop bounds")
	}

	if err := img.ExtractArea(left, top, width, height); err != nil {
		return nil, fmt.Errorf("crop face image: %w", err)
	}

	exportParams := vips.NewWebpExportParams()
	exportParams.Quality = faceCropQuality
	exportParams.StripMetadata = true
	cropBytes, _, err := img.ExportWebp(exportParams)
	if err != nil {
		return nil, fmt.Errorf("encode face crop: %w", err)
	}

	return cropBytes, nil
}

func clampFaceCropBounds(bbox *dbtypes.FaceBoundingBox, imageWidth, imageHeight int) (left int, top int, width int, height int) {
	faceWidth := bbox.GetWidth()
	faceHeight := bbox.GetHeight()
	paddingX := faceWidth * faceCropPaddingMultiplier
	paddingY := faceHeight * faceCropPaddingMultiplier

	x1 := math.Max(0, float64(bbox.X1-paddingX))
	y1 := math.Max(0, float64(bbox.Y1-paddingY))
	x2 := math.Min(float64(imageWidth), float64(bbox.X2+paddingX))
	y2 := math.Min(float64(imageHeight), float64(bbox.Y2+paddingY))

	left = int(math.Floor(x1))
	top = int(math.Floor(y1))
	right := int(math.Ceil(x2))
	bottom := int(math.Ceil(y2))
	width = right - left
	height = bottom - top
	return left, top, width, height
}

// GetFaceResults gets face detection results for specified asset.
func (s *faceService) GetFaceResults(ctx context.Context, assetID uuid.UUID) (*FaceResultWithItems, error) {
	result, err := s.queries.GetFaceResultByAsset(ctx, assetID)
	if err != nil {
		return nil, fmt.Errorf("failed to get face result: %w", err)
	}

	items, err := s.queries.GetFaceItemsByAsset(ctx, assetID)
	if err != nil {
		return nil, fmt.Errorf("failed to get face items: %w", err)
	}

	return &FaceResultWithItems{
		Result: &result,
		Items:  items,
	}, nil
}

// DeleteFaceResults deletes face results for specified asset and its cluster
// memberships. The crops are artifacts: the artifact cleaner reclaims them
// once no face item references them.
func (s *faceService) DeleteFaceResults(ctx context.Context, assetID uuid.UUID) error {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	if _, _, err := s.resolveAssetRepository(ctx, assetID); err != nil {
		return err
	}
	affectedClusters, err := s.cleanupExistingFaceState(ctx, assetID)
	if err != nil {
		return err
	}

	return s.cleanupAffectedClusters(ctx, affectedClusters)
}

// GetFaceStats gets face detection statistics.
func (s *faceService) GetFaceStats(ctx context.Context) ([]dbtypes.FaceStats, error) {
	stats, err := s.queries.GetFaceStatsByModel(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get face stats: %w", err)
	}

	result := make([]dbtypes.FaceStats, len(stats))
	for i, stat := range stats {
		toSafeInt := func(v interface{}) int {
			if v == nil {
				return 0
			}
			switch val := v.(type) {
			case int64:
				return int(val)
			case float64:
				return int(val)
			case int32:
				return int(val)
			default:
				return 0
			}
		}

		result[i] = dbtypes.FaceStats{
			ModelID:           stat.ModelID,
			TotalAssets:       int(stat.TotalAssets),
			TotalFaces:        int(derefFloat64(stat.TotalFaces)),
			AvgFacesPerAsset:  derefFloat64(stat.AvgFacesPerAsset),
			MinProcessingTime: toSafeInt(stat.MinProcessingTime),
			MaxProcessingTime: toSafeInt(stat.MaxProcessingTime),
			AvgProcessingTime: derefFloat64(stat.AvgProcessingTime),
		}
	}

	return result, nil
}

// ConvertToJSONMetadata converts face results to JSON metadata format.
func (s *faceService) ConvertToJSONMetadata(ctx context.Context, assetID uuid.UUID) (*dbtypes.FaceResultMeta, error) {
	result, err := s.queries.GetFaceResultByAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}

	items, err := s.queries.GetFaceItemsByAssetWithLimit(ctx, repo.GetFaceItemsByAssetWithLimitParams{
		AssetID: assetID,
		Limit:   1,
	})
	if err != nil {
		return nil, err
	}

	var processingTime int
	if result.ProcessingTimeMs != nil {
		processingTime = int(*result.ProcessingTimeMs)
	}

	return &dbtypes.FaceResultMeta{
		HasFaces:       true,
		TotalFaces:     int(result.TotalFaces),
		HasPrimaryFace: len(items) > 0,
		ProcessingTime: processingTime,
		GeneratedAt:    result.CreatedAt.Time,
		ModelID:        result.ModelID,
	}, nil
}

func (s *faceService) SearchAssetsByFaceID(ctx context.Context, faceID string, limit, offset int) ([]repo.Asset, error) {
	return s.queries.SearchAssetsByFaceID(ctx, repo.SearchAssetsByFaceIDParams{
		FaceID: &faceID,
		Limit:  int64(limit),
		Offset: int64(offset),
	})
}

func (s *faceService) SearchAssetsByFaceCluster(ctx context.Context, clusterID int32, limit, offset int) ([]repo.Asset, error) {
	return s.queries.SearchAssetsByFaceCluster(ctx, repo.SearchAssetsByFaceClusterParams{
		ClusterID: clusterID,
		Limit:     int64(limit),
		Offset:    int64(offset),
	})
}

func (s *faceService) GetUnclusteredFaces(ctx context.Context, minConfidence float32, limit int) ([]repo.FaceItem, error) {
	return s.queries.GetUnclusteredFaces(ctx, repo.GetUnclusteredFacesParams{
		Confidence: float64(minConfidence),
		Limit:      int64(limit),
	})
}

func (s *faceService) FindSimilarFaces(ctx context.Context, embeddingVector []float32, faceID int32, minSimilarity float32, limit int) ([]SimilarFace, error) {
	rows, err := s.queries.GetSimilarFaces(ctx, repo.GetSimilarFacesParams{
		EmbeddingQuery: dbtypes.NewVector(embeddingVector),
		ID:             faceID,
		MinSimilarity:  float64(minSimilarity),
		Limit:          int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to find similar faces: %w", err)
	}

	result := make([]SimilarFace, 0, len(rows))
	for _, row := range rows {
		result = append(result, SimilarFace{
			FaceItem: repo.FaceItem{
				ID:             row.ID,
				AssetID:        row.AssetID,
				FaceID:         row.FaceID,
				BoundingBox:    row.BoundingBox,
				Confidence:     row.Confidence,
				AgeGroup:       row.AgeGroup,
				Gender:         row.Gender,
				Ethnicity:      row.Ethnicity,
				Expression:     row.Expression,
				FaceSize:       row.FaceSize,
				CropFence:      row.CropFence,
				CropVersion:    row.CropVersion,
				CropName:       row.CropName,
				Embedding:      row.Embedding,
				EmbeddingModel: row.EmbeddingModel,
				IsPrimary:      row.IsPrimary,
				QualityScore:   row.QualityScore,
				BlurScore:      row.BlurScore,
				PoseAngles:     row.PoseAngles,
				CreatedAt:      row.CreatedAt,
			},
			Similarity: float32(row.Similarity),
		})
	}

	return result, nil
}

func (s *faceService) UpdateFaceEmbedding(ctx context.Context, faceID int32, embedding []float32, modelID string) (*repo.FaceItem, error) {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	var embeddingVector dbtypes.Vector
	if len(embedding) > 0 {
		embeddingVector = dbtypes.NewVector(embedding)
	}

	item, err := s.queries.UpdateFaceItemEmbedding(ctx, repo.UpdateFaceItemEmbeddingParams{
		ID:             faceID,
		Embedding:      embeddingVector,
		EmbeddingModel: &modelID,
	})
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *faceService) ListPeople(ctx context.Context, repositoryID uuid.NullUUID, ownerID *int32, includeHidden bool, limit, offset int) ([]Person, int64, error) {
	total, err := s.queries.CountPeopleScoped(ctx, repo.CountPeopleScopedParams{
		RepositoryID:  repositoryID,
		OwnerID:       ownerID,
		IncludeHidden: includeHidden,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count people: %w", err)
	}

	rows, err := s.queries.ListPeopleScoped(ctx, repo.ListPeopleScopedParams{
		RepositoryID:  repositoryID,
		OwnerID:       ownerID,
		IncludeHidden: includeHidden,
		Offset:        int64(offset),
		Limit:         int64(limit),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list people: %w", err)
	}

	people := make([]Person, 0, len(rows))
	for _, row := range rows {
		people = append(people, personFromListRow(row))
	}

	return people, total, nil
}

func (s *faceService) GetPerson(ctx context.Context, clusterID int32, repositoryID uuid.NullUUID, ownerID *int32) (*Person, error) {
	row, err := s.queries.GetPersonByIDScoped(ctx, repo.GetPersonByIDScopedParams{
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
		ClusterID:    clusterID,
	})
	if err != nil {
		return nil, err
	}

	person := personFromDetailRow(row)
	return &person, nil
}

func (s *faceService) RenamePerson(ctx context.Context, clusterID int32, name string) (*repo.FaceCluster, error) {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return nil, fmt.Errorf("person name cannot be empty")
	}

	cluster, err := s.queries.RenameFaceCluster(ctx, repo.RenameFaceClusterParams{
		ClusterID:   clusterID,
		ClusterName: &trimmedName,
	})
	if err != nil {
		return nil, fmt.Errorf("rename face cluster: %w", err)
	}

	return &cluster, nil
}

// authorizePerson applies the whole-entity ownership rule: nil ownerID
// (admin) passes everything; otherwise the cluster's structural owner must
// match exactly, and NULL-owner clusters stay admin-only. Foreign clusters
// surface as sql.ErrNoRows so handlers translate them into 404s without
// leaking existence.
func (s *faceService) authorizePerson(ctx context.Context, clusterID int32, ownerID *int32) (*repo.FaceCluster, error) {
	cluster, err := s.queries.GetFaceClusterByID(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if ownerID != nil && (cluster.OwnerID == nil || *cluster.OwnerID != *ownerID) {
		return nil, sql.ErrNoRows
	}
	return &cluster, nil
}

// ListPersonFaces returns UI-safe face crops for a person, scoped to the
// caller. repositoryID only filters which faces are listed (display), not
// who may see the person.
func (s *faceService) ListPersonFaces(ctx context.Context, clusterID int32, repositoryID uuid.NullUUID, ownerID *int32, limit, offset int) ([]PersonFace, int64, error) {
	cluster, err := s.authorizePerson(ctx, clusterID, ownerID)
	if err != nil {
		return nil, 0, err
	}

	var representativeFaceID int32
	if cluster.RepresentativeFaceID != nil {
		representativeFaceID = int32(*cluster.RepresentativeFaceID)
	}

	total, err := s.queries.CountPersonFacesScoped(ctx, repo.CountPersonFacesScopedParams{
		ClusterID:    clusterID,
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count person faces: %w", err)
	}

	rows, err := s.queries.ListPersonFacesScoped(ctx, repo.ListPersonFacesScopedParams{
		ClusterID:    clusterID,
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
		Offset:       int64(offset),
		Limit:        int64(limit),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list person faces: %w", err)
	}

	faces := make([]PersonFace, 0, len(rows))
	for _, row := range rows {
		faces = append(faces, PersonFace{
			FaceID:           row.ID,
			AssetID:          row.AssetID.String(),
			Confidence:       float32(row.Confidence),
			IsRepresentative: row.ID == representativeFaceID,
			IsManual:         row.IsManual,
			HasCrop:          row.CropName != nil,
			Filename:         row.OriginalFilename,
			TakenTime:        optionalTimestamp(row.TakenTime),
			UploadTime:       optionalTimestamp(row.UploadTime),
		})
	}

	return faces, total, nil
}

// GetPersonFaceCrop locates a single face crop on disk so handlers can serve it.
func (s *faceService) GetPersonFaceCrop(ctx context.Context, clusterID, faceID int32, repositoryID uuid.NullUUID, ownerID *int32) (*PersonFaceCrop, error) {
	row, err := s.queries.GetPersonFaceScoped(ctx, repo.GetPersonFaceScopedParams{
		ClusterID:    clusterID,
		FaceID:       faceID,
		RepositoryID: repositoryID,
		OwnerID:      ownerID,
	})
	if err != nil {
		return nil, err
	}
	if row.CropFence == nil || row.CropVersion == nil || row.CropName == nil {
		return nil, sql.ErrNoRows
	}
	return &PersonFaceCrop{
		FaceID:       row.ID,
		RepositoryID: row.RepositoryID.String(),
		Artifact:     artifact.Identity{SourceFence: *row.CropFence, Stage: artifact.StageFaces, PipelineVersion: *row.CropVersion, Name: *row.CropName},
	}, nil
}

// MergePeople folds every source person into the target person. All source
// memberships become manual on the target so they survive incremental
// recognition, and empty source clusters are deleted. The target name,
// confirmation and hidden state are preserved.
func (s *faceService) MergePeople(ctx context.Context, targetClusterID int32, sourceClusterIDs []int32, ownerID *int32) error {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	target, err := s.authorizePerson(ctx, targetClusterID, ownerID)
	if err != nil {
		return err
	}

	sources := make([]int32, 0, len(sourceClusterIDs))
	seen := map[int32]struct{}{targetClusterID: {}}
	for _, id := range sourceClusterIDs {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		source, err := s.authorizePerson(ctx, id, ownerID)
		if err != nil {
			return err
		}
		// Even admins may not fold one owner's person into another's: the
		// merged cluster would span owners, breaking the structural rule.
		if !int32PtrEqual(source.OwnerID, target.OwnerID) {
			return ErrPeopleCrossOwner
		}
		sources = append(sources, id)
	}
	if len(sources) == 0 {
		return fmt.Errorf("merge requires at least one source person")
	}

	return s.withTx(ctx, func(q *repo.Queries) error {
		for _, sourceID := range sources {
			if err := q.MoveClusterMembersToClusterManual(ctx, repo.MoveClusterMembersToClusterManualParams{
				TargetClusterID: targetClusterID,
				SourceClusterID: sourceID,
			}); err != nil {
				return fmt.Errorf("merge source cluster %d: %w", sourceID, err)
			}
			if err := q.DeleteFaceCluster(ctx, sourceID); err != nil {
				return fmt.Errorf("delete merged source cluster %d: %w", sourceID, err)
			}
		}
		return s.refreshClusterRepresentativeWithQueries(ctx, q, targetClusterID)
	})
}

// MoveFace reassigns a single face to another person as a manual correction.
func (s *faceService) MoveFace(ctx context.Context, faceID, targetClusterID int32, ownerID *int32) error {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	target, err := s.authorizePerson(ctx, targetClusterID, ownerID)
	if err != nil {
		return err
	}

	face, err := s.queries.GetFaceForCorrectionScoped(ctx, repo.GetFaceForCorrectionScopedParams{
		FaceID:  faceID,
		OwnerID: ownerID,
	})
	if err != nil {
		return err
	}
	// The face's asset owner must match the target cluster owner, or the
	// cluster would span owners.
	if !int32PtrEqual(face.OwnerID, target.OwnerID) {
		return ErrPeopleCrossOwner
	}

	var sourceClusterID int32
	if source, err := s.queries.GetFaceClusterByFaceID(ctx, faceID); err == nil {
		sourceClusterID = source.ClusterID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("load current cluster for face %d: %w", faceID, err)
	}
	if sourceClusterID == targetClusterID {
		return nil
	}

	return s.withTx(ctx, func(q *repo.Queries) error {
		if _, err := q.AssignFaceClusterMemberExclusive(ctx, repo.AssignFaceClusterMemberExclusiveParams{
			ClusterID:       targetClusterID,
			FaceID:          faceID,
			SimilarityScore: 1.0,
			Confidence:      1.0,
			IsManual:        true,
		}); err != nil {
			return fmt.Errorf("assign moved face: %w", err)
		}
		if sourceClusterID != 0 {
			if err := s.refreshClusterRepresentativeWithQueries(ctx, q, sourceClusterID); err != nil {
				return err
			}
		}
		return s.refreshClusterRepresentativeWithQueries(ctx, q, targetClusterID)
	})
}

// RemoveFaceFromPerson detaches a face from a person, leaving it unclustered so
// it can be recovered by a later rebuild or correction. The asset is unchanged.
func (s *faceService) RemoveFaceFromPerson(ctx context.Context, faceID, clusterID int32, ownerID *int32) error {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	if _, err := s.authorizePerson(ctx, clusterID, ownerID); err != nil {
		return err
	}
	if _, err := s.queries.GetPersonFaceScoped(ctx, repo.GetPersonFaceScopedParams{
		ClusterID: clusterID,
		FaceID:    faceID,
		OwnerID:   ownerID,
	}); err != nil {
		return err
	}

	return s.withTx(ctx, func(q *repo.Queries) error {
		if err := q.DeleteFaceClusterMember(ctx, repo.DeleteFaceClusterMemberParams{
			ClusterID: clusterID,
			FaceID:    faceID,
		}); err != nil {
			return fmt.Errorf("remove face from cluster: %w", err)
		}
		return s.refreshClusterRepresentativeWithQueries(ctx, q, clusterID)
	})
}

// SetPersonCover marks a face as the representative cover. The face must belong
// to the person.
func (s *faceService) SetPersonCover(ctx context.Context, clusterID, faceID int32, ownerID *int32) error {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	if _, err := s.authorizePerson(ctx, clusterID, ownerID); err != nil {
		return err
	}
	face, err := s.queries.GetPersonFaceScoped(ctx, repo.GetPersonFaceScopedParams{
		ClusterID: clusterID,
		FaceID:    faceID,
		OwnerID:   ownerID,
	})
	if err != nil {
		return err
	}

	confidence := face.Confidence
	representativeFaceID := int64(face.ID)
	if _, err := s.queries.UpdateFaceClusterRepresentative(ctx, repo.UpdateFaceClusterRepresentativeParams{
		ClusterID:            clusterID,
		RepresentativeFaceID: &representativeFaceID,
		ConfidenceScore:      &confidence,
	}); err != nil {
		return fmt.Errorf("set person cover: %w", err)
	}
	return nil
}

// SetPersonHidden hides or unhides a person from default people views without
// touching face assignments, names or assets.
func (s *faceService) SetPersonHidden(ctx context.Context, clusterID int32, hidden bool, ownerID *int32) (*Person, error) {
	s.clusterRebuildMu.RLock()
	defer s.clusterRebuildMu.RUnlock()

	if _, err := s.authorizePerson(ctx, clusterID, ownerID); err != nil {
		return nil, err
	}
	if _, err := s.queries.SetFaceClusterHidden(ctx, repo.SetFaceClusterHiddenParams{
		ClusterID: clusterID,
		IsHidden:  hidden,
	}); err != nil {
		return nil, fmt.Errorf("set person hidden: %w", err)
	}
	return s.GetPerson(ctx, clusterID, uuid.NullUUID{}, ownerID)
}

func personFromListRow(row repo.ListPeopleScopedRow) Person {
	return Person{
		PersonID:              row.ClusterID,
		Name:                  normalizedName(row.ClusterName),
		IsConfirmed:           row.IsConfirmed,
		IsHidden:              row.IsHidden,
		HiddenAt:              optionalTimestamp(row.HiddenAt),
		MemberCount:           row.MemberCount,
		AssetCount:            row.AssetCount,
		CoverFaceID:           coverFaceID(row.CoverFaceID),
		RepresentativeAssetID: uuidToOptionalStringValue(row.RepresentativeAssetID),
		CreatedAt:             row.CreatedAt.Time,
		UpdatedAt:             row.UpdatedAt.Time,
	}
}

func personFromDetailRow(row repo.GetPersonByIDScopedRow) Person {
	return Person{
		PersonID:              row.ClusterID,
		Name:                  normalizedName(row.ClusterName),
		IsConfirmed:           row.IsConfirmed,
		IsHidden:              row.IsHidden,
		HiddenAt:              optionalTimestamp(row.HiddenAt),
		MemberCount:           row.MemberCount,
		AssetCount:            row.AssetCount,
		CoverFaceID:           coverFaceID(row.CoverFaceID),
		RepresentativeAssetID: uuidToOptionalStringValue(row.RepresentativeAssetID),
		CreatedAt:             row.CreatedAt.Time,
		UpdatedAt:             row.UpdatedAt.Time,
	}
}

// coverFaceID maps the query's 0 (no face has a crop) to no cover.
func coverFaceID(id int64) *int32 {
	if id == 0 {
		return nil
	}
	value := int32(id)
	return &value
}

func optionalTimestamp(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

func normalizedName(name *string) *string {
	if name == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*name)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func optionalUUIDToString(value uuid.NullUUID) *string {
	if !value.Valid {
		return nil
	}
	id := value.UUID.String()
	return &id
}

func uuidToOptionalStringValue(value uuid.UUID) *string {
	if value == uuid.Nil {
		return nil
	}
	id := value.String()
	return &id
}

func int64Ptr(value int64) *int64 {
	return &value
}

func derefFloat64(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

// int32PtrEqual treats two nil pointers as equal (NULL IS NOT DISTINCT FROM NULL).
func int32PtrEqual(a, b *int32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
