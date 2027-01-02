package duplicate

import (
	"encoding/json"
	"fmt"
	"slices"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

// AlbumLink is a membership of an Asset: the album and when it was added, in
// microseconds.
type AlbumLink struct {
	Album int64 `json:"album"`
	Added int64 `json:"added"`
}

// TagLink is a tag on an Asset.
type TagLink struct {
	Tag        int64   `json:"tag"`
	Confidence float64 `json:"confidence"`
	Source     string  `json:"source"`
}

// KeeperFacts is everything of a keeper that a merge can change.
type KeeperFacts struct {
	Holder
	Albums []AlbumLink
	Tags   []TagLink
}

// TagChange is a tag a merge put on the keeper: Was is the keeper's own link of
// the tag, nil when it had none.
type TagChange struct {
	Was *TagLink `json:"was,omitempty"`
	Now TagLink  `json:"now"`
}

// RatingChange is the rating a merge gave the keeper; Was is nil for none.
type RatingChange struct {
	Was *int64 `json:"was,omitempty"`
	Now int64  `json:"now"`
}

// Changes is what a merge did, kept with the merged group so that an undo can
// take it back: the members it moved to the trash, and what it changed of its
// keeper. One that was in the trash before is not listed; neither is one that an
// earlier try of the merge, which failed after its Delete, moved there.
type Changes struct {
	Trashed     []id.ID       `json:"trashed,omitempty"`
	Albums      []AlbumLink   `json:"albums,omitempty"`
	Tags        []TagChange   `json:"tags,omitempty"`
	Rating      *RatingChange `json:"rating,omitempty"`
	Liked       bool          `json:"liked,omitempty"`
	Description string        `json:"description,omitempty"`
}

// ChangesOf compares the keeper before and after the writes of a merge, which
// only add: an album, a tag or a better link of one, a higher rating, a like, a
// description where there was none.
func ChangesOf(before, after KeeperFacts) Changes {
	var c Changes
	for _, a := range after.Albums {
		if !slices.Contains(before.Albums, a) {
			c.Albums = append(c.Albums, a)
		}
	}
	for _, t := range after.Tags {
		if slices.Contains(before.Tags, t) {
			continue
		}
		change := TagChange{Now: t}
		if i := slices.IndexFunc(before.Tags, func(b TagLink) bool { return b.Tag == t.Tag }); i >= 0 {
			change.Was = &before.Tags[i]
		}
		c.Tags = append(c.Tags, change)
	}
	if after.Rating != nil && (before.Rating == nil || *before.Rating != *after.Rating) {
		c.Rating = &RatingChange{Was: before.Rating, Now: *after.Rating}
	}
	c.Liked = after.Liked && !before.Liked
	if before.Description == "" {
		c.Description = after.Description
	}
	return c
}

// Since is what is left of the changes to the keeper: those it still has as the
// merge made them. A later change of the user stays, unless it set the very
// value the merge had given, which cannot be told apart.
func (c Changes) Since(now KeeperFacts) Changes {
	var left Changes
	for _, a := range c.Albums {
		if slices.Contains(now.Albums, a) {
			left.Albums = append(left.Albums, a)
		}
	}
	for _, t := range c.Tags {
		if slices.Contains(now.Tags, t.Now) {
			left.Tags = append(left.Tags, t)
		}
	}
	if c.Rating != nil && now.Rating != nil && *now.Rating == c.Rating.Now {
		left.Rating = c.Rating
	}
	left.Liked = c.Liked && now.Liked
	if c.Description != "" && now.Description == c.Description {
		left.Description = c.Description
	}
	return left
}

// WithoutDescription is the specific metadata document without its description.
func WithoutDescription(specific string) (string, error) {
	flat := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(specific), &flat); err != nil {
		return "", fmt.Errorf("specific metadata is not an object: %w", err)
	}
	delete(flat, "description")
	out, err := json.Marshal(flat)
	return string(out), err
}

// UndoFacts are the facts an undo decides on: before the Restore, and again in
// the write after it.
type UndoFacts struct {
	// Visible is false for a group that does not exist or that the caller's
	// scope does not see.
	Visible bool
	Group   Group
	Members []Member
	// Trash is true when the trash is registered.
	Trash bool
}

// whole reports that a merged group can be taken back whole: no member was
// purged (a purged Asset leaves the group's rows, not its count) and the keeper
// is an active Asset.
func whole(g Group, members []Member) bool {
	return int64(len(members)) == g.AssetCount && slices.ContainsFunc(members, func(m Member) bool {
		return m.Asset == g.Keeper && m.Lifecycle == asset.LifecycleActive
	})
}

// inTrash is the members an undo restores: those the merge moved to the trash
// that are still there.
func inTrash(g Group, members []Member) []id.ID {
	var out []id.ID
	for _, m := range members {
		if g.Changes != nil && m.Lifecycle == asset.LifecycleTrashed && slices.Contains(g.Changes.Trashed, m.Asset) {
			out = append(out, m.Asset)
		}
	}
	return out
}

// CanUndo reports whether the group is a merge that can be undone now.
func CanUndo(g Group, members []Member) bool {
	return g.Status == Merged && whole(g, members) && !g.Superseded
}

// DecideUndo is the undo column up to the Restore. The answer is the Assets to
// restore, which may be none.
func DecideUndo(f UndoFacts) ([]id.ID, error) {
	switch {
	case !f.Visible:
		return nil, refuse(Absent, EvUndo, reasonNotFound, ErrNotFound)
	case f.Group.Status != Merged:
		return nil, refuse(f.Group.Status, EvUndo, reasonNotMerged, ErrNotMerged)
	case !whole(f.Group, f.Members):
		return nil, refuse(Merged, EvUndo, reasonUndoGone, ErrUndoGone)
	case f.Group.Superseded:
		return nil, refuse(Merged, EvUndo, reasonSuperseded, ErrSuperseded)
	case !f.Trash:
		return nil, refuse(Merged, EvUndo, reasonUndoNoTrash, ErrNoTrash)
	}
	return inTrash(f.Group, f.Members), nil
}

// RefuseRestore is the refusal of merged x undo when the Restore refuses the
// duplicates: the trash's own error, wrapped. A nil error is no refusal.
func RefuseRestore(err error) error {
	if err == nil {
		return nil
	}
	return refuse(Merged, EvUndo, reasonRestoreRefused, err)
}

// DecideUndoWrite is the undo column in the write transaction, after the
// Restore. The answer is the state to write. It does not ask whether the members
// are active: a file restored with another time waits for its hash first.
func DecideUndoWrite(f UndoFacts) (State, error) {
	switch {
	case !f.Visible:
		return Absent, refuse(Absent, EvUndo, reasonNotFound, ErrNotFound)
	case f.Group.Status != Merged:
		return f.Group.Status, refuse(f.Group.Status, EvUndo, reasonNotMerged, ErrNotMerged)
	case !whole(f.Group, f.Members):
		return Merged, refuse(Merged, EvUndo, reasonUndoGone, ErrUndoGone)
	case f.Group.Superseded:
		return Merged, refuse(Merged, EvUndo, reasonSuperseded, ErrSuperseded)
	}
	return take(Merged, EvUndo, Pending)
}
