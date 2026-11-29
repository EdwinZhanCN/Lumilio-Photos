package sourcing

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"server/internal/catalog/repo"
	"server/internal/storage"
)

// countingOpener opens one plain file and counts how often it is opened.
type countingOpener struct {
	path  string
	opens int
}

func (o *countingOpener) OpenStagingFile(context.Context, repo.Repository, *storage.StagingFile) (*storage.RepositoryFile, error) {
	o.opens++
	opened, err := os.OpenFile(o.path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	return &storage.RepositoryFile{File: opened}, nil
}

func TestStagingWriterAppendsEachSegmentThroughItsOwnHandle(t *testing.T) {
	for _, tc := range []struct {
		name string
		copy func(io.Writer, io.Reader) (int64, error)
	}{
		{"read from", io.Copy},
		{"write", func(w io.Writer, r io.Reader) (int64, error) {
			return io.CopyBuffer(struct{ io.Writer }{w}, r, make([]byte, 3))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "staged")
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			opener := &countingOpener{path: path}
			payload := []byte("0123456789abcdefghij")
			writer := NewStagingWriter(context.Background(), opener, repo.Repository{}, &storage.StagingFile{}, make([]byte, 8))
			written, err := tc.copy(writer, bytes.NewReader(payload))
			if err != nil || written != int64(len(payload)) {
				t.Fatalf("copied %d, %v; want %d", written, err, len(payload))
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("staged %q, %v; want %q", got, err, payload)
			}
			// Two full 8-byte segments while streaming, then the rest on Close.
			if opener.opens != 3 {
				t.Fatalf("opened the staging file %d times, want 3", opener.opens)
			}
		})
	}
}
