package ops

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/meaning/words"
	"lumilio.dev/server/internal/search"
)

const (
	// learnBatch is how many concepts one look learns, so the node stays free for
	// the pictures it reads.
	learnBatch = 32
	// maxLearnRetry is the longest a node that did not answer is left alone.
	maxLearnRetry = 5 * time.Minute
	// refresh is how often a map is named again with nothing new to name it with:
	// the person may have made an album or named someone since.
	refresh = 6 * time.Hour
	// withTerms is what a map is named with while the vocabulary is not learned:
	// the person's own words and the species.
	withTerms = "terms"
)

// learned is the vocabulary in the space on hand, which only the loop uses.
type learned struct {
	space int64
	// of are the vectors by slug, and all the whole vocabulary once it is known.
	of  map[string][]float32
	all []meaning.Learned
	retry
}

// learn brings the vocabulary's vectors closer to whole: those stored, then a
// batch of those missing, each the mean of its prompts as the node embeds them.
// Once they are stored no node is needed to name a map.
func (s *Service) learn(dl wait.Deadline, space search.Space) error {
	l := &s.words
	if l.space != space.ID || l.of == nil {
		stored, err := s.cfg.Catalog.Words(dl, space.ID)
		if err != nil {
			return err
		}
		*l = learned{space: space.ID, of: map[string][]float32{}}
		for _, w := range stored {
			if c, ok := words.Find(w.Slug); ok && c.Digest() == w.Digest {
				l.of[w.Slug] = w.Vector
			}
		}
	}
	if l.all != nil || !l.ready(s.cfg.Clock.Now()) {
		return nil
	}
	var fresh []store.Word
	var failed error
	// A node that does not answer holds the loop up no longer than one search.
	batch := dl.Within(wait.SearchRequest)
	for _, c := range words.All() {
		if l.of[c.Slug] != nil {
			continue
		}
		if len(fresh) == learnBatch {
			break
		}
		v, err := s.embed(batch, space.Model, c)
		if err != nil {
			failed = err
			break
		}
		fresh = append(fresh, store.Word{Slug: c.Slug, Digest: c.Digest(), Vector: v})
	}
	if len(fresh) > 0 {
		if err := s.cfg.Catalog.SaveWords(dl, space.ID, fresh); err != nil {
			l.done(err, s.cfg.Clock.Now(), maxLearnRetry)
			return err
		}
		l.retry = retry{}
		for _, w := range fresh {
			l.of[w.Slug] = w.Vector
		}
	}
	l.done(failed, s.cfg.Clock.Now(), maxLearnRetry)
	if failed != nil {
		// A node that is away is ordinary; the names wait for it.
		s.log.Debug("map of meaning: the vocabulary waits for a node", "learned", len(l.of), "err", failed)
		return nil
	}
	if all := words.All(); len(l.of) == len(all) {
		l.all = make([]meaning.Learned, len(all))
		for i, c := range all {
			l.all[i] = meaning.Learned{Concept: c, Vector: l.of[c.Slug]}
		}
	}
	return nil
}

func (s *Service) embed(dl wait.Deadline, model string, c words.Concept) ([]float32, error) {
	vectors := make([][]float32, 0, len(c.Prompts))
	for _, p := range c.Prompts {
		e, err := s.cfg.Lumen.EmbedText(dl, p, model)
		if err != nil {
			return nil, err
		}
		if e.Space != model {
			return nil, fmt.Errorf("the prompts are embedded by %q, the pictures by %q", e.Space, model)
		}
		vectors = append(vectors, search.CanonicalizeSemantic(e.Vector))
	}
	v, err := search.EnsemblePrototype(vectors)
	if err == nil && !meaning.Usable(v) {
		err = errors.New("the prompts have no direction")
	}
	return v, err
}

// name names the maps that are not named with all that is known, and now and then
// every map again.
func (s *Service) name(dl wait.Deadline, space search.Space) error {
	maps, err := s.cfg.Catalog.Divided(dl, space.ID)
	if err != nil {
		return err
	}
	with := withTerms
	if s.words.space == space.ID && s.words.all != nil {
		with = words.Digest()
	}
	var failed error
	for _, m := range maps {
		w, now := s.watch(m.Owner), s.cfg.Clock.Now()
		if w.named.IsZero() {
			w.named = now
		}
		if (m.With == with && now.Sub(w.named) < refresh) || !w.naming.ready(now) {
			continue
		}
		err := s.nameMap(dl, m.Owner, space.ID, with)
		if err == nil {
			w.named = now
		} else if errors.Is(err, store.ErrStale) {
			err = nil
		}
		failed = errors.Join(failed, err)
		w.naming.done(err, s.cfg.Clock.Now(), maxRetry)
	}
	return failed
}

func (s *Service) nameMap(dl wait.Deadline, user owner.UserID, space int64, with string) error {
	m, err := s.cfg.Catalog.Subjects(dl, user)
	if err != nil {
		return err
	}
	var counted []meaning.Counted
	for _, kind := range store.Kinds {
		c, err := s.cfg.Catalog.Counted(dl, user, kind)
		if err != nil {
			return err
		}
		counted = append(counted, c...)
	}
	subjects, all := meaning.SubjectsOf(m.Areas, m.Shown, counted)
	var vocabulary []meaning.Learned
	if with != withTerms {
		vocabulary = s.words.all
		if err := s.sample(dl, user, space, subjects, vocabulary); err != nil {
			return err
		}
	}
	left, verdicts, joined := meaning.Name(subjects, all, vocabulary)
	n := store.Naming{Revision: m.Revision, Before: m.Areas, With: with, Joined: joined, Left: make([]meaning.Area, len(left))}
	for i, v := range verdicts {
		n.Left[i] = meaning.Area{ID: left[i].ID, Parent: left[i].Parent, Centroid: left[i].Centre, Size: left[i].Size, Title: v.Title}
		if v.Best != "" {
			// The person's own words are theirs: that they won is told, not what
			// they are.
			s.log.Debug("region of the map of meaning", "owner", int64(user), "level", left[i].Level, "size", left[i].Size,
				"named", string(v.Title.Kind), "best", v.Best, "inside", v.Inside, "outside", v.Outside)
		}
	}
	return s.cfg.Catalog.SaveNames(dl, user, n)
}

// sample asks an even sample of each region's pictures, those of its children
// included, how near they are to the vocabulary.
func (s *Service) sample(dl wait.Deadline, user owner.UserID, space int64, subjects []meaning.Subject, vocabulary []meaning.Learned) error {
	points, err := s.cfg.Catalog.Points(dl, user)
	if err != nil {
		return err
	}
	at := make(map[id.ID]int, len(subjects))
	for i, r := range subjects {
		at[r.ID] = i
	}
	members := make([][]id.ID, len(subjects))
	for _, p := range points {
		for i, ok := at[p.Region]; ok; i, ok = at[subjects[i].Parent] {
			members[i] = append(members[i], p.Asset)
		}
	}
	near := map[id.ID][]float32{}
	var asked []id.ID
	for i, all := range members {
		if n := meaning.Sampled; len(all) > n {
			some := make([]id.ID, n)
			for j := range some {
				some[j] = all[j*len(all)/n]
			}
			members[i] = some
		}
		for _, a := range members[i] {
			if _, ok := near[a]; !ok {
				near[a] = nil
				asked = append(asked, a)
			}
		}
	}
	if err := s.pages(dl, space, asked, func(a id.ID, v []float32) {
		near[a] = meaning.Likeness([][]float32{v}, vocabulary)[0]
	}); err != nil {
		return err
	}
	for i, all := range members {
		for _, a := range all {
			if row := near[a]; row != nil {
				subjects[i].Near = append(subjects[i].Near, row)
			}
		}
	}
	return nil
}
