package repofs_test

import (
	"errors"
	"io"
	"io/fs"
	"testing"

	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

// One WithHandle is one admit-handle and one release-handle, whatever the
// number of its Streams; a barrier entered between them refuses neither, and
// its drain waits for the release (amendment 528).
func TestWithHandleAdmitsOnceForSeveralStreams(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "original", 0o600)
	f.Write(t, ".lumilio/cache/artifacts/web.jpg", "derivative", 0o600)
	ga := &gateAdmitter{}
	reads := repofs.NewReads(repofs.Env{Admit: ga})
	a, web := media(t, "inbox/a.jpg"), mustPrivate(t, ".lumilio/cache/artifacts/web.jpg")
	var first, second string
	var firstSize, secondSize int64
	var midAdmits, midInFlight, midMaintenance int
	err := reads.WithHandle(f.Repo, func(h repofs.Handle) error {
		if err := h.Stream(a, func(r io.ReadSeeker, size, _ int64) error {
			b, err := io.ReadAll(r)
			first, firstSize = string(b), size
			return err
		}); err != nil {
			return err
		}
		// a barrier enters on the Repository between the two opens
		ga.g.Maintenance++
		midAdmits, midInFlight, midMaintenance = ga.admits, ga.g.InFlight, ga.g.Maintenance
		return h.Stream(web, func(r io.ReadSeeker, size, _ int64) error {
			b, err := io.ReadAll(r)
			second, secondSize = string(b), size
			return err
		})
	})
	if err != nil {
		t.Fatalf("WithHandle: %v", err)
	}
	if first != "original" || firstSize != 8 || second != "derivative" || secondSize != 10 {
		t.Fatalf("streams read %q (%d) and %q (%d)", first, firstSize, second, secondSize)
	}
	if ga.admits != 1 || ga.releases != 1 {
		t.Fatalf("two streams counted %d admissions and %d releases, want one of each", ga.admits, ga.releases)
	}
	// While the literal ran, the handle was held under the barrier: a drain
	// would have waited (barrier-draining), and returns once it is released.
	if midAdmits != 1 || midInFlight != 1 || midMaintenance != 1 {
		t.Fatalf("between the streams: %d admissions, %d in flight, %d barriers", midAdmits, midInFlight, midMaintenance)
	}
	if !ga.g.Drained() {
		t.Fatalf("after the release the gate is %+v, not drained", ga.g)
	}
	// A new handle is refused at once under that barrier.
	if err := reads.WithHandle(f.Repo, func(repofs.Handle) error { return nil }); !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("a new handle under the barrier: %v", err)
	}
}

// A Handle kept past its literal, and the zero Handle, answer ErrStopped and
// open nothing (amendment 528).
func TestHandleOutsideItsLiteralIsStopped(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "x", 0o600)
	ga := &gateAdmitter{}
	reads := repofs.NewReads(repofs.Env{Admit: ga})
	a := media(t, "inbox/a.jpg")
	var kept repofs.Handle
	inside := false
	if err := reads.WithHandle(f.Repo, func(h repofs.Handle) error {
		kept = h
		return h.Stream(a, func(io.ReadSeeker, int64, int64) error { inside = true; return nil })
	}); err != nil || !inside {
		t.Fatalf("inside the literal: %v (opened %v)", err, inside)
	}
	ran := false
	if err := kept.Stream(a, func(io.ReadSeeker, int64, int64) error { ran = true; return nil }); !errors.Is(err, repofs.ErrStopped) || ran {
		t.Errorf("a handle kept past its literal: %v (fn ran %v)", err, ran)
	}
	if err := (repofs.Handle{}).Stream(a, func(io.ReadSeeker, int64, int64) error { ran = true; return nil }); !errors.Is(err, repofs.ErrStopped) || ran {
		t.Errorf("the zero handle: %v (fn ran %v)", err, ran)
	}
	if ga.admits != 1 || ga.releases != 1 {
		t.Errorf("a stopped handle admitted: %d admissions, %d releases", ga.admits, ga.releases)
	}
}

// Handle.Stream answers as WithStream: a file that is not regular is
// ErrEntryUnsupported and an absent one fs.ErrNotExist; neither ends the
// handle, which still opens the next file.
func TestHandleStreamAnswers(t *testing.T) {
	f := repofstest.New(t, "", "")
	f.Write(t, "inbox/a.jpg", "abc", 0o600)
	dir, absent, a := media(t, "inbox"), media(t, "inbox/none.jpg"), media(t, "inbox/a.jpg")
	var dirErr, absentErr error
	var got string
	err := f.Reads.WithHandle(f.Repo, func(h repofs.Handle) error {
		dirErr = h.Stream(dir, func(io.ReadSeeker, int64, int64) error { return nil })
		absentErr = h.Stream(absent, func(io.ReadSeeker, int64, int64) error { return nil })
		return h.Stream(a, func(r io.ReadSeeker, _, _ int64) error {
			b, err := io.ReadAll(r)
			got = string(b)
			return err
		})
	})
	if err != nil || got != "abc" {
		t.Fatalf("after two refused opens: %q %v", got, err)
	}
	if !errors.Is(dirErr, repofs.ErrEntryUnsupported) {
		t.Errorf("a directory: %v", dirErr)
	}
	if !errors.Is(absentErr, fs.ErrNotExist) || errors.Is(absentErr, repofs.ErrOffline) {
		t.Errorf("an absent file: %v", absentErr)
	}
	// What fn returns is what WithHandle returns.
	sentinel := errors.New("from fn")
	if err := f.Reads.WithHandle(f.Repo, func(repofs.Handle) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Errorf("fn's error: %v", err)
	}
}
