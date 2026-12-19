package media

import (
	"errors"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/storage"
)

// AvailabilityFacts are what the catalog alone says of an Asset's copies (legacy:
// assets.Availability reads no file).
type AvailabilityFacts struct {
	Lifecycle asset.LifecycleState
	// Copies is the reachability of the Repository of every file entry of the
	// Asset, whatever the entry's state.
	Copies []storage.ReachState
}

// Availability is INV-16: the typed refusal of an Asset whose original cannot
// be opened now, nil when it can. A copy in a reachable (active) Repository
// makes it not offline; otherwise an Asset all of whose copies are in
// unreachable Repositories is offline, before it is trashed or missing, and an
// Asset with no entry at all is neither (legacy: allOffline needs an entry).
// Every open of an original calls it (media/ops).
func Availability(f AvailabilityFacts) error {
	offline := len(f.Copies) > 0
	for _, r := range f.Copies {
		if r == storage.ReachActive {
			offline = false
		}
	}
	var code problem.Code
	switch {
	case offline:
		code = problem.AssetOffline
	case f.Lifecycle == asset.LifecycleTrashed:
		code = problem.AssetTrashed
	case f.Lifecycle == asset.LifecycleMissing:
		code = problem.AssetMissing
	default:
		return nil
	}
	return problem.Refuse(code, errors.New("asset unavailable"))
}
