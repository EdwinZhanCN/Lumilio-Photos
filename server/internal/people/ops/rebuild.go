package ops

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/compose"
	peoplestore "lumilio.dev/server/internal/people/store"
)

// Algorithm is the name the old rebuild answered (clustering.go:211).
const Algorithm = "immich-dbscan-sequential-v1"

// Result is the answer of a rebuild (legacy: FaceClusterRebuildResult).
type Result struct {
	Repository      id.ID // the zero id for every Repository
	CandidateFaces  int
	ClusteredFaces  int
	NoiseFaces      int
	ClustersCreated int
	ClustersReused  int
	ClustersTotal   int
	DurationMs      int64
}

// run is the in-memory progress of the process's people rebuild
// (people-rebuild, DESIGN 6.6: it stays in memory). running is the fence of
// the rebuild in an active state; ended are the fences of every rebuild of
// this process that reached done or failed, in the order they ended, any of
// which an apply may find stale: a rebuild that has ended stays ended (DESIGN
// 6.6), and a later rebuild whose own fence never committed leaves an earlier
// one's fence in place (DESIGN 8.2).
type run struct {
	state   people.RebuildState
	running people.Fence
	ended   []people.Fence
}

// Rebuilds is the state of people-rebuild in a cell (DESIGN 6.4). Every
// change is a cell of the table: people.DecideRebuildStart and
// people.StepRebuild. A new process starts idle (`* x restart`).
type Rebuilds struct{ c *cell.Cell[run] }

// NewRebuilds is an idle rebuild.
func NewRebuilds() *Rebuilds { return &Rebuilds{c: cell.New(run{state: people.RebuildIdle})} }

// State is the rebuild's state.
func (r *Rebuilds) State() people.RebuildState {
	return cell.Do(r.c, func(v *run) people.RebuildState { return v.state })
}

// Ended are the rebuilds an apply of face results saw ended (done or failed),
// for its FaceResult.Ended (DESIGN 8.2, RebuildEnds): every rebuild of this
// process that ended, a copy. None before a rebuild ended.
func (r *Rebuilds) Ended() []people.Fence {
	return cell.Do(r.c, func(v *run) []people.Fence { return slices.Clone(v.ended) })
}

// start is event start: idle, done and failed enter loading with f as the
// running fence; a rebuild in an active state refuses, people.ErrConflict
// (amendment 563).
func (r *Rebuilds) start(f people.Fence) error {
	return cell.Do(r.c, func(v *run) error {
		to, err := people.DecideRebuildStart(v.state)
		if err != nil {
			return err
		}
		v.state, v.running = to, f
		return nil
	})
}

// step is one event of the running rebuild f to want. A rebuild that is not
// f's any more (a second process start cannot happen in one process; this is
// a programming error) or a cell that does not take want is an error.
func (r *Rebuilds) step(f people.Fence, ev people.RebuildEvent, want people.RebuildState) error {
	return cell.Do(r.c, func(v *run) error {
		if v.running != f {
			return fmt.Errorf("%w: rebuild %s is not running", people.ErrTarget, f.Rebuild)
		}
		to, err := people.StepRebuild(v.state, ev, want)
		if err != nil {
			return err
		}
		v.state = to
		// done x error fails a rebuild that already ended: it is kept once.
		if (to == people.RebuildDone || to == people.RebuildFailed) && !slices.Contains(v.ended, v.running) {
			v.ended = append(v.ended, v.running)
		}
		return nil
	})
}

// Request is what a long command asks of its request: a deadline of a budget
// over the request's own end (*httpapi.Call is one). Each transaction of a
// rebuild takes its own.
type Request interface {
	Deadline(b wait.Budget) wait.Deadline
}

// Rebuild answers POST /api/v1/people/rebuild (legacy: RebuildFaceClusters,
// clustering.go:207-289), synchronously, in the steps of people-rebuild:
//
//   - loading: the fence is set in a transaction of its own before anything is
//     read (amendment 012); then the candidate faces and the prior assignments
//     are read.
//   - resetting: the automatic memberships of the scope are deleted with the
//     people they emptied, in one transaction.
//   - recognizing: each recognition scope (owner and embedding space, in the
//     order of their keys) has its unclustered faces recognized one face per
//     transaction, core faces first, then the deferred faces join; then its
//     empty unconfirmed people go.
//   - refreshing: every person the rebuild touched is refreshed in a
//     transaction of its own; the last one also clears the fence, keyed.
//
// sc is the caller's scope: an administrator's is every owner, any other
// caller's the caller's own (amendment 563's sweep). A second rebuild while
// one is active is people.ErrConflict (409, amendment 563). On an error from
// an active state the rebuild fails and its fence is cleared, keyed, under
// Cleanup (DESIGN 6.5, 6.6).
func (s *Service) Rebuild(req Request, sc owner.Scope, repo id.ID) (Result, error) {
	started := s.cfg.Clock.Now()
	f := people.Fence{Rebuild: s.cfg.IDs.New()}
	if err := s.runs.start(f); err != nil {
		return Result{}, err
	}
	p, err := s.rebuild(req, sc, repo, f)
	if err != nil {
		return Result{}, s.abort(f, err)
	}
	res, err := s.result(req, sc, repo, p, started)
	if err != nil {
		// done x error: the reads of the result failed after the last
		// transaction cleared the fence (amendment 497), so nothing is
		// cleared; the rebuild fails.
		if serr := s.runs.step(f, people.RebError, people.RebuildFailed); serr != nil {
			err = errors.Join(err, serr)
		}
		return Result{}, err
	}
	return res, nil
}

// abort is event error of an active rebuild: it fails, and its fence is
// cleared keyed under Cleanup, a deadline of its own since the request may be
// gone (DESIGN 6.5). A clear that fails is not submitted again: the stale
// fence ends at the next rebuild, an apply that saw this one fail, or startup.
func (s *Service) abort(f people.Fence, cause error) error {
	if err := s.runs.step(f, people.RebError, people.RebuildFailed); err != nil {
		cause = errors.Join(cause, err)
	}
	if err := s.cfg.Catalog.ClearFence(wait.Cleanup.Start(s.cfg.Clock), f); err != nil {
		cause = errors.Join(cause, fmt.Errorf("clear the people rebuild fence: %w", err))
	}
	return cause
}

// recognitionScope is one partition of the recognition: one owner, one
// embedding space (legacy: faceClusterScope).
type recognitionScope struct {
	user  owner.UserID
	space string
	key   string
}

// scopesOf are the recognition scopes of the candidates, without repeats, in
// the order of their keys (collectFaceClusteringScopes, clustering.go:38-56).
// A scope keeps the space of its first candidate.
func scopesOf(cands []peoplestore.Candidate) []recognitionScope {
	seen := map[string]bool{}
	var out []recognitionScope
	for _, c := range cands {
		k := scopeKey(c.Owner, c.Space)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, recognitionScope{user: c.Owner, space: c.Space, key: k})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

// scopeKey is the old recognition scope key (clustering.go:27-36): the owner
// and the trimmed embedding space, "nil" for a blank one. Scopes are taken in
// the order of their keys as text.
func scopeKey(user owner.UserID, space string) string {
	sp := "nil"
	if t := strings.TrimSpace(space); t != "" {
		sp = t
	}
	return fmt.Sprintf("owner:%d:model:%s", int64(user), sp)
}

// progress is what a rebuild counted on its way: the candidate faces it
// loaded, the people it founded, and the people faces joined.
type progress struct {
	candidates int
	created    int
	reused     map[people.ClusterID]bool
}

// rebuild is the active states of one rebuild, up to done.
func (s *Service) rebuild(req Request, sc owner.Scope, repo id.ID, f people.Fence) (progress, error) {
	cat := s.cfg.Catalog
	filter := peoplestore.ScopeFilter{Repository: repo, MinConf: float64(people.MinScore)}
	// loading
	if err := cat.SetFence(req.Deadline(wait.WriteForeground), f); err != nil {
		return progress{}, fmt.Errorf("set the people rebuild fence: %w", err)
	}
	cands, err := cat.Candidates(req.Deadline(wait.ReadSnapshot), sc, filter)
	if err != nil {
		return progress{}, fmt.Errorf("load face clustering candidates: %w", err)
	}
	prior, err := cat.Assignments(req.Deadline(wait.ReadSnapshot), sc, repo)
	if err != nil {
		return progress{}, fmt.Errorf("load prior face cluster assignments: %w", err)
	}
	affected := map[people.ClusterID]bool{}
	for _, a := range prior {
		affected[a.Cluster] = true
	}
	if err := s.runs.step(f, people.RebLoadOk, people.RebuildResetting); err != nil {
		return progress{}, err
	}
	// resetting
	if err := cat.ResetAutomatic(req.Deadline(wait.WriteForeground), sc, repo); err != nil {
		return progress{}, fmt.Errorf("reset face cluster scope: %w", err)
	}
	if err := s.runs.step(f, people.RebResetOk, people.RebuildRecognizing); err != nil {
		return progress{}, err
	}
	// recognizing
	created, reused := 0, map[people.ClusterID]bool{}
	scopes := scopesOf(cands)
	for i, rs := range scopes {
		n, joined, err := s.recognizeScope(req, sc, rs, filter)
		if err != nil {
			return progress{}, err
		}
		created += n
		for c := range joined {
			reused[c], affected[c] = true, true
		}
		want := people.RebuildRecognizing
		if i == len(scopes)-1 {
			want = people.RebuildRefreshing
		}
		if err := s.runs.step(f, people.RebScopeRecognized, want); err != nil {
			return progress{}, err
		}
	}
	// refreshing (or, with no scope, the end of recognizing: refresh-ok)
	if err := s.refresh(req, sc, f, affected); err != nil {
		return progress{}, err
	}
	if err := s.runs.step(f, people.RebRefreshOk, people.RebuildDone); err != nil {
		return progress{}, err
	}
	return progress{candidates: len(cands), created: created, reused: reused}, nil
}

// refresh is refreshing (DESIGN 6.6): every person the rebuild touched but
// the last, in id order (the old order was a map's), is refreshed in a
// transaction of its own; then compose.Finish refreshes the last and clears
// the fence, keyed, in the last transaction of the rebuild. With no person
// touched Finish is the keyed clear alone (amendment 497).
func (s *Service) refresh(req Request, sc owner.Scope, f people.Fence, affected map[people.ClusterID]bool) error {
	ids := make([]people.ClusterID, 0, len(affected))
	for c := range affected {
		ids = append(ids, c)
	}
	ids = people.UniqueClusters(ids)
	var last []people.ClusterID
	if n := len(ids); n > 0 {
		ids, last = ids[:n-1], ids[n-1:]
	}
	for _, c := range ids {
		if err := s.cfg.Catalog.Refresh(req.Deadline(wait.WriteForeground), sc, []people.ClusterID{c}); err != nil {
			return fmt.Errorf("refresh face cluster %d: %w", c, err)
		}
	}
	if err := s.cfg.Catalog.Finish(req.Deadline(wait.WriteForeground), sc, f, last); err != nil {
		return fmt.Errorf("finish the people rebuild: %w", err)
	}
	return nil
}

// result is the answer once the rebuild is done: the scope's assignments and
// people as they now are (clustering.go:266-288).
func (s *Service) result(req Request, sc owner.Scope, repo id.ID, p progress, started time.Time) (Result, error) {
	after, err := s.cfg.Catalog.Assignments(req.Deadline(wait.ReadSnapshot), sc, repo)
	if err != nil {
		return Result{}, fmt.Errorf("load rebuilt face cluster assignments: %w", err)
	}
	total, err := s.cfg.Catalog.List(req.Deadline(wait.ReadSnapshot), sc, peoplestore.ListQuery{Repository: repo, IncludeHidden: true})
	if err != nil {
		return Result{}, fmt.Errorf("count rebuilt face clusters: %w", err)
	}
	return Result{
		Repository: repo, CandidateFaces: p.candidates, ClusteredFaces: len(after), NoiseFaces: p.candidates - len(after),
		ClustersCreated: p.created, ClustersReused: len(p.reused), ClustersTotal: int(total.Total),
		DurationMs: s.cfg.Clock.Now().Sub(started).Milliseconds(),
	}, nil
}

// recognizeScope is recognizePendingFacesConvergently (clustering.go:88-136):
// the scope's unclustered faces are read once, best first; each is planned on
// the reader and published in a transaction of its own (compose.Publish) in
// RecognizeCore, and those deferred are then published again in
// RecognizeJoin; then the scope's empty unconfirmed people go. It reports the
// number of people founded and the people joined.
func (s *Service) recognizeScope(req Request, sc owner.Scope, rs recognitionScope, filter peoplestore.ScopeFilter) (int, map[people.ClusterID]bool, error) {
	pending, err := s.cfg.Catalog.Unclustered(req.Deadline(wait.ReadSnapshot), sc, rs.user, rs.space, filter)
	if err != nil {
		return 0, nil, fmt.Errorf("load pending face recognition candidates: %w", err)
	}
	created, joined := 0, map[people.ClusterID]bool{}
	var deferred []people.FaceVector
	for _, mode := range []people.RecognitionMode{people.RecognizeCore, people.RecognizeJoin} {
		list := pending
		if mode == people.RecognizeJoin {
			list = deferred
		}
		for _, fv := range list {
			out, err := s.publish(req, sc, rs, fv, mode)
			if err != nil {
				return 0, nil, err
			}
			created += len(out.Created)
			for _, c := range out.Joined {
				joined[c] = true
			}
			if out.Deferred {
				deferred = append(deferred, fv)
			}
		}
	}
	if err := s.cfg.Catalog.SweepEmpty(req.Deadline(wait.WriteForeground), sc, true); err != nil {
		return 0, nil, fmt.Errorf("delete empty face clusters: %w", err)
	}
	return created, joined, nil
}

// plan is planExistingFace (recognition.go:122-133): the high-water face id,
// then the face's neighbourhood (people.Neighbourhood) among the owner's
// faces of its space, on the reader.
func (s *Service) plan(req Request, rs recognitionScope, fv people.FaceVector) (people.Plan, error) {
	hw, err := s.cfg.Catalog.HighWater(req.Deadline(wait.ReadSnapshot), owner.Of(rs.user))
	if err != nil {
		return people.Plan{}, fmt.Errorf("read face high-water id: %w", err)
	}
	near, err := s.cfg.Catalog.Vectors(req.Deadline(wait.ReadSnapshot), owner.Of(rs.user), peoplestore.VectorFilter{
		Owner: rs.user, Space: rs.space, MinConf: float64(people.MinScore), Exclude: fv.ID,
	})
	if err != nil {
		return people.Plan{}, fmt.Errorf("list face neighbours: %w", err)
	}
	nb, _ := people.Neighbourhood(near, fv.ID, fv.Embedding)
	return people.Plan{HighWater: hw, Face: people.Node{
		ID: fv.ID, Candidate: true, Embedding: fv.Embedding, Confidence: fv.Confidence, Size: fv.Size, Neighbors: nb,
	}}, nil
}

// publish is publishPendingFace (clustering.go:138-162): the face is planned
// on the reader, then decided and written in one transaction on the
// foreground writer (compose.Publish): the face re-read in any state, the
// people founded for it, its membership, and the refresh of the people it
// touched.
func (s *Service) publish(req Request, sc owner.Scope, rs recognitionScope, fv people.FaceVector, mode people.RecognitionMode) (compose.Published, error) {
	p, err := s.plan(req, rs, fv)
	if err != nil {
		return compose.Published{}, err
	}
	out, err := s.cfg.Catalog.Publish(req.Deadline(wait.WriteForeground), sc, rs.user, rs.space, p, mode)
	if err != nil {
		return compose.Published{}, fmt.Errorf("publish face %d: %w", fv.ID, err)
	}
	return out, nil
}
