package trash

import (
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

// PurgeBatch bounds one purge listing and one purge transaction, like every
// other lifecycle write (legacy: purgeBatch).
const PurgeBatch = 256

// Candidate is an entry a purge listing returned: what it read of it.
type Candidate struct {
	Entry    id.ID
	Asset    id.ID
	State    asset.EntryState
	Revision int64
}

// Current is the same entry read again inside the purge transaction.
type Current struct {
	Found    bool
	State    asset.EntryState
	Revision int64
	// LastEntry: purging this entry (with the others of the batch) leaves its
	// Asset with no entry, so the Asset would be deleted.
	LastEntry bool
	// Named: a running Delete or Restore journal names the Asset.
	Named bool
}

// DecidePurge is the purge transaction's decision for one listed entry
// (trash-purge P7 and P12). A trashed entry is purged after its file was
// unlinked (state unlinked_pending_purge), and only while it is still trashed
// at the listed revision (P12; legacy: storage/trash/service.go:207-210); a
// missing entry only while it is still missing at the listed revision (the old
// code deleted the Asset of a file that had returned). A purge that would delete
// the last entry of an Asset a running journal names is refused
// (ErrJournalRunning). An entry that is gone, or no longer what was listed, is
// ErrEntryChanged. A refused entry is left out of the batch; it is not an
// error of the call (amendment 035).
func DecidePurge(c Candidate, cur Current) error {
	var from PurgeState
	switch c.State {
	case asset.EntryTrashed:
		from = PurgeUnlinkedPendingPurge
	case asset.EntryMissing:
		from = PurgeMissingEntry
	case asset.EntryNone, asset.EntryPendingHash, asset.EntryPresent, asset.EntryUnsupported, asset.EntryGone:
		return fmt.Errorf("%w: a %s entry is not purged by an action", ErrInvalid, c.State)
	}
	if !cur.Found {
		_, err := decide(PurgeTable, PurgePurged, PurgeOnP7PurgeCommit, PurgePurged, ErrEntryChanged)
		return err
	}
	changed := cur.State != c.State || cur.Revision != c.Revision
	if changed {
		_, err := decide(PurgeTable, from, PurgeOnP12EntryChangedBeforeClaim, from, ErrEntryChanged)
		return err
	}
	var refuse error
	if cur.LastEntry && cur.Named {
		refuse = ErrJournalRunning
	}
	_, err := decide(PurgeTable, from, PurgeOnP7PurgeCommit, PurgePurged, refuse)
	return err
}

// Unlinked is how far the unlink of a trashed file went: it removes the file,
// then its directory, then the sidecar, and stops at the first removal that
// fails with an error but "not exist" (legacy: storage/trash/purge.go:247-252).
type Unlinked uint8

// The three ends of an unlink.
const (
	// UnlinkDone: the file, directory and sidecar are gone, an absent one
	// counting (P5).
	UnlinkDone Unlinked = iota + 1
	// UnlinkFileKept: the removal of the file failed; nothing was removed (P6).
	UnlinkFileKept
	// UnlinkFileGone: the file was removed and the directory's or the sidecar's
	// removal failed (P6, amendment 500): every later pass takes the entry as
	// unlinked.
	UnlinkFileGone
)

// DecideUnlink is P5 or P6 for a trashed entry: the state the entry is in
// afterwards.
func DecideUnlink(from PurgeState, u Unlinked) (PurgeState, error) {
	switch u {
	case UnlinkDone:
		return decide(PurgeTable, from, PurgeOnP5UnlinkOk, PurgeUnlinkedPendingPurge, nil)
	case UnlinkFileKept:
		return decide(PurgeTable, from, PurgeOnP6UnlinkError, from, nil)
	case UnlinkFileGone:
		return decide(PurgeTable, from, PurgeOnP6UnlinkError, PurgeUnlinkedPendingPurge, nil)
	}
	return from, fmt.Errorf("%w: unlink end %d", ErrInvalid, u)
}
