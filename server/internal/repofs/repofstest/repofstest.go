// Package repofstest is the fixture seam of the Repository tree: a real
// Repository in t.TempDir(), initialised and marked as the old server leaves
// it, with a generation of file-changing capabilities, a deterministic
// identifier sequence and a way to compare whole trees (DESIGN 13).
package repofstest

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
)

// Epoch is the creation time of every fixture marker (a +08:00 offset, as the
// old server writes the local one).
var Epoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("", 8*3600))

// Rules are the volume rules the fixtures assume.
var Rules = repofs.VolumeRules{Case: repofs.CaseSensitive, Norm: repofs.NormNone}

// Fixture is one Repository of one test. Its Repo reads as an active row
// (amendment 529) and carries the zero Cutover.
type Fixture struct {
	Dir    string
	Repo   repofs.Repo
	Marker repofs.RepoMarker
	Fence  *repofs.Fence
	Gen    *repofs.Generation
	Reads  repofs.Reads
	Scan   repofs.ScanFS
	IDs    *id.Sequence
}

// Option changes the Env of a fixture (a seam a test needs).
type Option func(*repofs.Env)

// WithLink replaces os.Root.Link, to simulate a volume without hard links.
func WithLink(link func(root *os.Root, from, to string) error) Option {
	return func(e *repofs.Env) { e.Link = link }
}

// WithRenameNoReplace replaces hostfs.RenameNoReplace, the no-replace rename of
// a TrashFS move on a volume without hard links.
func WithRenameNoReplace(rename func(fromDir *os.File, fromName string, toDir *os.File, toName string) error) Option {
	return func(e *repofs.Env) { e.RenameNoReplace = rename }
}

// WithSyncDirectory replaces hostfs.SyncDirectory, to make a directory fsync fail.
func WithSyncDirectory(sync func(*os.File) error) Option {
	return func(e *repofs.Env) { e.SyncDirectory = sync }
}

// New makes an initialised Repository with the given strategy and duplicate mode
// (empty: the creation defaults).
func New(t testing.TB, s repofs.Strategy, d repofs.DuplicateMode, opts ...Option) *Fixture {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "primary")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ids := &id.Sequence{}
	env := repofs.Env{IDs: ids}
	for _, o := range opts {
		o(&env)
	}
	fence := repofs.NewFence()
	gen := repofs.NewGeneration(fence, env)
	if err := gen.Lifecycle.Init(dir); err != nil {
		t.Fatal(err)
	}
	m, err := repofs.NewRepoMarker(id.Nth(1000), "Primary", Epoch, s, d)
	if err != nil {
		t.Fatal(err)
	}
	if err := gen.Lifecycle.WriteRepoMarkerGuarded(dir, m, id.ID{}); err != nil {
		t.Fatal(err)
	}
	f := &Fixture{Dir: dir, Marker: m, Fence: fence, Gen: gen, IDs: ids,
		Repo:  repofs.Repo{ID: m.ID(), Location: id.Nth(1001), Dir: dir, Rules: Rules, Reachability: "active"},
		Reads: repofs.NewReads(env), Scan: repofs.NewScanFS(env)}
	t.Cleanup(func() { _ = fence.Close(wait.Deadline{}) })
	return f
}

// Write puts a file in the tree at a slash path, creating parents 0755.
func (f *Fixture) Write(t testing.TB, rel string, data string, perm fs.FileMode) {
	t.Helper()
	p := filepath.Join(f.Dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, perm); err != nil {
		t.Fatal(err)
	}
}

// Node is one entry of a tree snapshot.
type Node struct {
	Mode    fs.FileMode
	Content string // files only
}

// Snapshot is every entry under dir, by slash path: its mode and, for a file,
// its content. Lock files and the umask-dependent bits are kept as found.
func Snapshot(t testing.TB, dir string) map[string]Node {
	t.Helper()
	out := map[string]Node{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		n := Node{Mode: info.Mode()}
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			n.Content = string(b)
		}
		out[filepath.ToSlash(rel)] = n
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Names is the sorted slash paths of a snapshot.
func Names(s map[string]Node) []string {
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
