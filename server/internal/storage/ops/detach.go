package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

type detachPayload struct {
	RepositoryID string `json:"repository_id"`
	Path         string `json:"path"`
	Name         string `json:"name"`
}

// detachState is the rollback data of a detach: the reachability and activity
// the Repository had before its maintenance began.
type detachState struct {
	RepositoryID string             `json:"repository_id"`
	Reachability storage.ReachState `json:"previous_reachability,omitempty"`
	Entered      bool               `json:"entered,omitempty"`
}

// Result is the `result` of the completed row (legacy:
// detachRepositoryOperationResult).
func (s *detachState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"repository_id": s.RepositoryID, "files_preserved": true})
	return b
}

// DetachRepository removes a non-primary Repository's registration; every file
// stays (legacy: storage/repo_manager.go:929-1158; INV-34). The command holds
// no `repofs` capability that changes a user file: its disk effect is the
// release of the runtime ownership claim of the path, and the tree is not
// touched. It runs under the lease of the Repository (its Location shared) and
// an access barrier that refuses every new handle and waits for the open ones to
// close, in two steps: the maintenance of the row (undone by ending it) and the
// removal (storage/compose.RemoveRepository, the roll-forward point).
func (s *Service) DetachRepository(dl wait.Deadline, req Request, rid id.ID, confirmationName string) (Receipt, error) {
	cat := s.cfg.Catalog
	found, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Receipt{}, err
	}
	if !found.Found {
		// A retry after a completed detach finds no row; the journal answers it.
		// Any other answer is a missing Repository, as the old server's replay
		// did (legacy: api/storage/repositories.go).
		rc, err := s.replayDetached(dl, req, rid)
		if err != nil && !errors.Is(err, storage.ErrRepositoryNotFound) {
			err = fmt.Errorf("%w: %w", storage.ErrRepositoryNotFound, err)
		}
		return rc, err
	}
	if confirmationName != found.Repo.Name {
		return Receipt{}, ErrConfirmationMismatch
	}
	lease, err := s.acquire(dl, access.Spec{Location: found.Repo.Location, Repositories: []id.ID{rid}})
	if err != nil {
		return Receipt{}, err
	}
	defer lease.Release()

	// The request id first, under the lease (DESIGN 6.8): a row of this key is
	// recovered and answered before the Repository's journals or its policy are
	// read, as the old detach answered its replay before anything (legacy:
	// repo_manager.go:938-942).
	prior, has, err := s.priorRequest(dl, req, storage.KindDetachRepository, func(raw json.RawMessage) bool {
		var p detachPayload
		return json.Unmarshal(raw, &p) == nil && p.RepositoryID == rid.String()
	})
	if err != nil {
		return Receipt{}, err
	}
	if has {
		return s.answer(dl, Foreground, lease, prior)
	}
	if found, err = cat.Repository(nil, dl, rid); err != nil {
		return Receipt{}, err
	} else if !found.Found {
		return Receipt{}, storage.ErrRepositoryNotFound
	}
	if err := s.admit(dl, found.Repo, "", policy.ActionDetach, s.inaccessible(found.Repo)); err != nil {
		return Receipt{}, err
	}

	payload := detachPayload{RepositoryID: rid.String(), Path: found.Repo.Path, Name: found.Repo.Name}
	began, err := s.begin(dl, req, storage.KindDetachRepository, payload, &detachState{RepositoryID: rid.String()}, "repository", rid.String())
	if err != nil {
		return Receipt{}, err
	}
	if began.Replay {
		return s.answer(dl, Foreground, lease, began.Row)
	}
	row := began.Row
	ost := newOpStore[detachState](cat, Foreground, s.cfg.Clock, row.OperationID)
	steps := detachSteps(s.cfg.Catalog, s.detachObservations(), Foreground, row, payload, store.EndByCommand)
	// The barrier refuses new handles from here and the removal waits for the
	// open ones to close: no handle writes into the tree after it commits.
	barrier := s.cfg.Coordinator.Enter(rid)
	defer barrier.Leave()
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		cause := fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
		_ = ost.Fail(ost.Cleanup(), &detachState{RepositoryID: rid.String()}, journal.ByRun, cause)
		return Receipt{}, cause
	}
	if err := journal.Run(dl, ost, steps); err != nil {
		return Receipt{}, err
	}
	if err := barrier.Commit(); err != nil {
		s.log.Warn("detach barrier commit", "repository", rid.String(), "error", err)
	}
	if _, err := s.cfg.Coordinator.Release(lease, access.KindRepository, found.Repo.Path); err != nil {
		s.log.Warn("detach ownership release", "repository", rid.String(), "error", err)
	}
	done, err := cat.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Receipt{}, err
	}
	s.log.Info("repository detached", "repository_id", rid.String(), "repository_name", found.Repo.Name)
	return receiptOf(done.Row, false), nil
}

// ErrConfirmationMismatch is a detach whose confirmation name is not the
// Repository's exact name.
var ErrConfirmationMismatch = errors.New("repository name confirmation does not match")

// replayDetached answers a retry of a detach whose Repository row is gone:
// the journal row of the request id, when it is a completed detach of this
// Repository. Any other payload under the request id is a conflict.
func (s *Service) replayDetached(dl wait.Deadline, req Request, rid id.ID) (Receipt, error) {
	if req.RequestID == "" {
		return Receipt{}, storage.ErrRepositoryNotFound
	}
	prev, err := s.cfg.Catalog.OperationByRequest(nil, dl, req.RequestID)
	if err != nil {
		return Receipt{}, err
	}
	if !prev.Found {
		return Receipt{}, storage.ErrRepositoryNotFound
	}
	var p detachPayload
	if prev.Row.Kind != storage.KindDetachRepository || json.Unmarshal(prev.Row.Payload, &p) != nil || p.RepositoryID != rid.String() {
		return Receipt{}, storage.ErrLifecycleRequestConflict
	}
	if prev.Row.Status != storage.StatusCompleted {
		// A detach that committed its catalog effect and lost its completion:
		// recovered under the lease of the id alone, then answered.
		lease, err := s.acquire(dl, access.Spec{Repositories: []id.ID{rid}})
		if err != nil {
			return Receipt{}, err
		}
		defer lease.Release()
		return s.answer(dl, Foreground, lease, prev.Row)
	}
	return receiptOf(prev.Row, true), nil
}

// detachObservations is what the detach step list is given of the disk: the
// policy decision on a row and whether its original is unreadable. The list is
// built by a function that takes no LifecycleFS (INV-34, amendment 174): a
// detach changes no file, so it is handed no capability to.
func (s *Service) detachObservations() detachObservations {
	return detachObservations{
		admit: func(dl wait.Deadline, r store.Repo, own string) error {
			return s.admit(dl, r, own, policy.ActionDetach, s.inaccessible(r))
		},
		inaccessible: s.inaccessible,
	}
}

// inaccessible reports a Repository the catalog calls active whose directory
// cannot be read now.
func (s *Service) inaccessible(r store.Repo) bool {
	return r.Reachability == storage.ReachActive && s.observe(r).Observed == store.SeenUnreadable
}

type detachObservations struct {
	admit        func(dl wait.Deadline, r store.Repo, own string) error
	inaccessible func(r store.Repo) bool
}

func detachSteps(cat Catalog, obs detachObservations, lane Lane, row storage.OperationRow, p detachPayload, end store.EndEvent) []journal.Step[detachState] {
	rid, _ := id.Parse(p.RepositoryID)
	return []journal.Step[detachState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *detachState) error {
				if st.Reachability != "" {
					return nil
				}
				cur, err := cat.Repository(nil, dl, rid)
				if err != nil {
					return err
				}
				if !cur.Found {
					return storage.ErrRepositoryNotFound
				}
				if err := obs.admit(dl, cur.Repo, row.OperationID); err != nil {
					return err
				}
				if cur.Repo.Activity != storage.ActivityIdle {
					// The policy admitted stale activity only because the original is
					// positively unavailable; nothing can finish it, so it is cleared.
					if _, err := cat.StaleClear(lane, dl, rid, store.Clear{Any: true}); err != nil {
						return fmt.Errorf("clear offline repository activity before detach: %w", err)
					}
				}
				st.Reachability = cur.Repo.Reachability
				return nil
			},
			Do: func(dl wait.Deadline, st *detachState) error {
				st.Entered = true
				_, err := cat.BeginMaintenance(lane, dl, rid)
				if errors.Is(err, storage.ErrRepositoryBusy) {
					return fmt.Errorf("%w: repository changed state before maintenance began", storage.ErrRepositoryBusy)
				}
				return err
			},
			Undo: func(dl wait.Deadline, st *detachState) error {
				// Only a row this command put in maintenance: the row, when it is
				// there and in maintenance, is this journal's own (the lease is held
				// and a Repository has one journal at a time).
				cur, err := cat.Repository(nil, dl, rid)
				if err != nil || !cur.Found || cur.Repo.Reachability != storage.ReachMaintenance {
					return err
				}
				to := st.Reachability
				if to == "" || to == storage.ReachMaintenance {
					to = storage.ReachActive
				}
				_, err = cat.EndMaintenance(lane, dl, rid, to, end)
				return err
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, _ *detachState) error {
				_, err := cat.RemoveRepository(lane, dl, compose.Removal{
					Repository: rid, Name: p.Name, Path: p.Path,
					Audit: storage.AuditInput{
						Actor: row.Actor, ActorUserID: row.ActorUserID, HostInstanceID: row.HostInstanceID,
						RequestID: row.RequestID, Source: "",
					},
				})
				return err
			},
			// The removal is the roll-forward point.
		},
	}
}

// decideDetach is the `detach_repository` rows of the startup decision table:
// a row that is gone is completed; one still present has its orphaned
// maintenance released and is rolled back ("interrupted before its catalog
// commit"). A detach never decides from the disk: it touches no file.
func decideDetach(rowFound bool) journal.Evidence {
	if !rowFound {
		return journal.Evidence{Verdict: journal.Finished, Reason: "the repository row is gone"}
	}
	return journal.Evidence{Verdict: journal.RollBack, Reason: "interrupted before its catalog commit"}
}

// recoverDetach settles a detach journal row. The caller holds the lease of the
// Repository.
func (s *Service) recoverDetach(dl wait.Deadline, lane Lane, row storage.OperationRow, _ *access.Lease) error {
	var p detachPayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode detach payload: %w", ErrLifecycleRecoveryRequired, err)
	}
	rid, err := id.Parse(p.RepositoryID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	ost := newOpStore[detachState](s.cfg.Catalog, lane, s.cfg.Clock, row.OperationID)
	err = journal.Recover(dl, ost, detachSteps(s.cfg.Catalog, s.detachObservations(), lane, row, p, store.EndByRecovery), func(journal.Row[detachState]) journal.Evidence {
		cur, verr := s.cfg.Catalog.Repository(nil, dl, rid)
		if verr != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
		}
		return decideDetach(cur.Found)
	})
	if errors.Is(err, journal.ErrCannotDecide) {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	return err
}

// pathExists reports whether something is at a path.
func (s *Service) pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
