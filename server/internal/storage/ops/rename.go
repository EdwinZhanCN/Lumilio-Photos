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

type renamePayload struct {
	RepositoryID string `json:"repository_id"`
	Path         string `json:"path"`
	NewName      string `json:"new_name"`
}

// renameState is the rollback data of a rename and what its completion
// records: the marker as it was, as the YAML text it was read from.
type renameState struct {
	RepositoryID   string `json:"repository_id"`
	NewName        string `json:"new_name"`
	PreviousMarker string `json:"previous_marker,omitempty"`
}

// Result is the `result` of the completed row.
func (s *renameState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]string{"repository_id": s.RepositoryID, "name": s.NewName})
	return b
}

// Renamed is a rename's answer: the Repository as the catalog has it now and the
// receipt of the command.
type Renamed struct {
	Repository store.Repo
	Receipt    Receipt
}

// Rename changes the display name of a Repository in its marker and in the
// catalog, without changing identity, path, strategy, owner or role (legacy:
// storage/repo_manager.go:1356-1486). It takes the lease of the Repository
// (its Location shared) and no barrier: it rewrites the marker with a guarded
// replace and changes no path, so open handles stay valid and nothing waits for
// them. The command is a step list of two steps: the marker (undone by the
// previous marker while it still carries this name) and the catalog row (the
// roll-forward point).
func (s *Service) Rename(dl wait.Deadline, req Request, rid id.ID, name string) (Renamed, error) {
	if err := ValidateName(name); err != nil {
		return Renamed{}, err
	}
	cat := s.cfg.Catalog
	found, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Renamed{}, err
	}
	if !found.Found {
		return Renamed{}, storage.ErrRepositoryNotFound
	}
	lease, err := s.acquire(dl, access.Spec{Location: found.Repo.Location, Repositories: []id.ID{rid}})
	if err != nil {
		return Renamed{}, err
	}
	defer lease.Release()

	// The request id first (DESIGN 6.8): a row of this key is answered, after
	// the recovery of amendment 046, before the Repository's journals are read
	// (its own running row would make the action wait) or the marker is.
	prior, has, err := s.priorRequest(dl, req, storage.KindRenameRepository, func(raw json.RawMessage) bool {
		var p renamePayload
		return json.Unmarshal(raw, &p) == nil && p.RepositoryID == rid.String() && p.NewName == name
	})
	if err != nil {
		return Renamed{}, err
	}
	if has {
		return s.renamed(dl, lease, rid, prior)
	}
	// Under the lease the row decides again, then the marker, and only then is
	// the journal row inserted: a refusal leaves no row, no audit, and the key
	// reusable (legacy: repo_manager.go:1390-1398).
	if found, err = cat.Repository(nil, dl, rid); err != nil {
		return Renamed{}, err
	} else if !found.Found {
		return Renamed{}, storage.ErrRepositoryNotFound
	}
	if err := s.admit(dl, found.Repo, "", policy.ActionRename, false); err != nil {
		return Renamed{}, err
	}
	if _, err := s.renameTarget(found.Repo, rid); err != nil {
		return Renamed{}, err
	}

	payload := renamePayload{RepositoryID: rid.String(), Path: found.Repo.Path, NewName: name}
	began, err := s.begin(dl, req, storage.KindRenameRepository, payload, &renameState{RepositoryID: rid.String(), NewName: name}, "repository", rid.String())
	if err != nil {
		return Renamed{}, err
	}
	if began.Replay {
		return s.renamed(dl, lease, rid, began.Row)
	}
	row := began.Row
	ost := newOpStore[renameState](cat, Foreground, s.cfg.Clock, row.OperationID)
	if err := journal.Run(dl, ost, s.renameSteps(Foreground, row.OperationID, payload)); err != nil {
		return Renamed{}, err
	}
	done, err := cat.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Renamed{}, err
	}
	cur, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Renamed{}, err
	}
	return Renamed{Repository: cur.Repo, Receipt: receiptOf(done.Row, false)}, nil
}

// renamed answers a row of the command's own request id: recovered if it is
// still running, then its replay or its failure.
func (s *Service) renamed(dl wait.Deadline, lease *access.Lease, rid id.ID, row storage.OperationRow) (Renamed, error) {
	rc, err := s.answer(dl, Foreground, lease, row)
	if err != nil {
		return Renamed{}, err
	}
	cur, err := s.cfg.Catalog.Repository(nil, dl, rid)
	if err != nil {
		return Renamed{}, err
	}
	return Renamed{Repository: cur.Repo, Receipt: rc}, nil
}

// renameTarget is the marker a rename rewrites: the Repository is offline when
// its path is gone, the marker must read and be this Repository's.
func (s *Service) renameTarget(r store.Repo, rid id.ID) (repofs.RepoMarker, error) {
	rd := s.cfg.Lifecycle.ReadRepoMarker(r.Path)
	switch {
	case rd.State == repofs.MarkerAbsent && !s.pathExists(r.Path):
		return repofs.RepoMarker{}, fmt.Errorf("%w: %s", storage.ErrRepositoryOffline, r.Name)
	case rd.State != repofs.MarkerValid:
		return repofs.RepoMarker{}, fmt.Errorf("%w: %s", ErrRepositoryMarkerInvalid, rd.State)
	case rd.Marker.ID() != rid:
		return repofs.RepoMarker{}, fmt.Errorf("%w: the registered path holds repository %s", ErrRepositoryIDMismatch, rd.Marker.ID())
	}
	return rd.Marker, nil
}

func (s *Service) renameSteps(lane Lane, opID string, p renamePayload) []journal.Step[renameState] {
	cat := s.cfg.Catalog
	rid, _ := id.Parse(p.RepositoryID)
	markerWrite := func(m repofs.RepoMarker) error {
		err := s.cfg.Lifecycle.WriteRepoMarkerGuarded(p.Path, m, rid)
		if errors.Is(err, repofs.ErrMarkerIdentity) {
			return fmt.Errorf("%w: marker at the registered path changed before the rename was written", ErrRepositoryIDMismatch)
		}
		return err
	}
	return []journal.Step[renameState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *renameState) error {
				if st.PreviousMarker != "" {
					return nil // idempotent over the state (DESIGN 6.8)
				}
				cur, err := cat.Repository(nil, dl, rid)
				if err != nil {
					return err
				}
				if !cur.Found {
					return storage.ErrRepositoryNotFound
				}
				if err := s.admit(dl, cur.Repo, opID, policy.ActionRename, false); err != nil {
					return err
				}
				m, err := s.renameTarget(cur.Repo, rid)
				if err != nil {
					return err
				}
				prev, err := m.Encode()
				if err != nil {
					return err
				}
				st.PreviousMarker = string(prev)
				return nil
			},
			// The marker and then the catalog row, one step: the journal stays at
			// filesystem_applied until the row completes, so the audit event
			// carries that phase (legacy repo_manager.go RenameRepository: the
			// phase is advanced after the marker write only; the catalog
			// UpdateRepository and completeLifecycleOperation follow without
			// a phase write; recordJournalAudit reads operation.Phase). A
			// failed catalog write rolls the marker back, as legacy does.
			Do: func(dl wait.Deadline, st *renameState) error {
				cur, err := cat.Repository(nil, dl, rid)
				if err != nil {
					return err
				}
				if !cur.Found {
					return storage.ErrRepositoryNotFound
				}
				rd := s.cfg.Lifecycle.ReadRepoMarker(p.Path)
				if rd.State != repofs.MarkerValid {
					return fmt.Errorf("%w: %s", ErrRepositoryMarkerInvalid, rd.State)
				}
				if rd.Marker.Name() != st.NewName {
					if rd.Marker.ID() != rid {
						return fmt.Errorf("%w: the registered path holds repository %s", ErrRepositoryIDMismatch, rd.Marker.ID())
					}
					next, err := rd.Marker.WithName(st.NewName)
					if err != nil {
						return err
					}
					if err := markerWrite(next); err != nil {
						return err
					}
					rd = s.cfg.Lifecycle.ReadRepoMarker(p.Path)
					if rd.State != repofs.MarkerValid {
						return fmt.Errorf("%w: %s", ErrRepositoryMarkerInvalid, rd.State)
					}
				}
				_, err = cat.UpdateRepository(lane, dl, rid, store.Update{
					Name: st.NewName, Config: configJSON(rd.Marker), Owner: cur.Repo.DefaultOwner,
				})
				return err
			},
			Undo: func(_ wait.Deadline, st *renameState) error {
				if st.PreviousMarker == "" {
					return nil // the Plan never ran: nothing was written
				}
				// Only while the live marker still carries this identity and the
				// name this command wrote; the guarded write checks the identity.
				live := s.cfg.Lifecycle.ReadRepoMarker(p.Path)
				if live.State != repofs.MarkerValid || live.Marker.ID() != rid || live.Marker.Name() != st.NewName {
					return nil
				}
				prev := repofs.DecodeRepoMarker([]byte(st.PreviousMarker))
				if prev.State != repofs.MarkerValid {
					return fmt.Errorf("%w: the saved previous marker", ErrRepositoryMarkerInvalid)
				}
				return markerWrite(prev.Marker)
			},
		},
	}
}

// renameFacts is what the decision table of rename_repository reads.
type renameFacts struct {
	RowFound    bool
	RowName     string
	MarkerValid bool
	MarkerID    id.ID
	MarkerName  string
}

// decideRename is the `rename_repository` row of the startup decision table
// (DESIGN 8.2; lifecycle-operation, "Startup recovery by kind"): with the disk
// and the row present, the new name is written to the marker and then to the
// catalog (roll forward); both already carrying it is finished. A row that is
// gone, or a marker that is not this Repository's, is not this journal's to
// decide (recovery_required).
func decideRename(f renameFacts, repository id.ID, newName string) journal.Evidence {
	switch {
	case !f.RowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the repository row is gone"}
	case !f.MarkerValid || f.MarkerID != repository:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the marker at the registered path is not this repository's"}
	case f.RowName == newName && f.MarkerName == newName:
		return journal.Evidence{Verdict: journal.Finished, Reason: "marker and catalog carry the new name"}
	}
	return journal.Evidence{Verdict: journal.RollForward, Reason: "the new name is written to the marker, then to the catalog"}
}

// recoverRename settles a rename journal row (startup, the reconcile loop, a
// retry of its request id). The caller holds the lease of the Repository.
func (s *Service) recoverRename(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error {
	var p renamePayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode rename payload: %w", ErrLifecycleRecoveryRequired, err)
	}
	rid, err := id.Parse(p.RepositoryID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	if _, err := s.claimTarget(lease, access.KindRepository, p.Path); err != nil {
		return err
	}
	ost := newOpStore[renameState](s.cfg.Catalog, lane, s.cfg.Clock, row.OperationID)
	err = journal.Recover(dl, ost, s.renameSteps(lane, row.OperationID, p), func(journal.Row[renameState]) journal.Evidence {
		cur, verr := s.cfg.Catalog.Repository(nil, dl, rid)
		if verr != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
		}
		f := renameFacts{RowFound: cur.Found}
		if cur.Found {
			f.RowName = cur.Repo.Name
			rd := s.cfg.Lifecycle.ReadRepoMarker(cur.Repo.Path)
			f.MarkerValid = rd.State == repofs.MarkerValid
			if f.MarkerValid {
				f.MarkerID, f.MarkerName = rd.Marker.ID(), rd.Marker.Name()
			}
		}
		return decideRename(f, rid, p.NewName)
	})
	if errors.Is(err, journal.ErrCannotDecide) {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	return err
}
