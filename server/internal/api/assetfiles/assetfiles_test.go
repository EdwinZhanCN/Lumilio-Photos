package assetfiles

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
	"server/internal/storage/locations"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type testResolver struct {
	factory    *storage.RepositoryFSFactory
	repository repo.Repository
	paths      map[uuid.UUID]layout.Path
}

func (r *testResolver) OpenAsset(_ context.Context, assetID uuid.UUID) (*locations.OpenedMedia, error) {
	repositoryFS, err := r.factory.OpenContext(context.Background(), r.repository)
	if err != nil {
		return nil, err
	}
	repositoryPath := r.paths[assetID]
	file, err := repositoryFS.OpenMedia(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, err
	}
	return &locations.OpenedMedia{File: file, Repository: repositoryFS, Catalog: r.repository, Path: repositoryPath}, nil
}

func TestAudioContentTypeUsesAssetMimeAndFilenameFallback(t *testing.T) {
	require.Equal(t, "audio/flac", AudioContentType("audio/flac", "track.mp3"))
	require.Equal(t, "audio/mpeg", AudioContentType("", "track.mp3"))
	require.Equal(t, "application/octet-stream", AudioContentType(" ", "track.unknown"))
}

func TestUniqueArchiveNameDisambiguatesDuplicates(t *testing.T) {
	seen := map[string]int{}

	require.Equal(t, "IMG_0001.jpg", uniqueArchiveName(seen, "IMG_0001.jpg"))
	require.Equal(t, "IMG_0001 (2).jpg", uniqueArchiveName(seen, "IMG_0001.jpg"))
	require.Equal(t, "IMG_0001 (3).jpg", uniqueArchiveName(seen, "IMG_0001.jpg"))
	require.Equal(t, "asset", uniqueArchiveName(seen, "../"))
	require.Equal(t, "asset (2)", uniqueArchiveName(seen, ""))
}

func TestWriteZipEntryUsesOriginalFilenames(t *testing.T) {
	tempDir := t.TempDir()
	repositoryID := uuid.New()
	config := repocfg.NewRepositoryConfig("download test")
	config.ID = repositoryID.String()
	require.NoError(t, config.SaveConfigToFile(tempDir))
	repository := repo.Repository{RepoID: repositoryID, Path: tempDir, Reachability: storagestate.RepositoryReachabilityActive, Config: *config}
	factory := storage.NewRepositoryFSFactory(nil, nil)
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "first.bin"), []byte("first"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(tempDir, "second.bin"), []byte("second"), 0o644))

	var archive bytes.Buffer
	zipWriter := zip.NewWriter(&archive)
	archiveNames := map[string]int{}

	firstRepositoryPath, err := layout.ParseMedia("first.bin")
	require.NoError(t, err)
	secondRepositoryPath, err := layout.ParseMedia("second.bin")
	require.NoError(t, err)
	firstID, secondID := uuid.New(), uuid.New()
	resolver := &testResolver{factory: factory, repository: repository, paths: map[uuid.UUID]layout.Path{
		firstID: firstRepositoryPath, secondID: secondRepositoryPath,
	}}
	require.NoError(t, WriteZipEntry(context.Background(), resolver, zipWriter, archiveNames, firstID, "IMG_0001.jpg"))
	require.NoError(t, WriteZipEntry(context.Background(), resolver, zipWriter, archiveNames, secondID, "IMG_0001.jpg"))
	require.NoError(t, zipWriter.Close())

	reader, err := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	require.NoError(t, err)
	require.Len(t, reader.File, 2)
	require.Equal(t, "IMG_0001.jpg", reader.File[0].Name)
	require.Equal(t, "IMG_0001 (2).jpg", reader.File[1].Name)

	firstEntry, err := reader.File[0].Open()
	require.NoError(t, err)
	defer firstEntry.Close()
	firstBytes, err := io.ReadAll(firstEntry)
	require.NoError(t, err)
	require.Equal(t, "first", string(firstBytes))
}
