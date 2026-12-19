package storage

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
)

var reachabilities = []ReachState{ReachActive, ReachOffline, ReachIdentityError, ReachRecoveryRequired, ReachMaintenance}
var activities = []ActivityState{ActivityIdle, ActivityScanning, ActivityImporting, ActivityProcessing, ActivityPausedLowSpace, ActivityPausedMaintenance, ActivityPausedManual}

// world is one set of facts admission is a pure function of.
type world struct {
	reach ReachState
	act   ActivityState
	facts WriteFacts
}

func (w world) state() AdmissionState {
	return AdmissionOf(Upload(Repository{Reachability: w.reach, Activity: w.act}, w.facts))
}

func allWorlds() []world {
	var out []world
	for _, r := range reachabilities {
		for _, a := range activities {
			for bits := 0; bits < 16; bits++ {
				out = append(out, world{r, a, WriteFacts{
					Known: bits&1 != 0, Writable: bits&2 != 0, SpaceKnown: bits&4 != 0, LowSpace: bits&8 != 0,
				}})
			}
		}
	}
	return out
}

// event applies one column of repository-admission to a world.
func (w world) apply(e AdmissionEvent) world {
	switch e {
	case AdmissionOnReachabilityActive:
		w.reach = ReachActive
	case AdmissionOnReachabilityOffline:
		w.reach = ReachOffline
	case AdmissionOnReachabilityIdentityError:
		w.reach = ReachIdentityError
	case AdmissionOnReachabilityMaintenance:
		w.reach = ReachMaintenance
	case AdmissionOnPauseMaintenance:
		w.act = ActivityPausedMaintenance
	case AdmissionOnPauseLowSpace:
		w.act = ActivityPausedLowSpace
	case AdmissionOnPauseManual:
		w.act = ActivityPausedManual
	case AdmissionOnWriteFactsUnwritable:
		w.facts.Known, w.facts.Writable = true, false
	case AdmissionOnWriteFactsLowSpace:
		w.facts.SpaceKnown, w.facts.LowSpace = true, true
	case AdmissionOnFactsUnknown:
		w.facts = WriteFacts{}
	}
	return w
}

// Property: from the zero world, every transition the function makes along
// any walk of events is one the table allows. Two cells of the table are
// coarser than the function and are exempt, each for a reason the old code
// has too: a pause event replaces the one pause reason the row holds (a
// persisted maintenance pause is released only by maintenance-end, so the
// table's "busy stays busy" folds a second pause that cannot coexist), and
// facts-unknown retracts reasons that came from live facts, which the table's
// rows leave in place.
func TestAdmissionFunctionIsAWalkOfTheTable(t *testing.T) {
	start := world{reach: ReachActive, act: ActivityIdle}
	seen := map[world]bool{start: true}
	queue := []world{start}
	steps := 0
	for len(queue) > 0 {
		w := queue[0]
		queue = queue[1:]
		from := w.state()
		for _, e := range admissionTableEvents {
			next := w.apply(e)
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
			pause := e == AdmissionOnPauseLowSpace || e == AdmissionOnPauseManual || e == AdmissionOnPauseMaintenance
			if pause && w.act == ActivityPausedMaintenance && w.reach == ReachActive {
				continue
			}
			if e == AdmissionOnFactsUnknown && w.facts != (WriteFacts{}) {
				continue
			}
			steps++
			to := next.state()
			outs, refusal := AdmissionTable.Step(from, e)
			ok := false
			for _, o := range outs {
				if o.State == to {
					ok = true
				}
			}
			if !ok {
				t.Errorf("world %+v: %s --%s--> %s is not in the table (refusal %v)", w, from, e, to, refusal)
			}
		}
	}
	if steps < 500 {
		t.Fatalf("only %d transitions walked", steps)
	}
}

// The outcomes amendment 487 adds to repository-admission, which the walk
// from the zero world does not reach (no event writes recovery_required) or
// exempts (facts-unknown): every world of the row, under the event, is a
// state the cell names, and the cell's new outcomes are all reached.
func TestAdmissionNewOutcomesAreTableCells(t *testing.T) {
	cases := []struct {
		from AdmissionState
		ev   AdmissionEvent
		want []AdmissionState
	}{
		{AdmissionRecoveryRequired, AdmissionOnReachabilityActive,
			[]AdmissionState{AdmissionAllowed, AdmissionPaused, AdmissionLowSpace, AdmissionBusy, AdmissionReadOnly}},
		{AdmissionLowSpace, AdmissionOnFactsUnknown, []AdmissionState{AdmissionLowSpace, AdmissionAllowed}},
	}
	for _, c := range cases {
		reached := map[AdmissionState]bool{}
		for _, w := range allWorlds() {
			if w.state() != c.from {
				continue
			}
			to := w.apply(c.ev).state()
			reached[to] = true
			if err := Take(AdmissionTable, c.from, c.ev, to); err != nil {
				t.Errorf("world %+v: %s --%s--> %s is not in the table: %v", w, c.from, c.ev, to, err)
			}
		}
		for _, s := range c.want {
			if !reached[s] {
				t.Errorf("%s --%s--> %s: no world reaches it", c.from, c.ev, s)
			}
		}
	}
	// A facts-only low space with zero facts is allowed.
	w := world{reach: ReachActive, act: ActivityIdle, facts: WriteFacts{SpaceKnown: true, LowSpace: true}}
	if w.state() != AdmissionLowSpace || w.apply(AdmissionOnFactsUnknown).state() != AdmissionAllowed {
		t.Fatalf("facts-only low space: %s, then %s", w.state(), w.apply(AdmissionOnFactsUnknown).state())
	}
}

func TestAdmissionStatesAreAllReachable(t *testing.T) {
	seen := map[AdmissionState]bool{}
	for _, w := range allWorlds() {
		seen[w.state()] = true
	}
	for _, s := range admissionTableStates {
		if !seen[s] {
			t.Errorf("no world has state %s", s)
		}
	}
}

func TestUploadReasonsAreCumulativeAndOrdered(t *testing.T) {
	r := Repository{Reachability: ReachActive, Activity: ActivityPausedManual}
	d := Upload(r, WriteFacts{Known: true, Writable: false, SpaceKnown: true, LowSpace: true})
	want := []Reason{ReasonPaused, ReasonReadOnly, ReasonLowSpace}
	if fmt.Sprint(d.Reasons) != fmt.Sprint(want) || d.Allowed {
		t.Fatalf("reasons = %v allowed=%v, want %v", d.Reasons, d.Allowed, want)
	}
	if got := AdmissionOf(d); got != AdmissionPaused {
		t.Fatalf("dominant = %s, want paused before low_space and read_only", got)
	}
	if err := d.Refusal("photos"); !errors.Is(err, ErrRepositoryUploadPaused) {
		t.Fatalf("refusal = %v", err)
	}
}

func TestPauseReasonsOnlyApplyWhileActive(t *testing.T) {
	for _, a := range activities {
		for _, r := range reachabilities {
			d := Upload(Repository{Reachability: r, Activity: a}, WriteFacts{})
			if r != ReachActive && len(d.Reasons) != 1 {
				t.Errorf("reachability %s activity %s: reasons %v, want only the reachability's", r, a, d.Reasons)
			}
		}
	}
}

func TestUnknownReachabilityReadsAsOffline(t *testing.T) {
	d := OpenOriginal(Repository{Reachability: "bogus"})
	if d.Allowed || len(d.Reasons) != 1 || d.Reasons[0] != ReasonOffline {
		t.Fatalf("decision = %+v", d)
	}
}

func TestOpenOriginalIgnoresPauseAndFacts(t *testing.T) {
	d := OpenOriginal(Repository{Reachability: ReachActive, Activity: ActivityPausedManual})
	if !d.Allowed {
		t.Fatalf("a paused active repository must open originals: %+v", d)
	}
}

func TestAdmitMintsOnlyForAnAllowedDecision(t *testing.T) {
	rid := id.Nth(7)
	r := Repository{ID: rid, Name: "p", Reachability: ReachActive, Activity: ActivityImporting}
	p, err := Admit(r, WriteFacts{}, 3)
	if err != nil || !p.Covers(rid) || p.Generation() != 3 {
		t.Fatalf("Admit = %v, %v", p, err)
	}
	r.Reachability = ReachMaintenance
	if p, err := Admit(r, WriteFacts{}, 3); !errors.Is(err, ErrRepositoryBusy) || p.Valid() {
		t.Fatalf("maintenance admitted: %v, %v", p, err)
	}
	if p, err := Admit(Repository{}, WriteFacts{}, 1); err == nil || p.Valid() {
		t.Fatalf("a zero Repository was admitted")
	}
	r.Reachability = ReachActive
	if _, err := Admit(r, WriteFacts{Known: true}, 1); !errors.Is(err, ErrRepositoryReadOnly) {
		t.Fatalf("unwritable admitted: %v", err)
	}
}

func TestWriteFactsFromCapacity(t *testing.T) {
	if got := WriteFactsFromCapacity(CapacityDecision{}); got != (WriteFacts{}) {
		t.Fatalf("a failed lookup invented facts: %+v", got)
	}
	ro := DecideCapacity(PathInfo{Writable: false, CapacityKnown: true, TotalBytes: 1 << 40}, 0)
	if got := WriteFactsFromCapacity(ro); got.LowSpace || !got.Known || got.Writable {
		t.Fatalf("read-only volume: %+v", got)
	}
	low := DecideCapacity(PathInfo{Writable: true, CapacityKnown: true, TotalBytes: 1 << 40, AvailableBytes: 1}, 0)
	if got := WriteFactsFromCapacity(low); !got.LowSpace || !got.SpaceKnown {
		t.Fatalf("low space: %+v", got)
	}
	unknown := DecideCapacity(PathInfo{Writable: true}, 1<<50)
	if got := WriteFactsFromCapacity(unknown); got.SpaceKnown || got.LowSpace {
		t.Fatalf("unknown capacity became low space: %+v", got)
	}
}
