package trash

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
)

// TrashedEntry is a trashed file entry of a selected Asset.
type TrashedEntry struct {
	Entry      id.ID
	Repository id.ID
	Asset      id.ID
	TrashID    id.ID
	Path       string
}

// RestoreFacts is everything DecideRestore reads: the selection in the order
// of UniqueIDs and the trashed entries of those Assets.
type RestoreFacts struct {
	Assets  []id.ID
	Trashed []TrashedEntry
}

// RestorePlan is a Restore decided before any disk is read: the entries to
// move out, the Repositories to open and the keys to claim.
type RestorePlan struct {
	AssetIDs     []id.ID
	Entries      []TrashedEntry
	Repositories []id.ID
	Keys         []string
}

// DecideRestore refuses the whole request when a selected Asset has no file in
// the trash (not_trashed); else every trashed entry is to move (legacy:
// Service.Restore before the journal).
func DecideRestore(f RestoreFacts) (RestorePlan, error) {
	trashed := map[id.ID]bool{}
	plan := RestorePlan{AssetIDs: f.Assets, Entries: f.Trashed}
	var repositories []id.ID
	for _, e := range f.Trashed {
		trashed[e.Asset] = true
		repositories = append(repositories, e.Repository)
		plan.Keys = append(plan.Keys, EntryKey(e.Entry), TrashKey(e.TrashID))
	}
	for _, a := range f.Assets {
		if !trashed[a] {
			return RestorePlan{}, &Rejection{Reason: ReasonNotTrashed, Asset: a, Cause: errors.New("the Asset has no file in the trash")}
		}
	}
	plan.Repositories = UniqueIDs(repositories)
	return plan, nil
}

// MaxRestoreAttempts bounds the names RestoreTarget tries.
const MaxRestoreAttempts = 1000

// RestoreCandidate is the attempt'th name for a file restored beside its
// original path: the original, then "name (restored).ext", then
// "name (restored N).ext" with N the attempt number from 2.
func RestoreCandidate(original string, attempt int) string {
	if attempt <= 0 {
		return original
	}
	dir, name := path.Split(original)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if attempt == 1 {
		return dir + stem + " (restored)" + ext
	}
	return fmt.Sprintf("%s%s (restored %d)%s", dir, stem, attempt, ext)
}

// ErrNoFreeName is a restore that found no free name beside the original.
var ErrNoFreeName = errors.New("trash: no free name for the restored file")

// RestoreTarget is the first free name for a restored file (INV-28): the
// original path when taken(original) is false, else the first free sibling.
// taken answers true for a path that exists or that another restore has
// reserved, and may reject a candidate that is not a media path with its own
// error, which ends the search.
func RestoreTarget(original string, taken func(candidate string) (bool, error)) (string, error) {
	for attempt := range MaxRestoreAttempts {
		candidate := RestoreCandidate(original, attempt)
		busy, err := taken(candidate)
		if err != nil {
			return "", err
		}
		if !busy {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: no free name beside %s", ErrNoFreeName, original)
}
