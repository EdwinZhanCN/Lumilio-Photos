package repofs_test

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zeebo/blake3"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

func umask() fs.FileMode {
	m := syscall.Umask(0)
	syscall.Umask(m)
	return fs.FileMode(m)
}

// mode is what a creation at perm leaves under the process umask.
func mode(perm fs.FileMode) fs.FileMode { return perm &^ umask() }

func adm(f *repofstest.Fixture) proof.Admission { return proof.MintAdmission(f.Repo.ID, 1) }

func media(t *testing.T, s string) repofs.Path { return mustMedia(t, s) }

func TestInitIsTheWorkedExample(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	snap := repofstest.Snapshot(t, f.Dir)
	// 12.1: the tree after creating a flat Repository (quarantine does not exist yet)
	want := map[string]fs.FileMode{
		".lumiliorepo": mode(0o644),
		"inbox":        fs.ModeDir | 0o755, ".lumilio": fs.ModeDir | 0o755,
		".lumilio/cache": fs.ModeDir | 0o755, ".lumilio/cache/CACHEDIR.TAG": mode(0o644), ".lumilio/cache/artifacts": fs.ModeDir | 0o755,
		".lumilio/logs": fs.ModeDir | 0o755, ".lumilio/logs/error.log": mode(0o644), ".lumilio/logs/operations.log": mode(0o644),
		".lumilio/trash": fs.ModeDir | 0o755, ".lumilio/trash/files": fs.ModeDir | 0o755, ".lumilio/trash/info": fs.ModeDir | 0o755,
		".lumilio/user": fs.ModeDir | 0o755, ".lumilio/user/assets": fs.ModeDir | 0o755, ".lumilio/user/studio": fs.ModeDir | 0o755,
		".lumilio/work": fs.ModeDir | 0o700, ".lumilio/work/tmp": fs.ModeDir | 0o700, ".lumilio/work/uploads": fs.ModeDir | 0o700,
	}
	if len(snap) != len(want) {
		t.Errorf("entries: %v", repofstest.Names(snap))
	}
	for p, m := range want {
		n, ok := snap[p]
		if !ok || n.Mode != m {
			t.Errorf("%s: %v (present %v), want %v", p, n.Mode, ok, m)
		}
	}
	if snap[".lumilio/cache/CACHEDIR.TAG"].Content != "Signature: 8a477f597d28d172789f06886806bc55\n# This directory holds Lumilio derivatives (thumbnails, transcodes,\n# waveforms, face crops). Lumilio rebuilds them; it is safe to delete\n# and to exclude from backups.\n" {
		t.Error("CACHEDIR.TAG content")
	}
	if snap[".lumilio/logs/error.log"].Content != "" {
		t.Error("logs start empty")
	}
}

func TestInitAppliesModesAndNeverTruncates(t *testing.T) {
	f := repofstest.New(t, "", "")
	// a user loosens a directory and appends to a log and edits the tag; Init repairs the mode, keeps the files
	if err := os.Chmod(filepath.Join(f.Dir, ".lumilio/work"), 0o777); err != nil {
		t.Fatal(err)
	}
	f.Write(t, ".lumilio/logs/operations.log", "line\n", 0o644)
	f.Write(t, ".lumilio/cache/CACHEDIR.TAG", "edited", 0o644)
	if err := os.Remove(filepath.Join(f.Dir, ".lumilio/trash/info")); err != nil {
		t.Fatal(err)
	}
	rep, err := f.Gen.Lifecycle.Validate(f.Dir)
	if err != nil || len(rep.Missing) != 1 || rep.Missing[0] != ".lumilio/trash/info" || !rep.Repairable() {
		t.Fatalf("validate: %+v %v", rep, err)
	}
	if err := f.Gen.Lifecycle.Init(f.Dir); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap[".lumilio/work"].Mode != fs.ModeDir|0o700 {
		t.Errorf("work mode %v", snap[".lumilio/work"].Mode)
	}
	if snap[".lumilio/logs/operations.log"].Content != "line\n" || snap[".lumilio/cache/CACHEDIR.TAG"].Content != "edited" {
		t.Error("Init truncated a file")
	}
	if _, ok := snap[".lumilio/trash/info"]; !ok {
		t.Error("Init did not repair")
	}
	rep, _ = f.Gen.Lifecycle.Validate(f.Dir)
	if len(rep.Missing)+len(rep.WrongKind)+len(rep.Inaccessible)+len(rep.Unknown) != 0 {
		t.Errorf("not clean: %+v", rep)
	}
}

func TestValidateReportsWrongKindAndUnknown(t *testing.T) {
	f := repofstest.New(t, "", "")
	if err := os.Remove(filepath.Join(f.Dir, ".lumilio/logs/error.log")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.Dir, ".lumilio/logs/error.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.Write(t, ".lumilio/unknown-child/opaque.bin", "x", 0o644)
	f.Write(t, ".lumilio/.lumilio-tmp-volume-probe-1-a", "", 0o644)
	rep, err := f.Gen.Lifecycle.Validate(f.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.WrongKind, []string{".lumilio/logs/error.log"}) || rep.Repairable() {
		t.Errorf("wrong kind: %+v", rep)
	}
	if !reflect.DeepEqual(rep.Unknown, []string{".lumilio/.lumilio-tmp-volume-probe-1-a", ".lumilio/unknown-child"}) {
		t.Errorf("unknown: %+v", rep.Unknown)
	}
	if _, err := f.Gen.Lifecycle.Validate(filepath.Join(f.Dir, "nowhere")); err == nil {
		t.Error("validate of a missing root")
	}
}

func TestFenceClosesEveryCapability(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	before := repofstest.Snapshot(t, f.Dir)
	if err := f.Fence.Close(wait.Deadline{}); err != nil {
		t.Fatal(err)
	}
	a := adm(f)
	p := media(t, "inbox/x.jpg")
	tid := id.Nth(7)
	stagedP, _ := repofs.UploadFilePath(id.Nth(8), "x.jpg")
	calls := map[string]error{
		"Upload.Stage":      f.Gen.Upload.Stage(f.Repo, a, stagedP, []byte("x")),
		"Upload.CreateNew":  f.Gen.Upload.CreateNew(f.Repo, a, p, []byte("x")),
		"Upload.Quarantine": f.Gen.Upload.Quarantine(f.Repo, a, id.Nth(8)),
		"Trash.MakeDir":     f.Gen.Trash.MakeTrashDir(f.Repo, tid),
		"Trash.RemoveInfo":  f.Gen.Trash.RemoveInfo(f.Repo, tid),
		"Sidecar.Studio":    f.Gen.Sidecars.WriteStudio(f.Repo, id.Nth(3), []byte("{}")),
		"Lifecycle.Init":    f.Gen.Lifecycle.Init(filepath.Join(f.Dir, "other")),
		"Lifecycle.Marker":  f.Gen.Lifecycle.WriteRepoMarkerGuarded(f.Dir, f.Marker, f.Marker.ID()),
	}
	_, calls["Artifacts.Publish"] = f.Gen.Artifacts.Publish(f.Repo, repofs.ArtifactID{SourceFence: "f", Stage: "s", PipelineVersion: "v", Name: "n"}, []byte("x"))
	_, calls["Trash.Move"] = f.Gen.Trash.MoveNoReplace(f.Repo, p, mustPrivate(t, ".lumilio/trash/files/"+tid.String()+"/x.jpg"))
	_, calls["Sidecar.Write"] = f.Gen.Sidecars.WriteSidecar(f.Repo, p, repofs.SidecarRecord{
		SidecarContent: repofs.SidecarContent{HashAlgorithm: "blake3-v1", ContentHash: "00", Size: 1}, UpdatedAt: time.Unix(1, 0)})
	for name, err := range calls {
		if !errors.Is(err, repofs.ErrStopped) {
			t.Errorf("%s after Close: %v", name, err)
		}
	}
	// the reads are not fenced: the next generation's reads and a late reader are no change
	if _, err := f.Reads.ReadAll(f.Repo, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 0); err != nil {
		t.Errorf("reads after the fence closed: %v", err)
	}
	if after := repofstest.Snapshot(t, f.Dir); !reflect.DeepEqual(before, after) {
		t.Errorf("a fenced call touched the disk: %v", repofstest.Names(after))
	}
	if _, err := os.Stat(filepath.Join(f.Dir, "other")); err == nil {
		t.Error("Init created a directory after Close")
	}
}

// A call that is inside the fence when Close starts is waited for: Close
// times out while it runs and succeeds when it has left.
type probeAdmitter struct {
	fence *repofs.Fence
	t     *testing.T
	ran   int
}

func (p *probeAdmitter) Admit(repofs.Repo) (func(), error) {
	p.ran++
	if got := p.fence.InFlight(); got != 1 {
		p.t.Errorf("in flight inside a call: %d", got)
	}
	if err := p.fence.Close(wait.Deadline{}); !errors.Is(err, wait.ErrTimeout) {
		p.t.Errorf("Close with a call in flight: %v", err)
	}
	if !p.fence.Closed() {
		p.t.Error("Close does not refuse new calls while it waits")
	}
	return func() {}, nil
}

func TestFenceCloseWaitsForTheCallInFlight(t *testing.T) {
	f := repofstest.New(t, "", "")
	fence := repofs.NewFence()
	pa := &probeAdmitter{fence: fence, t: t}
	gen := repofs.NewGeneration(fence, repofs.Env{Admit: pa, IDs: f.IDs})
	err := gen.Trash.MakeTrashDir(f.Repo, id.Nth(5))
	if err != nil {
		t.Fatalf("the call in flight finished normally: %v", err)
	}
	if pa.ran != 1 {
		t.Fatal("admitter not called")
	}
	if fence.InFlight() != 0 {
		t.Error("the call did not leave the fence")
	}
	if err := fence.Close(wait.Deadline{}); err != nil {
		t.Errorf("Close with nothing in flight: %v", err)
	}
	if err := gen.Trash.MakeTrashDir(f.Repo, id.Nth(6)); !errors.Is(err, repofs.ErrStopped) {
		t.Errorf("after: %v", err)
	}
	// the in-flight call's effect landed; the later call's did not
	snap := repofstest.Snapshot(t, f.Dir)
	if _, ok := snap[".lumilio/trash/files/"+id.Nth(5).String()]; !ok {
		t.Error("the call in flight did not complete")
	}
	if _, ok := snap[".lumilio/trash/files/"+id.Nth(6).String()]; ok {
		t.Error("a call after Close touched the disk")
	}
	var nilFence *repofs.Fence
	_ = nilFence
}

type busyAdmitter struct{ calls int }

func (b *busyAdmitter) Admit(repofs.Repo) (func(), error) { b.calls++; return nil, repofs.ErrBusy }

func TestAdmissionRefusalChangesNothing(t *testing.T) {
	f := repofstest.New(t, "", "")
	ba := &busyAdmitter{}
	gen := repofs.NewGeneration(repofs.NewFence(), repofs.Env{Admit: ba, IDs: f.IDs})
	before := repofstest.Snapshot(t, f.Dir)
	err := gen.Upload.CreateNew(f.Repo, adm(f), media(t, "inbox/x.jpg"), []byte("x"))
	if !errors.Is(err, repofs.ErrBusy) || ba.calls != 1 {
		t.Fatalf("%v (%d admissions)", err, ba.calls)
	}
	if _, err := repofs.NewReads(repofs.Env{Admit: ba}).ReadAll(f.Repo, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 0); !errors.Is(err, repofs.ErrBusy) {
		t.Errorf("a read under a barrier: %v", err)
	}
	if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Error("a refused admission changed the disk")
	}
	// the handle carries the cutover generation
	var seen uint64
	ca := capture{&seen}
	r := f.Repo
	r.Cutover = repofs.MintCutover(41)
	_, _ = repofs.NewScanFS(repofs.Env{Admit: ca}).Lstat(r, mustPrivate(t, ".lumilio"))
	if seen != 41 {
		t.Errorf("cutover %d", seen)
	}
}

type capture struct{ got *uint64 }

func (c capture) Admit(r repofs.Repo) (func(), error) {
	*c.got = r.Cutover.Seq()
	return func() {}, nil
}

func TestUploadFS(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	u := f.Gen.Upload
	a := adm(f)
	sess := id.Nth(20)
	staged, _ := repofs.UploadFilePath(sess, "photo.jpg")
	if err := u.Stage(f.Repo, a, staged, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	sp := ".lumilio/work/uploads/" + sess.String()
	if snap[sp].Mode != fs.ModeDir|mode(0o700) || snap[sp+"/photo.jpg"].Mode != mode(0o600) || snap[sp+"/photo.jpg"].Content != "abc" {
		t.Errorf("staged: %v %v", snap[sp].Mode, snap[sp+"/photo.jpg"].Mode)
	}
	// exclusive: a second create is refused and the file is untouched
	if err := u.Stage(f.Repo, a, staged, []byte("zzz")); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Errorf("restage: %v", err)
	}
	if err := u.Append(f.Repo, a, staged, []byte("def")); err != nil {
		t.Fatal(err)
	}
	if got := repofstest.Snapshot(t, f.Dir)[sp+"/photo.jpg"].Content; got != "abcdef" {
		t.Errorf("append: %q", got)
	}
	// only staged paths are staged; an original is not
	if err := u.Stage(f.Repo, a, mustPrivate(t, ".lumilio/trash/files/x"), []byte("x")); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("stage outside uploads: %v", err)
	}
	if err := u.Append(f.Repo, a, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), []byte("x")); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("append outside uploads: %v", err)
	}
	// admission of another Repository, and a zero admission, are refused
	if err := u.CreateNew(f.Repo, proof.MintAdmission(id.Nth(99), 1), media(t, "inbox/y.jpg"), []byte("x")); !errors.Is(err, repofs.ErrWrongRepository) {
		t.Errorf("foreign admission: %v", err)
	}
	if err := u.CreateNew(f.Repo, proof.Admission{}, media(t, "inbox/y.jpg"), []byte("x")); !errors.Is(err, repofs.ErrWrongRepository) {
		t.Errorf("zero admission: %v", err)
	}
	// Commit: link then remove, parents 0755, session dir gone, mode stays 0600
	target := media(t, "inbox/2026/12/photo.jpg")
	ident, err := u.Commit(f.Repo, a, staged, target)
	if err != nil || ident.Size != 6 {
		t.Fatalf("commit: %+v %v", ident, err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if snap["inbox/2026/12/photo.jpg"].Content != "abcdef" || snap["inbox/2026/12/photo.jpg"].Mode != mode(0o600) || snap["inbox/2026"].Mode != fs.ModeDir|mode(0o755) {
		t.Errorf("committed: %+v", snap["inbox/2026/12/photo.jpg"])
	}
	if _, ok := snap[sp]; ok {
		t.Error("the session directory survived a commit")
	}
	if _, ok := snap[".lumilio/work/uploads"]; !ok {
		t.Error("work/uploads itself must stay")
	}
	// Commit never replaces: another staged file for the same target
	s2 := id.Nth(21)
	staged2, _ := repofs.UploadFilePath(s2, "other.jpg")
	if err := u.Stage(f.Repo, a, staged2, []byte("DIFFERENT")); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Commit(f.Repo, a, staged2, target); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("commit over an original: %v", err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if snap["inbox/2026/12/photo.jpg"].Content != "abcdef" || snap[".lumilio/work/uploads/"+s2.String()+"/other.jpg"].Content != "DIFFERENT" {
		t.Error("a refused commit changed a file")
	}
	// a target that is not a media path is refused
	if _, err := u.Commit(f.Repo, a, staged2, mustPrivate(t, ".lumilio/trash/files/x")); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("private target: %v", err)
	}
	// RemoveStaged removes the file and the then-empty session directory
	if err := u.RemoveStaged(f.Repo, staged2); err != nil {
		t.Fatal(err)
	}
	if _, ok := repofstest.Snapshot(t, f.Dir)[".lumilio/work/uploads/"+s2.String()]; ok {
		t.Error("empty session directory kept")
	}
	if err := u.RemoveStaged(f.Repo, staged2); err != nil {
		t.Errorf("remove of a missing staged file: %v", err)
	}
}

func TestUploadChunkClaim(t *testing.T) {
	f := repofstest.New(t, "", "")
	u := f.Gen.Upload
	a := adm(f)
	sess := id.Nth(30)
	if err := u.StageChunk(f.Repo, a, sess, 0, []byte("partial-write"), false); err != nil {
		t.Fatal(err)
	}
	// an unclaimed second receive of the index is refused (exclusive create)
	if err := u.StageChunk(f.Repo, a, sess, 0, []byte("x"), false); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Errorf("unclaimed re-receive: %v", err)
	}
	// amendment 116: a claimed index opens truncating at 0600
	if err := u.StageChunk(f.Repo, a, sess, 0, []byte("whole"), true); err != nil {
		t.Fatal(err)
	}
	n := repofstest.Snapshot(t, f.Dir)[".lumilio/work/uploads/"+sess.String()+"/chunk-0"]
	if n.Content != "whole" || n.Mode != mode(0o600) {
		t.Errorf("claimed chunk: %q %v", n.Content, n.Mode)
	}
	// a claimed chunk of a session that has no directory yet creates it 0700
	if err := u.StageChunk(f.Repo, a, id.Nth(31), 2, []byte("c"), true); err != nil {
		t.Fatal(err)
	}
	if got := repofstest.Snapshot(t, f.Dir)[".lumilio/work/uploads/"+id.Nth(31).String()].Mode; got != fs.ModeDir|mode(0o700) {
		t.Errorf("session dir %v", got)
	}
	if err := u.StageChunk(f.Repo, a, sess, -1, nil, true); err == nil {
		t.Error("negative index")
	}
}

func TestUploadManifestAndQuarantine(t *testing.T) {
	f := repofstest.New(t, "", "")
	u := f.Gen.Upload
	a := adm(f)
	sess := id.Nth(40)
	m := repofs.UploadManifest{SessionID: sess.String(), Filename: "a.jpg", Status: "pending", CreatedAt: time.Unix(1, 0), LastActivity: time.Unix(1, 0)}
	if err := u.WriteManifest(f.Repo, a, sess, m); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	mp := ".lumilio/work/uploads/" + sess.String() + "/session.json"
	if snap[mp].Mode != mode(0o600) || !strings.Contains(snap[mp].Content, `"received_chunks":null`) || strings.HasSuffix(snap[mp].Content, "\n") {
		t.Errorf("manifest: %v %q", snap[mp].Mode, snap[mp].Content)
	}
	if n := len(snap) - len(repofstest.Snapshot(t, f.Dir)); n != 0 {
		t.Fatal(n)
	}
	// the temp of the atomic write is gone
	for name := range snap {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") {
			t.Errorf("leftover temp %s", name)
		}
	}
	// a rewrite replaces the manifest atomically
	m.Status = "uploading"
	if err := u.WriteManifest(f.Repo, a, sess, m); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(repofstest.Snapshot(t, f.Dir)[mp].Content, `"status":"uploading"`) {
		t.Error("rewrite")
	}
	p, _ := repofs.UploadFilePath(sess, "a.jpg")
	if err := u.Stage(f.Repo, a, p, []byte("bytes")); err != nil {
		t.Fatal(err)
	}
	// quarantine moves the whole session; quarantine/ appears lazily 0700
	if _, ok := repofstest.Snapshot(t, f.Dir)[".lumilio/quarantine"]; ok {
		t.Fatal("quarantine exists before it is needed")
	}
	if err := u.Quarantine(f.Repo, a, sess); err != nil {
		t.Fatal(err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	q := ".lumilio/quarantine/uploads/" + sess.String()
	if snap[".lumilio/quarantine"].Mode != fs.ModeDir|mode(0o700) || snap[q+"/a.jpg"].Content != "bytes" || snap[q+"/session.json"].Content == "" {
		t.Errorf("quarantine: %v", repofstest.Names(snap))
	}
	if _, ok := snap[".lumilio/work/uploads/"+sess.String()]; ok {
		t.Error("the session stayed in work/")
	}
	// a second quarantine of the same session id is refused, nothing replaced
	if err := u.WriteManifest(f.Repo, a, sess, m); err != nil {
		t.Fatal(err)
	}
	if err := u.Quarantine(f.Repo, a, sess); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Errorf("second quarantine: %v", err)
	}
	if err := u.RemoveSession(f.Repo, sess); err != nil {
		t.Fatal(err)
	}
	if err := u.RemoveSession(f.Repo, sess); err != nil {
		t.Errorf("remove of a gone session: %v", err)
	}
	if repofstest.Snapshot(t, f.Dir)[q+"/a.jpg"].Content != "bytes" {
		t.Error("RemoveSession reached quarantine")
	}
}

func TestCreateNewIsExclusive(t *testing.T) {
	f := repofstest.New(t, "", "")
	a := adm(f)
	p := media(t, "inbox/a/b/c.jpg")
	if err := f.Gen.Upload.CreateNew(f.Repo, a, p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := f.Gen.Upload.CreateNew(f.Repo, a, p, []byte("two")); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("%v", err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap["inbox/a/b/c.jpg"].Content != "one" || snap["inbox/a/b/c.jpg"].Mode != mode(0o600) || snap["inbox/a/b"].Mode != fs.ModeDir|mode(0o755) {
		t.Errorf("%+v", snap["inbox/a/b/c.jpg"])
	}
	if err := f.Gen.Upload.CreateNew(f.Repo, a, mustPrivate(t, ".lumilio/x"), nil); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("private path: %v", err)
	}
}

func ident(t *testing.T, path string) (uint64, uint64) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	return uint64(st.Dev), uint64(st.Ino) //nolint:unconvert // int32 on other unixes
}

func TestTrashFSDeleteRestoreAndIdentity(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	tr := f.Gen.Trash
	f.Write(t, "inbox/photo-a.jpg", "original", 0o600)
	orig := media(t, "inbox/photo-a.jpg")
	tid := id.Nth(50)
	trashed, _ := repofs.TrashFilePath(tid, "photo-a.jpg")
	// delete: info + dir, then the move
	if err := tr.MakeTrashDir(f.Repo, tid); err != nil {
		t.Fatal(err)
	}
	rec := repofs.TrashRecord{TrashID: tid, RepositoryID: f.Repo.ID, OriginalPath: orig.String(), AssetID: id.Nth(51), ContentHash: "ab", Size: 8, DeletedAt: time.Unix(1700000000, 0), Actor: "web:user:1"}
	if err := tr.WriteInfo(f.Repo, rec); err != nil {
		t.Fatal(err)
	}
	dev, ino := ident(t, filepath.Join(f.Dir, "inbox/photo-a.jpg"))
	moved, err := tr.MoveNoReplace(f.Repo, orig, trashed)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Dev != dev || moved.Ino != ino || moved.Size != 8 {
		t.Errorf("identity %+v, want dev %d ino %d", moved, dev, ino)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	base := ".lumilio/trash/files/" + tid.String()
	if _, ok := snap["inbox/photo-a.jpg"]; ok {
		t.Error("the source is still there")
	}
	if snap[base].Mode != fs.ModeDir|mode(0o700) || snap[base+"/photo-a.jpg"].Content != "original" || snap[base+"/photo-a.jpg"].Mode != mode(0o600) {
		t.Errorf("trashed: %v", repofstest.Names(snap))
	}
	if snap[".lumilio/trash/info/"+tid.String()+".json"].Mode != mode(0o600) {
		t.Errorf("info mode %v", snap[".lumilio/trash/info/"+tid.String()+".json"].Mode)
	}
	// the info record round-trips through the lister; a stray file is reported, not parsed
	f.Write(t, ".lumilio/trash/info/broken.json", "{", 0o600)
	recs, bad, err := tr.ListInfo(f.Repo)
	if err != nil || len(recs) != 1 || recs[0].Record.TrashID != tid || !reflect.DeepEqual(bad, []string{"broken.json"}) {
		t.Fatalf("%+v %v %v", recs, bad, err)
	}
	if e, err := tr.StatTrashed(f.Repo, tid, "photo-a.jpg"); err != nil || e.Size != 8 || e.Kind != repofs.KindFile {
		t.Errorf("%+v %v", e, err)
	}

	// restore: the move back; then a rollback of it (MoveBack) with the right file
	m2, err := tr.MoveNoReplace(f.Repo, trashed, orig)
	if err != nil || !m2.Same(moved) {
		t.Fatalf("restore: %+v %v", m2, err)
	}
	if err := tr.MoveBack(f.Repo, orig, trashed, m2); err != nil {
		t.Fatalf("rollback of the file we moved: %v", err)
	}
	if repofstest.Snapshot(t, f.Dir)[base+"/photo-a.jpg"].Content != "original" {
		t.Error("rollback did not put the file back")
	}

	// amendment 052: a rollback finds another file at the restored path and leaves it
	m3, err := tr.MoveNoReplace(f.Repo, trashed, orig)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.Dir, "inbox/photo-a.jpg")); err != nil {
		t.Fatal(err)
	}
	f.Write(t, "inbox/photo-a.jpg", "the user's other file", 0o644)
	if err := tr.MoveBack(f.Repo, orig, trashed, m3); !errors.Is(err, repofs.ErrIdentityChanged) {
		t.Fatalf("rollback over a user's file: %v", err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if snap["inbox/photo-a.jpg"].Content != "the user's other file" {
		t.Error("the user's file was moved into the trash")
	}
	if _, ok := snap[base+"/photo-a.jpg"]; ok {
		t.Error("the user's file is in the trash")
	}
}

func TestTrashMoveNeverReplaces(t *testing.T) {
	f := repofstest.New(t, "", "")
	tr := f.Gen.Trash
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	tid := id.Nth(60)
	if err := tr.MakeTrashDir(f.Repo, tid); err != nil {
		t.Fatal(err)
	}
	f.Write(t, ".lumilio/trash/files/"+tid.String()+"/a.jpg", "ALREADY", 0o600)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	if _, err := tr.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("into an occupied trash path: %v", err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap["inbox/a.jpg"].Content != "A" || snap[".lumilio/trash/files/"+tid.String()+"/a.jpg"].Content != "ALREADY" {
		t.Error("a refused move changed a file")
	}
	// out of the trash onto a file that appeared at the restored path
	if _, err := tr.MoveNoReplace(f.Repo, trashed, media(t, "inbox/a.jpg")); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("restore over a file: %v", err)
	}
	if repofstest.Snapshot(t, f.Dir)["inbox/a.jpg"].Content != "A" {
		t.Error("restore replaced a file")
	}
	// the move is for these two directions only
	for _, mv := range [][2]repofs.Path{
		{media(t, "inbox/a.jpg"), media(t, "inbox/b.jpg")},
		{media(t, "inbox/a.jpg"), mustPrivate(t, ".lumilio/cache/artifacts/x")},
		{mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), media(t, "inbox/c.jpg")},
		{trashed, mustPrivate(t, ".lumilio/trash/files/"+tid.String()+"/b")},
	} {
		if _, err := tr.MoveNoReplace(f.Repo, mv[0], mv[1]); !errors.Is(err, repofs.ErrPathNamespace) {
			t.Errorf("%s -> %s: %v", mv[0], mv[1], err)
		}
	}
	// a directory is not moved
	if err := os.Mkdir(filepath.Join(f.Dir, "inbox/dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.MoveNoReplace(f.Repo, media(t, "inbox/dir"), mustPrivate(t, ".lumilio/trash/files/"+tid.String()+"/dir")); !errors.Is(err, repofs.ErrEntryUnsupported) {
		t.Errorf("directory: %v", err)
	}
	// a missing source
	if _, err := tr.MoveNoReplace(f.Repo, media(t, "inbox/none.jpg"), mustPrivate(t, ".lumilio/trash/files/"+tid.String()+"/none.jpg")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestTrashMoveRefusesAFileThatIsAlreadyBothNames(t *testing.T) {
	f := repofstest.New(t, "", "")
	tr := f.Gen.Trash
	tid := id.Nth(61)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	if err := tr.MakeTrashDir(f.Repo, tid); err != nil {
		t.Fatal(err)
	}
	// the crash left the file under both names: a move is not the one that finishes it
	if err := os.Link(filepath.Join(f.Dir, "inbox/a.jpg"), filepath.Join(f.Dir, ".lumilio/trash/files/"+tid.String()+"/a.jpg")); err != nil {
		t.Fatal(err)
	}
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	if _, err := tr.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("same file under both names: %v", err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap["inbox/a.jpg"].Content != "A" || snap[".lumilio/trash/files/"+tid.String()+"/a.jpg"].Content != "A" {
		t.Errorf("a refused move changed the tree: %v", repofstest.Names(snap))
	}
	// F11: recovery drops the duplicate name only when it is the same file
	other := media(t, "inbox/other.jpg")
	f.Write(t, "inbox/other.jpg", "O", 0o600)
	if err := tr.DropDuplicateLink(f.Repo, trashed, other); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("a different file: %v", err)
	}
	if err := tr.DropDuplicateLink(f.Repo, trashed, media(t, "inbox/a.jpg")); err != nil {
		t.Fatal(err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if _, ok := snap["inbox/a.jpg"]; ok || snap[".lumilio/trash/files/"+tid.String()+"/a.jpg"].Content != "A" || snap["inbox/other.jpg"].Content != "O" {
		t.Errorf("%v", repofstest.Names(snap))
	}
	if err := tr.DropDuplicateLink(f.Repo, trashed, media(t, "inbox/a.jpg")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a name already gone: %v", err)
	}
}

func TestTrashMoveIntoAMissingTrashDirectoryIsRefused(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	trashed, _ := repofs.TrashFilePath(id.Nth(62), "a.jpg")
	if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("no trash directory: %v", err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap["inbox/a.jpg"].Content != "A" {
		t.Error("the file moved")
	}
	for name := range snap {
		if strings.Contains(name, id.Nth(62).String()) {
			t.Errorf("a trash directory was created: %s", name)
		}
	}
	// a restore creates the parents of the media path (F6, 0755)
	tid := id.Nth(63)
	_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
	back, _ := repofs.TrashFilePath(tid, "b.jpg")
	f.Write(t, ".lumilio/trash/files/"+tid.String()+"/b.jpg", "B", 0o600)
	if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, back, media(t, "inbox/new/dir/b.jpg")); err != nil {
		t.Fatal(err)
	}
	if n := repofstest.Snapshot(t, f.Dir)["inbox/new/dir"]; n.Mode != fs.ModeDir|mode(0o755) {
		t.Errorf("restore parents: %v", n.Mode)
	}
}

// linkThenBlockSource links for real, then replaces the source name by a
// directory that is not empty, so the unlink that follows cannot succeed.
func linkThenBlockSource(dir string) func(*os.Root, string, string) error {
	return func(root *os.Root, from, to string) error {
		if err := root.Link(from, to); err != nil {
			return err
		}
		src := filepath.Join(dir, from)
		if err := os.Remove(src); err != nil {
			return err
		}
		if err := os.Mkdir(src, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(src, "x"), []byte("x"), 0o644)
	}
}

func TestMoveRemovesTheSecondNameWhenTheUnlinkFails(t *testing.T) {
	var dir string
	f := repofstest.New(t, "", "", repofstest.WithLink(func(root *os.Root, from, to string) error {
		return linkThenBlockSource(dir)(root, from, to)
	}))
	dir = f.Dir
	tid := id.Nth(64)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); err == nil {
		t.Fatal("a move whose unlink failed reported success")
	}
	if _, err := os.Lstat(filepath.Join(f.Dir, ".lumilio/trash/files/"+tid.String()+"/a.jpg")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the second name stayed: %v", err)
	}
}

func noLinkVolume(*os.Root, string, string) error { return syscall.EPERM }

func TestTrashMovesByRenameWhenTheLinkIsRefused(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume))
	tid := id.Nth(65)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	rel := ".lumilio/trash/files/" + tid.String() + "/a.jpg"
	out, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed)
	if err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if _, ok := snap["inbox/a.jpg"]; ok || snap[rel].Content != "A" {
		t.Fatalf("%v", repofstest.Names(snap))
	}
	st, err := os.Lstat(filepath.Join(f.Dir, rel))
	if err != nil || out.Ino == 0 || out.Size != st.Size() || out.MtimeNs != st.ModTime().UnixNano() {
		t.Errorf("identity %+v from the destination: %v", out, err)
	}
	// and back, by the same rename
	if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, trashed, media(t, "inbox/a.jpg")); err != nil {
		t.Fatal(err)
	}
	if repofstest.Snapshot(t, f.Dir)["inbox/a.jpg"].Content != "A" {
		t.Error("the file did not come back")
	}
}

func TestTrashRenameKeepsATakenDestination(t *testing.T) {
	// a name taken before the call, and a name taken between the check and the
	// rename (the seam answers fs.ErrExist): both are ErrDestinationExists and
	// nothing is replaced.
	for _, answer := range []error{nil, &os.LinkError{Op: "renameat", Err: fs.ErrExist}} {
		var opts []repofstest.Option
		opts = append(opts, repofstest.WithLink(noLinkVolume))
		if answer != nil {
			opts = append(opts, repofstest.WithRenameNoReplace(func(*os.File, string, *os.File, string) error { return answer }))
		}
		f := repofstest.New(t, "", "", opts...)
		tid := id.Nth(70)
		f.Write(t, "inbox/a.jpg", "A", 0o600)
		_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
		trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
		rel := ".lumilio/trash/files/" + tid.String() + "/a.jpg"
		if answer == nil {
			f.Write(t, rel, "OLD", 0o600)
		}
		if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, repofs.ErrDestinationExists) {
			t.Fatalf("%v", err)
		}
		snap := repofstest.Snapshot(t, f.Dir)
		if snap["inbox/a.jpg"].Content != "A" {
			t.Error("the source moved")
		}
		if answer == nil && snap[rel].Content != "OLD" {
			t.Error("the taken destination was replaced")
		}
	}
}

func TestTrashRenameRefusesWhenTheFilesystemCannotRefuseToReplace(t *testing.T) {
	calls := 0
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume),
		repofstest.WithRenameNoReplace(func(*os.File, string, *os.File, string) error {
			calls++
			return &os.LinkError{Op: "renameat", Err: errors.ErrUnsupported}
		}))
	tid := id.Nth(65)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	before := repofstest.Snapshot(t, f.Dir)
	if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, repofs.ErrEntryUnsupported) {
		t.Fatalf("%v", err)
	}
	if calls != 1 || !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Errorf("calls %d, or a refused move touched the tree", calls)
	}
}

func TestTrashRenameIntoAMissingTrashDirectoryIsRefused(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume))
	tid := id.Nth(71)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a move into a missing trash directory: %v", err)
	}
	if repofstest.Snapshot(t, f.Dir)["inbox/a.jpg"].Content != "A" {
		t.Error("the source moved")
	}
}

func TestMovesWithACopyFallbackNeverRename(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume),
		repofstest.WithRenameNoReplace(func(*os.File, string, *os.File, string) error {
			t.Error("a move with a copy fallback called the no-replace rename")
			return errors.ErrUnsupported
		}))
	p, _ := repofs.UploadFilePath(id.Nth(72), "a.jpg")
	if err := f.Gen.Upload.Stage(f.Repo, adm(f), p, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Gen.Upload.Commit(f.Repo, adm(f), p, media(t, "inbox/a.jpg")); err != nil {
		t.Fatal(err)
	}
}

func TestCommitCopiesOnAVolumeWithoutLinks(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume))
	u := f.Gen.Upload
	a := adm(f)
	sess := id.Nth(66)
	p, _ := repofs.UploadFilePath(sess, "a.jpg")
	if err := u.Stage(f.Repo, a, p, []byte("bytes")); err != nil {
		t.Fatal(err)
	}
	target := media(t, "inbox/2026/a.jpg")
	if _, err := u.Commit(f.Repo, a, p, target); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap["inbox/2026/a.jpg"].Content != "bytes" || snap["inbox/2026"].Mode != fs.ModeDir|mode(0o755) {
		t.Errorf("%v", repofstest.Names(snap))
	}
	if _, ok := snap[".lumilio/work/uploads/"+sess.String()]; ok {
		t.Error("the staged file or its session stayed")
	}
	// a taken destination is refused and the source stays
	p2, _ := repofs.UploadFilePath(id.Nth(67), "b.jpg")
	if err := u.Stage(f.Repo, a, p2, []byte("other")); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Commit(f.Repo, a, p2, target); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Fatalf("%v", err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if snap["inbox/2026/a.jpg"].Content != "bytes" || snap[".lumilio/work/uploads/"+id.Nth(67).String()+"/b.jpg"].Content != "other" {
		t.Errorf("%v", repofstest.Names(snap))
	}
}

func TestPublishByRenameOnAVolumeWithoutLinks(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume))
	art := repofs.ArtifactID{SourceFence: "c1", Stage: "derivatives", PipelineVersion: "v1", Name: "small.webp"}
	adopted, err := f.Gen.Artifacts.Publish(f.Repo, art, []byte("first"))
	if err != nil || adopted {
		t.Fatalf("%v %v", adopted, err)
	}
	adopted, err = f.Gen.Artifacts.Publish(f.Repo, art, []byte("second"))
	if err != nil || !adopted {
		t.Fatalf("a retry adopts the first file: %v %v", adopted, err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap[".lumilio/cache/artifacts/c1/derivatives/v1/small.webp"].Content != "first" {
		t.Error("the first file was replaced")
	}
	for name := range snap {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") && snap[name].Mode.IsRegular() {
			t.Errorf("leftover temp %s", name)
		}
	}
	// Studio re-association publishes the same way
	if err := f.Gen.Lifecycle.PublishStudio(f.Repo, id.Nth(9), []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.Gen.Lifecycle.PublishStudio(f.Repo, id.Nth(9), []byte(`{"a":2}`)); !errors.Is(err, repofs.ErrImmutableConflict) {
		t.Errorf("%v", err)
	}
}

func TestQuarantinedStagedFilesAreKept(t *testing.T) {
	f := repofstest.New(t, "", "")
	u := f.Gen.Upload
	a := adm(f)
	sess := id.Nth(68)
	q, err := repofs.ParseStaged(".lumilio/quarantine/uploads/" + sess.String() + "/a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	f.Write(t, ".lumilio/quarantine/uploads/"+sess.String()+"/a.jpg", "kept", 0o600)
	before := repofstest.Snapshot(t, f.Dir)
	if err := u.RemoveStaged(f.Repo, q); err != nil {
		t.Errorf("RemoveStaged of a quarantined file is a no-op: %v", err)
	}
	if err := u.Append(f.Repo, a, q, []byte("x")); !errors.Is(err, repofs.ErrStagedQuarantined) {
		t.Errorf("Append: %v", err)
	}
	if err := u.Stage(f.Repo, a, q, []byte("x")); !errors.Is(err, repofs.ErrStagedQuarantined) {
		t.Errorf("Stage: %v", err)
	}
	if _, err := u.Commit(f.Repo, a, q, media(t, "inbox/a.jpg")); !errors.Is(err, repofs.ErrStagedQuarantined) {
		t.Errorf("Commit: %v", err)
	}
	if after := repofstest.Snapshot(t, f.Dir); !reflect.DeepEqual(before, after) {
		t.Errorf("a quarantined file was touched: %v", repofstest.Names(after))
	}
}

func TestQuarantineOfAMissingOrEmptySessionIsANoOp(t *testing.T) {
	f := repofstest.New(t, "", "")
	a := adm(f)
	if err := f.Gen.Upload.Quarantine(f.Repo, a, id.Nth(69)); err != nil {
		t.Errorf("missing session: %v", err)
	}
	if err := os.Mkdir(filepath.Join(f.Dir, ".lumilio/work/uploads/"+id.Nth(70).String()), 0o700); err != nil {
		t.Fatal(err)
	}
	before := repofstest.Snapshot(t, f.Dir)
	if err := f.Gen.Upload.Quarantine(f.Repo, a, id.Nth(70)); err != nil {
		t.Errorf("empty session: %v", err)
	}
	if after := repofstest.Snapshot(t, f.Dir); !reflect.DeepEqual(before, after) {
		t.Errorf("a no-op changed the tree: %v", repofstest.Names(after))
	}
}

func TestTrashRemove(t *testing.T) {
	f := repofstest.New(t, "", "")
	tr := f.Gen.Trash
	tid := id.Nth(70)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	f.Write(t, "inbox/keep.jpg", "K", 0o600)
	_ = tr.MakeTrashDir(f.Repo, tid)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	if _, err := tr.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); err != nil {
		t.Fatal(err)
	}
	_ = tr.WriteInfo(f.Repo, repofs.TrashRecord{TrashID: tid, RepositoryID: f.Repo.ID, OriginalPath: "inbox/a.jpg", AssetID: id.Nth(71), ContentHash: "ab", DeletedAt: time.Unix(1, 0)})
	// F8 is non-recursive: the record of a file still in the trash is refused
	if err := tr.RemoveRecord(f.Repo, tid); err == nil {
		t.Fatal("RemoveRecord removed a trash directory that holds a file")
	}
	if snap := repofstest.Snapshot(t, f.Dir); snap[".lumilio/trash/files/"+tid.String()+"/a.jpg"].Content != "A" {
		t.Fatal("RemoveRecord touched the trashed file")
	}
	if err := tr.Unlink(f.Repo, tid, "a.jpg"); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	for name := range snap {
		if strings.Contains(name, tid.String()) {
			t.Errorf("%s remains", name)
		}
	}
	if snap["inbox/keep.jpg"].Content != "K" || snap[".lumilio/trash/files"].Mode == 0 {
		t.Error("purge reached beyond the trashed file")
	}
	if err := tr.Unlink(f.Repo, tid, "a.jpg"); err != nil {
		t.Errorf("already gone: %v", err)
	}
	if err := tr.RemoveRecord(f.Repo, tid); err != nil {
		t.Errorf("already gone: %v", err)
	}
	if err := tr.RemoveInfo(f.Repo, tid); err != nil {
		t.Errorf("already gone: %v", err)
	}
	// a restore finish: the file is out, the record goes info first, then directory
	tid2 := id.Nth(72)
	f.Write(t, "inbox/b.jpg", "B", 0o600)
	_ = tr.MakeTrashDir(f.Repo, tid2)
	_ = tr.WriteInfo(f.Repo, repofs.TrashRecord{TrashID: tid2, RepositoryID: f.Repo.ID, OriginalPath: "inbox/b.jpg", AssetID: id.Nth(73), ContentHash: "ab", DeletedAt: time.Unix(1, 0)})
	if err := tr.RemoveRecord(f.Repo, tid2); err != nil {
		t.Fatal(err)
	}
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.Contains(name, tid2.String()) {
			t.Errorf("%s remains", name)
		}
	}
}

func TestArtifactFS(t *testing.T) {
	f := repofstest.New(t, "", "")
	af := f.Gen.Artifacts
	art := repofs.ArtifactID{SourceFence: "content-1", Stage: "derivatives", PipelineVersion: "asset-v1", Name: "small.webp"}
	adopted, err := af.Publish(f.Repo, art, []byte("first"))
	if err != nil || adopted {
		t.Fatalf("%v %v", adopted, err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	base := ".lumilio/cache/artifacts/content-1/derivatives/asset-v1"
	if snap[base+"/small.webp"].Content != "first" || snap[base+"/small.webp"].Mode != mode(0o644) || snap[base].Mode != fs.ModeDir|mode(0o755) {
		t.Errorf("%+v", snap[base+"/small.webp"])
	}
	// a retry with the same bytes adopts; with other bytes it adopts the first file too: nothing is replaced
	for _, data := range []string{"first", "second"} {
		adopted, err = af.Publish(f.Repo, art, []byte(data))
		if err != nil || !adopted {
			t.Fatalf("retry %q: %v %v", data, adopted, err)
		}
	}
	if repofstest.Snapshot(t, f.Dir)[base+"/small.webp"].Content != "first" {
		t.Error("an artifact was replaced")
	}
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") {
			t.Errorf("leftover temp %s", name)
		}
	}
	if _, err := af.Publish(f.Repo, repofs.ArtifactID{SourceFence: "../x", Stage: "s", PipelineVersion: "v", Name: "n"}, nil); err == nil {
		t.Error("a path segment with .. accepted")
	}
	if _, err := af.Publish(f.Repo, repofs.ArtifactID{SourceFence: "a", Stage: "", PipelineVersion: "v", Name: "n"}, nil); err == nil {
		t.Error("an empty segment accepted")
	}
	list, err := af.List(f.Repo)
	if err != nil || len(list) != 1 || list[0].ID != art || list[0].Size != 5 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := af.Remove(f.Repo, art); err != nil {
		t.Fatal(err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if _, ok := snap[".lumilio/cache/artifacts/content-1"]; ok {
		t.Error("empty parents kept")
	}
	if _, ok := snap[".lumilio/cache/artifacts"]; !ok {
		t.Error("cache/artifacts removed")
	}
	if err := af.Remove(f.Repo, art); err != nil {
		t.Errorf("already gone: %v", err)
	}
}

func TestSidecarFS(t *testing.T) {
	f := repofstest.New(t, "", "")
	sc := f.Gen.Sidecars
	entry := media(t, "inbox/photo-a.jpg")
	four := 4
	rec := repofs.SidecarRecord{SidecarContent: repofs.SidecarContent{HashAlgorithm: "blake3-v1", ContentHash: "00ff", Size: 9},
		SidecarFacts: repofs.SidecarFacts{Rating: &four, Liked: true, Tags: []string{"kept"}}, UpdatedAt: time.Unix(1700000000, 0)}
	if skip, err := sc.WriteSidecar(f.Repo, entry, rec); err != nil || skip != "" {
		t.Fatal(skip, err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	n := snap[".lumilio/user/assets/inbox/photo-a.jpg.json"]
	if n.Mode != mode(0o644) || snap[".lumilio/user/assets/inbox"].Mode != fs.ModeDir|mode(0o755) || !strings.HasSuffix(n.Content, "}\n") {
		t.Errorf("%v %q", n.Mode, n.Content)
	}
	got, err := sc.ReadSidecar(f.Repo, entry, rec.SidecarContent)
	if err != nil || *got.Rating != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	// applied only when the content identity matches
	other := rec.SidecarContent
	other.Size++
	if _, err := sc.ReadSidecar(f.Repo, entry, other); !errors.Is(err, repofs.ErrContentMismatch) {
		t.Errorf("other content: %v", err)
	}
	if _, err := sc.ReadSidecar(f.Repo, media(t, "inbox/none.jpg"), rec.SidecarContent); !errors.Is(err, repofs.ErrNoSidecar) {
		t.Errorf("no sidecar: %v", err)
	}
	// rewrite replaces atomically; no temp is left
	rec.Liked = false
	if _, err := sc.WriteSidecar(f.Repo, entry, rec); err != nil {
		t.Fatal(err)
	}
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") {
			t.Errorf("leftover temp %s", name)
		}
	}
	// delete removes the now-empty parents, up to but not including user/assets
	deep := media(t, "inbox/2026/12/x.jpg")
	if _, err := sc.WriteSidecar(f.Repo, deep, rec); err != nil {
		t.Fatal(err)
	}
	if skip, err := sc.DeleteSidecar(f.Repo, deep); err != nil || skip != "" {
		t.Fatal(skip, err)
	}
	snap = repofstest.Snapshot(t, f.Dir)
	if _, ok := snap[".lumilio/user/assets/inbox/2026"]; ok {
		t.Error("empty parents kept")
	}
	if _, ok := snap[".lumilio/user/assets/inbox/photo-a.jpg.json"]; !ok {
		t.Error("a sibling's sidecar was removed")
	}
	if skip, err := sc.DeleteSidecar(f.Repo, entry); err != nil || skip != "" {
		t.Fatal(skip, err)
	}
	if _, ok := repofstest.Snapshot(t, f.Dir)[".lumilio/user/assets"]; !ok {
		t.Error("user/assets removed")
	}
	if skip, err := sc.DeleteSidecar(f.Repo, entry); err != nil || skip != "" {
		t.Errorf("delete of an absent sidecar: %v %v", skip, err)
	}
	// skips: a name over 255 bytes, and a path something else occupies
	long := media(t, "inbox/"+strings.Repeat("a", 251))
	if skip, err := sc.WriteSidecar(f.Repo, long, rec); err != nil || skip != repofs.SkipNameTooLong {
		t.Errorf("long: %q %v", skip, err)
	}
	if skip, _ := sc.DeleteSidecar(f.Repo, long); skip != repofs.SkipNameTooLong {
		t.Errorf("long delete: %q", skip)
	}
	if err := os.MkdirAll(filepath.Join(f.Dir, ".lumilio/user/assets/inbox/blocked.jpg.json/inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := repofstest.Snapshot(t, f.Dir)
	blocked := media(t, "inbox/blocked.jpg")
	if skip, err := sc.WriteSidecar(f.Repo, blocked, rec); err != nil || skip != repofs.SkipPathObstructed {
		t.Errorf("obstructed write: %q %v", skip, err)
	}
	if skip, err := sc.DeleteSidecar(f.Repo, blocked); err != nil || skip != repofs.SkipPathObstructed {
		t.Errorf("obstructed delete: %q %v", skip, err)
	}
	if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Error("a skip removed, truncated or renamed something")
	}
	// a file where a directory of the path should be obstructs too
	f.Write(t, ".lumilio/user/assets/file-in-the-way", "x", 0o644)
	if skip, _ := sc.WriteSidecar(f.Repo, media(t, "file-in-the-way/x.jpg"), rec); skip != repofs.SkipPathObstructed {
		t.Errorf("file in the way: %q", skip)
	}
}

func TestStudioFS(t *testing.T) {
	f := repofstest.New(t, "", "")
	a := id.Nth(80)
	data := []byte(`{"version":1}`) // the API's bytes: no trailing newline, not re-encoded
	if err := f.Gen.Sidecars.WriteStudio(f.Repo, a, data); err != nil {
		t.Fatal(err)
	}
	n := repofstest.Snapshot(t, f.Dir)[".lumilio/user/studio/"+a.String()+".lumilio-sidecar"]
	if n.Content != string(data) || n.Mode != mode(0o644) {
		t.Errorf("%+v", n)
	}
	got, err := f.Gen.Sidecars.ReadStudio(f.Repo, a)
	if err != nil || string(got) != string(data) {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := f.Gen.Sidecars.ReadStudio(f.Repo, id.Nth(81)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	// SidecarFS has no function that removes or renames a Studio record: a
	// rewrite replaces the bytes in place, never another name.
	if err := f.Gen.Sidecars.WriteStudio(f.Repo, a, []byte(`{"version":1,"x":1}`)); err != nil {
		t.Fatal(err)
	}
	if len(repofstest.Snapshot(t, f.Dir)[".lumilio/user/studio/"+a.String()+".lumilio-sidecar"].Content) != len(`{"version":1,"x":1}`) {
		t.Error("rewrite")
	}
	if err := f.Gen.Sidecars.WriteStudio(f.Repo, id.ID{}, data); err == nil {
		t.Error("zero asset")
	}
}

func TestScanFS(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "hello", 0o600)
	if err := os.Symlink("a.jpg", filepath.Join(f.Dir, "inbox/link.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("inbox", filepath.Join(f.Dir, "dirlink")); err != nil {
		t.Fatal(err)
	}
	es, err := f.Scan.ReadDir(f.Repo, media(t, "inbox"))
	if err != nil || len(es) != 2 {
		t.Fatalf("%+v %v", es, err)
	}
	kinds := map[string]repofs.EntryKind{}
	for _, e := range es {
		kinds[e.Name] = e.Kind
	}
	if kinds["a.jpg"] != repofs.KindFile || kinds["link.jpg"] != repofs.KindSymlink {
		t.Errorf("kinds %v", kinds)
	}
	top, err := f.Scan.ReadDir(f.Repo, repofs.Path{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range top {
		if e.Name == "dirlink" && e.Kind != repofs.KindSymlink {
			t.Errorf("a symlink to a directory is a symlink, not a directory: %v", e.Kind)
		}
	}
	e, err := f.Scan.Lstat(f.Repo, media(t, "inbox/a.jpg"))
	if err != nil || e.Size != 5 || e.Kind != repofs.KindFile || e.Identity.Ino == 0 {
		t.Fatalf("%+v %v", e, err)
	}
	h, err := f.Scan.Hash(f.Repo, media(t, "inbox/a.jpg"))
	if err != nil || h.Algorithm != "blake3-v1" || len(h.Hash) != 64 || h.Size != 5 {
		t.Fatalf("%+v %v", h, err)
	}
	// BLAKE3 of "hello"
	if h.Hash != "ea8f163db38682925e4491c5e58d4bb3506ef8c14eb78a86e908c5624a67200f" {
		t.Errorf("hash %s", h.Hash)
	}
	if _, err := f.Scan.Hash(f.Repo, media(t, "inbox")); !errors.Is(err, repofs.ErrEntryUnsupported) {
		t.Errorf("hash of a directory: %v", err)
	}
	// os.Root confines: a symlink out of the Repository is not followed
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.Dir, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Reads.ReadAll(f.Repo, media(t, "escape/secret"), 0); err == nil {
		t.Error("a read escaped the Repository through a symlink")
	}
}

func TestProveAbsent(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/here.jpg", "x", 0o600)
	f.Write(t, "inbox/file", "x", 0o600)
	f.Write(t, "inbox/sub/in.jpg", "x", 0o600)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.Dir, "inbox", "link")); err != nil {
		t.Fatal(err)
	}
	prove := func(p string, k repofs.EntryKind) (proof.Absence, error) {
		return f.Scan.ProveAbsent(f.Repo, media(t, p), k)
	}
	rid := f.Repo.ID

	pr, err := prove("inbox/gone.jpg", repofs.KindFile)
	if err != nil || !pr.Valid() || pr.Dir() || !pr.Covers(rid, "inbox/gone.jpg", false) || pr.Covers(rid, "inbox/gone.jpg", true) ||
		pr.Covers(rid, "inbox/other.jpg", false) || pr.Covers(id.Nth(1), "inbox/gone.jpg", false) {
		t.Fatalf("file gone: %+v %v", pr, err)
	}
	// a directory row whose directory is gone: the proof covers the subtree
	pr, err = prove("inbox/gonedir", repofs.KindDir)
	if err != nil || !pr.Valid() || !pr.Dir() || !pr.Covers(rid, "inbox/gonedir", true) || !pr.Covers(rid, "inbox/gonedir/x/y.jpg", false) ||
		pr.Covers(rid, "inbox/gonedir", false) || pr.Covers(rid, "inbox/gonedirx", true) {
		t.Fatalf("directory gone: %+v %v", pr, err)
	}
	// a non-directory ancestor (ENOTDIR) and a symlinked ancestor prove absence
	for _, p := range []string{"inbox/file/child.jpg", "inbox/file/a/b.jpg", "inbox/link/child.jpg"} {
		if pr, err := prove(p, repofs.KindFile); err != nil || !pr.Valid() {
			t.Errorf("%s: %v", p, err)
		}
	}
	// the path holds the other kind: the row's kind is absent
	if pr, err := prove("inbox/sub", repofs.KindFile); err != nil || !pr.Valid() || pr.Dir() || !pr.Covers(rid, "inbox/sub", false) {
		t.Errorf("file row, directory there: %+v %v", pr, err)
	}
	if pr, err := prove("inbox/file", repofs.KindDir); err != nil || !pr.Valid() || !pr.Dir() || !pr.Covers(rid, "inbox/file", true) {
		t.Errorf("directory row, file there: %+v %v", pr, err)
	}
	// present, of the row's kind: the bare ErrNotAbsent
	if pr, err := prove("inbox/sub", repofs.KindDir); !errors.Is(err, repofs.ErrNotAbsent) || errors.Unwrap(err) != nil || pr.Valid() {
		t.Errorf("directory present (want the bare error): %v", err)
	}
	if pr, err := prove("inbox/here.jpg", repofs.KindFile); !errors.Is(err, repofs.ErrNotAbsent) || errors.Unwrap(err) != nil || pr.Valid() {
		t.Errorf("file present (want the bare error): %v", err)
	}
	// only file and directory kinds are provable
	if pr, err := prove("inbox/gone.jpg", repofs.KindSymlink); !errors.Is(err, repofs.ErrEntryUnsupported) || pr.Valid() {
		t.Errorf("symlink kind: %v", err)
	}
	if pr, err := prove("inbox/gone.jpg", 0); !errors.Is(err, repofs.ErrEntryUnsupported) || pr.Valid() {
		t.Errorf("zero kind: %v", err)
	}
	// the marker must read valid after: corrupt, newer, absent or another Repository gives no proof
	marker := filepath.Join(f.Dir, ".lumiliorepo")
	good, _ := os.ReadFile(marker)
	for name, content := range map[string]string{
		"corrupt": "::", "newer": strings.Replace(string(good), `"1.0"`, `"2.0"`, 1),
		"other repository": strings.Replace(string(good), f.Repo.ID.String(), id.Nth(5).String(), 1),
	} {
		if err := os.WriteFile(marker, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if pr, err := prove("inbox/gone.jpg", repofs.KindFile); !errors.Is(err, repofs.ErrMarkerIdentity) || pr.Valid() {
			t.Errorf("%s marker: %v", name, err)
		}
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if pr, err := prove("inbox/gone.jpg", repofs.KindFile); !errors.Is(err, repofs.ErrOffline) || pr.Valid() {
		t.Errorf("no marker: %v", err)
	}
}

func TestReadsStreamAndPin(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "0123456789", 0o600)
	var got string
	var gotSize, gotMtime int64
	err := f.Reads.WithStream(f.Repo, media(t, "inbox/a.jpg"), func(r io.ReadSeeker, size, mtime int64) error {
		b, _ := io.ReadAll(r)
		got, gotSize, gotMtime = string(b), size, mtime
		_, err := r.Seek(2, io.SeekStart)
		return err
	})
	if err != nil || got != "0123456789" || gotSize != 10 || gotMtime == 0 {
		t.Fatalf("%q %d %d %v", got, gotSize, gotMtime, err)
	}
	var abs string
	if err := f.Reads.WithPinned(f.Repo, media(t, "inbox/a.jpg"), func(p string) error { abs = p; return nil }); err != nil || abs != filepath.Join(f.Dir, "inbox/a.jpg") {
		t.Fatalf("%q %v", abs, err)
	}
	if err := f.Reads.WithStream(f.Repo, media(t, "inbox"), func(io.ReadSeeker, int64, int64) error { return nil }); !errors.Is(err, repofs.ErrEntryUnsupported) {
		t.Errorf("stream of a directory: %v", err)
	}
	if _, err := f.Reads.ReadAll(f.Repo, media(t, "inbox/a.jpg"), 5); err == nil {
		t.Error("ReadAll ignored its bound")
	}
	if b, err := f.Reads.ReadAll(f.Repo, media(t, "inbox/a.jpg"), 10); err != nil || len(b) != 10 {
		t.Errorf("%v", err)
	}
	// the repo must be named: an empty one is refused, not guessed
	if _, err := f.Reads.ReadAll(repofs.Repo{}, media(t, "inbox/a.jpg"), 0); err == nil {
		t.Error("zero Repo")
	}
}

func TestGuardedMarkerWrite(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyCAS, repofs.DuplicateUUID)
	lc := f.Gen.Lifecycle
	renamed, _ := f.Marker.WithName("Renamed")
	if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, f.Marker.ID()); err != nil {
		t.Fatal(err)
	}
	rd := lc.ReadRepoMarker(f.Dir)
	if rd.State != repofs.MarkerValid || rd.Marker.Name() != "Renamed" || rd.Marker.Strategy() != repofs.StrategyCAS {
		t.Fatalf("%+v", rd)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if snap[".lumiliorepo"].Mode != mode(0o644) {
		t.Errorf("mode %v", snap[".lumiliorepo"].Mode)
	}
	for name := range snap {
		if strings.HasPrefix(name, ".lumilio-tmp-marker-") {
			t.Errorf("temp left: %s", name)
		}
	}
	// the live marker names another id: refused, nothing changes
	before, _ := os.ReadFile(filepath.Join(f.Dir, ".lumiliorepo"))
	if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, id.Nth(4242)); !errors.Is(err, repofs.ErrMarkerIdentity) {
		t.Errorf("expected id differs: %v", err)
	}
	// a corrupt or newer marker is never replaced (INV-50)
	for name, content := range map[string]string{"corrupt": "version: [", "newer": strings.Replace(string(before), `"1.0"`, `"2.0"`, 1)} {
		if err := os.WriteFile(filepath.Join(f.Dir, ".lumiliorepo"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, f.Marker.ID()); !errors.Is(err, repofs.ErrMarkerIdentity) {
			t.Errorf("%s: %v", name, err)
		}
		if got, _ := os.ReadFile(filepath.Join(f.Dir, ".lumiliorepo")); string(got) != content {
			t.Errorf("%s marker was replaced", name)
		}
	}
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.HasPrefix(name, ".lumilio-tmp-marker-") {
			t.Errorf("a refused write left %s", name)
		}
	}
	// absent marker: only an expected-absent write is allowed
	if err := os.Remove(filepath.Join(f.Dir, ".lumiliorepo")); err != nil {
		t.Fatal(err)
	}
	if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, f.Marker.ID()); !errors.Is(err, repofs.ErrMarkerIdentity) {
		t.Errorf("marker gone: %v", err)
	}
	if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, id.ID{}); err != nil {
		t.Errorf("expected absent: %v", err)
	}
	if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, id.ID{}); !errors.Is(err, repofs.ErrMarkerIdentity) {
		t.Errorf("expected absent but present: %v", err)
	}
	// a marker that is not a regular file is not replaced
	if err := os.Remove(filepath.Join(f.Dir, ".lumiliorepo")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.Dir, ".lumiliorepo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := lc.WriteRepoMarkerGuarded(f.Dir, renamed, f.Marker.ID()); !errors.Is(err, repofs.ErrMarkerIdentity) {
		t.Errorf("directory as marker: %v", err)
	}
	// a zero marker cannot be written
	if err := lc.WriteRepoMarkerGuarded(f.Dir, repofs.RepoMarker{}, id.ID{}); err == nil {
		t.Error("zero marker written")
	}
}

func TestMarkerReadStatesFromDisk(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	if rd := lc.ReadRepoMarker(f.Dir); rd.State != repofs.MarkerValid {
		t.Fatalf("%+v", rd)
	}
	if rd := lc.ReadRepoMarker(filepath.Join(f.Dir, "nowhere")); rd.State != repofs.MarkerAbsent {
		t.Errorf("absent: %s", rd.State)
	}
	if rd := lc.ReadRootMarker(f.Dir); rd.State != repofs.MarkerAbsent {
		t.Errorf("no root marker: %s", rd.State)
	}
	if os.Geteuid() != 0 {
		if err := os.Chmod(filepath.Join(f.Dir, ".lumiliorepo"), 0); err != nil {
			t.Fatal(err)
		}
		if rd := lc.ReadRepoMarker(f.Dir); rd.State != repofs.MarkerPermissionDenied {
			t.Errorf("denied: %s", rd.State)
		}
	}
	if err := os.Remove(filepath.Join(f.Dir, ".lumiliorepo")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.Dir, ".lumiliorepo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rd := lc.ReadRepoMarker(f.Dir); rd.State != repofs.MarkerUnknown {
		t.Errorf("a directory is neither absent nor denied: %s", rd.State)
	}
}

func TestRootMarkerIsWrittenOnce(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	dir := t.TempDir()
	m, _ := repofs.NewRootMarker(id.Nth(3), "Default storage", repofstest.Epoch)
	if err := lc.WriteRootMarker(dir, m); err != nil {
		t.Fatal(err)
	}
	if n := repofstest.Snapshot(t, dir)[".lumilioroot"]; n.Mode != mode(0o644) || !strings.HasPrefix(n.Content, "version: \"1.0\"\n") {
		t.Errorf("%+v", n)
	}
	// the old server never rewrites an existing marker, valid or not
	other, _ := repofs.NewRootMarker(id.Nth(4), "Other", repofstest.Epoch)
	if err := lc.WriteRootMarker(dir, other); !errors.Is(err, fs.ErrExist) {
		t.Errorf("rewrite: %v", err)
	}
	if rd := lc.ReadRootMarker(dir); rd.State != repofs.MarkerValid || rd.Marker.Name() != "Default storage" {
		t.Errorf("%+v", rd)
	}
	if err := lc.RemoveRootMarker(dir); err != nil {
		t.Fatal(err)
	}
	if err := lc.RemoveRootMarker(dir); err != nil {
		t.Errorf("already gone: %v", err)
	}
}

func TestPrepareTargetAndVolumeProbe(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	parent := t.TempDir()
	target := filepath.Join(parent, "newrepo")
	created, err := lc.PrepareTarget(target)
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	snap := repofstest.Snapshot(t, parent)
	if snap["newrepo"].Mode != fs.ModeDir|mode(0o755) || len(snap) != 1 {
		t.Errorf("the probe was not removed: %v", repofstest.Names(snap))
	}
	// an existing empty directory is accepted and not "created"
	if created, err := lc.PrepareTarget(target); err != nil || created {
		t.Errorf("empty dir: %v %v", created, err)
	}
	f2 := filepath.Join(parent, "full")
	if err := os.Mkdir(f2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f2, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := lc.PrepareTarget(f2); !errors.Is(err, repofs.ErrNotEmpty) {
		t.Errorf("non-empty: %v", err)
	}
	if _, err := lc.PrepareTarget(filepath.Join(f2, "x")); !errors.Is(err, repofs.ErrPathInvalid) {
		t.Errorf("a file: %v", err)
	}
	rules, err := lc.ProbeVolume(target)
	if err != nil || rules.Validate() != nil {
		t.Fatalf("%+v %v", rules, err)
	}
	if len(repofstest.Snapshot(t, target)) != 0 {
		t.Error("a probe file was left")
	}
	// root and .lumilio must agree
	q, err := lc.QualifyVolume(f.Dir, filepath.Join(f.Dir, ".lumilio"))
	if err != nil || q.Validate() != nil || !q.Equal(rules) {
		t.Errorf("qualify: %+v %v (single probe %+v)", q, err, rules)
	}
	if _, err := lc.QualifyVolume(); !errors.Is(err, repofs.ErrUnqualified) {
		t.Errorf("no dirs: %v", err)
	}
	if _, err := lc.QualifyVolume(filepath.Join(parent, "nowhere")); !errors.Is(err, repofs.ErrUnqualified) {
		t.Errorf("missing dir: %v", err)
	}
}

func TestProveUnavailable(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	if pr, err := lc.ProveUnavailable(f.Repo); !errors.Is(err, repofs.ErrAvailable) || pr.Valid() {
		t.Fatalf("an available repository: %v", err)
	}
	// a corrupt or newer marker, another Repository, an absent marker with the
	// directory there, a missing directory: proofs (legacy classifyOriginal)
	marker := filepath.Join(f.Dir, ".lumiliorepo")
	good, _ := os.ReadFile(marker)
	if err := os.WriteFile(marker, []byte("::"), 0o644); err != nil {
		t.Fatal(err)
	}
	if pr, err := lc.ProveUnavailable(f.Repo); err != nil || !pr.Covers(f.Repo.ID) {
		t.Errorf("corrupt marker: %v", err)
	}
	if err := os.WriteFile(marker, []byte(strings.Replace(string(good), `"1.0"`, `"9.0"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if pr, err := lc.ProveUnavailable(f.Repo); err != nil || !pr.Covers(f.Repo.ID) {
		t.Errorf("newer marker: %v", err)
	}
	// another Repository at the path, an absent marker, a missing directory: proofs
	if err := os.WriteFile(marker, []byte(strings.Replace(string(good), f.Repo.ID.String(), id.Nth(77).String(), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if pr, err := lc.ProveUnavailable(f.Repo); err != nil || !pr.Covers(f.Repo.ID) || pr.Covers(id.Nth(1)) {
		t.Errorf("another repository: %v", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if pr, err := lc.ProveUnavailable(f.Repo); err != nil || !pr.Valid() {
		t.Errorf("no marker: %v", err)
	}
	gone := f.Repo
	gone.Dir = filepath.Join(f.Dir, "nowhere")
	if pr, err := lc.ProveUnavailable(gone); err != nil || !pr.Valid() {
		t.Errorf("no directory: %v", err)
	}
	// a marker read or a Stat that fails for another reason proves nothing (INV-46)
	if err := os.Mkdir(marker, 0o755); err != nil { // the marker is unreadable: EISDIR
		t.Fatal(err)
	}
	if pr, err := lc.ProveUnavailable(f.Repo); !errors.Is(err, repofs.ErrAvailable) || pr.Valid() {
		t.Errorf("unreadable marker: %v", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	f.Write(t, "a-file", "x", 0o644)
	below := f.Repo
	below.Dir = filepath.Join(f.Dir, "a-file", "sub") // ENOTDIR, not ENOENT
	if pr, err := lc.ProveUnavailable(below); !errors.Is(err, repofs.ErrAvailable) || pr.Valid() {
		t.Errorf("a path below a file: %v", err)
	}
}

func os_RemoveAll(dir, rel string) error { return os.RemoveAll(filepath.Join(dir, rel)) }
func os_Mkdir(dir, rel string) error     { return os.Mkdir(filepath.Join(dir, rel), 0o755) }

func TestWriteSidecarReturnsAFailureThatIsNotAnObstruction(t *testing.T) {
	f := repofstest.New(t, "", "")
	// `work/tmp` is a file, so the atomic write cannot make its temp: the
	// sidecar path itself is free, which is not a skip
	if err := os.RemoveAll(filepath.Join(f.Dir, ".lumilio/work/tmp")); err != nil {
		t.Fatal(err)
	}
	f.Write(t, ".lumilio/work/tmp", "not a directory", 0o644)
	skip, err := f.Gen.Sidecars.WriteSidecar(f.Repo, media(t, "inbox/a.jpg"), repofs.SidecarRecord{
		SidecarContent: repofs.SidecarContent{HashAlgorithm: "blake3-v1", ContentHash: "00", Size: 1}, UpdatedAt: time.Unix(1, 0)})
	if err == nil || skip != "" {
		t.Fatalf("a failure that is not an obstruction: skip %q err %v", skip, err)
	}
}

func TestPrepareTargetNeedsItsParentAndUndoCreate(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	parent := t.TempDir()
	if created, err := lc.PrepareTarget(filepath.Join(parent, "missing", "repo")); err == nil || created {
		t.Fatalf("a missing parent: %v %v", created, err)
	}
	if _, err := os.Lstat(filepath.Join(parent, "missing")); err == nil {
		t.Error("the parent was created")
	}
	// a directory this call made is removed whole
	made := filepath.Join(parent, "made")
	created, err := lc.PrepareTarget(made)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	if err := lc.Init(made); err != nil {
		t.Fatal(err)
	}
	if err := lc.UndoCreate(made, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(made); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the created directory stayed: %v", err)
	}
	// a directory that was there keeps itself and its lock file
	there := filepath.Join(parent, "mount")
	if err := os.Mkdir(there, 0o755); err != nil {
		t.Fatal(err)
	}
	created, err = lc.PrepareTarget(there)
	if err != nil || created {
		t.Fatal(created, err)
	}
	if err := os.WriteFile(filepath.Join(there, ".lumiliorepo.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := lc.Init(there); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(there, ".lumiliorepo"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := lc.UndoCreate(there, false); err != nil {
		t.Fatal(err)
	}
	if got := repofstest.Names(repofstest.Snapshot(t, there)); !reflect.DeepEqual(got, []string{".lumiliorepo.lock"}) {
		t.Errorf("%v", got)
	}
}

func TestTrashRenameOtherErrorCarriesTheLinkError(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume),
		repofstest.WithRenameNoReplace(func(*os.File, string, *os.File, string) error {
			return &os.LinkError{Op: "renameat", Err: syscall.EXDEV}
		}))
	tid := id.Nth(73)
	f.Write(t, "inbox/a.jpg", "A", 0o600)
	_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	_, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed)
	if !errors.Is(err, syscall.EXDEV) || !errors.Is(err, syscall.EPERM) {
		t.Fatalf("want the rename error and the link error: %v", err)
	}
	if repofstest.Snapshot(t, f.Dir)["inbox/a.jpg"].Content != "A" {
		t.Error("the source moved")
	}
}

func TestTrashMoveReturnsDirectoryFsyncErrors(t *testing.T) {
	boom := errors.New("fsync failed")
	for _, noLinks := range []bool{false, true} {
		opts := []repofstest.Option{repofstest.WithSyncDirectory(func(*os.File) error { return boom })}
		if noLinks {
			opts = append(opts, repofstest.WithLink(noLinkVolume))
		}
		f := repofstest.New(t, "", "", opts...)
		tid := id.Nth(74)
		f.Write(t, "inbox/a.jpg", "A", 0o600)
		_ = f.Gen.Trash.MakeTrashDir(f.Repo, tid)
		trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
		if _, err := f.Gen.Trash.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); !errors.Is(err, boom) {
			t.Errorf("noLinks=%v: a failed directory fsync was dropped: %v", noLinks, err)
		}
	}
}

type tokenFunc func(id.ID) error

func (f tokenFunc) Owns(r id.ID) error { return f(r) }

func TestZeroLocationRefusedBeforeAdmission(t *testing.T) {
	f := repofstest.New(t, "", "")
	ba := &busyAdmitter{}
	gen := repofs.NewGeneration(repofs.NewFence(), repofs.Env{Admit: ba, IDs: f.IDs})
	r := f.Repo
	r.Location = id.ID{}
	before := repofstest.Snapshot(t, f.Dir)
	if err := gen.Trash.MakeTrashDir(r, id.Nth(5)); !errors.Is(err, repofs.ErrPathInvalid) {
		t.Fatalf("zero Location: %v", err)
	}
	if _, err := repofs.NewReads(repofs.Env{Admit: ba}).ReadAll(r, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 0); !errors.Is(err, repofs.ErrPathInvalid) {
		t.Errorf("read, zero Location: %v", err)
	}
	if ba.calls != 0 {
		t.Errorf("admission ran %d times for a zero Location", ba.calls)
	}
	if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Error("a refused call touched the disk")
	}
}

func TestAdmitterSeesTheWholeRepo(t *testing.T) {
	f := repofstest.New(t, "", "")
	var got repofs.Repo
	env := repofs.Env{Admit: repoCapture{&got}}
	r := f.Repo
	r.Cutover = repofs.MintCutover(7)
	_, _ = repofs.NewScanFS(env).Lstat(r, mustPrivate(t, ".lumilio"))
	if got.ID != r.ID || got.Location != r.Location || got.Cutover.Seq() != 7 {
		t.Errorf("admitter saw %+v", got)
	}
}

type repoCapture struct{ got *repofs.Repo }

func (c repoCapture) Admit(r repofs.Repo) (func(), error) { *c.got = r; return func() {}, nil }

func TestUnderBarrier(t *testing.T) {
	f := repofstest.New(t, "", "")
	ba := &busyAdmitter{}
	fence := repofs.NewFence()
	gen := repofs.NewGeneration(fence, repofs.Env{Admit: ba, IDs: f.IDs})
	if _, _, err := gen.Lifecycle.ListReceipts(f.Repo); !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("unbound call past a refusing admitter: %v", err)
	}
	ba.calls = 0
	refuse := errors.New("barrier left")
	open := true
	var asked []id.ID
	bound := repofs.UnderBarrier(gen.Lifecycle, tokenFunc(func(r id.ID) error {
		asked = append(asked, r)
		if !open {
			return refuse
		}
		return nil
	}))
	// admitted past an admitter that refuses; the token is asked, admission is not
	if _, _, err := bound.ListReceipts(f.Repo); err != nil {
		t.Fatalf("bound call: %v", err)
	}
	if ba.calls != 0 || len(asked) != 1 || asked[0] != f.Repo.ID {
		t.Errorf("admission %d, token asked %v", ba.calls, asked)
	}
	// a bound call refuses a zero Location, ID or Dir before asking the token
	r := f.Repo
	r.Location = id.ID{}
	asked = nil
	if _, _, err := bound.ListReceipts(r); !errors.Is(err, repofs.ErrPathInvalid) {
		t.Errorf("bound call, zero Location: %v", err)
	}
	if len(asked) != 0 {
		t.Errorf("token asked on a zero Location: %v", asked)
	}
	r.ID = id.ID{}
	if _, _, err := bound.ListReceipts(r); !errors.Is(err, repofs.ErrPathInvalid) {
		t.Errorf("bound call, zero ID: %v", err)
	}
	// a token that refuses refuses the call
	open = false
	if _, _, err := bound.ListReceipts(f.Repo); !errors.Is(err, refuse) {
		t.Errorf("refusing token: %v", err)
	}
	open = true
	// the fence still stops it
	if fence.InFlight() != 0 {
		t.Errorf("in flight %d", fence.InFlight())
	}
	if err := fence.Close(wait.Deadline{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := bound.ListReceipts(f.Repo); !errors.Is(err, repofs.ErrStopped) {
		t.Errorf("bound call after Fence.Close: %v", err)
	}
	// degenerate bindings do nothing
	if _, _, err := repofs.UnderBarrier(gen.Lifecycle, nil).ListReceipts(f.Repo); !errors.Is(err, repofs.ErrStopped) {
		t.Errorf("nil token: %v", err)
	}
}

func TestRemoveEmptyInbox(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	mk := func(t *testing.T) (string, string) {
		d := t.TempDir()
		return d, filepath.Join(d, "inbox")
	}
	t.Run("absent", func(t *testing.T) {
		d, _ := mk(t)
		if err := lc.RemoveEmptyInbox(d); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("file", func(t *testing.T) {
		d, in := mk(t)
		if err := os.WriteFile(in, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := lc.RemoveEmptyInbox(d); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(in); err != nil {
			t.Errorf("the file was removed: %v", err)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		d, in := mk(t)
		other := t.TempDir()
		if err := os.Symlink(other, in); err != nil {
			t.Fatal(err)
		}
		if err := lc.RemoveEmptyInbox(d); err != nil {
			t.Fatal(err)
		}
		if fi, err := os.Lstat(in); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("the symlink was removed: %v", err)
		}
		if _, err := os.Stat(other); err != nil {
			t.Errorf("the target was removed: %v", err)
		}
	})
	t.Run("empty directory", func(t *testing.T) {
		d, in := mk(t)
		if err := os.Mkdir(in, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := lc.RemoveEmptyInbox(d); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(in); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the empty inbox stayed: %v", err)
		}
	})
	t.Run("directory with a file", func(t *testing.T) {
		d, in := mk(t)
		if err := os.Mkdir(in, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(in, "a.jpg"), []byte("A"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := lc.RemoveEmptyInbox(d); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(in, "a.jpg")); err != nil {
			t.Errorf("the entry was lost: %v", err)
		}
	})
}

func TestQuickFingerprint(t *testing.T) {
	const mib = 1 << 20
	f := repofstest.New(t, repofs.StrategyFlat, "")
	ref := func(b []byte) string {
		d := blake3.New()
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(b)))
		d.Write(n[:])
		d.Write(b[:min(len(b), mib)])
		if len(b) > mib {
			d.Write(b[max(len(b)-mib, mib):])
		}
		return hex.EncodeToString(d.Sum(nil))
	}
	// The sizes put the second range's start (max(size-1MiB, 1MiB)) both on and
	// off a 64 KiB multiple; the data is a seeded stream with no short period,
	// so a read at a wrong offset cannot match by repetition.
	rng := rand.New(rand.NewPCG(1, 2))
	for _, size := range []int{10, mib + mib/2, mib + mib/2 + 12345, 2*mib + 7, 3 * mib} {
		b := make([]byte, size)
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		name := fmt.Sprintf("inbox/q%d.bin", size)
		f.Write(t, name, string(b), 0o644)
		h, err := f.Scan.Hash(f.Repo, media(t, name))
		if err != nil {
			t.Fatal(err)
		}
		if want := ref(b); h.Quick != want {
			t.Errorf("size %d: Quick %s, want %s", size, h.Quick, want)
		}
		if q, v := h.Ingested(); q != "" || v != "" {
			t.Errorf("size %d: Ingested = (%q, %q), want none", size, q, v)
		}
	}
}

func TestIngestedThreshold(t *testing.T) {
	at := repofs.HashResult{Size: repofs.QuickThreshold, Quick: "ab"}
	if q, v := at.Ingested(); q != "" || v != "" {
		t.Errorf("at the threshold: (%q, %q)", q, v)
	}
	over := repofs.HashResult{Size: repofs.QuickThreshold + 1, Quick: "ab"}
	if q, v := over.Ingested(); q != "ab" || v != repofs.QuickFingerprintVersion {
		t.Errorf("over the threshold: (%q, %q)", q, v)
	}
}

func TestStagingRemovalsNeedNoAdmission(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	u := f.Gen.Upload
	a := adm(f)
	sess := id.Nth(40)
	staged, _ := repofs.UploadFilePath(sess, "a.jpg")
	if err := u.Stage(f.Repo, a, staged, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := u.RemoveStaged(f.Repo, staged); err != nil {
		t.Fatal(err)
	}
	sess2 := id.Nth(41)
	staged2, _ := repofs.UploadFilePath(sess2, "b.jpg")
	if err := u.Stage(f.Repo, a, staged2, []byte("y")); err != nil {
		t.Fatal(err)
	}
	if err := u.RemoveSession(f.Repo, sess2); err != nil {
		t.Fatal(err)
	}
	if snap := repofstest.Snapshot(t, f.Dir); snap[".lumilio/work/uploads/"+sess.String()].Mode != 0 || snap[".lumilio/work/uploads/"+sess2.String()].Mode != 0 {
		t.Error("staging left behind")
	}
	if err := f.Fence.Close(wait.Deadline{}); err != nil {
		t.Fatal(err)
	}
	if err := u.RemoveSession(f.Repo, sess); !errors.Is(err, repofs.ErrStopped) {
		t.Errorf("RemoveSession after Fence.Close: %v", err)
	}
	if err := u.RemoveStaged(f.Repo, staged); !errors.Is(err, repofs.ErrStopped) {
		t.Errorf("RemoveStaged after Fence.Close: %v", err)
	}
}
