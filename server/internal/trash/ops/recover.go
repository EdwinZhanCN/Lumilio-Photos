package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// errInFlight marks a journal whose operation is still running in this
// process: another action holds its claims (trash-assets-operation E12).
var errInFlight = errors.New("the lifecycle operation is still running")

// Recover reconciles every Delete and Restore a crash or a lost command left
// running (trash-assets-operation E10, restore-assets-operation R11; legacy:
// trash.Service.Recover). The disk decides per move: a file at its destination
// was moved and is committed as such; a file still at its source was not, and
// its trash record is removed; a file under both names is one file whose move
// stopped between the link and the unlink, and keeps the destination name. A
// journal whose Repository is offline stays for the next pass. A journal whose
// claims another action holds is running here and is skipped. It is the one
// startup entry of slot 5.1 (step 1 of the maintenance pass is recoverAll).
//
// A journal it cannot settle now does not stop the startup: the failures are
// logged and the journals wait for the next pass, as the old startup only
// warned (legacy: server/app/app.go:689-691; trash-assets-operation E11,
// restore-assets-operation R12: the row is left for the next pass). Only a
// stopped generation is an error.
func (s *Service) Recover(dl wait.Deadline) error {
	leave, err := s.claims.Enter()
	if err != nil {
		return err
	}
	defer leave()
	if err := s.recoverAll(dl); err != nil {
		s.log.Warn("interrupted trash operations wait for their repositories", "error", err)
	}
	return nil
}

func (s *Service) recoverAll(dl wait.Deadline) error {
	rows, err := s.cfg.Catalog.Incomplete(nil, dl)
	if err != nil {
		return fmt.Errorf("list interrupted trash operations: %w", err)
	}
	var failures []error
	for _, row := range rows {
		// The stop is checked between two journals (amendment 070).
		if err := s.recoveryStop(dl); err != nil {
			return errors.Join(append(failures, err)...)
		}
		var err error
		switch row.Kind {
		case trash.KindTrashAssets:
			err = s.recoverTrash(dl, row)
		case trash.KindRestoreAssets:
			err = s.recoverRestore(dl, row)
		default:
			continue
		}
		if errors.Is(err, errInFlight) {
			continue
		}
		if err != nil && s.recoveryStop(dl) != nil {
			// The stop ended the journal between two moves: no failure of its own.
			return errors.Join(append(failures, err)...)
		}
		if err != nil {
			s.log.Warn("trash operation left for the next recovery", "operation_id", row.OperationID, "error", err)
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// recoveryStop is the stop recovery checks between two journals and between
// two moves of a journal (trash-maintenance-pass `pass_recover` x M5,
// amendment 070): the deadline that ended, or ErrStopped once the generation
// stops.
func (s *Service) recoveryStop(dl wait.Deadline) error {
	if err := dl.Err(); err != nil {
		return err
	}
	if s.claims.Stopped() {
		return ErrStopped
	}
	return nil
}

// removeRecord is F8 in recovery: a removal the Repository refuses ends the
// work on the journal for this pass (E11, R12) and is returned; any other
// removal error is ignored (legacy: storage/trash/recover.go:176, delete.go:295-302).
func (s *Service) removeRecord(h repofs.Repo, trashID id.ID) error {
	err := s.cfg.Trash.RemoveRecord(h, trashID)
	if err == nil {
		return nil
	}
	if admissionRefusal(err) {
		return err
	}
	s.log.Warn("trash record not removed", "trash_id", trashID, "error", err)
	return nil
}

// claimJournal claims what a journaled operation touched. A claim another
// action holds means that action is the operation itself, still running.
func (s *Service) claimJournal(assets []id.ID, keys []string) (func(), error) {
	releaseAssets, err := s.claims.Claim(assetKeys(trash.UniqueIDs(assets))...)
	if err != nil {
		return nil, errInFlight
	}
	releaseEntries, err := s.claims.Claim(keys...)
	if err != nil {
		releaseAssets()
		return nil, errInFlight
	}
	return func() { releaseEntries(); releaseAssets() }, nil
}

// observed is a path as recovery found it: a file there, and the identity it
// has.
type observed struct {
	exists   bool
	identity repofs.FileIdentity
}

func (s *Service) observe(h repofs.Repo, p repofs.Path) (observed, error) {
	e, err := s.cfg.Scan.Lstat(h, p)
	switch {
	case err == nil:
		return observed{exists: true, identity: e.Identity}, nil
	case errors.Is(err, fs.ErrNotExist):
		return observed{}, nil
	}
	return observed{}, err
}

// evidenceOf is what the disk says of one move: a file at the trash path, one at
// the other name, and whether they are one file.
func (s *Service) evidenceOf(h *repofs.Repo, trashPath, other repofs.Path) (trash.Evidence, error) {
	if h == nil {
		return trash.Evidence{RepositoryGone: true}, nil
	}
	at, err := s.observe(*h, trashPath)
	if err != nil {
		return trash.Evidence{}, err
	}
	orig, err := s.observe(*h, other)
	if err != nil {
		return trash.Evidence{}, err
	}
	ev := trash.Evidence{AtTrash: at.exists, AtOriginal: orig.exists}
	if at.exists && orig.exists {
		ev.Same = at.identity.Same(orig.identity)
	}
	return ev, nil
}

func handles(repos map[id.ID]*repofs.Repo) map[id.ID]repofs.Repo {
	out := make(map[id.ID]repofs.Repo, len(repos))
	for rid, h := range repos {
		if h != nil {
			out[rid] = *h
		}
	}
	return out
}

func (s *Service) recoverTrash(dl wait.Deadline, row trash.OperationRow) error {
	var payload trash.TrashPayload
	if err := json.Unmarshal(row.Payload, &payload); err != nil {
		return fmt.Errorf("read trash journal: %w", err)
	}
	ids := make([]id.ID, 0, len(payload.Moves))
	var keys []string
	for _, mv := range payload.Moves {
		ids = append(ids, mv.RepositoryID)
		keys = append(keys, trash.EntryKey(mv.EntryID), trash.TrashKey(mv.TrashID))
	}
	release, err := s.claimJournal(payload.AssetIDs, keys)
	if err != nil {
		return err
	}
	defer release()
	repos, err := s.openForRecovery(dl, ids)
	if err != nil {
		return err
	}
	verdicts := make([]trash.Verdict, 0, len(payload.Moves))
	var moved []trash.TrashMove
	for i, mv := range payload.Moves {
		if i > 0 {
			if err := s.recoveryStop(dl); err != nil {
				return err
			}
		}
		h := repos[mv.RepositoryID]
		v := trash.Verdict{Skipped: true}
		if h != nil {
			src, err := repofs.ParseMedia(mv.Path)
			if err != nil {
				verdicts = append(verdicts, trash.Verdict{Skipped: true})
				continue
			}
			dst, err := repofs.TrashFilePath(mv.TrashID, mv.Name())
			if err != nil {
				verdicts = append(verdicts, trash.Verdict{Skipped: true})
				continue
			}
			ev, err := s.evidenceOf(h, dst, src)
			if err != nil {
				return err
			}
			v = trash.DecideTrashMove(ev)
			switch {
			case v.DropDuplicate:
				if err := s.cfg.Trash.DropDuplicateLink(*h, dst, src); err != nil {
					return err
				}
			case v.RemoveRecord:
				if err := s.removeRecord(*h, mv.TrashID); err != nil {
					return err
				}
			}
		}
		if v.Moved {
			moved = append(moved, mv)
		}
		verdicts = append(verdicts, v)
	}
	counts := trash.Tally(verdicts)
	_, err = s.cfg.Catalog.CommitTrash(Background, dl, store.CommitTrashIn{
		OperationID: row.OperationID, By: trash.ByRecover, Moves: s.trashedMoves(handles(repos), moved),
		DeletedAt: payload.DeletedAt, NotMoved: counts.NotMoved, RetentionDays: s.cfg.RetentionDays,
	})
	return err
}

func (s *Service) recoverRestore(dl wait.Deadline, row trash.OperationRow) error {
	var payload trash.RestorePayload
	if err := json.Unmarshal(row.Payload, &payload); err != nil {
		return fmt.Errorf("read restore journal: %w", err)
	}
	ids := make([]id.ID, 0, len(payload.Moves))
	var keys []string
	for _, mv := range payload.Moves {
		ids = append(ids, mv.RepositoryID)
		keys = append(keys, trash.EntryKey(mv.EntryID), trash.TrashKey(mv.TrashID))
	}
	release, err := s.claimJournal(payload.AssetIDs, keys)
	if err != nil {
		return err
	}
	defer release()
	if row.Phase == trash.PhaseCatalogCommitted {
		// The commit went through and the records were not all removed: finish
		// them (legacy: recoverRestore -> finishRestore). A cleanup or a
		// completion that cannot run now is logged and leaves the journal
		// `catalog_committed` for the next pass; recovery reports no error for
		// it (restore-assets-operation catalog_committed x R11, R12; legacy:
		// storage/trash/recover.go:219-222, restore.go:293-316).
		s.finishCommittedRestore(dl, row, payload.Moves, ids)
		return nil
	}
	repos, err := s.openForRecovery(dl, ids)
	if err != nil {
		return err
	}
	verdicts := make([]trash.Verdict, 0, len(payload.Moves))
	var files []store.RestoredFile
	var moved []trash.RestoreMove
	for i, mv := range payload.Moves {
		if i > 0 {
			if err := s.recoveryStop(dl); err != nil {
				return err
			}
		}
		h := repos[mv.RepositoryID]
		v := trash.Verdict{Skipped: true}
		if h != nil {
			src, err := repofs.TrashFilePath(mv.TrashID, mv.Name())
			if err != nil {
				verdicts = append(verdicts, v)
				continue
			}
			dst, err := repofs.ParseMedia(mv.RestoredPath)
			if err != nil {
				verdicts = append(verdicts, v)
				continue
			}
			ev, err := s.evidenceOf(h, src, dst)
			if err != nil {
				return err
			}
			v = trash.DecideRestoreMove(ev)
			if v.DropDuplicate {
				if err := s.cfg.Trash.DropDuplicateLink(*h, dst, src); err != nil {
					return err
				}
			}
			if v.Moved {
				e, err := s.cfg.Scan.Lstat(*h, dst)
				if err != nil {
					return err
				}
				f := store.RestoredFile{Move: mv, Stat: s.restoredStat(e)}
				if k, err := h.Rules.Key(dst); err == nil {
					f.PathKey = k
				}
				if k, err := h.Rules.ParentKey(dst); err == nil {
					f.ParentKey = k
				}
				files = append(files, f)
				moved = append(moved, mv)
			}
		}
		verdicts = append(verdicts, v)
	}
	if _, err := s.cfg.Catalog.CommitRestore(Background, dl, store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Files: files}); err != nil {
		return err
	}
	// The journal is catalog_committed now: if the records cannot be removed
	// here, the next recovery finishes them.
	if err := s.removeRestoreRecords(repos, moved); err != nil {
		return err
	}
	return s.cfg.Catalog.FinishRestore(Background, dl, store.FinishRestoreIn{
		OperationID: row.OperationID, By: trash.ByRecover, Counts: trash.Tally(verdicts),
	})
}

// finishCommittedRestore is the old finishRestore of a recovered journal: the
// records of the moves whose trash path holds no file are removed and the
// journal is completed. Nothing it meets is an error of the recovery.
func (s *Service) finishCommittedRestore(dl wait.Deadline, row trash.OperationRow, moves []trash.RestoreMove, ids []id.ID) {
	repos, err := s.openForRecovery(dl, ids)
	if err == nil {
		err = s.removeRestoreRecords(repos, moves)
	}
	if err != nil {
		s.log.Warn("restore journal left for recovery", "operation_id", row.OperationID, "error", err)
		return
	}
	if err := s.cfg.Catalog.FinishRestore(Background, dl, store.FinishRestoreIn{
		OperationID: row.OperationID, By: trash.ByRecover, Resumed: true, Counts: trash.Counts{Files: len(moves)},
	}); err != nil {
		s.log.Error("close restore journal", "operation_id", row.OperationID, "error", err)
	}
}

// removeRestoreRecords removes the trash record of each restored move whose
// trash path holds no file (amendment 050: the record of a file still in the
// trash stays). A Repository that no longer exists has none to remove. A
// removal the Repository refuses ends the journal's work for this pass; any
// other removal error is ignored (removeRecord).
func (s *Service) removeRestoreRecords(repos map[id.ID]*repofs.Repo, moves []trash.RestoreMove) error {
	for _, mv := range moves {
		h := repos[mv.RepositoryID]
		if h == nil {
			continue
		}
		p, err := repofs.TrashFilePath(mv.TrashID, mv.Name())
		if err != nil {
			continue
		}
		at, err := s.observe(*h, p)
		if err != nil {
			return err
		}
		if !trash.RemoveRestoreRecord(at.exists) {
			continue
		}
		if err := s.removeRecord(*h, mv.TrashID); err != nil {
			return err
		}
	}
	return nil
}
