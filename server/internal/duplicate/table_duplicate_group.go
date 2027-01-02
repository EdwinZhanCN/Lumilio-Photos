package duplicate

import (
	"strings"

	"lumilio.dev/server/internal/kernel/table"
)

// The state table of the machine duplicate-group (DESIGN 5.3): the cells of
// migration/design/machines/duplicate-group.md, checked cell by cell by
// tabletest.Conform.

var states = []State{Absent, Pending, Merged, Dismissed}

var events = []Event{EvDetect, EvMerge, EvDismiss, EvUndo, EvRestart, EvRepositoryDelete}

// The refusals of the merge, dismiss and undo columns, by their cell, in the order
// the machine file names them and the old code makes them (amendment 524). A
// cell that refuses for more than one reason joins them with " ; "; a decision
// names the one its facts chose (refuse).
const (
	// Absent x merge, Absent x dismiss: no row, or a row outside the
	// caller's scope (service.go:807-816, 982-991).
	reasonNotFound = "ErrDuplicateGroupNotFound -> 404: no row the caller's scope sees"
	// Absent x merge: the merge's write transaction finds no row for a
	// group its first read saw pending, a detection having replaced it after
	// the Delete (questions.md E89).
	reasonReplaced = "ErrDuplicateGroupAlreadyResolved -> 409: a detection replaced the group after the Delete"
	// merged and dismissed x merge and dismiss (service.go:817-819, 992-994).
	reasonResolved = "ErrDuplicateGroupAlreadyResolved -> 409"
	// pending x merge, in the old order (service.go:831-896, 1035-1037).
	reasonKeeperNotMember    = "ErrDuplicateKeeperInvalid -> 400: the keeper is not a member of the group"
	reasonDuplicateNotMember = "ErrDuplicateKeeperInvalid -> 400: a named duplicate is the keeper or not a member"
	reasonNoDuplicate        = "ErrDuplicateKeeperInvalid -> 400: no duplicate left to trash"
	reasonNoTrash            = "ErrNoTrash: no Delete registered, internal error 500"
	reasonKeeperInactive     = "ErrDuplicateKeeperInvalid -> 400: the keeper is not an active Asset"
	reasonDeleteRefused      = "the Delete refuses the duplicates: its refusal answered as the trash answers it"
	reasonWriteFailed        = "the merge's write fails after the Delete: the keeper is no longer active or a duplicate's row is gone, internal error 500"
	// x undo.
	reasonNotMerged      = "ErrNotMerged -> 409"
	reasonUndoGone       = "ErrUndoGone -> 409: a member was purged or the keeper is not active"
	reasonSuperseded     = "ErrSuperseded -> 409: a later merge of a member stands"
	reasonUndoNoTrash    = "ErrNoTrash: no Restore registered, internal error 500"
	reasonRestoreRefused = "the Restore refuses the duplicates: its refusal answered as the trash answers it"
)

// absentMerge, pendingMerge and mergedUndo are the refusals of their cells, in
// order.
var (
	absentMerge  = []string{reasonNotFound, reasonReplaced}
	pendingMerge = []string{
		reasonKeeperNotMember, reasonDuplicateNotMember, reasonNoDuplicate, reasonNoTrash,
		reasonKeeperInactive, reasonDeleteRefused, reasonWriteFailed,
	}
	mergedUndo = []string{reasonUndoGone, reasonSuperseded, reasonUndoNoTrash, reasonRestoreRefused}
)

// reasonSep joins the refusals of one cell.
const reasonSep = " ; "

// Table is migration/design/machines/duplicate-group.md.
var Table = table.New("duplicate-group", states, events,
	// Absent
	table.Go(Absent, EvDetect, Pending),
	table.Refuse[State, Event](Absent, EvMerge, strings.Join(absentMerge, reasonSep)),
	table.Refuse[State, Event](Absent, EvDismiss, reasonNotFound),
	table.Refuse[State, Event](Absent, EvUndo, reasonNotFound),
	table.Go(Absent, EvRestart, Absent),
	table.Delete[State, Event](Absent, EvRepositoryDelete),
	// pending
	table.Go(Pending, EvDetect, Absent),
	table.Go(Pending, EvMerge, Merged).OrRefuse(strings.Join(pendingMerge, reasonSep)),
	table.Go(Pending, EvDismiss, Dismissed),
	table.Refuse[State, Event](Pending, EvUndo, reasonNotMerged),
	table.Go(Pending, EvRestart, Pending),
	table.Delete[State, Event](Pending, EvRepositoryDelete),
	// merged
	table.Go(Merged, EvDetect, Merged),
	table.Refuse[State, Event](Merged, EvMerge, reasonResolved),
	table.Refuse[State, Event](Merged, EvDismiss, reasonResolved),
	table.Go(Merged, EvUndo, Pending).OrRefuse(strings.Join(mergedUndo, reasonSep)),
	table.Go(Merged, EvRestart, Merged),
	table.Delete[State, Event](Merged, EvRepositoryDelete),
	// dismissed
	table.Go(Dismissed, EvDetect, Dismissed),
	table.Refuse[State, Event](Dismissed, EvMerge, reasonResolved),
	table.Refuse[State, Event](Dismissed, EvDismiss, reasonResolved),
	table.Refuse[State, Event](Dismissed, EvUndo, reasonNotMerged),
	table.Go(Dismissed, EvRestart, Dismissed),
	table.Delete[State, Event](Dismissed, EvRepositoryDelete),
)
