package stack

import (
	"sort"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// StructuralGap is the longest pause between two captures of one logical
// picture (legacy: stackMaxTimeGap).
const StructuralGap = 5 * time.Second

// Candidate is a photo Asset as structural detection reads it.
type Candidate struct {
	Asset     id.ID
	Item      id.ID
	Owner     owner.UserID
	Filename  string
	Relation  asset.Relation
	Taken     time.Time // zero: no capture time read yet
	Upload    time.Time // the time clustering falls back to without a capture time
	Component int       // order of the row in the query, the tie of the sort
}

// Cluster is files that are one logical picture: the same stem (or an
// anchored numbered iteration of it) captured within StructuralGap of each
// other.
type Cluster struct {
	BaseName string
	Members  []Candidate
	// HasAnchoredIteration: the cluster holds the unsuffixed original and a
	// numbered iteration of it.
	HasAnchoredIteration bool
}

// Merges reports whether the cluster is merged into one media item: it holds a
// RAW file or an anchored edited iteration (legacy: AutoDetectStacks).
func (c Cluster) Merges() bool {
	if c.HasAnchoredIteration {
		return true
	}
	for _, m := range c.Members {
		if MergeRelation(m.Filename) == asset.RelRawOriginal {
			return true
		}
	}
	return false
}

// Clusters groups candidates into logical pictures (legacy: timeCluster). A
// numeric suffix is an edit marker only when the unsuffixed original is among
// the candidates, so scan-001.jpg and scan-002.jpg stay apart. A candidate
// with no capture time is clustered at its upload time, as the old server did
// (legacy: service.go:126-134, 150-153, 171-176). The edited-version decision (DecideEditedPair) alone is decided on
// capture times only (B22, DESIGN 12).
func Clusters(candidates []Candidate) []Cluster {
	timed := make([]Candidate, len(candidates))
	for i, c := range candidates {
		if c.Taken.IsZero() {
			c.Taken = c.Upload
		}
		timed[i] = c
	}
	return clusters(timed)
}

// clusters groups candidates whose Taken is the time to cluster on.
func clusters(timed []Candidate) []Cluster {
	type key struct {
		owner owner.UserID
		name  string
	}
	stems := make(map[key]bool, len(timed))
	for _, c := range timed {
		stems[key{c.Owner, stem(c.Filename)}] = true
	}
	groups := map[key][]Candidate{}
	var order []key
	for _, c := range timed {
		k := key{c.Owner, stem(c.Filename)}
		if base, ok := iterationBase(c.Filename); ok && stems[key{c.Owner, base}] {
			k = key{c.Owner, base}
		}
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], c)
	}
	var out []Cluster
	for _, k := range order {
		group := groups[k]
		if len(group) < 2 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool {
			if !group[i].Taken.Equal(group[j].Taken) {
				return group[i].Taken.Before(group[j].Taken)
			}
			return group[i].Component < group[j].Component
		})
		start := 0
		for i := 1; i <= len(group); i++ {
			if i < len(group) && group[i].Taken.Sub(group[i-1].Taken) <= StructuralGap {
				continue
			}
			if i-start >= 2 {
				members := append([]Candidate(nil), group[start:i]...)
				anchor, iteration := false, false
				for _, m := range members {
					anchor = anchor || stem(m.Filename) == k.name
					if base, ok := iterationBase(m.Filename); ok && base == k.name {
						iteration = true
					}
				}
				out = append(out, Cluster{BaseName: k.name, Members: members, HasAnchoredIteration: anchor && iteration})
			}
			start = i
		}
	}
	return out
}

// DecideEditedPair reports whether original and edited are one logical
// picture, an original and its numbered edit: "name.jpg" and "name-2.jpg"
// captured within StructuralGap. It is decided on capture times only: there is
// no upload time among its inputs (B22), and a file whose capture time is not
// read yet is never paired.
func DecideEditedPair(original, edited Candidate) bool {
	if original.Owner != edited.Owner {
		return false
	}
	if original.Taken.IsZero() || edited.Taken.IsZero() {
		return false
	}
	for _, c := range clusters([]Candidate{original, edited}) {
		if c.HasAnchoredIteration {
			return true
		}
	}
	return false
}

// MergeTarget is the member whose media item keeps its record in a merge: the
// first JPEG, else the first member (legacy: mergeStructuralMediaItemTx).
func MergeTarget(members []Candidate) Candidate {
	for _, m := range members {
		if MergeRelation(m.Filename) == asset.RelJPEGOriginal {
			return m
		}
	}
	return members[0]
}

// StackPosition is the membership of a media item in a stack.
type StackPosition struct {
	Stack    id.ID
	State    State
	Position int64
}

// MergePlan is what a structural merge does with the presentation stacks of
// the items it merges.
type MergePlan struct {
	// Skip: the items belong to different stacks; the merge is not made at all.
	Skip bool
	// To is the state the first stack is in after the event, from Step.
	To State
	// Keep is the one shared membership to move onto the target item.
	Keep *StackPosition
}

// DecideMerge is event structural-merge of the stacks the merged items belong
// to (legacy: service.go:507-536): items of two stacks are never merged; one
// shared membership moves to the target item at its position; none changes
// nothing. The caller normalizes the kept stack afterwards.
func DecideMerge(memberships []StackPosition) (MergePlan, error) {
	switch len(memberships) {
	case 0:
		_, err := take(Absent, EvStructuralMerge, Absent)
		return MergePlan{}, err
	case 1:
		m := memberships[0]
		if _, err := take(m.State, EvStructuralMerge, m.State); err != nil {
			return MergePlan{}, err
		}
		return MergePlan{Keep: &m}, nil
	}
	// Two stacks: the merge is skipped, and each stack still takes the event
	// (cell asset-stack.md:58-59, unchanged) like any other outcome.
	to := Absent
	for i, m := range memberships {
		st, err := take(m.State, EvStructuralMerge, m.State)
		if err != nil {
			return MergePlan{}, err
		}
		if i == 0 {
			to = st
		}
	}
	return MergePlan{Skip: true, To: to}, nil
}
