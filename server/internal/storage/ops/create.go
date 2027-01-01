package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// CreateSpec is a create command's request.
type CreateSpec struct {
	Name      string
	Directory string
	// Location is the Storage Location of the target; zero is the default.
	Location id.ID
	// Strategy is "", "date", "flat" or "cas" (the marker's storage_strategy).
	Strategy string
	Consent  Consent
}

// Created is a create's answer.
type Created struct {
	Repository   store.Repo
	Receipt      Receipt
	Acknowledged []policy.Risk
}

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

// createState is the rollback data of a create: the target the plan accepted
// and what the first step made of it.
type createState struct {
	RepositoryID string `json:"repository_id"`
	Path         string `json:"path"`
	// Planned is set once the preconditions held: only then is the target this
	// journal's to clean up.
	Planned bool   `json:"planned,omitempty"`
	Created bool   `json:"created,omitempty"`
	Claimed bool   `json:"claimed,omitempty"`
	Case    string `json:"path_case,omitempty"`
	Norm    string `json:"path_normalization,omitempty"`
}

// Result is the `result` of the completed row.
func (s *createState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"repository_id": s.RepositoryID})
	return b
}

// The defaults of a new Repository's marker.
//
// TODO(port): the old server read the runtime-mutable `repository_defaults`
// row (strategy, duplicate handling); no unit of this build owns that row, so a
// create takes the creation defaults of the format, `date` and `rename`.
const (
	defaultStrategy  = "date"
	defaultDuplicate = "rename"
)

func isServerActor(actor string) bool { return strings.HasPrefix(actor, "server:") }

// CreateRepository creates a regular Repository in a direct-child folder of a
// Storage Location (legacy: storage/repo_provisioning.go CreateRepository;
// INV-44, INV-45). The target is resolved and re-observed in this request, the
// consent gate (policy.DecideRisk) runs before any journal or file, then the
// command is a journal of two steps under the lease of the target (its Location
// shared): the tree and its marker (undone by removing what this journal made)
// and the catalog row (the roll-forward point). An existing marker is never
// opened implicitly. The primary is made by `setup`, not here.
func (s *Service) CreateRepository(dl wait.Deadline, req Request, spec CreateSpec) (Created, error) {
	if err := ValidateName(spec.Name); err != nil {
		return Created{}, err
	}
	if err := ValidateDirectory(spec.Directory); err != nil {
		return Created{}, err
	}
	strategy := spec.Strategy
	switch strategy {
	case "":
		strategy = defaultStrategy
	case "date", "flat", "cas":
	default:
		return Created{}, fmt.Errorf("%w: storage_strategy %q", ErrInvalidName, strategy)
	}
	cat := s.cfg.Catalog
	// The Host Owner is read before the Location, the assessment and the
	// consent gate, and a failed read is a HostOwnerError: the old handler read
	// it before it took the request key and handed the command over (legacy:
	// api/storage/repositories.go:93-96, :240-244). With none, the owner is
	// the acting administrator.
	var ownerID *int64
	if hu, err := cat.HostOwner(nil, dl); err != nil {
		return Created{}, &HostOwnerError{Err: err}
	} else if hu != 0 {
		v := int64(hu)
		ownerID = &v
	} else if req.ActorUserID != nil {
		ownerID = req.ActorUserID
	}
	loc, err := s.locationFor(dl, spec.Location)
	if err != nil {
		return Created{}, err
	}
	target, err := s.assess(dl, policy.IntentCreateRepository, loc, spec.Directory)
	if err != nil {
		return Created{}, err
	}
	var acknowledged []policy.Risk
	if !isServerActor(req.Actor) {
		consent := spec.Consent
		consent.TargetName = spec.Name
		if acknowledged, err = s.AdmitTarget(dl, req, storage.KindCreateRepository, consent, target); err != nil {
			return Created{}, err
		}
	}
	codes := make([]string, 0, len(acknowledged))
	for _, r := range acknowledged {
		codes = append(codes, string(r))
	}
	payload := createPayload{
		Name: spec.Name, Path: target.Path, StorageLocationID: loc.ID.String(), Role: string(storage.RoleRegular),
		OwnerID: ownerID, StorageStrategy: strategy, DuplicateHandling: defaultDuplicate, AcknowledgedRisks: codes,
	}
	rid := s.cfg.IDs.New()
	lease, err := s.acquire(dl, access.Spec{Location: loc.ID, Paths: []string{strings.ToLower(target.Path)}, Repositories: []id.ID{rid}})
	if err != nil {
		return Created{}, err
	}
	defer lease.Release()
	began, err := s.begin(dl, req, storage.KindCreateRepository, payload, &createState{RepositoryID: rid.String(), Path: target.Path}, "repository", rid.String())
	if err != nil {
		return Created{}, err
	}
	if began.Replay {
		rc, err := s.answer(dl, Foreground, lease, began.Row)
		if err != nil {
			return Created{}, err
		}
		tid, perr := id.Parse(began.Row.TargetID)
		if perr != nil {
			return Created{}, fmt.Errorf("%w: completed create operation has no target", ErrLifecycleRecoveryRequired)
		}
		cur, err := cat.Repository(nil, dl, tid)
		if err != nil {
			return Created{}, err
		}
		if !cur.Found {
			return Created{}, storage.ErrRepositoryNotFound
		}
		return Created{Repository: cur.Repo, Receipt: rc, Acknowledged: acknowledged}, nil
	}
	row := began.Row
	rid, err = id.Parse(row.TargetID)
	if err != nil {
		return Created{}, err
	}
	ost := newOpStore[createState](cat, Foreground, s.cfg.Clock, row.OperationID)
	steps := s.createSteps(Foreground, lease, false, ost, payload, rid)
	if err := journal.Run(dl, ost, steps); err != nil {
		return Created{}, err
	}
	done, err := cat.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Created{}, err
	}
	cur, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Created{}, err
	}
	s.log.Info("repository created", "repository_id", rid.String(), "repository_name", spec.Name)
	return Created{Repository: cur.Repo, Receipt: receiptOf(done.Row, false), Acknowledged: acknowledged}, nil
}

// createPreconditions are the checks the old command made after its journal
// began (failPrepared): the primary comes first, the path is free, and a marker
// at the target is a conflict or a recovery fact, never overwritten.
func (s *Service) createPreconditions(dl wait.Deadline, p createPayload, rid id.ID) error {
	cat := s.cfg.Catalog
	prim, err := cat.PrimaryRepository(nil, dl)
	if err != nil {
		return err
	}
	if !prim.Found {
		return storage.ErrPrimaryRepositoryRequired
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
			return &RepositoryConflict{RepositoryID: reg.Repo.ID.String(), RegisteredPath: reg.Repo.Path, Actions: s.conflictActions(reg.Repo)}
		}
		return &ExistingFound{RepositoryID: rd.Marker.ID().String()}
	}
	cause := rd.Err
	if cause == nil {
		cause = fmt.Errorf("the marker reads %s", rd.State)
	}
	return &MarkerInvalid{Cause: cause}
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
// amendment 144). The state is saved by ost right after the folder is made, so
// a crash before the step's Advance still finds Created on disk.
func (s *Service) createSteps(lane Lane, lease *access.Lease, recClaimed bool, ost *opStore[createState], p createPayload, rid id.ID) []journal.Step[createState] {
	cat := s.cfg.Catalog
	return []journal.Step[createState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *createState) error {
				if st.Planned {
					return nil // idempotent over the state (DESIGN 6.8)
				}
				if err := s.createPreconditions(dl, p, rid); err != nil {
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
					// The folder is this journal's from here (legacy: TargetCreated
					// is journaled right after the folder is made, repo_manager.go:671-676).
					if err := ost.Save(dl, st); err != nil {
						return fmt.Errorf("journal the created target: %w", err)
					}
				}
				if lease != nil {
					claimed, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, p.Path)
					if err != nil {
						return fmt.Errorf("%w: %w", ErrOwnershipUnavailable, err)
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
					return fmt.Errorf("%w: the target carries another identity", ErrLifecycleRecoveryRequired)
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
					return fmt.Errorf("%w: the marker at the target is not this repository's", ErrRepositoryIDMismatch)
				}
				loc, err := id.Parse(p.StorageLocationID)
				if err != nil {
					return err
				}
				np := store.NewRepository{
					ID: rid, Name: p.Name, Path: p.Path, Config: ConfigJSON(rd.Marker), Location: loc,
					Rules: storage.VolumeRules{Case: st.Case, Norm: st.Norm},
					Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
				}
				if p.OwnerID != nil {
					o := owner.UserID(*p.OwnerID)
					np.Owner = &o
				}
				_, err = cat.CreateRepository(lane, dl, np)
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

// recoverCreate settles a create journal row. The caller holds the lease of
// the Repository (its Location shared).
func (s *Service) recoverCreate(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error {
	var p createPayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode create payload: %w", ErrLifecycleRecoveryRequired, err)
	}
	rid, err := id.Parse(row.TargetID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	took, err := s.claimTarget(lease, access.KindRepository, p.Path)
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
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	return err
}
