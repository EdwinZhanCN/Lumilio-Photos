package ops_test

import (
	"bytes"
	"errors"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
)

const (
	sidA = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa"
	sidB = "bbbbbbbb-2222-4222-8222-bbbbbbbbbbbb"
	sidC = "cccccccc-3333-4333-8333-cccccccccccc"
)

func (r *rig) batch(user string, parts ...part) ([]ops.BatchResult, error) {
	return r.svc.Batch(r.rq(), ops.BatchRequest{User: user, Parts: form(r.t, parts...)})
}

// Two single files in one request are two sessions, each accepted with a
// receipt; the session manifest is gone and the staged file stays for the
// ingest.
func TestBatchSingleFiles(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	res, err := r.batch(ops.User(r.alice), part{"single_" + sidA, "one.jpg", "first"}, part{"single_" + sidB, "two.png", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("results = %+v", res)
	}
	for i, want := range []string{"one.jpg", "two.png"} {
		x := res[i]
		if !x.Success || x.Failed || x.Filename != want || x.ReceiptID == nil || x.Status == nil || *x.Status != "processing" ||
			x.Size == nil || x.ContentHash == "" || x.Message == nil || !strings.Contains(*x.Message, "repository 'Primary'") {
			t.Errorf("result %d = %+v", i, x)
		}
	}
	// The manifest write and the removal are the writer's: wait for both.
	settled(t, r)
	snap := repofstest.Snapshot(t, r.fx.Dir)
	if _, ok := snap[".lumilio/work/uploads/"+sidA+"/session.json"]; ok {
		t.Error("the manifest of an ended session stays")
	}
	if _, ok := snap[".lumilio/work/uploads/"+sidA+"/one.jpg"]; !ok {
		t.Error("the staged file is gone")
	}
	if p := r.reads.Progress(ops.User(r.alice), nil, true); len(p.Sessions) != 0 || p.Active != 0 {
		t.Errorf("progress = %+v", p)
	}
}

func TestBatchRefusals(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	cases := []struct {
		name  string
		parts []part
	}{
		{"no parts", []part{{"repository_id", "", ""}}},
		{"field is not a session", []part{{"photo", "a.jpg", "x"}}},
		{"non-uuid session", []part{{"single_abc", "a.jpg", "x"}}},
		{"chunk beyond total", []part{{"chunk_" + sidA + "_3_3", "a.jpg", "x"}}},
		{"chunk index not a number", []part{{"chunk_" + sidA + "_x_3", "a.jpg", "x"}}},
		{"chunk before its session", []part{{"chunk_" + sidA + "_0_2", "a.jpg", "x"}}},
		{"malformed repository field", []part{{"repository_id", "", "nope"}, {"single_" + sidA, "a.jpg", "x"}}},
	}
	for _, c := range cases {
		if _, err := r.batch(user, c.parts...); err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
	var re *ops.RepositoryError
	if _, err := r.batch(user, part{"repository_id", "", id1()}, part{"single_" + sidA, "a.jpg", "x"}); !errors.As(err, &re) || !errors.Is(err, ops.ErrRepositoryNotFound) {
		t.Errorf("unknown repository: %v", err)
	}
}

func id1() string { return "11111111-2222-4333-8444-555555555555" }

// An unsupported single file is a failed result, not an error, and its staged
// session is quarantined whole.
func TestBatchUnsupportedSingleIsAFailedResult(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	res, err := r.batch(ops.User(r.alice), part{"single_" + sidA, "note.txt", "text"})
	if err != nil || len(res) != 1 || !res[0].Failed || res[0].Retryable || res[0].Success || res[0].ContentHash != "" || res[0].SessionID != sidA {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	settled(t, r)
	snap := repofstest.Snapshot(t, r.fx.Dir)
	_, q := snap[".lumilio/quarantine/uploads/"+sidA+"/note.txt"]
	_, w := snap[".lumilio/work/uploads/"+sidA+"/note.txt"]
	if !q || w {
		t.Errorf("quarantined %v staged %v", q, w)
	}
}

// A batch or a session whose owner text names no user ("anonymous", the old
// server's text for nobody, "0", a negative id, or none) is refused ErrNoOwner
// first: no part of the body is read, no Repository resolved or admitted, no
// session created and nothing staged or quarantined (DESIGN 9.2, amendment 571,
// B-566b).
func TestBatchAndCreateSessionWithNoOwnerAreRefusedFirst(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	admitted := 0
	r.admit = func(id.ID) error { admitted++; return nil }
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("single_"+sidA, "anon.jpg")
	_, _ = fw.Write([]byte("x"))
	_ = w.Close()
	for _, user := range []string{"anonymous", "0", "-1", "", "alice"} {
		body := &countingReader{r: bytes.NewReader(buf.Bytes())}
		_, err := r.svc.Batch(r.rq(), ops.BatchRequest{User: user, Parts: multipart.NewReader(body, w.Boundary())})
		if !errors.Is(err, ops.ErrNoOwner) {
			t.Errorf("batch %q: err = %v", user, err)
		}
		if body.n != 0 {
			t.Errorf("batch %q: read %d bytes of the body", user, body.n)
		}
		// A session id that is no UUID is not parsed first either.
		for _, sid := range []string{sidA, "not-a-uuid"} {
			_, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sid, User: user, Filename: "anon.jpg", TotalSize: 2, TotalChunks: 2})
			if !errors.Is(err, ops.ErrNoOwner) {
				t.Errorf("create %q %q: err = %v", user, sid, err)
			}
		}
	}
	if admitted != 0 {
		t.Errorf("%d admissions asked", admitted)
	}
	untouched(t, r)
}

// A session restored from a manifest the old server wrote under "anonymous"
// (contract/repository-format.md, work/uploads/<session>/session.json) still
// names no user, so its completion is refused and its staged session
// quarantined, as the old server's was (DESIGN 9.2, amendment 571; legacy:
// server/internal/ingest/upload/service.go:263-273, :676-680). No request of
// this server makes such a session (Batch refuses its owner text first), so
// the completion is reached through Complete.
func TestARestoredAnonymousSessionIsQuarantinedAtCompletion(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	restored, err := r.sessions.Resume(ops.ResumeIn{
		Request: upload.SessionRequest{Repository: r.repo.String(), User: "anonymous", Filename: "old.jpg", TotalChunks: 1},
		ID:      sidA, Implicit: true,
		Manifest: &upload.ManifestFacts{Repository: r.repo.String(), User: "anonymous", Filename: "old.jpg", TotalChunks: 1, Status: "uploading"},
		Kept:     []int{0}, Sizes: map[int]int64{0: 3}, Now: epoch,
	})
	if err != nil || restored.Kind != upload.ResumeRestore || restored.Session.User != "anonymous" {
		t.Fatalf("restore: %+v %v", restored, err)
	}
	r.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/old.jpg", "old", 0o600)
	if _, err := r.svc.Complete(r.rq(), restored.Session, mustParse(t, sidA), "old.jpg"); err == nil {
		t.Fatal("a session that names no user was completed")
	}
	snap := repofstest.Snapshot(t, r.fx.Dir)
	if _, q := snap[".lumilio/quarantine/uploads/"+sidA+"/old.jpg"]; !q {
		t.Errorf("not quarantined: %v", snap)
	}
	if _, w := snap[".lumilio/work/uploads/"+sidA+"/old.jpg"]; w {
		t.Error("still staged")
	}
	if pending, err := catalogtest.Read(t, r.d, compose.PendingPaths(r.repo)); err != nil || len(pending) != 0 {
		t.Errorf("staging commits %v %v", pending, err)
	}
}

// A chunked file: the session is created, the chunks arrive out of order in two
// requests, the one that completes it merges them into one staged file and
// accepts it; a resend of a chunk is skipped.
func TestBatchChunkedUpload(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	snap, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidC, User: user, Filename: "big.jpg", TotalSize: 9, TotalChunks: 3})
	if err != nil || snap.Status() != "pending" || snap.ID != sidC || len(snap.Received) != 0 {
		t.Fatalf("session = %+v err = %v", snap, err)
	}
	res, err := r.batch(user, part{"chunk_" + sidC + "_2_3", "big.jpg", "ccc"}, part{"chunk_" + sidC + "_0_3", "big.jpg", "aaa"})
	if err != nil || len(res) != 1 || !res[0].Success || res[0].Status == nil || *res[0].Status != "uploading" ||
		res[0].Message == nil || *res[0].Message != "Upload in progress: 66.7% complete" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	p := r.reads.Progress(user, []string{sidC}, false)
	if len(p.Sessions) != 1 || p.Sessions[0].Status() != "uploading" || len(p.Sessions[0].Received) != 2 || p.Sessions[0].BytesReceived != 6 {
		t.Fatalf("progress = %+v", p)
	}
	// Another user sees nothing of it.
	if p := r.reads.Progress(ops.User(r.bob), []string{sidC}, false); len(p.Sessions) != 0 || p.Active != 1 {
		t.Errorf("bob's progress = %+v", p)
	}
	res, err = r.batch(user, part{"chunk_" + sidC + "_0_3", "big.jpg", "zzz"}, part{"chunk_" + sidC + "_1_3", "big.jpg", "bbb"})
	if err != nil || len(res) != 1 || !res[0].Success || res[0].ReceiptID == nil || res[0].Size == nil || *res[0].Size != 9 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	// The merged file is staged in a session of its own, with the three chunks in order.
	settled(t, r)
	var merged string
	files := repofstest.Snapshot(t, r.fx.Dir)
	for name, n := range files {
		if strings.HasPrefix(name, ".lumilio/work/uploads/") && strings.HasSuffix(name, "/big.jpg") && n.Content == "aaabbbccc" {
			merged = name
		}
	}
	if _, chunk := files[".lumilio/work/uploads/"+sidC+"/chunk-0"]; merged == "" || chunk {
		t.Errorf("merged %q, chunks left %v", merged, chunk)
	}
	if _, dir := files[".lumilio/work/uploads/"+sidC]; dir {
		t.Error("the directory of the ended session stays")
	}
	if r.reads.Progress(user, nil, true).Active != 0 {
		t.Error("the session is still live")
	}
}

// A chunk of a session that is not created is refused as the request, a part of
// another user's session as a mismatch.
func TestBatchSessionMismatches(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidC, User: ops.User(r.alice), Filename: "multi.jpg", TotalSize: 10, TotalChunks: 2}); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]part{
		"another file name": {"chunk_" + sidC + "_0_2", "other.jpg", "x"},
		"another total":     {"chunk_" + sidC + "_0_3", "multi.jpg", "x"},
	} {
		if _, err := r.batch(ops.User(r.alice), p); !errors.Is(err, ops.ErrInvalidUpload) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.batch(ops.User(r.bob), part{"chunk_" + sidC + "_0_2", "multi.jpg", "x"}); !errors.Is(err, ops.ErrInvalidUpload) {
		t.Errorf("another user's chunk: %v", err)
	}
}

// A restart forgets the sessions; the manifest on disk restores a session whose
// chunks are still there, and a chunk whose file has another size is dropped.
func TestCreateSessionRestoresFromTheManifest(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidC, User: user, Filename: "big.jpg", TotalSize: 9, TotalChunks: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.batch(user, part{"chunk_" + sidC + "_0_3", "big.jpg", "aaa"}, part{"chunk_" + sidC + "_1_3", "big.jpg", "bbb"}); err != nil {
		t.Fatal(err)
	}
	// The generation ends: its memory goes, the disk stays. A chunk file is cut short.
	settled(t, r)
	r.sessions = nil
	r2 := rebootService(r)
	r.fx.Write(t, ".lumilio/work/uploads/"+sidC+"/chunk-1", "b", 0o600)
	snap, err := r2.svc.CreateSession(r2.rq(), ops.CreateIn{ID: sidC, User: user, Filename: "big.jpg", TotalSize: 9, TotalChunks: 3})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status() != "uploading" || len(snap.Received) != 1 || snap.Received[0] != 0 || snap.BytesReceived != 3 {
		t.Errorf("restored = %+v", snap)
	}
	settled(t, r2) // its manifest write is the writer's: one writer runs at a time
	// Another user's request for the same id does not restore: a fresh session.
	r3 := rebootService(r)
	snap, err = r3.svc.CreateSession(r3.rq(), ops.CreateIn{ID: sidC, User: ops.User(r.bob), Filename: "big.jpg", TotalSize: 9, TotalChunks: 3})
	if err != nil || snap.Status() != "pending" || len(snap.Received) != 0 {
		t.Errorf("fresh = %+v err = %v", snap, err)
	}
}

func TestCreateSessionRefusals(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: "abc", User: user, Filename: "a.jpg", TotalSize: 1, TotalChunks: 1}); !errors.Is(err, ops.ErrInvalidUpload) {
		t.Errorf("session id: %v", err)
	}
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{Repository: "nope", User: user, Filename: "a.jpg", TotalSize: 1, TotalChunks: 1}); !errors.Is(err, ops.ErrInvalidRepositoryID) {
		t.Errorf("repository: %v", err)
	}
	// A path in the file name is its base.
	snap, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidA, User: user, Filename: `..\..\etc/x.jpg`, TotalSize: 10, TotalChunks: 1})
	if err != nil || snap.Filename != "x.jpg" {
		t.Errorf("snap = %+v err = %v", snap, err)
	}
}

// The staging sweep removes a directory idle past upload.StagingMaxAge that no
// session and no pending commit names, and the id has ended for the generation.
func TestSweepRemovesAnIdleDirectoryAndRecordsTheEnd(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	r.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/old.jpg", "x", 0o600)
	old := epoch.Add(-2 * upload.StagingMaxAge)
	if err := os.Chtimes(filepath.Join(r.fx.Dir, ".lumilio/work/uploads/"+sidA+"/old.jpg"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Sweep(wait.Quiesce.Start(r.clk)); err != nil {
		t.Fatal(err)
	}
	if _, ok := repofstest.Snapshot(t, r.fx.Dir)[".lumilio/work/uploads/"+sidA+"/old.jpg"]; ok {
		t.Error("the idle directory stays")
	}
	// The sweep removed it, so the id ended in this generation: even a manifest
	// and a chunk that match the request, found on disk again, are not restored
	// (amendment 114, 113): a create makes a fresh session.
	m, err := repofs.UploadManifest{
		SessionID: sidA, Filename: "a.jpg", TotalSize: 2, TotalChunks: 2, RepositoryID: r.repo.String(), UserID: ops.User(r.alice),
		Status: "uploading", ReceivedChunks: []int{0}, ChunkSizes: map[int]int64{0: 1}, BytesReceived: 1, CreatedAt: epoch, LastActivity: epoch,
	}.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	r.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/session.json", string(m), 0o600)
	r.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/chunk-0", "x", 0o600)
	snap, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidA, User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2})
	if err != nil || snap.Status() != "pending" || len(snap.Received) != 0 {
		t.Errorf("snap = %+v err = %v", snap, err)
	}
	settled(t, r)
	// A id the sweep did not end restores from the same files.
	other := ops.CreateIn{ID: sidB, User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2}
	m2, _ := repofs.UploadManifest{
		SessionID: sidB, Filename: "a.jpg", TotalSize: 2, TotalChunks: 2, RepositoryID: r.repo.String(), UserID: ops.User(r.alice),
		Status: "uploading", ReceivedChunks: []int{0}, ChunkSizes: map[int]int64{0: 1}, BytesReceived: 1, CreatedAt: epoch, LastActivity: epoch,
	}.Marshal()
	r.fx.Write(t, ".lumilio/work/uploads/"+sidB+"/session.json", string(m2), 0o600)
	r.fx.Write(t, ".lumilio/work/uploads/"+sidB+"/chunk-0", "x", 0o600)
	if snap, err := r.svc.CreateSession(r.rq(), other); err != nil || snap.Status() != "uploading" || len(snap.Received) != 1 {
		t.Errorf("control = %+v err = %v", snap, err)
	}
}

// setRepository puts the rig's Repository row in a state for the operations.
func setRepository(r *rig, reach storage.ReachState, activity storage.ActivityState) {
	r.cat.view = func(row storagestore.Repo) storagestore.Repo {
		row.Reachability, row.Activity = reach, activity
		return row
	}
}

// Cleanup needs no admission (amendment 470; legacy: OpenContext checks only
// reachability): an expired session's directory and a swept idle one are
// removed from a Repository paused manually and from one with live low space,
// and nothing is removed from an offline one.
func TestCleanupRemovesWithoutAdmission(t *testing.T) {
	const dir = ".lumilio/work/uploads/" + sidA
	cases := []struct {
		name     string
		reach    storage.ReachState
		act      storage.ActivityState
		lowSpace bool
		removed  bool
	}{
		{"paused_manual", storage.ReachActive, storage.ActivityPausedManual, false, true},
		{"low space", storage.ReachActive, storage.ActivityPausedLowSpace, true, true},
		{"offline", storage.ReachOffline, storage.ActivityIdle, false, false},
	}
	for _, c := range cases {
		t.Run("expiry "+c.name, func(t *testing.T) {
			r := newRig(t, repofs.StrategyFlat)
			if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidA, User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2}); err != nil {
				t.Fatal(err)
			}
			settled(t, r)
			if _, ok := repofstest.Snapshot(t, r.fx.Dir)[dir+"/session.json"]; !ok {
				t.Fatal("no manifest written")
			}
			setRepository(r, c.reach, c.act)
			if c.lowSpace {
				r.admit = func(id.ID) error { return storage.ErrRepositoryUploadLowSpace }
			}
			r.clk.Advance(upload.SessionIdleTimeout + time.Minute)
			if n := r.svc.Expire(r.rq()); n != 1 {
				t.Fatalf("expired = %d", n)
			}
			_ = r.svc.Flush(r.rq())
			_, stays := repofstest.Snapshot(t, r.fx.Dir)[dir+"/session.json"]
			if stays == c.removed {
				t.Errorf("manifest present = %v, want %v", stays, !c.removed)
			}
		})
		t.Run("sweep "+c.name, func(t *testing.T) {
			r := newRig(t, repofs.StrategyFlat)
			r.fx.Write(t, dir+"/old.jpg", "x", 0o600)
			old := epoch.Add(-2 * upload.StagingMaxAge)
			if err := os.Chtimes(filepath.Join(r.fx.Dir, dir+"/old.jpg"), old, old); err != nil {
				t.Fatal(err)
			}
			setRepository(r, c.reach, c.act)
			if c.lowSpace {
				r.admit = func(id.ID) error { return storage.ErrRepositoryUploadLowSpace }
			}
			if err := r.svc.Sweep(wait.Quiesce.Start(r.clk)); err != nil {
				t.Fatal(err)
			}
			_, stays := repofstest.Snapshot(t, r.fx.Dir)[dir+"/old.jpg"]
			if stays == c.removed {
				t.Errorf("file present = %v, want %v", stays, !c.removed)
			}
		})
	}
}
