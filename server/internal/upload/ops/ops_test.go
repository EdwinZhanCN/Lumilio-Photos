package ops_test

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/native/hostfs/hostfstest"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// A single upload stages the bytes under work/uploads, records one prepared
// staging commit with its pending ingest receipt in one transaction, and says
// which hash the bytes have.
func TestUploadOneStagesAndRecordsTheCommit(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	out, err := r.svc.UploadOne(r.rq(), ops.SingleIn{Filename: "a.jpg", Size: 5, Body: strings.NewReader("hello"), User: r.alice})
	if err != nil {
		t.Fatal(err)
	}
	if out.Receipt.IsZero() || out.ContentHash == "" || out.Repository != "Primary" {
		t.Fatalf("out = %+v", out)
	}
	rc, found, err := catalogGet(r, out.Receipt)
	if err != nil || !found || rc.Kind != receipt.KindIngest || rc.State != receipt.Pending {
		t.Fatalf("receipt = %+v %v %v", rc, found, err)
	}
	commit, err := catalogtest.Read(t, r.d, uploadstore.StagingCommits{}.Get(owner.Of(r.alice), mustParse(t, rc.Subject)))
	if err != nil || commit == nil {
		t.Fatalf("commit = %v %v", commit, err)
	}
	if commit.State != upload.StagingPrepared || commit.FileSize != 5 || commit.FullHash != out.ContentHash || commit.OriginalFilename != "a.jpg" || commit.MimeType != "image/jpeg" || commit.Owner != r.alice {
		t.Errorf("commit = %+v", commit)
	}
	snap := repofstest.Snapshot(t, r.fx.Dir)
	got, ok := snap[commit.StagingPath]
	if !ok || got.Content != "hello" {
		t.Errorf("staged file %q = %+v (ok %v)", commit.StagingPath, got, ok)
	}
	hostfstest.CheckMode(t, filepath.Join(r.fx.Dir, filepath.FromSlash(commit.StagingPath)), 0o600)
}

func TestUploadOneRefusals(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	cases := []struct {
		name string
		in   ops.SingleIn
		want error
	}{
		{"unsupported type", ops.SingleIn{Filename: "note.txt", Body: strings.NewReader("x"), User: r.alice}, ops.ErrInvalidUpload},
		{"no extension", ops.SingleIn{Filename: "noext", Body: strings.NewReader("x"), User: r.alice}, ops.ErrInvalidUpload},
		{"malformed repository", ops.SingleIn{Filename: "a.jpg", Repository: "not-a-uuid", Body: strings.NewReader("x"), User: r.alice}, ops.ErrInvalidRepositoryID},
		{"unknown repository", ops.SingleIn{Filename: "a.jpg", Repository: id.Nth(77).String(), Body: strings.NewReader("x"), User: r.alice}, ops.ErrRepositoryNotFound},
	}
	for _, c := range cases {
		_, err := r.svc.UploadOne(r.rq(), c.in)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	for name := range repofstest.Snapshot(t, r.fx.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/uploads/") {
			t.Errorf("%s landed", name)
		}
	}
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// untouched checks that nothing of an upload landed: no file under staging or
// quarantine, no staging commit and no live session.
func untouched(t *testing.T, r *rig) {
	t.Helper()
	settled(t, r)
	for name := range repofstest.Snapshot(t, r.fx.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/uploads/") || strings.HasPrefix(name, ".lumilio/quarantine") {
			t.Errorf("%s landed", name)
		}
	}
	if pending, err := catalogtest.Read(t, r.d, compose.PendingPaths(r.repo)); err != nil || len(pending) != 0 {
		t.Errorf("staging commits %v %v", pending, err)
	}
	if live := r.sessions.LiveIDs(); len(live) != 0 {
		t.Errorf("live sessions %v", live)
	}
}

// An upload with no signed-in user is refused ErrNoOwner first, before the
// file type, the Repository, the capacity and the staging: not one byte of
// the body is read, no admission is asked, and nothing is staged or
// quarantined (DESIGN 9.2, amendment 571, B-566b).
func TestUploadOneWithNoOwnerIsRefusedFirst(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	admitted := 0
	r.admit = func(id.ID) error { admitted++; return nil }
	for name, in := range map[string]ops.SingleIn{
		"zero":             {Filename: "anon.jpg", Size: 3},
		"negative":         {Filename: "anon.jpg", Size: 3, User: -1},
		"unsupported type": {Filename: "note.txt", Size: 3},
		"bad repository":   {Filename: "anon.jpg", Repository: "not-a-uuid", Size: 3},
	} {
		body := &countingReader{r: strings.NewReader("abc")}
		in.Body = body
		if _, err := r.svc.UploadOne(r.rq(), in); !errors.Is(err, ops.ErrNoOwner) {
			t.Errorf("%s: err = %v", name, err)
		}
		if body.n != 0 {
			t.Errorf("%s: read %d bytes of the body", name, body.n)
		}
	}
	if admitted != 0 {
		t.Errorf("%d admissions asked", admitted)
	}
	untouched(t, r)
}

// An admission the Repository refuses is a RepositoryError the transport maps.
func TestUploadOneAdmissionRefusals(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	r.admit = func(id.ID) error { return storage.ErrRepositoryUploadLowSpace }
	_, err := r.svc.UploadOne(r.rq(), ops.SingleIn{Filename: "a.jpg", Body: strings.NewReader("x"), User: r.alice})
	var re *ops.RepositoryError
	if !errors.As(err, &re) || !errors.Is(err, storage.ErrRepositoryUploadLowSpace) {
		t.Errorf("err = %v", err)
	}
}

func catalogGet(r *rig, rid id.ID) (receipt.Receipt, bool, error) {
	rc, err := catalogtest.Read(r.t, r.d, receiptstore.Receipts{}.Get(rid))
	if err != nil || rc == nil {
		return receipt.Receipt{}, false, err
	}
	return *rc, true, nil
}

func mustParse(t *testing.T, s string) id.ID {
	t.Helper()
	v, err := id.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
