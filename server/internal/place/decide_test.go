package place

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

func refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// The cluster machine, every cell a store raises: (state, event, enabled) ->
// next state and whether the row is written, or the cell's refusal. "r" is a
// refusal, "same" an untouched row.
func TestDecideClusterEveryCell(t *testing.T) {
	type want struct {
		to    ClusterState
		touch bool
		r     bool
	}
	R := want{r: true}
	st := func(s ClusterState) want { return want{to: s, touch: true} }
	same := func(s ClusterState) want { return want{to: s} }
	states := []ClusterState{ClusterAbsent, ClusterPending, ClusterDisabled, ClusterCached, ClusterResolved, ClusterFailed}
	on := func(enabled bool, a, p, d, c, r, f want) map[ClusterState]want {
		return map[ClusterState]want{ClusterAbsent: a, ClusterPending: p, ClusterDisabled: d, ClusterCached: c, ClusterResolved: r, ClusterFailed: f}
	}
	type row struct {
		ev      ClusterEvent
		enabled bool
		cells   map[ClusterState]want
	}
	rows := []row{
		{ClusterOnClusterCreate, true, on(true, st(ClusterPending), R, R, R, R, R)},
		{ClusterOnClusterCreate, false, on(false, st(ClusterDisabled), R, R, R, R, R)},
		{ClusterOnTopologyUpdate, true, on(true, R, st(ClusterPending), st(ClusterPending), st(ClusterPending), st(ClusterPending), st(ClusterPending))},
		{ClusterOnTopologyUpdate, false, on(false, R, st(ClusterDisabled), st(ClusterDisabled), st(ClusterDisabled), st(ClusterDisabled), st(ClusterDisabled))},
		{ClusterOnCacheHit, true, on(true, R, st(ClusterCached), R, st(ClusterCached), R, R)},
		{ClusterOnProviderOk, true, on(true, R, st(ClusterResolved), R, R, R, R)},
		{ClusterOnProviderRetryable, true, on(true, R, st(ClusterPending), R, R, R, R)},
		{ClusterOnProviderFatal, true, on(true, R, st(ClusterFailed), R, R, R, R)},
		{ClusterOnGeocodingDisabled, false, on(false, same(ClusterAbsent), st(ClusterDisabled), same(ClusterDisabled), same(ClusterCached), same(ClusterResolved), st(ClusterDisabled))},
		{ClusterOnSourceChanged, true, on(true, same(ClusterAbsent), st(ClusterPending), st(ClusterPending), st(ClusterPending), st(ClusterPending), st(ClusterPending))},
		{ClusterOnUserAgentChanged, true, on(true, same(ClusterAbsent), st(ClusterPending), st(ClusterPending), same(ClusterCached), same(ClusterResolved), st(ClusterPending))},
		{ClusterOnClusterEmptied, true, on(true, R, st(ClusterAbsent), st(ClusterAbsent), st(ClusterAbsent), st(ClusterAbsent), st(ClusterAbsent))},
		{ClusterOnRestart, true, on(true, same(ClusterAbsent), same(ClusterPending), same(ClusterDisabled), same(ClusterCached), same(ClusterResolved), same(ClusterFailed))},
		{ClusterOnRepositoryDelete, true, on(true, same(ClusterAbsent), same(ClusterAbsent), same(ClusterAbsent), same(ClusterAbsent), same(ClusterAbsent), same(ClusterAbsent))},
	}
	for _, r := range rows {
		for _, from := range states {
			w := r.cells[from]
			got, err := DecideCluster(from, r.ev, ClusterFacts{Enabled: r.enabled})
			name := fmt.Sprintf("%v x %v (enabled %v)", from, r.ev, r.enabled)
			switch {
			case w.r:
				if !refused(err) || got.To != from || got.Touch {
					t.Errorf("%s: want the cell's refusal, got %+v, %v", name, got, err)
				}
			case err != nil:
				t.Errorf("%s: %v", name, err)
			case got.To != w.to || got.Touch != w.touch:
				t.Errorf("%s: got %+v, want to %v touch %v", name, got, w.to, w.touch)
			}
		}
	}
}

// An event no store raises is a programming error, not a refusal.
func TestDecideClusterRefusesAnUnknownEvent(t *testing.T) {
	if _, err := DecideCluster(ClusterPending, ClusterEvent("nope"), ClusterFacts{}); !errors.Is(err, ErrTarget) {
		t.Fatalf("got %v", err)
	}
}

// Invariant: whatever the decision is, a returned state is an outcome of the
// cell, except the one documented topology-update outcome.
func TestDecideClusterNeverLeavesTheCell(t *testing.T) {
	for _, from := range ClusterTable.States() {
		for _, ev := range ClusterTable.Events() {
			for _, enabled := range []bool{false, true} {
				eff, err := DecideCluster(from, ev, ClusterFacts{Enabled: enabled})
				if err != nil {
					if !refused(err) && !errors.Is(err, ErrTarget) {
						t.Errorf("%v x %v: %v", from, ev, err)
					}
					continue
				}
				outs, _ := ClusterTable.Step(from, ev)
				ok := false
				for _, o := range outs {
					ok = ok || (o.Kind == table.To && o.State == eff.To)
				}
				if !ok {
					t.Errorf("%v x %v (enabled %v) -> %v is not an outcome of the cell", from, ev, enabled, eff.To)
				}
			}
		}
	}
}

func TestClusterOf(t *testing.T) {
	if ClusterOf("") != ClusterAbsent || ClusterOf("resolved") != ClusterResolved {
		t.Fatal("ClusterOf")
	}
}

// ---------------------------------------------------------------------------

func prow(source, published int64, terminal string) *ProjectionRow {
	return &ProjectionRow{Source: source, Published: published, TerminalError: terminal}
}

func TestProjectionOf(t *testing.T) {
	for _, c := range []struct {
		r    *ProjectionRow
		want ProjectionState
	}{
		{nil, ProjectionAbsent},
		{prow(1, 0, ""), ProjectionDirty},
		{prow(3, 3, ""), ProjectionClean},
		{prow(3, 3, "late"), ProjectionClean},
		{prow(3, 1, "boom"), ProjectionTerminalFailed},
	} {
		if got := ProjectionOf(c.r); got != c.want {
			t.Errorf("%+v: %v, want %v", c.r, got, c.want)
		}
	}
	if !prow(2, 1, "").Due() || prow(2, 1, "x").Due() || prow(2, 2, "").Due() {
		t.Error("Due is source ahead of published with no terminal error")
	}
}

// location-projection x apply-partial, apply-complete, commit-stale and
// commit-duplicate, one case per outcome of each cell.
func TestDecideProjectionCommitEveryCell(t *testing.T) {
	const src = 4
	type c struct {
		name  string
		row   *ProjectionRow
		claim ProjectionClaim
		want  ProjectionCommit
	}
	cases := []c{
		// Absent: refused (OutcomeStale) for both applies; the stale and duplicate cells stay Absent.
		{"absent partial", nil, ProjectionClaim{Source: src, Version: src}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnApplyPartial, To: ProjectionAbsent}},
		{"absent complete", nil, ProjectionClaim{Source: src, Version: src, Complete: true}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnApplyComplete, To: ProjectionAbsent}},
		// dirty
		{"dirty partial", prow(src, 1, ""), ProjectionClaim{Source: src, Version: src}, ProjectionCommit{Outcome: CommitApplied, Event: ProjectionOnApplyPartial, To: ProjectionDirty, Apply: true}},
		{"dirty complete", prow(src, 1, ""), ProjectionClaim{Source: src, Version: src, Complete: true}, ProjectionCommit{Outcome: CommitApplied, Event: ProjectionOnApplyComplete, To: ProjectionClean, Apply: true, Publish: true}},
		{"dirty source moved", prow(src+1, 1, ""), ProjectionClaim{Source: src, Version: src, Complete: true}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnCommitStale, To: ProjectionDirty}},
		{"dirty version moved", prow(src, 1, ""), ProjectionClaim{Source: src, Version: src - 1}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnCommitStale, To: ProjectionDirty}},
		// clean
		{"clean complete is a duplicate", prow(src, src, ""), ProjectionClaim{Source: src, Version: src, Complete: true}, ProjectionCommit{Outcome: CommitDuplicate, Event: ProjectionOnCommitDuplicate, To: ProjectionClean}},
		{"clean partial is ignored", prow(src, src, ""), ProjectionClaim{Source: src, Version: src}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnApplyPartial, To: ProjectionClean}},
		{"clean stale", prow(src, src, ""), ProjectionClaim{Source: src - 1, Version: src - 1}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnCommitStale, To: ProjectionClean}},
		// terminal-failed
		{"terminal partial ignored", prow(src, 1, "boom"), ProjectionClaim{Source: src, Version: src}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnApplyPartial, To: ProjectionTerminalFailed}},
		{"terminal complete ignored", prow(src, 1, "boom"), ProjectionClaim{Source: src, Version: src, Complete: true}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnApplyComplete, To: ProjectionTerminalFailed}},
		{"terminal stale", prow(src+1, 1, "boom"), ProjectionClaim{Source: src, Version: src}, ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnCommitStale, To: ProjectionTerminalFailed}},
	}
	for _, tc := range cases {
		got, err := DecideProjectionCommit(tc.row, tc.claim)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDecideProjectionRequestAndMarkDirty(t *testing.T) {
	for _, from := range ProjectionTable.States() {
		want := ProjectionDirty
		if from == ProjectionAbsent {
			want = ProjectionAbsent
		}
		for name, f := range map[string]func(ProjectionState) (ProjectionState, error){
			"rebuild-request": DecideProjectionRequest, "mark-dirty": DecideProjectionMarkDirty,
		} {
			if got, err := f(from); err != nil || got != want {
				t.Errorf("%s from %v: %v, %v", name, from, got, err)
			}
		}
	}
}

// Amendment 495: a delivery whose source revision is not the row's takes the
// cell's -> s and writes nothing; at the row's revision a dirty or
// terminal-failed row writes; a clean or absent row refuses, moved or not.
func TestDecideProjectionTerminal(t *testing.T) {
	for _, c := range []struct {
		name  string
		row   *ProjectionRow
		src   int64
		msg   string
		want  ProjectionState
		write bool
		r     bool
		inv   bool
	}{
		{"absent", nil, 3, "x", ProjectionAbsent, false, true, false},
		{"dirty", prow(3, 1, ""), 3, "x", ProjectionTerminalFailed, true, false, false},
		{"dirty moved", prow(4, 1, ""), 3, "x", ProjectionDirty, false, false, false},
		{"terminal overwrites", prow(3, 1, "old"), 3, "new", ProjectionTerminalFailed, true, false, false},
		{"terminal moved", prow(4, 1, "old"), 3, "new", ProjectionTerminalFailed, false, false, false},
		{"clean refuses", prow(3, 3, ""), 3, "x", ProjectionClean, false, true, false},
		{"clean moved refuses", prow(4, 4, ""), 3, "x", ProjectionClean, false, true, false},
		{"no message", prow(3, 1, ""), 3, "", ProjectionDirty, false, false, true},
		{"no revision", prow(3, 1, ""), 0, "x", ProjectionDirty, false, false, true},
	} {
		got, write, err := DecideProjectionTerminal(c.row, c.src, c.msg)
		switch {
		case c.inv:
			if !errors.Is(err, ErrIncomplete) || write {
				t.Errorf("%s: %v, %v", c.name, write, err)
			}
		case c.r:
			if !refused(err) || got != c.want || write {
				t.Errorf("%s: %v, %v, %v", c.name, got, write, err)
			}
		case err != nil || got != c.want || write != c.write:
			t.Errorf("%s: %v, %v, %v", c.name, got, write, err)
		default:
			from := ProjectionOf(c.row)
			if !amongTo(ProjectionTable, from, ProjectionOnTerminalFailure, got) {
				t.Errorf("%s: %v is not an outcome of %v x terminal-failure", c.name, got, from)
			}
		}
	}
}

func TestDecideProjectionRetry(t *testing.T) {
	for from, want := range map[ProjectionState]ProjectionState{
		ProjectionAbsent: ProjectionAbsent, ProjectionDirty: ProjectionDirty,
		ProjectionClean: ProjectionClean, ProjectionTerminalFailed: ProjectionDirty,
	} {
		if got, err := DecideProjectionRetry(from); err != nil || got != want {
			t.Errorf("%v: %v, %v", from, got, err)
		}
	}
}

func TestScopesPublished(t *testing.T) {
	if !ScopesPublished(nil) {
		t.Error("a receipt that names no scope completes")
	}
	if !ScopesPublished([]ScopeLink{{2, 2}, {1, 5}}) {
		t.Error("every scope published")
	}
	if ScopesPublished([]ScopeLink{{2, 2}, {3, 2}}) {
		t.Error("one scope behind")
	}
}

// ---------------------------------------------------------------------------

func rrow(source, version, applied uint64, terminal string) *ResolutionRow {
	return &ResolutionRow{Source: source, Version: version, Applied: applied, TerminalError: terminal}
}

func TestResolutionOf(t *testing.T) {
	for _, c := range []struct {
		r    *ResolutionRow
		want ResolutionState
	}{
		{nil, ResolutionAbsent},
		{rrow(1, 1, 0, ""), ResolutionPending},
		{rrow(1, 2, 1, ""), ResolutionPending},
		{rrow(1, 2, 2, ""), ResolutionApplied},
		{rrow(1, 2, 1, "boom"), ResolutionTerminalFailed},
		{rrow(1, 2, 2, "boom"), ResolutionTerminalFailed},
	} {
		if got := ResolutionOf(c.r); got != c.want {
			t.Errorf("%+v: %v, want %v", c.r, got, c.want)
		}
	}
}

// The five rows of the Deriving table.
func TestResolutionDue(t *testing.T) {
	for _, c := range []struct {
		name string
		row  *ResolutionRow
		rev  int64
		want bool
	}{
		{"absent", nil, 1, false},
		{"applied", rrow(1, 2, 2, ""), 1, false},
		{"terminal-failed", rrow(1, 2, 1, "x"), 1, false},
		{"pending at the revision", rrow(3, 2, 1, ""), 3, true},
		{"pending behind the revision", rrow(3, 2, 1, ""), 4, false},
	} {
		key, ok := ResolutionDue(c.row, c.rev)
		if ok != c.want {
			t.Errorf("%s: due %v, want %v", c.name, ok, c.want)
		}
		if ok && (key.Source != 3 || key.Version != 2) {
			t.Errorf("%s: key %+v", c.name, key)
		}
	}
}

func TestDecideResolutionRequestEveryState(t *testing.T) {
	for _, from := range ResolutionTable.States() {
		if got, err := DecideResolutionRequest(from); err != nil || got != ResolutionPending {
			t.Errorf("%v: %v, %v", from, got, err)
		}
	}
}

// location-resolution-pipeline x apply-partial, apply-complete, apply-disabled,
// commit-stale and commit-duplicate, one case per outcome of each cell.
func TestDecideResolutionCommitEveryCell(t *testing.T) {
	const rev, ver = 3, 5
	claim := func(complete bool) ResolutionClaim {
		return ResolutionClaim{Revision: rev, Version: ver, Complete: complete}
	}
	on := ResolutionFacts{RevisionMatches: true, Enabled: true}
	off := ResolutionFacts{RevisionMatches: true, Enabled: false}
	moved := ResolutionFacts{RevisionMatches: false, Enabled: true}
	pending := rrow(rev, ver, 4, "")
	for _, tc := range []struct {
		name  string
		row   *ResolutionRow
		claim ResolutionClaim
		f     ResolutionFacts
		want  ResolutionCommit
	}{
		{"absent partial", nil, claim(false), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnApplyPartial, To: ResolutionAbsent}},
		{"absent complete", nil, claim(true), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnApplyComplete, To: ResolutionAbsent}},
		{"absent disabled", nil, claim(true), off, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnApplyDisabled, To: ResolutionAbsent}},
		{"pending partial", pending, claim(false), on, ResolutionCommit{Outcome: CommitApplied, Event: ResolutionOnApplyPartial, To: ResolutionPending, Items: true}},
		{"pending complete", pending, claim(true), on, ResolutionCommit{Outcome: CommitApplied, Event: ResolutionOnApplyComplete, To: ResolutionApplied, Items: true, Advance: true}},
		{"pending disabled at the claimed revision", pending, claim(false), off, ResolutionCommit{Outcome: CommitApplied, Event: ResolutionOnApplyDisabled, To: ResolutionApplied, Advance: true}},
		{"pending settings moved", pending, claim(true), moved, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: ResolutionPending}},
		{"pending disabled and settings moved", pending, claim(true), ResolutionFacts{RevisionMatches: false, Enabled: false}, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: ResolutionPending}},
		{"pending source moved", rrow(rev+1, ver, 4, ""), claim(true), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: ResolutionPending}},
		{"pending version moved", rrow(rev, ver+1, 4, ""), claim(true), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: ResolutionPending}},
		{"applied is a duplicate", rrow(rev, ver, ver, ""), claim(true), on, ResolutionCommit{Outcome: CommitDuplicate, Event: ResolutionOnCommitDuplicate, To: ResolutionApplied}},
		{"applied partial is a duplicate", rrow(rev, ver, ver, ""), claim(false), on, ResolutionCommit{Outcome: CommitDuplicate, Event: ResolutionOnCommitDuplicate, To: ResolutionApplied}},
		{"applied stale", rrow(rev+1, ver, ver, ""), claim(true), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: ResolutionApplied}},
		{"terminal partial ignored", rrow(rev, ver, 4, "boom"), claim(false), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnApplyPartial, To: ResolutionTerminalFailed}},
		{"terminal complete ignored", rrow(rev, ver, 4, "boom"), claim(true), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnApplyComplete, To: ResolutionTerminalFailed}},
		{"terminal disabled ignored", rrow(rev, ver, 4, "boom"), claim(true), off, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnApplyDisabled, To: ResolutionTerminalFailed}},
		{"terminal stale", rrow(rev+1, ver, 4, "boom"), claim(true), on, ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: ResolutionTerminalFailed}},
	} {
		got, err := DecideResolutionCommit(tc.row, tc.claim, tc.f)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// Amendment 495: a delivery whose source revision or version is not the
// row's takes the cell's -> s and writes nothing; at the row's revision and
// version a pending or terminal-failed row writes; an applied or absent row
// refuses, moved or not.
func TestDecideResolutionTerminalAndRetry(t *testing.T) {
	for _, c := range []struct {
		name  string
		row   *ResolutionRow
		msg   string
		want  ResolutionState
		write bool
		r     bool
	}{
		{"absent", nil, "x", ResolutionAbsent, false, true},
		{"pending", rrow(2, 3, 1, ""), "x", ResolutionTerminalFailed, true, false},
		{"pending source moved", rrow(5, 3, 1, ""), "x", ResolutionPending, false, false},
		{"pending version moved", rrow(2, 4, 1, ""), "x", ResolutionPending, false, false},
		{"applied refuses", rrow(2, 3, 3, ""), "x", ResolutionApplied, false, true},
		{"applied moved refuses", rrow(2, 4, 4, ""), "x", ResolutionApplied, false, true},
		{"terminal overwrites", rrow(2, 3, 1, "old"), "new", ResolutionTerminalFailed, true, false},
		{"terminal moved", rrow(2, 4, 1, "old"), "new", ResolutionTerminalFailed, false, false},
	} {
		got, write, err := DecideResolutionTerminal(c.row, 2, 3, c.msg)
		if c.r != refused(err) || (!c.r && err != nil) || got != c.want || write != c.write {
			t.Errorf("%s: %v, %v, %v", c.name, got, write, err)
			continue
		}
		if from := ResolutionOf(c.row); err == nil && !amongTo(ResolutionTable, from, ResolutionOnTerminalFailure, got) {
			t.Errorf("%s: %v is not an outcome of %v x terminal-failure", c.name, got, from)
		}
	}
	if _, write, err := DecideResolutionTerminal(rrow(2, 3, 1, ""), 2, 3, ""); !errors.Is(err, ErrIncomplete) || write {
		t.Errorf("no message: %v, %v", write, err)
	}
	for from, want := range map[ResolutionState]ResolutionState{
		ResolutionAbsent: ResolutionAbsent, ResolutionPending: ResolutionPending,
		ResolutionApplied: ResolutionApplied, ResolutionTerminalFailed: ResolutionPending,
	} {
		if got, err := DecideResolutionRetry(from); err != nil || got != want {
			t.Errorf("retry %v: %v, %v", from, got, err)
		}
	}
}

// ---------------------------------------------------------------------------
// the plan of a rebuild turn

// catalog is a stored scope the properties apply turns to.
type catalog struct {
	clusters map[id.ID]*Stored
	// created is the order of creation, so a test can check that a cluster
	// exists before a later mutation of the same turn names it.
}

func (c *catalog) stored() []Stored {
	var out []Stored
	for _, s := range c.clusters {
		cp := *s
		cp.Members = append([]id.ID(nil), s.Members...)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Geohash < out[j].Geohash })
	return out
}

func (c *catalog) apply(t *testing.T, turn Turn) {
	t.Helper()
	for _, m := range turn.Mutations {
		if len(m.Delete)+len(m.Insert) > MaxMembershipMutationsPerTransaction {
			t.Fatalf("a mutation holds %d membership statements", len(m.Delete)+len(m.Insert))
		}
		if m.Create {
			if _, dup := c.clusters[m.Cluster]; dup {
				t.Fatalf("cluster %v created twice", m.Cluster)
			}
			c.clusters[m.Cluster] = &Stored{ID: m.Cluster, Geohash: m.Geohash}
		}
		s := c.clusters[m.Cluster]
		if s == nil {
			t.Fatalf("mutation of cluster %v that does not exist", m.Cluster)
		}
		for _, d := range m.Delete {
			i := -1
			for k, x := range s.Members {
				if x == d {
					i = k
				}
			}
			if i < 0 {
				t.Fatalf("delete of a member that is not there")
			}
			s.Members = append(s.Members[:i], s.Members[i+1:]...)
		}
		for _, in := range m.Insert {
			for _, x := range s.Members {
				if x == in {
					t.Fatalf("insert of a member that is there")
				}
			}
			s.Members = append(s.Members, in)
		}
		if m.DeleteIfEmpty {
			if len(s.Members) != 0 {
				t.Fatalf("delete of a cluster that still has %d members", len(s.Members))
			}
			delete(c.clusters, m.Cluster)
			continue
		}
		if m.UpdateTopology {
			s.PhotoCount, s.Latitude, s.Longitude = m.PhotoCount, m.Latitude, m.Longitude
		}
		if m.Create {
			s.PhotoCount, s.Latitude, s.Longitude = m.PhotoCount, m.Latitude, m.Longitude
		}
	}
}

func randomDesired(r *prng, nHash, maxPerHash int) []Desired {
	var out []Desired
	for h := 0; h < nHash; h++ {
		gh := fmt.Sprintf("gh%03d", r.Intn(40))
		for i := 0; i < r.Intn(maxPerHash+1); i++ {
			out = append(out, Desired{Asset: id.Nth(uint64(r.Intn(5000) + 1)), Geohash: gh, Latitude: r.Float64()*180 - 90, Longitude: r.Float64()*360 - 180})
		}
	}
	// An Asset is in one cluster: keep its first fact.
	seen := map[id.ID]bool{}
	var uniq []Desired
	for _, d := range out {
		if !seen[d.Asset] {
			seen[d.Asset] = true
			uniq = append(uniq, d)
		}
	}
	return uniq
}

// Property (the invariant of the projection): applying turns of PlanTurn until
// one is Complete leaves exactly the desired clusters, members and counts; each
// mutation holds at most 16 membership statements, each turn at most 8
// mutations; every turn but the last is not Complete; and planning the result
// again is a Complete turn of no mutation.
func TestPlanTurnConvergesToTheDesiredClusters(t *testing.T) {
	r := &prng{state: 7}
	seq := &id.Sequence{}
	newID := func() id.ID { return seq.New() }
	for iter := 0; iter < 120; iter++ {
		cat := &catalog{clusters: map[id.ID]*Stored{}}
		// A random earlier state: plan and apply a first desired set.
		for _, d := range [][]Desired{randomDesired(r, 1+r.Intn(8), 40), randomDesired(r, 1+r.Intn(8), 40)} {
			for turns := 0; ; turns++ {
				if turns > 400 {
					t.Fatalf("iteration %d: no convergence", iter)
				}
				turn, err := PlanTurn(d, cat.stored(), newID)
				if err != nil {
					t.Fatal(err)
				}
				if len(turn.Mutations) > MaxWriteTransactionsPerTurn {
					t.Fatalf("a turn of %d mutations", len(turn.Mutations))
				}
				cat.apply(t, turn)
				if turn.Complete {
					break
				}
				if len(turn.Mutations) != MaxWriteTransactionsPerTurn {
					t.Fatalf("an incomplete turn of %d mutations", len(turn.Mutations))
				}
			}
			// The catalog equals the desired set.
			want := map[string][]id.ID{}
			sums := map[string][2]float64{}
			byAsset := map[id.ID]Desired{}
			for _, x := range d {
				byAsset[x.Asset] = x
			}
			for _, x := range d {
				want[x.Geohash] = append(want[x.Geohash], x.Asset)
			}
			if len(cat.clusters) != len(want) {
				t.Fatalf("iteration %d: %d clusters, want %d", iter, len(cat.clusters), len(want))
			}
			for _, s := range cat.clusters {
				w := want[s.Geohash]
				if len(w) != len(s.Members) || int64(len(w)) != s.PhotoCount {
					t.Fatalf("iteration %d: %s has %d members and count %d, want %d", iter, s.Geohash, len(s.Members), s.PhotoCount, len(w))
				}
				sort.Slice(w, func(i, j int) bool { return w[i].String() < w[j].String() })
				var lat, lon float64
				for _, a := range w {
					lat += byAsset[a].Latitude
					lon += byAsset[a].Longitude
				}
				sums[s.Geohash] = [2]float64{lat / float64(len(w)), lon / float64(len(w))}
				if math.Abs(s.Latitude-sums[s.Geohash][0]) > 1e-9 || math.Abs(s.Longitude-sums[s.Geohash][1]) > 1e-9 {
					t.Fatalf("iteration %d: %s centroid %v,%v want %v", iter, s.Geohash, s.Latitude, s.Longitude, sums[s.Geohash])
				}
			}
			again, err := PlanTurn(d, cat.stored(), newID)
			if err != nil || !again.Complete || len(again.Mutations) != 0 {
				t.Fatalf("iteration %d: a settled scope plans %+v, %v", iter, again, err)
			}
		}
	}
}

func TestPlanTurnCases(t *testing.T) {
	seq := &id.Sequence{}
	newID := func() id.ID { return seq.New() }
	a, b, c := id.Nth(101), id.Nth(102), id.Nth(103)
	d := func(asset id.ID, gh string, lat, lon float64) Desired {
		return Desired{Asset: asset, Geohash: gh, Latitude: lat, Longitude: lon}
	}

	// Nothing desired and nothing stored.
	if turn, err := PlanTurn(nil, nil, newID); err != nil || !turn.Complete || len(turn.Mutations) != 0 {
		t.Fatalf("empty: %+v %v", turn, err)
	}
	// A new geohash: one create with every member and the centroid.
	turn, _ := PlanTurn([]Desired{d(b, "u09", 10, 20), d(a, "u09", 20, 40)}, nil, newID)
	if len(turn.Mutations) != 1 || !turn.Complete {
		t.Fatalf("create: %+v", turn)
	}
	m := turn.Mutations[0]
	if !m.Create || m.UpdateTopology || m.PhotoCount != 2 || m.Latitude != 15 || m.Longitude != 30 || len(m.Insert) != 2 || m.Insert[0] != a {
		t.Fatalf("create mutation: %+v", m)
	}
	// An unchanged cluster plans nothing, within the tolerance.
	cl := Stored{ID: id.Nth(9), Geohash: "u09", PhotoCount: 2, Latitude: 15 + 1e-13, Longitude: 30, Members: []id.ID{a, b}}
	if turn, _ = PlanTurn([]Desired{d(b, "u09", 10, 20), d(a, "u09", 20, 40)}, []Stored{cl}, newID); len(turn.Mutations) != 0 || !turn.Complete {
		t.Fatalf("unchanged: %+v", turn)
	}
	// A moved centroid with the same members updates the topology only.
	if turn, _ = PlanTurn([]Desired{d(b, "u09", 11, 20), d(a, "u09", 20, 40)}, []Stored{cl}, newID); len(turn.Mutations) != 1 ||
		!turn.Mutations[0].UpdateTopology || turn.Mutations[0].Create || len(turn.Mutations[0].Delete)+len(turn.Mutations[0].Insert) != 0 {
		t.Fatalf("moved: %+v", turn)
	}
	// A geohash with nothing desired deletes its members and then the row.
	if turn, _ = PlanTurn(nil, []Stored{cl}, newID); len(turn.Mutations) != 1 ||
		!turn.Mutations[0].DeleteIfEmpty || len(turn.Mutations[0].Delete) != 2 || turn.Mutations[0].UpdateTopology {
		t.Fatalf("emptied: %+v", turn)
	}
	// A member swapped: one delete, one insert, topology updated, all in one mutation.
	if turn, _ = PlanTurn([]Desired{d(a, "u09", 20, 40), d(c, "u09", 10, 20)}, []Stored{cl}, newID); len(turn.Mutations) != 1 {
		t.Fatalf("swap: %+v", turn)
	} else if m := turn.Mutations[0]; len(m.Delete) != 1 || m.Delete[0] != b || len(m.Insert) != 1 || m.Insert[0] != c || !m.UpdateTopology {
		t.Fatalf("swap mutation: %+v", m)
	}
	// A duplicate fact of one Asset counts once.
	if turn, _ = PlanTurn([]Desired{d(a, "u09", 20, 40), d(a, "u09", 20, 40)}, nil, newID); turn.Mutations[0].PhotoCount != 1 {
		t.Fatalf("duplicate: %+v", turn)
	}
	// Two stored clusters of one geohash are refused.
	if _, err := PlanTurn(nil, []Stored{cl, {ID: id.Nth(10), Geohash: "u09"}}, newID); err == nil {
		t.Fatal("two clusters of one geohash planned")
	}
}

// A cluster of 40 members is created over three mutations: the first creates,
// none of the later ones does, and only the last updates what a changed
// cluster updates.
func TestPlanTurnSplitsALargeCluster(t *testing.T) {
	seq := &id.Sequence{}
	var desired []Desired
	for i := 0; i < 40; i++ {
		desired = append(desired, Desired{Asset: id.Nth(uint64(1000 + i)), Geohash: "u09", Latitude: 1, Longitude: 2})
	}
	turn, err := PlanTurn(desired, nil, func() id.ID { return seq.New() })
	if err != nil || !turn.Complete || len(turn.Mutations) != 3 {
		t.Fatalf("%+v %v", turn, err)
	}
	for i, m := range turn.Mutations {
		if m.Create != (i == 0) || m.Cluster != turn.Mutations[0].Cluster {
			t.Errorf("mutation %d: %+v", i, m)
		}
	}
	if n := len(turn.Mutations[0].Insert) + len(turn.Mutations[1].Insert) + len(turn.Mutations[2].Insert); n != 40 {
		t.Errorf("%d inserts", n)
	}
	// Ten such clusters need more than eight mutations: the turn is cut.
	desired = nil
	for g := 0; g < 10; g++ {
		for i := 0; i < 17; i++ {
			desired = append(desired, Desired{Asset: id.Nth(uint64(2000 + g*100 + i)), Geohash: fmt.Sprintf("g%02d", g), Latitude: 1, Longitude: 2})
		}
	}
	turn, _ = PlanTurn(desired, nil, func() id.ID { return seq.New() })
	if turn.Complete || len(turn.Mutations) != MaxWriteTransactionsPerTurn {
		t.Fatalf("%d mutations, complete %v", len(turn.Mutations), turn.Complete)
	}
}

// Deletes come before inserts inside one mutation's quantum, so a swap of 20
// members is 16 deletes, then 4 deletes and 12 inserts, then 8 inserts.
func TestPlanTurnQuantaOrderDeletesFirst(t *testing.T) {
	var members, want []id.ID
	for i := 0; i < 20; i++ {
		members = append(members, id.Nth(uint64(100+i)))
		want = append(want, id.Nth(uint64(500+i)))
	}
	cl := Stored{ID: id.Nth(1), Geohash: "u09", PhotoCount: 20, Members: members}
	var desired []Desired
	for _, w := range want {
		desired = append(desired, Desired{Asset: w, Geohash: "u09"})
	}
	turn, _ := PlanTurn(desired, []Stored{cl}, func() id.ID { return id.Nth(99) })
	var shape [][2]int
	for _, m := range turn.Mutations {
		shape = append(shape, [2]int{len(m.Delete), len(m.Insert)})
	}
	if fmt.Sprint(shape) != "[[16 0] [4 12] [0 8]]" {
		t.Fatalf("shape %v", shape)
	}
	for i, m := range turn.Mutations {
		if m.UpdateTopology != (i == 2) {
			t.Errorf("mutation %d topology %v", i, m.UpdateTopology)
		}
	}
}

// prng is a small deterministic generator (xorshift64*): the tests need a
// reproducible spread, and the server uses no math/rand.
type prng struct{ state uint64 }

func (p *prng) next() uint64 {
	p.state ^= p.state >> 12
	p.state ^= p.state << 25
	p.state ^= p.state >> 27
	return p.state * 2685821657736338717
}

func (p *prng) Intn(n int) int { return int(p.next() % uint64(n)) }

func (p *prng) Float64() float64 { return float64(p.next()>>11) / float64(1<<53) }

// amongTo reports whether to is a target outcome of from x ev.
func amongTo[S, E comparable](t *table.Table[S, E], from S, ev E, to S) bool {
	outs, _ := t.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == to {
			return true
		}
	}
	return false
}
