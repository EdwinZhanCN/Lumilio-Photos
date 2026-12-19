package asset

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
)

// Vanish is what a walk does with an entry whose file it proved absent
// (events A6 to A8 of repository-entry).
type Vanish int

const (
	// VanishMissing keeps the entry as missing: its Asset has no other copy,
	// so it keeps its metadata (A6). A scan never deletes an Asset's last entry.
	VanishMissing Vanish = iota + 1
	// VanishDrop deletes the entry (A7): a directory, an unbound file, a file
	// whose Asset is present elsewhere (a move or a copy) or has a trashed twin
	// at the path.
	VanishDrop
)

// VanishFacts are what DecideVanish reads.
type VanishFacts struct {
	Kind         EntryKind
	Bound        bool // the entry has an Asset
	OtherPresent bool // the Asset has another present entry
	TrashedTwin  bool // the Asset has a trashed entry at the same path key
}

// DecideVanish chooses between A6 and A7 (legacy: storage/scan/walk.go
// 790-826, repository_scan_index.sql HasOtherPresentRepositoryEntry and
// HasTrashedRepositoryEntryAtPath).
func DecideVanish(f VanishFacts) Vanish {
	if f.Kind == File && f.Bound && !f.OtherPresent && !f.TrashedTwin {
		return VanishMissing
	}
	return VanishDrop
}

// VanishEvent is the event a vanish decision raises on an entry that was
// reached by a vanished path (A6, A7) or by a kind change (A8 takes the same
// cells' rule).
func VanishEvent(v Vanish) EntryEvent {
	if v == VanishMissing {
		return EntryOnA6VanishedSoleCopy
	}
	return EntryOnA7VanishedDropped
}

// ErrNoOutcome is a decision whose cell has no outcome it needs and no
// refusal: the table and the code disagree, a design error.
var ErrNoOutcome = errors.New("asset: the cell has no such outcome")

// VanishStep is a vanish's outcome on one entry.
type VanishStep struct {
	Event EntryEvent // A8 as raised; else A6 or A7 as DecideVanish chooses from the facts
	To    EntryState // EntryMissing or EntryGone; the entry's own state when nothing is written
}

// DecideVanishStep decides the walk's vanish (A6, A7 or A8) of an entry in
// from. moved is whether the entry's revision is not the one the walk read:
// a writer outside the scan committed in the window (an upload's
// known-content bind, B4; a Delete then a Restore, C1 then C2), and the old
// compare-and-swap missed and wrote nothing (legacy:
// storage/scan/walk.go:791-826); the step is then the cell's -> from or its
// refusal (amendment 492). Otherwise an A6 or A7 is replaced by the event
// DecideVanish chooses from f and leads to missing (A6) or (gone) (A7); an A8
// takes the same choice, except on a missing row, which the kind change
// does not match (-> missing, walk.go:527). Every outcome comes from
// EntryTable.Step: a refusal is ErrRefused wrapping the cell's reason, a
// cell without the outcome wanted is ErrNoOutcome.
func DecideVanishStep(from EntryState, ev EntryEvent, moved bool, f VanishFacts) (VanishStep, error) {
	if ev != EntryOnA6VanishedSoleCopy && ev != EntryOnA7VanishedDropped && ev != EntryOnA8KindChanged {
		return VanishStep{}, fmt.Errorf("%w: event %q is not a vanish", ErrNoOutcome, ev)
	}
	choice := DecideVanish(f)
	if ev != EntryOnA8KindChanged {
		ev = VanishEvent(choice)
	}
	want := EntryMissing
	if choice == VanishDrop {
		want = EntryGone
	}
	if moved || (ev == EntryOnA8KindChanged && from == EntryMissing) {
		want = from
	}
	outs, refusal := EntryTable.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return VanishStep{Event: ev, To: want}, nil
		}
	}
	if refusal != nil {
		return VanishStep{}, fmt.Errorf("%w: %w", ErrRefused, refusal)
	}
	return VanishStep{}, fmt.Errorf("%w: %s x %s does not lead to %s", ErrNoOutcome, from, ev, want)
}

// RestoredState is the state a restored entry takes (C2): present when the
// file at the restored path has the tuple the row had when it was trashed
// (size and mtime; ctime and file id change with the move), else
// pending_hash, and the hash pass binds by content (amendment 017).
func RestoredState(trashed, restored Stat) EntryState {
	if trashed.SameTuple(restored) {
		return EntryPresent
	}
	return EntryPendingHash
}
