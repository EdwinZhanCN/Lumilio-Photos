package ops_test

import (
	"io"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
)

// A receipt is shown to its owner only, in the order asked; an unknown one and
// another user's are left out (scenario upload-owner-scope).
func TestOperationsAreTheOwnersOnly(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("a.jpg", "a")
	dl := wait.ReadSnapshot.Start(r.clk)
	ghost := id.Nth(5555)
	mine, err := r.reads.Operations(nil, dl, r.alice, []id.ID{ghost, a.receipt})
	if err != nil || len(mine) != 1 || mine[0].ReceiptID != a.receipt.String() || mine[0].Status != upload.StatusPending {
		t.Errorf("alice = %+v err = %v", mine, err)
	}
	theirs, err := r.reads.Operations(nil, dl, r.bob, []id.ID{a.receipt})
	if err != nil || len(theirs) != 0 {
		t.Errorf("bob = %+v err = %v", theirs, err)
	}
}

// The progress read is data to data: it needs no catalog.
func TestProgressReadHoldsNoCatalog(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidA, User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 40, TotalChunks: 4}); err != nil {
		t.Fatal(err)
	}
	p := r.reads.Progress(ops.User(r.alice), nil, true)
	if len(p.Sessions) != 1 || p.Active != 1 || p.Sessions[0].Progress() != 0 || p.Sessions[0].TotalSize != 40 {
		t.Errorf("progress = %+v", p)
	}
	if cfg := r.reads.Config(); cfg.ChunkSize <= 0 || cfg.MaxConcurrent <= 0 {
		t.Errorf("config = %+v", cfg)
	}
}

// A manifest operation older than one the writer settled for the id is not
// applied: a late write neither rolls a manifest back nor writes back the
// manifest of an ended session (amendment 111).
func TestManifestWriterOrdersByRevision(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	created := mustResumeOn(t, r)
	ended, err := r.sessions.Settle(sidA, upload.SessionOnSingleComplete, r.clk.Now())
	if err != nil || ended == nil || created.Op.Revision >= ended.Revision {
		t.Fatalf("revisions %d %d", created.Op.Revision, ended.Revision)
	}
	// The removal is queued first and the older write after it.
	if err := r.svc.Persist(r.rq(), ended); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Persist(r.rq(), created.Op); err != nil {
		t.Fatal(err)
	}
	files := repofstest.Snapshot(t, r.fx.Dir)
	for name := range files {
		if name == ".lumilio/work/uploads/"+sidA+"/session.json" {
			t.Error("a late write wrote the manifest of an ended session back")
		}
	}
}

func mustResumeOn(t *testing.T, r *rig) ops.Resumed {
	t.Helper()
	got, err := r.sessions.Resume(ops.ResumeIn{
		Request: upload.SessionRequest{Repository: r.repo.String(), User: ops.User(r.alice), Filename: "a.jpg", TotalChunks: 1},
		ID:      sidA, Now: r.clk.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A precheck reports a candidate for a content hash the Repository records, in
// request order, with the file name and the Asset; a quick fingerprint of an
// unknown version never matches, and a size that is another is no match.
func TestPrecheckFindsKnownContent(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	a := r.accept("known.jpg", "known bytes")
	r.deliver(a)
	c := r.commit(a.commit)
	other := "00000000000000000000000000000000000000000000000000000000000000ff"
	v1 := compose.QuickFingerprintVersion
	bad := "other-version"
	files := []compose.File{
		{Hash: other, Size: 1},
		{Hash: c.FullHash, Size: c.FileSize},
		{Hash: c.FullHash, Size: c.FileSize + 1},
		{Hash: c.FullHash, Size: c.FileSize, IsQuick: true, FingerprintVersion: &bad},
		{Hash: c.FullHash, Size: c.FileSize, IsQuick: true, FingerprintVersion: &v1},
	}
	got, err := r.svc.Precheck(r.rq(), owner.Of(r.alice), "", files)
	if err != nil || len(got.Matches) != 5 {
		t.Fatalf("got = %+v err = %v", got, err)
	}
	// Matches[4] is nil: a file at or under QuickThreshold records no quick
	// fingerprint, so its row has none for a quick precheck to match
	// (amendment 469; see TestPrecheckMatchesTheQuickFingerprintOfALargeFile).
	if got.Matches[0] != nil || got.Matches[2] != nil || got.Matches[3] != nil || got.Matches[4] != nil {
		t.Errorf("matches = %+v", got.Matches)
	}
	if m := got.Matches[1]; m == nil || m.AssetID != c.Asset.String() || m.Filename != "known.jpg" {
		t.Errorf("match = %+v, asset %s", m, c.Asset)
	}
	// The scope is passed through: alice's content is no candidate for bob
	// (DESIGN 6.3, amendment 571, B-571a).
	got, err = r.svc.Precheck(r.rq(), owner.Of(r.bob), "", files)
	if err != nil || len(got.Matches) != 5 {
		t.Fatalf("bob: got = %+v err = %v", got, err)
	}
	for i, m := range got.Matches {
		if m != nil {
			t.Errorf("bob: match %d = %+v", i, m)
		}
	}
}

// zeros is a reader of n zero bytes, so a file over the quick threshold is
// uploaded without holding it in memory.
type zeros struct{ left int64 }

func (z *zeros) Read(p []byte) (int, error) {
	if z.left <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > z.left {
		n = z.left
	}
	clear(p[:n])
	z.left -= n
	return int(n), nil
}

// A file over repofs.QuickThreshold records its quick fingerprint and version
// on the staging commit, and the Asset it binds carries them: a quick precheck
// of the row's pair matches it (amendment 469; legacy: service.go:247-249).
func TestPrecheckMatchesTheQuickFingerprintOfALargeFile(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	size := repofs.QuickThreshold + 1
	out, err := r.svc.UploadOne(r.rq(), ops.SingleIn{Filename: "big.jpg", Size: size, Body: &zeros{left: size}, User: r.alice})
	if err != nil {
		t.Fatal(err)
	}
	rc, _, err := catalogGet(r, out.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	cid := mustParse(t, rc.Subject)
	c := r.commit(cid)
	if c.QuickFingerprint == "" || c.QuickFingerprintVersion != repofs.QuickFingerprintVersion {
		t.Fatalf("row pair = %q, %q", c.QuickFingerprint, c.QuickFingerprintVersion)
	}
	r.deliver(accepted{receipt: out.Receipt, commit: c.ID, staged: c.StagingPath})
	c = r.commit(cid)
	v1 := compose.QuickFingerprintVersion
	got, err := r.svc.Precheck(r.rq(), owner.Of(r.alice), "", []compose.File{
		{Hash: c.QuickFingerprint, Size: c.FileSize, IsQuick: true, FingerprintVersion: &v1},
	})
	if err != nil || len(got.Matches) != 1 {
		t.Fatalf("got = %+v err = %v", got, err)
	}
	if m := got.Matches[0]; m == nil || m.AssetID != c.Asset.String() {
		t.Errorf("match = %+v, asset %s", m, c.Asset)
	}
}

// The precheck and the upload name one fingerprint version.
func TestQuickFingerprintVersionsAgree(t *testing.T) {
	if compose.QuickFingerprintVersion != repofs.QuickFingerprintVersion {
		t.Errorf("compose %q, repofs %q", compose.QuickFingerprintVersion, repofs.QuickFingerprintVersion)
	}
}
