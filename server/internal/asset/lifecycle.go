package asset

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
)

// Assess is the lifecycle state the entries of one Asset give it, as the old
// triggers computed it (legacy: migration :2017-2095): active while any entry
// is present or pending_hash, else missing while any is missing, else trashed
// while any is trashed. ok is false when no entry says anything (no entry, or
// only unsupported ones): the CASE had no ELSE, the comparison was NULL and
// the Asset kept its state (L4).
func Assess(entries []EntryState) (state LifecycleState, ok bool) {
	var present, missing, trashed bool
	for _, e := range entries {
		switch e {
		case EntryPresent, EntryPendingHash:
			present = true
		case EntryMissing:
			missing = true
		case EntryTrashed:
			trashed = true
		case EntryNone, EntryUnsupported, EntryGone:
		}
	}
	switch {
	case present:
		return LifecycleActive, true
	case missing:
		return LifecycleMissing, true
	case trashed:
		return LifecycleTrashed, true
	}
	return "", false
}

// LifecycleEventOf is the event of the machine asset-lifecycle that
// recomputing to state next raises (L1 to L3).
func LifecycleEventOf(next LifecycleState) (LifecycleEvent, bool) {
	switch next {
	case LifecycleActive:
		return LifecycleOnL1RecomputeActive, true
	case LifecycleMissing:
		return LifecycleOnL2RecomputeMissing, true
	case LifecycleTrashed:
		return LifecycleOnL3RecomputeTrashed, true
	case LifecycleNone, LifecycleGone:
	}
	return "", false
}

// Recompute is what an entry write does to the Asset's lifecycle: the next
// state for the entries as they now are, and whether the column changes.
// The table is asked for every case; a refusal here means the Asset row does
// not exist or the state is outside the table, and nothing is written.
func Recompute(current LifecycleState, entries []EntryState) (next LifecycleState, changed bool, err error) {
	assessed, ok := Assess(entries)
	ev := LifecycleOnL4RecomputeNull
	if ok {
		ev, _ = LifecycleEventOf(assessed)
	}
	outs, refusal := LifecycleTable.Step(current, ev)
	if len(outs) != 1 || outs[0].Kind != table.To {
		if refusal != nil {
			return current, false, fmt.Errorf("%w: %w", ErrRefused, refusal)
		}
		return current, false, fmt.Errorf("%w: %s x %s has no next state", ErrRefused, current, ev)
	}
	return outs[0].State, outs[0].State != current, nil
}
