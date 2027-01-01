package repofs_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

// mode is what Go reports for an entry created at perm: Windows has no mode
// bits, so every directory is 0777 and every file that can be written is 0666.
// The tests give a directory an execute bit and a file none.
func mode(perm fs.FileMode) fs.FileMode {
	if perm&0o100 != 0 {
		return 0o777
	}
	return 0o666
}

// set is what giving an entry the mode perm leaves.
func set(perm fs.FileMode) fs.FileMode { return mode(perm) }

func ident(t *testing.T, path string) (uint64, uint64) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return hostfs.FileNumber(f)
}

// The 0700 directories of Init get an access list of their own, which what is
// created in them inherits; the 0755 ones keep what the parent gives (11).
func TestInitMakesTheWorkDirectoriesPrivate(t *testing.T) {
	f := repofstest.New(t, "", "")
	for name, want := range map[string]bool{".lumilio/work": true, ".lumilio/work/tmp": true, ".lumilio/work/uploads": true, ".lumilio": false, "inbox": false} {
		if got, err := hostfs.IsPrivate(filepath.Join(f.Dir, filepath.FromSlash(name))); err != nil || got != want {
			t.Errorf("%s: private = %v, %v; want %v", name, got, err, want)
		}
	}
}

// What is written under `work/` and published is as open as the folder it ends
// in: an original, a record of it and an artifact.
func TestPublishedFilesTakeTheAccessOfTheirFolder(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	staged, _ := repofs.UploadFilePath(id.Nth(20), "photo.jpg")
	if err := f.Gen.Upload.Stage(f.Repo, adm(f), staged, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	stagedFile := filepath.Join(f.Dir, filepath.FromSlash(staged.String()))
	if private, err := hostfs.IsPrivate(stagedFile); err != nil || !private {
		t.Fatalf("staged file: private = %v, %v", private, err)
	}
	if _, err := f.Gen.Upload.Commit(f.Repo, adm(f), staged, media(t, "inbox/photo.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := f.Gen.Sidecars.WriteStudio(f.Repo, id.Nth(3), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Gen.Artifacts.Publish(f.Repo, repofs.ArtifactID{SourceFence: "f", Stage: "s", PipelineVersion: "v", Name: "n"}, []byte("x")); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for name, node := range repofstest.Snapshot(t, f.Dir) {
		published := strings.HasPrefix(name, "inbox/") || strings.HasPrefix(name, ".lumilio/user/") || strings.HasPrefix(name, ".lumilio/cache/artifacts/")
		if node.Mode.IsDir() || !published {
			continue
		}
		checked++
		if private, err := hostfs.IsPrivate(filepath.Join(f.Dir, filepath.FromSlash(name))); err != nil || private {
			t.Errorf("%s: private = %v, %v", name, private, err)
		}
	}
	if checked != 3 {
		t.Errorf("%d files checked, want the original, the Studio record and the artifact", checked)
	}
}

// A program that has the original open can keep it from moving. The refusal
// leaves one file where it was; a read-only original moves like any other.
func TestTrashingAnOpenAndAReadOnlyOriginal(t *testing.T) {
	f := repofstest.New(t, repofs.StrategyFlat, "")
	tr := f.Gen.Trash
	f.Write(t, "inbox/a.jpg", "original", 0o600)
	tid := id.Nth(50)
	trashed, _ := repofs.TrashFilePath(tid, "a.jpg")
	if err := tr.MakeTrashDir(f.Repo, tid); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(f.Dir, "inbox", "a.jpg")
	name, err := windows.UTF16PtrFromString(original)
	if err != nil {
		t.Fatal(err)
	}
	open, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tr.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed)
	_ = windows.CloseHandle(open)
	if err == nil {
		t.Fatal("moved a file another program keeps in place")
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if _, second := snap[trashed.String()]; second || snap["inbox/a.jpg"].Content != "original" {
		t.Fatalf("after the refusal: %v", repofstest.Names(snap))
	}
	if err := os.Chmod(original, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.MoveNoReplace(f.Repo, media(t, "inbox/a.jpg"), trashed); err != nil {
		t.Fatalf("a read-only original: %v", err)
	}
	if repofstest.Snapshot(t, f.Dir)[trashed.String()].Content != "original" {
		t.Fatal("the read-only original is not in the trash")
	}
}
