package sourcing

import (
	"context"
	"errors"
	"io"

	"server/internal/catalog/repo"
	"server/internal/storage"
)

// StagingOpener reopens a staging file that was created earlier.
type StagingOpener interface {
	OpenStagingFile(ctx context.Context, repository repo.Repository, stagingFile *storage.StagingFile) (*storage.RepositoryFile, error)
}

// StagingSegment is how much a [StagingWriter] buffers between writes.
const StagingSegment = 4 << 20

// StagingWriter streams bytes from a slow source (an HTTP request body, a
// cloud download) into a staging file without holding a Repository handle
// while it waits for the source. It buffers one segment in memory and opens
// the staging file only to append each full segment, so a maintenance
// barrier is never kept waiting by a client that is slow to send. Close
// appends the rest and syncs the file. A Repository under a barrier refuses
// the append with [storage.ErrRepositoryBusy]; the caller drops the file and
// the client retries.
type StagingWriter struct {
	ctx        context.Context
	staging    StagingOpener
	repository repo.Repository
	file       *storage.StagingFile
	buffer     []byte
	written    int64
}

// NewStagingWriter appends to a staging file the caller created and closed.
// buffer is the segment the writer fills; nil allocates [StagingSegment].
func NewStagingWriter(ctx context.Context, staging StagingOpener, repository repo.Repository, file *storage.StagingFile, buffer []byte) *StagingWriter {
	if cap(buffer) == 0 {
		buffer = make([]byte, StagingSegment)
	}
	return &StagingWriter{ctx: ctx, staging: staging, repository: repository, file: file, buffer: buffer[:0:cap(buffer)]}
}

// Write buffers p, appending each segment it fills.
func (w *StagingWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		if len(w.buffer) == cap(w.buffer) {
			if err := w.append(false); err != nil {
				return written, err
			}
		}
		taken := copy(w.buffer[len(w.buffer):cap(w.buffer)], p)
		w.buffer = w.buffer[:len(w.buffer)+taken]
		p = p[taken:]
		written += taken
	}
	return written, nil
}

// ReadFrom reads the source straight into the segment, so io.Copy needs no
// buffer of its own.
func (w *StagingWriter) ReadFrom(source io.Reader) (int64, error) {
	var total int64
	for {
		if len(w.buffer) == cap(w.buffer) {
			if err := w.append(false); err != nil {
				return total, err
			}
		}
		read, err := source.Read(w.buffer[len(w.buffer):cap(w.buffer)])
		w.buffer = w.buffer[:len(w.buffer)+read]
		total += int64(read)
		if errors.Is(err, io.EOF) {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

// Close appends what is buffered and syncs the staging file.
func (w *StagingWriter) Close() error {
	return w.append(true)
}

// append writes the buffered segment at the end of what was written, inside
// one short handle.
func (w *StagingWriter) append(sync bool) error {
	if len(w.buffer) == 0 && !sync {
		return nil
	}
	file, err := w.staging.OpenStagingFile(w.ctx, w.repository, w.file)
	if err != nil {
		return err
	}
	_, err = file.Seek(w.written, io.SeekStart)
	if err == nil {
		_, err = file.Write(w.buffer)
	}
	if err == nil && sync {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	w.written += int64(len(w.buffer))
	w.buffer = w.buffer[:0]
	return nil
}
