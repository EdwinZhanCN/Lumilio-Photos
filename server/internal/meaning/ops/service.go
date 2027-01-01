package ops

import (
	"errors"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

const (
	// Interval is how often the loop looks for pictures that were read.
	Interval = 5 * time.Second
	// joinBatch is how many pictures join a map in one step.
	joinBatch = 200
	// vectorPage is how many Assets' vectors one read takes, so no snapshot is
	// held long and memory stays small.
	vectorPage = 512
	// neighbourhood is how many vectors a nearest-neighbour read asks for first:
	// a video has many, and five pictures are wanted.
	neighbourhood = 48
	// landmarks is how many pictures of the map a new one is compared with when
	// its nearest neighbours are all as new as it is.
	landmarks = 512
	// maxRetry is the longest a failed step waits to be tried again.
	maxRetry = time.Hour
	// Neighbours is how many pictures one sits beside.
	Neighbours = 5
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Lumen embeds the prompts of the vocabulary.
	Lumen lumenops.Client
	Clock clock.Clock
	IDs   id.Source
	Log   *slog.Logger
}

// Service keeps the maps.
type Service struct {
	cfg Config
	log *slog.Logger
	// watched is what the loop, and only it, remembers of each owner's map.
	watched map[owner.UserID]*watch
	words   learned
}

// watch is how an owner's map has fared.
type watch struct {
	// waiting is how many pictures waited at the last look, and since when that
	// many did.
	waiting      int
	since        time.Time
	step, naming retry
}

// retry holds back work that failed: failed counts the times in a row, and it is
// not tried before again.
type retry struct {
	failed int
	again  time.Time
}

func (r *retry) ready(now time.Time) bool { return !now.Before(r.again) }

// done tells how the work went. A failure waits twice as long as the one before
// it, at most longest.
func (r *retry) done(err error, now time.Time, longest time.Duration) {
	if err == nil {
		*r = retry{}
		return
	}
	r.again = now.Add(min(longest, Interval<<min(r.failed, 16)))
	r.failed++
}

func (s *Service) watch(user owner.UserID) *watch {
	w := s.watched[user]
	if w == nil {
		w = &watch{}
		s.watched[user] = w
	}
	return w
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Lumen == nil {
		cfg.Lumen = lumenops.Disabled{Clock: cfg.Clock}
	}
	return &Service{cfg: cfg, log: log, watched: map[owner.UserID]*watch{}}
}

// Run is the loop meaning-maps: at its start and every Interval, each owner
// whose pictures were read since gets their map's next step. An error is logged
// and tried again later; the loop ends with the generation.
func (s *Service) Run(stop wait.Deadline) {
	var never wait.Signal
	w := never.Waiter()
	for {
		if err := s.Look(stop); err != nil && stop.Err() == nil {
			s.log.Warn("map of meaning: update failed", "err", err)
		}
		_ = w.Wait(stop.Until(s.cfg.Clock.Now().Add(Interval)))
		if stop.Err() != nil {
			return
		}
	}
}

// Look gives each due map its next step, then names the maps that are not named
// with all that is known now. One owner's failure does not hold up the
// others, and work that failed waits twice as long each time before it is tried
// again.
func (s *Service) Look(dl wait.Deadline) error {
	space, err := s.cfg.Catalog.Space(dl)
	if err != nil || space == nil {
		return err
	}
	due, err := s.cfg.Catalog.Due(dl)
	if err != nil {
		return err
	}
	var failed error
	for _, d := range due {
		now, w := s.cfg.Clock.Now(), s.watch(d.Owner)
		if w.waiting != d.Waiting || w.since.IsZero() {
			w.waiting, w.since = d.Waiting, now
		}
		if !w.step.ready(now) {
			continue
		}
		err := s.step(dl, d, space.ID, now.Sub(w.since))
		if errors.Is(err, store.ErrStale) {
			err = nil
		}
		failed = errors.Join(failed, err)
		w.step.done(err, s.cfg.Clock.Now(), maxRetry)
	}
	return errors.Join(failed, s.learn(dl, *space), s.name(dl, *space))
}

func (s *Service) step(dl wait.Deadline, d store.Due, space int64, rested time.Duration) error {
	head, err := s.cfg.Catalog.Head(dl, d.Owner)
	if err != nil {
		return err
	}
	state := meaning.State{Waiting: d.Waiting, Rested: rested}
	if head != nil {
		state.Exists, state.SameSpace = true, head.Space == space
		state.ComputedAt, state.Computed, state.Arrived = head.ComputedAt, head.Computed, int(head.LastSeq)
		if !state.SameSpace {
			if state.Reread, err = s.cfg.Catalog.Reread(dl, d.Owner, space); err != nil {
				return err
			}
		}
	}
	switch meaning.Next(state, s.cfg.Clock.Now()) {
	case meaning.StepCompute:
		return s.compute(dl, d.Owner, space)
	case meaning.StepJoin:
		return s.join(dl, d.Owner, space, *head)
	case meaning.StepNone:
	}
	return nil
}

// compute makes the owner's map anew.
func (s *Service) compute(dl wait.Deadline, user owner.UserID, space int64) error {
	started := s.cfg.Clock.Now()
	// The arrivals are listed first: what is read after is looked at again.
	seen, err := s.cfg.Catalog.Arrived(dl, user, 1<<31-1)
	if err != nil {
		return err
	}
	assets, err := s.cfg.Catalog.Assets(dl, user, space)
	if err != nil {
		return err
	}
	kept, vectors, basis, err := s.reduce(dl, space, assets)
	if err != nil {
		return err
	}
	points, err := s.cfg.Catalog.Points(dl, user)
	if err != nil {
		return err
	}
	areas, err := s.cfg.Catalog.Regions(dl, user)
	if err != nil {
		return err
	}
	at := make(map[id.ID]int, len(kept))
	for i, a := range kept {
		at[a] = i
	}
	old := make([]*meaning.Point, len(kept))
	for _, p := range points {
		if i, ok := at[p.Asset]; ok {
			old[i] = &p.At
		}
	}
	regions, err := meaning.Divide(vectors, dl.Err)
	if err != nil {
		return err
	}
	if s.words.space == space {
		regions = meaning.Merge(regions, basis, vectors, s.words.all)
	}
	centres := basis.Centres(regions, vectors)
	deepest := meaning.Deepest(regions, len(kept))
	places, err := meaning.Layout(vectors, meaning.Order(deepest), old, dl.Err)
	if err != nil {
		return err
	}
	meaning.Match(regions, before(points, areas, at), len(kept), s.cfg.IDs.New)
	m := store.Computed{Space: space, Seen: seen, Before: areas, Points: make([]meaning.Placed, len(kept))}
	for i, r := range regions {
		a := meaning.Area{ID: r.ID, Level: r.Level, Shape: meaning.ShapeOf(r.Members, places), Centroid: centres[i], Size: len(r.Members)}
		if r.Parent >= 0 {
			a.Parent = regions[r.Parent].ID
		}
		m.Areas = append(m.Areas, a)
	}
	for i, a := range kept {
		m.Points[i] = meaning.Placed{Asset: a, At: places[i]}
		if d := deepest[i]; d >= 0 {
			m.Points[i].Region = regions[d].ID
		}
	}
	if err := s.cfg.Catalog.Publish(dl, user, m); err != nil {
		return err
	}
	s.log.Info("map of meaning computed", "owner", int64(user), "assets", len(kept), "regions", len(regions),
		"duration", s.cfg.Clock.Now().Sub(started))
	return nil
}

// before is the regions of the map before over the new collection's pictures:
// each holds those of its children.
func before(points []meaning.Placed, areas []meaning.Area, at map[id.ID]int) []meaning.Old {
	index := make(map[id.ID]int, len(areas))
	out := make([]meaning.Old, len(areas))
	for i, a := range areas {
		index[a.ID] = i
		out[i] = meaning.Old{ID: a.ID, Corrected: a.Custom != "" || a.Hidden}
	}
	for _, p := range points {
		member, ok := at[p.Asset]
		if !ok {
			continue
		}
		for region := p.Region; !region.IsZero(); {
			i, ok := index[region]
			if !ok {
				break
			}
			out[i].Members = append(out[i].Members, member)
			region = areas[i].Parent
		}
	}
	return out
}

// reduce reads the Assets' vectors twice, a page at a time: an even sample of
// them to fit the reduction, then all of them to apply it. An Asset whose vector
// went meanwhile, or has another length, is left out.
func (s *Service) reduce(dl wait.Deadline, space int64, assets []id.ID) ([]id.ID, [][]float32, meaning.Basis, error) {
	sample := assets
	if len(assets) > meaning.MaxSample {
		sample = make([]id.ID, meaning.MaxSample)
		for i := range sample {
			sample[i] = assets[i*len(assets)/meaning.MaxSample]
		}
	}
	var fitted [][]float32
	err := s.pages(dl, space, sample, func(_ id.ID, v []float32) {
		if len(fitted) == 0 || len(v) == len(fitted[0]) {
			fitted = append(fitted, v)
		}
	})
	if err != nil {
		return nil, nil, meaning.Basis{}, err
	}
	basis := meaning.FitBasis(fitted)
	kept := make([]id.ID, 0, len(assets))
	vectors := make([][]float32, 0, len(assets))
	err = s.pages(dl, space, assets, func(a id.ID, v []float32) {
		if len(v) == len(basis.Mean) {
			kept, vectors = append(kept, a), append(vectors, basis.Reduce(v))
		}
	})
	return kept, vectors, basis, err
}

// pages gives each Asset's one vector, a video's being the mean of its frames.
// A vector that is no direction, which a node should not have answered with, is
// left out: one would spoil the whole map.
func (s *Service) pages(dl wait.Deadline, space int64, assets []id.ID, each func(id.ID, []float32)) error {
	for from := 0; from < len(assets); from += vectorPage {
		rows, err := s.cfg.Catalog.Vectors(dl, space, assets[from:min(from+vectorPage, len(assets))])
		if err != nil {
			return err
		}
		for i := 0; i < len(rows); {
			j := i + 1
			for j < len(rows) && rows[j].Asset == rows[i].Asset {
				j++
			}
			if v := mean(rows[i:j]); meaning.Usable(v) {
				each(rows[i].Asset, v)
			}
			i = j
		}
	}
	return nil
}

// mean is the unit-length mean of an Asset's vectors, nil when they have none.
func mean(rows []store.Vector) []float32 {
	if len(rows) == 1 {
		return rows[0].Vector
	}
	vectors := make([][]float32, len(rows))
	for i, r := range rows {
		vectors[i] = r.Vector
	}
	v, err := search.EnsemblePrototype(vectors)
	if err != nil {
		return nil
	}
	return v
}

// join places the pictures read since beside their nearest neighbours. One that
// has its place already, as a picture read again or taken out of the trash has,
// keeps it until the map is computed, and is told as an arrival again.
func (s *Service) join(dl wait.Deadline, user owner.UserID, space int64, head meaning.Head) error {
	arrived, err := s.cfg.Catalog.Arrived(dl, user, joinBatch)
	if err != nil {
		return err
	}
	on, err := s.cfg.Catalog.Points(dl, user)
	if err != nil {
		return err
	}
	known := make(map[id.ID]meaning.Placed, len(on))
	taken := make([]meaning.Point, len(on))
	var computed []meaning.Placed
	for i, p := range on {
		known[p.Asset], taken[i] = p, p.At
		if p.Seq == 0 {
			computed = append(computed, p)
		}
	}
	if len(computed) == 0 {
		computed = on
	}
	t := table{places: make(map[id.ID]meaning.Placed, len(computed))}
	for _, p := range computed {
		t.places[p.Asset] = p
	}
	for i := range min(landmarks, len(computed)) {
		t.marks = append(t.marks, computed[i*len(computed)/min(landmarks, len(computed))].Asset)
	}
	ground := meaning.NewGround(taken)
	var points []meaning.Placed
	var fresh []id.ID
	for _, a := range arrived {
		if p, on := known[a]; on {
			points = append(points, p)
		} else {
			fresh = append(fresh, a)
		}
	}
	var failed error
	err = s.pages(dl, space, fresh, func(a id.ID, v []float32) {
		if failed != nil {
			return
		}
		near, err := s.beside(dl, user, space, a, v, t)
		if err != nil {
			failed = err
			return
		}
		at, region := meaning.Join(near)
		points = append(points, meaning.Placed{Asset: a, At: ground.Take(at), Region: region})
	})
	if err := errors.Join(err, failed); err != nil {
		return err
	}
	return s.cfg.Catalog.Join(dl, user, head, points, arrived)
}

// table is the pictures that others join a map beside: those its computation
// placed. One that joined took a free place, which may be some way from where it
// belongs; beside it the next would go farther still.
type table struct {
	places map[id.ID]meaning.Placed
	// marks are an even sample of them.
	marks []id.ID
}

// beside is the placed pictures nearest a vector, nearest first. Those nearest
// of all can be as new as it is, as when a trip comes in: then it is compared with the map's landmarks.
func (s *Service) beside(dl wait.Deadline, user owner.UserID, space int64, self id.ID, v []float32, t table) ([]meaning.Neighbour, error) {
	for _, among := range [][]id.ID{nil, t.marks} {
		hits, err := s.cfg.Catalog.Nearest(dl, user, searchstore.NearestQuery{Space: space, Vector: v, Limit: neighbourhood, Assets: among})
		if err != nil {
			return nil, err
		}
		var out []meaning.Neighbour
		for _, c := range pictures(hits, self) {
			if p, on := t.places[c.Asset]; on && len(out) < Neighbours {
				out = append(out, meaning.Neighbour{At: p.At, Region: p.Region, Distance2: c.Distance})
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}

// pictures keeps the nearest vector of each picture but self, nearest first.
func pictures(hits []search.Hit, self id.ID) []search.Hit {
	seen := map[id.ID]bool{self: true}
	var out []search.Hit
	for _, h := range hits {
		if !seen[h.Asset] {
			seen[h.Asset] = true
			out = append(out, h)
		}
	}
	return out
}

// Correct applies a person's correction to a region of their map.
func (s *Service) Correct(dl wait.Deadline, user owner.UserID, region id.ID, c store.Correction) (meaning.Area, error) {
	return s.cfg.Catalog.Correct(dl, user, region, c)
}
