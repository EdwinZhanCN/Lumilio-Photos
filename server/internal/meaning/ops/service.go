package ops

import (
	"errors"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/search"
)

const (
	// Interval is how often the loop looks for pictures that were read.
	Interval = 5 * time.Second
	// joinBatch is how many pictures join a map in one step.
	joinBatch = 200
	// vectorPage is how many Assets' vectors one read takes, so no snapshot is
	// held long and memory stays small.
	vectorPage = 512
	// neighbourhood is how many vectors a nearest-neighbour read asks for: a
	// video has many, and five pictures are wanted.
	neighbourhood = 48
	// Neighbours is how many pictures one sits beside.
	Neighbours = 5
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	Clock   clock.Clock
	IDs     id.Source
	Log     *slog.Logger
}

// Service keeps the maps.
type Service struct {
	cfg Config
	log *slog.Logger
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log}
}

// Run is the loop meaning-maps: at its start and every Interval, each owner
// whose pictures were read since gets their map's next step. An error is logged
// and tried again at the next look; the loop ends with the generation.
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

// Look gives each due map its next step. One owner's failure does not hold up
// the others.
func (s *Service) Look(dl wait.Deadline) error {
	due, err := s.cfg.Catalog.Due(dl)
	if err != nil || len(due) == 0 {
		return err
	}
	space, err := s.cfg.Catalog.Space(dl)
	if err != nil || space == nil {
		return err
	}
	var failed error
	for _, d := range due {
		if err := s.step(dl, d, space.ID); err != nil && !errors.Is(err, store.ErrStale) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (s *Service) step(dl wait.Deadline, d store.Due, space int64) error {
	head, err := s.cfg.Catalog.Head(dl, d.Owner)
	if err != nil {
		return err
	}
	state := meaning.State{Waiting: d.Waiting}
	if head != nil {
		state.Exists, state.SameSpace = true, head.Space == space
		state.ComputedAt, state.Computed, state.Arrived = head.ComputedAt, head.Computed, int(head.LastSeq)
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
	kept, vectors, err := s.reduce(dl, space, assets)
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
	regions := meaning.Divide(vectors)
	deepest := meaning.Deepest(regions, len(kept))
	places := meaning.Layout(vectors, meaning.Order(deepest), old)
	meaning.Match(regions, before(points, areas, at), len(kept), s.cfg.IDs.New)
	m := store.Computed{Space: space, Seen: seen, Points: make([]meaning.Placed, len(kept))}
	for _, r := range regions {
		a := meaning.Area{ID: r.ID, Level: r.Level, Shape: meaning.ShapeOf(r.Members, places)}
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
func (s *Service) reduce(dl wait.Deadline, space int64, assets []id.ID) ([]id.ID, [][]float32, error) {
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
		return nil, nil, err
	}
	basis := meaning.FitBasis(fitted)
	kept := make([]id.ID, 0, len(assets))
	vectors := make([][]float32, 0, len(assets))
	err = s.pages(dl, space, assets, func(a id.ID, v []float32) {
		if len(v) == len(basis.Mean) {
			kept, vectors = append(kept, a), append(vectors, basis.Reduce(v))
		}
	})
	return kept, vectors, err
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

// join places the pictures read since beside their nearest neighbours.
func (s *Service) join(dl wait.Deadline, user owner.UserID, space int64, head meaning.Head) error {
	arrived, err := s.cfg.Catalog.Arrived(dl, user, joinBatch)
	if err != nil {
		return err
	}
	// A picture that is on the map already was read again: it stays where it is
	// until the map is computed.
	known, err := s.cfg.Catalog.Places(dl, user, arrived)
	if err != nil {
		return err
	}
	var fresh []id.ID
	for _, a := range arrived {
		if _, on := known[a]; !on {
			fresh = append(fresh, a)
		}
	}
	var points []meaning.Placed
	var failed error
	err = s.pages(dl, space, fresh, func(a id.ID, v []float32) {
		if failed != nil {
			return
		}
		near, err := s.beside(dl, user, space, a, v)
		if err != nil {
			failed = err
			return
		}
		at, region := meaning.Join(a, near, head.Computed+int(head.LastSeq))
		points = append(points, meaning.Placed{Asset: a, At: at, Region: region})
	})
	if err := errors.Join(err, failed); err != nil {
		return err
	}
	return s.cfg.Catalog.Join(dl, user, head, points, arrived)
}

// beside is the placed pictures nearest a vector, nearest first.
func (s *Service) beside(dl wait.Deadline, user owner.UserID, space int64, self id.ID, v []float32) ([]meaning.Neighbour, error) {
	hits, err := s.cfg.Catalog.Nearest(dl, user, space, v, neighbourhood)
	if err != nil {
		return nil, err
	}
	near := pictures(hits, self)
	assets := make([]id.ID, len(near))
	for i, c := range near {
		assets[i] = c.Asset
	}
	places, err := s.cfg.Catalog.Places(dl, user, assets)
	if err != nil {
		return nil, err
	}
	out := make([]meaning.Neighbour, 0, Neighbours)
	for _, c := range near {
		p, on := places[c.Asset]
		if !on {
			continue
		}
		out = append(out, meaning.Neighbour{At: p.At, Region: p.Region, Distance2: c.Distance})
		if len(out) == Neighbours {
			break
		}
	}
	return out, nil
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
