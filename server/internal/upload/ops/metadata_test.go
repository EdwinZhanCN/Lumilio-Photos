package ops_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/ops"
)

// The batch metadata guard (upload-session metadata-mismatch, amendment 521) is
// decided in the claim step, first: on every live state a part that names
// another user, Repository, chunk count or file name is the cell's refusal
// joined to upload.ErrMetadataMismatch, a part of an index already received
// included, and the session, its chunks and its last activity are as they were.
func TestClaimRefusesAMismatchBeforeTheIndexIsLookedUp(t *testing.T) {
	s := ops.NewSessions()
	mustResume(t, s, fresh("p", 2)) // pending
	mustResume(t, s, fresh("u", 2)) // uploading, index 0 received
	mustResume(t, s, fresh("m", 1)) // merging, index 0 received
	for _, sid := range []string{"u", "m"} {
		chunks := 2
		if sid == "m" {
			chunks = 1
		}
		if _, _, err := s.Claim(sid, 0, meta(chunks), t0); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Record(sid, 0, 4, t0); err != nil {
			t.Fatal(err)
		}
	}
	if _, complete, _, _, err := s.Finish("m", t0); !complete || err != nil {
		t.Fatalf("finish = %v %v", complete, err)
	}
	later := t0.Add(time.Minute)
	for _, c := range []struct {
		sid    string
		state  upload.SessionState
		chunks int
	}{{"p", upload.SessionPending, 2}, {"u", upload.SessionUploading, 2}, {"m", upload.SessionMerging, 1}} {
		before, _ := s.Get(c.sid)
		if before.State != c.state {
			t.Fatalf("%s is %s, want %s", c.sid, before.State, c.state)
		}
		for name, part := range map[string]upload.SessionMeta{
			"user":       {Repository: "r1", User: "8", Filename: "a.jpg", TotalChunks: c.chunks},
			"repository": {Repository: "r2", User: "7", Filename: "a.jpg", TotalChunks: c.chunks},
			"chunks":     {Repository: "r1", User: "7", Filename: "a.jpg", TotalChunks: c.chunks + 1},
			"filename":   {Repository: "r1", User: "7", Filename: "b.jpg", TotalChunks: c.chunks},
		} {
			// Index 0 is received on u and m: the guard still comes first.
			dup, op, err := s.Claim(c.sid, 0, part, later)
			if dup || op != nil || !errors.Is(err, upload.ErrMetadataMismatch) || !upload.Refused(err) || errors.Is(err, upload.ErrTarget) {
				t.Errorf("%s %s: dup %v op %v err %v", c.sid, name, dup, op, err)
			}
		}
		after, _ := s.Get(c.sid)
		if after.State != before.State || len(after.Received) != len(before.Received) || !after.Last.Equal(before.Last) {
			t.Errorf("%s changed: %+v -> %+v", c.sid, before, after)
		}
	}
	// The portable name of a part is what is compared (legacy: path.Base of
	// the name with \ as /): a path that ends in the session's name matches.
	if _, _, err := s.Claim("p", 1, upload.SessionMeta{Repository: "r1", User: "7", Filename: `dir\a.jpg`, TotalChunks: 2}, later); err != nil {
		t.Errorf("a portable name that matches: %v", err)
	}
}

// A mismatching part fails the whole batch request as ErrInvalidUpload (the
// old 400, legacy uploads.go:256-257), before its bytes are read: nothing of it
// is staged, a part of an index already received included; the session keeps
// its chunks and its last activity; the parts before it keep what they did, and
// no session of the request takes its batch end.
func TestBatchMetadataMismatchFailsTheRequestAndStagesNothing(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	user := ops.User(r.alice)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidC, User: user, Filename: "big.jpg", TotalSize: 9, TotalChunks: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.batch(user, part{"chunk_" + sidC + "_0_3", "big.jpg", "aaa"}); err != nil {
		t.Fatal(err)
	}
	settled(t, r)
	before, _ := r.sessions.Get(sidC)
	r.clk.Advance(time.Minute)
	for name, p := range map[string]part{
		"received index, other name":   {"chunk_" + sidC + "_0_3", "other.jpg", "zzz"},
		"new index, other name":        {"chunk_" + sidC + "_2_3", "other.jpg", "ccc"},
		"received index, other total":  {"chunk_" + sidC + "_0_4", "big.jpg", "zzz"},
		"new index, another user's id": {"chunk_" + sidC + "_2_3", "big.jpg", "ccc"},
	} {
		as := user
		if name == "new index, another user's id" {
			as = ops.User(r.bob)
		}
		res, err := r.batch(as, p)
		if res != nil || !errors.Is(err, ops.ErrInvalidUpload) || !errors.Is(err, upload.ErrMetadataMismatch) {
			t.Errorf("%s: res %+v err %v", name, res, err)
		}
	}
	// A first part that matches keeps what it did; the mismatch after it fails
	// the request before the batch end: the session is complete and not merged.
	res, err := r.batch(user, part{"chunk_" + sidC + "_1_3", "big.jpg", "bbb"}, part{"chunk_" + sidC + "_2_3", "big.jpg", "ccc"},
		part{"chunk_" + sidC + "_0_3", "other.jpg", "zzz"})
	if res != nil || !errors.Is(err, ops.ErrInvalidUpload) {
		t.Fatalf("res %+v err %v", res, err)
	}
	settled(t, r)
	after, live := r.sessions.Get(sidC)
	if !live || after.State != upload.SessionUploading || len(after.Received) != 3 || after.Sizes[0] != before.Sizes[0] {
		t.Errorf("session = %+v (before %+v)", after, before)
	}
	files := repofstest.Snapshot(t, r.fx.Dir)
	if f, ok := files[".lumilio/work/uploads/"+sidC+"/chunk-0"]; !ok || f.Content != "aaa" {
		t.Errorf("chunk-0 = %+v %v", f, ok)
	}
	for name, f := range files {
		if f.Content == "zzz" {
			t.Errorf("%s holds a refused part", name)
		}
	}
}

// Every batch request that reaches its results ends the sessions idle past the
// timeout, whoever owns them, as the loop does (amendment 522; legacy:
// service.go:639); a request refused part-way does not.
func TestBatchEndExpiresIdleSessions(t *testing.T) {
	r := newRig(t, repofs.StrategyFlat)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidC, User: ops.User(r.bob), Filename: "big.jpg", TotalSize: 9, TotalChunks: 3}); err != nil {
		t.Fatal(err)
	}
	settled(t, r)
	r.clk.Advance(upload.SessionIdleTimeout + time.Minute)
	// Refused before its results: nothing expires.
	if _, err := r.batch(ops.User(r.alice), part{"chunk_" + sidA + "_0_2", "a.jpg", "x"}); !errors.Is(err, ops.ErrInvalidUpload) {
		t.Fatalf("err = %v", err)
	}
	if _, live := r.sessions.Get(sidC); !live {
		t.Fatal("a refused request expired a session")
	}
	res, err := r.batch(ops.User(r.alice), part{"single_" + sidA, "one.jpg", "x"})
	if err != nil || len(res) != 1 || !res[0].Success {
		t.Fatalf("res %+v err %v", res, err)
	}
	if _, live := r.sessions.Get(sidC); live {
		t.Error("the idle session of another user lives after a batch request's end")
	}
	settled(t, r)
	if _, ok := repofstest.Snapshot(t, r.fx.Dir)[".lumilio/work/uploads/"+sidC+"/session.json"]; ok {
		t.Error("the expired session's directory stays")
	}
}
