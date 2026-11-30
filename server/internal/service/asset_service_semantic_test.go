package service

import (
	"context"
	"errors"
	"testing"

	"server/internal/catalog/repo"
	"server/internal/lumen"
	"server/internal/media/imagesource"
	"server/internal/search/indexing"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"
)

type semanticTestLumenStub struct {
	textCalls           int
	imageCalls          int
	lastImage           *imagesource.MLImage
	lastSpace           string
	available           bool
	imageEmbedAvailable bool
	modelID             string
	vector              []float32
}

func (s *semanticTestLumenStub) SemanticTextEmbed(_ context.Context, _, space string) (*homenative.Embedding, error) {
	s.textCalls++
	s.lastSpace = space
	return &homenative.Embedding{Space: s.modelID, Vector: append([]float32(nil), s.vector...)}, nil
}

func (s *semanticTestLumenStub) SemanticImageEmbed(_ context.Context, imageData *imagesource.MLImage, space string) (*homenative.Embedding, error) {
	s.imageCalls++
	s.lastImage = imageData
	s.lastSpace = space
	return &homenative.Embedding{Space: s.modelID, Vector: append([]float32(nil), s.vector...)}, nil
}

func (s *semanticTestLumenStub) SpeciesClassify(context.Context, *imagesource.MLImage, int) (*homenative.Classification, error) {
	panic("not implemented")
}

func (s *semanticTestLumenStub) FaceRecognition(context.Context, *imagesource.MLImage) (*homenative.Faces, error) {
	panic("not implemented")
}

func (s *semanticTestLumenStub) OCR(context.Context, *imagesource.MLImage) (*homenative.TextRegions, error) {
	panic("not implemented")
}

func (s *semanticTestLumenStub) IsTaskAvailable(taskName string) bool {
	switch taskName {
	case lumen.TaskSemanticImageEmbed:
		return s.imageEmbedAvailable
	case lumen.TaskSemanticTextEmbed:
		return s.available
	default:
		return false
	}
}

func (s *semanticTestLumenStub) Start(context.Context) error {
	panic("not implemented")
}

func (s *semanticTestLumenStub) Close() error {
	panic("not implemented")
}

func (s *semanticTestLumenStub) RuntimeSnapshot() lumen.RuntimeSnapshot {
	return lumen.NewDisabled().RuntimeSnapshot()
}

type semanticTestEmbeddingStub struct {
	resolveFn func(ctx context.Context, embeddingType indexing.EmbeddingType, model string, dimensions int) (repo.EmbeddingSpace, error)
}

func (s *semanticTestEmbeddingStub) SaveEmbedding(context.Context, uuid.UUID, indexing.EmbeddingType, string, []float32, bool) error {
	panic("not implemented")
}

func (s *semanticTestEmbeddingStub) SaveVideoFrameEmbeddings(context.Context, uuid.UUID, string, []indexing.VideoFrameEmbedding) error {
	return nil
}

func (s *semanticTestEmbeddingStub) SaveAestheticScore(context.Context, uuid.UUID, float32, string) error {
	panic("not implemented")
}

func (s *semanticTestEmbeddingStub) GetEmbedding(context.Context, uuid.UUID, indexing.EmbeddingType, string) (repo.Embedding, error) {
	panic("not implemented")
}

func (s *semanticTestEmbeddingStub) GetAssetEmbeddingInfo(context.Context, uuid.UUID) (map[indexing.EmbeddingType]indexing.EmbeddingInfo, error) {
	panic("not implemented")
}

func (s *semanticTestEmbeddingStub) DeleteEmbedding(context.Context, uuid.UUID, indexing.EmbeddingType, string) error {
	panic("not implemented")
}

func (s *semanticTestEmbeddingStub) ResolveDefaultSearchSpace(ctx context.Context, embeddingType indexing.EmbeddingType, model string, dimensions int) (repo.EmbeddingSpace, error) {
	return s.resolveFn(ctx, embeddingType, model, dimensions)
}

func (s *semanticTestEmbeddingStub) GetPrimaryEmbeddingVector(context.Context, uuid.UUID, indexing.EmbeddingType) (indexing.PrimaryEmbedding, error) {
	return indexing.PrimaryEmbedding{}, nil
}

func (s *semanticTestEmbeddingStub) GetSearchQueryEmbedding(context.Context, uuid.UUID) (indexing.PrimaryEmbedding, error) {
	return indexing.PrimaryEmbedding{}, nil
}

func TestResolveSemanticQueryEmbeddingReturnsTheEmbeddingSpace(t *testing.T) {
	t.Parallel()

	lumenStub := &semanticTestLumenStub{
		available: true,
		modelID:   "siglip2-base-patch16-224/v1",
		vector:    []float32{0.1, 0.2, 0.3},
	}
	svc := &assetService{
		lumen:            lumenStub,
		embeddingService: &semanticTestEmbeddingStub{},
	}

	embedding, err := svc.resolveSemanticQueryEmbedding(context.Background(), "forest")
	if err != nil {
		t.Fatalf("resolveSemanticQueryEmbedding returned error: %v", err)
	}
	if lumenStub.textCalls != 1 || lumenStub.lastSpace != "" {
		t.Fatalf("text embed calls = %d with space %q, want one unpinned call", lumenStub.textCalls, lumenStub.lastSpace)
	}
	if len(embedding.Vector) != 3 || embedding.Space != "siglip2-base-patch16-224/v1" {
		t.Fatalf("embedding = %d values in space %q", len(embedding.Vector), embedding.Space)
	}
}

func TestQueryAssetsVectorReturnsSemanticUnavailableOnSpaceMismatch(t *testing.T) {
	t.Parallel()

	mismatchErr := errors.Join(indexing.ErrSemanticSearchUnavailable, errors.New("space mismatch"))
	svc := &assetService{
		lumen: &semanticTestLumenStub{
			available: true,
			modelID:   "query-model",
			vector:    []float32{0.1, 0.2},
		},
		embeddingService: &semanticTestEmbeddingStub{
			resolveFn: func(context.Context, indexing.EmbeddingType, string, int) (repo.EmbeddingSpace, error) {
				return repo.EmbeddingSpace{}, mismatchErr
			},
		},
	}

	_, _, err := svc.queryAssetsVector(context.Background(), QueryAssetsParams{
		Query: "sunset",
		Limit: 10,
	})
	if err == nil {
		t.Fatal("expected semantic search error")
	}
	if !errors.Is(err, indexing.ErrSemanticSearchUnavailable) {
		t.Fatalf("expected ErrSemanticSearchUnavailable, got %v", err)
	}
}

func TestNormalizeSearchAssetsParamsCapsTopResultsAt200(t *testing.T) {
	t.Parallel()

	defaulted := normalizeSearchAssetsParams(SearchAssetsParams{})
	if defaulted.TopResultsLimit != 200 {
		t.Fatalf("expected default top results limit 200, got %d", defaulted.TopResultsLimit)
	}

	capped := normalizeSearchAssetsParams(SearchAssetsParams{TopResultsLimit: 500})
	if capped.TopResultsLimit != 200 {
		t.Fatalf("expected top results limit to cap at 200, got %d", capped.TopResultsLimit)
	}

	preserved := normalizeSearchAssetsParams(SearchAssetsParams{TopResultsLimit: 199})
	if preserved.TopResultsLimit != 199 {
		t.Fatalf("expected top results limit 199 to be preserved, got %d", preserved.TopResultsLimit)
	}
}
