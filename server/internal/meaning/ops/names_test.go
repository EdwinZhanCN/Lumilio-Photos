package ops

import (
	"errors"
	"fmt"
	"hash/fnv"
	stdmaps "maps"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/meaning/words"
	"lumilio.dev/server/internal/search"
)

// node embeds the prompts of some concepts as the tests' subjects, and every
// other one as a direction no picture has.
type node struct {
	lumenops.Disabled
	means map[string]int
	away  bool
	model string
	asked int
}

var errAway = errors.New("no node")

func (n *node) EmbedText(_ wait.Deadline, text, space string) (lumen.Embedding, error) {
	n.asked++
	if n.away {
		return lumen.Embedding{}, errAway
	}
	v := make([]float32, search.CanonicalDim)
	for _, c := range words.All() {
		if slices.Contains(c.Prompts, text) {
			if subject, ok := n.means[c.Slug]; ok {
				v[subject*7] = 1
				return lumen.Embedding{Vector: v, Space: n.model}, nil
			}
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(text))
	v[720+h.Sum32()%40] = 1
	return lumen.Embedding{Vector: v, Space: n.model}, nil
}

// named is a world of six subjects of forty pictures each, whose node knows
// some of them.
func named(t *testing.T) (*world, *node) {
	w := newWorld(t)
	n := &node{model: "m", means: map[string]int{"seaside": 0, "food": 1, "snow": 2, "documents": 3, "flowers": 4}}
	w.svc.cfg.Lumen = n
	for subject := range 6 {
		w.add(w.alice, subject, 40, true)
	}
	return w, n
}

// top is the names of the top-level regions by the subject their pictures are
// of, mixed regions left out.
func (w *world) top() map[int]meaning.Title {
	w.t.Helper()
	m := w.shown(w.alice)
	parent := map[string]string{}
	titles := map[string]meaning.Title{}
	for _, a := range m.Areas {
		parent[a.ID.String()], titles[a.ID.String()] = a.Parent.String(), a.Title
	}
	subjects := map[string]map[int]int{}
	for _, p := range m.Points {
		region := p.Region.String()
		for titles[parent[region]] != (meaning.Title{}) || slices.ContainsFunc(m.Areas, func(a meaning.Area) bool { return a.ID.String() == parent[region] }) {
			region = parent[region]
		}
		d, err := w.detail(p.Asset)
		if err != nil {
			w.t.Fatal(err)
		}
		if subjects[region] == nil {
			subjects[region] = map[int]int{}
		}
		subjects[region][subjectOf(d.Name)]++
	}
	out := map[int]meaning.Title{}
	for region, of := range subjects {
		if len(of) == 1 {
			for subject := range of {
				out[subject] = titles[region]
			}
		}
	}
	return out
}

// learn looks until the vocabulary is learned.
func (w *world) learn() {
	w.t.Helper()
	for range len(words.All())/learnBatch + 1 {
		w.look()
		w.pass(Interval)
	}
	if w.svc.words.all == nil {
		w.t.Fatal("the vocabulary is not learned")
	}
}

func TestRegionsGetNames(t *testing.T) {
	w, n := named(t)
	w.look()
	if m := w.shown(w.alice); m.Head.Revision != 1 || slices.ContainsFunc(m.Areas, func(a meaning.Area) bool { return a.Title.Kind != meaning.KindNone }) {
		t.Fatalf("named before the vocabulary was learned: %+v", m.Areas)
	}
	w.learn()
	top := w.top()
	for subject, slug := range map[int]string{0: "seaside", 1: "food", 2: "snow", 3: "documents", 4: "flowers", 5: ""} {
		title, ok := top[subject]
		if ok && title.Key != slug {
			t.Errorf("the region of subject %d is %+v, want %q", subject, title, slug)
		}
	}
	if len(top) < 4 {
		t.Errorf("%d regions are of one subject", len(top))
	}
	if m := w.shown(w.alice); m.Head.Revision != 2 {
		t.Errorf("new names at revision %d", m.Head.Revision)
	}

	// What was learned is kept: a server started again, with the node away, names
	// a map computed anew.
	n.away = true
	asked := n.asked
	w.svc = New(Config{Catalog: w.kit, Clock: w.clk, IDs: w.svc.cfg.IDs, Lumen: n})
	w.pass(time.Hour)
	for subject := range 6 {
		w.add(w.alice, subject, 6, true)
	}
	w.look()
	if again := w.top(); again[0].Key != "seaside" || n.asked != asked {
		t.Errorf("names %+v after asking %d times", again, n.asked-asked)
	}
	// Names that did not change are no new revision.
	if m := w.shown(w.alice); m.Head.Revision != 3 {
		t.Errorf("revision %d", m.Head.Revision)
	}
}

// Without a node the person's own words name regions, and the node is asked
// less and less often.
func TestNamesWithoutANode(t *testing.T) {
	w, n := named(t)
	n.away = true
	pictures := w.shownIDs(t, 0)
	if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (struct{}, error) {
		if _, err := tx.Exec(`INSERT INTO tags (tag_id, tag_name, is_ai_generated) VALUES (1, 'Our summer', 0), (2, 'photo', 1)`); err != nil {
			return struct{}{}, err
		}
		for _, a := range pictures {
			if _, err := tx.Exec(`INSERT INTO asset_tags (asset_id, tag_id, confidence, source) VALUES (?1, 1, 1, 'user'), (?1, 2, 1, 'ai')`, a); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 720 {
		w.look()
		w.pass(Interval)
	}
	if got := w.top()[0]; got != (meaning.Title{Kind: meaning.KindTag, Key: "Our summer"}) {
		t.Errorf("named %+v", got)
	}
	// An hour: at 0, 5, 15, 35, 75, 155 and 315 seconds, then every five minutes.
	if n.asked < 15 || n.asked > 19 {
		t.Errorf("an absent node was asked %d times in an hour", n.asked)
	}
}

// A node that embeds text with another model than the pictures' has nothing to
// say about them.
func TestNamesOfAnotherModel(t *testing.T) {
	w, n := named(t)
	n.model = "another"
	for range 20 {
		w.look()
		w.pass(Interval)
	}
	if len(w.svc.words.of) != 0 {
		t.Errorf("%d concepts learned from another model", len(w.svc.words.of))
	}
}

// A vocabulary that is not whole, as after a change of its prompts, leaves the
// names it gave.
func TestNamesOutliveAVocabularyChange(t *testing.T) {
	w, n := named(t)
	w.learn()
	before := w.top()
	w.exec(`UPDATE meaning_words SET digest = 'old' WHERE slug = 'snow'`)
	n.away = true
	w.svc = New(Config{Catalog: w.kit, Clock: w.clk, IDs: w.svc.cfg.IDs, Lumen: n})
	for range 3 {
		w.look()
		w.pass(refresh)
	}
	if after := w.top(); after[0].Key != "seaside" || !stdmaps.Equal(after, before) {
		t.Errorf("names %+v, were %+v", after, before)
	}
}

// A person who is hidden is off the map at once, and the region gets its next
// name when it is named again.
func TestNameOfAHiddenPerson(t *testing.T) {
	w, _ := named(t)
	w.exec(`INSERT INTO face_clusters (cluster_id, owner_id, cluster_name, created_at, updated_at) VALUES (1, ` + fmt.Sprint(int64(w.alice)) + `, 'Mia', 1, 1)`)
	for i, a := range w.shownIDs(t, 0) {
		w.exec(`INSERT INTO face_results (asset_id, model_id, created_at, updated_at) VALUES (?1, 'f', 1, 1)`, a)
		w.exec(`INSERT INTO face_items (id, asset_id, bounding_box, confidence, created_at) VALUES (?1, ?2, '[]', 1, 1)`, i+1, a)
		w.exec(`INSERT INTO face_cluster_members (cluster_id, face_id, similarity_score, confidence, created_at) VALUES (1, ?1, 1, 1, 1)`, i+1)
	}
	w.learn()
	if got := w.top()[0]; got != (meaning.Title{Kind: meaning.KindPerson, Key: "Mia"}) {
		t.Fatalf("named %+v", got)
	}
	w.exec(`UPDATE face_clusters SET is_hidden = 1`)
	if got := w.top()[0]; got != (meaning.Title{}) {
		t.Errorf("a hidden person's region is %+v", got)
	}
	w.pass(refresh)
	w.look()
	if got := w.top()[0]; got.Key != "seaside" {
		t.Errorf("named again %+v", got)
	}
}

// Regions that are one thing become one, with their pictures, unless the person
// corrected one, also while the names are being written.
func TestTwinsBecomeOne(t *testing.T) {
	w, _ := named(t)
	w.look()
	dl := wait.WriteBackground.Start(w.clk)
	m := w.shown(w.alice)
	var top []meaning.Area
	for _, a := range m.Areas {
		if a.Level == 0 {
			top = append(top, a)
		}
	}
	into, gone := top[0], top[1]
	naming := func() store.Naming {
		s, err := w.Subjects(dl, w.alice)
		if err != nil {
			t.Fatal(err)
		}
		n := store.Naming{Revision: s.Revision, Before: s.Areas, With: "test", Joined: []meaning.Joined{{Gone: gone.ID, Into: into.ID}}}
		for _, a := range s.Areas {
			if a.ID == gone.ID {
				continue
			}
			if a.ID == into.ID {
				a.Size += gone.Size
				a.Title = meaning.Title{Kind: meaning.KindConcept, Key: "seaside"}
			}
			n.Left = append(n.Left, a)
		}
		return n
	}
	name, late := "Honeymoon", naming()
	if _, err := w.svc.Correct(dl, w.alice, gone.ID, store.Correction{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if err := w.SaveNames(dl, w.alice, late); !errors.Is(err, store.ErrStale) {
		t.Errorf("joined a region that was just corrected: %v", err)
	}
	if err := w.SaveNames(dl, w.alice, naming()); err != nil {
		t.Fatal(err)
	}
	after := w.shown(w.alice)
	if after.Head.Revision != m.Head.Revision+1 || len(after.Areas) != len(m.Areas)-1 || len(after.Points) != len(m.Points) {
		t.Fatalf("head %+v, %d areas of %d, %d points", after.Head, len(after.Areas), len(m.Areas), len(after.Points))
	}
	for _, p := range after.Points {
		if p.Region.IsZero() || p.Region == gone.ID {
			t.Fatalf("%v is in %v", p.Asset, p.Region)
		}
	}
	for _, a := range after.Areas {
		if a.Parent == gone.ID {
			t.Errorf("%v is still inside the one that is gone", a.ID)
		}
		if a.ID == into.ID && (a.Size != into.Size+gone.Size || a.Min.X != min(into.Min.X, gone.Min.X) || a.Max.Y != max(into.Max.Y, gone.Max.Y) || a.Title.Key != "seaside") {
			t.Errorf("the joined region is %+v", a)
		}
	}
}

func TestTermsOfEveryKind(t *testing.T) {
	w, _ := named(t)
	a := w.shownIDs(t, 0)[0]
	w.look()
	for _, statement := range []string{
		`INSERT INTO albums (album_id, user_id, album_name, created_at, updated_at) VALUES (1, %[2]d, 'Trip', 1, 1), (2, %[3]d, 'Not hers', 1, 1)`,
		`INSERT INTO album_assets (album_id, asset_id, added_time) VALUES (1, '%[1]s', 1), (2, '%[1]s', 1)`,
		`INSERT INTO face_results (asset_id, model_id, created_at, updated_at) VALUES ('%[1]s', 'f', 1, 1)`,
		`INSERT INTO face_items (id, asset_id, bounding_box, confidence, created_at) VALUES (1, '%[1]s', '[]', 1, 1), (2, '%[1]s', '[]', 1, 1)`,
		`INSERT INTO face_clusters (cluster_id, owner_id, cluster_name, is_hidden, created_at, updated_at) VALUES (1, %[2]d, 'Mia', 0, 1, 1), (2, %[2]d, 'Hidden', 1, 1, 1)`,
		`INSERT INTO face_cluster_members (cluster_id, face_id, similarity_score, confidence, created_at) VALUES (1, 1, 1, 1, 1), (2, 2, 1, 1, 1)`,
		`INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, centroid_latitude, centroid_longitude, city, country, created_at, updated_at)
			VALUES ('00000000-0000-4000-8000-000000000001', %[2]d, '00000000-0000-4000-8000-0000000007d0', 'g', 1, 1, ' ', 'Japan', 1, 1)`,
		`INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at) VALUES ('00000000-0000-4000-8000-000000000001', '%[1]s', 1)`,
		`INSERT INTO species_predictions (asset_id, label, score, created_at) VALUES ('%[1]s', 'Animalia/Chordata/Aves/Passeriformes/Corvidae/Pica/pica/Eurasian magpie', 0.9, 1), ('%[1]s', 'Corvus', 0.2, 1)`,
	} {
		w.exec(fmt.Sprintf(statement+" -- %[1]s %[2]d %[3]d", a, w.alice, w.bob))
	}
	got := map[meaning.Term]int{}
	for _, kind := range store.Kinds {
		counted, err := w.Counted(wait.ReadSnapshot.Start(w.clk), w.alice, kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range counted {
			got[c.Term] += c.Assets
		}
	}
	want := []meaning.Term{
		{Kind: meaning.KindAlbum, Text: "Trip"}, {Kind: meaning.KindPerson, Text: "Mia"}, {Kind: meaning.KindPlace, Text: "Japan"},
		{Kind: meaning.KindSpecies, Text: "Eurasian magpie"},
	}
	for _, term := range want {
		if got[term] != 1 {
			t.Errorf("%+v is on %d pictures", term, got[term])
		}
	}
	if len(got) != len(want) {
		t.Errorf("terms %v", got)
	}
}

// shownIDs is alice's pictures of a subject.
func (w *world) shownIDs(t *testing.T, subject int) []string {
	t.Helper()
	rows, err := catalogtest.Read(t, w.d, func(q db.Query) ([]string, error) {
		rows := q.Rows(`SELECT asset_id FROM assets WHERE owner_id = ?1 AND original_filename LIKE ?2`, int64(w.alice), fmt.Sprintf("%d-%%", subject))
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				return nil, err
			}
			out = append(out, a)
		}
		return out, rows.Err()
	})
	if err != nil || len(rows) == 0 {
		t.Fatalf("pictures of subject %d: %d, %v", subject, len(rows), err)
	}
	return rows
}
