package ops_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/ops"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func fresh(id string, chunks int) ops.ResumeIn {
	return ops.ResumeIn{
		Request: upload.SessionRequest{Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 30, TotalChunks: chunks},
		ID:      id, Now: t0,
	}
}

// meta is what a part of a session made by fresh names.
func meta(chunks int) upload.SessionMeta {
	return upload.SessionMeta{Repository: "r1", User: "7", Filename: "a.jpg", TotalChunks: chunks}
}

func mustResume(t *testing.T, s *ops.Sessions, in ops.ResumeIn) ops.Resumed {
	t.Helper()
	got, err := s.Resume(in)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	return got
}

// Create-or-resume along upload-session: a fresh session is pending with its
// manifest operation; a live uploading session is returned as it is; a live
// pending one is replaced; an ended id is made again, never restored.
func TestSessionsResumeCells(t *testing.T) {
	s := ops.NewSessions()
	got := mustResume(t, s, fresh("s1", 3))
	if got.Kind != upload.ResumeFresh || got.Session.State != upload.SessionPending || got.Op == nil || got.Op.Revision != 1 {
		t.Fatalf("fresh = %+v", got)
	}
	if _, _, err := s.Claim("s1", 0, meta(3), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record("s1", 0, 10, t0); err != nil {
		t.Fatal(err)
	}
	live := mustResume(t, s, fresh("s1", 3))
	if live.Kind != upload.ResumeLive || live.Session.State != upload.SessionUploading || len(live.Session.Received) != 1 || live.Op != nil {
		t.Errorf("live = %+v", live)
	}
	// A pending live entry is replaced, never restored over.
	mustResume(t, s, fresh("s2", 2))
	manifest := &upload.ManifestFacts{Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 30, TotalChunks: 2, Status: "uploading"}
	in := fresh("s2", 2)
	in.Manifest, in.Kept, in.Sizes = manifest, []int{0}, map[int]int64{0: 10}
	if got := mustResume(t, s, in); got.Kind != upload.ResumeFresh || len(got.Session.Received) != 0 || got.Op.Revision != 2 {
		t.Errorf("pending replaced = %+v", got)
	}
	// An id that is not live and not ended restores a manifest that matches.
	in = fresh("s3", 2)
	in.Manifest, in.Kept, in.Sizes = manifest, []int{0}, map[int]int64{0: 10}
	if got := mustResume(t, s, in); got.Kind != upload.ResumeRestore || got.Session.State != upload.SessionUploading || got.Session.BytesReceived != 10 {
		t.Errorf("restored = %+v", got)
	}
	// A manifest of another user, name or size is not restored.
	for name, m := range map[string]upload.ManifestFacts{
		"user": {Repository: "r1", User: "8", Filename: "a.jpg", TotalSize: 30, TotalChunks: 2},
		"name": {Repository: "r1", User: "7", Filename: "b.jpg", TotalSize: 30, TotalChunks: 2},
		"size": {Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 31, TotalChunks: 2},
		"repo": {Repository: "r2", User: "7", Filename: "a.jpg", TotalSize: 30, TotalChunks: 2},
	} {
		in := fresh("s4-"+name, 2)
		in.Manifest = &m
		if got := mustResume(t, s, in); got.Kind != upload.ResumeFresh {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// A manifest that reads merging restores uploading with its chunks (amendment 112).
	in = fresh("s5", 2)
	in.Manifest, in.Kept, in.Sizes = &upload.ManifestFacts{Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 30, TotalChunks: 2, Status: "merging"}, []int{0, 1}, map[int]int64{0: 1, 1: 2}
	if got := mustResume(t, s, in); got.Session.State != upload.SessionUploading || len(got.Session.Received) != 2 {
		t.Errorf("merging manifest = %+v", got)
	}
	// An id that ended in this generation is never restored (amendment 113).
	if _, complete, _, _, err := s.Finish("s5", t0); !complete || err != nil {
		t.Fatalf("finish s5 = %v %v", complete, err)
	}
	if _, err := s.Settle("s5", upload.SessionOnMergeFailed, t0); err != nil {
		t.Fatal(err)
	}
	in = fresh("s5", 2)
	in.Manifest, in.Kept, in.Sizes = &upload.ManifestFacts{Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 30, TotalChunks: 2, Status: "uploading"}, []int{0}, map[int]int64{0: 1}
	if got := mustResume(t, s, in); got.Kind != upload.ResumeFresh || len(got.Session.Received) != 0 {
		t.Errorf("ended id = %+v", got)
	}
}

// A chunk index is claimed by one receive; a recorded one is skipped; the claim
// goes with the record or with the failure (amendment 116).
func TestSessionsChunkClaims(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("c", 2))
	if dup, op, err := s.Claim("c", 0, meta(2), t0); dup || err != nil || op == nil {
		t.Fatalf("claim = %v %v %v", dup, op, err)
	}
	if _, _, err := s.Claim("c", 0, meta(2), t0); !errors.Is(err, upload.ErrChunkClaimed) {
		t.Errorf("second claim = %v", err)
	}
	s.Release("c", 0)
	if _, _, err := s.Claim("c", 0, meta(2), t0); err != nil {
		t.Errorf("claim after a failed receive = %v", err)
	}
	if _, err := s.Record("c", 0, 5, t0); err != nil {
		t.Fatal(err)
	}
	if dup, op, err := s.Claim("c", 0, meta(2), t0); !dup || op != nil || err != nil {
		t.Errorf("claim of a recorded chunk = %v %v %v", dup, op, err)
	}
	if _, _, err := s.Claim("nope", 0, meta(1), t0); !errors.Is(err, ops.ErrNoSession) {
		t.Errorf("claim without a session = %v", err)
	}
}

// A claim on an `uploading` session idle past the timeout refreshes its last
// activity and writes its manifest, as the old `UpdateSessionStatus` before
// staging does through `mutate` (legacy: service.go:555,
// session_manager.go:176-185): another request's expire while the part stages
// leaves the session, and the record succeeds.
func TestSessionsClaimRefreshesAStaleUploadingSession(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("u", 2))
	if _, _, err := s.Claim("u", 0, meta(2), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record("u", 0, 5, t0); err != nil {
		t.Fatal(err)
	}
	late := t0.Add(upload.SessionIdleTimeout + time.Minute)
	dup, op, err := s.Claim("u", 1, meta(2), late)
	if dup || err != nil {
		t.Fatalf("claim on a stale uploading session = %v %v", dup, err)
	}
	if op == nil {
		t.Error("claim on an uploading session writes no manifest")
	}
	if snap, _ := s.Get("u"); snap.State != upload.SessionUploading || !snap.Last.Equal(late) {
		t.Errorf("after the claim = %s last %v", snap.State, snap.Last)
	}
	if ex, err := s.Expired(late.Add(time.Second)); err != nil || len(ex) != 0 {
		t.Errorf("expired while the part stages = %+v %v", ex, err)
	}
	if _, err := s.Record("u", 1, 5, late); err != nil {
		t.Errorf("record after the expire = %v", err)
	}
}

// The end of a batch request takes all-chunks-merge only when every chunk is
// recorded; the session is then merging, and a busy merge returns it to
// uploading with its chunks (INV-13).
func TestSessionsFinishAndSettle(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("m", 2))
	for i := range 2 {
		if _, _, err := s.Claim("m", i, meta(2), t0); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if _, complete, _, _, err := s.Finish("m", t0); complete || err != nil {
				t.Error("complete with one chunk of two")
			}
		}
		if _, err := s.Record("m", i, 7, t0); err != nil {
			t.Fatal(err)
		}
	}
	snap, complete, op, ok, err := s.Finish("m", t0)
	if !ok || !complete || op == nil || snap.State != upload.SessionMerging || err != nil {
		t.Fatalf("finish = %+v %v %v %v %v", snap, complete, op, ok, err)
	}
	// all-chunks-merge is refused in merging: not complete, and no error.
	if again, complete, _, _, err := s.Finish("m", t0); complete || again.State != upload.SessionMerging || err != nil {
		t.Errorf("a merging session merged again: %+v %v %v", again, complete, err)
	}
	if op, err := s.Settle("m", upload.SessionOnMergeBusy, t0); op == nil || err != nil {
		t.Fatalf("merge-busy = %v %v", op, err)
	}
	back, ok := s.Get("m")
	if !ok || back.State != upload.SessionUploading || len(back.Received) != 2 {
		t.Errorf("after merge-busy = %+v", back)
	}
	// merge-ok is refused in uploading (upload-session.md): the refusal is the
	// answer, nothing is written and the session stays uploading with its chunks.
	if op, err := s.Settle("m", upload.SessionOnMergeOk, t0); op != nil || !upload.Refused(err) {
		t.Errorf("merge-ok in uploading = %+v %v", op, err)
	}
	if still, ok := s.Get("m"); !ok || still.State != upload.SessionUploading || len(still.Received) != 2 {
		t.Errorf("a refused event changed the session: %+v %v", still, ok)
	}
	if _, complete, _, _, err := s.Finish("m", t0); !complete || err != nil {
		t.Fatalf("finish again = %v %v", complete, err)
	}
	if op, err := s.Settle("m", upload.SessionOnMergeOk, t0); op == nil || err != nil {
		t.Fatalf("merge-ok = %v %v", op, err)
	}
	if _, ok := s.Get("m"); ok {
		t.Error("the session lives after merge-ok")
	}
}

// Every step that changes a session takes a revision of its id, strictly
// greater than the last, whatever the order of ends and creates (amendment 111).
func TestSessionsRevisionsGrowForTheIdOfAnEndedSession(t *testing.T) {
	s := ops.NewSessions()
	var last uint64
	check := func(op *ops.ManifestOp) {
		t.Helper()
		if op == nil {
			return
		}
		if op.Revision <= last {
			t.Errorf("revision %d after %d", op.Revision, last)
		}
		last = op.Revision
	}
	check(mustResume(t, s, fresh("r", 1)).Op)
	_, op, _ := s.Claim("r", 0, meta(1), t0)
	check(op)
	op, _ = s.Record("r", 0, 3, t0)
	check(op)
	op, err := s.Settle("r", upload.SessionOnSingleComplete, t0)
	if err != nil {
		t.Fatal(err)
	}
	check(op)
	check(mustResume(t, s, fresh("r", 1)).Op)
	expired, err := s.Expired(t0.Add(upload.SessionIdleTimeout + time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range expired {
		check(op)
	}
	if last != 6 {
		t.Errorf("revisions = %d", last)
	}
}

// Only a pending or uploading session idle past the timeout expires; a merging
// one is skipped (accepted open item).
func TestSessionsExpire(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("idle", 1))
	mustResume(t, s, fresh("busy", 1))
	if _, _, err := s.Claim("busy", 0, meta(1), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record("busy", 0, 1, t0); err != nil {
		t.Fatal(err)
	}
	if _, complete, _, _, err := s.Finish("busy", t0); !complete || err != nil {
		t.Fatalf("finish = %v %v", complete, err)
	}
	late := t0.Add(upload.SessionIdleTimeout + time.Minute)
	ex, err := s.Expired(late)
	if err != nil || len(ex) != 1 || ex[0].ID != "idle" {
		t.Fatalf("expired = %+v %v", ex, err)
	}
	if got := s.LiveIDs(); !slices.Equal(got, []string{"busy"}) {
		t.Errorf("live = %v", got)
	}
}

func TestSessionsUsedSince(t *testing.T) {
	s := ops.NewSessions()
	if s.UsedSince(t0.Add(-time.Hour)) {
		t.Fatal("no session, and one is in use")
	}
	mustResume(t, s, fresh("a", 1))
	if !s.UsedSince(t0.Add(-time.Minute)) || s.UsedSince(t0) {
		t.Fatal("a session counts up to its last use")
	}
	if _, _, err := s.Claim("a", 0, meta(1), t0); err != nil {
		t.Fatal(err)
	}
	if !s.UsedSince(t0.Add(time.Hour)) {
		t.Fatal("a part on the way counts for as long as it takes")
	}
	s.Release("a", 0)
	if s.UsedSince(t0.Add(time.Hour)) {
		t.Fatal("a part that came to nothing still counts")
	}
}

// The sweep claims what it may remove, a create for a claimed id is busy, and
// the claim goes with a second step that records the ids it removed as ended.
func TestSessionsSweepClaims(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("live", 1))
	old := t0.Add(-2 * upload.StagingMaxAge)
	dirs := []ops.Directory{
		{ID: "live", Newest: old}, {ID: "pending", Newest: old, Pending: true}, {ID: "young", Newest: t0}, {ID: "orphan", Newest: old},
	}
	claimed := s.SweepClaim(dirs, t0)
	if !slices.Equal(claimed, []string{"orphan"}) {
		t.Fatalf("claimed = %v", claimed)
	}
	if again := s.SweepClaim(dirs, t0); len(again) != 0 {
		t.Errorf("claimed twice: %v", again)
	}
	if _, err := s.Resume(fresh("orphan", 1)); !errors.Is(err, upload.ErrBusy) {
		t.Errorf("create for a claimed id = %v", err)
	}
	if err := s.SweepRelease(claimed, map[string]bool{"orphan": true}); err != nil {
		t.Fatal(err)
	}
	// The id ended in this generation: a manifest that matches is not restored
	// (amendment 113); the same manifest restores for an id that did not end.
	in := fresh("orphan", 2)
	in.Manifest = &upload.ManifestFacts{Repository: "r1", User: "7", Filename: "a.jpg", TotalSize: 30, TotalChunks: 2, Status: "uploading"}
	in.Kept, in.Sizes = []int{0}, map[int]int64{0: 10}
	if got := mustResume(t, s, in); got.Kind != upload.ResumeFresh || len(got.Session.Received) != 0 {
		t.Errorf("after the sweep = %+v", got)
	}
	in.ID = "untouched"
	if got := mustResume(t, s, in); got.Kind != upload.ResumeRestore {
		t.Errorf("control = %+v", got)
	}
}

func TestSessionsProgressIsPerUser(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("a", 1))
	in := fresh("b", 1)
	in.Request.User = "8"
	mustResume(t, s, in)
	if mine, active := s.ProgressOf("7", nil, true); len(mine) != 1 || mine[0].ID != "a" || active != 2 {
		t.Errorf("mine = %+v active %d", mine, active)
	}
	if named, _ := s.ProgressOf("7", []string{"a", "b", "zz"}, false); len(named) != 1 {
		t.Errorf("named = %+v", named)
	}
}
