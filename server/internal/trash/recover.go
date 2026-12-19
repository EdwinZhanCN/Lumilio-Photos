package trash

// Evidence is what the disk says of one move of a journal left running: the
// two facts `observe` takes (DESIGN 6.8; the decision tables of
// trash-assets-operation and restore-assets-operation).
type Evidence struct {
	// RepositoryGone: the Repository of the move no longer exists in the
	// catalog; there are no files to reconcile and the move is skipped.
	RepositoryGone bool
	// AtTrash: a file is at the move's trash path.
	AtTrash bool
	// AtOriginal: a file is at the path the move leaves (a Delete's original
	// path) or reaches (a Restore's restored path).
	AtOriginal bool
	// Same: the two names are one file (device and inode); read only when both
	// are present.
	Same bool
}

// Verdict is what recovery does with one move.
type Verdict struct {
	// Moved: the move is counted as done and committed.
	Moved bool
	// Skipped: the move is left out of the count altogether (its Repository is
	// gone).
	Skipped bool
	// DropDuplicate: the file is under both names and they are one file; the
	// name the move leaves is removed (DropDuplicateLink).
	DropDuplicate bool
	// RemoveRecord: the move did not happen and its trash record is removed.
	RemoveRecord bool
}

// DecideTrashMove is the decision table of a Delete left running, per move
// (trash-assets-operation E10): the disk decides. A file at the trash path was
// moved; the original name is dropped when it is the same file, and a
// different file there arrived after the move and stays. No file at the trash
// path means the move did not start: the record goes.
func DecideTrashMove(e Evidence) Verdict {
	switch {
	case e.RepositoryGone:
		return Verdict{Skipped: true}
	case !e.AtTrash:
		return Verdict{RemoveRecord: true}
	}
	return Verdict{Moved: true, DropDuplicate: e.AtOriginal && e.Same}
}

// DecideRestoreMove is the decision table of a Restore left running, per
// move (restore-assets-operation R11, amendment 016): a move is done when a
// file is at the restored path and either the trash path holds no file or the
// two names are one file (then the trash name is dropped). A different file at
// the restored path, taken after the journal began, is not this move; the
// entry stays trashed and its record stays while its file is in the trash
// (amendment 050).
func DecideRestoreMove(e Evidence) Verdict {
	switch {
	case e.RepositoryGone:
		return Verdict{Skipped: true}
	case !e.AtOriginal:
		return Verdict{}
	case e.AtTrash && !e.Same:
		return Verdict{}
	}
	return Verdict{Moved: true, DropDuplicate: e.AtTrash && e.Same}
}

// RemoveRestoreRecord reports whether finishing a Restore removes a move's
// trash record: only when no file is at its trash path (amendment 050), so the
// record of a file still in the trash stays.
func RemoveRestoreRecord(fileAtTrashPath bool) bool { return !fileAtTrashPath }

// Counts is the result a recovery completes a journal with: the files it
// committed and the moves it did not (legacy: details {files, not_moved}).
type Counts struct {
	Files    int `json:"files"`
	NotMoved int `json:"not_moved"`
}

// Tally counts the verdicts over the moves of a journal. NotMoved is every
// move not committed, a skipped one included, as the old details counted
// (len(moves) - len(moved)).
func Tally(verdicts []Verdict) Counts {
	var c Counts
	for _, v := range verdicts {
		if v.Moved {
			c.Files++
		}
	}
	c.NotMoved = len(verdicts) - c.Files
	return c
}
