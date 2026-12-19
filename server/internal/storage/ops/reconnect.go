package ops

import (
	"encoding/json"
	"errors"
	"fmt"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// ReconnectDest is where a Repository is re-pointed: a direct child of a
// Storage Location that carries its identity. Nothing is moved (legacy: owner
// decision 5, "Relocate means reconnect only").
type ReconnectDest struct {
	Location         id.ID
	Path             string
	Confirmation     string // the audit's confirmation_type; "" is update_location
	RiskConfirmation bool
}

// Reconnected is a reconnect's answer.
type Reconnected struct {
	Repository store.Repo
	Receipt    Receipt
}

type reconnectPayload struct {
	RepositoryID      string `json:"repository_id"`
	OldPath           string `json:"old_path"`
	NewPath           string `json:"new_path"`
	StorageLocationID string `json:"storage_location_id"`
	ConfirmationType  string `json:"confirmation_type"`
	RiskConfirmation  bool   `json:"risk_confirmation"`
}

type reconnectState struct {
	RepositoryID      string             `json:"repository_id"`
	StorageLocationID string             `json:"storage_location_id,omitempty"`
	Previous          storage.ReachState `json:"previous_reachability,omitempty"`
	Entered           bool               `json:"entered,omitempty"`
	Claimed           bool               `json:"claimed,omitempty"`
	Planned           bool               `json:"planned,omitempty"`
}

// Result is the `result` of the completed row.
func (s *reconnectState) Result() json.RawMessage {
	r := map[string]any{"repository_id": s.RepositoryID, "files_preserved": true}
	if s.StorageLocationID != "" {
		r["storage_location_id"] = s.StorageLocationID
	}
	b, _ := json.Marshal(r)
	return b
}

// admitReconnect is policy.DecideReconnect on the facts of the row as read and a
// fresh proof from LifecycleFS.ProveUnavailable of the registered Repository
// (INV-46, DESIGN 11). Only nil lets the command go on. cutover is that of
// the access.View that read r.
func (s *Service) admitReconnect(dl wait.Deadline, r store.Repo, cutover repofs.Cutover, own string) error {
	pending, err := s.pendingOnRepository(dl, r, own)
	if err != nil {
		return err
	}
	proven, perr := s.cfg.Lifecycle.ProveUnavailable(lifecycleRepo(r, cutover))
	var o policy.Original
	switch {
	case perr == nil:
		o.Unavailable = proven
	case errors.Is(perr, repofs.ErrAvailable):
		o.Inaccessible = perr.Error() != repofs.ErrAvailable.Error() // the bare sentinel is "online"
	default:
		return perr
	}
	return policy.DecideReconnect(r.ID, policy.Facts{
		Role: r.Role, Reachability: r.Reachability, Activity: r.Activity, PendingOperation: pending,
	}, o)
}

// ReconnectRepository re-points a registered Repository at the tree that now
// carries its identity, after that tree was moved or remounted externally
// (legacy: storage/repo_reconnect.go ReconnectRepository). The role-aware policy
// is decided on the row before the destination is read and again under the
// lease and barrier, each time with a fresh proof; the command is a journal of
// two steps (the maintenance of the row, undone by ending it, and the cutover,
// the roll-forward point).
//
// TODO(port): a destination volume that follows other name rules than the
// registered one needs the rekey of every entry key under the barrier (legacy:
// planVolumeRekey, preflightRekey, finishVolumeRekey). This build refuses it
// with storage/volume-unqualified, the most conservative answer that changes
// nothing; the rekey is built with the unit that owns the entry keys.
func (s *Service) ReconnectRepository(dl wait.Deadline, req Request, rid id.ID, dest ReconnectDest) (Reconnected, error) {
	cat := s.cfg.Catalog
	if got, ok, err := s.replayReconnect(dl, req, rid, dest.Path); err != nil || ok {
		return got, err
	}
	stamped, err := cat.StampedRepository(nil, s.cfg.Coordinator.Stamper(), dl, rid)
	if err != nil {
		return Reconnected{}, err
	}
	cur := stamped.Value
	if !cur.Found {
		return Reconnected{}, storage.ErrRepositoryNotFound
	}
	if err := s.admitReconnect(dl, cur.Repo, stamped.Cutover, ""); err != nil {
		return Reconnected{}, err
	}
	if cur.Repo.Path == dest.Path {
		return Reconnected{Repository: cur.Repo}, nil
	}
	rd := s.cfg.Lifecycle.ReadRepoMarker(dest.Path)
	if rd.State != repofs.MarkerValid {
		return Reconnected{}, fmt.Errorf("%w: the marker at the destination is %s", ErrRepositoryMarkerInvalid, rd.State)
	}
	if rd.Marker.ID() != rid {
		return Reconnected{}, fmt.Errorf("%w: the destination holds repository %s, not %s", ErrRepositoryIDMismatch, rd.Marker.ID(), rid)
	}
	rep, err := s.cfg.Lifecycle.Validate(dest.Path)
	if err != nil {
		return Reconnected{}, fmt.Errorf("validate repository before reconnecting: %w", err)
	}
	if !rep.Repairable() {
		return Reconnected{}, fmt.Errorf("%w: the destination is not a repository this server can open", ErrRepositoryMarkerInvalid)
	}
	rules, err := s.cfg.Lifecycle.QualifyVolume(dest.Path)
	if err != nil {
		return Reconnected{}, fmt.Errorf("%w: %w", storage.ErrVolumeUnqualified, err)
	}
	if string(rules.Case) != cur.Repo.Rules.Case || string(rules.Norm) != cur.Repo.Rules.Norm {
		return Reconnected{}, fmt.Errorf("%w: the destination volume follows other name rules (the rekey is not built)", storage.ErrVolumeUnqualified)
	}
	lease, err := s.acquire(dl, access.Spec{Location: dest.Location, Repositories: []id.ID{rid}})
	if err != nil {
		return Reconnected{}, err
	}
	defer lease.Release()
	stamped, err = cat.StampedRepository(nil, s.cfg.Coordinator.Stamper(), dl, rid)
	if err != nil {
		return Reconnected{}, err
	}
	cur = stamped.Value
	if !cur.Found {
		return Reconnected{}, storage.ErrRepositoryNotFound
	}
	if err := s.admitReconnect(dl, cur.Repo, stamped.Cutover, ""); err != nil {
		return Reconnected{}, err
	}
	conf := dest.Confirmation
	if conf == "" {
		conf = "update_location"
	}
	p := reconnectPayload{
		RepositoryID: rid.String(), OldPath: cur.Repo.Path, NewPath: dest.Path,
		StorageLocationID: dest.Location.String(), ConfirmationType: conf, RiskConfirmation: dest.RiskConfirmation,
	}
	began, err := s.begin(dl, req, storage.KindReconnectRepository, p, &reconnectState{RepositoryID: rid.String(), StorageLocationID: p.StorageLocationID}, "repository", rid.String())
	if err != nil {
		return Reconnected{}, err
	}
	if began.Replay {
		rc, err := s.answer(dl, Foreground, lease, began.Row)
		if err != nil {
			return Reconnected{}, err
		}
		again, err := cat.Repository(nil, dl, rid)
		if err != nil {
			return Reconnected{}, err
		}
		return Reconnected{Repository: again.Repo, Receipt: rc}, nil
	}
	row := began.Row
	// The barrier refuses every new handle and waits for the open ones, so none
	// writes into a tree after the path moves (INV-52).
	barrier := s.cfg.Coordinator.Enter(rid)
	defer barrier.Leave()
	ost := newOpStore[reconnectState](cat, Foreground, s.cfg.Clock, row.OperationID)
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		cause := fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
		_ = ost.Fail(ost.Cleanup(), &reconnectState{RepositoryID: rid.String(), StorageLocationID: p.StorageLocationID}, journal.ByRun, cause)
		return Reconnected{}, cause
	}
	if err := journal.Run(dl, ost, s.reconnectSteps(Foreground, lease, false, row, p)); err != nil {
		return Reconnected{}, err
	}
	if err := barrier.Commit(); err != nil {
		s.log.Warn("reconnect barrier commit", "repository", rid.String(), "error", err)
	}
	done, err := cat.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Reconnected{}, err
	}
	after, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Reconnected{}, err
	}
	s.log.Info("repository reconnected", "repository_id", rid.String())
	return Reconnected{Repository: after.Repo, Receipt: receiptOf(done.Row, false)}, nil
}

// replayReconnect answers a retried reconnect before any admission: the row it
// would re-admit is already at the new path, which the policy would read as
// "original online". Another kind or payload under the key is a conflict.
func (s *Service) replayReconnect(dl wait.Deadline, req Request, rid id.ID, newPath string) (Reconnected, bool, error) {
	if req.RequestID == "" {
		return Reconnected{}, false, nil
	}
	prev, err := s.cfg.Catalog.OperationByRequest(nil, dl, req.RequestID)
	if err != nil || !prev.Found {
		return Reconnected{}, false, err
	}
	var p reconnectPayload
	if prev.Row.Kind != storage.KindReconnectRepository || json.Unmarshal(prev.Row.Payload, &p) != nil ||
		p.RepositoryID != rid.String() || p.NewPath != newPath {
		return Reconnected{}, false, storage.ErrLifecycleRequestConflict
	}
	if prev.Row.Status != storage.StatusCompleted {
		// A row that is not settled is recovered under the lease of its target and
		// then answered (amendment 046), never re-admitted: it would be read as a
		// second reconnect of a Repository that is already at the new path.
		loc, perr := id.Parse(p.StorageLocationID)
		if perr != nil {
			return Reconnected{}, false, fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, perr)
		}
		lease, err := s.acquire(dl, access.Spec{Location: loc, Repositories: []id.ID{rid}})
		if err != nil {
			return Reconnected{}, false, err
		}
		defer lease.Release()
		rc, err := s.answer(dl, Foreground, lease, prev.Row)
		if err != nil {
			return Reconnected{}, false, err
		}
		cur, err := s.cfg.Catalog.Repository(nil, dl, rid)
		if err != nil {
			return Reconnected{}, false, err
		}
		return Reconnected{Repository: cur.Repo, Receipt: rc}, true, nil
	}
	cur, err := s.cfg.Catalog.Repository(nil, dl, rid)
	if err != nil {
		return Reconnected{}, false, err
	}
	if !cur.Found {
		return Reconnected{}, false, storage.ErrRepositoryNotFound
	}
	return Reconnected{Repository: cur.Repo, Receipt: receiptOf(prev.Row, true)}, true, nil
}

func (s *Service) reconnectSteps(lane Lane, lease *access.Lease, recClaimed bool, row storage.OperationRow, p reconnectPayload) []journal.Step[reconnectState] {
	cat := s.cfg.Catalog
	rid, _ := id.Parse(p.RepositoryID)
	loc, _ := id.Parse(p.StorageLocationID)
	return []journal.Step[reconnectState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *reconnectState) error {
				if st.Planned {
					return nil
				}
				stamped, err := cat.StampedRepository(nil, s.cfg.Coordinator.Stamper(), dl, rid)
				if err != nil {
					return err
				}
				cur := stamped.Value
				if !cur.Found {
					return storage.ErrRepositoryNotFound
				}
				// Under the lease the marker at the registered path decides again.
				if err := s.admitReconnect(dl, cur.Repo, stamped.Cutover, row.OperationID); err != nil {
					return err
				}
				if cur.Repo.Activity != storage.ActivityIdle {
					// The policy admitted stale activity only because the original
					// is positively unavailable; nothing can finish it.
					if _, err := cat.StaleClear(lane, dl, rid, store.Clear{Any: true}); err != nil {
						return fmt.Errorf("clear stale repository activity before reconnect: %w", err)
					}
				}
				st.Previous, st.Planned = cur.Repo.Reachability, true
				return nil
			},
			Do: func(dl wait.Deadline, st *reconnectState) error {
				if lease != nil {
					claimed, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, p.NewPath)
					if err != nil {
						return fmt.Errorf("%w: %w", ErrOwnershipUnavailable, err)
					}
					st.Claimed = claimed.Took()
				}
				st.Entered = true
				_, err := cat.BeginMaintenance(lane, dl, rid)
				if errors.Is(err, storage.ErrRepositoryBusy) {
					return fmt.Errorf("%w: repository has active work", storage.ErrRepositoryBusy)
				}
				return err
			},
			Undo: func(dl wait.Deadline, st *reconnectState) error {
				if !st.Planned {
					return nil
				}
				var errs []error
				cur, err := cat.Repository(nil, dl, rid)
				if err == nil && cur.Found && cur.Repo.Reachability == storage.ReachMaintenance && cur.Repo.Path != p.NewPath {
					to := st.Previous
					if to == "" || to == storage.ReachMaintenance {
						to = storage.ReachActive
					}
					by := store.EndByCommand
					if lane == Background {
						by = store.EndByRecovery
					}
					_, err = cat.EndMaintenance(lane, dl, rid, to, by)
				}
				errs = append(errs, err)
				if (st.Claimed || recClaimed) && lease != nil {
					_, rerr := s.cfg.Coordinator.Release(lease, access.KindRepository, p.NewPath)
					errs = append(errs, rerr)
				}
				return errors.Join(errs...)
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, st *reconnectState) error {
				cur, err := cat.Repository(nil, dl, rid)
				if err != nil {
					return err
				}
				if !cur.Found {
					return storage.ErrRepositoryNotFound
				}
				if cur.Repo.Path != p.NewPath {
					// The audit is written in the cutover's transaction: one that cannot
					// be written fails the cutover (legacy: repo_reconnect.go:387-397).
					audit := storage.AuditInput{
						Actor: row.Actor, ActorUserID: row.ActorUserID, HostInstanceID: row.HostInstanceID, RequestID: row.RequestID,
						Action: "update_repository_location", TargetType: "repository", TargetID: p.RepositoryID,
						ConfirmationType: p.ConfirmationType, OldPath: p.OldPath, NewPath: p.NewPath, Result: storage.AuditResultSucceeded,
						Details: map[string]any{"risk_confirmation": p.RiskConfirmation},
					}
					if _, err := cat.CutOverRepository(lane, dl, rid, store.Cutover{Path: p.NewPath, Location: loc}, audit); err != nil {
						if errors.Is(err, storage.ErrRepositoryExistsAtPath) {
							return fmt.Errorf("%w: %w", storage.ErrRepositoryExistsAtPath, err)
						}
						return err
					}
					cur.Repo.Reachability = storage.ReachMaintenance
				}
				if cur.Repo.Reachability == storage.ReachMaintenance {
					by := store.EndByCommand
					if lane == Background {
						by = store.EndByRecovery
					}
					_, err = cat.EndMaintenance(lane, dl, rid, storage.ReachActive, by)
				}
				return err
			},
			// The cutover is the roll-forward point.
		},
	}
}

// decideReconnect is the `reconnect_repository` rows of the startup decision
// table: the row at the new path finishes (the maintenance is ended), at the old
// path rolls back, anywhere else is refused.
func decideReconnect(rowFound bool, rowPath, oldPath, newPath string) journal.Evidence {
	switch {
	case !rowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the repository row is gone"}
	case rowPath == newPath:
		return journal.Evidence{Verdict: journal.RollForward, Reason: "the row is at the new path"}
	case rowPath == oldPath:
		return journal.Evidence{Verdict: journal.RollBack, Reason: "the row is still at the old path"}
	}
	return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the row is at neither path"}
}

func (s *Service) recoverReconnect(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error {
	var p reconnectPayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode reconnect payload: %w", ErrLifecycleRecoveryRequired, err)
	}
	rid, err := id.Parse(p.RepositoryID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	took, err := s.claimTarget(lease, access.KindRepository, p.NewPath)
	if err != nil {
		return err
	}
	ost := newOpStore[reconnectState](s.cfg.Catalog, lane, s.cfg.Clock, row.OperationID)
	err = journal.Recover(dl, ost, s.reconnectSteps(lane, lease, took, row, p), func(journal.Row[reconnectState]) journal.Evidence {
		cur, verr := s.cfg.Catalog.Repository(nil, dl, rid)
		if verr != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
		}
		return decideReconnect(cur.Found, cur.Repo.Path, p.OldPath, p.NewPath)
	})
	if errors.Is(err, journal.ErrCannotDecide) {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	return err
}
