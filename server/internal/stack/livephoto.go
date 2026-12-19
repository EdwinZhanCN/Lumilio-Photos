package stack

import (
	"fmt"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// LiveRow is a still or a motion Asset that carries a content identifier and
// whose media item has no live-photo component yet.
type LiveRow struct {
	Owner      owner.UserID
	Asset      id.ID
	Type       asset.Type
	Item       id.ID
	Identifier string
}

// LivePair is one still and its motion, joined by one content identifier.
type LivePair struct {
	Photo, Video id.ID
	Identifier   string
}

// ContentIdentifier is an identifier as stored: without trailing NULs.
func ContentIdentifier(v string) string { return strings.TrimRight(v, "\x00") }

// LivePairs pairs the rows of one Repository (legacy:
// runLivePhotoConsistencyWithQueries): per owner and identifier, exactly one
// photo and one video make a pair; more than one of either leaves the
// identifier alone. Pairs come in the order their identifier first appears.
func LivePairs(rows []LiveRow) []LivePair {
	type pair struct {
		identifier string
		photo      id.ID
		video      id.ID
		ambiguous  bool
	}
	pairs := map[string]*pair{}
	var order []string
	for _, r := range rows {
		k := fmt.Sprintf("%d:%s", r.Owner, r.Identifier)
		p, ok := pairs[k]
		if !ok {
			p = &pair{identifier: ContentIdentifier(r.Identifier)}
			pairs[k] = p
			order = append(order, k)
		}
		switch r.Type {
		case asset.Photo:
			if !p.photo.IsZero() {
				p.ambiguous = true
				continue
			}
			p.photo = r.Asset
		case asset.Video:
			if !p.video.IsZero() {
				p.ambiguous = true
				continue
			}
			p.video = r.Asset
		case asset.Audio:
		}
	}
	var out []LivePair
	for _, k := range order {
		p := pairs[k]
		if p.ambiguous || p.photo.IsZero() || p.video.IsZero() {
			continue
		}
		out = append(out, LivePair{Photo: p.photo, Video: p.video, Identifier: p.identifier})
	}
	return out
}

// LiveJoin is what joining a pair does.
type LiveJoin struct {
	// Skip: the two assets already share a media item, or both items are
	// stacked (two independently stacked items are never combined).
	Skip bool
	// To is the state a stacked item's stack is in after the event, from Step.
	To State
	// Stacks are the stacks of the two items, to normalize after the join.
	Stacks []StackPosition
}

// DecideLiveJoin is event structural-merge of a live photo join: the still's
// item takes the video as a component and the video's item goes. sameItem says
// both assets are components of one item already; stacked is how many of the
// two items are in a stack and stacks their memberships, one per stack.
func DecideLiveJoin(sameItem bool, stacked int, stacks []StackPosition) (LiveJoin, error) {
	if sameItem {
		return LiveJoin{Skip: true}, nil
	}
	if stacked > 1 {
		// Two independently stacked items are never combined, and each stack
		// still takes the event (cell asset-stack.md:58-59, unchanged).
		j := LiveJoin{Skip: true}
		for i, st := range stacks {
			to, err := take(st.State, EvStructuralMerge, st.State)
			if err != nil {
				return LiveJoin{}, err
			}
			if i == 0 {
				j.To = to
			}
		}
		return j, nil
	}
	if len(stacks) == 0 {
		_, err := take(Absent, EvStructuralMerge, Absent)
		return LiveJoin{}, err
	}
	if _, err := take(stacks[0].State, EvStructuralMerge, stacks[0].State); err != nil {
		return LiveJoin{}, err
	}
	return LiveJoin{Stacks: stacks}, nil
}
