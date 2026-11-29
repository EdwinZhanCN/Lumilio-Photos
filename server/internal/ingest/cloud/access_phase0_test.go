package cloud

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/internal/ingest/sourcing"
	"server/internal/storage"
	"server/internal/storage/testfixture"
)

// parkingDownloadProvider lists one remote file and parks its download at a
// gate, standing in for a slow cloud transfer.
type parkingDownloadProvider struct{ gate *testfixture.Gate }

func (parkingDownloadProvider) Name() ProviderKind { return ProviderICloud }

func (parkingDownloadProvider) List(context.Context, uuid.UUID, *Cursor, map[string]string) (*Page, error) {
	return &Page{Assets: []ReleaseAsset{{
		Provider: ProviderICloud, RemoteKey: "remote/photo.jpg", Filename: "photo.jpg",
		Size: 5, MIME: "image/jpeg", ETag: "etag-1", ModifiedAt: time.Now().UTC(),
	}}}, nil
}

func (p parkingDownloadProvider) Download(ctx context.Context, _ uuid.UUID, _ string, destination io.Writer) (int64, error) {
	if err := p.gate.Park(ctx); err != nil {
		return 0, err
	}
	written, err := destination.Write([]byte("photo"))
	return int64(written), err
}

// A cloud import downloads each remote file straight into its staging file,
// which holds a Repository handle for the whole transfer.
func TestCloudImportReleasesTheRepositoryWhileItDownloads(t *testing.T) {
	testfixture.AccessPhase0(t, "Phase 4 closes the staging handle while the download waits on the network")
	fixture := testfixture.NewCatalogRepository(t, "cloud")
	files := storage.NewRepositoryFSFactory(nil, fixture.DB.Queries)
	gate := testfixture.NewGate(t)
	source := NewCloudImportSource(CloudImportSourceConfig{
		Provider: parkingDownloadProvider{gate: gate}, State: &cursorTestState{},
		Repository: fixture.Repository, Staging: storage.NewStagingManager(files),
	})

	var staged []sourcing.IngestSource
	done := make(chan error, 1)
	go func() {
		done <- source.ForEach(context.Background(), func(candidate sourcing.IngestSource) error {
			staged = append(staged, candidate)
			return nil
		})
	}()
	gate.WaitParked(t)
	testfixture.RequireMutationGranted(t, files.AccessCoordinator(), "cloud import waiting for its download", fixture.Repository.RepoID)
	gate.Release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(staged) != 1 {
		t.Fatalf("staged %d candidates, want the downloaded file", len(staged))
	}
}
