package policy

import (
	"errors"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/storage"
)

// Original is what LifecycleFS.ProveUnavailable answered for the registered
// path: a proof (absent, unmarked, corrupt or newer marker, another identity),
// ErrAvailable wrapping a read error (Inaccessible), or the bare ErrAvailable
// (online: neither field set).
type Original struct {
	Unavailable  proof.Unavailable
	Inaccessible bool
}

// ErrOriginalOnline is storage/original-online: the registered Repository is
// still at its registered path.
var ErrOriginalOnline = errors.New("registered repository is still online at its original path")

// ErrInvalid is a proof of another Repository, or a valid proof with
// Inaccessible set (a caller bug, never a state of the disk).
var ErrInvalid = errors.New("storage: the original's reading is not a proof of this repository")

// DecideReconnect is admitReconnect (legacy: repo_reconnect.go:450-490,
// original_identity.go). f is the row's facts as read (OriginalInaccessible
// false). In this order: a valid proof that does not cover repo, or a valid
// proof with Inaccessible, is ErrInvalid. With Inaccessible,
// f.OriginalInaccessible is set; with a valid proof, reachability "active"
// reads "offline". The verdict is DeriveActions(f).Verdict(ActionReconnect):
// allowed is nil when the proof is valid, else ErrOriginalOnline; withheld by
// exactly [original_available] is ErrOriginalOnline; otherwise an
// *Unavailable. So nil is returned only with a valid proof of repo.
func DecideReconnect(repo id.ID, f Facts, o Original) error {
	valid := o.Unavailable.Valid()
	if valid && (!o.Unavailable.Covers(repo) || o.Inaccessible) {
		return ErrInvalid
	}
	if o.Inaccessible {
		f.OriginalInaccessible = true
	}
	if valid && f.Reachability == storage.ReachActive {
		f.Reachability = storage.ReachOffline
	}
	v := DeriveActions(f).Verdict(ActionReconnect)
	switch {
	case v.Allowed():
		if valid {
			return nil
		}
		return ErrOriginalOnline
	case len(v.Blockers) == 1 && v.Blockers[0] == BlockerOriginalAvailable:
		return ErrOriginalOnline
	}
	return &Unavailable{Subject: "repository", Action: ActionReconnect, Blockers: v.Blockers, Alternatives: v.Alternatives}
}
