package asset

import (
	"cmp"
	"slices"
)

// Relation is media_item_assets.relation: what a component is to its media item.
type Relation string

// The relations of the schema's CHECK.
const (
	RelOriginal       Relation = "original"
	RelAlternative    Relation = "alternative"
	RelComponent      Relation = "component"
	RelPreview        Relation = "preview"
	RelRawOriginal    Relation = "raw_original"
	RelJPEGOriginal   Relation = "jpeg_original"
	RelEditedVersion  Relation = "edited_version"
	RelLivePhotoStill Relation = "live_photo_still"
	RelLivePhotoVideo Relation = "live_photo_video"
)

// Relations lists every relation.
var Relations = []Relation{RelOriginal, RelAlternative, RelComponent, RelPreview, RelRawOriginal, RelJPEGOriginal,
	RelEditedVersion, RelLivePhotoStill, RelLivePhotoVideo}

// Valid reports whether r is one of the closed set.
func (r Relation) Valid() bool { return slices.Contains(Relations, r) }

// Assigned reports whether stack or live-photo matching gave the relation:
// a metadata reconcile never overwrites it (legacy: ReconcileMediaItemComponentRelation).
func (r Relation) Assigned() bool {
	return r == RelLivePhotoStill || r == RelLivePhotoVideo || r == RelEditedVersion
}

// rank is the preference of a relation for the primary (legacy trigger order).
func (r Relation) rank() int {
	switch r {
	case RelJPEGOriginal:
		return 0
	case RelLivePhotoStill:
		return 1
	case RelEditedVersion:
		return 2
	case RelRawOriginal:
		return 3
	case RelOriginal, RelAlternative, RelComponent, RelPreview, RelLivePhotoVideo:
	}
	return 4
}

// Member is one component of a media item as the primary is chosen from it.
type Member struct {
	AssetID   string
	Relation  Relation
	Position  int64
	CreatedAt int64 // microseconds
	Lifecycle LifecycleState
}

// TODO(port): the old ORDER BY left a tie after created_at to the engine; the
// asset id ends it here so the primary is a function of the members.
//
// order is the old ORDER BY: relation rank, position, created_at; the asset
// id ends it so the choice is a function of the members (the old SQL left a
// tie to the engine).
func order(a, b Member) int {
	return cmp.Or(
		cmp.Compare(a.Relation.rank(), b.Relation.rank()),
		cmp.Compare(a.Position, b.Position),
		cmp.Compare(a.CreatedAt, b.CreatedAt),
		cmp.Compare(a.AssetID, b.AssetID),
	)
}

// PickPrimary is the primary of a media item after a member's lifecycle
// changed: the best active member, and the current primary when no member is
// active (legacy trigger asset_lifecycle_state_changed: the UPDATE applies
// only when COALESCE(best active, primary) differs from the primary).
func PickPrimary(members []Member, current string) string {
	var best *Member
	for i := range members {
		m := &members[i]
		if m.Lifecycle != LifecycleActive {
			continue
		}
		if best == nil || order(*m, *best) < 0 {
			best = m
		}
	}
	if best == nil {
		return current
	}
	return best.AssetID
}

// RepickPrimary is the primary of a media item whose primary was purged:
// the best member, an active one before any other (legacy: lifecycle/purge.go
// "re-pick media item primaries"). ok is false for a media item with no member.
func RepickPrimary(members []Member) (assetID string, ok bool) {
	var best *Member
	for i := range members {
		m := &members[i]
		if best == nil {
			best = m
			continue
		}
		ma, ba := m.Lifecycle != LifecycleActive, best.Lifecycle != LifecycleActive
		if ma != ba {
			if !ma {
				best = m
			}
			continue
		}
		if order(*m, *best) < 0 {
			best = m
		}
	}
	if best == nil {
		return "", false
	}
	return best.AssetID, true
}
