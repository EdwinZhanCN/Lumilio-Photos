package storage

import (
	"fmt"
	"math"

	"lumilio.dev/server/internal/kernel/table"
)

const minimumCapacitySafetyMargin uint64 = 512 << 20 // 512 MiB

// CapacitySafetyMargin is the write reserve kept on a Repository's volume:
// 5% of the volume, at least 512 MiB. Diagnostics explain the same threshold
// the write gate enforces.
func CapacitySafetyMargin(totalBytes uint64) uint64 {
	margin := totalBytes / 20
	if margin < minimumCapacitySafetyMargin {
		return minimumCapacitySafetyMargin
	}
	return margin
}

// PathInfo is what an inspection of a Repository's directory observed.
type PathInfo struct {
	Writable       bool
	CapacityKnown  bool
	TotalBytes     uint64
	AvailableBytes uint64
}

// CapacityDecision is the verdict of the capacity gate for one write.
type CapacityDecision struct {
	// Inspected is false for the zero decision of a lookup that failed.
	Inspected      bool
	Allowed        bool
	CapacityKnown  bool
	Writable       bool
	ExpectedBytes  uint64
	SafetyMargin   uint64
	RequiredBytes  uint64
	AvailableBytes uint64
	TotalBytes     uint64
}

// DecideCapacity is the pre-write gate: a directory not writable refuses; a
// volume of unknown size allows (it is never invented as low space); a known
// one needs the expected bytes plus the reserve.
func DecideCapacity(info PathInfo, expectedBytes uint64) CapacityDecision {
	d := CapacityDecision{
		Inspected: true, Allowed: true, CapacityKnown: info.CapacityKnown, Writable: info.Writable,
		ExpectedBytes: expectedBytes, AvailableBytes: info.AvailableBytes, TotalBytes: info.TotalBytes,
	}
	if !info.Writable {
		d.Allowed = false
		return d
	}
	if !info.CapacityKnown {
		return d
	}
	margin := CapacitySafetyMargin(info.TotalBytes)
	d.SafetyMargin = margin
	if expectedBytes > math.MaxUint64-margin {
		d.RequiredBytes = math.MaxUint64
	} else {
		d.RequiredBytes = expectedBytes + margin
	}
	d.Allowed = d.AvailableBytes >= d.RequiredBytes
	return d
}

// CapacityAction is what the capacity monitor does to one active Repository.
type CapacityAction uint8

// The actions.
const (
	CapacityLeave  CapacityAction = iota // nothing changes
	CapacityPause                        // idle -> paused / low_space (capacity-short)
	CapacityResume                       // paused / low_space -> idle (capacity-recovered)
)

// DecideCapacityPass is one Repository's step of the monitor pass (the old
// ReconcileRepositoryCapacity): it never resumes a pause that is not
// low_space, since a pause may be an administrator's or a lifecycle gate.
func DecideCapacityPass(activity ActivityState, info PathInfo) CapacityAction {
	d := DecideCapacity(info, 0)
	if activity.Paused() {
		if activity == ActivityPausedLowSpace && d.CapacityKnown && d.Writable && d.Allowed {
			return CapacityResume
		}
		return CapacityLeave
	}
	if d.Writable && d.Allowed {
		return CapacityLeave
	}
	return CapacityPause
}

// CapacityLook is the look that found a Repository's volume short and takes
// the event capacity-short (repository-activity): the 30-second or boot pass,
// which pauses an unwritable directory too, or the pre-write check, which on
// a directory not writable returns ErrRepositoryReadOnly before any pause
// (legacy: capacity_guard.go:63-64, amendment 487).
type CapacityLook struct {
	PreWrite bool
	Writable bool
}

// DecideCapacityShort is the outcome of capacity-short for a row, read from
// the cell by Step: `paused / low_space` from `idle` when the row is active
// and the look pauses; else the row's own state, written as nothing. An idle
// row that is not active is not paused (the old pause was guarded
// `reachability = 'active'` and its miss dropped, repositories.sql:126,
// capacity_guard.go:66-67), nor is one the pre-write check found not writable
// (capacity_guard.go:63-64, amendment 487). A held row and `paused /
// low_space` stay as they are. `paused / maintenance` and `paused / manual`
// are refused by the cell: the answer is the row's own state and the table's
// refusal. Any other error says the wanted state is not an outcome of the
// cell, a table that no longer matches this function.
func DecideCapacityShort(activity ActivityState, reach ReachState, look CapacityLook) (ActivityState, error) {
	want := activity
	if activity == ActivityIdle && reach == ReachActive && (!look.PreWrite || look.Writable) {
		want = ActivityPausedLowSpace
	}
	outs, refusal := ActivityTable.Step(activity, ActivityOnCapacityShort)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return o.State, nil
		}
	}
	if refusal != nil && len(outs) == 0 {
		return activity, refusal
	}
	return activity, fmt.Errorf("storage: capacity-short in %v: %v is not an outcome of the cell", activity, want)
}
