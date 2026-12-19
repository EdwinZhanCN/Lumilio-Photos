package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// AdoptSpec is the explicit adoption command. ExpectedRepositoryID is the
// identity the administrator reviewed; the consent's token and acknowledged
// risks bind the command to that review exactly as a create does, and the token
// is always required (legacy: setup_primary.go:285; DESIGN 11).
type AdoptSpec struct {
	ExpectedRepositoryID string
	Consent              storageops.Consent
}

// Adopted is the adopted Primary Repository, the risks the administrator
// acknowledged, the recovery receipt the adoption wrote (nil when the tree
// carried no private state) and the layout directories the adoption added.
type Adopted struct {
	Repository     store.Repo
	Acknowledged   []policy.Risk
	ReceiptID      string
	Receipt        *repofs.Receipt
	LayoutRepaired []string
	Replayed       bool
}

type adoptPayload struct {
	Path              string   `json:"path"`
	StorageLocationID string   `json:"storage_location_id"`
	RepositoryID      string   `json:"repository_id"`
	OwnerID           *int64   `json:"owner_id,omitempty"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty"`
	// LayoutRepair is what the repair adds, from the review: part of the hash
	// the Idempotency-Key is checked by, so a retry after the repair (whose
	// review has nothing missing) is a reused key (legacy: setup_primary.go
	// :243-250,309; lifecycle_operation.go:284-286; INV-47).
	LayoutRepair []string `json:"layout_repair,omitempty"`
}

// adoptState is the rollback data of an adoption: the plan of the private
// state's preservation and what the first step made.
type adoptState struct {
	RepositoryID string       `json:"repository_id"`
	Planned      bool         `json:"planned,omitempty"`
	Plan         *repofs.Plan `json:"preservation,omitempty"`
	Claimed      bool         `json:"claimed,omitempty"`
	Case         string       `json:"path_case,omitempty"`
	Norm         string       `json:"path_normalization,omitempty"`
	// InboxCreated: `inbox/` was missing when the plan was made, so the repair
	// creates it and the undo removes it again while it is empty (DESIGN 11,
	// amendment 455).
	InboxCreated bool `json:"inbox_created,omitempty"`
	// ReceiptID and LayoutRepaired are what the completed row answers.
	ReceiptID      string   `json:"receipt_id,omitempty"`
	LayoutRepaired []string `json:"layout_repaired,omitempty"`
}

// adoptResult is the `result` of the completed row.
type adoptResult struct {
	RepositoryID      string   `json:"repository_id"`
	ReceiptID         string   `json:"receipt_id,omitempty"`
	LayoutRepaired    []string `json:"layout_repaired,omitempty"`
	InitialScanQueued bool     `json:"initial_scan_queued"`
}

// Result is the `result` of the completed row.
//
// TODO(port): the old adoption queued the Repository's initial scan after the
// journal completed and recorded `initial_scan_queued`. The scan queue is
// `scan-svc`'s (a later batch); the flag stays false, as the old row's did
// until the retry loop queued it, and `PendingInitialScans` lists the row for
// that loop.
func (s *adoptState) Result() json.RawMessage {
	b, _ := json.Marshal(adoptResult{RepositoryID: s.RepositoryID, ReceiptID: s.ReceiptID, LayoutRepaired: s.LayoutRepaired})
	return b
}

// adoption is one adoption's inputs, shared by the command and its recovery.
type adoption struct {
	rid   id.ID
	p     adoptPayload
	fs    repofs.LifecycleFS // bound to the barrier that lists rid
	lease *access.Lease
	// actor and requestID are the journal row's, which the receipt records.
	actor, requestID string
	// recClaimed says the recovery running the steps took the target's runtime
	// lock itself: the undo gives it back (amendment 144).
	recClaimed bool
	// pre is the command's own check of the target, made after the journal
	// began (legacy: failPrepared); nil in a recovery, whose Plan is done.
	pre func(dl wait.Deadline) error
}

// repoOf is the Repository an adoption's barrier-bound calls work on: they do
// no cutover check, so its Cutover stays zero (DESIGN 11, amendment 530).
func (s *Service) repoOf(a *adoption, rules repofs.VolumeRules) repofs.Repo {
	loc, _ := id.Parse(a.p.StorageLocationID)
	return repofs.Repo{ID: a.rid, Location: loc, Dir: a.p.Path, Rules: rules}
}

// AdoptPrimary registers the compatible Repository already at <default>/primary
// as this catalog's Primary Repository (legacy: setup_primary.go
// AdoptPrimaryRepository; INV-03). The marker and the originals are not written;
// the private state is preserved by class under an adopt receipt, a missing
// layout is completed with empty directories only, and the registration is
// journaled so a crash at any point rolls back to the tree the user had.
func (s *Service) AdoptPrimary(dl wait.Deadline, req storageops.Request, spec AdoptSpec) (Adopted, error) {
	cat := s.cfg.Catalog
	target, err := s.cfg.Storage.AssessPrimary(dl)
	if err != nil {
		return Adopted{}, err
	}
	rv := s.review(nil, dl, target, false)
	consent := spec.Consent
	consent.TokenRequired = true
	acknowledged, err := s.cfg.Storage.AdmitTarget(dl, req, storage.KindAdoptPrimaryRepository, consent, target)
	if err != nil {
		return Adopted{}, err
	}
	expected := strings.TrimSpace(spec.ExpectedRepositoryID)
	if expected == "" || rv.Existing == nil || !strings.EqualFold(expected, rv.Existing.RepositoryID) {
		return Adopted{}, fmt.Errorf("%w: the Repository identity at the target is not the one reviewed", ErrAssessmentStale)
	}
	rid, err := id.Parse(rv.Existing.RepositoryID)
	if err != nil {
		return Adopted{}, fmt.Errorf("invalid repository identity: %w", err)
	}
	var ownerID *int64
	if hu, err := cat.HostOwner(nil, dl); err != nil {
		return Adopted{}, err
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
	payload := adoptPayload{
		Path: target.Path, StorageLocationID: target.Location.String(), RepositoryID: rid.String(),
		OwnerID: ownerID, AcknowledgedRisks: codes, LayoutRepair: rv.LayoutMissing,
	}
	lease, err := s.acquire(dl, access.Spec{Location: target.Location, Paths: []string{strings.ToLower(target.Path)}, Repositories: []id.ID{rid}})
	if err != nil {
		return Adopted{}, err
	}
	defer lease.Release()
	pj, err := json.Marshal(payload)
	if err != nil {
		return Adopted{}, err
	}
	sj, err := json.Marshal(&adoptState{RepositoryID: rid.String()})
	if err != nil {
		return Adopted{}, err
	}
	// The journal comes before the state checks so a replay of a completed
	// adoption answers from its result even though the target is now
	// registered; a refused first attempt records its cause under the same
	// request id and replays that refusal.
	began, err := s.begin(dl, req, storage.KindAdoptPrimaryRepository, pj, sj, rid.String())
	if err != nil {
		return Adopted{}, err
	}
	if began.Replay {
		if err := s.answer(dl, storageops.Foreground, lease, began.Row); err != nil {
			return Adopted{}, err
		}
		return s.replayed(dl, began.Row, acknowledged)
	}
	row := began.Row
	barrier := s.cfg.Coordinator.Enter(rid)
	defer barrier.Leave()
	ost := newOpStore[adoptState](cat, storageops.Foreground, s.cfg.Clock, row.OperationID)
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		cause := fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
		_ = ost.Fail(ost.Cleanup(), &adoptState{RepositoryID: rid.String()}, journal.ByRun, cause)
		return Adopted{}, cause
	}
	a := &adoption{rid: rid, p: payload, fs: barrier.Lifecycle(s.cfg.Lifecycle), lease: lease, actor: row.Actor, requestID: row.RequestID, pre: s.adoptChecks(rv, rid, target.Path)}
	if err := journal.Run(dl, ost, s.adoptSteps(storageops.Foreground, a)); err != nil {
		return Adopted{}, err
	}
	cur, err := cat.Repository(nil, dl, rid)
	if err != nil {
		return Adopted{}, err
	}
	done, err := cat.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Adopted{}, err
	}
	out := Adopted{Repository: cur.Repo, Acknowledged: acknowledged, LayoutRepaired: rv.LayoutMissing}
	var res adoptResult
	if json.Unmarshal(done.Row.Result, &res) == nil {
		out.ReceiptID = res.ReceiptID
	}
	if out.ReceiptID != "" {
		out.Receipt = s.readReceipt(a.fs, cur.Repo, out.ReceiptID)
	}
	s.log.Info("primary repository adopted", "repository_id", rid.String(), "recovery_receipt_id", out.ReceiptID, "layout_repaired", rv.LayoutMissing)
	return out, nil
}

// adoptChecks are the checks the old command made after its journal began: the
// target must still be adoptable on the facts the command sampled, no Primary
// exists, the identity is not registered elsewhere, and the layout repair has
// nothing to replace.
func (s *Service) adoptChecks(rv Review, rid id.ID, path string) func(dl wait.Deadline) error {
	cat := s.cfg.Catalog
	return func(dl wait.Deadline) error {
		if !setup.Adoptable(rv.State) {
			if rv.State == setup.PrimaryRegistered && rv.Existing != nil && rv.Existing.RegisteredPath != "" {
				return &storageops.RepositoryConflict{RepositoryID: rid.String(), RegisteredPath: rv.Existing.RegisteredPath,
					Actions: s.conflictActions(store.Repo{Repository: storage.Repository{ID: rid, Path: rv.Existing.RegisteredPath}})}
			}
			return fmt.Errorf("%w: target is %s", ErrNotAdoptable, rv.State)
		}
		if prim, err := cat.PrimaryRepository(nil, dl); err != nil {
			return err
		} else if prim.Found {
			return storage.ErrPrimaryRepositoryExists
		}
		if reg, err := cat.Repository(nil, dl, rid); err != nil {
			return err
		} else if reg.Found {
			return &storageops.RepositoryConflict{RepositoryID: rid.String(), RegisteredPath: reg.Repo.Path, Actions: s.conflictActions(reg.Repo)}
		}
		return s.layoutObstruction(path)
	}
}

// layoutObstruction refuses a repair that would need to replace or read through
// something that is not the expected directory. Missing directories are what the
// repair adds; anything else blocks it (legacy: layoutRepairObstruction).
func (s *Service) layoutObstruction(path string) error {
	rep, err := s.cfg.Lifecycle.Validate(path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLayoutObstructed, err)
	}
	if !rep.Repairable() {
		return fmt.Errorf("%w: %s", ErrLayoutObstructed, strings.Join(append(append([]string(nil), rep.WrongKind...), rep.Inaccessible...), "; "))
	}
	return nil
}

// adoptSteps is the step list of an adoption: the private state preserved and
// the layout completed (undone by the rollback of the preservation), then the
// catalog row, the roll-forward point.
func (s *Service) adoptSteps(lane storageops.Lane, a *adoption) []journal.Step[adoptState] {
	cat := s.cfg.Catalog
	return []journal.Step[adoptState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(dl wait.Deadline, st *adoptState) error {
				if st.Planned {
					return nil
				}
				if a.pre != nil {
					if err := a.pre(dl); err != nil {
						return err
					}
				}
				rd := a.fs.ReadRepoMarker(a.p.Path)
				if rd.State != repofs.MarkerValid || rd.Marker.ID() != a.rid {
					return fmt.Errorf("%w: the marker at the target is not the one reviewed", storageops.ErrRepositoryIDMismatch)
				}
				rules, err := a.fs.QualifyVolume(a.p.Path)
				if err != nil {
					return err
				}
				st.Case, st.Norm = string(rules.Case), string(rules.Norm)
				rep, err := a.fs.Validate(a.p.Path)
				if err != nil {
					return fmt.Errorf("%w: %w", ErrLayoutObstructed, err)
				}
				st.InboxCreated = slices.Contains(rep.Missing, repofs.Inbox)
				plan, err := a.fs.PlanPreservation(s.repoOf(a, rules), repofs.PlanInput{
					Event: repofs.EventAdopt, Actor: a.actor, RequestID: a.requestID,
					SourceRepositoryID: a.rid, RepositoryID: a.rid, Now: s.cfg.Clock.Now(),
				})
				if err != nil {
					return err
				}
				st.Plan, st.Planned, st.ReceiptID, st.LayoutRepaired = &plan, true, plan.ReceiptID(), a.p.LayoutRepair
				return nil
			},
			Do: func(dl wait.Deadline, st *adoptState) error {
				if a.lease != nil {
					claimed, err := s.cfg.Coordinator.Claim(a.lease, access.KindRepository, a.p.Path)
					if err != nil {
						return fmt.Errorf("%w: %w", storageops.ErrOwnershipUnavailable, err)
					}
					st.Claimed = claimed.Took()
				}
				rules := repofs.VolumeRules{Case: repofs.CaseMode(st.Case), Norm: repofs.Normalization(st.Norm)}
				if err := a.fs.ApplyPreservation(s.repoOf(a, rules), *st.Plan); err != nil {
					return err
				}
				if err := a.fs.Init(a.p.Path); err != nil {
					return fmt.Errorf("%w: %w", ErrLayoutObstructed, err)
				}
				return nil
			},
			Undo: func(dl wait.Deadline, st *adoptState) error {
				if !st.Planned {
					return nil
				}
				if cur, err := cat.Repository(nil, dl, a.rid); err != nil {
					return err
				} else if cur.Found {
					return nil // registered: the tree is not ours to undo
				}
				rules := repofs.VolumeRules{Case: repofs.CaseMode(st.Case), Norm: repofs.Normalization(st.Norm)}
				var errs []error
				if st.Plan != nil {
					errs = append(errs, a.fs.RollbackPreservation(s.repoOf(a, rules), *st.Plan))
				}
				if st.InboxCreated {
					errs = append(errs, a.fs.RemoveEmptyInbox(a.p.Path))
				}
				if (st.Claimed || a.recClaimed) && a.lease != nil {
					_, rerr := s.cfg.Coordinator.Release(a.lease, access.KindRepository, a.p.Path)
					errs = append(errs, rerr)
				}
				return errors.Join(errs...)
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, st *adoptState) error {
				rd := a.fs.ReadRepoMarker(a.p.Path)
				if rd.State != repofs.MarkerValid || rd.Marker.ID() != a.rid {
					return fmt.Errorf("%w: the marker at the target is not this repository's", storageops.ErrRepositoryIDMismatch)
				}
				loc, err := id.Parse(a.p.StorageLocationID)
				if err != nil {
					return err
				}
				np := store.NewRepository{
					ID: a.rid, Name: rd.Marker.Name(), Path: a.p.Path, Config: storageops.ConfigJSON(rd.Marker), Location: loc,
					CreatedAt: rd.Marker.CreatedAt(), // legacy: repo_manager.go:416
					Rules:     storage.VolumeRules{Case: st.Case, Norm: st.Norm},
				}
				if a.p.OwnerID != nil {
					o := owner.UserID(*a.p.OwnerID)
					np.Owner = &o
				}
				_, err = cat.AdoptPrimary(lane, dl, np)
				return err
			},
			Undo: func(wait.Deadline, *adoptState) error { return nil },
		},
	}
}

// adoptFacts is the evidence of an adopt_primary_repository row at recovery.
type adoptFacts struct {
	RowFound, PathEqual bool
	MarkerValid         bool
	MarkerOf            bool // the marker names the adopted identity
}

// decideAdopt is the `adopt_primary_repository` rows of the startup decision
// table (legacy: setup_primary.go:526-556): the row, the marker and the path
// agree: completed; no row: the layout is rolled back, with the marker still
// there; a row whose disk identity is invalid, or no row and a marker that is
// gone or another's: refused.
func decideAdopt(f adoptFacts) journal.Evidence {
	switch {
	case f.RowFound && f.PathEqual && f.MarkerValid && f.MarkerOf:
		return journal.Evidence{Verdict: journal.Finished, Reason: "the row, the marker and the path agree"}
	case f.RowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the adopted repository row exists but the disk identity is invalid"}
	case !f.MarkerValid:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the adopted repository marker is unavailable"}
	case !f.MarkerOf:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the adopted repository path now carries a different identity"}
	}
	return journal.Evidence{Verdict: journal.RollBack, Reason: "no row: the adoption is rolled back"}
}

// recoverAdopt settles an adoption journal row from what disk and catalog show
// now. It runs under the lease of the row's target and, like every kind but
// detach, claims the target path's runtime lock under that lease first.
func (s *Service) recoverAdopt(dl wait.Deadline, lane storageops.Lane, row storage.OperationRow, lease *access.Lease) error {
	var p adoptPayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode adoption payload: %w", storageops.ErrLifecycleRecoveryRequired, err)
	}
	rid, err := id.Parse(p.RepositoryID)
	if err != nil {
		return fmt.Errorf("%w: invalid adoption target ID", storageops.ErrLifecycleRecoveryRequired)
	}
	took, err := s.claimTarget(lease, p.Path)
	if err != nil {
		return err
	}
	barrier := s.cfg.Coordinator.Enter(rid)
	defer barrier.Leave()
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		return fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
	}
	a := &adoption{rid: rid, p: p, fs: barrier.Lifecycle(s.cfg.Lifecycle), lease: lease, actor: row.Actor, requestID: row.RequestID, recClaimed: took}
	ost := newOpStore[adoptState](s.cfg.Catalog, lane, s.cfg.Clock, row.OperationID)
	err = journal.Recover(dl, ost, s.adoptSteps(lane, a), func(journal.Row[adoptState]) journal.Evidence {
		cur, verr := s.cfg.Catalog.Repository(nil, dl, rid)
		if verr != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
		}
		rd := a.fs.ReadRepoMarker(p.Path)
		return decideAdopt(adoptFacts{
			RowFound: cur.Found, PathEqual: cur.Found && cur.Repo.Path == p.Path,
			MarkerValid: rd.State == repofs.MarkerValid, MarkerOf: rd.State == repofs.MarkerValid && rd.Marker.ID() == rid,
		})
	})
	if errors.Is(err, journal.ErrCannotDecide) {
		return fmt.Errorf("%w: %w", storageops.ErrLifecycleRecoveryRequired, err)
	}
	return err
}

// replayed answers a retry of a completed adoption from its result (legacy: the
// replay branch of AdoptPrimaryRepository).
func (s *Service) replayed(dl wait.Deadline, row storage.OperationRow, acknowledged []policy.Risk) (Adopted, error) {
	again, err := s.cfg.Catalog.OperationByID(nil, dl, row.OperationID)
	if err != nil {
		return Adopted{}, err
	}
	if !again.Found || len(again.Row.Result) == 0 {
		return Adopted{}, fmt.Errorf("%w: completed adoption has no result", storageops.ErrLifecycleRecoveryRequired)
	}
	var res adoptResult
	if err := json.Unmarshal(again.Row.Result, &res); err != nil {
		return Adopted{}, fmt.Errorf("decode completed adoption result: %w", err)
	}
	rid, err := id.Parse(res.RepositoryID)
	if err != nil {
		return Adopted{}, fmt.Errorf("decode completed adoption result: %w", err)
	}
	cur, err := s.cfg.Catalog.Repository(nil, dl, rid)
	if err != nil {
		return Adopted{}, fmt.Errorf("load adopted repository: %w", err)
	}
	if !cur.Found {
		return Adopted{}, storage.ErrRepositoryNotFound
	}
	out := Adopted{Repository: cur.Repo, Acknowledged: acknowledged, ReceiptID: res.ReceiptID, LayoutRepaired: res.LayoutRepaired, Replayed: true}
	if res.ReceiptID != "" {
		barrier := s.cfg.Coordinator.Enter(rid)
		defer barrier.Leave()
		if barrier.Drain(dl.Within(wait.BarrierDrain)) == nil {
			out.Receipt = s.readReceipt(barrier.Lifecycle(s.cfg.Lifecycle), cur.Repo, res.ReceiptID)
		}
	}
	return out, nil
}

// readReceipt reads a recovery receipt of the adopted tree, or nil when it is
// not there or cannot be read (legacy: readRecoveryReceiptFile). fs is
// barrier-bound, so the Repo's Cutover stays zero (DESIGN 11, amendment 530).
func (s *Service) readReceipt(fs repofs.LifecycleFS, r store.Repo, receiptID string) *repofs.Receipt {
	repo := repofs.Repo{
		ID: r.ID, Location: r.Location, Dir: r.Path,
		Rules: repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)},
	}
	receipts, _, err := fs.ListReceipts(repo)
	if err != nil {
		return nil
	}
	for i := range receipts {
		if receipts[i].ReceiptID == receiptID {
			return &receipts[i]
		}
	}
	return nil
}
