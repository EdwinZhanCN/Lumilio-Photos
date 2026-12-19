package place

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

// take asks a table whether the event may leave from for want. A target of
// an outcome is accepted; a cell that refuses and has no such outcome returns
// its refusal; a cell that leaves the state (want == from and `-> from` is an
// outcome) is accepted; anything else is a programming error, ErrTarget.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind != table.To {
			continue
		}
		if o.State == want {
			return want, nil
		}
		stays = stays || o.State == from
	}
	if refusal != nil {
		return from, refusal
	}
	if stays {
		return from, nil
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}

// ---------------------------------------------------------------------------
// location-cluster-geocode

// ClusterFacts are what the cells of location-cluster-geocode choose among
// outcomes by.
type ClusterFacts struct {
	// Enabled is the geocoding setting as the transaction reads it.
	Enabled bool
}

// ClusterEffect is what a transition does to the row: its next state and
// whether the row is written at all (a cell that the old statement did not
// match leaves the row alone).
type ClusterEffect struct {
	To    ClusterState
	Touch bool
}

// ClusterOf is the state of a row; "" (no row) is Absent.
func ClusterOf(status string) ClusterState {
	if status == "" {
		return ClusterAbsent
	}
	return ClusterState(status)
}

// DecideCluster is every event of location-cluster-geocode that a store
// raises (the others are followers or no-ops): it takes the cell of (from,
// ev) and chooses among its outcomes by the facts, or returns the cell's
// refusal. A refused event changes nothing.
func DecideCluster(from ClusterState, ev ClusterEvent, f ClusterFacts) (ClusterEffect, error) {
	want, touch := from, false
	switch ev {
	case ClusterOnClusterCreate:
		want, touch = ClusterDisabled, true
		if f.Enabled {
			want = ClusterPending
		}
	case ClusterOnTopologyUpdate:
		// The cell reads `-> pending ; -> disabled`: the old statement writes
		// disabled when geocoding is disabled (legacy: service.go:403-415,
		// locationTopologyGeocodingState).
		want, touch = ClusterPending, true
		if !f.Enabled {
			want = ClusterDisabled
		}
	case ClusterOnCacheHit:
		want, touch = ClusterCached, true
	case ClusterOnProviderOk:
		want, touch = ClusterResolved, true
	case ClusterOnProviderRetryable:
		want, touch = ClusterPending, true
	case ClusterOnProviderFatal:
		want, touch = ClusterFailed, true
	case ClusterOnGeocodingDisabled:
		// UPDATE ... WHERE geocode_status IN ('pending','failed') (locations.sql:162-169).
		if from == ClusterPending || from == ClusterFailed {
			want, touch = ClusterDisabled, true
		}
	case ClusterOnSourceChanged:
		// WHERE 1 = 1 (locations.sql:171-182): every row of every state.
		if from != ClusterAbsent {
			want, touch = ClusterPending, true
		}
	case ClusterOnUserAgentChanged:
		// WHERE geocode_status IN ('pending','disabled','failed'); disabled and
		// failed return to pending (locations.sql:184-192).
		if from == ClusterPending || from == ClusterDisabled || from == ClusterFailed {
			want, touch = ClusterPending, true
		}
	case ClusterOnClusterEmptied:
		want, touch = ClusterAbsent, true
	case ClusterOnRestart, ClusterOnRepositoryDelete:
		want = from
		if ev == ClusterOnRepositoryDelete {
			want = ClusterAbsent
		}
	default:
		return ClusterEffect{To: from}, fmt.Errorf("%w: %v is not an event a store raises", ErrTarget, ev)
	}
	to, err := take(ClusterTable, from, ev, want)
	if err != nil {
		return ClusterEffect{To: from}, err
	}
	return ClusterEffect{To: to, Touch: touch}, nil
}

// Resolves says the event is one a resolution batch raises on a cluster: the
// names came from the cache or the provider, or the provider failed.
func (e ClusterEvent) Resolves() bool {
	return e == ClusterOnCacheHit || e == ClusterOnProviderOk || e == ClusterOnProviderRetryable || e == ClusterOnProviderFatal
}

// ProviderFailure classifies one failed provider call on the attempt-th try
// (attempt counts this one): a non-retryable error or the eighth attempt is
// provider-fatal (failed), anything else provider-retryable with the instant
// of the next attempt (legacy: service.go:834-846).
func ProviderFailure(attempt int64, e *ProviderError, now time.Time) (ev ClusterEvent, next time.Time) {
	if !e.Retryable || attempt >= MaxProviderAttempts {
		return ClusterOnProviderFatal, time.Time{}
	}
	return ClusterOnProviderRetryable, now.Add(RetryDelay(attempt, e.RetryAfter))
}

// ---------------------------------------------------------------------------
// the plan of a rebuild turn

// Desired is one located Asset of a scope as the projection wants it: in the
// cluster of its geohash.
type Desired struct {
	Asset     id.ID
	Geohash   string
	Latitude  float64
	Longitude float64
}

// Stored is one stored cluster of a scope with its members.
type Stored struct {
	ID         id.ID
	Geohash    string
	PhotoCount int64
	Latitude   float64
	Longitude  float64
	Members    []id.ID
}

// Mutation is one bounded step of a plan: at most
// MaxMembershipMutationsPerTransaction membership statements and one
// cluster-row mutation, applied in one transaction (legacy:
// PreparedLocationClusterMutation).
type Mutation struct {
	Cluster    id.ID
	Geohash    string
	Latitude   float64
	Longitude  float64
	PhotoCount int64
	// Create makes the cluster row (the first step of a new geohash).
	Create bool
	Delete []id.ID
	Insert []id.ID
	// UpdateTopology rewrites centroid and count and clears the names (last
	// step of a changed cluster); DeleteIfEmpty removes the row (last step of
	// a geohash that has no Asset left).
	UpdateTopology bool
	DeleteIfEmpty  bool
}

type step struct {
	cluster        id.ID
	desired        *group
	create         bool
	del, ins       []id.ID
	updateTopology bool
	deleteIfEmpty  bool
}

type group struct {
	geohash  string
	latSum   float64
	lonSum   float64
	assets   map[id.ID]struct{}
	assetIDs []id.ID
}

func (g *group) lat() float64 { return g.latSum / float64(len(g.assets)) }
func (g *group) lon() float64 { return g.lonSum / float64(len(g.assets)) }

func sortedIDs(set map[id.ID]struct{}) []id.ID {
	out := make([]id.ID, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

func difference(left, right map[id.ID]struct{}) []id.ID {
	d := map[id.ID]struct{}{}
	for k := range left {
		if _, ok := right[k]; !ok {
			d[k] = struct{}{}
		}
	}
	return sortedIDs(d)
}

// Turn is the bounded prefix of a rebuild that one commit applies.
// Complete says the prefix is the whole plan: only then is the revision
// published (legacy: PreparedLocationRebuild).
type Turn struct {
	Mutations []Mutation
	Complete  bool
}

// PlanTurn compares the stored clusters of a scope with the desired ones and
// returns the first turn of the difference: clusters in geohash order, each
// as one or more mutations of at most 16 membership statements, at most 8
// mutations in all. A turn that is not Complete is followed by another plan
// made from the catalog as that turn left it. newID names a new cluster.
// A plan with no difference is a Complete turn with no mutation (legacy:
// service.go:279-345, loadLocationRebuildPlan).
func PlanTurn(desired []Desired, stored []Stored, newID func() id.ID) (Turn, error) {
	want := map[string]*group{}
	for _, d := range desired {
		g := want[d.Geohash]
		if g == nil {
			g = &group{geohash: d.Geohash, assets: map[id.ID]struct{}{}}
			want[d.Geohash] = g
		}
		if _, dup := g.assets[d.Asset]; dup {
			continue
		}
		g.assets[d.Asset] = struct{}{}
		g.assetIDs = append(g.assetIDs, d.Asset)
	}
	// The centroid sums in (geohash, asset id) order, as the old query ordered.
	byAsset := map[id.ID]Desired{}
	for _, d := range desired {
		if _, dup := byAsset[d.Asset]; !dup {
			byAsset[d.Asset] = d
		}
	}
	for _, g := range want {
		sort.Slice(g.assetIDs, func(i, j int) bool { return g.assetIDs[i].String() < g.assetIDs[j].String() })
		for _, a := range g.assetIDs {
			g.latSum += byAsset[a].Latitude
			g.lonSum += byAsset[a].Longitude
		}
	}
	have := map[string]*Stored{}
	for i := range stored {
		s := &stored[i]
		if _, dup := have[s.Geohash]; dup {
			return Turn{}, fmt.Errorf("duplicate stored location cluster for geohash %q", s.Geohash)
		}
		have[s.Geohash] = s
	}
	keys := make([]string, 0, len(want)+len(have))
	for k := range want {
		keys = append(keys, k)
	}
	for k := range have {
		if _, ok := want[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var steps []step
	for _, k := range keys {
		w, h := want[k], have[k]
		st := step{desired: w}
		switch {
		case w == nil:
			st.cluster = h.ID
			st.del = sortedIDs(toSet(h.Members))
			st.deleteIfEmpty = true
		case h == nil:
			st.cluster = newID()
			st.create = true
			st.ins = sortedIDs(w.assets)
		default:
			have := toSet(h.Members)
			st.cluster = h.ID
			st.del = difference(have, w.assets)
			st.ins = difference(w.assets, have)
			st.updateTopology = len(st.del) > 0 || len(st.ins) > 0 ||
				h.PhotoCount != int64(len(w.assets)) ||
				math.Abs(h.Latitude-w.lat()) > 1e-12 ||
				math.Abs(h.Longitude-w.lon()) > 1e-12
		}
		if st.create || st.deleteIfEmpty || st.updateTopology || len(st.del) > 0 || len(st.ins) > 0 {
			steps = append(steps, st)
		}
	}
	return chunk(steps), nil
}

func toSet(ids []id.ID) map[id.ID]struct{} {
	m := make(map[id.ID]struct{}, len(ids))
	for _, i := range ids {
		m[i] = struct{}{}
	}
	return m
}

func chunk(steps []step) Turn {
	turn := Turn{Complete: true}
	for _, st := range steps {
		del := append([]id.ID(nil), st.del...)
		ins := append([]id.ID(nil), st.ins...)
		first := true
		for first || len(del) > 0 || len(ins) > 0 {
			if len(turn.Mutations) >= MaxWriteTransactionsPerTurn {
				turn.Complete = false
				return turn
			}
			nd := min(len(del), MaxMembershipMutationsPerTransaction)
			ni := min(len(ins), MaxMembershipMutationsPerTransaction-nd)
			last := nd == len(del) && ni == len(ins)
			m := Mutation{Cluster: st.cluster, Create: first && st.create,
				Delete: append([]id.ID(nil), del[:nd]...), Insert: append([]id.ID(nil), ins[:ni]...)}
			if st.desired != nil {
				m.Geohash = st.desired.geohash
				m.Latitude, m.Longitude = st.desired.lat(), st.desired.lon()
				m.PhotoCount = int64(len(st.desired.assets))
			}
			if last {
				m.DeleteIfEmpty = st.deleteIfEmpty
				m.UpdateTopology = st.updateTopology && !st.create
			}
			turn.Mutations = append(turn.Mutations, m)
			del, ins = del[nd:], ins[ni:]
			first = false
		}
	}
	return turn
}

// ---------------------------------------------------------------------------
// location-projection

// CommitOutcome is what a commit did, as the old coordinator reported it
// (catalog_handlers.go:462-475).
type CommitOutcome int

const (
	// CommitApplied: the row matched and the prepared work was applied.
	CommitApplied CommitOutcome = iota + 1
	// CommitDuplicate: the row was already published (or applied) at this
	// revision; nothing is written.
	CommitDuplicate
	// CommitStale: no row, or the row's revision moved on, or the cell ignores
	// the commit; nothing is written.
	CommitStale
)

func (o CommitOutcome) String() string {
	switch o {
	case CommitApplied:
		return "applied"
	case CommitDuplicate:
		return "duplicate"
	case CommitStale:
		return "stale"
	}
	return fmt.Sprintf("commit(%d)", int(o))
}

// ProjectionRow is one row of location_projection_state.
type ProjectionRow struct {
	Source        int64
	Published     int64
	TerminalError string
}

// ProjectionOf is the state of a row; nil is Absent. A row that is published
// is clean whatever it holds in terminal_error; a terminal error with work
// left is terminal-failed; every other row is dirty.
func ProjectionOf(r *ProjectionRow) ProjectionState {
	switch {
	case r == nil:
		return ProjectionAbsent
	case r.Published >= r.Source:
		return ProjectionClean
	case r.TerminalError != "":
		return ProjectionTerminalFailed
	}
	return ProjectionDirty
}

// Due is the deriver's query: source ahead of published and no terminal error.
func (r ProjectionRow) Due() bool { return ProjectionOf(&r) == ProjectionDirty }

// ProjectionClaim is what a prepared turn claims of the row it was planned
// against.
type ProjectionClaim struct {
	// Source is the source revision the turn was planned at; Version the
	// delivery's projection version (for a location scope the same number).
	Source  int64
	Version uint64
	// Complete is the turn's: it is the whole plan.
	Complete bool
}

// ProjectionCommit is the decision of one commit.
type ProjectionCommit struct {
	Outcome CommitOutcome
	Event   ProjectionEvent
	To      ProjectionState
	// Apply says the turn's mutations are written; Publish that the
	// published revision then advances to the source.
	Apply   bool
	Publish bool
}

// DecideProjectionCommit is the events apply-partial, apply-complete,
// commit-stale and commit-duplicate: the commit's claim against the row.
// An absent row, or a row whose source revision or version is not the claim's
// is stale; a complete turn on a published row is a duplicate; a dirty row
// applies the mutations and, when the turn is complete, publishes; the clean
// and terminal-failed rows ignore a partial or complete apply (their cells).
func DecideProjectionCommit(row *ProjectionRow, c ProjectionClaim) (ProjectionCommit, error) {
	from := ProjectionOf(row)
	apply := ProjectionOnApplyPartial
	if c.Complete {
		apply = ProjectionOnApplyComplete
	}
	if row == nil {
		// refused(OutcomeStale): the cell has no outcome.
		_, err := take(ProjectionTable, from, apply, from)
		return ProjectionCommit{Outcome: CommitStale, Event: apply, To: from}, ignoreRefusal(err)
	}
	if row.Source != c.Source || uint64(row.Source) != c.Version {
		to, err := take(ProjectionTable, from, ProjectionOnCommitStale, from)
		return ProjectionCommit{Outcome: CommitStale, Event: ProjectionOnCommitStale, To: to}, err
	}
	if c.Complete && row.Published >= row.Source {
		to, err := take(ProjectionTable, from, ProjectionOnCommitDuplicate, from)
		if err != nil {
			return ProjectionCommit{Outcome: CommitDuplicate, Event: ProjectionOnCommitDuplicate, To: from}, ignoreRefusal(err)
		}
		return ProjectionCommit{Outcome: CommitDuplicate, Event: ProjectionOnCommitDuplicate, To: to}, nil
	}
	if from == ProjectionDirty {
		want := ProjectionDirty
		if c.Complete {
			want = ProjectionClean
		}
		to, err := take(ProjectionTable, from, apply, want)
		if err != nil {
			return ProjectionCommit{}, err
		}
		return ProjectionCommit{Outcome: CommitApplied, Event: apply, To: to, Apply: true, Publish: c.Complete}, nil
	}
	// clean x apply-partial and terminal-failed x apply-*: ignored.
	to, err := take(ProjectionTable, from, apply, from)
	if err != nil {
		return ProjectionCommit{}, err
	}
	return ProjectionCommit{Outcome: CommitStale, Event: apply, To: to}, nil
}

// ignoreRefusal turns a cell's refusal into the commit's own outcome: the
// refusals of the commit events name what the coordinator answered
// (OutcomeStale, OutcomeDuplicate), which the caller reads from the outcome.
func ignoreRefusal(err error) error {
	var r *table.Refusal
	if errors.As(err, &r) {
		return nil
	}
	return err
}

// DecideProjectionRequest is the event rebuild-request on a scope's row: the
// source revision moves on and a terminal error is cleared. An absent row has
// no scope to rebuild: the cell leaves it absent.
func DecideProjectionRequest(from ProjectionState) (ProjectionState, error) {
	want := ProjectionDirty
	if from == ProjectionAbsent {
		want = ProjectionAbsent
	}
	return take(ProjectionTable, from, ProjectionOnRebuildRequest, want)
}

// DecideProjectionMarkDirty is the event mark-dirty (source revision + 1,
// terminal error cleared); on an absent row the UPDATE matches nothing.
func DecideProjectionMarkDirty(from ProjectionState) (ProjectionState, error) {
	want := ProjectionDirty
	if from == ProjectionAbsent {
		want = ProjectionAbsent
	}
	return take(ProjectionTable, from, ProjectionOnMarkDirty, want)
}

// DecideProjectionTerminal is the event terminal-failure on the row for a
// delivery derived at source. A row with work left (published behind the
// source) at that revision records the error, and a row that already holds
// one overwrites it (write; catalog_handlers.go:428, `AND
// published_revision<source_revision`). A row whose source revision moved
// since the delivery takes the cell's -> s and writes nothing
// (OutcomeDuplicate, catalog_handlers.go:435-438; amendment 495); a clean or
// absent row refuses. A message names the error.
func DecideProjectionTerminal(row *ProjectionRow, source int64, msg string) (to ProjectionState, write bool, err error) {
	from := ProjectionOf(row)
	if msg == "" || source <= 0 {
		return from, false, fmt.Errorf("%w: a terminal failure names a revision and an error", ErrIncomplete)
	}
	moved := row != nil && row.Source != source
	want := ProjectionTerminalFailed
	if moved {
		want = from
	}
	to, err = take(ProjectionTable, from, ProjectionOnTerminalFailure, want)
	return to, err == nil && !moved, err
}

// DecideProjectionRetry is the event retry on one row: only a terminal-failed
// row is requested again (retry.go:161, `WHERE terminal_error IS NOT NULL`);
// every other state is not selected and stays.
func DecideProjectionRetry(from ProjectionState) (ProjectionState, error) {
	want := from
	if from == ProjectionTerminalFailed {
		want = ProjectionDirty
	}
	return take(ProjectionTable, from, ProjectionOnRetry, want)
}

// ScopeLink is one scope a rebuild receipt waits for: the revision the
// request moved it to and the revision the row has published.
type ScopeLink struct {
	Desired   int64
	Published int64
}

// ScopesPublished says a rebuild receipt may complete: every scope it names
// has published at least the revision the request asked for (legacy:
// catalog_handlers.go:483, `NOT EXISTS (... published_revision <
// desired_revision)`). A receipt that names no scope completes at once.
func ScopesPublished(links []ScopeLink) bool {
	for _, l := range links {
		if l.Published < l.Desired {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// location-resolution-pipeline

// ResolutionRow is the one row of location_resolution_pipeline_state.
type ResolutionRow struct {
	Source        uint64
	Version       uint64
	Applied       uint64
	TerminalError string
}

// ResolutionOf is the state of the row; nil is Absent. A terminal error is
// terminal-failed whatever was applied.
func ResolutionOf(r *ResolutionRow) ResolutionState {
	switch {
	case r == nil:
		return ResolutionAbsent
	case r.TerminalError != "":
		return ResolutionTerminalFailed
	case r.Applied >= r.Version:
		return ResolutionApplied
	}
	return ResolutionPending
}

// ResolutionDue is the deriver's query (location-resolution-pipeline.md,
// Deriving): the delivery of the row exactly when the row is pending and its
// source revision is the geocoding revision, both read in one snapshot. A
// pending row behind the revision is one no delivery can apply; only a request
// moves it.
func ResolutionDue(row *ResolutionRow, revision int64) (ResolutionKey, bool) {
	if ResolutionOf(row) != ResolutionPending || int64(row.Source) != revision {
		return ResolutionKey{}, false
	}
	return ResolutionKey{Source: int64(row.Source), Version: row.Version}, true
}

// DecideResolutionRequest is the event request: from every state the row is
// pending afterwards (version + 1, terminal error cleared).
func DecideResolutionRequest(from ResolutionState) (ResolutionState, error) {
	return take(ResolutionTable, from, ResolutionOnRequest, ResolutionPending)
}

// ResolutionClaim is what a prepared batch claims of the row.
type ResolutionClaim struct {
	// Revision is the geocoding revision the batch was prepared at (the
	// row's source revision); Version the delivery's projection version.
	Revision int64
	Version  uint64
	// Complete is the batch's: no eligible pending cluster remains.
	Complete bool
}

// ResolutionFacts are the transaction's reads of the geocoding settings.
type ResolutionFacts struct {
	// RevisionMatches says place_geocoding.revision is the claim's.
	RevisionMatches bool
	// Enabled says geocoding is enabled now.
	Enabled bool
}

// ResolutionCommit is the decision of one commit.
type ResolutionCommit struct {
	Outcome CommitOutcome
	Event   ResolutionEvent
	To      ResolutionState
	// Items says the batch's items are written to their clusters.
	Items bool
	// Advance says applied_revision moves to the version.
	Advance bool
}

// DecideResolutionCommit is the events apply-partial, apply-complete,
// apply-disabled, commit-stale and commit-duplicate, in the old commit's order
// (legacy: places/service.go:892-899): an absent row, a row at another
// revision or version is stale; an applied row is a duplicate; a
// terminal-failed row ignores every apply; a settings revision that is not the
// claim's is stale whether or not geocoding is enabled; then, with geocoding
// disabled, the row advances and no item is written; otherwise the items are
// written and a complete batch advances.
func DecideResolutionCommit(row *ResolutionRow, c ResolutionClaim, f ResolutionFacts) (ResolutionCommit, error) {
	from := ResolutionOf(row)
	apply := ResolutionOnApplyPartial
	switch {
	case !f.Enabled:
		apply = ResolutionOnApplyDisabled
	case c.Complete:
		apply = ResolutionOnApplyComplete
	}
	if row == nil {
		_, err := take(ResolutionTable, from, apply, from)
		return ResolutionCommit{Outcome: CommitStale, Event: apply, To: from}, ignoreRefusal(err)
	}
	if row.Source != uint64(c.Revision) || row.Version != c.Version {
		to, err := take(ResolutionTable, from, ResolutionOnCommitStale, from)
		return ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: to}, err
	}
	if from == ResolutionApplied {
		to, err := take(ResolutionTable, from, ResolutionOnCommitDuplicate, from)
		return ResolutionCommit{Outcome: CommitDuplicate, Event: ResolutionOnCommitDuplicate, To: to}, err
	}
	if from == ResolutionTerminalFailed {
		// apply-* x terminal-failed: refused (not-applicable).
		_, err := take(ResolutionTable, from, apply, from)
		return ResolutionCommit{Outcome: CommitStale, Event: apply, To: from}, ignoreRefusal(err)
	}
	if !f.RevisionMatches {
		to, err := take(ResolutionTable, from, ResolutionOnCommitStale, from)
		return ResolutionCommit{Outcome: CommitStale, Event: ResolutionOnCommitStale, To: to}, err
	}
	want := ResolutionPending
	if apply != ResolutionOnApplyPartial {
		want = ResolutionApplied
	}
	to, err := take(ResolutionTable, from, apply, want)
	if err != nil {
		return ResolutionCommit{}, err
	}
	return ResolutionCommit{Outcome: CommitApplied, Event: apply, To: to,
		Items: f.Enabled, Advance: want == ResolutionApplied}, nil
}

// DecideResolutionTerminal is the event terminal-failure on the row for a
// delivery derived at (source, version). A pending row at that revision and
// version records the error, and a terminal-failed one overwrites it (write;
// catalog_handlers.go:418). A row whose source revision or version moved
// since the delivery takes the cell's -> s and writes nothing
// (OutcomeDuplicate, catalog_handlers.go:435-438; amendment 495); an applied
// or absent row refuses.
func DecideResolutionTerminal(row *ResolutionRow, source, version uint64, msg string) (to ResolutionState, write bool, err error) {
	from := ResolutionOf(row)
	if msg == "" || source == 0 || version == 0 {
		return from, false, fmt.Errorf("%w: a terminal failure names a revision, a version and an error", ErrIncomplete)
	}
	moved := row != nil && (row.Source != source || row.Version != version)
	want := ResolutionTerminalFailed
	if moved {
		want = from
	}
	to, err = take(ResolutionTable, from, ResolutionOnTerminalFailure, want)
	return to, err == nil && !moved, err
}

// DecideResolutionRetry is the event retry: only a terminal-failed row is
// requested again (retry.go:196-200); every other state is not selected.
func DecideResolutionRetry(from ResolutionState) (ResolutionState, error) {
	want := from
	if from == ResolutionTerminalFailed {
		want = ResolutionPending
	}
	return take(ResolutionTable, from, ResolutionOnRetry, want)
}
