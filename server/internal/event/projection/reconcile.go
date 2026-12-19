package projection

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/id"
)

// Prior is one active event as the last publish left it, with what the
// reconciliation needs to keep its identity.
type Prior struct {
	ID    id.ID
	Media []id.ID
	// Start and End are the stored range; Coordinate is not stored, so the
	// geographic third of the score is 0 for a prior (legacy: loadPublished).
	Start, End    time.Time
	CoverOverride id.ID
	TitleOverride *string
	Hidden        bool
	// HasUserState is a cover override, a title override or hidden.
	HasUserState bool
	CreatedAt    time.Time
}

// Assignment gives one segment its event; Reused is a retained identity.
type Assignment struct {
	Event   id.ID
	Segment int
	Reused  bool
}

// Reconciliation is the identities of one projection: every segment has an
// event, and an old event with overlap that kept no segment is redirected.
type Reconciliation struct {
	Assignments []Assignment
	Redirects   []event.Redirect
}

type scoredPair struct {
	old, segment int
	score        float64
	shared       int
	cover        bool
}

// Reconcile assigns stable identities with the events-v1 greedy contract
// (legacy: reconcile.go). newID is called in segment order, only for the
// segments that cannot keep an identity. Redirects carry Old and New only.
func Reconcile(old []Prior, segments []Segment, constraints []event.Constraint, policy Policy, newID func() id.ID) (Reconciliation, error) {
	var result Reconciliation
	oldByID := make(map[id.ID]int, len(old))
	for i := range old {
		oldByID[old[i].ID] = i
	}
	assignedOld := make([]bool, len(old))
	assignedSeg := make([]bool, len(segments))
	eventFor := make([]id.ID, len(segments))
	excluded := map[id.ID]map[id.ID]bool{}
	for _, c := range constraints {
		if c.Kind == event.ConstraintExclude {
			if excluded[c.Event] == nil {
				excluded[c.Event] = map[id.ID]bool{}
			}
			excluded[c.Event][c.Left] = true
		}
	}

	// Hard labels are assigned whatever the score.
	for si, seg := range segments {
		if seg.Hard.IsZero() {
			continue
		}
		oi, ok := oldByID[seg.Hard]
		if !ok || assignedOld[oi] {
			return Reconciliation{}, fmt.Errorf("%w: invalid hard event label", event.ErrConstraintConflict)
		}
		if containsAny(seg, excluded[seg.Hard]) {
			return Reconciliation{}, fmt.Errorf("%w: hard label violates exclude", event.ErrConstraintConflict)
		}
		assignedOld[oi], assignedSeg[si] = true, true
		eventFor[si] = seg.Hard
		result.Assignments = append(result.Assignments, Assignment{seg.Hard, si, true})
	}

	var pairs []scoredPair
	oldDegree := make([]int, len(old))
	segDegree := make([]int, len(segments))
	for oi := range old {
		if assignedOld[oi] {
			continue
		}
		for si := range segments {
			if assignedSeg[si] || containsAny(segments[si], excluded[old[oi].ID]) {
				continue
			}
			shared := sharedCount(old[oi].Media, segments[si].Media)
			if shared == 0 {
				continue
			}
			pairs = append(pairs, scoredPair{
				old: oi, segment: si, shared: shared,
				score: score(old[oi], segments[si], policy),
				cover: contains(segments[si].Media, old[oi].CoverOverride),
			})
			oldDegree[oi]++
			segDegree[si]++
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		a, b := pairs[i], pairs[j]
		if a.old == b.old && oldDegree[a.old] > 1 {
			// One old event, many segments.
			if a.cover != b.cover {
				return a.cover
			}
			if a.shared != b.shared {
				return a.shared > b.shared
			}
			if a.score != b.score {
				return a.score > b.score
			}
			return firstID(segments[a.segment]) < firstID(segments[b.segment])
		}
		if a.cover != b.cover {
			return a.cover
		}
		if old[a.old].HasUserState != old[b.old].HasUserState {
			return old[a.old].HasUserState
		}
		if a.score != b.score {
			return a.score > b.score
		}
		if a.shared != b.shared {
			return a.shared > b.shared
		}
		if !old[a.old].CreatedAt.Equal(old[b.old].CreatedAt) {
			return old[a.old].CreatedAt.Before(old[b.old].CreatedAt)
		}
		if old[a.old].ID != old[b.old].ID {
			return old[a.old].ID.String() < old[b.old].ID.String()
		}
		return firstID(segments[a.segment]) < firstID(segments[b.segment])
	})
	for _, p := range pairs {
		if assignedOld[p.old] || assignedSeg[p.segment] {
			continue
		}
		// The threshold applies only to an isolated one-to-one component.
		if oldDegree[p.old] == 1 && segDegree[p.segment] == 1 && p.score < policy.ReconcileThreshold {
			continue
		}
		ev := old[p.old].ID
		assignedOld[p.old], assignedSeg[p.segment] = true, true
		eventFor[p.segment] = ev
		result.Assignments = append(result.Assignments, Assignment{ev, p.segment, true})
	}
	for si := range segments {
		if assignedSeg[si] {
			continue
		}
		ev := newID()
		if ev.IsZero() {
			return Reconciliation{}, fmt.Errorf("%w: no identifier for a new event", event.ErrInvalid)
		}
		assignedSeg[si] = true
		eventFor[si] = ev
		result.Assignments = append(result.Assignments, Assignment{ev, si, false})
	}

	for oi := range old {
		if assignedOld[oi] {
			continue
		}
		target, bestShared, bestScore := -1, -1, -1.0
		for si := range segments {
			if containsAny(segments[si], excluded[old[oi].ID]) {
				continue
			}
			shared := sharedCount(old[oi].Media, segments[si].Media)
			sc := score(old[oi], segments[si], policy)
			if shared > bestShared || (shared == bestShared && sc > bestScore) ||
				(shared == bestShared && sc == bestScore && (target < 0 || firstID(segments[si]) < firstID(segments[target]))) {
				target, bestShared, bestScore = si, shared, sc
			}
		}
		if target < 0 || bestShared == 0 {
			// No factual overlap with the new topology: retired, never
			// redirected to something unrelated.
			continue
		}
		result.Redirects = append(result.Redirects, event.Redirect{Old: old[oi].ID, New: eventFor[target]})
	}
	sort.Slice(result.Assignments, func(i, j int) bool { return result.Assignments[i].Segment < result.Assignments[j].Segment })
	sort.Slice(result.Redirects, func(i, j int) bool { return result.Redirects[i].Old.String() < result.Redirects[j].Old.String() })
	return result, nil
}

// score is .7 Jaccard of the members, .2 IoU of the ranges and .1 closeness of
// the centroids (a prior has none, so that third is 0).
func score(old Prior, seg Segment, p Policy) float64 {
	inter := sharedCount(old.Media, seg.Media)
	union := len(old.Media) + len(seg.Media) - inter
	jaccard := 0.0
	if union > 0 {
		jaccard = float64(inter) / float64(union)
	}
	return .7*jaccard + .2*intervalIoU(old.Start, old.End, seg.Start, seg.End)
}

func intervalIoU(aStart, aEnd, bStart, bEnd time.Time) float64 {
	if aStart.Equal(aEnd) && bStart.Equal(bEnd) {
		if aStart.Equal(bStart) {
			return 1
		}
		return 0
	}
	start := aStart
	if bStart.After(start) {
		start = bStart
	}
	end := aEnd
	if bEnd.Before(end) {
		end = bEnd
	}
	inter := max(end.Sub(start), 0)
	us, ue := aStart, aEnd
	if bStart.Before(us) {
		us = bStart
	}
	if bEnd.After(ue) {
		ue = bEnd
	}
	union := ue.Sub(us)
	if union <= 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func sharedCount(left, right []id.ID) int {
	set := make(map[id.ID]bool, len(left))
	for _, m := range left {
		set[m] = true
	}
	n := 0
	for _, m := range right {
		if set[m] {
			n++
		}
	}
	return n
}

func containsAny(seg Segment, prohibited map[id.ID]bool) bool {
	for _, m := range seg.Media {
		if prohibited[m] {
			return true
		}
	}
	return false
}

func contains(values []id.ID, v id.ID) bool {
	if v.IsZero() {
		return false
	}
	for _, c := range values {
		if c == v {
			return true
		}
	}
	return false
}

func firstID(seg Segment) string {
	if len(seg.Media) == 0 {
		return ""
	}
	return seg.Media[0].String()
}

// Input is the owner's facts at one source revision: everything a projection
// reads, in one snapshot.
type Input struct {
	// Source is event_owner_state.source_revision when the snapshot was read.
	Source uint64
	// Owner is the owner's revision row and Pipeline the owner's projection
	// row, as the same snapshot held them; nil is no row. A delivery admits
	// itself against them (Admit) before it plans.
	Owner       *event.OwnerState
	Pipeline    *event.Pipeline
	Candidates  []Candidate
	Constraints []event.Constraint
	Prior       []Prior
}

// Planned is one event of a plan: a segment with the identity and the user's
// presentation it keeps.
type Planned struct {
	ID            id.ID
	Segment       Segment
	Retained      bool
	TitleOverride *string
	Hidden        bool
	// CoverOverride is the old override while it is still a member.
	CoverOverride id.ID
}

// Preview counts what a plan does (legacy: RebuildPreview).
type Preview struct {
	Retained, Created, Redirected, Events, Members int
}

// Plan is the complete deterministic replacement of one owner's events.
type Plan struct {
	Events    []Planned
	Redirects []event.Redirect
	Preview   Preview
}

// PlanProjection is segmentation, then reconciliation, then the presentation
// the retained events keep (legacy: prepareOwner, publishTx). It is pure: newID
// is its only source of anything new.
func PlanProjection(in Input, policy Policy, newID func() id.ID) (Plan, error) {
	segments, err := SegmentCandidates(in.Candidates, in.Constraints, policy)
	if err != nil {
		return Plan{}, err
	}
	rec, err := Reconcile(in.Prior, segments, in.Constraints, policy, newID)
	if err != nil {
		return Plan{}, err
	}
	prior := make(map[id.ID]Prior, len(in.Prior))
	for _, p := range in.Prior {
		prior[p.ID] = p
	}
	plan := Plan{Redirects: rec.Redirects}
	plan.Preview = Preview{Events: len(segments), Redirected: len(rec.Redirects)}
	for _, a := range rec.Assignments {
		seg := segments[a.Segment]
		pe := Planned{ID: a.Event, Segment: seg, Retained: a.Reused}
		if p, ok := prior[a.Event]; ok {
			pe.TitleOverride, pe.Hidden = p.TitleOverride, p.Hidden
			if contains(seg.Media, p.CoverOverride) {
				pe.CoverOverride = p.CoverOverride
			}
		}
		plan.Events = append(plan.Events, pe)
		plan.Preview.Members += len(seg.Media)
		if a.Reused {
			plan.Preview.Retained++
		} else {
			plan.Preview.Created++
		}
	}
	return plan, nil
}

// Evidence is the JSON object every automatic membership of one projection
// carries (legacy: publishTx).
func Evidence(run id.ID) string {
	b, _ := json.Marshal(map[string]any{"algorithm_version": event.AlgorithmVersion, "derivation_run_id": run.String()})
	return string(b)
}
