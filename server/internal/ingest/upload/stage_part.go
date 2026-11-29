package upload

import (
	"context"
	"io"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
	"server/internal/ingest/sourcing"
	"server/internal/storage"
)

// StagePart streams one multipart part into the staging file its field
// names: the session's chunk, or its single file. The staging file is
// created and closed at once; the body is then buffered through a
// [sourcing.StagingWriter], so no Repository handle stays open while the
// client is slow to send. A part that fails part-way is removed, and the
// client may resend it.
func StagePart(ctx context.Context, staging storage.StagingManager, repository repo.Repository, field *FileFieldInfo, filename string, part io.Reader, buffer []byte) (int64, error) {
	var stagingFile *storage.StagingFile
	var created *storage.RepositoryFile
	var err error
	if field.Type == "chunk" {
		stagingFile, created, err = staging.CreateSessionChunk(ctx, repository, field.Session, field.ChunkIndex)
	} else {
		stagingFile, created, err = staging.CreateSessionFile(ctx, repository, field.Session, filename)
	}
	if err != nil {
		return 0, err
	}
	if err := created.Close(); err != nil {
		removePart(ctx, staging, repository, stagingFile)
		return 0, err
	}
	writer := sourcing.NewStagingWriter(ctx, staging, repository, stagingFile, buffer)
	written, err := io.Copy(writer, part)
	if err == nil {
		err = writer.Close()
	}
	if err != nil {
		removePart(ctx, staging, repository, stagingFile)
		return written, err
	}
	return written, nil
}

// removePart drops a partial part, even after the request context ended.
func removePart(ctx context.Context, staging storage.StagingManager, repository repo.Repository, stagingFile *storage.StagingFile) {
	cleanup, cancel := catalogtx.CleanupContext(ctx)
	defer cancel()
	_ = staging.RemoveStagingFile(cleanup, repository, stagingFile)
}
