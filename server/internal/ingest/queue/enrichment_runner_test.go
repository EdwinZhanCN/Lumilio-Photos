package queue

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"

	"server/internal/catalog/repo"
	"server/internal/foundation/settings"
	"server/internal/media/assetmeta"
	"server/internal/media/imagesource"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/storagestate"
	"server/internal/storage/testfixture"
	"server/internal/work/jobs"
	"server/internal/work/pipeline"
)

type stubEnrichmentReader struct {
	asset         repo.Asset
	repository    repo.Repository
	thumbnail     repo.Thumbnail
	inBioAlbum    bool
	bioCheckErr   error
	bioCheckCalls int
}

func (r *stubEnrichmentReader) GetAssetByID(context.Context, uuid.UUID) (repo.Asset, error) {
	return r.asset, nil
}

func (r *stubEnrichmentReader) GetAssetByIDAny(context.Context, uuid.UUID) (repo.Asset, error) {
	return r.asset, nil
}

func (r *stubEnrichmentReader) GetPreferredActiveAssetOccurrence(context.Context, uuid.UUID) (repo.ActiveAssetOccurrence, error) {
	return repo.ActiveAssetOccurrence{AssetID: r.asset.AssetID, RepositoryID: r.repository.RepoID}, nil
}

func (r *stubEnrichmentReader) GetThumbnailByAssetAndSize(context.Context, repo.GetThumbnailByAssetAndSizeParams) (repo.Thumbnail, error) {
	return r.thumbnail, nil
}

func (r *stubEnrichmentReader) GetRepository(context.Context, uuid.UUID) (repo.Repository, error) {
	return r.repository, nil
}

func (r *stubEnrichmentReader) IsAssetInBioAlbum(context.Context, uuid.UUID) (int64, error) {
	r.bioCheckCalls++
	if r.inBioAlbum {
		return 1, r.bioCheckErr
	}
	return 0, r.bioCheckErr
}

type stubMLConfigProvider struct {
	cfg settings.ML
}

func (p stubMLConfigProvider) GetEffectiveMLConfig(context.Context) (settings.ML, error) {
	return p.cfg, nil
}

type stubEnrichmentLoader struct{}

func (stubEnrichmentLoader) LoadMLImage(context.Context, uuid.UUID, imagesource.Purpose, string) (*imagesource.MLImage, error) {
	return &imagesource.MLImage{EncodedSource: []byte("img")}, nil
}

type stubEnrichmentInference struct {
	speciesCalls int
	labels       []homenative.Label
}

func (*stubEnrichmentInference) SemanticImageEmbed(context.Context, *imagesource.MLImage, string) (*homenative.Embedding, error) {
	return &homenative.Embedding{Space: "siglip2/v1", Vector: []float32{0.1, 0.2}}, nil
}

func (s *stubEnrichmentInference) SpeciesClassify(context.Context, *imagesource.MLImage, int) (*homenative.Classification, error) {
	s.speciesCalls++
	return &homenative.Classification{Labels: s.labels}, nil
}

func (*stubEnrichmentInference) OCR(context.Context, *imagesource.MLImage) (*homenative.TextRegions, error) {
	return &homenative.TextRegions{}, nil
}

func (*stubEnrichmentInference) FaceRecognition(context.Context, *imagesource.MLImage) (*homenative.Faces, error) {
	return &homenative.Faces{}, nil
}

func newTestEnrichmentFixture(t *testing.T, inBioAlbum bool, bioClipEnabled bool) (*EnrichmentRunner, *stubEnrichmentReader, *stubEnrichmentInference, jobs.EnrichAssetArgs) {
	t.Helper()
	ctx := context.Background()
	fixture := testfixture.NewLocation(t, testfixture.Valid).Repository(t, "photos", testfixture.Valid, testfixture.Full)
	repoID := uuid.MustParse(fixture.Config.ID)
	row := repo.Repository{
		RepoID:       repoID,
		Path:         fixture.Path,
		Config:       fixture.Config,
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityIdle,
	}
	files := storage.NewRepositoryFSFactory(nil, nil)
	repofs, err := files.OpenContext(ctx, storage.Repository{RepoID: row.RepoID, Path: row.Path, Config: row.Config, Reachability: row.Reachability, Activity: row.Activity})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repofs.Close() })

	assetID := uuid.New()
	contentID := uuid.New()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 16), B: 128, A: 255})
		}
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewStore(repofs)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Publish(ctx, artifact.Identity{
		SourceFence:     contentID.String(),
		Stage:           artifact.StageDerivatives,
		PipelineVersion: pipeline.AssetPipelineVersion,
		Name:            "small.webp",
	}, &buf); err != nil {
		t.Fatal(err)
	}

	reader := &stubEnrichmentReader{
		asset: repo.Asset{
			AssetID:        assetID,
			ContentID:      contentID,
			Type:           string(assetmeta.AssetTypePhoto),
			LifecycleState: "active",
		},
		repository: row,
		thumbnail: repo.Thumbnail{
			AssetID:         assetID,
			RepositoryID:    repoID,
			Size:            "small",
			ArtifactFence:   contentID.String(),
			ArtifactVersion: pipeline.AssetPipelineVersion,
			ArtifactName:    "small.webp",
		},
		inBioAlbum: inBioAlbum,
	}
	inference := &stubEnrichmentInference{
		labels: []homenative.Label{{Label: "Animalia/Chordata/Aves", Score: 0.91}},
	}
	runner := &EnrichmentRunner{
		Reader:      reader,
		Settings:    stubMLConfigProvider{cfg: settings.ML{BioCLIPEnabled: bioClipEnabled}},
		Lumen:       inference,
		ImageLoader: stubEnrichmentLoader{},
		Files:       files,
	}
	args := jobs.EnrichAssetArgs{
		AssetID:         assetID,
		SourceFence:     contentID,
		PipelineVersion: pipeline.AssetPipelineVersion,
		DesiredVersion:  1,
	}
	return runner, reader, inference, args
}

func TestEnrichmentRunner_SkipsBioClipOutsideBioAlbumAndClearsStaleSpecies(t *testing.T) {
	runner, reader, inference, args := newTestEnrichmentFixture(t, false, true)
	var executed []EnrichmentStep
	runner.ExecuteStep = func(ctx context.Context, step EnrichmentStep, work func(context.Context) error) error {
		executed = append(executed, step)
		return work(ctx)
	}

	result, err := runner.Run(context.Background(), args)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if reader.bioCheckCalls != 1 {
		t.Fatalf("bio membership check calls = %d, want 1", reader.bioCheckCalls)
	}
	if inference.speciesCalls != 0 {
		t.Fatalf("SpeciesClassify calls = %d, want 0 outside bio albums", inference.speciesCalls)
	}
	for _, step := range executed {
		if step == EnrichmentStepBioCLIP {
			t.Fatalf("EnrichmentStepBioCLIP should not execute outside bio albums: %v", executed)
		}
	}
	if result.Species == nil || len(result.Species.Predictions) != 0 {
		t.Fatalf("expected non-nil empty SpeciesResult to clear stale predictions, got %#v", result.Species)
	}
}

func TestEnrichmentRunner_RunsBioClipInsideBioAlbum(t *testing.T) {
	runner, reader, inference, args := newTestEnrichmentFixture(t, true, true)
	var bioStepExecuted bool
	runner.ExecuteStep = func(ctx context.Context, step EnrichmentStep, work func(context.Context) error) error {
		if step == EnrichmentStepBioCLIP {
			bioStepExecuted = true
		}
		return work(ctx)
	}

	result, err := runner.Run(context.Background(), args)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if reader.bioCheckCalls != 1 {
		t.Fatalf("bio membership check calls = %d, want 1", reader.bioCheckCalls)
	}
	if !bioStepExecuted || inference.speciesCalls != 1 {
		t.Fatalf("expected BioCLIP step and 1 SpeciesClassify call, executed=%t calls=%d", bioStepExecuted, inference.speciesCalls)
	}
	if result.Species == nil || len(result.Species.Predictions) != 1 || result.Species.Predictions[0].Label != "Animalia/Chordata/Aves" {
		t.Fatalf("unexpected species predictions: %#v", result.Species)
	}
}

func TestEnrichmentRunner_PreservesBioAlbumSpeciesWhenDisabled(t *testing.T) {
	runner, _, inference, args := newTestEnrichmentFixture(t, true, false)

	result, err := runner.Run(context.Background(), args)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if inference.speciesCalls != 0 {
		t.Fatalf("SpeciesClassify calls = %d, want 0 when BioCLIPEnabled is false", inference.speciesCalls)
	}
	if result.Species != nil {
		t.Fatalf("expected nil SpeciesResult to preserve existing predictions when disabled, got %#v", result.Species)
	}
}
