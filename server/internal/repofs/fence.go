package repofs

import (
	"fmt"
	"os"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// Fence belongs to one generation. Every method of a file-changing capability
// enters it and leaves it on return; after Close every call refuses with
// ErrStopped before it touches the disk, and Close waits until no call is in
// flight (DESIGN 11, amendments 140, 141, 252).
type Fence struct {
	st   *cell.Cell[fenceState]
	done wait.Signal
}

type fenceState struct {
	closed   bool
	inFlight int
}

// NewFence makes an open fence.
func NewFence() *Fence { return &Fence{st: cell.New(fenceState{})} }

// enter admits one call. The caller must call the returned leave exactly once.
func (f *Fence) enter() (leave func(), err error) {
	if f == nil {
		return nil, ErrStopped
	}
	ok := cell.Do(f.st, func(s *fenceState) bool {
		if s.closed {
			return false
		}
		s.inFlight++
		return true
	})
	if !ok {
		return nil, ErrStopped
	}
	return func() {
		idle := cell.Do(f.st, func(s *fenceState) bool {
			s.inFlight--
			return s.closed && s.inFlight == 0
		})
		if idle {
			f.done.Notify()
		}
	}, nil
}

// InFlight is the number of calls inside the fence.
func (f *Fence) InFlight() int { return cell.Do(f.st, func(s *fenceState) int { return s.inFlight }) }

// Closed reports a closed fence.
func (f *Fence) Closed() bool { return cell.Do(f.st, func(s *fenceState) bool { return s.closed }) }

// Close refuses every later call and waits, until dl, for the calls in flight.
// It is idempotent; a second call waits again.
func (f *Fence) Close(dl wait.Deadline) error {
	w := f.done.Waiter()
	for {
		idle := cell.Do(f.st, func(s *fenceState) bool {
			s.closed = true
			return s.inFlight == 0
		})
		if idle {
			return nil
		}
		if err := w.Wait(dl); err != nil {
			return err
		}
	}
}

// Admitter is the access barrier of repofs/access as repofs uses it: admission
// answers at once, never waits, and refuses a handle whose cutover, the
// sequence read before its row, is older than a committed path or identity
// change (INV-52; amendments 530, 532). The release is idempotent.
type Admitter interface {
	Admit(repo Repo) (release func(), err error)
}

// AdmitAll is the admitter of a tree no barrier guards (tests, tools).
type AdmitAll struct{}

// Admit admits everything.
func (AdmitAll) Admit(Repo) (func(), error) { return func() {}, nil }

// Repo is a Repository as repofs opens it: from its own row and marker. Dir is
// absolute; Rules are measured; Location is the row's Storage Location, which
// admission checks against a Location barrier; Cutover is the access
// coordinator's sequence read before the snapshot that read the row (amendment
// 530); Reachability is that row's repositories.reachability text, "" when no
// row was read (amendment 529). A handle call decides Reachability after its
// admission (core.run).
type Repo struct {
	ID           id.ID
	Location     id.ID
	Dir          string
	Rules        VolumeRules
	Cutover      Cutover
	Reachability string
}

// Cutover is the access coordinator's cutover sequence, read before the
// catalog snapshot that read a Repository's row. Only access.View makes one
// that is not zero (rule sole-caller on MintCutover); no literal sets it. The
// zero Cutover is older than every commit (DESIGN 11, amendment 530).
type Cutover struct{ seq uint64 }

// MintCutover makes the Cutover of sequence seq. Its one caller is access.View.
func MintCutover(seq uint64) Cutover { return Cutover{seq: seq} }

// Seq is the sequence the Cutover carries.
func (c Cutover) Seq() uint64 { return c.seq }

// The reachability texts a handle call decides (repository-reachability,
// column handle-open). repofs cannot import internal/storage (3.3), so it
// compares the row's text with its own constants.
const (
	reachActive      = "active"
	reachMaintenance = "maintenance"
)

// reachable is repository-reachability's handle-open column for the row a Repo
// was made from (DESIGN 11, amendment 529; legacy:
// server/internal/storage/repository_fs.go:176-185).
func reachable(reachability string) error {
	switch reachability {
	case reachActive:
		return nil
	case reachMaintenance:
		return fmt.Errorf("%w: repository is under maintenance", ErrBusy)
	case "":
		return fmt.Errorf("%w: no repository row", ErrOffline)
	default:
		return fmt.Errorf("%w: reachability=%s", ErrOffline, reachability)
	}
}

// Env is what every capability shares.
type Env struct {
	Admit Admitter
	IDs   id.Source
	// Link makes `to` another name of `from` below root. Nil is os.Root.Link.
	// It is the seam a test uses to simulate a volume without hard links.
	Link func(root *os.Root, from, to string) error
	// RenameNoReplace renames fromDir/fromName to toDir/toName and fails when
	// the destination exists (fs.ErrExist), or when the filesystem cannot refuse
	// to replace (errors.ErrUnsupported). Nil is hostfs.RenameNoReplace.
	RenameNoReplace func(fromDir *os.File, fromName string, toDir *os.File, toName string) error
	// SyncDirectory fsyncs an open directory. Nil is hostfs.SyncDirectory. It is
	// the seam a test uses to make a directory fsync fail.
	SyncDirectory func(*os.File) error
}

func (e Env) admitter() Admitter {
	if e.Admit == nil {
		return AdmitAll{}
	}
	return e.Admit
}

func (e Env) ids() id.Source {
	if e.IDs == nil {
		return id.Random()
	}
	return e.IDs
}

// BarrierToken is what a maintenance barrier gives UnderBarrier: Owns is nil
// only while the barrier is entered and has drained repo. Any other answer
// refuses the call.
type BarrierToken interface {
	Owns(repo id.ID) error
}

// UnderBarrier binds l to the barrier t: its calls keep the generation's fence
// and the zero ID, Location and Dir refusals (ErrPathInvalid), ask t.Owns
// instead of admission, and count no
// handle. Its only caller is repofs/access (rule sole-caller): any other
// holder of a LifecycleFS could otherwise skip admission with a token of its own.
func UnderBarrier(l LifecycleFS, t BarrierToken) LifecycleFS {
	if l.c == nil || t == nil {
		return LifecycleFS{}
	}
	return LifecycleFS{c: &core{env: l.c.env, fence: l.c.fence, token: t, lifecycle: l.c.lifecycle}}
}

// core runs one file operation: fence (when fenced), admission (or the
// barrier token when bound), the row's reachability (a handle of any
// capability but LifecycleFS), one root. A call admitted as a handle also
// verifies the marker as the old OpenContext did; a barrier-bound call does
// not (amendment 472).
type core struct {
	env   Env
	fence *Fence       // nil for the read-only capabilities
	token BarrierToken // non-nil: bound by UnderBarrier
	// lifecycle marks LifecycleFS's core, set at construction: its handles do
	// not decide the row's reachability, which the lifecycle and recovery code
	// decides at its own open (amendment 529).
	lifecycle bool
}

func (c *core) run(repo Repo, fn func(t *tree) error) error {
	if c == nil {
		return ErrStopped
	}
	if c.fence != nil {
		leave, err := c.fence.enter()
		if err != nil {
			return err
		}
		defer leave()
	}
	if repo.ID.IsZero() || repo.Location.IsZero() || repo.Dir == "" {
		return ErrPathInvalid
	}
	if c.token != nil {
		if err := c.token.Owns(repo.ID); err != nil {
			return err
		}
	} else {
		release, err := c.env.admitter().Admit(repo)
		if err != nil {
			return err
		}
		defer release()
		// The row's reachability is decided after the admission and before the
		// root is opened, as the old OpenContext did; a refusal releases the
		// admission (amendment 529).
		if !c.lifecycle {
			if err := reachable(repo.Reachability); err != nil {
				return err
			}
		}
	}
	// An unopenable root is ErrOffline, never an absent file (amendment 472).
	t, err := openTree(repo.Dir, c.env)
	if err != nil {
		return err
	}
	defer t.close()
	// A handle reads the marker as OpenContext did; a barrier-bound call does
	// not (amendment 472).
	if c.token == nil {
		if err := t.verifyMarker(repo.ID); err != nil {
			return err
		}
	}
	return fn(t)
}

// Generation holds the capabilities of one generation. The five that change a
// file share its fence; their constructors are unexported, so a writer of a
// Repository cannot hold one that is not counted (rule sole-caller on
// NewGeneration, amendment 303).
type Generation struct {
	Upload    UploadFS
	Trash     TrashFS
	Artifacts ArtifactFS
	Sidecars  SidecarFS
	Lifecycle LifecycleFS
}

// NewGeneration makes the file-changing capabilities of one generation.
// LifecycleFS has a core of its own, on the same fence, that skips the row's
// reachability (amendment 529).
func NewGeneration(f *Fence, env Env) *Generation {
	c := &core{env: env, fence: f}
	return &Generation{
		Upload:    UploadFS{c: c},
		Trash:     TrashFS{c: c},
		Artifacts: ArtifactFS{c: c},
		Sidecars:  SidecarFS{c: c},
		Lifecycle: LifecycleFS{c: &core{env: env, fence: f, lifecycle: true}},
	}
}

// NewReads makes the read capability; it has no fence and no way to change a file.
func NewReads(env Env) Reads { return Reads{c: &core{env: env}} }

// NewScanFS makes the scan capability: Lstat, read a directory, hash, ProveAbsent.
func NewScanFS(env Env) ScanFS { return ScanFS{c: &core{env: env}} }

// fenced runs fn inside the fence with no Repository: a create or a probe
// that comes before a Repository has an identity.
func (c *core) fenced(fn func() error) error {
	if c == nil {
		return ErrStopped
	}
	if c.fence != nil {
		leave, err := c.fence.enter()
		if err != nil {
			return err
		}
		defer leave()
	}
	return fn()
}
