package stack

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// BurstGap is the longest pause between two frames of a burst found by file
// name and time (legacy: burstMaxTimeGap).
const BurstGap = time.Second

// Burst minimums: an EXIF-identified burst needs two frames, one found by file
// name and time three (legacy: service.go:713-719).
const (
	MinExifBurst = 2
	MinTimeBurst = 3
)

// BurstCandidate is a photo media item that is in no stack, as burst
// detection reads it.
type BurstCandidate struct {
	Item       id.ID
	Owner      owner.UserID
	Repository id.ID
	Filename   string
	Taken      time.Time // zero for none
	Upload     time.Time
	Camera     string
	BurstID    string
}

// BurstCluster is the frames of one burst under its group key.
type BurstCluster struct {
	GroupKey string
	Members  []BurstCandidate
}

func (c BurstCandidate) effective() time.Time {
	if !c.Taken.IsZero() {
		return c.Taken
	}
	return c.Upload
}

func sortBurst(group []BurstCandidate) {
	sort.SliceStable(group, func(i, j int) bool {
		l, r := group[i].effective(), group[j].effective()
		if l.Equal(r) {
			return group[i].Filename < group[j].Filename
		}
		return l.Before(r)
	})
}

// filenameSequence splits "IMG_0042.CR3" into its lower-cased prefix and its
// trailing number.
func filenameSequence(filename string) (prefix string, n int64, ok bool) {
	m := sequencePattern.FindStringSubmatch(strings.ToLower(withoutExt(filename)))
	if m == nil || strings.TrimSpace(m[1]) == "" {
		return "", 0, false
	}
	v, err := strconv.ParseInt(m[2], 10, 64)
	return m[1], v, err == nil
}

// BurstClusters finds bursts (legacy: burstClusters): first by the burst
// identifier the camera wrote, then, among the frames left, runs of at least
// three consecutive file numbers of one camera taken within BurstGap of each
// other. Clusters come in group-key order; the keys are "exif:<owner>:<id>"
// and "time:<owner>:<camera>:<prefix>:<first capture in milliseconds>".
func BurstClusters(candidates []BurstCandidate) []BurstCluster {
	consumed := map[id.ID]bool{}
	exact := map[string][]BurstCandidate{}
	for _, c := range candidates {
		if strings.TrimSpace(c.BurstID) == "" {
			continue
		}
		k := fmt.Sprintf("%d:%s", detectionOwner(c.Owner), strings.TrimSpace(c.BurstID))
		exact[k] = append(exact[k], c)
	}
	var out []BurstCluster
	for k, group := range exact {
		sortBurst(group)
		out = append(out, BurstCluster{GroupKey: "exif:" + k, Members: group})
		for _, m := range group {
			consumed[m.Item] = true
		}
	}
	type fallbackKey struct {
		owner          int64
		camera, prefix string
	}
	fallback := map[fallbackKey][]BurstCandidate{}
	for _, c := range candidates {
		if consumed[c.Item] || c.Taken.IsZero() || strings.TrimSpace(c.Camera) == "" {
			continue
		}
		prefix, _, ok := filenameSequence(c.Filename)
		if !ok {
			continue
		}
		k := fallbackKey{detectionOwner(c.Owner), strings.ToLower(c.Camera), prefix}
		fallback[k] = append(fallback[k], c)
	}
	for k, group := range fallback {
		sortBurst(group)
		start := 0
		for i := 1; i <= len(group); i++ {
			more := false
			if i < len(group) {
				_, prev, _ := filenameSequence(group[i-1].Filename)
				_, cur, _ := filenameSequence(group[i].Filename)
				gap := group[i].Taken.Sub(group[i-1].Taken)
				more = gap >= 0 && gap <= BurstGap && cur == prev+1
			}
			if more {
				continue
			}
			if i-start >= MinTimeBurst {
				members := append([]BurstCandidate(nil), group[start:i]...)
				out = append(out, BurstCluster{
					GroupKey: fmt.Sprintf("time:%d:%s:%s:%d", k.owner, k.camera, k.prefix, members[0].Taken.UnixMilli()),
					Members:  members,
				})
			}
			start = i
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GroupKey < out[j].GroupKey })
	return out
}

// detectionOwner is the owner part of a group key; -1 for no owner.
func detectionOwner(u owner.UserID) int64 {
	if u <= 0 {
		return -1
	}
	return int64(u)
}

// Existing is the burst stack a group key already names.
type Existing struct {
	Stack State // Burst; the zero value means none
	ID    id.ID
	// Next is the position after the stack's last member.
	Next int64
}

// BurstAction says what persisting a cluster does.
type BurstAction uint8

// The actions.
const (
	// BurstSkip: no stack for the key and too few frames: nothing is written.
	BurstSkip BurstAction = iota
	// BurstNew creates a burst stack.
	BurstNew
	// BurstExtend appends the frames to the stack of the key.
	BurstExtend
)

// BurstPlan is the decision for one cluster.
type BurstPlan struct {
	Action BurstAction
	// Create is set for BurstNew.
	Create Create
	// Stack and Positions are set for BurstExtend: the first position and the
	// stack.
	Stack id.ID
	First int64
	Items []id.ID
}

// DecideBurst is events detect-burst-extend and detect-burst-new for one
// cluster (legacy: persistBurstClusterTx). A key that already has a burst
// stack is extended with every frame, however few; a new stack needs the
// minimum of its key's kind. Only a new stack counts as created.
func DecideBurst(cluster BurstCluster, existing *Existing) (BurstPlan, error) {
	if len(cluster.Members) == 0 {
		return BurstPlan{Action: BurstSkip}, nil
	}
	items := make([]id.ID, len(cluster.Members))
	for i, m := range cluster.Members {
		items[i] = m.Item
	}
	if existing != nil {
		if _, err := take(existing.Stack, EvDetectBurstExtend, Burst); err != nil {
			return BurstPlan{}, err
		}
		return BurstPlan{Action: BurstExtend, Stack: existing.ID, First: existing.Next, Items: items}, nil
	}
	need := MinTimeBurst
	if strings.HasPrefix(cluster.GroupKey, "exif:") {
		need = MinExifBurst
	}
	if len(cluster.Members) < need {
		return BurstPlan{Action: BurstSkip}, nil
	}
	to, err := take(Absent, EvDetectBurstNew, Burst)
	if err != nil {
		return BurstPlan{}, err
	}
	first := cluster.Members[0]
	return BurstPlan{Action: BurstNew, Create: Create{
		To: to, Kind: KindOf(to), Owner: first.Owner, Repository: first.Repository, Cover: first.Item,
		Members: items, GroupKey: cluster.GroupKey,
	}}, nil
}
