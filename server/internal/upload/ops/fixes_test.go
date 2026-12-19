package ops_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/receipt"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/ops"
	uploadstore "lumilio.dev/server/internal/upload/store"
	"lumilio.dev/server/internal/work"
)

// Only a claimed chunk index is a failed part: every other busy answer is the
// request's `repository/busy` (DESIGN 6.4; upload-session (no session) x
// implicit-create). Here the sweep claims the id of a single file.
func TestBatchImplicitCreateRefusedBusyFailsTheRequest(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	old := epoch.Add(-2 * upload.StagingMaxAge)
	if got := r.sessions.SweepClaim([]ops.Directory{{ID: sidA, Newest: old}}, epoch); len(got) != 1 {
		t.Fatalf("claimed = %v", got)
	}
	res, err := r.batch(ops.User(r.alice), part{"single_" + sidA, "one.jpg", "x"})
	if !errors.Is(err, upload.ErrBusy) || res != nil {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if _, live := r.sessions.Get(sidA); live {
		t.Error("a session was made for a claimed id")
	}
}

// An index another receive holds is a failed, retryable part; the claim and the
// session stay as they were (amendment 143; upload-chunk.md receive x claimed).
func TestBatchClaimedChunkIsAFailedRetryablePart(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidC, User: user, Filename: "big.jpg", TotalSize: 9, TotalChunks: 3}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.sessions.Claim(sidC, 1, upload.SessionMeta{Repository: r.repo.String(), User: user, Filename: "big.jpg", TotalChunks: 3}, epoch); err != nil {
		t.Fatal(err)
	}
	before, _ := r.sessions.Get(sidC)
	res, err := r.batch(user, part{"chunk_" + sidC + "_1_3", "big.jpg", "bbb"})
	if err != nil || len(res) != 1 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if x := res[0]; !x.Failed || !x.Retryable || x.Success || x.ContentHash != "" || x.SessionID != sidC || x.Filename != "big.jpg" {
		t.Errorf("result = %+v", x)
	}
	after, _ := r.sessions.Get(sidC)
	if after.State != before.State || len(after.Received) != 0 || after.BytesReceived != 0 {
		t.Errorf("session changed: %+v -> %+v", before, after)
	}
	if _, _, err := r.sessions.Claim(sidC, 1, upload.SessionMeta{Repository: r.repo.String(), User: user, Filename: "big.jpg", TotalChunks: 3}, epoch); !errors.Is(err, upload.ErrChunkClaimed) {
		t.Errorf("the other claim was released: %v", err)
	}
	settled(t, r)
	for name := range repofstest.Snapshot(t, r.fx.Dir) {
		if strings.Contains(name, "chunk-1") {
			t.Errorf("%s landed", name)
		}
	}
}

// The session id is read before the Repository is resolved or admitted.
func TestCreateSessionReadsTheSessionIDFirst(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	r.admit = func(id.ID) error { return storage.ErrRepositoryUploadLowSpace }
	_, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: "abc", Repository: "nope", User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 1, TotalChunks: 1})
	var re *ops.RepositoryError
	if !errors.Is(err, ops.ErrInvalidUpload) || errors.As(err, &re) {
		t.Errorf("err = %v", err)
	}
}

// Create does not wait for or fail with its manifest write: the writer is the
// manifest's (legacy: session_manager.go:145). The writer's Repository is busy
// here (it asks for no bytes, the request asks for the file's).
func TestCreateSessionDoesNotWaitForTheManifest(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	r.admitBytes = func(_ id.ID, bytes uint64) error {
		if bytes == 0 {
			return storage.ErrRepositoryBusy
		}
		return nil
	}
	snap, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidA, User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 9, TotalChunks: 1, Fingerprint: "fp"})
	if err != nil || snap.Status() != "pending" || snap.Fingerprint != "fp" {
		t.Fatalf("snap = %+v err = %v", snap, err)
	}
	settled(t, r)
	if _, ok := repofstest.Snapshot(t, r.fx.Dir)[".lumilio/work/uploads/"+sidA+"/session.json"]; ok {
		t.Error("a manifest was written by a busy writer")
	}
}

// The manifest of an implicit create is not waited for either: the writer
// refuses it busy, and the file is accepted.
func TestBatchImplicitCreateDoesNotWaitForTheManifest(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	var calls atomic.Int32
	r.admitBytes = func(_ id.ID, bytes uint64) error {
		// The request opens its target first; the writer's first operation is the
		// manifest of the implicit create.
		if bytes == 0 && calls.Add(1) == 2 {
			return storage.ErrRepositoryBusy
		}
		return nil
	}
	res, err := r.batch(ops.User(r.alice), part{"single_" + sidA, "one.jpg", "x"})
	if err != nil || len(res) != 1 || !res[0].Success {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}

// Sessions are keyed by the text the client sent; the directory and the
// manifest take the canonical form.
func TestSessionIDTextIsKeptAsSent(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	upper := strings.ToUpper(sidC)
	snap, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: upper, User: user, Filename: "big.jpg", TotalSize: 6, TotalChunks: 2})
	if err != nil || snap.ID != upper {
		t.Fatalf("snap = %+v err = %v", snap, err)
	}
	if p := r.reads.Progress(user, []string{upper}, false); len(p.Sessions) != 1 || p.Sessions[0].ID != upper {
		t.Errorf("progress by the text sent = %+v", p)
	}
	if p := r.reads.Progress(user, []string{sidC}, false); len(p.Sessions) != 0 {
		t.Errorf("progress by another spelling = %+v", p)
	}
	res, err := r.batch(user, part{"chunk_" + upper + "_0_2", "big.jpg", "aaa"})
	if err != nil || len(res) != 1 || !res[0].Success || res[0].SessionID != upper || res[0].Status == nil || *res[0].Status != "uploading" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	res, err = r.batch(user, part{"chunk_" + upper + "_1_2", "big.jpg", "bbb"})
	if err != nil || len(res) != 1 || !res[0].Success || res[0].SessionID != upper || res[0].ReceiptID == nil {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	settled(t, r)
}

func TestSessionIDOfTheManifestIsCanonical(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: strings.ToUpper(sidC), User: ops.User(r.alice), Filename: "big.jpg", TotalSize: 6, TotalChunks: 2}); err != nil {
		t.Fatal(err)
	}
	settled(t, r)
	got, ok := repofstest.Snapshot(t, r.fx.Dir)[".lumilio/work/uploads/"+sidC+"/session.json"]
	if !ok || !strings.Contains(got.Content, `"session_id":"`+sidC+`"`) {
		t.Errorf("manifest = %+v (%v)", got, ok)
	}
}

// A body that fails mid-stream leaves its partial file in quarantine, not
// removed (legacy: MoveStagingToFailed).
func TestUploadOneBodyFailureIsQuarantined(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	boom := errors.New("client went away")
	body := io.MultiReader(strings.NewReader("partial"), failing{boom})
	_, err := r.svc.UploadOne(r.rq(), ops.SingleIn{Filename: "cut.jpg", Size: 100, Body: body, User: r.alice})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	var quarantined, staged []string
	files := repofstest.Snapshot(t, r.fx.Dir)
	for name, n := range files {
		switch {
		case strings.HasPrefix(name, ".lumilio/quarantine/uploads/") && strings.HasSuffix(name, "/cut.jpg"):
			quarantined = append(quarantined, name)
			if n.Content != "partial" {
				t.Errorf("quarantined bytes = %q", n.Content)
			}
		case strings.HasPrefix(name, ".lumilio/work/uploads/") && strings.HasSuffix(name, "/cut.jpg"):
			staged = append(staged, name)
		}
	}
	if len(quarantined) != 1 || len(staged) != 0 {
		t.Errorf("quarantined %v staged %v", quarantined, staged)
	}
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

// lowSpace refuses an admission that asks for the file's bytes.
func lowSpace(_ id.ID, bytes uint64) error {
	if bytes > 0 {
		return storage.ErrRepositoryUploadLowSpace
	}
	return nil
}

// Verdicts that move nothing settle on a Repository too full for the file; the
// capacity is checked just before the move (legacy: materializer.go:170-172,
// 263-265).
func TestIngestVerdictsSettleOnALowSpaceRepository(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	session := id.Nth(4002)
	staged := ".lumilio/work/uploads/" + session.String() + "/notes.txt"
	r.fx.Write(t, staged, "text", 0o600)
	unsupported := r.enqueueRaw("notes.txt", "text/plain", staged, "text")
	gone := r.accept("gone.jpg", "x")
	if err := os.Remove(filepath.Join(r.fx.Dir, filepath.FromSlash(gone.staged))); err != nil {
		t.Fatal(err)
	}
	mover := r.accept("move.jpg", "bytes")
	r.admitBytes = lowSpace
	for name, c := range map[string]struct {
		a    accepted
		code string
	}{"unsupported": {unsupported, upload.FailUnsupportedMedia}, "missing source": {gone, upload.FailSourceMissing}} {
		if out := r.deliver(c.a); out != work.Done() {
			t.Errorf("%s: outcome = %+v", name, out)
		}
		if got := r.commit(c.a.commit); got.State != upload.StagingQuarantined || got.FailureCode != c.code {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// The move itself needs the room: the attempt is retried with the bytes in place.
	if out := r.deliver(mover); out == work.Done() {
		t.Errorf("the move was made: %+v", out)
	}
	if _, ok := repofstest.Snapshot(t, r.fx.Dir)[mover.staged]; !ok {
		t.Error("the staged bytes moved")
	}
	if c := r.commit(mover.commit); c.State == upload.StagingQuarantined || c.State == upload.StagingCompleted {
		t.Errorf("commit = %+v", c)
	}
	r.admitBytes = nil
	if out := r.deliver(mover); out != work.Done() {
		t.Errorf("outcome = %+v", out)
	}
}

// A staged file that changed while its content is in the Repository completes
// the commit (amendment 101) and the attempt ends there: no move, no mark on
// disk, no second verdict (repository-staging-commit committing x quarantine).
func TestIngestChangedStagingThatCompletesEndsTheAttempt(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	first := r.accept("a.jpg", "same bytes")
	r.deliver(first)
	second := r.accept("b.jpg", "same bytes")
	// Its target already holds its bytes, so a attempt that went on would mark it
	// on disk.
	if _, err := catalogtest.Write(r.t, r.d, uploadstore.StagingCommits{}.SetTarget(owner.System(), second.commit, "inbox/a.jpg")); err != nil {
		t.Fatal(err)
	}
	r.fx.Write(t, second.staged, "other bytes", 0o600)
	if out := r.deliver(second); out != work.Done() {
		t.Fatalf("outcome = %+v", out)
	}
	c1, c2 := r.commit(first.commit), r.commit(second.commit)
	if c2.State != upload.StagingCompleted || c2.Asset != c1.Asset || c2.FailureCode != "" {
		t.Errorf("commit = %+v", c2)
	}
	files := repofstest.Snapshot(t, r.fx.Dir)
	if _, ok := files["inbox/b.jpg"]; ok {
		t.Error("the changed bytes were moved into the inbox")
	}
	if _, ok := files[second.staged]; !ok {
		t.Error("the staged bytes are gone: work/ is the sweep's")
	}
	if rc := r.receiptState(second.receipt); rc.State != receipt.Completed {
		t.Errorf("receipt = %+v", rc)
	}
}

// A stored target that does not parse is no verdict of its own: the staged
// bytes are checked first, and the delivery is retried (legacy: materializer.go
// :177-180, 219-221, 379-381).
func TestIngestCorruptStoredTargetRetries(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("corrupt.jpg", "bytes")
	if _, err := catalogtest.Write(r.t, r.d, uploadstore.StagingCommits{}.SetTarget(owner.System(), a.commit, "../escape.jpg")); err != nil {
		t.Fatal(err)
	}
	out := r.deliver(a)
	if out == work.Done() || out == work.Snooze(5*time.Second) {
		t.Errorf("outcome = %+v", out)
	}
	if c := r.commit(a.commit); c.State == upload.StagingQuarantined || c.FailureCode != "" {
		t.Errorf("commit = %+v", c)
	}
	if _, ok := repofstest.Snapshot(t, r.fx.Dir)[a.staged]; !ok {
		t.Error("the staged bytes moved")
	}
	// Changed bytes win over the corrupt path.
	b := r.accept("corrupt2.jpg", "before")
	if _, err := catalogtest.Write(r.t, r.d, uploadstore.StagingCommits{}.SetTarget(owner.System(), b.commit, "../escape.jpg")); err != nil {
		t.Fatal(err)
	}
	r.fx.Write(t, b.staged, "after!", 0o600)
	r.deliver(b)
	if c := r.commit(b.commit); c.State != upload.StagingQuarantined || c.FailureCode != upload.FailStagingContentChange {
		t.Errorf("commit = %+v", c)
	}
}

// A sidecar already at the target, written for exactly these bytes, restores its
// facts when the entry is bound (legacy: storage/scan/known.go:62-69).
func TestIngestRestoresTheSidecarAtTheTarget(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("liked.jpg", "sidecar bytes")
	target, err := repofs.ParseMedia("inbox/liked.jpg")
	if err != nil {
		t.Fatal(err)
	}
	h := hashOf(t, r, a.staged)
	rating := 4
	if _, err := r.fx.Gen.Sidecars.WriteSidecar(r.fx.Repo, target, repofs.SidecarRecord{
		SidecarContent: repofs.SidecarContent{HashAlgorithm: repofs.HashAlgorithm, ContentHash: h, Size: int64(len("sidecar bytes"))},
		SidecarFacts:   repofs.SidecarFacts{Rating: &rating, Liked: true},
		UpdatedAt:      epoch,
	}); err != nil {
		t.Fatal(err)
	}
	if out := r.deliver(a); out != work.Done() {
		t.Fatalf("outcome = %+v", out)
	}
	asset := r.commit(a.commit).Asset
	rated, err := catalogtest.Read(t, r.d, browsestore.Browse{}.Rated(owner.Of(r.alice), 4, 10, 0))
	if err != nil || len(rated) != 1 || rated[0].ID != asset || !rated[0].Liked {
		t.Errorf("rated = %+v err = %v", rated, err)
	}
}
