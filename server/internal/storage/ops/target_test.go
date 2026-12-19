package ops_test

import (
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestObserveTarget(t *testing.T) {
	w := newWorld(t)
	// An absent target samples the nearest present directory above it.
	f := w.svc.ObserveTarget(filepath.Join(w.root, "no", "such", "dir"))
	if f.Access != policy.AccessAbsent || f.Sample != policy.FailNone || f.SamplePath == "" || f.Filesystem == "" || f.MountPath == "" || f.Platform == "" {
		t.Fatalf("absent target %+v", f)
	}
	if f.RepoMarker.State != "absent" || f.RootMarker.State != "absent" {
		t.Fatalf("markers %+v %+v", f.RootMarker, f.RepoMarker)
	}
	// A present, non-empty target.
	f = w.svc.ObserveTarget(w.oneDir)
	if f.Access != policy.AccessPresent || f.Empty || f.Directory != policy.FailNone || f.RepoMarker.State != "valid" || f.RepoMarker.ID != w.one.String() {
		t.Fatalf("present target %+v", f)
	}
	// The Location root carries a root marker with its id.
	f = w.svc.ObserveTarget(w.root)
	if f.RootMarker.State != "valid" || f.RootMarker.ID != w.loc.String() {
		t.Fatalf("root marker %+v", f.RootMarker)
	}
	// An empty directory.
	empty := filepath.Join(w.root, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if f = w.svc.ObserveTarget(empty); !f.Empty || f.Access != policy.AccessPresent {
		t.Fatalf("empty target %+v", f)
	}
	// A file in the way of the sample is an observation that failed.
	file := filepath.Join(w.root, "afile")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f = w.svc.ObserveTarget(filepath.Join(file, "child")); f.Sample == policy.FailNone {
		t.Fatalf("a file as a parent: %+v", f)
	}
	// The path is cleaned and never trailing-slashed.
	if f = w.svc.ObserveTarget(w.oneDir + "/../one/"); f.Path != w.oneDir {
		t.Fatalf("path %q", f.Path)
	}
	// Placeholders are not probed on this platform (TODO(port)).
	if f.Placeholder || f.PlaceholderRead != policy.FailNone || f.Remote {
		t.Fatalf("%+v", f)
	}
	_ = id.ID{}
}

func TestAssessMountChangeBindsOpenReview(t *testing.T) {
	w := newWorld(t)
	w.writeAt(filepath.Join(w.root, "archive"), "x", "x")
	w.looseTree(filepath.Join(w.root, "archive"), id.Nth(4001), "A")
	base, err := w.svc.Assess(w.dl(), policy.IntentOpenRepository, id.ID{}, "archive")
	if err != nil || len(base.Risks) != 0 {
		t.Fatalf("%+v %v", base.Risks, err)
	}
	// The Location registered another mount than the one that backs it now.
	if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.SetMountFingerprint(w.loc, "someone-else")); err != nil {
		t.Fatal(err)
	}
	changed, err := w.svc.Assess(w.dl(), policy.IntentOpenRepository, id.ID{}, "archive")
	if err != nil || len(changed.Risks) != 1 || changed.Risks[0] != policy.RiskMountChanged || changed.Token == base.Token {
		t.Fatalf("%+v %v", changed.Risks, err)
	}
}
