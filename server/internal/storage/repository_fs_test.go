package storage

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/hash"
	"server/internal/storage/access"
	"server/internal/storage/layout"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/repocfg"
	"server/internal/storage/rootcfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

func TestRepositoryFSOpenFailsClosedOnStatusAndIdentity(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	factory := NewRepositoryFSFactory(nil, nil)

	offline := repository
	offline.Reachability = storagestate.RepositoryReachabilityOffline
	if _, err := factory.OpenContext(context.Background(), offline); !errors.Is(err, ErrRepositoryUnavailable) {
		t.Fatalf("offline error = %v", err)
	}

	mismatch := repository
	mismatch.RepoID = uuid.New()
	if _, err := factory.OpenContext(context.Background(), mismatch); !errors.Is(err, ErrRepositoryIDMismatch) {
		t.Fatalf("identity error = %v", err)
	}

	missing := repository
	missing.Path = filepath.Join(t.TempDir(), "missing")
	if _, err := factory.OpenContext(context.Background(), missing); !errors.Is(err, ErrRepositoryOffline) {
		t.Fatalf("missing error = %v", err)
	}
}

func TestRepositoryFSWalkIncludesInboxAndProtectsPrivateTree(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	writeRepositoryFSTestFile(t, repository.Path, "inbox/2026/08/upload.jpg", []byte("upload"))
	writeRepositoryFSTestFile(t, repository.Path, "Trips/photo.jpg", []byte("trip"))
	writeRepositoryFSTestFile(t, repository.Path, ".hidden/secret.png", []byte("hidden"))
	writeRepositoryFSTestFile(t, repository.Path, ".lumilio/assets/private.jpg", []byte("private"))
	writeRepositoryFSTestFile(t, repository.Path, "notes.txt", []byte("unsupported"))
	// Reserved root names are skipped, not reported as invalid media paths.
	writeRepositoryFSTestFile(t, repository.Path, ".lumiliorepo.lock", nil)
	writeRepositoryFSTestFile(t, repository.Path, ".lumilio-tmp-probe-1.jpg", []byte("probe"))

	repositoryFS := openRepositoryFSTestFS(t, repository)
	observations, issues := listAllUserMedia(t, repositoryFS)
	if len(issues) != 0 {
		t.Fatalf("walk reported issues: %+v", issues)
	}
	paths := make(map[string]bool)
	for path := range observations {
		paths[path] = true
	}
	for _, want := range []string{"inbox/2026/08/upload.jpg", "Trips/photo.jpg", ".hidden/secret.png"} {
		if !paths[want] {
			t.Errorf("missing observation for %s", want)
		}
	}
	for _, unwanted := range []string{".lumilio/assets/private.jpg", ".lumiliorepo", "notes.txt"} {
		if paths[unwanted] {
			t.Errorf("unexpected observation for %s", unwanted)
		}
	}
}

func TestRepositoryFSWalkStopsAtNestedRepositoryBoundary(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	writeRepositoryFSTestFile(t, repository.Path, "outside.jpg", []byte("outside"))
	nestedPath := filepath.Join(repository.Path, "nested")
	if err := os.MkdirAll(nestedPath, 0o755); err != nil {
		t.Fatal(err)
	}
	nestedConfig := repocfg.NewRepositoryConfig("Nested")
	if err := nestedConfig.SaveConfigToFile(nestedPath); err != nil {
		t.Fatal(err)
	}
	writeRepositoryFSTestFile(t, repository.Path, "nested/must-not-scan.jpg", []byte("nested"))

	repositoryFS := openRepositoryFSTestFS(t, repository)
	observations, issues := listAllUserMedia(t, repositoryFS)
	if len(issues) != 1 || !errors.Is(issues[0].Err, ErrNestedRepository) {
		t.Fatalf("issues = %#v, want one nested-repository boundary", issues)
	}
	if _, ok := observations["nested/must-not-scan.jpg"]; ok {
		t.Fatal("walk crossed nested .lumiliorepo boundary")
	}
}

func TestRepositoryFSListsAWholeDirectoryInNameOrder(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	for _, name := range []string{"g.jpg", "b.jpg", "e.jpg", "a.jpg", "d.jpg", "c.jpg", "f.jpg"} {
		writeRepositoryFSTestFile(t, repository.Path, filepath.Join("wide", name), []byte(name))
	}
	repositoryFS := openRepositoryFSTestFS(t, repository)
	listing, err := repositoryFS.ListUserMediaDirectory(context.Background(), "wide")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, observation := range listing.Files {
		names = append(names, observation.Path.String())
	}
	want := []string{"wide/a.jpg", "wide/b.jpg", "wide/c.jpg", "wide/d.jpg", "wide/e.jpg", "wide/f.jpg", "wide/g.jpg"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("listing = %v, want %v", names, want)
	}
}

func TestRepositoryFSSymlinkPolicyAndHardLinkIdentity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires optional Windows privileges")
	}
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	writeRepositoryFSTestFile(t, repository.Path, "media/original.jpg", []byte("same bytes"))
	if err := os.Link(
		filepath.Join(repository.Path, "media", "original.jpg"),
		filepath.Join(repository.Path, "media", "hardlink.jpg"),
	); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("media/original.jpg", filepath.Join(repository.Path, "inside.jpg")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.jpg")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repository.Path, "outside.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("media", filepath.Join(repository.Path, "linked-dir")); err != nil {
		t.Fatal(err)
	}

	repositoryFS := openRepositoryFSTestFS(t, repository)
	observations, _ := listAllUserMedia(t, repositoryFS)
	if observations["inside.jpg"].EntryKind != EntryKindSymlink {
		t.Fatalf("inside symlink kind = %q", observations["inside.jpg"].EntryKind)
	}
	if _, ok := observations["outside.jpg"]; ok {
		t.Fatal("external symlink was indexed")
	}
	if _, ok := observations["linked-dir/original.jpg"]; ok {
		t.Fatal("symlink directory was traversed")
	}
	original := observations["media/original.jpg"]
	hardlink := observations["media/hardlink.jpg"]
	if original.FileIdentity == nil || hardlink.FileIdentity == nil || *original.FileIdentity != *hardlink.FileIdentity {
		t.Fatalf("hard-link identities differ: %v and %v", original.FileIdentity, hardlink.FileIdentity)
	}
}

func TestRepositoryFSInspectHashesOpenedStableFile(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	contents := []byte("authoritative original bytes")
	writeRepositoryFSTestFile(t, repository.Path, "inbox/photo.jpg", contents)
	repositoryFS := openRepositoryFSTestFS(t, repository)
	mediaPath, err := layout.ParseMedia("inbox/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	observation, err := repositoryFS.InspectMedia(context.Background(), mediaPath, HashFull)
	if err != nil {
		t.Fatal(err)
	}
	wantHash, err := hash.CalculateReaderHash(bytes.NewReader(contents), hash.AlgorithmBLAKE3)
	if err != nil {
		t.Fatal(err)
	}
	if observation.ContentHash == nil || *observation.ContentHash != wantHash {
		t.Fatalf("content hash = %v, want %s", observation.ContentHash, wantHash)
	}
	if err := repositoryFS.Revalidate(context.Background(), observation); err != nil {
		t.Fatalf("revalidate unchanged: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repository.Path, "inbox", "photo.jpg"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repositoryFS.Revalidate(context.Background(), observation); !errors.Is(err, ErrRepositoryFileUnstable) {
		t.Fatalf("revalidate changed error = %v", err)
	}
}

func TestRepositoryFSCountsAsAnOpenHandleUntilClose(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	writeRepositoryFSTestFile(t, repository.Path, "inbox/recent.jpg", []byte("recent"))
	coordinator := access.NewRepositoryAccessCoordinator()
	factory := NewRepositoryFSFactory(coordinator, nil)
	repositoryFS, err := factory.OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}

	barrier := coordinator.EnterMaintenance(repository.RepoID)
	defer barrier.Leave()
	drained := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		drained <- barrier.DrainContext(ctx)
	}()
	select {
	case err := <-drained:
		t.Fatalf("maintenance barrier drained while RepositoryFS was open: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	if err := repositoryFS.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-drained:
		if err != nil {
			t.Fatalf("drain after RepositoryFS close: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("maintenance barrier did not drain after RepositoryFS close")
	}
	if _, err := repositoryFS.OpenMedia(mustUserMediaPath(t, "inbox/recent.jpg")); !errors.Is(err, ErrRepositoryFSClosed) {
		t.Fatalf("open after close error = %v", err)
	}
}

func TestRepositoryFSRefreshesCatalogPathAfterLifecycleMutation(t *testing.T) {
	ctx := context.Background()
	catalogDirectory := t.TempDir()
	if err := os.Chmod(catalogDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(catalogDirectory, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalog.Close(context.Background()) })
	if err := catalog.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	stale := createRepositoryFSTestRoot(t)
	now := dbtypes.NewTimestamp(time.Now().UTC())
	storageLocationID := uuid.New()
	rootMarker := rootcfg.New("test root")
	rootMarker.ID = storageLocationID.String()
	if err := rootMarker.Save(filepath.Dir(stale.Path)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Queries.UpsertStorageLocation(ctx, repo.UpsertStorageLocationParams{
		StorageLocationID: storageLocationID, Name: "test root", Path: filepath.Dir(stale.Path),
		Kind: storagestate.StorageLocationKindExternal, Status: storagestate.StorageLocationStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	rule, err := pathsemantics.Probe(filepath.Dir(stale.Path))
	if err != nil {
		t.Fatal(err)
	}
	created, err := catalog.Queries.CreateRepository(ctx, repo.CreateRepositoryParams{
		RepoID: stale.RepoID, Name: "relocated", Path: stale.Path, Config: stale.Config,
		Role: storagestate.RepoRoleRegular, Reachability: storagestate.RepositoryReachabilityActive,
		Activity: storagestate.RepositoryActivityIdle, CreatedAt: now, UpdatedAt: now, StorageLocationID: storageLocationID,
		PathCase: rule.Case, PathNormalization: rule.Normalization,
	})
	if err != nil {
		t.Fatal(err)
	}
	stale = toRepository(created)
	newPath := t.TempDir()
	if err := stale.Config.SaveConfigToFile(newPath); err != nil {
		t.Fatal(err)
	}
	writeRepositoryFSTestFile(t, newPath, "Trips/current.jpg", []byte("current"))

	coordinator := access.NewRepositoryAccessCoordinator()
	release := enterMaintenanceForTest(t, coordinator, stale.RepoID)
	if _, err := catalog.Queries.UpdateRepositoryPath(ctx, repo.UpdateRepositoryPathParams{
		RepoID: stale.RepoID, Path: newPath, StorageLocationID: storageLocationID,
		Reachability: storagestate.RepositoryReachabilityActive, UpdatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}); err != nil {
		release()
		t.Fatal(err)
	}
	release()

	repositoryFS, err := NewRepositoryFSFactory(coordinator, catalog.Queries).OpenContext(context.Background(), stale)
	if err != nil {
		t.Fatal(err)
	}
	defer repositoryFS.Close()
	opened, err := repositoryFS.OpenMedia(mustUserMediaPath(t, "Trips/current.jpg"))
	if err != nil {
		t.Fatalf("factory used stale repository path: %v", err)
	}
	_ = opened.Close()
}

func TestRepositoryFSImmutablePrivateWriteNeverReplacesExistingContent(t *testing.T) {
	t.Parallel()

	repository := createRepositoryFSTestRoot(t)
	repositoryFS := openRepositoryFSTestFS(t, repository)
	destination, err := layout.Parse(".lumilio/assets/thumbnails/v1/asset_small.webp")
	if err != nil {
		t.Fatal(err)
	}
	directory, err := layout.Parse(path.Dir(destination.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := repositoryFS.MkdirAllPrivate(directory, 0o755); err != nil {
		t.Fatal(err)
	}

	if written, err := repositoryFS.WritePrivateFileImmutable(destination, bytes.NewReader([]byte("first")), 0o644); err != nil || written != 5 {
		t.Fatalf("first immutable write = %d/%v", written, err)
	}
	if written, err := repositoryFS.WritePrivateFileImmutable(destination, bytes.NewReader([]byte("first")), 0o644); err != nil || written != 5 {
		t.Fatalf("identical retry = %d/%v", written, err)
	}
	if _, err := repositoryFS.WritePrivateFileImmutable(destination, bytes.NewReader([]byte("second")), 0o644); !errors.Is(err, ErrRepositoryImmutableConflict) {
		t.Fatalf("different retry error = %v, want immutable conflict", err)
	}
	contents, err := repositoryFS.ReadPrivateFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "first" {
		t.Fatalf("immutable content = %q, want first", contents)
	}
}

func createRepositoryFSTestRoot(t *testing.T) Repository {
	t.Helper()
	repositoryID := uuid.New()
	repositoryPath := t.TempDir()
	config := repocfg.NewRepositoryConfig("Repository FS test")
	config.ID = repositoryID.String()
	if err := config.SaveConfigToFile(repositoryPath); err != nil {
		t.Fatal(err)
	}
	return Repository{
		RepoID:       repositoryID,
		Path:         repositoryPath,
		Reachability: storagestate.RepositoryReachabilityActive,
		Activity:     storagestate.RepositoryActivityIdle,
		Config:       *config,
	}
}

func openRepositoryFSTestFS(t *testing.T, repository Repository) *RepositoryFS {
	t.Helper()
	repositoryFS, err := NewRepositoryFSFactory(nil, nil).OpenContext(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repositoryFS.Close() })
	return repositoryFS
}

func writeRepositoryFSTestFile(t *testing.T, repositoryPath, relative string, contents []byte) {
	t.Helper()
	fullPath := filepath.Join(repositoryPath, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, contents, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustUserMediaPath(t *testing.T, value string) layout.Path {
	t.Helper()
	parsed, err := layout.ParseMedia(value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// listAllUserMedia walks a repository the way the scan index does, one whole
// directory listing at a time, and returns every observation by path.
func listAllUserMedia(t *testing.T, repositoryFS *RepositoryFS) (map[string]FileObservation, []WalkIssue) {
	t.Helper()
	observations := make(map[string]FileObservation)
	var issues []WalkIssue
	pending := []string{""}
	for len(pending) > 0 {
		directory := pending[0]
		pending = pending[1:]
		listing, err := repositoryFS.ListUserMediaDirectory(context.Background(), directory)
		if err != nil {
			t.Fatal(err)
		}
		issues = append(issues, listing.Issues...)
		for _, observation := range listing.Files {
			observations[observation.Path.String()] = observation
		}
		for _, observation := range listing.Directories {
			pending = append(pending, observation.Path.String())
		}
	}
	return observations, issues
}
