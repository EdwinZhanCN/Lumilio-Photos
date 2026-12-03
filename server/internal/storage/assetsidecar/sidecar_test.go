package assetsidecar_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
	"server/internal/storage/storagestate"
	"server/internal/storage/testfixture"
)

// openRepository opens a RepositoryFS on a Repository with the full layout.
func openRepository(t *testing.T, fixture testfixture.Repository) *storage.RepositoryFS {
	t.Helper()
	repository := repo.Repository{
		RepoID: uuid.MustParse(fixture.Config.ID), Path: fixture.Path, Config: fixture.Config,
		Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityIdle,
	}
	files, err := storage.NewRepositoryFSFactory(nil, nil).OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = files.Close() })
	return files
}

func newRepository(t *testing.T) (*storage.RepositoryFS, string) {
	t.Helper()
	fixture := testfixture.NewLocation(t, testfixture.Valid).Repository(t, "photos", testfixture.Valid, testfixture.Full)
	return openRepository(t, fixture), fixture.Path
}

func media(t *testing.T, value string) layout.Path {
	t.Helper()
	p, err := layout.ParseMedia(value)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// onDisk is where a private or media path of the repository lives.
func onDisk(t *testing.T, root string, p layout.Path) string {
	t.Helper()
	local, err := p.Local()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, local)
}

func sidecarOnDisk(t *testing.T, root, entry string) string {
	t.Helper()
	p, err := layout.AssetSidecar(media(t, entry))
	if err != nil {
		t.Fatal(err)
	}
	return onDisk(t, root, p)
}

func tempFiles(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(onDisk(t, root, layout.TempDir()))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestWriteThenReadRoundTripsThroughTheRepository(t *testing.T) {
	t.Parallel()
	files, root := newRepository(t)
	entry := media(t, "Trips/2026/写真.heic")
	record := testRecord()
	if skip, err := assetsidecar.Write(files, entry, record); skip != "" || err != nil {
		t.Fatalf("Write = %q, %v", skip, err)
	}
	onDiskBytes, err := os.ReadFile(sidecarOnDisk(t, root, entry.String()))
	if err != nil {
		t.Fatalf("the sidecar is not at its mirror path: %v", err)
	}
	if want, _ := record.Marshal(); string(onDiskBytes) != string(want) {
		t.Fatalf("on disk:\n%s\nwant:\n%s", onDiskBytes, want)
	}
	got, err := assetsidecar.Read(files, entry, testContent)
	if err != nil {
		t.Fatal(err)
	}
	if *got.Rating != 4 || !got.Liked || strings.Join(got.Tags, ",") != "family,sunset" || !got.UpdatedAt.Equal(record.UpdatedAt) {
		t.Fatalf("read = %+v", got)
	}

	// A second write replaces the first in place and leaves no temporary.
	record.Rating, record.Liked, record.Tags = nil, false, []string{"archive"}
	if skip, err := assetsidecar.Write(files, entry, record); skip != "" || err != nil {
		t.Fatalf("second Write = %q, %v", skip, err)
	}
	got, err = assetsidecar.Read(files, entry, testContent)
	if err != nil || got.Rating != nil || got.Liked || strings.Join(got.Tags, ",") != "archive" {
		t.Fatalf("read after rewrite = %+v, %v", got, err)
	}
	if left := tempFiles(t, root); len(left) != 0 {
		t.Fatalf("a completed write left temporaries in work/tmp: %v", left)
	}
}

// A sidecar left over from a replaced file never applies: the reader refuses
// it unless the content identity is exactly the one it was written for.
func TestReadRefusesASidecarWrittenForOtherContent(t *testing.T) {
	t.Parallel()
	files, _ := newRepository(t)
	entry := media(t, "photo.jpg")
	if _, err := assetsidecar.Write(files, entry, testRecord()); err != nil {
		t.Fatal(err)
	}
	for label, content := range map[string]assetsidecar.Content{
		"other bytes":     {HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: strings.Repeat("aa", 32), Size: testContent.Size},
		"other size":      {HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: testContent.ContentHash, Size: testContent.Size + 1},
		"other algorithm": {HashAlgorithm: "sha256", ContentHash: testContent.ContentHash, Size: testContent.Size},
		"no identity":     {},
	} {
		if got, err := assetsidecar.Read(files, entry, content); !errors.Is(err, assetsidecar.ErrContentMismatch) {
			t.Errorf("%s: Read = %+v, %v; want ErrContentMismatch", label, got, err)
		}
	}
}

func TestReadReportsAnEntryWithoutASidecar(t *testing.T) {
	t.Parallel()
	files, root := newRepository(t)
	for _, entry := range []string{"never-written.jpg", "Trips/" + strings.Repeat("a", 252) + ".jpg"} {
		if _, err := assetsidecar.Read(files, media(t, entry), testContent); !errors.Is(err, assetsidecar.ErrNoSidecar) {
			t.Errorf("Read(%s) err = %v; want ErrNoSidecar", entry, err)
		}
	}
	// Bytes this build cannot read are not a sidecar it applies.
	unreadable := sidecarOnDisk(t, root, "unreadable.jpg")
	if err := os.WriteFile(unreadable, []byte(`{"format":2}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := assetsidecar.Read(files, media(t, "unreadable.jpg"), testContent); !errors.Is(err, assetsidecar.ErrFormat) {
		t.Fatalf("Read(newer format) err = %v; want ErrFormat", err)
	}
}

// A crash between writing the temporary and renaming it leaves the bytes in
// work/tmp, never at the sidecar path: the reader still sees the previous
// sidecar (or none), and the temporary lies in the work class that startup
// recovery moves under a receipt
// (recovery.TestPrepareRepositoryRepairsTheLayoutAndQuarantinesDeadWork).
func TestATornTemporaryIsNeverReadAsASidecar(t *testing.T) {
	t.Parallel()
	files, root := newRepository(t)
	kept, fresh := media(t, "kept.jpg"), media(t, "fresh.jpg")
	if _, err := assetsidecar.Write(files, kept, testRecord()); err != nil {
		t.Fatal(err)
	}
	newer := testRecord()
	newer.Rating = rating(1)
	data, err := newer.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	torn := layout.Temp()
	if layout.Classify(torn) != layout.Work {
		t.Fatalf("the write temporary %s is outside the work class", torn)
	}
	if err := files.MkdirAllPrivate(layout.TempDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := files.OpenPrivateFile(torn, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data[:len(data)/2]); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := assetsidecar.Read(files, kept, testContent)
	if err != nil || *got.Rating != 4 {
		t.Fatalf("Read after a torn rewrite = %+v, %v; want the previous sidecar", got, err)
	}
	if _, err := assetsidecar.Read(files, fresh, testContent); !errors.Is(err, assetsidecar.ErrNoSidecar) {
		t.Fatalf("Read after a torn first write err = %v; want ErrNoSidecar", err)
	}
	tornBytes, err := os.ReadFile(onDisk(t, root, torn))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := assetsidecar.Parse(tornBytes); !errors.Is(err, assetsidecar.ErrFormat) {
		t.Fatalf("torn bytes parsed: %v", err)
	}
	// The next write publishes a fresh temporary and leaves the torn one for
	// startup recovery; it never adopts it.
	if _, err := assetsidecar.Write(files, kept, newer); err != nil {
		t.Fatal(err)
	}
	if left := tempFiles(t, root); len(left) != 1 || left[0] != filepath.Base(onDisk(t, root, torn)) {
		t.Fatalf("work/tmp = %v; want only the torn temporary", left)
	}
}

func TestWriteSkipsAnEntryWhoseSidecarNameIsTooLong(t *testing.T) {
	t.Parallel()
	files, root := newRepository(t)
	entry := media(t, "Trips/"+strings.Repeat("a", 247)+".jpg") // 251 bytes; its sidecar name is 256
	if skip, err := assetsidecar.Write(files, entry, testRecord()); skip != assetsidecar.SkipNameTooLong || err != nil {
		t.Fatalf("Write = %q, %v; want %q", skip, err, assetsidecar.SkipNameTooLong)
	}
	if skip, err := assetsidecar.Delete(files, entry); skip != assetsidecar.SkipNameTooLong || err != nil {
		t.Fatalf("Delete = %q, %v; want %q", skip, err, assetsidecar.SkipNameTooLong)
	}
	if _, err := os.Stat(filepath.Join(onDisk(t, root, layout.AssetSidecarDir()), "Trips")); !os.IsNotExist(err) {
		t.Fatalf("a skipped write created directories: %v", err)
	}
}

// Whatever else holds a sidecar path, the writer and the remover leave it
// exactly as it was and report the typed skip.
func TestWriteAndDeleteSkipAnObstructedPathAndLeaveItAlone(t *testing.T) {
	t.Parallel()
	files, root := newRepository(t)
	assets := onDisk(t, root, layout.AssetSidecarDir())
	obstructions := map[string]func() string{
		// The mirror of a media folder named a.jpg.json/ is a directory where
		// a.jpg's sidecar file belongs.
		"a directory at the sidecar path": func() string {
			dir := sidecarOnDisk(t, root, "a.jpg")
			mustWrite(t, filepath.Join(dir, "inner.jpg.json"), "a mirrored folder's sidecar")
			return "a.jpg"
		},
		// The sidecar of the entry "b" is a file where the directory that
		// mirrors the media folder b.json/ belongs.
		"a file where a parent directory belongs": func() string {
			mustWrite(t, filepath.Join(assets, "b.json"), "the sidecar of the entry b")
			return "b.json/photo.jpg"
		},
	}
	if runtime.GOOS != "windows" {
		obstructions["a symbolic link at the sidecar path"] = func() string {
			target := filepath.Join(assets, "target.json")
			mustWrite(t, target, "a link target")
			if err := os.Symlink(target, sidecarOnDisk(t, root, "c.jpg")); err != nil {
				t.Fatal(err)
			}
			return "c.jpg"
		}
	}
	if caseInsensitive(t, assets) {
		// On a case-insensitive volume every spelling of a name collides.
		obstructions["a directory with another case of the sidecar name"] = func() string {
			mustWrite(t, filepath.Join(assets, "D.JPG.JSON", "inner.jpg.json"), "another case")
			return "d.jpg"
		}
	}
	for label, obstruct := range obstructions {
		entry := media(t, obstruct())
		before := treeOf(t, assets)
		if skip, err := assetsidecar.Write(files, entry, testRecord()); skip != assetsidecar.SkipPathObstructed || err != nil {
			t.Errorf("%s: Write = %q, %v; want %q", label, skip, err, assetsidecar.SkipPathObstructed)
		}
		if skip, err := assetsidecar.Delete(files, entry); err != nil || (skip != assetsidecar.SkipPathObstructed && skip != "") {
			t.Errorf("%s: Delete = %q, %v", label, skip, err)
		}
		if after := treeOf(t, assets); after != before {
			t.Errorf("%s: the obstruction changed:\nbefore %s\nafter  %s", label, before, after)
		}
		if _, err := assetsidecar.Read(files, entry, testContent); !errors.Is(err, assetsidecar.ErrNoSidecar) {
			t.Errorf("%s: Read err = %v; want ErrNoSidecar", label, err)
		}
	}
	if left := tempFiles(t, root); len(left) != 0 {
		t.Fatalf("skipped writes left temporaries: %v", left)
	}
}

func TestDeleteRemovesTheSidecarAndTheDirectoriesItEmptied(t *testing.T) {
	t.Parallel()
	files, root := newRepository(t)
	first, second := media(t, "Trips/2026/a.jpg"), media(t, "Trips/2026/b.jpg")
	for _, entry := range []layout.Path{first, second} {
		if _, err := assetsidecar.Write(files, entry, testRecord()); err != nil {
			t.Fatal(err)
		}
	}
	if skip, err := assetsidecar.Delete(files, first); skip != "" || err != nil {
		t.Fatalf("Delete = %q, %v", skip, err)
	}
	if _, err := os.Stat(sidecarOnDisk(t, root, first.String())); !os.IsNotExist(err) {
		t.Fatalf("the sidecar is still there: %v", err)
	}
	if _, err := assetsidecar.Read(files, second, testContent); err != nil {
		t.Fatalf("the sibling's sidecar went too: %v", err)
	}
	if skip, err := assetsidecar.Delete(files, second); skip != "" || err != nil {
		t.Fatalf("Delete = %q, %v", skip, err)
	}
	assets := onDisk(t, root, layout.AssetSidecarDir())
	if _, err := os.Stat(filepath.Join(assets, "Trips")); !os.IsNotExist(err) {
		t.Fatalf("emptied mirror directories stayed: %v", err)
	}
	if info, err := os.Stat(assets); err != nil || !info.IsDir() {
		t.Fatalf("user/assets itself must stay: %v", err)
	}
	// Deleting again, or deleting what was never written, is already done.
	for _, entry := range []layout.Path{first, media(t, "never/written.jpg")} {
		if skip, err := assetsidecar.Delete(files, entry); skip != "" || err != nil {
			t.Fatalf("Delete(%s) = %q, %v", entry, skip, err)
		}
	}
}

// The leftover-primary fixture spells format 1 by hand, as a sidecar written
// by an earlier install would be; the production reader applies it to the
// retained original's content.
func TestTheFixtureSidecarIsFormatOne(t *testing.T) {
	t.Parallel()
	_, primary := testfixture.NewLeftoverPrimary(t)
	files := openRepository(t, primary)
	original, err := os.ReadFile(filepath.Join(primary.Path, filepath.FromSlash(testfixture.OriginalPath)))
	if err != nil {
		t.Fatal(err)
	}
	content := assetsidecar.Content{
		HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: fmt.Sprintf("%x", blake3.Sum256(original)), Size: int64(len(original)),
	}
	got, err := assetsidecar.Read(files, media(t, testfixture.OriginalPath), content)
	if err != nil {
		t.Fatal(err)
	}
	if *got.Rating != 4 || !got.Liked || strings.Join(got.Tags, ",") != "family,sunset" {
		t.Fatalf("fixture sidecar = %+v", got)
	}
}

func mustWrite(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// treeOf lists every name below dir with its kind and bytes.
func treeOf(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(dir, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(dir, name)
		line := relative + " " + entry.Type().String()
		if entry.Type().IsRegular() {
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			line += " " + string(data)
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "; ")
}

// caseInsensitive reports whether the volume under dir folds case.
func caseInsensitive(t *testing.T, dir string) bool {
	t.Helper()
	probe := filepath.Join(dir, "case-probe")
	mustWrite(t, probe, "")
	defer os.Remove(probe)
	_, err := os.Stat(filepath.Join(dir, "CASE-PROBE"))
	return err == nil
}
