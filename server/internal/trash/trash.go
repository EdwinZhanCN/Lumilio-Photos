// Package trash is the pure domain of the Repository trash (DESIGN 5.4,
// INV-26 to INV-34): the seven state tables of Delete, Restore, the trash
// record, the retention of a trashed entry, the claims, the purge and the
// maintenance pass; the derivation of a journal's state from its row; and the
// decisions the store and the ops of the unit take along those tables.
//
// A Delete or Restore is a journal row of trash/store (trash_operations) that
// a step list of trash/ops advances. This package decides what a request does
// to the facts it is given (DecideDelete, DecideRestore, RestoreTarget), what
// recovery finds per move on disk (DecideTrashMove, DecideRestoreMove), when a
// trashed file is due (Expired), and what a purge may take (DecidePurge). It
// touches no file, no clock and no database.
package trash

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrRejected is the class of every Delete or Restore refused before any
	// file moved; the catalog is unchanged (legacy: lifecycle request
	// rejected). A *Rejection is one.
	ErrRejected = errors.New("lifecycle request rejected")
	// ErrAssetGone is the begin of a journal whose request names an Asset that
	// no longer exists (a purge ran between the View and the journal;
	// amendment 015, G18).
	ErrAssetGone = errors.New("trash: an Asset of the request no longer exists")
	// ErrJournalRunning is a begin, a purge or an adoption refused because a
	// running journal names what it would touch; the request answers
	// repository/busy and wakes the maintenance loop (amendments 015, 051, 063).
	ErrJournalRunning = errors.New("trash: a running journal names it")
	// ErrRequestExists is a begin whose request id a journal row already has
	// (the old UNIQUE on request_id).
	ErrRequestExists = errors.New("trash: the request id already names a journal")
	// ErrEntryChanged is a purge of an entry that is no longer what the
	// listing read (amendment 035; trash-purge P12).
	ErrEntryChanged = errors.New("trash: the entry changed since it was listed")
	// ErrInvalid is a request that is not well formed.
	ErrInvalid = errors.New("trash: invalid request")
	// ErrTarget is a decision asked for a state the cell does not take; it is a
	// defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("trash: the cell does not take that state")
	// ErrConfirm is a destructive request without `confirm: true`.
	ErrConfirm = errors.New("confirm must be true")
	// ErrChoose is a request that does not name exactly what it must: a
	// selection or one Repository.
	ErrChoose = errors.New("choose a selection or one Repository")
	// ErrAdminRequired is a Repository-wide action asked by a user who is not
	// an administrator (403; the text the client is shown is
	// AdminRequiredMessage).
	ErrAdminRequired = errors.New("repository-wide lifecycle actions require administrator access")
)

// AdminRequiredMessage is the old server's text of the 403 of a
// Repository-wide lifecycle action (legacy: lifecycle.go purgeRequest).
const AdminRequiredMessage = "Repository-wide lifecycle actions require administrator access"

// Reasons a request is rejected (legacy: trash.Reason*).
const (
	ReasonRepositoryOffline = "repository_offline"
	ReasonFileChanged       = "file_changed"
	ReasonAssetMissing      = "asset_missing"
	ReasonNotTrashed        = "not_trashed"
	ReasonTrashFileMissing  = "trash_file_missing"
	ReasonMoveFailed        = "move_failed"
)

// Rejection explains why a Delete or Restore moved nothing.
type Rejection struct {
	Reason     string
	Asset      id.ID
	Repository id.ID
	Path       string
	Cause      error
}

// Actions is the closed list of follow-up actions the Web may offer for this
// rejection: an offline Repository is reconnected, a changed file is rescanned,
// and every other reason has nothing to offer but the facts.
func (r *Rejection) Actions() []string {
	switch r.Reason {
	case ReasonRepositoryOffline:
		return []string{"reconnect"}
	case ReasonFileChanged:
		return []string{"rescan"}
	}
	return []string{}
}

func (r *Rejection) Error() string {
	message := "lifecycle request rejected: " + r.Reason
	if r.Path != "" {
		message += " (" + r.Path + ")"
	}
	if r.Cause != nil {
		message += ": " + r.Cause.Error()
	}
	return message
}

// Is makes a rejection an ErrRejected.
func (r *Rejection) Is(target error) bool { return target == ErrRejected }

// Unwrap is the cause.
func (r *Rejection) Unwrap() error { return r.Cause }

// decide is the one step of a decision along a table (DESIGN 5.3): the state
// want when the cell names it. A guard that refuses (refuse non-nil) is a
// refusal the cell must allow; the table's own refusal joins it, so the caller
// sees both. A decision for an outcome the cell does not name is ErrTarget.
func decide[S, E comparable](t *table.Table[S, E], from S, ev E, want S, refuse error) (S, error) {
	outs, refusal := t.Step(from, ev)
	if refuse != nil {
		if refusal == nil {
			return from, fmt.Errorf("%w: %v x %v does not refuse (%w)", ErrTarget, from, ev, refuse)
		}
		return from, fmt.Errorf("%w: %w", refuse, refusal)
	}
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %v x %v, wanted %v", ErrTarget, from, ev, want)
}

// Take asks a table whether event ev is taken in state from and leads to state
// to: the link DESIGN 5.3 asks of every store function that changes a state
// column. The error is the table's *table.Refusal when the cell refuses and
// has no such outcome.
func Take[S, E comparable](t *table.Table[S, E], from S, ev E, to S) error {
	_, err := decide(t, from, ev, to, nil)
	return err
}

// Refused reports whether err is a refusal of a cell.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// UniqueIDs is the identifiers of a selection without repeats and without the
// nil one, in the order of their text (legacy: uniqueIDs).
func UniqueIDs(ids []id.ID) []id.ID {
	seen := make(map[id.ID]bool, len(ids))
	out := make([]id.ID, 0, len(ids))
	for _, v := range ids {
		if !v.IsZero() && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sortIDs(out)
	return out
}

func sortIDs(ids []id.ID) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j].String() < ids[j-1].String(); j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
}

// Claim keys: what a trash action claims for its run (trash-claim K1). A key
// is a string so one claim can hold every kind at once.

// EntryKey is the claim of an entry.
func EntryKey(entry id.ID) string { return "entry:" + entry.String() }

// TrashKey is the claim of a trash record.
func TrashKey(trash id.ID) string { return "trash:" + trash.String() }

// AssetKey is the claim of an Asset.
func AssetKey(asset id.ID) string { return "asset:" + asset.String() }

// RebuildKey is the claim of one Repository's trash rebuild.
func RebuildKey(repository id.ID) string { return "rebuild:" + repository.String() }

// TargetKey is the claim of a restore target path; paths compare lower-cased,
// as the old claim did.
func TargetKey(repository id.ID, path string) string {
	return "target:" + repository.String() + ":" + strings.ToLower(path)
}
