package ops

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/upload"
)

// Only the cell's refusal of metadata-mismatch is the request's 400 (the
// upload-core hand-off, migration/review-notes/upload-core.md): the bare
// not-applicable refusal of a state that is not live, a table that does not
// refuse (upload.ErrTarget wraps the guard's sentinel but no refusal), and an
// error that carries a refusal and the sentinel next to a defect are not.
func TestMetadataMismatchIsTheRefusalOfALiveSessionOnly(t *testing.T) {
	part := upload.SessionMeta{Repository: "r1", User: "7", Filename: "b.jpg", TotalChunks: 1}
	session := upload.SessionMeta{Repository: "r1", User: "7", Filename: "a.jpg", TotalChunks: 1}
	for _, st := range []upload.SessionState{upload.SessionPending, upload.SessionUploading, upload.SessionMerging} {
		err := upload.DecideMetadata(upload.MetadataFacts{State: st, Session: session, Part: part})
		got := metadataMismatch(err)
		if !errors.Is(got, ErrInvalidUpload) || !errors.Is(got, upload.ErrMetadataMismatch) {
			t.Errorf("%s: %v -> %v", st, err, got)
		}
	}
	for _, st := range []upload.SessionState{upload.SessionNone, upload.SessionEnded} {
		err := upload.DecideMetadata(upload.MetadataFacts{State: st, Session: session, Part: part})
		if err == nil || metadataMismatch(err) != nil {
			t.Errorf("%s: %v is answered as the guard's", st, err)
		}
	}
	refusal := &table.Refusal{Machine: "upload-session", State: "pending", Event: "metadata-mismatch", Reason: "x"}
	for name, err := range map[string]error{
		"no refusal":           fmt.Errorf("%w: pending x metadata-mismatch does not refuse (%w)", upload.ErrTarget, upload.ErrMetadataMismatch),
		"refusal and a defect": errors.Join(fmt.Errorf("%w: %w", upload.ErrMetadataMismatch, refusal), upload.ErrTarget),
		"refusal alone":        refusal,
		"nil":                  nil,
	} {
		if got := metadataMismatch(err); got != nil {
			t.Errorf("%s: %v -> %v", name, err, got)
		}
	}
}
