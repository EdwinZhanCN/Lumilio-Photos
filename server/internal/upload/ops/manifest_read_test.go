package ops_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/ops"
)

// manifestBytes is the session's manifest as it is on disk, nil when none.
func manifestBytes(t *testing.T, r *rig, sid string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.fx.Dir, ".lumilio", "work", "uploads", sid, "session.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return data
}

// singleManifestOf is the manifest an earlier implicit create of the session
// left: one part of `one.jpg`, total size 0, chunk 0 of 3 bytes received.
func (s *stampedRig) singleManifestOf(sid string) repofs.UploadManifest {
	m := s.manifestOf(sid)
	m.Filename, m.TotalSize, m.TotalChunks = "one.jpg", 0, 1
	m.ChunkSizes, m.BytesReceived = map[int]int64{0: 3}, 3
	return m
}

// refusedBusy checks a request refused busy on its manifest read: nothing was
// queued over the manifest it could not read and no session is live.
func refusedBusy(t *testing.T, s *stampedRig, sid string, before []byte, err error) {
	t.Helper()
	if !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("a busy manifest read: %v", err)
	}
	settled(t, s.rig)
	if after := manifestBytes(t, s.rig, sid); !bytes.Equal(before, after) {
		t.Errorf("a refused request changed the manifest:\n%s\n->\n%s", before, after)
	}
	if snap, live := s.sessions.Get(sid); live {
		t.Errorf("a refused request left a live session %+v", snap)
	}
}

// A create whose manifest read, or the stat of a chunk it lists, is refused
// busy (a barrier committed after the row the handle was made from was read)
// is refused busy: it does not answer a fresh session and queue a write the
// writer would admit, with a fresh stamp, over the manifest it could not read
// (DESIGN 11 "The callers", amendment 530; legacy re-read the manifest on every
// open, session_manager.go:126-134, :406-450). The next create restores it.
func TestABusyManifestReadRefusesTheCreate(t *testing.T) {
	for name, arm := range map[string]func(*stampedRig){
		"manifest read": func(s *stampedRig) { s.rows.afterNextRead(s.commitBarrier) },
		"chunk stat":    func(s *stampedRig) { s.admits.beforeAdmission(2, s.commitBarrier) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStampedRig(t)
			if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil {
				t.Fatal(err)
			}
			s.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/chunk-0", "x", 0o600)
			before := manifestBytes(t, s.rig, sidA)
			in := ops.CreateIn{ID: sidA, User: ops.User(s.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2}
			arm(s)
			_, err := s.svc.CreateSession(s.rq(), in)
			refusedBusy(t, s, sidA, before, err)
			snap, err := s.svc.CreateSession(s.rq(), in)
			if err != nil || snap.Status() != "uploading" || len(snap.Received) != 1 {
				t.Errorf("the next create: %+v %v", snap, err)
			}
		})
	}
}

// The implicit create of a batch restores a matching manifest as the explicit
// create does (upload-session (no session) x implicit-create, amendment 501;
// legacy: service.go:531 calls CreateSession, session_manager.go:126-134): the
// session is `uploading` with the chunk the manifest lists and the disk holds,
// so the part of that index is not staged again (legacy: service.go:538-549).
// The request is then refused by a later part, leaving the session to read.
// The restore writes nothing; the writes the request orders after it are the
// writer's and the request does not wait for them, so the tree is read once
// the writer settled it.
func TestAnImplicitCreateRestoresAMatchingManifest(t *testing.T) {
	s := newStampedRig(t)
	if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.singleManifestOf(sidA)); err != nil {
		t.Fatal(err)
	}
	s.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/chunk-0", "abc", 0o600)
	_, err := s.batch(ops.User(s.alice), part{"single_" + sidA, "one.jpg", "other"}, part{"chunk_" + sidB + "_0_2", "two.jpg", "y"})
	if !errors.Is(err, ops.ErrInvalidUpload) {
		t.Fatalf("a chunk of no session: %v", err)
	}
	settled(t, s.rig)
	snap, live := s.sessions.Get(sidA)
	if !live || snap.State != upload.SessionUploading || len(snap.Received) != 1 || snap.Sizes[0] != 3 {
		t.Errorf("live %v, session %+v: want restored uploading with chunk 0 of 3 bytes", live, snap)
	}
	if s.has(".lumilio/work/uploads/" + sidA + "/one.jpg") {
		t.Error("the part of a kept index was staged again")
	}
}

// A busy manifest read refuses the implicit create too, the whole request busy,
// with no manifest write queued over the one it could not read.
func TestABusyManifestReadRefusesTheImplicitCreate(t *testing.T) {
	for name, arm := range map[string]func(*stampedRig){
		"manifest read": func(s *stampedRig) { s.rows.afterNextRead(s.commitBarrier) },
		"chunk stat":    func(s *stampedRig) { s.admits.beforeAdmission(2, s.commitBarrier) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStampedRig(t)
			if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.singleManifestOf(sidA)); err != nil {
				t.Fatal(err)
			}
			s.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/chunk-0", "abc", 0o600)
			before := manifestBytes(t, s.rig, sidA)
			arm(s)
			_, err := s.batch(ops.User(s.alice), part{"single_" + sidA, "one.jpg", "other"})
			refusedBusy(t, s, sidA, before, err)
		})
	}
}

// restorable writes a manifest of sidA that a create of a.jpg (2 bytes, 2
// chunks) restores, with chunk 0 on disk: created two hours and last active one
// hour before the rig's clock, with a content type and a fingerprint the
// requests below do not name.
func (s *stampedRig) restorable(t *testing.T) repofs.UploadManifest {
	t.Helper()
	m := s.manifestOf(sidA)
	m.ContentType, m.ClientFingerprint = "image/jpeg", "fp-old"
	m.CreatedAt, m.LastActivity = epoch.Add(-2*time.Hour), epoch.Add(-time.Hour)
	if err := s.svc.ApplyWrite(sidA, s.repo.String(), m); err != nil {
		t.Fatal(err)
	}
	s.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/chunk-0", "x", 0o600)
	return m
}

// readManifest is the manifest of sidA on disk.
func (s *stampedRig) readManifest(t *testing.T) repofs.UploadManifest {
	t.Helper()
	m, err := repofs.ParseUploadManifest(manifestBytes(t, s.rig, sidA))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// nextRevision is the revision the next step of sidA takes, probed with a
// fingerprint step whose operation is not queued: one more than the steps
// that ordered a manifest operation so far.
func (s *stampedRig) nextRevision(t *testing.T) uint64 {
	t.Helper()
	op := s.sessions.SetFingerprint(sidA, "probe", s.clk.Now())
	if op == nil {
		t.Fatal("no live session to probe")
	}
	return op.Revision
}

// A create-or-resume that restores a manifest with no fingerprint in the
// request is the manifest's session and writes nothing: its content type,
// fingerprint, creation and last activity are the manifest's (legacy:
// session_manager.go:126-133 returns the unmarshalled session, :423-425, and
// writes nothing; UploadSession.tla CDecide: rev, op, snap unchanged,
// "LastActivity is the manifest's"; DESIGN 6.4 orders an operation only for a
// step that changes or ends a session). So it expires an idle timeout after
// the manifest's last activity, not the restore's (legacy:
// session_manager.go:259-277).
func TestARestoreKeepsTheManifestAndWritesNothing(t *testing.T) {
	s := newStampedRig(t)
	m := s.restorable(t)
	before := manifestBytes(t, s.rig, sidA)
	snap, err := s.svc.CreateSession(s.rq(), ops.CreateIn{ID: sidA, User: ops.User(s.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2, ContentType: "image/png"})
	if err != nil || snap.Status() != "uploading" || len(snap.Received) != 1 {
		t.Fatalf("restore: %+v %v", snap, err)
	}
	settled(t, s.rig)
	if after := manifestBytes(t, s.rig, sidA); !bytes.Equal(before, after) {
		t.Errorf("the restore rewrote the manifest:\n%s\n->\n%s", before, after)
	}
	live, _ := s.sessions.Get(sidA)
	if live.ContentType != m.ContentType || live.Fingerprint != m.ClientFingerprint || !live.Created.Equal(m.CreatedAt) || !live.Last.Equal(m.LastActivity) {
		t.Errorf("restored %q %q created %v last %v; want the manifest's %q %q %v %v",
			live.ContentType, live.Fingerprint, live.Created, live.Last, m.ContentType, m.ClientFingerprint, m.CreatedAt, m.LastActivity)
	}
	if got := s.nextRevision(t); got != 1 {
		t.Errorf("the restore ordered %d manifest operations, want none", got-1)
	}
	// The probe set a fingerprint and a last activity: restore the session again
	// from the untouched manifest on a fresh generation to read the expiry.
	r := rebootService(s.rig)
	if _, err := r.svc.CreateSession(r.rq(), ops.CreateIn{ID: sidA, User: ops.User(r.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2}); err != nil {
		t.Fatal(err)
	}
	expired, err := r.sessions.Expired(m.LastActivity.Add(upload.SessionIdleTimeout + time.Second))
	if err != nil || len(expired) != 1 || expired[0].ID != sidA {
		t.Errorf("idle past the manifest's last activity: expired %+v %v", expired, err)
	}
}

// A create-or-resume that restores a manifest and names a fingerprint sets it,
// even the one the manifest holds: SetSessionFingerprint is a mutation, last
// activity now and the manifest written once (legacy: service.go:429-430,
// session_manager.go:173-184). Creation and content type stay the manifest's.
func TestARestoreWithAFingerprintWritesOnce(t *testing.T) {
	for name, fp := range map[string]string{"the manifest's": "fp-old", "another": "fp-new"} {
		t.Run(name, func(t *testing.T) {
			s := newStampedRig(t)
			m := s.restorable(t)
			now := s.clk.Now().UTC()
			snap, err := s.svc.CreateSession(s.rq(), ops.CreateIn{ID: sidA, User: ops.User(s.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2, ContentType: "image/png", Fingerprint: fp})
			if err != nil || snap.Fingerprint != fp {
				t.Fatalf("restore: %+v %v", snap, err)
			}
			settled(t, s.rig)
			got := s.readManifest(t)
			if got.ClientFingerprint != fp || !got.LastActivity.Equal(now) || !got.CreatedAt.Equal(m.CreatedAt) || got.ContentType != m.ContentType {
				t.Errorf("manifest fingerprint %q last %v created %v type %q; want %q %v %v %q",
					got.ClientFingerprint, got.LastActivity, got.CreatedAt, got.ContentType, fp, now, m.CreatedAt, m.ContentType)
			}
			if live, _ := s.sessions.Get(sidA); !live.Last.Equal(now) {
				t.Errorf("last activity %v, want %v", live.Last, now)
			}
			if got := s.nextRevision(t); got != 2 {
				t.Errorf("the create ordered %d manifest operations, want 1", got-1)
			}
		})
	}
}
