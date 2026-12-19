package ops

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// DeleteResult is what one Delete moved into the Repository trash.
type DeleteResult struct {
	Operation    string
	Assets       int
	Files        int
	Bytes        int64
	Repositories []id.ID
}

// Delete moves every present file of the selected Assets into its Repository's
// trash (legacy: assets.Service.DeleteAssets, the one function `POST
// /assets/trash`, `DELETE /assets/{id}` and a duplicate merge call). The
// selection is authorized first, each Asset in its owner's scope.
func (s *Service) Delete(dl wait.Deadline, who trash.Caller, ids []id.ID, requestID string) (DeleteResult, error) {
	sel, err := s.Authorize(dl, who, ids)
	if err != nil {
		return DeleteResult{}, err
	}
	return s.DeleteSelected(dl, Foreground, sel, MetaOf(who, requestID))
}

// DeleteSelected is the Delete of an authorized selection (legacy:
// trash.Service.Delete). It refuses the whole request, moving nothing, when a
// Repository is not reachable, a file's stat tuple differs from the catalog's
// or an Asset has no file to move (INV-26: `trash.DecideDelete` and the
// preflight). The steps are a journal (DESIGN 6.8): the moves, then the commit
// that completes it; a move that fails part-way is rolled back, and a file that
// cannot go back stays in the trash and is committed trashed.
func (s *Service) DeleteSelected(dl wait.Deadline, l Lane, sel Selected, m Meta) (DeleteResult, error) {
	var res DeleteResult
	sel = sel.ordered()
	if len(sel.IDs) == 0 {
		return res, nil
	}
	leave, err := s.claims.Enter()
	if err != nil {
		return res, err
	}
	defer leave()
	releaseAssets, err := s.claims.Claim(assetKeys(sel.IDs)...)
	if err != nil {
		return res, err
	}
	defer releaseAssets()
	facts, err := s.deleteFacts(dl, sel)
	if err != nil {
		return res, err
	}
	now := s.cfg.Clock.Now().UTC()
	plan, err := trash.DecideDelete(trash.DeleteFacts{Assets: facts, DeletedAt: now, NewID: s.cfg.IDs.New})
	if err != nil {
		return res, err
	}
	if plan.Empty() {
		// Already in the trash: deleting it again changes nothing.
		return res, nil
	}
	// The entries and the new trash records are claimed before the first sidecar
	// is written, so recovery and the trash rebuild leave them alone.
	releaseEntries, err := s.claims.Claim(plan.Keys...)
	if err != nil {
		return res, err
	}
	defer releaseEntries()
	repos, err := s.preflightDelete(dl, facts, &plan)
	if err != nil {
		return res, err
	}
	row, err := s.cfg.Catalog.BeginDelete(l, dl, actorOf(m), plan)
	if err != nil {
		return res, s.beginFailure(err)
	}
	run := &deleteRun{row: row, plan: plan, repos: repos, actor: m.Actor}
	st := &deleteStore{s: s, l: l, run: run}
	if err := journal.Run(dl, st, s.deleteSteps()); err != nil {
		return res, deleteFailure(run, err)
	}
	res.Operation = row.OperationID
	res.Assets, res.Files, res.Repositories = len(plan.AssetIDs), len(plan.Moves), plan.Repositories
	for _, mv := range plan.Moves {
		res.Bytes += mv.Size
	}
	return res, nil
}

// beginFailure is the answer of a refused begin: a running journal names an
// entry (busy, and the maintenance loop recovers it now: amendment 051), an Asset
// purged since the View is a missing one.
func (s *Service) beginFailure(err error) error {
	switch {
	case errors.Is(err, trash.ErrJournalRunning):
		s.wake.Notify()
		return err
	case errors.Is(err, trash.ErrAssetGone):
		// TODO(port): the machine refuses `asset-gone` and the design names no
		// answer; an Asset purged between the View and the journal is answered
		// as a missing one (asset/missing), the nearest of the old reasons.
		return &trash.Rejection{Reason: trash.ReasonAssetMissing, Cause: err}
	}
	// TODO(port): a request id a journal row already has (E1 x prepared,
	// UNIQUE(request_id)) is answered as the old one answered it, the plain
	// error of the insert (500); the design decides no replay for the trash
	// journals (trash-assets-operation, restore-assets-operation R1).
	return fmt.Errorf("journal: %w", err)
}

// preflightDelete is the read-only half of a Delete before the journal: every
// Repository of the plan opens, every file is still the file its entry recorded
// (a regular file with the stat tuple), and each move carries the content
// identity its record will state.
func (s *Service) preflightDelete(dl wait.Deadline, facts []trash.AssetFacts, plan *trash.DeletePlan) (map[id.ID]repofs.Repo, error) {
	repos, err := s.openAll(dl, plan.Repositories)
	if err != nil {
		return nil, err
	}
	recorded := map[id.ID]asset.Stat{}
	for _, a := range facts {
		for _, e := range a.Entries {
			recorded[e.Entry] = e.Stat
		}
	}
	contents := make([]id.ID, 0, len(plan.Moves))
	for _, mv := range plan.Moves {
		contents = append(contents, mv.ContentID)
	}
	identity, err := s.cfg.Catalog.Content(nil, dl, contents)
	if err != nil {
		return nil, fmt.Errorf("read content identity: %w", err)
	}
	for i, mv := range plan.Moves {
		reject := func(err error) error {
			return &trash.Rejection{Reason: trash.ReasonMoveFailed, Asset: mv.AssetID, Repository: mv.RepositoryID, Path: mv.Path, Cause: err}
		}
		src, err := repofs.ParseMedia(mv.Path)
		if err != nil {
			return nil, reject(err)
		}
		if _, err := repofs.TrashFilePath(mv.TrashID, mv.Name()); err != nil {
			return nil, reject(err)
		}
		e, lerr := s.cfg.Scan.Lstat(repos[mv.RepositoryID], src)
		obs := trash.Observed{Regular: e.Kind == repofs.KindFile, Stat: asset.Stat{Size: e.Size, MtimeNS: e.MtimeNs, CtimeNS: e.CtimeNs, FileID: e.FileID}}
		if err := trash.DecideStat(mv, recorded[mv.EntryID], obs, lerr); err != nil {
			return nil, err
		}
		c, ok := identity[mv.ContentID]
		if !ok {
			return nil, fmt.Errorf("read content identity of %s: no content %s", mv.Path, mv.ContentID)
		}
		plan.Moves[i].HashAlgorithm, plan.Moves[i].ContentHash = c.Algorithm, c.Hash
	}
	return repos, nil
}

// movedFile is a file in the trash and what its move saw of it, which the Undo
// compares before it acts (amendment 052).
type movedFile struct {
	move     trash.TrashMove
	identity repofs.FileIdentity
}

// moveFailure is the move that failed and why; it is the error of the step.
type moveFailure struct {
	move trash.TrashMove
	err  error
}

func (f *moveFailure) Error() string { return f.err.Error() }
func (f *moveFailure) Unwrap() error { return f.err }

// deleteRun is the state of one Delete's step list.
type deleteRun struct {
	row   trash.OperationRow
	plan  trash.DeletePlan
	repos map[id.ID]repofs.Repo
	actor string
	moved []movedFile
	// everMoved counts the moves that succeeded, which the rollback empties moved of.
	everMoved int
	// kept are the moves the rollback could not put back: they stay in the
	// trash and are committed trashed with the failure (E4).
	kept []trash.TrashMove
	// cleanupRefused is the Repository's refusal of the failed move's cleanup
	// (F4): the rollback stops before it starts (E14).
	cleanupRefused error
}

func (s *Service) deleteSteps() []journal.Step[deleteRun] {
	return []journal.Step[deleteRun]{{
		// E2 for every move, then E6: the journal moves to filesystem_applied.
		Name: trash.PhaseFilesystemApplied,
		Do:   s.moveAllToTrash,
		Undo: s.rollbackTrash,
	}}
}

// moveAllToTrash is the file half of a Delete (legacy: the loop of Delete over
// moveToTrash). A move that fails is recorded as the failure and the step ends.
func (s *Service) moveAllToTrash(_ wait.Deadline, r *deleteRun) error {
	for _, mv := range r.plan.Moves[len(r.moved):] {
		h := r.repos[mv.RepositoryID]
		ident, refused, err := s.moveToTrash(h, mv, r.plan.DeletedAt, r.actor)
		if err != nil {
			r.cleanupRefused = refused
			return &moveFailure{move: mv, err: err}
		}
		r.moved = append(r.moved, movedFile{move: mv, identity: ident})
		r.everMoved++
	}
	return nil
}

// moveToTrash writes the file's info record and then moves the file into a
// fresh trash directory of its own. A move that fails leaves no record
// (trash-record-on-disk F1, F2, F4), unless the Repository refused the
// cleanup's removal: that refusal is returned as refused, the record stays for
// recovery (F4, E14; amendment 040), and any other removal error is ignored
// (legacy: storage/trash/delete.go:258-263).
func (s *Service) moveToTrash(h repofs.Repo, m trash.TrashMove, deletedAt time.Time, actor string) (ident repofs.FileIdentity, refused, err error) {
	src, err := repofs.ParseMedia(m.Path)
	if err != nil {
		return repofs.FileIdentity{}, nil, err
	}
	dst, err := repofs.TrashFilePath(m.TrashID, m.Name())
	if err != nil {
		return repofs.FileIdentity{}, nil, err
	}
	if err := s.cfg.Trash.MakeTrashDir(h, m.TrashID); err != nil {
		return repofs.FileIdentity{}, nil, err
	}
	rec := repofs.TrashRecord{
		TrashID: m.TrashID, RepositoryID: m.RepositoryID, OriginalPath: m.Path, AssetID: m.AssetID,
		HashAlgorithm: m.HashAlgorithm, ContentHash: m.ContentHash, Size: m.Size, MtimeNs: m.MtimeNS,
		DeletedAt: deletedAt, Actor: actor,
	}
	if err := s.cfg.Trash.WriteInfo(h, rec); err != nil {
		return repofs.FileIdentity{}, s.cleanupFailedMove(h, m), err
	}
	ident, err = s.cfg.Trash.MoveNoReplace(h, src, dst)
	if err != nil {
		// F4: the stage is undone; a failure here leaves the record for the
		// rebuild's `trash file missing` skip and the recovery's removal.
		return repofs.FileIdentity{}, s.cleanupFailedMove(h, m), err
	}
	return ident, nil, nil
}

// cleanupFailedMove is F4: the record of a move that failed is removed. It
// answers the removal's error only when the Repository refused it (E14); any
// other removal error is ignored, as the old removals were.
func (s *Service) cleanupFailedMove(h repofs.Repo, m trash.TrashMove) error {
	err := s.cfg.Trash.RemoveRecord(h, m.TrashID)
	if err == nil {
		return nil
	}
	if admissionRefusal(err) {
		return err
	}
	s.log.Warn("trash record of a failed move not removed", "path", m.Path, "error", err)
	return nil
}

// rollbackTrash puts the moved files back, newest first (legacy: rollbackTrash;
// trash-assets-operation E3, E4, E14). A file whose original path was retaken
// (or that is no longer the file the move took) stays in the trash and is
// kept; a refusal of the Repository itself (admission, barrier, offline) stops
// the rollback: the journal stays running and recovery decides from the disk
// (E14). A refused cleanup of the failed move (F4) is such a refusal, and the
// rollback does not start. The removal of a record after its file went back
// stops the rollback only on a refusal; any other removal error is ignored
// (trash-record-on-disk F8; legacy: storage/trash/delete.go:295-302).
func (s *Service) rollbackTrash(_ wait.Deadline, r *deleteRun) error {
	if r.cleanupRefused != nil {
		return r.cleanupRefused
	}
	r.kept = nil
	for i := len(r.moved) - 1; i >= 0; i-- {
		mf := r.moved[i]
		h := r.repos[mf.move.RepositoryID]
		src, err := repofs.ParseMedia(mf.move.Path)
		if err != nil {
			continue
		}
		dst, err := repofs.TrashFilePath(mf.move.TrashID, mf.move.Name())
		if err != nil {
			continue
		}
		switch err := s.cfg.Trash.MoveBack(h, dst, src, mf.identity); {
		case err == nil, errors.Is(err, fs.ErrNotExist):
			if err := s.cfg.Trash.RemoveRecord(h, mf.move.TrashID); err != nil {
				if admissionRefusal(err) {
					return err
				}
				s.log.Warn("trash record of a file put back not removed", "path", mf.move.Path, "error", err)
			}
		case errors.Is(err, repofs.ErrDestinationExists), errors.Is(err, repofs.ErrIdentityChanged):
			s.log.Warn("trashed file could not be put back; it stays in the trash", "path", mf.move.Path, "error", err)
			r.kept = append(r.kept, mf.move)
		default:
			return err
		}
		r.moved = r.moved[:i]
	}
	return nil
}

// admissionRefusal is an error of a handle that could not be opened at all.
func admissionRefusal(err error) bool {
	return errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrStopped) || errors.Is(err, repofs.ErrOffline) ||
		errors.Is(err, repofs.ErrMarkerIdentity)
}

// deleteFailure is the answer of a Delete whose step list failed: a move that
// failed is a Rejection `move_failed` (a handle that could not be opened for
// the window is the raw error, as the old Delete answered it); anything else
// (a commit that did not go through) is the error itself, the journal left
// running for recovery.
func deleteFailure(r *deleteRun, err error) error {
	var mf *moveFailure
	if !errors.As(err, &mf) {
		return err
	}
	if r.everMoved == 0 && admissionRefusal(mf.err) && !errors.Is(err, journal.ErrUndoFailed) {
		return mf.err
	}
	return &trash.Rejection{Reason: trash.ReasonMoveFailed, Asset: mf.move.AssetID, Repository: mf.move.RepositoryID, Path: mf.move.Path, Cause: mf.err}
}

// ---- the journal.Store of a Delete ----

// deleteStore is the row of a Delete: trash_operations, each write one
// transaction of trash/store.Operations (DESIGN 6.8; trash-assets-operation).
type deleteStore struct {
	s   *Service
	l   Lane
	run *deleteRun
}

var _ journal.Store[deleteRun] = (*deleteStore)(nil)

func (d *deleteStore) Initial() string { return trash.PhasePrepared }

func (d *deleteStore) Cleanup() wait.Deadline { return wait.Cleanup.Start(d.s.cfg.Clock) }

func (d *deleteStore) Load(wait.Deadline) (journal.Row[deleteRun], error) {
	return journal.Row[deleteRun]{Phase: trash.PhasePrepared, State: d.run, Status: journal.Running}, nil
}

// Save writes nothing: the moves are in the begin insert (6.8), and the Undo
// reads the identity of what it moved from the run.
func (d *deleteStore) Save(wait.Deadline, *deleteRun) error { return nil }

// Advance is E6.
func (d *deleteStore) Advance(dl wait.Deadline, _ string, r *deleteRun) error {
	return d.s.cfg.Catalog.Advance(d.l, dl, r.row.OperationID)
}

// Complete is E7: the commit, in one transaction with the completion.
func (d *deleteStore) Complete(dl wait.Deadline, r *deleteRun, by journal.By) error {
	_, err := d.s.cfg.Catalog.CommitTrash(d.l, dl, store.CommitTrashIn{
		OperationID: r.row.OperationID, By: trash.ByRun, Moves: d.s.trashedMoves(r.repos, r.plan.Moves), DeletedAt: r.plan.DeletedAt,
		RetentionDays: d.s.cfg.RetentionDays,
	})
	return err
}

// Fail is E3, E4 or E5: the journal is rolled back, and the files the rollback
// could not put back are committed trashed in the same transaction.
func (d *deleteStore) Fail(dl wait.Deadline, r *deleteRun, _ journal.By, cause error) error {
	in := store.FailDeleteIn{OperationID: r.row.OperationID, DeletedAt: r.plan.DeletedAt, RetentionDays: d.s.cfg.RetentionDays,
		Stage: "filesystem", Cause: cause}
	var mf *moveFailure
	switch {
	case len(r.kept) > 0:
		in.Failure, in.Kept = trash.SomeKept, d.s.trashedMoves(r.repos, r.kept)
	case errors.As(cause, &mf) && admissionRefusal(mf.err) && r.everMoved == 0:
		in.Failure = trash.RepositoryUnavailable
	default:
		in.Failure = trash.AllRestored
	}
	_, err := d.s.cfg.Catalog.FailDelete(d.l, dl, in)
	return err
}

// UndoFailed is E14: the row stays running at its last phase; recovery decides.
func (d *deleteStore) UndoFailed(wait.Deadline, string, *deleteRun, journal.By, error) error {
	return nil
}

// trashedMoves adds the comparison keys of each original path under its
// Repository's volume rules (a store cannot hold the rules).
func (s *Service) trashedMoves(repos map[id.ID]repofs.Repo, moves []trash.TrashMove) []store.TrashedMove {
	out := make([]store.TrashedMove, 0, len(moves))
	for _, m := range moves {
		tm := store.TrashedMove{TrashMove: m}
		if h, ok := repos[m.RepositoryID]; ok {
			if p, err := repofs.ParseMedia(m.Path); err == nil {
				if k, err := h.Rules.Key(p); err == nil {
					tm.PathKey = k
				}
				if k, err := h.Rules.ParentKey(p); err == nil {
					tm.ParentKey = k
				}
			}
		}
		out = append(out, tm)
	}
	return out
}
