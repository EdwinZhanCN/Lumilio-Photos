package repofs_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/repofs/states"
)

// gateAdmitter admits through one states.Gate, as access.Coordinator does for
// one Repository, and counts what it admitted and released. A test changes
// its counts directly (a barrier entered: Maintenance++).
type gateAdmitter struct {
	g                states.Gate
	admits, releases int
}

func (a *gateAdmitter) Admit(r repofs.Repo) (func(), error) {
	next, err := a.g.Admit(r.Cutover.Seq())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", repofs.ErrBusy, err)
	}
	a.g = next
	a.admits++
	return func() {
		a.g, _ = a.g.Release()
		a.releases++
	}, nil
}

// handleCalls is one handle call of each capability that decides the row's
// reachability (amendment 529).
func handleCalls(t *testing.T, f *repofstest.Fixture, env repofs.Env) map[string]func(repofs.Repo) error {
	t.Helper()
	gen := repofs.NewGeneration(repofs.NewFence(), env)
	reads, scan := repofs.NewReads(env), repofs.NewScanFS(env)
	p := media(t, "inbox/a.jpg")
	return map[string]func(repofs.Repo) error{
		"Reads.ReadAll": func(r repofs.Repo) error { _, err := reads.ReadAll(r, p, 0); return err },
		"Reads.WithHandle": func(r repofs.Repo) error {
			return reads.WithHandle(r, func(repofs.Handle) error { return nil })
		},
		"Reads.WithStream": func(r repofs.Repo) error {
			return reads.WithStream(r, p, func(io.ReadSeeker, int64, int64) error { return nil })
		},
		"ScanFS.Lstat":           func(r repofs.Repo) error { _, err := scan.Lstat(r, p); return err },
		"UploadFS.RemoveSession": func(r repofs.Repo) error { return gen.Upload.RemoveSession(r, id.Nth(77)) },
		"TrashFS.ListInfo":       func(r repofs.Repo) error { _, _, err := gen.Trash.ListInfo(r); return err },
		"ArtifactFS.List":        func(r repofs.Repo) error { _, err := gen.Artifacts.List(r); return err },
		"SidecarFS.ReadStudio": func(r repofs.Repo) error {
			_, err := gen.Sidecars.ReadStudio(r, id.Nth(78))
			if errors.Is(err, fs.ErrNotExist) {
				return nil // admitted and opened: no studio file
			}
			return err
		},
	}
}

// The row's reachability is decided after the admission and before the root
// is opened, for a handle of every capability but LifecycleFS; a refusal
// releases the admission (DESIGN 11, amendment 529; repository-reachability,
// handle-open).
func TestReachabilityDecidedAfterAdmission(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "x", 0o600)
	cases := []struct {
		reach string
		want  func(error) bool
	}{
		{"active", func(err error) bool { return err == nil }},
		{"maintenance", func(err error) bool {
			return errors.Is(err, repofs.ErrBusy) && !errors.Is(err, repofs.ErrOffline) && strings.Contains(err.Error(), "repository is under maintenance")
		}},
		{"", func(err error) bool {
			return errors.Is(err, repofs.ErrOffline) && !errors.Is(err, repofs.ErrBusy) && strings.Contains(err.Error(), "no repository row")
		}},
	}
	for _, other := range []string{"offline", "identity_error", "recovery_required", "unknown-state"} {
		cases = append(cases, struct {
			reach string
			want  func(error) bool
		}{other, func(err error) bool {
			return errors.Is(err, repofs.ErrOffline) && !errors.Is(err, repofs.ErrBusy) && strings.Contains(err.Error(), "reachability="+other)
		}})
	}
	for _, c := range cases {
		ga := &gateAdmitter{}
		for name, call := range handleCalls(t, f, repofs.Env{Admit: ga, IDs: f.IDs}) {
			before := ga.admits
			r := f.Repo
			r.Reachability = c.reach
			if err := call(r); !c.want(err) {
				t.Errorf("%q, %s: %v", c.reach, name, err)
			}
			if ga.admits != before+1 {
				t.Errorf("%q, %s: %d admissions, want one", c.reach, name, ga.admits-before)
			}
			// The admission is released whatever the answer: the gate is idle again.
			if ga.g.State() != states.BarrierOpenIdle || ga.admits != ga.releases {
				t.Errorf("%q, %s: gate %+v after %d admissions and %d releases", c.reach, name, ga.g, ga.admits, ga.releases)
			}
		}
	}
	// The decision comes before the root and the marker: a refused row opens
	// nothing, so a missing root or another Repository's marker answers the row.
	ga := &gateAdmitter{}
	for name, call := range handleCalls(t, f, repofs.Env{Admit: ga, IDs: f.IDs}) {
		gone := f.Repo
		gone.Dir, gone.Reachability = filepath.Join(f.Dir, "nowhere"), "offline"
		if err := call(gone); !errors.Is(err, repofs.ErrOffline) || strings.Contains(err.Error(), "nowhere") {
			t.Errorf("%s, offline row, missing root: %v", name, err)
		}
		other := f.Repo
		other.ID, other.Reachability = id.Nth(5), "identity_error"
		if err := call(other); !errors.Is(err, repofs.ErrOffline) || errors.Is(err, repofs.ErrMarkerIdentity) {
			t.Errorf("%s, identity_error row, another marker: %v", name, err)
		}
	}
}

// A barrier on a Repository whose row is not active answers busy: the
// admission comes first, as in the old OpenContext (amendment 529).
func TestBarrierBeforeReachability(t *testing.T) {
	f := repofstest.New(t, "", "")
	for _, reach := range []string{"offline", "", "maintenance", "recovery_required"} {
		ga := &gateAdmitter{g: states.Gate{Maintenance: 1}}
		for name, call := range handleCalls(t, f, repofs.Env{Admit: ga, IDs: f.IDs}) {
			r := f.Repo
			r.Reachability = reach
			if err := call(r); !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) || strings.Contains(err.Error(), "reachability=") {
				t.Errorf("%q under a barrier, %s: %v", reach, name, err)
			}
		}
		if ga.admits != 0 || !ga.g.Drained() {
			t.Errorf("%q under a barrier: %d admissions, gate %+v", reach, ga.admits, ga.g)
		}
	}
}

// LifecycleFS does not decide the row's reachability: a handle it opens on a
// Repository whose row is offline, or that no row gave, is admitted and opens
// (amendment 529). Its barrier-bound form skips it too.
func TestLifecycleSkipsReachability(t *testing.T) {
	f := repofstest.New(t, "", "")
	ga := &gateAdmitter{}
	gen := repofs.NewGeneration(repofs.NewFence(), repofs.Env{Admit: ga, IDs: f.IDs})
	for _, reach := range []string{"offline", "", "maintenance", "identity_error"} {
		r := f.Repo
		r.Reachability = reach
		if _, _, err := gen.Lifecycle.ListReceipts(r); err != nil {
			t.Errorf("Lifecycle.ListReceipts, %q: %v", reach, err)
		}
		if _, err := gen.Lifecycle.ReadPrivate(r, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 0); err != nil {
			t.Errorf("Lifecycle.ReadPrivate, %q: %v", reach, err)
		}
		bound := repofs.UnderBarrier(gen.Lifecycle, tokenFunc(func(id.ID) error { return nil }))
		if _, _, err := bound.ListReceipts(r); err != nil {
			t.Errorf("bound ListReceipts, %q: %v", reach, err)
		}
	}
	if ga.admits != 8 || ga.releases != 8 {
		t.Errorf("lifecycle handles: %d admissions, %d releases, want 8 of each", ga.admits, ga.releases)
	}
	// The other capabilities of the same generation still decide it.
	r := f.Repo
	r.Reachability = "offline"
	if _, _, err := gen.Trash.ListInfo(r); !errors.Is(err, repofs.ErrOffline) {
		t.Errorf("TrashFS of the same generation, offline: %v", err)
	}
}

// The handle's cutover is what admission sees; the zero Cutover is sequence 0
// (amendment 530), older than every commit.
func TestCutoverIsOpaque(t *testing.T) {
	if (repofs.Cutover{}).Seq() != 0 || repofs.MintCutover(9).Seq() != 9 {
		t.Fatal("Seq does not give back the minted sequence")
	}
	f := repofstest.New(t, "", "")
	ga := &gateAdmitter{g: states.Gate{Committed: 1}}
	reads := repofs.NewReads(repofs.Env{Admit: ga})
	if _, err := reads.ReadAll(f.Repo, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 0); !errors.Is(err, repofs.ErrBusy) || !strings.Contains(err.Error(), "stale cutover") {
		t.Errorf("the zero Cutover after a commit: %v", err)
	}
	r := f.Repo
	r.Cutover = repofs.MintCutover(1)
	if _, err := reads.ReadAll(r, mustPrivate(t, ".lumilio/cache/CACHEDIR.TAG"), 0); err != nil {
		t.Errorf("a current Cutover: %v", err)
	}
}
