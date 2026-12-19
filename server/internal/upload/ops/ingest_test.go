package ops_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
	uploadstore "lumilio.dev/server/internal/upload/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// accepted is an upload taken through the single route.
type accepted struct {
	receipt, commit id.ID
	staged          string
}

func (r *rig) accept(name, data string) accepted {
	r.t.Helper()
	out, err := r.svc.UploadOne(r.rq(), ops.SingleIn{Filename: name, Size: int64(len(data)), Body: strings.NewReader(data), User: r.alice})
	if err != nil {
		r.t.Fatal(err)
	}
	rc, _, err := catalogGet(r, out.Receipt)
	if err != nil {
		r.t.Fatal(err)
	}
	c := r.commit(mustParse(r.t, rc.Subject))
	return accepted{receipt: out.Receipt, commit: c.ID, staged: c.StagingPath}
}

func (r *rig) commit(cid id.ID) upload.StagingCommit {
	r.t.Helper()
	c, err := catalogtest.Read(r.t, r.d, uploadstore.StagingCommits{}.Get(owner.System(), cid))
	if err != nil || c == nil {
		r.t.Fatalf("commit %s: %v %v", cid, c, err)
	}
	return *c
}

// deliver runs the ingest delivery of an accepted upload as the dispatcher does.
func (r *rig) deliver(a accepted) work.Outcome {
	r.t.Helper()
	return r.svc.IngestRegistration().Handler(wait.DeliveryIngest.Start(r.clk), work.Delivery{Kind: ops.KindIngest, Key: ops.IngestKey(a.receipt, a.commit)})
}

func (r *rig) receiptState(rid id.ID) receipt.Receipt {
	r.t.Helper()
	rc, _, err := catalogGet(r, rid)
	if err != nil {
		r.t.Fatal(err)
	}
	return rc
}

// The ingest delivery moves the staged bytes to the inbox, binds the entry and
// the Asset in one transaction that completes the commit, and settles the
// receipt completed.
func TestIngestMaterializesTheStagedFile(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("photo.jpg", "bytes of a photo")
	plan, err := catalogtest.Read(r.t, r.d, compose.PendingIngest(10))
	if err != nil || len(plan.Due) != 1 || plan.Due[0].Kind != ops.KindIngest || plan.Due[0].Key != ops.IngestKey(a.receipt, a.commit) || plan.Due[0].Priority != states.Interactive {
		t.Fatalf("plan = %+v err = %v", plan, err)
	}
	if out := r.deliver(a); out != work.Done() {
		t.Fatalf("outcome = %+v", out)
	}
	c := r.commit(a.commit)
	if c.State != upload.StagingCompleted || c.Asset.IsZero() || c.Entry.IsZero() || c.TargetPath != "inbox/photo.jpg" {
		t.Errorf("commit = %+v", c)
	}
	if rc := r.receiptState(a.receipt); rc.State != receipt.Completed {
		t.Errorf("receipt = %+v", rc)
	}
	files := repofstest.Snapshot(t, r.fx.Dir)
	if n, ok := files["inbox/photo.jpg"]; !ok || n.Content != "bytes of a photo" {
		t.Errorf("inbox/photo.jpg = %+v (%v)", n, ok)
	}
	if _, ok := files[a.staged]; ok {
		t.Error("the staged file stays")
	}
	if _, ok := files[filepath.Dir(a.staged)]; ok {
		t.Error("the staging directory stays")
	}
	if plan, _ := catalogtest.Read(r.t, r.d, compose.PendingIngest(10)); len(plan.Due) != 0 {
		t.Errorf("a settled receipt is still derived: %+v", plan)
	}
	// The status of the receipt is pending until the asset is listed: the first
	// analyze has not run.
	ops, err := r.reads.Operations(nil, wait.ReadSnapshot.Start(r.clk), r.alice, []id.ID{a.receipt})
	if err != nil || len(ops) != 1 || ops[0].Status != upload.StatusPending || ops[0].Filename != "photo.jpg" {
		t.Errorf("operations = %+v err = %v", ops, err)
	}
	// A delivery that runs again after the receipt settled changes nothing.
	if out := r.deliver(a); out != work.Done() {
		t.Errorf("second delivery = %+v", out)
	}
}

// The same bytes under the same name take the next free name and bind to the
// same Asset; other bytes under that name take one of their own.
func TestIngestDuplicates(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	first := r.accept("same.jpg", "one")
	r.deliver(first)
	again := r.accept("same.jpg", "one")
	other := r.accept("same.jpg", "two")
	if out := r.deliver(again); out != work.Done() {
		t.Fatalf("again = %+v", out)
	}
	if out := r.deliver(other); out != work.Done() {
		t.Fatalf("other = %+v", out)
	}
	c1, c2, c3 := r.commit(first.commit), r.commit(again.commit), r.commit(other.commit)
	if c1.Asset != c2.Asset || c1.Asset == c3.Asset {
		t.Errorf("assets %s %s %s", c1.Asset, c2.Asset, c3.Asset)
	}
	// The old server renamed the second copy as well: the name is taken.
	if c1.TargetPath != "inbox/same.jpg" || c2.TargetPath != "inbox/same (1).jpg" || c3.TargetPath != "inbox/same (2).jpg" {
		t.Errorf("targets %q %q %q", c1.TargetPath, c2.TargetPath, c3.TargetPath)
	}
	files := repofstest.Snapshot(t, r.fx.Dir)
	if files["inbox/same.jpg"].Content != "one" || files["inbox/same (1).jpg"].Content != "one" || files[c3.TargetPath].Content != "two" {
		t.Errorf("inbox = %v", repofstest.Names(files))
	}
	for _, a := range []accepted{first, again, other} {
		if _, ok := files[a.staged]; ok {
			t.Errorf("%s stays staged", a.staged)
		}
	}
}

// Under the date strategy the target is a folder of the commit's month.
func TestIngestPlacesByTheRepositoryStrategy(t *testing.T) {
	r := newRig(t, repofs.StrategyDate)
	a := r.accept("dated.jpg", "d")
	r.deliver(a)
	if c := r.commit(a.commit); c.TargetPath != "inbox/2026/03/dated.jpg" {
		t.Errorf("target = %q", c.TargetPath)
	}
}

// A file the media rules refuse is quarantined with its durable code and the
// receipt fails with it; a second delivery settles nothing more.
func TestIngestQuarantinesAnUnsupportedFile(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	session := id.Nth(4001)
	staged := ".lumilio/work/uploads/" + session.String() + "/notes.txt"
	r.fx.Write(t, staged, "text", 0o600)
	a := r.enqueueRaw("notes.txt", "text/plain", staged, "text")
	if out := r.deliver(a); out != work.Done() {
		t.Fatalf("outcome = %+v", out)
	}
	c := r.commit(a.commit)
	if c.State != upload.StagingQuarantined || c.FailureCode != upload.FailUnsupportedMedia || !strings.HasPrefix(c.StagingPath, ".lumilio/quarantine/uploads/"+session.String()+"/") {
		t.Errorf("commit = %+v", c)
	}
	if rc := r.receiptState(a.receipt); rc.State != receipt.Failed || rc.TerminalError != upload.FailUnsupportedMedia {
		t.Errorf("receipt = %+v", rc)
	}
	files := repofstest.Snapshot(t, r.fx.Dir)
	if _, ok := files[c.StagingPath]; !ok {
		t.Errorf("quarantined bytes are not at %s", c.StagingPath)
	}
	if _, ok := files[staged]; ok {
		t.Error("the staged file stays")
	}
	if out := r.deliver(a); out != work.Done() {
		t.Errorf("second delivery = %+v", out)
	}
	ops, _ := r.reads.Operations(nil, wait.ReadSnapshot.Start(r.clk), r.alice, []id.ID{a.receipt})
	if len(ops) != 1 || ops[0].Status != upload.StatusFailed {
		t.Errorf("operations = %+v", ops)
	}
}

// The verdicts of a staged file that is gone or is not the bytes recorded.
func TestIngestQuarantineCodes(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	gone := r.accept("gone.jpg", "x")
	if err := os.Remove(filepath.Join(r.fx.Dir, filepath.FromSlash(gone.staged))); err != nil {
		t.Fatal(err)
	}
	changed := r.accept("changed.jpg", "before")
	r.fx.Write(t, changed.staged, "after!", 0o600)
	for name, c := range map[string]struct {
		a    accepted
		code string
	}{"missing": {gone, upload.FailSourceMissing}, "changed": {changed, upload.FailStagingContentChange}} {
		r.deliver(c.a)
		if got := r.commit(c.a.commit); got.State != upload.StagingQuarantined || got.FailureCode != c.code {
			t.Errorf("%s: %+v", name, got)
		}
		if rc := r.receiptState(c.a.receipt); rc.State != receipt.Failed || rc.TerminalError != c.code {
			t.Errorf("%s: receipt %+v", name, rc)
		}
	}
}

// A missing staged file whose content is already in the Repository is not a
// failure: the commit completes with the recorded entry (amendment 101).
func TestIngestCompletesWithTheRecordedEntryInsteadOfQuarantine(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	first := r.accept("a.jpg", "same bytes")
	r.deliver(first)
	second := r.accept("b.jpg", "same bytes")
	if err := os.Remove(filepath.Join(r.fx.Dir, filepath.FromSlash(second.staged))); err != nil {
		t.Fatal(err)
	}
	if out := r.deliver(second); out != work.Done() {
		t.Fatalf("outcome = %+v", out)
	}
	c1, c2 := r.commit(first.commit), r.commit(second.commit)
	if c2.State != upload.StagingCompleted || c2.Asset != c1.Asset || c2.Entry != c1.Entry {
		t.Errorf("commit = %+v, first %+v", c2, c1)
	}
	if rc := r.receiptState(second.receipt); rc.State != receipt.Completed {
		t.Errorf("receipt = %+v", rc)
	}
}

// A Repository under a barrier snoozes the delivery and spends no attempt; the
// commit is claimed and the staged bytes are untouched.
func TestIngestSnoozesWhileTheRepositoryIsBusy(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("busy.jpg", "x")
	r.admit = func(id.ID) error { return storage.ErrRepositoryBusy }
	if out := r.deliver(a); out != work.Snooze(5*time.Second) {
		t.Errorf("outcome = %+v", out)
	}
	if c := r.commit(a.commit); c.State != upload.StagingCommitting {
		t.Errorf("commit = %+v", c)
	}
	if _, ok := repofstest.Snapshot(t, r.fx.Dir)[a.staged]; !ok {
		t.Error("the staged bytes moved")
	}
	r.admit = nil
	if out := r.deliver(a); out != work.Done() {
		t.Errorf("outcome = %+v", out)
	}
}

// A commit whose row went with its Repository settles its receipt failed with
// `commit_missing` (operation-receipt E8, amendment 103); a delivery whose
// receipt names another commit settles nothing and is retried.
func TestIngestOfAMissingCommit(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	ghost, rid := id.Nth(9999), id.Nth(9998)
	if _, err := catalogtest.Write(r.t, r.d, receiptstore.Receipts{}.Create(rid, receipt.KindIngest, ghost.String())); err != nil {
		t.Fatal(err)
	}
	if out := r.deliver(accepted{receipt: rid, commit: ghost}); out != work.Done() {
		t.Fatalf("outcome = %+v", out)
	}
	if rc := r.receiptState(rid); rc.State != receipt.Failed || rc.TerminalError != receipt.CodeCommitMissing {
		t.Errorf("receipt = %+v", rc)
	}
	a := r.accept("x.jpg", "x")
	if out := r.deliver(accepted{receipt: a.receipt, commit: ghost}); out == work.Done() {
		t.Errorf("a receipt of another commit was settled: %+v", out)
	}
	if rc := r.receiptState(a.receipt); rc.State != receipt.Pending {
		t.Errorf("receipt = %+v", rc)
	}
}

// enqueueRaw writes a staging commit and its receipt as an upload does, for a
// file name the single route would refuse.
func (r *rig) enqueueRaw(name, mime, staged, data string) accepted {
	r.t.Helper()
	hash := hashOf(r.t, r, staged)
	created, err := catalogtest.Write(r.t, r.d, uploadstore.StagingCommits{}.Enqueue(owner.Of(r.alice), uploadstore.New{
		Repository: r.repo, Owner: r.alice, SourceKind: upload.SourceUpload, StagingPath: staged,
		OriginalFilename: name, MimeType: mime, FullHash: hash, FileSize: int64(len(data)),
	}))
	if err != nil {
		r.t.Fatal(err)
	}
	return accepted{receipt: created.Receipt, commit: created.Commit, staged: staged}
}

func hashOf(t *testing.T, r *rig, staged string) string {
	t.Helper()
	p, err := repofs.ParseStaged(staged)
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.fx.Scan.Hash(r.fx.Repo, p)
	if err != nil {
		t.Fatal(err)
	}
	return h.Hash
}
