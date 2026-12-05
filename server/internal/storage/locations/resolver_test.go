package locations

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

type repositoryReader struct {
	repository repo.Repository
}

func (r repositoryReader) ListPresentRepositoryEntriesForAsset(context.Context, uuid.NullUUID) ([]repo.RepositoryEntry, error) {
	return nil, nil
}

func (r repositoryReader) GetRepository(_ context.Context, id uuid.UUID) (repo.Repository, error) {
	if id != r.repository.RepoID {
		return repo.Repository{}, sql.ErrNoRows
	}
	return r.repository, nil
}

// A private file opens from the Repository that stores it; failing to find
// that Repository is told apart from failing to find the file.
func TestOpenPrivateOpensFromTheNamedRepository(t *testing.T) {
	root := t.TempDir()
	repositoryID := uuid.New()
	config := repocfg.NewRepositoryConfig("locations test")
	config.ID = repositoryID.String()
	if err := config.SaveConfigToFile(root); err != nil {
		t.Fatal(err)
	}
	repository := repo.Repository{RepoID: repositoryID, Path: root, Reachability: storagestate.RepositoryReachabilityActive, Config: *config}
	resolver := NewResolver(repositoryReader{repository: repository}, storage.NewRepositoryFSFactory(nil, nil))

	privatePath, err := layout.Artifact(layout.ArtifactID{SourceFence: "fence", Stage: "derivatives", PipelineVersion: "v1", Name: "medium.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	onDisk := filepath.Join(root, filepath.FromSlash(privatePath.String()))
	if err := os.MkdirAll(filepath.Dir(onDisk), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(onDisk, []byte("thumb"), 0o644); err != nil {
		t.Fatal(err)
	}

	repositoryFS, file, err := resolver.OpenPrivate(context.Background(), repositoryID, privatePath)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(file)
	_ = file.Close()
	_ = repositoryFS.Close()
	if err != nil || string(content) != "thumb" {
		t.Fatalf("content = %q, %v", content, err)
	}

	if _, _, err := resolver.OpenPrivate(context.Background(), uuid.New(), privatePath); !errors.Is(err, ErrRepositoryUnresolved) || !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown repository error = %v", err)
	}
	missing, err := layout.Artifact(layout.ArtifactID{SourceFence: "fence", Stage: "derivatives", PipelineVersion: "v1", Name: "large.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolver.OpenPrivate(context.Background(), repositoryID, missing); errors.Is(err, ErrRepositoryUnresolved) || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file error = %v", err)
	}
}
