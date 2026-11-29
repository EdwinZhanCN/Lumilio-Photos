package processors

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	"github.com/google/uuid"

	"server/config"
	"server/internal/catalog/dbtypes"
	"server/internal/foundation/settings"
	"server/internal/foundation/testutil"
	"server/internal/media/imagesource"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/testfixture"
	"server/internal/work/pipeline"
)

type videoSemanticSettings struct{}

func (videoSemanticSettings) GetEffectiveMLConfig(context.Context) (settings.ML, error) {
	return settings.ML{SemanticEnabled: true, VideoSemanticEnabled: true}, nil
}

// parkingEmbedder parks the first inference call at a gate, standing in for
// a Lumi node that is still computing the frame's embedding.
type parkingEmbedder struct{ gate *testfixture.Gate }

func (e parkingEmbedder) SemanticImageEmbed(ctx context.Context, _ *imagesource.MLImage, _ string) (*homenative.Embedding, error) {
	if err := e.gate.Park(ctx); err != nil {
		return nil, err
	}
	return &homenative.Embedding{Vector: []float32{1, 0}, Space: "test-space"}, nil
}

// Video frame extraction keeps the Repository handle it found the web video
// through until every extracted frame has been embedded, so a lifecycle
// mutation waits for inference on a remote node.
func TestVideoFramesReleaseTheRepositoryWhileTheyWaitForInference(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the video frames handle before inference")
	ffmpeg, ffmpegErr := exec.LookPath("ffmpeg")
	ffprobe, ffprobeErr := exec.LookPath("ffprobe")
	if ffmpegErr != nil || ffprobeErr != nil {
		t.Skip("ffmpeg and ffprobe are required to extract video frames")
	}
	ctx := context.Background()
	fixture := testfixture.NewCatalogRepository(t, "videos")
	database, repository, owner := fixture.DB, fixture.Repository, fixture.OwnerID
	assetID := uuid.New()
	occurrence, err := testutil.InsertAssetOccurrence(ctx, database.SQL, testutil.AssetOccurrenceParams{
		AssetID: assetID, RepositoryID: repository.RepoID, OwnerID: owner, AssetType: string(dbtypes.AssetTypeVideo),
		Filename: "clip.mp4", NodeName: "clip.mp4", MIMEType: "video/mp4", FileSize: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.SQL.ExecContext(ctx, `UPDATE assets SET duration = 1.0 WHERE asset_id = ?`, assetID); err != nil {
		t.Fatal(err)
	}

	// The transcode stage's web video, published as the artifact the task reads.
	video := filepath.Join(t.TempDir(), "web.mp4")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=64x64:rate=10:duration=1",
		"-pix_fmt", "yuv420p", "-y", video).CombinedOutput(); err != nil {
		t.Fatalf("encode test video: %v\n%s", err, out)
	}
	encoded, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	files := storage.NewRepositoryFSFactory(nil, database.Queries)
	repositoryFS, err := files.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewStore(repositoryFS)
	if err == nil {
		_, err = store.Publish(ctx, artifact.Identity{
			SourceFence: occurrence.ContentID.String(), Stage: "transcode", PipelineVersion: pipeline.AssetPipelineVersion, Name: "web.mp4",
		}, bytes.NewReader(encoded))
	}
	if closeErr := repositoryFS.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}

	gate := testfixture.NewGate(t)
	processor := &AssetProcessor{
		reader: database.ReaderQueries, readerDatabase: database.ReaderSQL, files: files,
		settingsService: videoSemanticSettings{}, lumenService: parkingEmbedder{gate: gate},
		toolsConfig: config.ToolsConfig{FFmpegPath: ffmpeg, FFprobePath: ffprobe},
	}
	type outcome struct {
		result VideoFramesResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := processor.ProcessVideoFramesTask(ctx, VideoFramesArgs{AssetID: assetID, ExpectedContentID: occurrence.ContentID})
		done <- outcome{result, err}
	}()
	gate.WaitParked(t)
	testfixture.RequireMutationGranted(t, files.AccessCoordinator(), "video frames waiting for inference", repository.RepoID)
	gate.Release()
	finished := <-done
	if finished.err != nil || len(finished.result.Frames) == 0 {
		t.Fatalf("video frames = %+v, %v; want embedded frames", finished.result, finished.err)
	}
}
