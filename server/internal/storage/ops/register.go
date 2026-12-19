package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// registerPayload is the payload of open_repository and register_repository_copy.
type registerPayload struct {
	Path              string `json:"path"`
	StorageLocationID string `json:"storage_location_id"`
	OwnerID           *int64 `json:"owner_id,omitempty"`
	Role              string `json:"role"`
	RiskConfirmation  bool   `json:"risk_confirmation"`
}

// registerState is the rollback data of an open or a copy: the plan of the
// private state's preservation, the marker as it was and what the first step
// made.
type registerState struct {
	RepositoryID   string       `json:"repository_id"`
	PreviousID     string       `json:"previous_repository_id,omitempty"`
	PreviousMarker string       `json:"previous_marker,omitempty"`
	Planned        bool         `json:"planned,omitempty"`
	Plan           *repofs.Plan `json:"preservation,omitempty"`
	Claimed        bool         `json:"claimed,omitempty"`
	Case           string       `json:"path_case,omitempty"`
	Norm           string       `json:"path_normalization,omitempty"`
}

// Result is the `result` of the completed row: the initial scan is queued by
// the retry loop of the scan unit, never here.
//
// TODO(port): the old open and copy queued the Repository's initial scan after
// the journal completed and recorded `initial_scan_queued`. The scan queue is
// `scan-svc`'s (a later batch); `initial_scan_queued` stays false, as the old
// row did until the retry loop queued it, and `PendingInitialScans` lists the
// row for that loop.
func (s *registerState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"repository_id": s.RepositoryID, "initial_scan_queued": false})
	return b
}

// Registered is an open's or a copy's answer.
type Registered struct {
	Repository store.Repo
	Receipt    Receipt
}

// registration is one open or copy: the same two steps, the copy rewriting the
// marker's identity in the first.
type registration struct {
	kind  string
	copy  bool
	rid   id.ID // the identity registered
	prev  id.ID // the identity the tree carries now (rid for an open)
	p     registerPayload
	event repofs.RecoveryEvent
	// fs is bound to the barrier that lists rid (and prev): the Repository is
	// not registered yet, so no other admission lets a handle on it.
	fs    repofs.LifecycleFS
	lease *access.Lease
	// recClaimed says the recovery running the steps took the target's runtime
	// lock itself: the undo gives it back (amendment 144).
	recClaimed bool
}

// repoOf is the Repository a registration's barrier-bound calls work on: they
// do no cutover check, so its Cutover stays zero (DESIGN 11, amendment 530).
func (s *Service) repoOf(r *registration, rules repofs.VolumeRules) repofs.Repo {
	loc, _ := id.Parse(r.p.StorageLocationID)
	return repofs.Repo{ID: r.rid, Location: loc, Dir: r.p.Path, Rules: rules}
}

func (s *Service) registerSteps(lane Lane, r *registration, row storage.OperationRow) []journal.Step[registerState] {
	cat := s.cfg.Catalog
	return []journal.Step[registerState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *registerState) error {
				if st.Planned {
					return nil
				}
				if err := s.registerPreconditions(dl, r, st); err != nil {
					return err
				}
				rules, err := r.fs.QualifyVolume(r.p.Path)
				if err != nil {
					return err
				}
				st.Case, st.Norm = string(rules.Case), string(rules.Norm)
				plan, err := r.fs.PlanPreservation(s.repoOf(r, rules), repofs.PlanInput{
					Event: r.event, Actor: row.Actor, RequestID: row.RequestID,
					SourceRepositoryID: r.prev, RepositoryID: r.rid, Now: s.cfg.Clock.Now(),
				})
				if err != nil {
					return err
				}
				st.Plan, st.Planned = &plan, true
				return nil
			},
			Do: func(dl wait.Deadline, st *registerState) error {
				if r.lease != nil {
					claimed, err := s.cfg.Coordinator.Claim(r.lease, access.KindRepository, r.p.Path)
					if err != nil {
						return fmt.Errorf("%w: %w", ErrOwnershipUnavailable, err)
					}
					st.Claimed = claimed.Took()
				}
				rules := repofs.VolumeRules{Case: repofs.CaseMode(st.Case), Norm: repofs.Normalization(st.Norm)}
				if err := r.fs.ApplyPreservation(s.repoOf(r, rules), *st.Plan); err != nil {
					return err
				}
				if r.copy {
					prev := r.fs.ReadRepoMarker(r.p.Path)
					if prev.State != repofs.MarkerValid {
						return fmt.Errorf("%w: the marker is %s", ErrRepositoryMarkerInvalid, prev.State)
					}
					m, err := prev.Marker.WithID(r.rid)
					if err != nil {
						return err
					}
					if err := r.fs.WriteRepoMarkerGuarded(r.p.Path, m, r.prev); err != nil {
						return fmt.Errorf("write new repository identity: %w", err)
					}
				}
				if err := r.fs.Init(r.p.Path); err != nil {
					return fmt.Errorf("create fresh repository private state: %w", err)
				}
				return nil
			},
			Undo: func(dl wait.Deadline, st *registerState) error {
				if !st.Planned {
					return nil
				}
				if cur, err := cat.Repository(nil, dl, r.rid); err != nil {
					return err
				} else if cur.Found {
					return nil // registered: the tree is not ours to undo
				}
				var errs []error
				if r.copy && st.PreviousMarker != "" {
					if rd := r.fs.ReadRepoMarker(r.p.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == r.rid {
						if old := repofs.DecodeRepoMarker([]byte(st.PreviousMarker)); old.State == repofs.MarkerValid {
							errs = append(errs, r.fs.WriteRepoMarkerGuarded(r.p.Path, old.Marker, r.rid))
						}
					}
				}
				rules := repofs.VolumeRules{Case: repofs.CaseMode(st.Case), Norm: repofs.Normalization(st.Norm)}
				if st.Plan != nil {
					errs = append(errs, r.fs.RollbackPreservation(s.repoOf(r, rules), *st.Plan))
				}
				if (st.Claimed || r.recClaimed) && r.lease != nil {
					_, rerr := s.cfg.Coordinator.Release(r.lease, access.KindRepository, r.p.Path)
					errs = append(errs, rerr)
				}
				return errors.Join(errs...)
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, st *registerState) error {
				rd := r.fs.ReadRepoMarker(r.p.Path)
				if rd.State != repofs.MarkerValid || rd.Marker.ID() != r.rid {
					return fmt.Errorf("%w: the marker at %s is not this repository's", ErrRepositoryIDMismatch, filepath.Base(r.p.Path))
				}
				loc, err := id.Parse(r.p.StorageLocationID)
				if err != nil {
					return err
				}
				ev := storage.RoleOnOpenExistingRegular
				if r.copy {
					ev = storage.RoleOnRegisterCopy
				}
				np := store.NewRepository{
					ID: r.rid, Name: rd.Marker.Name(), Path: r.p.Path, Config: ConfigJSON(rd.Marker), Location: loc,
					Rules: storage.VolumeRules{Case: st.Case, Norm: st.Norm}, Event: ev, Role: storage.RoleRegular,
					CreatedAt: rd.Marker.CreatedAt(),
				}
				if r.p.OwnerID != nil {
					o := owner.UserID(*r.p.OwnerID)
					np.Owner = &o
				}
				_, err = cat.CreateRepository(lane, dl, np)
				return err
			},
			Undo: func(wait.Deadline, *registerState) error { return nil },
		},
	}
}

// registerPreconditions are the checks the old open and copy made after their
// journal began: the path and the identity are not registered (an identity
// registered elsewhere is a conflict the Web resolves), and the tree is a
// readable Repository. A copy of the primary is refused (INV-01).
func (s *Service) registerPreconditions(dl wait.Deadline, r *registration, st *registerState) error {
	cat := s.cfg.Catalog
	if at, err := cat.RepositoryByPath(nil, dl, r.p.Path); err != nil {
		return err
	} else if at.Found {
		return fmt.Errorf("%w: %s", storage.ErrRepositoryExistsAtPath, at.Repo.Name)
	}
	rd := r.fs.ReadRepoMarker(r.p.Path)
	if rd.State != repofs.MarkerValid {
		return fmt.Errorf("%w: the marker is %s", ErrRepositoryMarkerInvalid, rd.State)
	}
	if rd.Marker.ID() != r.prev {
		return fmt.Errorf("%w: the marker names another repository", ErrRepositoryIDMismatch)
	}
	rep, err := r.fs.Validate(r.p.Path)
	if err != nil {
		return fmt.Errorf("validate repository before registering: %w", err)
	}
	if !rep.Repairable() {
		return fmt.Errorf("%w: the tree is not a repository this server can open", ErrRepositoryMarkerInvalid)
	}
	if reg, err := cat.Repository(nil, dl, r.prev); err != nil {
		return err
	} else if reg.Found {
		if r.copy {
			if reg.Repo.Role == storage.RolePrimary {
				return fmt.Errorf("%w: a copy of the primary repository cannot be registered as regular", storage.ErrPathNotAllowed)
			}
		} else {
			return &RepositoryConflict{RepositoryID: reg.Repo.ID.String(), RegisteredPath: reg.Repo.Path, Actions: s.conflictActions(reg.Repo)}
		}
	}
	enc, err := rd.Marker.Encode()
	if err != nil {
		return err
	}
	st.PreviousMarker = string(enc)
	return nil
}

// register runs an open or a copy under the lease of its Location and
// identities and a barrier that lists them: the Repository is not registered
// yet, and no handle on either identity opens until the command ends.
func (s *Service) register(dl wait.Deadline, req Request, r *registration) (Registered, error) {
	cat := s.cfg.Catalog
	loc, err := id.Parse(r.p.StorageLocationID)
	if err != nil {
		return Registered{}, err
	}
	ids := []id.ID{r.prev}
	if r.copy {
		ids = []id.ID{r.prev, r.rid}
	}
	lease, err := s.acquire(dl, access.Spec{Location: loc, Repositories: ids})
	if err != nil {
		return Registered{}, err
	}
	defer lease.Release()
	r.lease = lease
	began, err := s.begin(dl, req, r.kind, r.p, &registerState{RepositoryID: r.rid.String(), PreviousID: r.prev.String()}, "repository", r.rid.String())
	if err != nil {
		return Registered{}, err
	}
	if began.Replay {
		rc, err := s.answer(dl, Foreground, lease, began.Row)
		if err != nil {
			return Registered{}, err
		}
		tid, perr := id.Parse(began.Row.TargetID)
		if perr != nil {
			return Registered{}, fmt.Errorf("%w: completed %s operation has no target", ErrLifecycleRecoveryRequired, r.kind)
		}
		cur, err := cat.Repository(nil, dl, tid)
		if err != nil {
			return Registered{}, err
		}
		if !cur.Found {
			return Registered{}, storage.ErrRepositoryNotFound
		}
		return Registered{Repository: cur.Repo, Receipt: rc}, nil
	}
	row := began.Row
	if r.copy {
		// The identity of a copy is chosen when the row is inserted: a retry of
		// the key reads it back from the row.
		if rid, perr := id.Parse(row.TargetID); perr == nil {
			r.rid = rid
		}
	}
	barrier := s.cfg.Coordinator.Enter(ids...)
	defer barrier.Leave()
	cause := func(err error) error {
		ost := newOpStore[registerState](cat, Foreground, s.cfg.Clock, row.OperationID)
		_ = ost.Fail(ost.Cleanup(), &registerState{RepositoryID: r.rid.String()}, journal.ByRun, err)
		return err
	}
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		return Registered{}, cause(fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err))
	}
	r.fs = barrier.Lifecycle(s.cfg.Lifecycle)
	ost := newOpStore[registerState](cat, Foreground, s.cfg.Clock, row.OperationID)
	if err := journal.Run(dl, ost, s.registerSteps(Foreground, r, row)); err != nil {
		return Registered{}, err
	}
	done, err := cat.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Registered{}, err
	}
	cur, err := cat.Repository(nil, dl, r.rid)
	if err != nil {
		return Registered{}, err
	}
	s.log.Info("repository registered", "kind", r.kind, "repository_id", r.rid.String())
	return Registered{Repository: cur.Repo, Receipt: receiptOf(done.Row, false)}, nil
}

// registerFacts is the evidence of an open or copy row at recovery.
type registerFacts struct {
	RowFound, PathEqual bool
	MarkerValid         bool
	MarkerOf            bool // the marker names the registered identity
}

// decideRegister is the `open_repository` and `register_repository_copy` rows
// of the startup decision table: the row, the marker and the path agree:
// completed; no row: the private state and (for a copy) the identity are rolled
// back; a row whose disk identity does not match: refused.
func decideRegister(f registerFacts) journal.Evidence {
	switch {
	case f.RowFound && f.PathEqual && f.MarkerValid && f.MarkerOf:
		return journal.Evidence{Verdict: journal.Finished, Reason: "the row, the marker and the path agree"}
	case f.RowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the row is there but the disk identity is not this repository's"}
	}
	return journal.Evidence{Verdict: journal.RollBack, Reason: "no row: the registration is rolled back"}
}

func (s *Service) recoverRegister(isCopy bool) Recoverer {
	return func(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error {
		var p registerPayload
		if err := json.Unmarshal(row.Payload, &p); err != nil {
			return fmt.Errorf("%w: decode %s payload: %w", ErrLifecycleRecoveryRequired, row.Kind, err)
		}
		rid, err := id.Parse(row.TargetID)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
		}
		prev := rid
		var st registerState
		if json.Unmarshal(row.State, &st) == nil && st.PreviousID != "" {
			if v, perr := id.Parse(st.PreviousID); perr == nil {
				prev = v
			}
		}
		took, err := s.claimTarget(lease, access.KindRepository, p.Path)
		if err != nil {
			return err
		}
		ids := []id.ID{rid}
		if isCopy {
			ids = append(ids, prev)
		}
		barrier := s.cfg.Coordinator.Enter(ids...)
		defer barrier.Leave()
		if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
			return fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
		}
		r := &registration{kind: row.Kind, copy: isCopy, rid: rid, prev: prev, p: p, fs: barrier.Lifecycle(s.cfg.Lifecycle), event: repofs.EventOpen, lease: lease, recClaimed: took}
		if isCopy {
			r.event = repofs.EventRegisterCopy
		}
		ost := newOpStore[registerState](s.cfg.Catalog, lane, s.cfg.Clock, row.OperationID)
		err = journal.Recover(dl, ost, s.registerSteps(lane, r, row), func(journal.Row[registerState]) journal.Evidence {
			cur, verr := s.cfg.Catalog.Repository(nil, dl, rid)
			if verr != nil {
				return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
			}
			rd := r.fs.ReadRepoMarker(p.Path)
			return decideRegister(registerFacts{
				RowFound: cur.Found, PathEqual: cur.Found && cur.Repo.Path == p.Path,
				MarkerValid: rd.State == repofs.MarkerValid, MarkerOf: rd.State == repofs.MarkerValid && rd.Marker.ID() == rid,
			})
		})
		if errors.Is(err, journal.ErrCannotDecide) {
			return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
		}
		return err
	}
}
