// Package ops is the operations of the backup unit (DESIGN 5.4, 6.1, 8.1,
// 8.3): the backups directory (list, download path, delete), the backup
// request and its delivery, the periodic request loop, the Restore command
// and the restore side of app.Run, all through backup/ops.Journal and
// backup/store.Requests.
package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	settingsstore "lumilio.dev/server/internal/settings/store"
	"lumilio.dev/server/internal/setup"
	setupstore "lumilio.dev/server/internal/setup/store"
	"lumilio.dev/server/internal/statefs"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// KindBackup is the delivery kind of a backup request (DESIGN 7.2).
const KindBackup = "backup_catalog"

// PeriodicInterval is the heartbeat of backup-periodic: a periodic request
// at start and then every hour; the policy decides in the run whether one is
// due (legacy: app.go:791, queue/scheduler.go:516-531).
const PeriodicInterval = time.Hour

// DeriveBatch is how many pending requests one deriver pass reads (legacy:
// the scheduler's batch, queue/scheduler.go:430).
const DeriveBatch = 100

var (
	// ErrNoOperation is a restore operation that does not exist (404; legacy:
	// os.ErrNotExist from ReadRestoreOperation).
	ErrNoOperation = errors.New("restore operation not found")
	// ErrInvalidOperationID is a restore operation id that is not an
	// identifier, so no operation has it (404).
	ErrInvalidOperationID = errors.New("invalid restore operation id")
	// ErrNoBackup is a delete or a restore naming a snapshot that is not in
	// the backups directory (404).
	ErrNoBackup = errors.New("backup not found")
	// ErrStopped is a Restore command begun after Quiesce (DESIGN 8.3).
	ErrStopped = errors.New("backup: the restore commands are stopping")
)

// Lane is the writer a transaction goes through (DESIGN 6.1, amendment 413).
type Lane uint8

// The two lanes.
const (
	Foreground Lane = iota
	Background
)

// Policy is the backup settings a run reads (legacy: settings.Backup).
type Policy struct {
	Enabled       bool
	IntervalHours int
	KeepLast      int
}

// Catalog is what the operations ask of the catalog. The production form
// (NewCatalog) puts each read on a snapshot of the generation's reader and
// each write on its lane; a test gives the operations its own.
type Catalog interface {
	// Request is E1 (force) or E2 of catalog-backup-request.
	Request(l Lane, dl wait.Deadline, force bool, class states.Class) (id.ID, error)
	// Get reads a request; its State is (none) when there is none.
	Get(dl wait.Deadline, rid id.ID) (store.Request, error)
	// Settle is E6 of catalog-backup-request, on the background lane.
	Settle(dl wait.Deadline, rid id.ID) (backup.RequestState, error)
	// Ready reports whether first-run setup is complete (the Initialized gate).
	Ready(dl wait.Deadline) (bool, error)
	// LibraryID is the identity of the live catalog's library.
	LibraryID(dl wait.Deadline) (string, error)
	// Snapshot copies the live catalog to a new standalone file at path.
	Snapshot(dl wait.Deadline, path string) error
}

// NewCatalog is the Catalog over the generation's catalog.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

func (c liveCatalog) writer(l Lane) *catalog.Writer {
	if l == Foreground {
		return c.fg
	}
	return c.bg
}

func (c liveCatalog) Request(l Lane, dl wait.Deadline, force bool, class states.Class) (id.ID, error) {
	return catalog.Transact(c.writer(l), dl, store.Requests{}.Request(force, class))
}

func (c liveCatalog) Get(dl wait.Deadline, rid id.ID) (store.Request, error) {
	return catalog.View(c.reader, dl, store.Requests{}.Get(rid))
}

func (c liveCatalog) Settle(dl wait.Deadline, rid id.ID) (backup.RequestState, error) {
	return catalog.Transact(c.bg, dl, store.Requests{}.Settle(rid))
}

func (c liveCatalog) Ready(dl wait.Deadline) (bool, error) {
	_, err := catalog.View(c.reader, dl, setupstore.SystemState{}.Admit())
	if errors.Is(err, setup.ErrNotInitialized) {
		return false, nil
	}
	return err == nil, err
}

func (c liveCatalog) LibraryID(dl wait.Deadline) (string, error) {
	return catalog.View(c.reader, dl, store.Library())
}

func (c liveCatalog) Snapshot(dl wait.Deadline, path string) error {
	return catalog.Snapshot(dl, c.reader, path)
}

// Admission is the governor as the backup delivery uses it.
type Admission interface {
	Demands() states.DemandCatalog
	Run(dl wait.Deadline, d work.Demand, fn func() error) error
}

var _ Admission = (*work.Governor)(nil)

// Config is what the operations are made with.
type Config struct {
	Catalog Catalog
	// DatabasePath is the live catalog's file; BackupsPath the backups
	// directory (DESIGN 4.2).
	DatabasePath string
	BackupsPath  string
	Clock        clock.Clock
	IDs          id.Source
	// Version and ConfigSchemaVersion go into every manifest.
	Version             string
	ConfigSchemaVersion int
	Settings            func(dl wait.Deadline) (Policy, error)
	// Admission is the governor; nil runs a delivery without one.
	Admission Admission
	// Restart ends the generation so that app.Run applies the restore
	// (DESIGN 8.1); nil is the old "runtime restart hook is unavailable".
	Restart func()
	Log     *slog.Logger
}

// Service is the backup operations of one generation.
type Service struct {
	cfg     Config
	log     *slog.Logger
	journal *Journal
	fence   *fence
}

// New makes the service.
func New(cfg Config) (*Service, error) {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	j, err := NewJournal(cfg.DatabasePath, cfg.Clock, cfg.Log)
	if err != nil {
		return nil, err
	}
	return &Service{cfg: cfg, log: cfg.Log, journal: j, fence: newFence()}, nil
}

// ---- the backups directory ----

// Entry is one finalized snapshot with its manifest's provenance.
type Entry struct {
	Name          string
	SizeBytes     int64
	CreatedAt     time.Time
	AppVersion    string
	SQLiteVersion string
	RestorePoint  bool
}

// List is the snapshots of the backups directory, newest first (legacy:
// system/backup.go:77-115): a name that does not parse, a missing or
// unreadable manifest and a size other than the manifest's are skipped.
func (s *Service) List() ([]Entry, error) {
	entries, err := os.ReadDir(s.cfg.BackupsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Entry{}, nil
		}
		return nil, fmt.Errorf("read backups directory: %w", err)
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		created, ok := statefs.ParseSnapshotName(name)
		if !ok {
			continue
		}
		m, err := statefs.ReadManifest(filepath.Join(s.cfg.BackupsPath, statefs.ManifestName(name)))
		if err != nil {
			continue
		}
		st, err := e.Info()
		if err != nil || st.Size() != m.DatabaseSize {
			continue
		}
		out = append(out, Entry{Name: name, SizeBytes: st.Size(), CreatedAt: created, AppVersion: m.AppVersion,
			SQLiteVersion: m.SQLiteVersion, RestorePoint: statefs.IsProtectedName(name)})
	}
	sort.Slice(out, func(i, k int) bool { return out[i].CreatedAt.After(out[k].CreatedAt) })
	return out, nil
}

// ResolvePath is the path of a snapshot name; backup.ErrInvalidName for a
// name that is not one (legacy: system/backup.go:127-132).
func (s *Service) ResolvePath(name string) (string, error) {
	if _, ok := statefs.ParseSnapshotName(name); !ok || filepath.Base(name) != name {
		return "", fmt.Errorf("%w: %q", backup.ErrInvalidName, name)
	}
	return filepath.Join(s.cfg.BackupsPath, name), nil
}

// Delete removes a snapshot and then its manifest (legacy:
// system/backup.go:134-146). A snapshot that is not there is ErrNoBackup,
// before anything is removed; a missing manifest after it is an error.
func (s *Service) Delete(name string) error {
	path, err := s.ResolvePath(name)
	if err != nil {
		return err
	}
	if err := snapshotExists(path, name); err != nil {
		return err
	}
	for _, artifact := range []string{path, manifestPath(path)} {
		if err := statefs.Remove(artifact); err != nil {
			return fmt.Errorf("delete backup artifact %s: %w", filepath.Base(artifact), err)
		}
	}
	s.log.Info("backup: deleted a snapshot and its manifest", "name", name)
	return nil
}

// ---- requests and their delivery ----

// Trigger is E1 request_forced: an Interactive request, on the foreground
// lane (legacy: system/backup.go:117-125).
func (s *Service) Trigger(dl wait.Deadline) error {
	_, err := s.cfg.Catalog.Request(Foreground, dl, true, states.Interactive)
	return err
}

// Registration is the route of the delivery kind.
func (s *Service) Registration() work.Registration {
	return work.Registration{Kind: KindBackup, Budget: wait.DeliveryBackup, Handler: s.deliver}
}

// Source is the deriver's read: one delivery for every pending request, in
// the request's class (legacy: queue/scheduler.go:430-454).
func (s *Service) Source() work.Source {
	return work.Source{Name: "backup-requests", Read: func(time.Time) db.Read[states.Plan] { return store.Requests{}.Plan(KindBackup, DeriveBatch) }}
}

// deliver is one delivery of a request (legacy: pipeline_runtime.go:221-235):
// the run and the settle under the governor's backup demand, in the
// request's class. A failed run is retried and settles nothing.
func (s *Service) deliver(dl wait.Deadline, d work.Delivery) work.Outcome {
	rid, err := id.Parse(d.Key)
	if err != nil {
		return work.Cancel(fmt.Errorf("backup delivery key %q: %w", d.Key, err))
	}
	r, err := s.cfg.Catalog.Get(dl, rid)
	if err != nil {
		return work.Retry(err)
	}
	act, err := backup.DecideDelivery(r.State)
	switch {
	case act == backup.DeliverDuplicate:
		return work.Done()
	case err != nil:
		return work.Retry(err)
	case act == backup.DeliverStale:
		return work.Stale()
	}
	var settled error
	err = s.admit(dl, r.Class, func() error {
		res, runErr := s.run(dl, r.Force)
		_, settle, err := backup.DecideRun(r.State, res)
		if err != nil {
			return errors.Join(runErr, err)
		}
		if runErr != nil {
			return runErr
		}
		if settle {
			_, settled = s.cfg.Catalog.Settle(dl, rid)
		}
		return nil
	})
	switch {
	case err != nil:
		return work.Retry(err)
	case errors.Is(settled, backup.ErrStale):
		return work.Stale()
	case errors.Is(settled, backup.ErrDuplicate), settled == nil:
		return work.Done()
	}
	return work.Retry(fmt.Errorf("settle backup receipt: %w", settled))
}

func (s *Service) admit(dl wait.Deadline, class states.Class, fn func() error) error {
	if s.cfg.Admission == nil {
		return fn()
	}
	res, err := s.cfg.Admission.Demands().Demand(states.StepBackupCatalog, states.MediaUnknown)
	if err != nil {
		return err
	}
	exec, err := states.ClassFromQoS(class)
	if err != nil {
		return err
	}
	return s.cfg.Admission.Run(dl, work.Demand{Class: exec, Resources: res}, fn)
}

// run is one run of the job (legacy: catalog/backup/scheduler.go:29-82).
// Periodic skips are silent; a forced run skips no policy and reports an
// unreachable destination.
func (s *Service) run(dl wait.Deadline, force bool) (backup.Run, error) {
	ready, err := s.cfg.Catalog.Ready(dl)
	if err != nil {
		return backup.RunError, fmt.Errorf("check backup readiness: %w", err)
	}
	if !ready {
		s.log.Info("backup: first-run setup is incomplete, skipping this run")
		return backup.RunSkipped, nil
	}
	policy, err := s.cfg.Settings(dl)
	if err != nil {
		return backup.RunError, fmt.Errorf("load backup settings: %w", err)
	}
	dir := s.cfg.BackupsPath
	if !force {
		if !policy.Enabled {
			return backup.RunSkipped, nil
		}
		interval := max(time.Duration(policy.IntervalHours)*time.Hour, time.Hour)
		if latest, ok := statefs.LatestRoutine(dir); ok && s.cfg.Clock.Now().Sub(latest) < interval {
			return backup.RunSkipped, nil
		}
	}
	if err := ensureDestination(dir); err != nil {
		if force {
			return backup.RunError, fmt.Errorf("backup destination %s unreachable: %w", dir, err)
		}
		s.log.Info("backup: destination unreachable, skipping this run", "dir", dir, "err", err)
		return backup.RunSkipped, nil
	}
	meta := Metadata{AppVersion: s.cfg.Version, ConfigSchemaVersion: s.cfg.ConfigSchemaVersion}
	pair, err := statefs.WritePair(s.cfg.Clock, dir, "", func(tmp string) (statefs.Manifest, error) {
		if err := s.cfg.Catalog.Snapshot(dl, tmp); err != nil {
			return statefs.Manifest{}, err
		}
		return manifestOf(dl, tmp, meta)
	})
	if err != nil {
		return backup.RunError, err
	}
	s.log.Info("backup: wrote a snapshot", "path", pair.Path)
	if _, err := statefs.Prune(s.cfg.Clock, dir, policy.KeepLast); err != nil {
		return backup.RunError, err
	}
	return backup.RunSnapshot, nil
}

// ensureDestination accepts an existing directory and makes a missing one
// whose parent exists; a missing parent is an unmounted volume (legacy:
// scheduler.go:84-114).
func ensureDestination(dir string) error {
	info, err := os.Stat(dir)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", dir)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent, perr := os.Stat(filepath.Dir(dir))
	if perr != nil || !parent.IsDir() {
		return err
	}
	return statefs.Mkdir(dir)
}

// RunPeriodic is the loop backup-periodic: E2 request_periodic at start and
// every PeriodicInterval after, Maintenance, on the background lane; a failed
// request is logged and the loop goes on (legacy: scheduler.go:516-531).
func (s *Service) RunPeriodic(stop wait.Deadline) {
	var never wait.Signal
	w := never.Waiter()
	next := s.cfg.Clock.Now()
	for {
		if _, err := s.cfg.Catalog.Request(Background, stop.Within(wait.WriteBackground), false, states.Maintenance); err != nil {
			if stop.Err() != nil {
				return
			}
			s.log.Warn("backup: periodic request failed", "err", err)
		}
		next = next.Add(PeriodicInterval)
		if err := w.Wait(stop.Until(next)); err != nil && !errors.Is(err, wait.ErrTimeout) {
			return
		}
		if stop.Err() != nil {
			return
		}
	}
}

// ---- restore ----

// Restore validates and stages a snapshot, then accepts it (legacy:
// system/backup.go:148-186). The refusals come in the old order: the name
// (backup.ErrInvalidName), the snapshot's stat, another Restore command
// (backup.ErrRestoreInProgress), the restart hook, then the stage's own.
func (s *Service) Restore(dl wait.Deadline, name string) (backup.Operation, error) {
	path, err := s.ResolvePath(name)
	if err != nil {
		return backup.Operation{}, err
	}
	if err := snapshotExists(path, name); err != nil {
		return backup.Operation{}, err
	}
	release, err := s.fence.enter(true)
	if err != nil {
		return backup.Operation{}, err
	}
	defer release()
	if s.cfg.Restart == nil {
		return backup.Operation{}, errors.New("runtime restart hook is unavailable")
	}
	library, err := s.cfg.Catalog.LibraryID(dl)
	if err != nil {
		return backup.Operation{}, fmt.Errorf("read the library identity: %w", err)
	}
	meta := Metadata{AppVersion: s.cfg.Version, ConfigSchemaVersion: s.cfg.ConfigSchemaVersion}
	compat := Compatibility{LibraryID: library, ConfigSchemaVersion: s.cfg.ConfigSchemaVersion}
	if _, err := s.journal.Stage(dl, path, name, s.cfg.IDs.New().String(), meta, compat); err != nil {
		return backup.Operation{}, err
	}
	o, err := s.journal.Accept()
	if err != nil {
		return backup.Operation{}, errors.Join(err, s.journal.Cancel(backup.OperationOnE3AcceptanceFailed))
	}
	s.log.Info("restore: staged", "name", name, "operation", o.ID)
	return o, nil
}

// snapshotExists is nil when the snapshot at path is there, ErrNoBackup when
// it is not, and the stat's error otherwise.
func snapshotExists(path, name string) error {
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%w: %s", ErrNoBackup, name)
	}
	return fmt.Errorf("backup %s: %w", name, err)
}

// Restart asks for the restart of an accepted operation, after its answer
// was flushed (legacy: system/backup.go:188-209): an operation that is no
// longer the staged one is failed if it is still current (E4).
func (s *Service) Restart(op string) error {
	release, err := s.fence.enter(false)
	if err != nil {
		return err
	}
	defer release()
	if err := s.journal.ValidatePending(op); err != nil {
		return errors.Join(err, s.journal.FailIfCurrent(op))
	}
	if s.cfg.Restart == nil {
		return errors.Join(errors.New("runtime restart hook is unavailable"),
			s.journal.Cancel(backup.OperationOnE4RestartRejected))
	}
	s.log.Info("restore: requesting runtime restart", "operation", op)
	s.cfg.Restart()
	return nil
}

// Operation is the record of operation op; ErrNoOperation when the latest
// record is absent or of another operation (legacy:
// restore_operation.go:93-105), ErrInvalidOperationID when op is not an
// identifier.
func (s *Service) Operation(op string) (backup.Operation, error) {
	op = strings.TrimSpace(op)
	if _, err := id.Parse(op); err != nil {
		return backup.Operation{}, fmt.Errorf("%w: %w", ErrInvalidOperationID, err)
	}
	o, err := s.journal.Latest()
	if err != nil {
		return backup.Operation{}, err
	}
	if o.ID != op {
		return backup.Operation{}, ErrNoOperation
	}
	return o, nil
}

// Latest is the latest record; ErrNoOperation when there is none.
func (s *Service) Latest() (backup.Operation, error) { return s.journal.Latest() }

// Quiesce refuses every later Restore command and waits until none runs
// (DESIGN 8.3).
func (s *Service) Quiesce(dl wait.Deadline) error { return s.fence.quiesce(dl) }

// fence is the command fence of DESIGN 6.1/8.3 over the Restore commands:
// busy is the old restore mutex (system/backup.go:156-158).
type fence struct {
	state *cell.Cell[fenceState]
	idle  wait.Signal
}

type fenceState struct {
	stopped bool
	busy    bool
	running int
}

func newFence() *fence { return &fence{state: cell.New(fenceState{})} }

// enter starts a command; exclusive is a Restore, which refuses while
// another runs.
func (f *fence) enter(exclusive bool) (func(), error) {
	err := cell.Do(f.state, func(st *fenceState) error {
		if st.stopped {
			// TODO(port): the old server had no stop of its commands; a
			// Restore refused there answers as another restore in progress
			// (409).
			return fmt.Errorf("%w: %w", backup.ErrRestoreInProgress, ErrStopped)
		}
		if exclusive {
			if st.busy {
				return backup.ErrRestoreInProgress
			}
			st.busy = true
		}
		st.running++
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func() {
		cell.Do(f.state, func(st *fenceState) struct{} {
			st.running--
			if exclusive {
				st.busy = false
			}
			return struct{}{}
		})
		f.idle.Notify()
	}, nil
}

func (f *fence) quiesce(dl wait.Deadline) error {
	w := f.idle.Waiter()
	cell.Do(f.state, func(st *fenceState) struct{} { st.stopped = true; return struct{}{} })
	for {
		n := cell.Do(f.state, func(st *fenceState) int { return st.running })
		if n == 0 {
			return nil
		}
		if err := w.Wait(dl); err != nil {
			return fmt.Errorf("backup: %d restore command(s) still running: %w", n, err)
		}
	}
}

// ---- the restore side of app.Run ----

// Restorer is app.Restorer (DESIGN 8.1): it works on the files beside a
// catalog no generation has open, and reads the new generation's catalog for
// its health.
type Restorer struct {
	clk clock.Clock
	log *slog.Logger
}

// NewRestorer is the restorer registered by internal/app.
func NewRestorer(clk clock.Clock, log *slog.Logger) *Restorer {
	if log == nil {
		log = slog.Default()
	}
	return &Restorer{clk: clk, log: log}
}

func (r *Restorer) journal(databasePath string) (*Journal, error) {
	return NewJournal(databasePath, r.clk, r.log)
}

// Apply is E13 then E2.
func (r *Restorer) Apply(dl wait.Deadline, databasePath string) (bool, error) {
	j, err := r.journal(databasePath)
	if err != nil {
		return false, err
	}
	return j.Apply(dl)
}

// Complete checks the health of the restored catalog through the serving
// generation's reader and completes the restore (E3; legacy:
// app.go:991-1015). No applied marker is nothing to do.
func (r *Restorer) Complete(dl wait.Deadline, databasePath string, rd *catalog.Reader) error {
	j, err := r.journal(databasePath)
	if err != nil {
		return err
	}
	_, st, err := j.readMarker()
	if err != nil {
		return err
	}
	if !backup.Applied(st) {
		return nil
	}
	if err := healthy(dl, rd); err != nil {
		return err
	}
	library, err := catalog.View(rd, dl, store.Library())
	if err != nil {
		return fmt.Errorf("read the restored library identity: %w", err)
	}
	if err := j.Complete(dl, library); err != nil {
		return fmt.Errorf("complete SQLite restore: %w", err)
	}
	r.log.Info("restored SQLite runtime generation is healthy", "operation", "database.restore")
	return nil
}

// Rollback is E4, only while the restore is applied: a marker that is not
// active_installed or verified (a completion whose cleanup failed after it
// wrote completed) is nothing to roll back (legacy: app.go:193 re-checks
// HasAppliedRestore).
func (r *Restorer) Rollback(dl wait.Deadline, databasePath string, cause error) error {
	j, err := r.journal(databasePath)
	if err != nil {
		return err
	}
	_, st, err := j.readMarker()
	if err != nil {
		return err
	}
	if !backup.Applied(st) {
		// TODO(port): the old loop returned the generation's error here
		// (app.go:193-221) and exited; app.Run takes a nil rollback as done
		// and starts the next generation, whose apply finishes the kept
		// marker (restore-journal completed x E2).
		r.log.Warn("restore: the generation failed with no applied restore to roll back", "marker", string(st), "err", cause)
		return nil
	}
	r.log.Error("restore: the restored catalog failed its runtime verification; rolling back", "err", cause)
	return j.Rollback(dl)
}

// InstallFailed is E10: logged, as the old best-effort write was.
func (r *Restorer) InstallFailed(databasePath string) {
	r.failed(databasePath, backup.OperationOnE10InstallError)
}

// RollbackFailed is E11.
func (r *Restorer) RollbackFailed(databasePath string, cause error) {
	r.log.Error("restore: automatic rollback could not be completed", "err", cause)
	r.failed(databasePath, backup.OperationOnE11RollbackError)
}

func (r *Restorer) failed(databasePath string, ev backup.OperationEvent) {
	j, err := r.journal(databasePath)
	if err == nil {
		err = j.Failed(ev)
	}
	if err != nil {
		r.log.Warn("restore: could not record the failed restore operation", "event", string(ev), "err", err)
	}
}

// healthy is the runtime verification of a restored catalog (legacy:
// app.go:991-1006): its settings read and it has a user.
func healthy(dl wait.Deadline, rd *catalog.Reader) error {
	if _, err := catalog.View(rd, dl, settingsstore.Settings{}.Get()); err != nil {
		return fmt.Errorf("settings unreadable after SQLite restore: %w", err)
	}
	n, err := catalog.View(rd, dl, authstore.Users{}.Count())
	if err != nil {
		return fmt.Errorf("users table unreadable after SQLite restore: %w", err)
	}
	if n == 0 {
		return errors.New("no users present after SQLite restore")
	}
	return nil
}
