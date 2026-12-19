// Package ops is the operations of the storage service unit: the storage
// commands (rename, detach), the reads of the Storage page, the reconcile of
// reachability, the start-up recovery and the one admission of an upload. Every
// transaction body is a function of storage/store or storage/compose; every
// file is changed through repofs.LifecycleFS under a lifecycle lease and, for a
// path or an identity, an access barrier (DESIGN 6.6, 6.7). This package decides
// the order, the lane, the budget and the refusal each failure is.
package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	Clock   clock.Clock
	IDs     id.Source
	// Coordinator is the generation's access coordinator: lifecycle leases,
	// barriers, runtime ownership and the activity registry.
	Coordinator *access.Coordinator
	// Lifecycle is the generation's LifecycleFS. A command binds it to its
	// barrier (Barrier.Lifecycle) before it changes a path or an identity.
	Lifecycle repofs.LifecycleFS
	// Scan reads a Repository tree without changing it (the reconcile and the
	// reachability proofs).
	Scan repofs.ScanFS
	// Reads streams the bytes of a recovery item for its export.
	Reads repofs.Reads
	// DefaultPath is `storage.path`, the configured Default Storage Location.
	DefaultPath string
	// TokenKey is the 32-byte key of the consent tokens, made once per run
	// generation from crypto/rand by the wiring (DESIGN 11); tests hand a fixed
	// one. A Service without a key assesses nothing (ErrNoTokenKey).
	TokenKey []byte
	// Host is the host instance id a command records (the old os.Hostname).
	Host string
	Log  *slog.Logger
}

// Service is the storage unit's operations.
type Service struct {
	cfg Config
	log *slog.Logger

	recoverer *cell.Cell[map[string]Recoverer]

	// albumCount is the read of the Albums that hold an Asset of a Repository,
	// installed at wiring by the first unit built after both this one and album
	// (SetAlbumCount). Nil counts none.
	albumCount func(r *catalog.Reader, dl wait.Deadline, rid id.ID) (int64, error)
}

// SetAlbumCount installs the read that gives a detach preview its album_count:
// the Albums that hold an Asset of the Repository (legacy:
// PreviewRepositoryRemoval). The album tables belong to a unit built after this
// one, which cannot read them (DESIGN 6.3 rule B), so the wiring of a later unit
// hands the read in. It is called once at wiring, before the router serves.
func (s *Service) SetAlbumCount(f func(r *catalog.Reader, dl wait.Deadline, rid id.ID) (int64, error)) {
	s.albumCount = f
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Host == "" {
		if h, err := os.Hostname(); err == nil {
			cfg.Host = strings.TrimSpace(h)
		}
	}
	return &Service{cfg: cfg, log: log, recoverer: cell.New(map[string]Recoverer{})}
}

// Recoverer settles a journal row of one kind from what disk and catalog show
// now. It runs under the lease of the row's target (DESIGN 6.8), at start-up
// and by the reconcile pass, and every kind but detach claims its target path's
// runtime lock under that lease before it acts; a kind that no unit registered
// is refused as ErrLifecycleRecoveryRequired and the row stays as it is.
type Recoverer func(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error

// RegisterRecoverer adds the recovery of a kind another unit's commands write
// (setup's adopt, host actions' reconnect). A kind has one recoverer; the two
// commands of this unit register theirs in New's first use.
func (s *Service) RegisterRecoverer(kind string, r Recoverer) {
	cell.Do(s.recoverer, func(m *map[string]Recoverer) struct{} { (*m)[kind] = r; return struct{}{} })
}

func (s *Service) recovererOf(kind string) (Recoverer, bool) {
	switch kind {
	case storage.KindRenameRepository:
		return s.recoverRename, true
	case storage.KindDetachRepository:
		return s.recoverDetach, true
	case storage.KindCreateRepository:
		return s.recoverCreate, true
	case storage.KindOpenRepository:
		return s.recoverRegister(false), true
	case storage.KindRegisterRepositoryCopy:
		return s.recoverRegister(true), true
	case storage.KindReconnectRepository:
		return s.recoverReconnect, true
	case storage.KindCreateStorageLocation, storage.KindSwitchDefaultStorage:
		return s.recoverStartup, true
	}
	type found struct {
		r  Recoverer
		ok bool
	}
	f := cell.Do(s.recoverer, func(m *map[string]Recoverer) found { r, ok := (*m)[kind]; return found{r, ok} })
	return f.r, f.ok
}

// Request is the journal identity of an administrator's storage command.
type Request struct {
	// RequestID is the client's Idempotency-Key; empty makes a fresh one.
	RequestID      string
	Actor          string
	ActorUserID    *int64
	HostInstanceID string
	// NoHost keeps the server's own host id off the command: the startup
	// commands run before any host exists (legacy storage_locations.go:129).
	NoHost bool
}

// Receipt is the durable operation a journaled command became.
type Receipt struct {
	OperationID string
	RequestID   string
	Kind        string
	Status      string
	Replayed    bool
}

func receiptOf(row storage.OperationRow, replayed bool) Receipt {
	return Receipt{OperationID: row.OperationID, RequestID: row.RequestID, Kind: row.Kind, Status: row.Status, Replayed: replayed}
}

func (s *Service) host(req Request) string {
	if strings.TrimSpace(req.HostInstanceID) != "" {
		return req.HostInstanceID
	}
	if req.NoHost {
		return ""
	}
	return s.cfg.Host
}

// begin inserts the journal row of a command, or finds the row of its request
// id (amendment 047): a row of another kind or payload is a conflict. The
// precondition of the command is read after this, by the caller, so a retry of
// a completed command answers its replay.
func (s *Service) begin(dl wait.Deadline, req Request, kind string, payload, state any, targetType, targetID string) (store.Began, error) {
	p, err := json.Marshal(payload)
	if err != nil {
		return store.Began{}, err
	}
	var st json.RawMessage
	if state != nil {
		if st, err = json.Marshal(state); err != nil {
			return store.Began{}, err
		}
	}
	return s.cfg.Catalog.BeginOperation(Foreground, dl, store.BeginRequest{
		RequestID: strings.TrimSpace(req.RequestID), Kind: kind, Payload: p,
		Actor: req.Actor, ActorUserID: req.ActorUserID, HostInstanceID: s.host(req),
		TargetType: targetType, TargetID: targetID, State: st,
	})
}

// answer is what a retry of a request id gets (amendment 046, remedy a): the
// command runs under the lease of its target, so no command of a running row
// is at work, and the row is recovered at once by its kind's decision table.
// A completed row is the replay; a failed one is ErrLifecycleOperationFailed;
// a row recovery cannot settle is ErrLifecycleOperationRunning.
func (s *Service) answer(dl wait.Deadline, lane Lane, lease *access.Lease, row storage.OperationRow) (Receipt, error) {
	if row.Status == storage.StatusRunning || (row.Status == storage.StatusFailed && row.Phase == storage.PhaseRollbackRequired) {
		if rec, ok := s.recovererOf(row.Kind); ok {
			if err := rec(dl, lane, row, lease); err != nil {
				s.log.Warn("storage command recovery", "operation", row.OperationID, "kind", row.Kind, "error", err)
			}
		}
		again, err := s.cfg.Catalog.OperationByID(nil, dl, row.OperationID)
		if err != nil {
			return Receipt{}, err
		}
		if !again.Found {
			return Receipt{}, storage.ErrLifecycleOperationNotFound
		}
		row = again.Row
	}
	switch row.Status {
	case storage.StatusCompleted:
		return receiptOf(row, true), nil
	case storage.StatusRunning:
		return Receipt{}, ErrLifecycleOperationRunning
	default:
		if row.Error != "" {
			return Receipt{}, fmt.Errorf("%w: %s", ErrLifecycleOperationFailed, row.Error)
		}
		return Receipt{}, ErrLifecycleOperationFailed
	}
}

// claimTarget is the first thing a recovery does, for every kind but detach: it
// claims the runtime lock of the target path under the lease (lifecycle-operation,
// "Startup recovery by kind"; legacy: claimLifecycleRecoveryTargets). A claim
// another process holds refuses the recovery and the row stays as it is. took
// says this claim made a new key held, which the undo of a rolled-back row gives
// back (amendment 144); a claim this process already held stays held. A target
// whose directory is not there has no tree to protect: nothing is claimed.
func (s *Service) claimTarget(lease *access.Lease, kind access.Kind, path string) (took bool, err error) {
	if strings.TrimSpace(path) == "" {
		return false, fmt.Errorf("%w: the recovery target path is missing", ErrLifecycleRecoveryRequired)
	}
	if lease == nil {
		return false, fmt.Errorf("%w: recovery holds no lease on %s", ErrLifecycleRecoveryRequired, path)
	}
	c, err := s.cfg.Coordinator.Claim(lease, kind, path)
	switch {
	case err == nil:
		return c.Took(), nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, fmt.Errorf("%w: claim the runtime lock of %s: %w", ErrLifecycleRecoveryRequired, path, err)
}

// priorRequest looks the request id up first, under the command's lease: a row
// it finds is the command's answer, before the target's other journals or the
// command's precondition are read (DESIGN 6.8, "The request id first"; amendments
// 046, 047). A row of another kind, or whose payload same refuses, is a conflict.
func (s *Service) priorRequest(dl wait.Deadline, req Request, kind string, same func(payload json.RawMessage) bool) (storage.OperationRow, bool, error) {
	key := strings.TrimSpace(req.RequestID)
	if key == "" {
		return storage.OperationRow{}, false, nil
	}
	prev, err := s.cfg.Catalog.OperationByRequest(nil, dl, key)
	if err != nil || !prev.Found {
		return storage.OperationRow{}, false, err
	}
	if prev.Row.Kind != kind || !same(prev.Row.Payload) {
		return storage.OperationRow{}, false, storage.ErrLifecycleRequestConflict
	}
	return prev.Row, true, nil
}

// acquire takes the lifecycle lease of a command. A lease that cannot be taken
// in time is the Repository being busy (legacy: acquireRepositoryMutationContext).
func (s *Service) acquire(dl wait.Deadline, sp access.Spec) (*access.Lease, error) {
	l, err := s.cfg.Coordinator.AcquireLifecycle(dl, sp)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
	}
	return l, nil
}

// Now is the generation's clock, for the generation time of a read.
func (s *Service) Now() time.Time { return s.cfg.Clock.Now() }
