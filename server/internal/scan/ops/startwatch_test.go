package ops

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
)

// The race of amendment 568 made a certainty: a start's walk lists a root, then
// asks the predicate about each entry before it lstats it. These tests hand a
// predicate that removes one entry when it is asked about it, as the capacity
// monitor removes its probe between the listing and the lstat, and then
// answers repofs.IsReserved as StartWatch does.

// startRoot makes a root with the given files and directories (a name ending
// in "/" is a directory) and answers the dir path of the root, the path the
// watch is started at (a symlink to it, so the start must resolve it) and the
// canonical path the library reports.
func startRoot(t *testing.T, entries ...string) (dir, link, canonical string) {
	t.Helper()
	base := t.TempDir()
	dir = filepath.Join(base, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		p := filepath.Join(dir, filepath.FromSlash(e))
		if e[len(e)-1] == '/' {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link = filepath.Join(base, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, link, canonical
}

// removing answers a predicate that removes target (a path below root) the
// first time it is asked about it, then answers repofs.IsReserved, and a count
// of the times it was asked about target.
func removing(t *testing.T, root, target string) (func(rel string) bool, *int) {
	asked := new(int)
	return func(rel string) bool {
		if rel == target {
			*asked++
			if *asked == 1 {
				if err := os.Remove(filepath.Join(root, filepath.FromSlash(target))); err != nil {
					t.Errorf("removing %s: %v", target, err)
				}
			}
		}
		return repofs.IsReserved(rel)
	}, asked
}

// requireStartWalk skips a test of the start's walk where the library has
// none: FSEvents (macOS) and ReadDirectoryChangesW (Windows) watch a whole tree
// natively, so no entry can vanish during a start and the predicate is never
// asked.
func requireStartWalk(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skipf("the watch of a tree on %s starts without a walk", runtime.GOOS)
	}
}

func startDeadline() wait.Deadline {
	return wait.Quiesce.Start(clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)))
}

// A reserved probe that vanishes during the walk does not fail the start, and
// the walk still entered the user's tree: a file created in inbox/ afterwards
// is delivered.
func TestAWatchStartsWhenAReservedProbeVanishesDuringItsWalk(t *testing.T) {
	requireStartWalk(t)
	const probe = ".lumilio-tmp-permission-probe-1"
	dir, link, canonical := startRoot(t, "inbox/a.jpg", probe)
	skip, asked := removing(t, dir, probe)
	s, err := startWatch(link, skip)
	if err != nil {
		t.Fatalf("the start failed: %v", err)
	}
	defer s.Stop()
	if *asked != 1 {
		t.Fatalf("the walk asked about the probe %d times, want 1", *asked)
	}
	if _, err := os.Lstat(filepath.Join(dir, probe)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the probe was not removed during the walk: %v", err)
	}
	created := filepath.Join(dir, "inbox", "b.jpg")
	if err := os.WriteFile(created, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(canonical, "inbox", "b.jpg")
	for {
		ev, err := s.Next(startDeadline())
		if err != nil {
			t.Fatal(err)
		}
		if ev.Path == want {
			return
		}
	}
}

// A user file that vanishes during the walk fails the start with the
// library's not-exist error for the file's own canonical path: no retry.
func TestAWatchFailsToStartWhenAUserFileVanishesDuringItsWalk(t *testing.T) {
	requireStartWalk(t)
	dir, link, canonical := startRoot(t, "inbox/", "photo.jpg")
	skip, asked := removing(t, dir, "photo.jpg")
	s, err := startWatch(link, skip)
	if err == nil {
		s.Stop()
		t.Fatal("the start did not fail")
	}
	if s != nil {
		t.Fatalf("a failed start answered a stream %#v", s)
	}
	if *asked != 1 {
		t.Fatalf("the walk asked about photo.jpg %d times, want 1 (no repeated attempt)", *asked)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want not-exist", err)
	}
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Path != filepath.Join(canonical, "photo.jpg") {
		t.Fatalf("error = %#v, want a *fs.PathError of %s", err, filepath.Join(canonical, "photo.jpg"))
	}
}

// A root that does not exist fails the start, with the not-exist error of the
// root itself.
func TestAWatchOfAMissingRootFailsToStart(t *testing.T) {
	parent, perr := filepath.EvalSymlinks(t.TempDir())
	if perr != nil {
		t.Fatal(perr)
	}
	root := filepath.Join(parent, "gone")
	s, err := StartWatch(root)
	if err == nil {
		s.Stop()
		t.Fatal("the start did not fail")
	}
	if s != nil {
		t.Fatalf("a failed start answered a stream %#v", s)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want not-exist", err)
	}
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Path != root {
		t.Fatalf("error = %#v, want a *fs.PathError of %s", err, root)
	}
}
