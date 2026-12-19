package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"

	"lumilio.dev/server/internal/kernel/id"
)

// Pins: durable widgets, a frozen snapshot of a ref or a live plan that replays
// on hydration (legacy: server/internal/agent/pins).

// Pin modes (the states of agent-pin-mode that a stored row can hold).
const (
	PinModeFrozen = "frozen"
	PinModeLive   = "live"
)

// Hydration sources a pin answers with (pins.go:239-265).
const (
	SourceLiveReplay     = "live_replay"
	SourceFrozenFallback = "frozen_fallback"
	SourceFrozenSnapshot = "frozen_snapshot"
)

// Fallback reasons of a live pin served from its snapshot (pins.go:226-236).
const (
	FallbackInvalidPlan            = "invalid_plan"
	FallbackUnsupportedPlanVersion = "unsupported_plan_version"
	FallbackReplayFailed           = "replay_failed"
)

// Layout is the react-grid-layout cell of a pin.
type Layout struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// WithDefaults gives a non-positive width or height the default span.
func (l Layout) WithDefaults() Layout {
	if l.W <= 0 {
		l.W = DefaultPinSpan
	}
	if l.H <= 0 {
		l.H = DefaultPinSpan
	}
	return l
}

// replayOps are the producer ops a live pin may replay.
var replayOps = []string{"filter_assets", "search_semantic", "search_text", "search_people"}

// IsReplayable reports whether a plan is a self-contained producer expression
// of the owner's, in the current versions, with no parents, so it can run again
// without session refs (pins.isReplayable).
func IsReplayable(p Plan, user int64) bool {
	if p.SchemaVersion != PlanSchemaVersion || p.ToolVersion != PlanToolVersion ||
		p.AuthorizationScope.UserID != user || p.CreationPolicyVersion != PolicyVersion {
		return false
	}
	return slices.Contains(replayOps, p.Op) && len(p.Parents) == 0
}

// PinMode is the mode a create stores: live only when it was asked for and the
// plan replays, frozen otherwise, silently (events CL, CN, CF; pins.go:105-108).
func PinMode(requested string, plan Plan, user int64) (string, error) {
	state := PinFrozen
	event := PinOnCFCreateFrozen
	switch {
	case requested == PinModeLive && IsReplayable(plan, user):
		state, event = PinLive, PinOnCLCreateLiveReplayable
	case requested == PinModeLive:
		event = PinOnCNCreateLiveNonreplayable
	}
	if _, err := take(PinTable, PinAbsent, event, state); err != nil {
		return "", err
	}
	return string(state), nil
}

// PinOf is the state of a pin row: its stored mode, or absent.
func PinOf(found bool, mode string) (PinState, error) {
	if !found {
		return PinAbsent, nil
	}
	switch mode {
	case PinModeFrozen:
		return PinFrozen, nil
	case PinModeLive:
		return PinLive, nil
	}
	return "", fmt.Errorf("%w: pin mode %q", ErrInvalid, mode)
}

// Hydration is what to do to serve a pin's Assets.
type Hydration struct {
	// Replay says the plan is to run again; false serves the snapshot.
	Replay bool
	// Fallback is the reason a live pin is served from its snapshot when the
	// replay is not tried or fails.
	Fallback string
}

// DecideHydration is the choice at the start of a hydration (pins.go:228-265):
// a frozen pin serves its snapshot, a live pin replays its plan when the plan
// decodes and is replayable, and otherwise serves the snapshot with the reason.
// An absent pin is ErrNotFound.
func DecideHydration(from PinState, plan json.RawMessage, user int64) (Hydration, error) {
	switch from {
	case PinFrozen:
		if _, err := take(PinTable, from, PinOnHFHydrateFail, PinFrozen); err != nil {
			return Hydration{}, err
		}
		return Hydration{}, nil
	case PinLive:
		var p Plan
		reason := FallbackInvalidPlan
		if err := json.Unmarshal(plan, &p); err == nil {
			reason = FallbackUnsupportedPlanVersion
			if IsReplayable(p, user) {
				return Hydration{Replay: true, Fallback: FallbackReplayFailed}, nil
			}
		}
		return Hydration{Fallback: reason}, nil
	case PinAbsent:
	}
	_, err := take(PinTable, from, PinOnHOHydrateOk, from)
	return Hydration{}, fmt.Errorf("%w: %w", ErrNotFound, err)
}

// HydrationSource is the source a hydration reports once the replay has been
// tried: live_replay when it worked, frozen_fallback when a live pin fell back,
// frozen_snapshot for a frozen pin.
func HydrationSource(from PinState, replayed bool) string {
	switch {
	case from == PinLive && replayed:
		return SourceLiveReplay
	case from == PinLive:
		return SourceFrozenFallback
	}
	return SourceFrozenSnapshot
}

// CheckSnapshot refuses a snapshot of more Assets than a ref or pin holds.
func CheckSnapshot(ids []id.ID) error {
	if len(ids) > MaxSnapshotSize {
		return fmt.Errorf("%w: a snapshot holds at most %d Assets", ErrInvalid, MaxSnapshotSize)
	}
	return nil
}

// InterpolatedPercentile is the value at fraction of a sorted slice with linear
// interpolation between neighbours (pins.interpolatedPercentile). The slice
// must not be empty.
func InterpolatedPercentile(sorted []float64, fraction float64) float64 {
	if len(sorted) == 1 || fraction <= 0 {
		return sorted[0]
	}
	if fraction >= 1 {
		return sorted[len(sorted)-1]
	}
	position := fraction * float64(len(sorted)-1)
	low, high := int(math.Floor(position)), int(math.Ceil(position))
	if low == high {
		return sorted[low]
	}
	weight := position - float64(low)
	return sorted[low]*(1-weight) + sorted[high]*weight
}

// QualityKept is the replay of min_quality_percentile (pins.go replayFilter): of
// ids, keep those whose score is at least the percentile of the scores that
// exist; an id with no score is dropped, and no score at all keeps nothing. A
// percentile outside 1..99 is ErrInvalid.
func QualityKept(ids []id.ID, score map[id.ID]float64, percentile float64) ([]id.ID, error) {
	if percentile < 1 || percentile > 99 {
		return nil, fmt.Errorf("%w: invalid quality percentile", ErrInvalid)
	}
	var values []float64
	for _, v := range score {
		values = append(values, v)
	}
	if len(values) == 0 {
		return nil, nil
	}
	sort.Float64s(values)
	cut := InterpolatedPercentile(values, percentile/100)
	kept := make([]id.ID, 0, len(ids))
	for _, a := range ids {
		if s, ok := score[a]; ok && s >= cut {
			kept = append(kept, a)
		}
	}
	return kept, nil
}
