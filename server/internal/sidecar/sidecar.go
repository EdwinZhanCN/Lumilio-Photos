// Package sidecar is the pure domain of the portable asset sidecars (DESIGN
// 5.4, INV-55 to INV-57): the state tables of the outbox that says an Asset's
// facts are to be published, of the record of what the drain wrote for each
// file entry, and of the removals of sidecars no entry owns any more; the
// derivation of each state from the facts of a row; the decisions a store
// takes along a cell; and the one encoding of a sidecar file, a closed struct.
//
// The outbox rows are filled by the followers of sidecar/store's schema on
// assets, tags, asset_tags and repository_entries, whichever store changes
// them (6.3 rule A); the Go callers here are the drain's acknowledgements and
// a scan's restore. This package touches no file and no database.
package sidecar

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("sidecar: the cell does not take that state")
	// ErrFormat reports a sidecar this build cannot read: not JSON, no or
	// another format, or a field outside format 1.
	ErrFormat = errors.New("sidecar: unsupported asset sidecar")
)

const (
	// BusyRetry is how long an Asset or a removal waits after its Repository
	// refused a handle as busy (legacy: assetsidecar.BusyRetry).
	BusyRetry = 5 * time.Second
	// FailureRetry is how long it waits after its Repository could not be
	// opened or a sidecar could not be written (legacy: FailureRetry).
	FailureRetry = time.Minute
	// DefaultBatchSize is how many queued Assets one drain pass publishes.
	DefaultBatchSize = 64
	// MaxRating is the highest rating the catalog stores; 0 means unrated.
	MaxRating = 5
	// HashAlgorithm names the catalog's exact content identity.
	HashAlgorithm = "blake3-v1"
)

// Skip is why the writer left an entry's sidecar alone; the zero Skip means
// the write or removal was applied (legacy: assetsidecar.Skip).
type Skip string

const (
	// SkipNameTooLong: a name in the sidecar path is over the portable limit;
	// it holds until the entry's path changes.
	SkipNameTooLong Skip = "sidecar_name_too_long"
	// SkipPathObstructed: something other than a sidecar file holds the path;
	// tried again on the Asset's next drain.
	SkipPathObstructed Skip = "sidecar_path_obstructed"
)

// Valid reports the zero Skip or one of the two typed skips.
func (s Skip) Valid() bool { return s == "" || s == SkipNameTooLong || s == SkipPathObstructed }

// ---------------------------------------------------------------------------
// The sidecar file (INV-55): format.go

// Newer reports whether a sidecar written at a wins over one written at b
// when two entries of one Asset disagree (the later time; a tie keeps the
// catalog's).
func Newer(a, b time.Time) bool {
	return a.UTC().Truncate(time.Microsecond).After(b.UTC().Truncate(time.Microsecond))
}

// ---------------------------------------------------------------------------
// asset-sidecar-outbox

// OutboxRow is one row of asset_sidecar_outbox.
type OutboxRow struct {
	Asset     id.ID
	Revision  int64
	Applied   int64
	UpdatedAt time.Time
	// RetryAfter is the zero time for none.
	RetryAfter time.Time
	// Restored is the revision a scan's restore left, 0 for none.
	Restored int64
}

// OutboxFacts is what the state of an outbox row is derived from: the row, the
// instant, and what the Asset's file entries (kind file, present or missing)
// look like against the row's revision.
type OutboxFacts struct {
	// Row is nil for an Asset never queued.
	Row *OutboxRow
	Now time.Time
	// NoEntries: the Asset has no present or missing file entry at all.
	NoEntries bool
	// StaleActive: an entry in an active Repository is not up to date (no
	// record, another Asset, an older revision or another path).
	StaleActive bool
	// StaleInactive: an entry in a Repository that is not active is not up to
	// date.
	StaleInactive bool
	// EntriesActive: a present or missing file entry of the Asset sits in an
	// active Repository, whatever its record (amendment 493).
	EntriesActive bool
	// EntriesInactive: one sits in a Repository that is not active.
	EntriesInactive bool
}

// Bumped is the facts of f's row after a write that moves its revision on
// and leaves retry_after as it is (the restore's re-queue, E6, and the
// requeue, E7): no record holds the new revision, so every present or missing
// file entry is behind it (amendment 493). Restored follows the revision as
// E6 writes it; E7 moves it only when it was the revision, and OutboxOf does
// not read it.
func Bumped(f OutboxFacts) OutboxFacts {
	if f.Row == nil {
		return f
	}
	row := *f.Row
	row.Revision++
	row.Restored = row.Revision
	f.Row = &row
	f.StaleActive, f.StaleInactive = f.EntriesActive, f.EntriesInactive
	return f
}

// OutboxOf is the state of an outbox row (the Derivation column of the
// machine file). A row with revision still to publish is deferred while its
// retry time is in the future; otherwise due when an entry in an active
// Repository is not up to date or the Asset has no entry; waiting when every
// entry that is not up to date sits in a Repository that is not active.
// A row whose entries are all up to date and not yet acknowledged is due: the
// acknowledgement is its next step (cell due x E3).
func OutboxOf(f OutboxFacts) OutboxState {
	r := f.Row
	switch {
	case r == nil:
		return OutboxAbsent
	case r.Applied >= r.Revision:
		return OutboxPublished
	case !r.RetryAfter.IsZero() && r.RetryAfter.After(f.Now):
		return OutboxDeferred
	case f.NoEntries || f.StaleActive:
		return OutboxDue
	case f.StaleInactive:
		return OutboxWaiting
	}
	return OutboxDue
}

// DecideAck is event E3: the drain wrote the batch's records and acknowledges
// the revision it read. ok says the statement's own guard holds: the row's
// revision is the batch's and every present or missing entry holds it at its
// current path. The state is published when the guard holds, else the state
// the row was in (cells deferred, waiting and due x E3, amendment 442); a row
// the cell takes no further (waiting) stays, and a row never queued or
// published refuses.
func DecideAck(from OutboxState, ok bool) (OutboxState, error) {
	want := from
	if ok {
		want = OutboxPublished
	}
	return take(OutboxTable, from, OutboxE3DrainAck, want)
}

// DecideDefer is event E4: the drain met a busy or failing Repository.
// matches says the row's revision is the batch's and applied < revision; the
// row is deferred then, whether it was due, deferred or waiting (the old
// statement has no reachability guard), and is left as it was when a change
// moved the revision (the UPDATE matches nothing).
func DecideDefer(from OutboxState, matches bool) (OutboxState, error) {
	want := from
	if matches {
		want = OutboxDeferred
	}
	return take(OutboxTable, from, OutboxE4DrainDefer, want)
}

// DecideRestored is event E6: a scan marks a row whose facts it restored from
// an entry's sidecar. The facts update (E1) has already queued the row, so
// the row is due, deferred or waiting, and stays so; a row that is published
// (the facts did not change) is re-queued (an accepted open item, QUESTIONS
// E46): the caller moves its revision on, and the state is the one the
// derivation gives over the facts after that bump, due or waiting (amendment
// 493). A row never queued stays so: the restore's mark matches no row.
func DecideRestored(f OutboxFacts) (OutboxState, error) {
	from := OutboxOf(f)
	want := from
	if from == OutboxPublished {
		want = OutboxOf(Bumped(f))
	}
	return take(OutboxTable, from, OutboxE6RestoreFromSidecar, want)
}

// DecideRequeue is event E7: the catalog's facts win over an entry's sidecar,
// so the revision rises (legacy asset_sidecars.sql:220-229) and retry_after
// stays. A row never queued refuses (the statement matches no row); every
// other row is derived again over the facts after that bump (amendment 442):
// a published, due or waiting row is due, or waiting when every entry behind
// the new revision sits in a Repository that is not active, and a deferred row
// stays deferred while its retry time is in the future.
func DecideRequeue(f OutboxFacts) (OutboxState, error) {
	from := OutboxOf(f)
	want := from
	if f.Row != nil {
		want = OutboxOf(Bumped(f))
	}
	return take(OutboxTable, from, OutboxE7RequeueCatalogWins, want)
}

// ---------------------------------------------------------------------------
// asset-sidecar-entry

// EntryRow is one row of asset_sidecar_entries: the drain's record of one
// file entry.
type EntryRow struct {
	Entry     id.ID
	Asset     id.ID
	Path      string
	Revision  int64
	Skip      Skip
	UpdatedAt time.Time
}

// EntryBinding is what a record is compared with: the entry's current Asset
// and path and the revision its Asset's outbox row holds (0 for none).
type EntryBinding struct {
	Asset    id.ID
	Path     string
	Revision int64
}

// EntryOf is the state of an entry's record, an ordered partition (the
// Derivation column of the machine file): none; stale when the path differs
// from the entry's; skipped_* by the typed skip; current while the record
// names the entry's Asset at a revision no lower than the outbox's; stale
// otherwise.
func EntryOf(r *EntryRow, b EntryBinding) EntryState {
	switch {
	case r == nil:
		return EntryAbsent
	case r.Path != b.Path:
		return EntryStale
	case r.Skip == SkipNameTooLong:
		return EntrySkippedNameTooLong
	case r.Skip == SkipPathObstructed:
		return EntrySkippedObstructed
	case r.Asset == b.Asset && r.Revision >= b.Revision:
		return EntryCurrent
	}
	return EntryStale
}

// DecideRecord is the events E1, E2 and E7: the drain records an entry at the
// Asset's revision, with the typed skip when it left the sidecar alone. from is
// the state of the entry's record against the entry's binding as it is now.
//
//   - exists is false when the entry or the Asset was deleted since the drain
//     read it: nothing is written and the state is from (the INSERT selects
//     nothing, so an existing record stays as it was).
//   - lower is true when the stored record is of the same Asset at a higher
//     revision: the late record of E7 is refused and nothing is written.
//   - written is the state the row to be written has against the same binding
//     (EntryOf of the recording), which a change since the drain read may have
//     made stale.
func DecideRecord(from EntryState, skip Skip, exists, lower bool, written EntryState) (EntryState, error) {
	if !skip.Valid() {
		return from, fmt.Errorf("%w: skip %q", ErrTarget, string(skip))
	}
	ev := EntryE1RecordedOk
	if skip != "" {
		ev = EntryE2RecordedSkip
	}
	if !exists {
		return take(EntryTable, from, ev, from)
	}
	if lower {
		ev = EntryE7OlderRevisionRecord
	}
	return take(EntryTable, from, ev, written)
}

// ---------------------------------------------------------------------------
// asset-sidecar-removal

// RemovalRow is one row of asset_sidecar_removals.
type RemovalRow struct {
	Repository id.ID
	Path       string
	// Entry is the entry that gave the sidecar up, the zero id for none.
	Entry     id.ID
	UpdatedAt time.Time
	// RetryAfter is the zero time for none.
	RetryAfter time.Time
}

// RemovalOf is the state of a removal: parked while its Repository is not
// active, deferred while its retry time is in the future, queued otherwise.
func RemovalOf(r *RemovalRow, repositoryActive bool, now time.Time) RemovalState {
	switch {
	case r == nil:
		return RemovalAbsent
	case !repositoryActive:
		return RemovalParked
	case !r.RetryAfter.IsZero() && r.RetryAfter.After(now):
		return RemovalDeferred
	}
	return RemovalQueued
}

// DecideRemovalComplete is event E3: the drain removed the sidecar or found
// another entry holds the path. fenced is true when the row's updated_at is
// the one the drain read; the row is then deleted, parked or not (the old
// statement has no reachability guard), and a removal queued again since
// stays as it was. A deferred row always matches its fence (queuing it again
// clears its retry time), so it is deleted.
func DecideRemovalComplete(from RemovalState, fenced bool) (RemovalState, error) {
	want := from
	if fenced || from == RemovalDeferred {
		want = RemovalAbsent
	}
	return take(RemovalTable, from, RemovalE3DrainRemovedOrOwned, want)
}

// DecideRemovalDefer is event E4: the Repository was busy or failing. Under
// the updated_at fence the row's retry time is written: a queued or deferred
// row is then deferred, a parked row stays parked (its retry time is a field of
// it). On a fence miss the state is the one the row was in and nothing is
// written; write says which.
func DecideRemovalDefer(from RemovalState, fenced bool) (to RemovalState, write bool, err error) {
	want := from
	if fenced && from != RemovalParked {
		want = RemovalDeferred
	}
	to, err = take(RemovalTable, from, RemovalE4DrainDefer, want)
	return to, err == nil && fenced, err
}

// ---------------------------------------------------------------------------

// take is one step of a table towards want, as search's take: the state want
// when the cell names it; the same state when the cell takes the event and
// leaves it; the table's refusal when the cell refuses; ErrTarget otherwise.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind != table.To {
			continue
		}
		if o.State == want {
			return want, nil
		}
		stays = stays || o.State == from
	}
	if refusal != nil {
		return from, refusal
	}
	if stays {
		return from, nil
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}

// Refused reports a refusal of a cell: the old statement matched no row, which
// a store treats as nothing to do.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// ---------------------------------------------------------------------------
// restore of facts from an entry's sidecar

// Restore is what applying an entry's sidecar to its Asset did (legacy:
// scan.Restore): RestoreNone wrote nothing and queued nothing, RestoreApplied
// took the record's facts (outbox E6), RestoreCatalogWins kept the catalog's
// (outbox E7 when the record is of another time).
type Restore string

const (
	RestoreNone        Restore = ""
	RestoreApplied     Restore = "applied"
	RestoreCatalogWins Restore = "catalog_wins"
)
