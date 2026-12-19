// Package ops is the operations of the scan service unit: the verification
// routes of the Repository (request, read, list, cancel), the walk and the
// hash pass that advance a Repository's scan as `scan_repository_batch`
// deliveries, the periodic full scan, the filesystem watcher and the hand-off of
// the initial scan of a registered Repository (legacy:
// server/internal/storage/scan, api/storage/verifications.go,
// app/repository_verifier.go). Every transaction body is a function of
// scan/store or scan/compose; no file is changed here: the walk reads the
// tree through repofs.ScanFS (INV-37). This package decides the order, the
// lane, the budget and the refusal each failure is.
package ops

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// The numbers of a walk turn and of a delivery (legacy: scan/scanner.go New,
// app/pipeline_runtime.go).
const (
	// DefaultTurnFiles and DefaultTurnDuration bound one walk turn; a turn
	// always finishes the directory it started.
	DefaultTurnFiles    = 4096
	DefaultTurnDuration = 250 * time.Millisecond
	// DeliveryBudget bounds the work one delivery performs before it asks for
	// another, so a Repository cannot hold a worker indefinitely.
	DeliveryBudget = 2 * time.Second
	// HashBatch is the pending rows one hash turn commits.
	HashBatch = 32
	// WatchDelay is how long a batch of events collects before it requests a
	// scan (legacy: watcher.go withDefaults).
	WatchDelay = 10 * time.Second
	// RetryInterval is the initial-scan-retry loop's longest wait.
	RetryInterval = time.Minute
	// ListLimit is the longest page of the history; a limit outside 1 to
	// ListLimit is DefaultList (legacy: ListScans).
	ListLimit   = 100
	DefaultList = 20
)

// Refusals the http package maps.
var (
	// ErrInvalidID is a Repository or scan id that is not a UUID.
	ErrInvalidID = errors.New("invalid UUID")
	// ErrRepositoryNotFound is a Repository no row names.
	ErrRepositoryNotFound = storage.ErrRepositoryNotFound
	// ErrScanNotFound is a scan the Repository does not own, or none.
	ErrScanNotFound = scan.ErrNotFound
)

// Request is what the steps of a request ask for their deadlines (*httpapi.Call
// is one).
type Request interface {
	Deadline(b wait.Budget) wait.Deadline
}

// Within is the Request of work that has a deadline already, a loop's stop or a
// test's.
type Within wait.Deadline

// Deadline is the budget b, never later than the deadline w is.
func (w Within) Deadline(b wait.Budget) wait.Deadline { return wait.Deadline(w).Within(b) }

// SidecarReader is what the hash pass uses of repofs.SidecarFS.
type SidecarReader interface {
	ReadSidecar(repo repofs.Repo, entry repofs.Path, content repofs.SidecarContent) (repofs.SidecarRecord, error)
}

var _ SidecarReader = repofs.SidecarFS{}

// Admission is the governor as a walk step uses it.
type Admission interface {
	Demands() states.DemandCatalog
	Run(dl wait.Deadline, d work.Demand, fn func() error) error
}

var _ Admission = (*work.Governor)(nil)

// Config is what New needs.
type Config struct {
	// Reader is the generation's catalog reader; Catalog is everything the
	// operations ask of the catalog.
	Reader  *catalog.Reader
	Catalog Catalog
	Scan    repofs.ScanFS
	// Sidecars reads the sidecar of a hashed file; nil reads none.
	Sidecars SidecarReader
	// Stamper stamps the read of a Repository's row with the cutover sequence a
	// handle made from it carries (access.View, DESIGN 11, amendment 530).
	Stamper access.Stamper
	Clock   clock.Clock
	// Settle defers files modified more recently than this and schedules a
	// follow-up scan for them (repository_scan.settle_seconds).
	Settle time.Duration
	// Interval is the period of the periodic full scan
	// (repository_scan.interval_seconds).
	Interval time.Duration
	// TurnFiles and TurnDuration bound one walk turn; zero is the default.
	TurnFiles    int
	TurnDuration time.Duration
	// Changed is the catalog's changed signal; it wakes the initial-scan-retry
	// loop, whose interval is its longest wait. Nil waits the interval.
	Changed *wait.Signal
	// Studio is the Studio half of the private recovery of a Repository whose
	// scan delivery ended with nothing left to walk or to hash (legacy:
	// pipeline_runtime.go:459-470, recovery/service.go:243-256; DESIGN 8.2,
	// amendment 476): storage/ops.ReassociateStudio, handed in because the
	// storage unit is built before this one. A failure is logged, never the
	// delivery's. Nil runs none (a test). The adoption half is registered by
	// trash-svc (RegisterAdoption).
	Studio func(dl wait.Deadline, rid id.ID) error
	// Watch starts the filesystem watch of a Repository's root (wire_scan.go:
	// StartWatch, whose walk skips the reserved names, amendment 568); a
	// failed start returns (nil, err), never a nil watch inside a Stream. Go
	// starts a goroutine of the generation's group. With either nil the
	// `scan-watcher` loop returns at once (a test).
	Watch func(root string) (Stream, error)
	Go    func(name string, f func(stop wait.Deadline))
	// Admission is the governor of the generation. Nil runs a step with no
	// admission (a test).
	Admission Admission
	Log       *slog.Logger
}

// Service is the scan unit's operations.
type Service struct {
	cfg      Config
	log      *slog.Logger
	adoption *cell.Cell[func(dl wait.Deadline, rid id.ID) error]
}

// ErrAdoption is a registration of the trash adoption the service refuses: none,
// or a second one.
var ErrAdoption = errors.New("scan: the trash adoption registration is refused")

// RegisterAdoption registers the adoption of an inherited Trash that runs
// before the Studio half after a complete scan (amendment 476): trash-svc's
// per-Repository trash rebuild. Its one caller outside tests is trash-svc's
// wire_trash.go, once, before the generation serves. nil and a second
// registration are refused with ErrAdoption and the first registration is kept;
// there is no other way to bind or replace it.
func (s *Service) RegisterAdoption(fn func(dl wait.Deadline, rid id.ID) error) error {
	if fn == nil {
		return fmt.Errorf("%w: nil", ErrAdoption)
	}
	return cell.Do(s.adoption, func(v *func(wait.Deadline, id.ID) error) error {
		if *v != nil {
			return fmt.Errorf("%w: already registered", ErrAdoption)
		}
		*v = fn
		return nil
	})
}

func (s *Service) adopt() func(wait.Deadline, id.ID) error {
	return cell.Do(s.adoption, func(v *func(wait.Deadline, id.ID) error) func(wait.Deadline, id.ID) error { return *v })
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.TurnFiles <= 0 {
		cfg.TurnFiles = DefaultTurnFiles
	}
	if cfg.TurnDuration <= 0 {
		cfg.TurnDuration = DefaultTurnDuration
	}
	return &Service{cfg: cfg, log: log, adoption: cell.New[func(wait.Deadline, id.ID) error](nil)}
}

func (s *Service) now() time.Time { return s.cfg.Clock.Now().UTC() }

// handle is the repofs handle of a Repository row, with the cutover of the
// access.View that read the row.
func handle(r storagestore.Repo, cutover repofs.Cutover) repofs.Repo {
	return repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules:        repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
		Cutover:      cutover,
		Reachability: string(r.Reachability)}
}

// snoozeFor is the length of a budget on a clock that does not move.
func (s *Service) snoozeFor(b wait.Budget) time.Duration {
	at := s.cfg.Clock.Now()
	return b.Start(frozenClock{s.cfg.Clock, at}).At().Sub(at)
}

type frozenClock struct {
	clock.Clock
	at time.Time
}

func (f frozenClock) Now() time.Time { return f.at }

// ---- the verification routes ----

// Queued is the receipt of a request: the queued scan, new or joined.
type Queued struct {
	Scan      scan.Scan
	Coalesced bool
}

// Queue is `POST .../verifications` (legacy: Scanner.RequestScan): a full scan
// of the Repository, requested manually by the caller. A request joins a scan
// that is already queued. A Repository id that is not a UUID, or of no
// Repository, is refused.
func (s *Service) Queue(rq Request, repository string, user owner.UserID) (Queued, error) {
	rid, err := parseID(repository)
	if err != nil {
		return Queued{}, err
	}
	dl := rq.Deadline(wait.ReadSnapshot)
	stamped, err := s.cfg.Catalog.Repository(nil, s.cfg.Stamper, dl, rid)
	if err != nil {
		return Queued{}, err
	}
	found := stamped.Value
	if !found.Found {
		return Queued{}, ErrRepositoryNotFound
	}
	by, err := s.requestedBy(dl, user)
	if err != nil {
		return Queued{}, err
	}
	got, err := s.cfg.Catalog.Request(Foreground, rq.Deadline(wait.WriteForeground), rid,
		scan.Request{Trigger: scan.TriggerManual, RequestedBy: by})
	if err != nil {
		return Queued{}, err
	}
	return Queued{Scan: got.Scan, Coalesced: got.Coalesced}, nil
}

// requestedBy is the caller's username, else their id (legacy: the
// verifications handler).
func (s *Service) requestedBy(dl wait.Deadline, user owner.UserID) (string, error) {
	if user <= 0 {
		return "", nil
	}
	found, err := s.cfg.Catalog.User(nil, dl, user)
	if err != nil {
		return "", err
	}
	if name := strings.TrimSpace(found.User.Username); found.Found && name != "" {
		return name, nil
	}
	return strconv.FormatInt(int64(user), 10), nil
}

// Cancel asks a scan to stop at its next turn; a queued scan ends at once. A
// finished scan only has the flag set (legacy: CancelScan; BUG(port): the old
// answer, recorded in storage-verification-api).
func (s *Service) Cancel(rq Request, repository, operation string) (scan.Scan, error) {
	rid, sid, err := parseIDs(repository, operation)
	if err != nil {
		return scan.Scan{}, err
	}
	return s.cfg.Catalog.Cancel(rq.Deadline(wait.WriteForeground), rid, sid)
}

func parseID(text string) (id.ID, error) {
	v, err := id.Parse(strings.TrimSpace(text))
	if err != nil {
		return id.ID{}, fmt.Errorf("%w: %w", ErrInvalidID, err)
	}
	return v, nil
}

func parseIDs(repository, operation string) (id.ID, id.ID, error) {
	rid, err := parseID(repository)
	if err != nil {
		return id.ID{}, id.ID{}, err
	}
	sid, err := parseID(operation)
	return rid, sid, err
}

// AlbumCount is the Albums that hold an Asset of a Repository, the album_count of
// the storage service's detach preview (DESIGN 6.3 rule B: the storage unit is
// built before album and cannot read the tables, so this unit's wiring hands it
// this read).
func (s *Service) AlbumCount(r *catalog.Reader, dl wait.Deadline, rid id.ID) (int64, error) {
	return s.cfg.Catalog.AlbumsHolding(r, dl, rid)
}

// ---- requests of the server's own ----

// RequestScan queues a scan of a Repository's scope for a loop or a hint, on the
// background lane (legacy: Scanner.Request).
func (s *Service) RequestScan(dl wait.Deadline, rid id.ID, trigger scan.Trigger, scope, requestedBy string) (scanstore.Requested, error) {
	return s.cfg.Catalog.Request(Background, dl, rid, scan.Request{Trigger: trigger, Scope: scope, RequestedBy: requestedBy})
}

// RequestAllPeriodic queues a periodic full scan of every Repository.
func (s *Service) RequestAllPeriodic(dl wait.Deadline) error {
	repos, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range repos {
		if _, err := s.RequestScan(dl, r.ID, scan.TriggerPeriodic, "", ""); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.ID, err))
		}
	}
	return errors.Join(errs...)
}

// InitialScanBy is the requester of the scan a registered Repository gets.
const InitialScanBy = "storage_lifecycle"

// RetryInitialScans closes the crash window between a Repository's durable
// registration and its scan (legacy: RetryPendingInitialRepositoryScans): each
// completed open or copy whose result says the initial scan was not queued gets
// a manual scan, and the result then says it was. It stops at the first
// failure.
func (s *Service) RetryInitialScans(dl wait.Deadline) error {
	pending, err := s.cfg.Catalog.PendingInitialScans(dl)
	if err != nil {
		return fmt.Errorf("list pending initial scans: %w", err)
	}
	for _, op := range pending {
		rid, err := id.Parse(op.TargetID)
		if err != nil {
			return fmt.Errorf("pending initial scan %s: %w", op.OperationID, err)
		}
		if _, err := s.RequestScan(dl, rid, scan.TriggerManual, "", InitialScanBy); err != nil {
			return fmt.Errorf("queue pending initial scan for %s: %w", rid, err)
		}
		if err := s.cfg.Catalog.InitialScanQueued(dl, op.OperationID); err != nil {
			return err
		}
	}
	return nil
}

// isBusy says whether err is a Repository that cannot be opened now: a barrier
// covers it, or its row is in maintenance, which the handle's open answers
// after the admission (DESIGN 11, amendment 529), or the generation's fence is
// closed (repofs.ErrStopped, nothing touched the disk), which a shutdown or a
// generation switch answers as repository/busy (DESIGN 11). The delivery
// snoozes, so a shutdown is not a failed attempt, and the scan stays as it is
// (legacy: SnoozeWhenRepositoryBusy; questions.md E227).
func isBusy(err error) bool {
	return errors.Is(err, repofs.ErrBusy) || errors.Is(err, storage.ErrRepositoryBusy) ||
		errors.Is(err, repofs.ErrStopped)
}

// isOffline is the end of a turn `offline`: the Repository's root or marker
// cannot be read, or the marker names another Repository (legacy:
// walk.go isOffline; DESIGN 11, amendment 472).
func isOffline(err error) bool {
	return errors.Is(err, repofs.ErrOffline) || errors.Is(err, repofs.ErrMarkerIdentity)
}
