package trash

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// Hold is the reason a trashed entry is kept out of automatic expiry.
type Hold string

// HoldInherited marks an entry the trash rebuild adopted from a record this
// catalog did not write (a Repository opened, copied or restored into this
// catalog): it never expires until the user decides.
const HoldInherited Hold = "inherited"

// Valid reports the empty hold (none) or the one hold.
func (h Hold) Valid() bool { return h == "" || h == HoldInherited }

// Retention is the row of a trashed entry in trash_retention: when it was
// trashed (or, for an inherited entry, the time its record says, until the
// user accepts retention) and its hold.
type Retention struct {
	Entry     id.ID
	TrashedAt time.Time
	Hold      Hold
}

// ErrRetention is a retention that is not a positive number of days; there is
// no default (INV-29).
var ErrRetention = errors.New("trash retention must be positive")

// RetentionWindow is the span a trashed file is kept, from days; it is an
// error unless days is positive.
func RetentionWindow(days int) (time.Duration, error) {
	if days <= 0 {
		return 0, ErrRetention
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

// Cutoff is the instant before which an unheld entry is expired.
func Cutoff(now time.Time, days int) (time.Time, error) {
	w, err := RetentionWindow(days)
	if err != nil {
		return time.Time{}, err
	}
	return now.Add(-w), nil
}

// Expired reports whether the entry is due for expiry (INV-29): it is not held
// and was trashed before now less the retention. A retention that is not
// positive expires nothing.
func Expired(r Retention, now time.Time, days int) bool {
	if r.Hold != "" {
		return false
	}
	cutoff, err := Cutoff(now, days)
	return err == nil && r.TrashedAt.Before(cutoff)
}

// RetentionStateOf is the state of trash-retention of a trashed entry: held
// when it has a hold, else expired when it was trashed before the cutoff, else
// retained. A nil row (no trashed entry) is (none); (purged) is a row that
// existed and is gone, which nothing derives.
func RetentionStateOf(r *Retention, now time.Time, days int) RetentionState {
	switch {
	case r == nil:
		return RetentionNone
	case r.Hold != "":
		return RetentionHeld
	case Expired(*r, now, days):
		return RetentionExpired
	}
	return RetentionRetained
}

// DecideTrashCommit is H1 for an entry the trash commit moved to trashed: a
// row for an entry with none leads to the state the written row derives,
// after (RetentionStateOf of the row at the commit's clock): retained, or
// expired when the request's time is already older than the retention, as for
// a journal recovery commits long after its request with the payload's
// deleted_at (amendment 500; legacy: storage/trash/recover.go:193). An entry
// that has a row is refused (a trashed entry is never committed again).
func DecideTrashCommit(from, after RetentionState) (RetentionState, error) {
	return decide(RetentionTable, from, RetentionOnH1TrashCommit, after, nil)
}

// AdoptFacts is what the adopt transaction of the trash rebuild reads of one
// record.
type AdoptFacts struct {
	// Known: an entry already names the record's trash id; carries the state
	// of that entry's retention.
	Known   bool
	KnownAs RetentionState
	// Running: a running trash journal names the record's trash id; the record
	// is this catalog's own Delete or Restore, which recovery commits
	// (amendment 063).
	Running bool
}

// DecideAdopt is H2: held for a record no entry and no running journal
// names; a known trash id is skipped (the cell refuses), a running journal's
// is refused as ErrJournalRunning.
func DecideAdopt(f AdoptFacts) (RetentionState, error) {
	if f.Known {
		return decide(RetentionTable, f.KnownAs, RetentionOnH2AdoptInherited, RetentionHeld, ErrEntryKnown)
	}
	var refuse error
	if f.Running {
		refuse = ErrJournalRunning
	}
	return decide(RetentionTable, RetentionNone, RetentionOnH2AdoptInherited, RetentionHeld, refuse)
}

// ErrEntryKnown is an adoption of a record whose trash id an entry has.
var ErrEntryKnown = errors.New("trash: an entry already has the trash id")

// DecideAccept is H3 for an entry whose hold the user accepts: held leads to
// retained (trashed_at is the acceptance time); an entry with no hold or no
// row is refused and counts for nothing.
func DecideAccept(from RetentionState) (RetentionState, error) {
	return decide(RetentionTable, from, RetentionOnH3AcceptRetention, RetentionRetained, nil)
}

// DecideRestoreRetention is H6: a trashed entry that is restored (or dropped
// because its path was taken) leaves the trash; its row goes. from is the
// state the row derives at the commit; an entry with no row is refused.
func DecideRestoreRetention(from RetentionState) (RetentionState, error) {
	return decide(RetentionTable, from, RetentionOnH6Restore, RetentionNone, nil)
}

// DecidePurgeRetention is H7: delete permanently, empty trash and an expiry
// that found the entry due remove the entry whatever its hold or age.
func DecidePurgeRetention(from RetentionState) (RetentionState, error) {
	return decide(RetentionTable, from, RetentionOnH7PurgeExplicit, RetentionPurged, nil)
}

// DecideExpiry is H5 for an entry the pass listed as expired: purged when the
// pass purges it, expired when it is left for the next pass (its Repository is
// not active or cannot be opened, another action holds its claim, or the
// unlink or the purge failed).
func DecideExpiry(from RetentionState, purged bool) (RetentionState, error) {
	want := RetentionExpired
	if purged {
		want = RetentionPurged
	}
	return decide(RetentionTable, from, RetentionOnH5ExpirePass, want, nil)
}

// String names a retention for an error text.
func (r Retention) String() string {
	return fmt.Sprintf("entry %s trashed %s hold %q", r.Entry, r.TrashedAt.UTC().Format(time.RFC3339), string(r.Hold))
}

// DecideRepositoryRemoval is H9 for the retention row of an entry the removal
// of its Repository deletes: the row goes with the entry. An entry with no row
// stays without one.
func DecideRepositoryRemoval(from RetentionState) (RetentionState, error) {
	want := RetentionPurged
	if from == RetentionNone {
		want = RetentionNone
	}
	return decide(RetentionTable, from, RetentionOnH9RepositoryRemoved, want, nil)
}
