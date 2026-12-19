package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// CreateSpec is the create command's request.
type CreateSpec struct {
	Name string
	// Strategy is "", "date", "flat" or "cas" (the marker's storage_strategy).
	Strategy string
	Consent  storageops.Consent
}

// Created is the create's answer.
type Created struct {
	Repository   store.Repo
	Acknowledged []policy.Risk
}

// createPayload is the payload of the `create_repository` row; its fields are
// storage/ops's, so the row of a Primary create reads as any create's.
type createPayload struct {
	Name              string   `json:"name"`
	Path              string   `json:"path"`
	StorageLocationID string   `json:"storage_location_id"`
	Role              string   `json:"role"`
	OwnerID           *int64   `json:"owner_id,omitempty"`
	StorageStrategy   string   `json:"storage_strategy"`
	DuplicateHandling string   `json:"duplicate_handling"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty"`
}

// createState is the rollback data of a create: the same document storage/ops
// writes, because the start-up recovery of a `create_repository` row is
// storage's (its decision table reads the row, the marker and the path, and
// never rolls forward).
type createState struct {
	RepositoryID string `json:"repository_id"`
	Path         string `json:"path"`
	Planned      bool   `json:"planned,omitempty"`
	Created      bool   `json:"created,omitempty"`
	Claimed      bool   `json:"claimed,omitempty"`
	Case         string `json:"path_case,omitempty"`
	Norm         string `json:"path_normalization,omitempty"`
}

// Result is the `result` of the completed row.
func (s *createState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"repository_id": s.RepositoryID})
	return b
}

// CreatePrimary creates the Primary Repository at <default>/primary (legacy:
// storage/repo_provisioning.go CreateRepository with role primary; INV-01,
// INV-03, INV-44). The target is resolved and re-observed in this request, the
// consent gate runs before any journal or file, then the command is a journal
// of two steps under the lease of the target: the tree and its marker (undone
// by removing what this journal made) and the catalog row, whose write decides
// the setup guard again inside its transaction. An existing marker is never
// opened implicitly: the explicit adopt is the answer.
func (s *Service) CreatePrimary(dl wait.Deadline, req storageops.Request, spec CreateSpec) (Created, error) {
	if err := storageops.ValidateName(spec.Name); err != nil {
		return Created{}, err
	}
	strategy := spec.Strategy
	switch strategy {
	case "":
		strategy = defaultStrategy
	case "date", "flat", "cas":
	default:
		return Created{}, fmt.Errorf("%w: storage_strategy %q", storageops.ErrInvalidName, strategy)
	}
	cat := s.cfg.Catalog
	target, err := s.cfg.Storage.AssessPrimary(dl)
	if err != nil {
		return Created{}, err
	}
	acknowledged, err := s.cfg.Storage.AdmitTarget(dl, req, storage.KindCreateRepository, spec.Consent, target)
	if err != nil {
		return Created{}, err
	}
	var ownerID *int64
	if hu, err := cat.HostOwner(nil, dl); err != nil {
		return Created{}, err
	} else if hu != 0 {
		v := int64(hu)
		ownerID = &v
	} else if req.ActorUserID != nil {
		ownerID = req.ActorUserID
	}
	codes := make([]string, 0, len(acknowledged))
	for _, r := range acknowledged {
		codes = append(codes, string(r))
	}
	payload := createPayload{
		Name: spec.Name, Path: target.Path, StorageLocationID: target.Location.String(), Role: string(storage.RolePrimary),
		OwnerID: ownerID, StorageStrategy: strategy, DuplicateHandling: defaultDuplicate, AcknowledgedRisks: codes,
	}
	rid := s.cfg.IDs.New()
	lease, err := s.acquire(dl, access.Spec{Location: target.Location, Paths: []string{strings.ToLower(target.Path)}, Repositories: []id.ID{rid}})
	if err != nil {
		return Created{}, err
	}
	defer lease.Release()
	pj, err := json.Marshal(payload)
	if err != nil {
		return Created{}, err
	}
	sj, err := json.Marshal(&createState{RepositoryID: rid.String(), Path: target.Path})
	if err != nil {
		return Created{}, err
	}
	began, err := s.begin(dl, req, storage.KindCreateRepository, pj, sj, rid.String())
	if err != nil {
		return Created{}, err
	}
	if began.Replay {
		if err := s.answer(dl, storageops.Foreground, lease, began.Row); err != nil {
			return Created{}, err
		}
		tid, perr := id.Parse(began.Row.TargetID)
		if perr != nil {
			return Created{}, fmt.Errorf("%w: completed create operation has no target", storageops.ErrLifecycleRecoveryRequired)
		}
		cur, err := cat.Repository(nil, dl, tid)
		if err != nil {
			return Created{}, err
		}
		if !cur.Found {
			return Created{}, storage.ErrRepositoryNotFound
		}
		return Created{Repository: cur.Repo, Acknowledged: acknowledged}, nil
	}
	row := began.Row
	if rid, err = id.Parse(row.TargetID); err != nil {
		return Created{}, err
	}
	ost := newOpStore[createState](cat, storageops.Foreground, s.cfg.Clock, row.OperationID)
	steps := s.createSteps(storageops.Foreground, lease, false, ost, payload, rid)
	if err := journal.Run(dl, ost, steps); err != nil {
		return Created{}, err
	}
	cur, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Created{}, err
	}
	s.log.Info("primary repository created", "repository_id", rid.String(), "repository_name", spec.Name)
	return Created{Repository: cur.Repo, Acknowledged: acknowledged}, nil
}

// answer is what a retry of a request id gets (amendment 046, remedy a): the
// command runs under the lease of its target, so no command of a running row
// is at work, and the row is recovered at once. A completed row is the replay;
// a failed one is ErrLifecycleOperationFailed; a row recovery cannot settle is
// ErrLifecycleOperationRunning.
func (s *Service) answer(dl wait.Deadline, lane storageops.Lane, lease *access.Lease, row storage.OperationRow) error {
	if row.Status == storage.StatusRunning || (row.Status == storage.StatusFailed && row.Phase == storage.PhaseRollbackRequired) {
		var err error
		switch row.Kind {
		case storage.KindCreateRepository:
			err = s.recoverCreate(dl, lane, row, lease)
		case storage.KindAdoptPrimaryRepository:
			err = s.recoverAdopt(dl, lane, row, lease)
		}
		if err != nil {
			s.log.Warn("setup command recovery", "operation", row.OperationID, "kind", row.Kind, "error", err)
		}
		again, err := s.cfg.Catalog.OperationByID(nil, dl, row.OperationID)
		if err != nil {
			return err
		}
		if !again.Found {
			return storage.ErrLifecycleOperationNotFound
		}
		row = again.Row
	}
	switch row.Status {
	case storage.StatusCompleted:
		return nil
	case storage.StatusRunning:
		return storageops.ErrLifecycleOperationRunning
	}
	if row.Error != "" {
		return fmt.Errorf("%w: %s", storageops.ErrLifecycleOperationFailed, row.Error)
	}
	return storageops.ErrLifecycleOperationFailed
}

// claimTarget is the first thing a recovery does: it claims the runtime lock of
// the target path under the lease (legacy: claimLifecycleRecoveryTargets). A
// claim another process holds refuses the recovery and the row stays as it is.
// took says this claim made a new key held, which the undo of a rolled-back row
// gives back (amendment 144).
func (s *Service) claimTarget(lease *access.Lease, path string) (took bool, err error) {
	if strings.TrimSpace(path) == "" {
		return false, fmt.Errorf("%w: the recovery target path is missing", storageops.ErrLifecycleRecoveryRequired)
	}
	if lease == nil {
		return false, fmt.Errorf("%w: recovery holds no lease on %s", storageops.ErrLifecycleRecoveryRequired, path)
	}
	c, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, path)
	switch {
	case err == nil:
		return c.Took(), nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, fmt.Errorf("%w: claim the runtime lock of %s: %w", storageops.ErrLifecycleRecoveryRequired, path, err)
}

// createPreconditions are the checks the old command made after its journal
// began: the primary comes first, the path is free, and a marker at the target
// is a conflict or a recovery fact, never overwritten.
func (s *Service) createPreconditions(dl wait.Deadline, p createPayload) error {
	cat := s.cfg.Catalog
	prim, err := cat.PrimaryRepository(nil, dl)
	if err != nil {
		return err
	}
	if prim.Found {
		return storage.ErrPrimaryRepositoryExists
	}
	if at, err := cat.RepositoryByPath(nil, dl, p.Path); err != nil {
		return err
	} else if at.Found {
		return fmt.Errorf("%w: %s", storage.ErrRepositoryExistsAtPath, at.Repo.Name)
	}
	rd := s.cfg.Lifecycle.ReadRepoMarker(p.Path)
	switch rd.State {
	case repofs.MarkerAbsent:
		return nil
	case repofs.MarkerPermissionDenied, repofs.MarkerUnknown, repofs.MarkerCorrupt, repofs.MarkerUnsupportedVersion:
		// Never overwritten: reported below as a marker this build cannot read.
	case repofs.MarkerValid:
		if reg, err := cat.Repository(nil, dl, rd.Marker.ID()); err != nil {
			return err
		} else if reg.Found {
			return &storageops.RepositoryConflict{RepositoryID: reg.Repo.ID.String(), RegisteredPath: reg.Repo.Path, Actions: s.conflictActions(reg.Repo)}
		}
		return &storageops.ExistingFound{RepositoryID: rd.Marker.ID().String()}
	}
	cause := rd.Err
	if cause == nil {
		cause = fmt.Errorf("the marker reads %s", rd.State)
	}
	return &storageops.MarkerInvalid{Cause: cause}
}

// conflictActions are the follow-ups of an identity registered elsewhere
// (legacy: repositoryConflictActions): when the registered path still carries
// the identity only a separate copy is offered, else the moved original too.
func (s *Service) conflictActions(registered store.Repo) []string {
	if rd := s.cfg.Lifecycle.ReadRepoMarker(registered.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == registered.ID {
		return []string{"copy"}
	}
	return []string{"relocate", "copy"}
}

// createSteps is the step list of a create. recClaimed says the recovery that
// runs it took the target's runtime lock itself (its undo gives it back,
// amendment 144). The state is saved right after the folder is made, so a
// crash before the step's Advance still finds Created on disk.
func (s *Service) createSteps(lane storageops.Lane, lease *access.Lease, recClaimed bool, ost *opStore[createState], p createPayload, rid id.ID) []journal.Step[createState] {
	cat := s.cfg.Catalog
	return []journal.Step[createState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *createState) error {
				if st.Planned {
					return nil // idempotent over the state (DESIGN 6.8)
				}
				if err := s.createPreconditions(dl, p); err != nil {
					return err
				}
				st.Planned = true
				return nil
			},
			Do: func(dl wait.Deadline, st *createState) error {
				created, err := s.cfg.Lifecycle.PrepareTarget(p.Path)
				st.Created = created
				if err != nil {
					return err
				}
				if created {
					// The folder is this journal's from here (legacy:
					// TargetCreated is journaled right after the folder is made).
					if err := ost.Save(dl, st); err != nil {
						return fmt.Errorf("journal the created target: %w", err)
					}
				}
				if lease != nil {
					claimed, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, p.Path)
					if err != nil {
						return fmt.Errorf("%w: %w", storageops.ErrOwnershipUnavailable, err)
					}
					st.Claimed = claimed.Took()
				}
				if err := s.cfg.Lifecycle.Init(p.Path); err != nil {
					return fmt.Errorf("create repository structure: %w", err)
				}
				rules, err := s.cfg.Lifecycle.QualifyVolume(p.Path)
				if err != nil {
					return err
				}
				st.Case, st.Norm = string(rules.Case), string(rules.Norm)
				m, err := repofs.NewRepoMarker(rid, p.Name, s.cfg.Clock.Now(), repofs.Strategy(p.StorageStrategy), repofs.DuplicateMode(p.DuplicateHandling))
				if err != nil {
					return err
				}
				return s.cfg.Lifecycle.WriteRepoMarkerGuarded(p.Path, m, id.ID{})
			},
			Undo: func(dl wait.Deadline, st *createState) error {
				if !st.Planned {
					return nil // the preconditions refused: nothing here is this journal's
				}
				if cur, err := cat.Repository(nil, dl, rid); err != nil {
					return err
				} else if cur.Found {
					return nil // the row committed: the tree is registered, not ours to remove
				}
				if rd := s.cfg.Lifecycle.ReadRepoMarker(p.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() != rid {
					return fmt.Errorf("%w: the target carries another identity", storageops.ErrLifecycleRecoveryRequired)
				}
				err := s.cfg.Lifecycle.UndoCreate(p.Path, st.Created)
				if (st.Claimed || recClaimed) && lease != nil {
					if _, rerr := s.cfg.Coordinator.Release(lease, access.KindRepository, p.Path); rerr != nil {
						err = errors.Join(err, rerr)
					}
				}
				return err
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, st *createState) error {
				rd := s.cfg.Lifecycle.ReadRepoMarker(p.Path)
				if rd.State != repofs.MarkerValid || rd.Marker.ID() != rid {
					return fmt.Errorf("%w: the marker at the target is not this repository's", storageops.ErrRepositoryIDMismatch)
				}
				loc, err := id.Parse(p.StorageLocationID)
				if err != nil {
					return err
				}
				np := store.NewRepository{
					ID: rid, Name: p.Name, Path: p.Path, Config: storageops.ConfigJSON(rd.Marker), Location: loc,
					Rules: storage.VolumeRules{Case: st.Case, Norm: st.Norm},
				}
				if p.OwnerID != nil {
					o := owner.UserID(*p.OwnerID)
					np.Owner = &o
				}
				_, err = cat.CreatePrimary(lane, dl, np)
				return err
			},
			// The row is the roll-forward point; a failure of the insert is
			// undone by the first step (nothing is registered).
			Undo: func(wait.Deadline, *createState) error { return nil },
		},
	}
}

// createFacts is the evidence of a create_repository row at recovery.
type createFacts struct {
	RowFound, PathEqual   bool
	MarkerValid, MarkerOf bool // the marker is valid; it names this repository
}

// decideCreate is the `create_repository` rows of the startup decision table:
// the row, the marker and the path agree: completed; no row and a marker of
// another identity: refused (amendment 096); no row: clean the target up; a row
// whose disk identity is invalid: refused.
func decideCreate(f createFacts) journal.Evidence {
	switch {
	case f.RowFound && f.PathEqual && f.MarkerValid && f.MarkerOf:
		return journal.Evidence{Verdict: journal.Finished, Reason: "the row, the marker and the path agree"}
	case f.RowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the row is there but the disk identity is not this repository's"}
	case f.MarkerValid && !f.MarkerOf:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the target carries another identity"}
	}
	return journal.Evidence{Verdict: journal.RollBack, Reason: "no row: the target is cleaned up"}
}

// recoverCreate settles the create row of a request id a retry found running.
// The caller holds the lease of the Repository. The start-up recovery of the
// same kind is storage/ops's; this is the retry's, in the lane of the request.
func (s *Service) recoverCreate(dl wait.Deadline, lane storageops.Lane, row storage.OperationRow, lease *access.Lease) error {
	var p createPayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode create payload: %w", storageops.ErrLifecycleRecoveryRequired, err)
	}
	rid, err := id.Parse(row.TargetID)
	if err != nil {
		return fmt.Errorf("%w: %w", storageops.ErrLifecycleRecoveryRequired, err)
	}
	took, err := s.claimTarget(lease, p.Path)
	if err != nil {
		return err
	}
	ost := newOpStore[createState](s.cfg.Catalog, lane, s.cfg.Clock, row.OperationID)
	err = journal.Recover(dl, ost, s.createSteps(lane, lease, took, ost, p, rid), func(journal.Row[createState]) journal.Evidence {
		cur, verr := s.cfg.Catalog.Repository(nil, dl, rid)
		if verr != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
		}
		rd := s.cfg.Lifecycle.ReadRepoMarker(p.Path)
		return decideCreate(createFacts{
			RowFound: cur.Found, PathEqual: cur.Found && cur.Repo.Path == p.Path,
			MarkerValid: rd.State == repofs.MarkerValid, MarkerOf: rd.State == repofs.MarkerValid && rd.Marker.ID() == rid,
		})
	})
	if errors.Is(err, journal.ErrCannotDecide) {
		return fmt.Errorf("%w: %w", storageops.ErrLifecycleRecoveryRequired, err)
	}
	return err
}
