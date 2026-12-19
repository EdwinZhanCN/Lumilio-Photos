package ops

import (
	"errors"
	"io/fs"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// Renamed is a file restored beside its original path because that path was
// taken.
type Renamed struct {
	Asset    id.ID
	Original string
	Restored string
}

// RestoreResult is what one Restore moved back.
type RestoreResult struct {
	Operation string
	Files     int
	Renamed   []Renamed
}

// Restore moves every trashed file of the selected Assets back to its original
// path and makes the Assets active again with their metadata (legacy:
// assets.Service.RestoreAssets). The selection is authorized first.
func (s *Service) Restore(dl wait.Deadline, who trash.Caller, ids []id.ID, requestID string) (RestoreResult, error) {
	sel, err := s.Authorize(dl, who, ids)
	if err != nil {
		return RestoreResult{}, err
	}
	return s.RestoreSelected(dl, Foreground, sel, MetaOf(who, requestID))
}

// RestoreSelected is the Restore of an authorized selection (legacy:
// trash.Service.Restore). It never overwrites (INV-28): a taken path gets the
// first free sibling name, which the result reports. It refuses the whole
// request, moving nothing, when a Repository is not reachable or a trashed
// file is gone.
func (s *Service) RestoreSelected(dl wait.Deadline, l Lane, sel Selected, m Meta) (RestoreResult, error) {
	var res RestoreResult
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
	listed, err := s.trashedOf(dl, sel)
	if err != nil {
		return res, err
	}
	trashed := make([]trash.TrashedEntry, 0, len(listed))
	for _, e := range listed {
		trashed = append(trashed, trash.TrashedEntry{Entry: e.Candidate.Entry, Repository: e.Repository, Asset: e.Candidate.Asset, TrashID: e.TrashID, Path: e.Path})
	}
	plan, err := trash.DecideRestore(trash.RestoreFacts{Assets: sel.IDs, Trashed: trashed})
	if err != nil {
		return res, err
	}
	releaseEntries, err := s.claims.Claim(plan.Keys...)
	if err != nil {
		return res, err
	}
	defer releaseEntries()
	// Each chosen target path is claimed too, so two Restores never pick the
	// same free name.
	var targets releases
	defer func() { targets.release() }()
	repos, err := s.openAll(dl, plan.Repositories)
	if err != nil {
		return res, err
	}
	payload := trash.RestorePayload{AssetIDs: sel.IDs}
	for _, e := range plan.Entries {
		mv, err := s.restoreMove(repos[e.Repository], e, &targets)
		if err != nil {
			return res, err
		}
		payload.Moves = append(payload.Moves, mv)
	}
	row, err := s.cfg.Catalog.BeginRestore(l, dl, actorOf(m), payload)
	if err != nil {
		return res, s.beginFailure(err)
	}
	run := &restoreRun{row: row, payload: payload, repos: repos}
	st := &restoreStore{s: s, l: l, run: run}
	if err := journal.Run(dl, st, s.restoreSteps()); err != nil {
		return res, restoreFailure(run, err)
	}
	res.Operation, res.Files = row.OperationID, len(payload.Moves)
	for _, mv := range payload.Moves {
		if mv.Renamed() {
			res.Renamed = append(res.Renamed, Renamed{Asset: mv.AssetID, Original: mv.OriginalPath, Restored: mv.RestoredPath})
		}
	}
	return res, nil
}

// restoreMove checks that the trashed file is still in the trash and picks its
// free name (legacy: the loop of Restore before the journal).
func (s *Service) restoreMove(h repofs.Repo, e trash.TrashedEntry, targets *releases) (trash.RestoreMove, error) {
	mv := trash.RestoreMove{EntryID: e.Entry, RepositoryID: e.Repository, AssetID: e.Asset, TrashID: e.TrashID, OriginalPath: e.Path}
	missing := func(err error) error {
		return &trash.Rejection{Reason: trash.ReasonTrashFileMissing, Asset: e.Asset, Repository: e.Repository, Path: e.Path, Cause: err}
	}
	if _, err := s.cfg.Trash.StatTrashed(h, e.TrashID, mv.Name()); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = errors.New("the trashed file is no longer in the repository trash")
		}
		return mv, missing(err)
	}
	restored, err := trash.RestoreTarget(e.Path, func(candidate string) (bool, error) {
		p, err := repofs.ParseMedia(candidate)
		if err != nil {
			return false, err
		}
		if _, err := s.cfg.Scan.Lstat(h, p); err == nil {
			return true, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		// A name another restore has reserved is taken.
		release, cerr := s.claims.Claim(trash.TargetKey(e.Repository, p.String()))
		if cerr == nil {
			*targets = append(*targets, release)
		}
		return cerr != nil, nil
	})
	if err != nil {
		return mv, &trash.Rejection{Reason: trash.ReasonMoveFailed, Asset: e.Asset, Repository: e.Repository, Path: e.Path, Cause: err}
	}
	mv.RestoredPath = restored
	return mv, nil
}

// restoredFile is a file moved out of the trash and what the disk says of it.
type restoredFile struct {
	move     trash.RestoreMove
	identity repofs.FileIdentity
	file     store.RestoredFile
}

// restoreRun is the state of one Restore's step list.
type restoreRun struct {
	row     trash.OperationRow
	payload trash.RestorePayload
	repos   map[id.ID]repofs.Repo
	moved   []restoredFile
	// everMoved: as deleteRun's.
	everMoved int
}

func (s *Service) restoreSteps() []journal.Step[restoreRun] {
	return []journal.Step[restoreRun]{{
		// R2 for every move, then R5: the journal moves to filesystem_applied.
		Name: trash.PhaseFilesystemApplied,
		Do:   s.moveAllOutOfTrash,
		Undo: s.rollbackRestore,
	}}
}

func (s *Service) moveAllOutOfTrash(_ wait.Deadline, r *restoreRun) error {
	for _, mv := range r.payload.Moves[len(r.moved):] {
		h := r.repos[mv.RepositoryID]
		f, err := s.moveOutOfTrash(h, mv)
		if err != nil {
			var mtf *movedThenFailed
			if errors.As(err, &mtf) {
				r.moved = append(r.moved, mtf.restoredFile)
				r.everMoved++
				err = mtf.err
			}
			return &restoreMoveFailure{move: mv, err: err}
		}
		r.moved = append(r.moved, f)
		r.everMoved++
	}
	return nil
}

type restoreMoveFailure struct {
	move trash.RestoreMove
	err  error
}

func (f *restoreMoveFailure) Error() string { return f.err.Error() }
func (f *restoreMoveFailure) Unwrap() error { return f.err }

// moveOutOfTrash moves one file back (a move to a media path creates its
// parents, `repofs.TrashFS.MoveNoReplace`) and observes it at its new path.
func (s *Service) moveOutOfTrash(h repofs.Repo, mv trash.RestoreMove) (restoredFile, error) {
	src, err := repofs.TrashFilePath(mv.TrashID, mv.Name())
	if err != nil {
		return restoredFile{}, err
	}
	dst, err := repofs.ParseMedia(mv.RestoredPath)
	if err != nil {
		return restoredFile{}, err
	}
	ident, err := s.cfg.Trash.MoveNoReplace(h, src, dst)
	if err != nil {
		return restoredFile{}, err
	}
	f := restoredFile{move: mv, identity: ident}
	e, err := s.cfg.Scan.Lstat(h, dst)
	if err != nil {
		// The file is out of the trash: the Undo must see it to put it back.
		return restoredFile{move: mv, identity: ident}, &movedThenFailed{restoredFile: f, err: err}
	}
	f.file = store.RestoredFile{Move: mv, Stat: s.restoredStat(e)}
	if k, err := h.Rules.Key(dst); err == nil {
		f.file.PathKey = k
	}
	if k, err := h.Rules.ParentKey(dst); err == nil {
		f.file.ParentKey = k
	}
	return f, nil
}

// restoredStat is the tuple a restored file is recorded with: what the disk says
// of it, checked now (legacy: CommitRestore, "a restore keeps the file's mtime,
// so the tuple is racily clean only if the file was written in the last moments
// before it was trashed; recording now as the check time is Git's rule").
func (s *Service) restoredStat(e repofs.Entry) asset.Stat {
	return asset.Stat{Size: e.Size, MtimeNS: e.MtimeNs, CtimeNS: e.CtimeNs, FileID: e.FileID, CheckedNS: s.cfg.Clock.Now().UnixNano()}
}

// movedThenFailed is a move that went through and whose observation did not:
// the file is out of the trash, so it counts as moved for the rollback.
type movedThenFailed struct {
	restoredFile
	err error
}

func (m *movedThenFailed) Error() string { return m.err.Error() }
func (m *movedThenFailed) Unwrap() error { return m.err }

// rollbackRestore puts restored files back into the trash, newest first
// (restore-assets-operation R3). A file that is no longer the one the move took,
// or whose trash name was retaken, is left where it is (amendment 052); a
// refusal of the Repository itself stops the rollback and leaves the journal
// running for recovery.
func (s *Service) rollbackRestore(_ wait.Deadline, r *restoreRun) error {
	for i := len(r.moved) - 1; i >= 0; i-- {
		f := r.moved[i]
		h := r.repos[f.move.RepositoryID]
		dst, err := repofs.TrashFilePath(f.move.TrashID, f.move.Name())
		if err != nil {
			continue
		}
		src, err := repofs.ParseMedia(f.move.RestoredPath)
		if err != nil {
			continue
		}
		switch err := s.cfg.Trash.MoveBack(h, src, dst, f.identity); {
		case err == nil, errors.Is(err, fs.ErrNotExist):
		case errors.Is(err, repofs.ErrDestinationExists), errors.Is(err, repofs.ErrIdentityChanged):
			s.log.Error("restored file could not be put back into the trash", "path", f.move.RestoredPath, "error", err)
		default:
			return err
		}
		r.moved = r.moved[:i]
	}
	return nil
}

// restoreFailure is the answer of a Restore whose step list failed.
func restoreFailure(r *restoreRun, err error) error {
	var mf *restoreMoveFailure
	if !errors.As(err, &mf) {
		return err
	}
	if r.everMoved == 0 && admissionRefusal(mf.err) && !errors.Is(err, journal.ErrUndoFailed) {
		return mf.err
	}
	return &trash.Rejection{Reason: trash.ReasonMoveFailed, Asset: mf.move.AssetID, Repository: mf.move.RepositoryID, Path: mf.move.OriginalPath, Cause: mf.err}
}

// ---- the journal.Store of a Restore ----

type restoreStore struct {
	s   *Service
	l   Lane
	run *restoreRun
}

var _ journal.Store[restoreRun] = (*restoreStore)(nil)

func (d *restoreStore) Initial() string { return trash.PhasePrepared }

func (d *restoreStore) Cleanup() wait.Deadline { return wait.Cleanup.Start(d.s.cfg.Clock) }

func (d *restoreStore) Load(wait.Deadline) (journal.Row[restoreRun], error) {
	return journal.Row[restoreRun]{Phase: trash.PhasePrepared, State: d.run, Status: journal.Running}, nil
}

func (d *restoreStore) Save(wait.Deadline, *restoreRun) error { return nil }

// Advance is R5.
func (d *restoreStore) Advance(dl wait.Deadline, _ string, r *restoreRun) error {
	return d.s.cfg.Catalog.Advance(d.l, dl, r.row.OperationID)
}

// Complete is R6 (the catalog commit, the journal at catalog_committed), then
// the removal of the emptied trash records, then R8 (the completion). A commit
// that does not go through is the error of the request, the journal left
// running for recovery; the removal and the completion are the old
// finishRestore, whose failure is logged and left for the recovery pass too
// (legacy: restore.go finishRestore).
func (d *restoreStore) Complete(dl wait.Deadline, r *restoreRun, _ journal.By) error {
	s := d.s
	files := make([]store.RestoredFile, 0, len(r.moved))
	for _, f := range r.moved {
		files = append(files, f.file)
	}
	if _, err := s.cfg.Catalog.CommitRestore(d.l, dl, store.CommitRestoreIn{OperationID: r.row.OperationID, By: trash.ByRun, Files: files}); err != nil {
		return err
	}
	for _, f := range r.moved {
		if err := s.cfg.Trash.RemoveRecord(r.repos[f.move.RepositoryID], f.move.TrashID); err != nil {
			s.log.Warn("restore journal left for recovery", "operation_id", r.row.OperationID, "error", err)
			return nil
		}
	}
	err := s.cfg.Catalog.FinishRestore(d.l, dl, store.FinishRestoreIn{
		OperationID: r.row.OperationID, By: trash.ByRun, Counts: trash.Counts{Files: len(r.payload.Moves)},
	})
	if err != nil {
		s.log.Error("close restore journal", "operation_id", r.row.OperationID, "error", err)
	}
	return nil
}

// Fail is R3, or R4 when no file could be moved because the Repository could
// not be opened.
func (d *restoreStore) Fail(dl wait.Deadline, r *restoreRun, _ journal.By, cause error) error {
	var mf *restoreMoveFailure
	unavailable := errors.As(cause, &mf) && admissionRefusal(mf.err) && r.everMoved == 0
	_, err := d.s.cfg.Catalog.FailRestore(d.l, dl, r.row.OperationID, unavailable, "filesystem", cause)
	return err
}

func (d *restoreStore) UndoFailed(wait.Deadline, string, *restoreRun, journal.By, error) error {
	return nil
}
