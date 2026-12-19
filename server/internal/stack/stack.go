// Package stack is the pure domain of presentation stacks (DESIGN 5.4, INV-22):
// the state table of the machine asset-stack, the relation a component takes
// in its media item, and every decision the store applies in one write
// transaction: the structural merge of RAW and JPEG files and of edited
// versions (decided on capture times only, B22), burst clustering, live photo
// pairing, creating a manual stack, removing a member, and the normalization
// that keeps a stack from ever being degenerate. This package touches no file
// and no database.
package stack

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrNotFound is a stack that does not exist for the asked asset (legacy:
	// ErrStackNotFound), mapped to 404.
	ErrNotFound = errors.New("stack not found")
	// ErrAlreadyStacked is a manual stack asked for a media item that already
	// belongs to a stack (legacy: ErrAssetAlreadyStacked), mapped to 409.
	ErrAlreadyStacked = errors.New("media item already belongs to a stack")
	// ErrTooFew is a manual stack of fewer than two media items.
	ErrTooFew = errors.New("a stack needs at least 2 media items")
	// ErrScopeDiffers is a manual stack whose members do not share one owner
	// and one Repository: the old normalization dissolved it and the request
	// failed (B7, problem row stack/owners-differ).
	ErrScopeDiffers = errors.New("stacked media items differ in owner or repository")
	// ErrNoMediaItem is an Asset that is a component of no media item the
	// caller sees.
	ErrNoMediaItem = errors.New("the asset has no media item")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("stack: the cell does not take that state")
)

// Kind is asset_stacks.stack_kind, the closed set of the schema's CHECK. It
// never changes after the stack is created (E51).
type Kind string

// The kinds.
const (
	KindManual Kind = "manual"
	KindBurst  Kind = "burst"
)

// Valid reports whether k is one of the closed set.
func (k Kind) Valid() bool { return k == KindManual || k == KindBurst }

// State is a state of asset-stack; its text is the row label of the machine file.
type State string

// States of asset-stack.
const (
	Absent State = "Absent"
	Manual State = "manual"
	Burst  State = "burst"
)

// StateOf is the state of an instance of kind k: Absent for none.
func StateOf(k Kind) State {
	switch k {
	case KindManual:
		return Manual
	case KindBurst:
		return Burst
	}
	return Absent
}

// Event is an event of asset-stack; its text is the column of the machine file.
type Event string

// Events of asset-stack.
const (
	EvCreateManual      Event = "create-manual"
	EvDetectBurstNew    Event = "detect-burst-new"
	EvDetectBurstExtend Event = "detect-burst-extend"
	EvRemoveMember      Event = "remove-member"
	EvNormalize         Event = "normalize"
	EvStructuralMerge   Event = "structural-merge"
	EvDeleteStack       Event = "delete-stack"
	EvRepositoryDelete  Event = "repository-delete"
	EvMemberPurged      Event = "member-purged"
	EvRestart           Event = "restart"
)

// Item is a media item as the stack decisions read it. Owner is 0 and
// Repository the zero id for none.
type Item struct {
	ID         id.ID
	Owner      owner.UserID
	Repository id.ID
}

// Refused reports a refusal of a cell: the old statement matched no row or
// the guard said no, which a store treats as nothing to do or maps itself.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// take is one step of a table towards want: the state want when the cell
// names it; otherwise the table's refusal when the cell refuses, and ErrTarget
// when it does not. It never answers from on a shortcut (DESIGN 5.3).
func take(from State, ev Event, want State) (State, error) {
	outs, refusal := Table.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %s x %s, wanted %s", ErrTarget, from, ev, want)
}

// refuse is the refusal of the cell of (from, ev), for a guard that chose it
// among the cell's outcomes: as, wrapping the table's *table.Refusal, when
// Step gives the cell a refusal; ErrTarget when it gives none, so a guard
// never refuses where its table does not (DESIGN 5.3).
func refuse(from State, ev Event, as error) error {
	if _, refusal := Table.Step(from, ev); refusal != nil {
		return fmt.Errorf("%w: %w", as, refusal)
	}
	return fmt.Errorf("%w: %s x %s does not refuse", ErrTarget, from, ev)
}

// KindOf is the kind a stack in state s is stored with: the stack_kind a
// create binds is the stepped state's, never a constant (DESIGN 5.3,
// amendment 443). Absent has none.
func KindOf(s State) Kind {
	switch s {
	case Manual:
		return KindManual
	case Burst:
		return KindBurst
	case Absent:
	}
	return ""
}
