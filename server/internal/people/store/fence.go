package store

import (
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
)

// RebuildFence is the only writer of the one fence row of the people rebuild
// (DESIGN 6.6, amendments 004, 012, 013). The row names its rebuild; an apply
// of face results reads it inside its own transaction (Faces.Replace).
type RebuildFence struct{}

// Set is the first transaction of a rebuild (`loading`): the fence is set
// naming it, replacing whatever fence there is, the stale one of an ended
// rebuild included (the cells `done x start` and `failed x start`).
func (RebuildFence) Set(scope owner.Scope, f people.Fence) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if !scope.Valid() || f.Rebuild.IsZero() {
			return struct{}{}, notFound("rebuild")
		}
		return struct{}{}, setFence(tx, setFenceParams{RebuildID: f.Rebuild.String(), SetAt: db.TimeOf(tx.Now())})
	}
}

// Clear is the clearing write of a rebuild on every way out: it deletes the row
// only while it still names f's rebuild id, so the late clear of a failed
// rebuild cannot remove the fence of the next one (amendments 013, 564). It
// reports whether a row went.
func (RebuildFence) Clear(scope owner.Scope, f people.Fence) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		if !scope.Valid() {
			return false, nil
		}
		n, err := clearFence(tx, clearFenceParams{RebuildID: f.Rebuild.String()})
		return n > 0, err
	}
}

// ClearAll is startup step 6: a fence a dead process left is removed, whatever
// it names. It reports whether a row went.
func (RebuildFence) ClearAll(scope owner.Scope) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		if !scope.IsSystem() {
			return false, nil
		}
		n, err := clearAllFences(tx)
		return n > 0, err
	}
}

// Get is the fence, nil for none.
func (RebuildFence) Get(scope owner.Scope) db.Read[*people.Fence] {
	return func(q db.Query) (*people.Fence, error) {
		if !scope.Valid() {
			return nil, nil
		}
		return readFence(q)
	}
}

func readFence(q db.Query) (*people.Fence, error) {
	r, err := getFence(q)
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rebuild, err := parseID(r.RebuildID)
	return &people.Fence{Rebuild: rebuild}, err
}

// checkFence is the Decide of an apply (DESIGN 6.6): the fence read in the
// apply's own transaction, then people.DecideApply; a stale fence is removed
// here and the apply goes on, any other refuses it with ErrRebuildRunning.
func checkFence(tx db.Tx, ended []people.Fence) error {
	f, err := readFence(tx)
	if err != nil {
		return err
	}
	apply, err := people.DecideApply(f, ended)
	if err != nil {
		return err
	}
	if apply.ClearStale {
		_, err = clearFence(tx, clearFenceParams{RebuildID: f.Rebuild.String()})
	}
	return err
}
