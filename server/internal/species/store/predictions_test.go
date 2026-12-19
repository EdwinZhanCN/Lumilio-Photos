package store_test

import (
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/species"
	"lumilio.dev/server/internal/species/store"
	"lumilio.dev/server/internal/species/store/speciesstoretest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var preds = store.Predictions{}

type world struct {
	t    *testing.T
	d    *catalogtest.DB
	user owner.UserID
	repo id.ID
	n    int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	d.SetNow(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	w := &world{t: t, d: d}
	r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	w.user = r.User.ID
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	rep, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2001), Name: "r1", Path: "/data/r1", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	}))
	if err != nil {
		t.Fatalf("repository: %v", err)
	}
	w.repo = rep.ID
	return w
}

func (w *world) photo() id.ID {
	w.t.Helper()
	w.n++
	var in assetstoretest.Inserted
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.user, Repository: w.repo, Name: "p" + string(rune('a'+w.n)), Type: asset.Photo})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("insert: %v", err)
	}
	return in.Asset
}

func (w *world) try(query string, args ...any) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	}))
	return err
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	if err := w.try(query, args...); err != nil {
		w.t.Fatalf("exec: %v", err)
	}
}

func (w *world) apply(a id.ID, inBio bool, p ...species.Prediction) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, store.ApplyPredictions(tx, a, inBio, p)
	}))
	return err
}

func (w *world) clear(a id.ID) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, store.ClearPredictions(tx, a)
	}))
	return err
}

func (w *world) labels(a id.ID) []species.Prediction {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, preds.OfAsset(a))
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) fts(term string) int64 {
	w.t.Helper()
	var n int64
	if _, err := catalogtest.Read(w.t, w.d, db.Read[int64](func(q db.Query) (int64, error) {
		return n, q.Row(`SELECT count(*) FROM species_search_fts WHERE species_search_fts MATCH ?`, term).Scan(&n)
	})); err != nil {
		w.t.Fatalf("fts: %v", err)
	}
	return n
}

// seed writes a prediction row directly, for the FTS and row-rule tests.
func (w *world) seed(a id.ID, label string, score float64) {
	w.exec(`INSERT INTO species_predictions (asset_id, label, score, created_at) VALUES (?, ?, ?, 1)`, a.String(), label, score)
}

func TestApplyPredictionsWithNoPredictionsClears(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo(), w.photo()
	w.seed(a, "old label", 0.8)
	w.seed(b, "other asset", 0.8)
	if err := w.apply(a, true); err != nil {
		t.Fatal(err)
	}
	if got := w.labels(a); len(got) != 0 {
		t.Errorf("empty apply left %+v", got)
	}
	if got := w.labels(b); len(got) != 1 {
		t.Errorf("empty apply touched another asset: %+v", got)
	}
}

func TestApplyPredictionsWritesAndReplaces(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo(), w.photo()
	w.seed(a, "old label", 0.8)
	w.seed(b, "other asset", 0.7)
	if err := w.apply(a, true, species.Prediction{Label: "one", Score: 0.25}, species.Prediction{Label: "two", Score: 0.75}); err != nil {
		t.Fatal(err)
	}
	got := w.labels(a)
	if len(got) != 2 || got[0].Label != "two" || got[0].Score != 0.75 || got[1].Label != "one" {
		t.Errorf("predictions = %+v", got)
	}
	if o := w.labels(b); len(o) != 1 || o[0].Label != "other asset" {
		t.Errorf("another asset changed: %+v", o)
	}
}

func TestApplyPredictionsOutsideABioAlbumWritesNone(t *testing.T) {
	w := newWorld(t)
	a := w.photo()
	w.seed(a, "old label", 0.8)
	if err := w.apply(a, false, species.Prediction{Label: "new", Score: 0.5}); err != nil {
		t.Fatal(err)
	}
	if got := w.labels(a); len(got) != 0 {
		t.Errorf("inBio false left %+v", got)
	}
}

func TestApplyPredictionsRowRulesFailTheTransaction(t *testing.T) {
	w := newWorld(t)
	a := w.photo()
	w.seed(a, "keep", 0.5)
	for name, p := range map[string][]species.Prediction{
		"score above 1":  {{Label: "y", Score: 1.5}},
		"score below 0":  {{Label: "y", Score: -0.5}},
		"repeated label": {{Label: "z", Score: 0.1}, {Label: "z", Score: 0.2}},
	} {
		if err := w.apply(a, true, p...); err == nil {
			t.Errorf("%s was stored", name)
		}
		if got := w.labels(a); len(got) != 1 || got[0].Label != "keep" {
			t.Errorf("%s: failed apply was not rolled back: %+v", name, got)
		}
	}
}

func TestClearPredictionsRemovesOneAssetsRows(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo(), w.photo()
	w.seed(a, "x", 0.8)
	w.seed(b, "y", 0.8)
	if err := w.clear(a); err != nil {
		t.Fatal(err)
	}
	if got := w.labels(a); len(got) != 0 {
		t.Errorf("clear left %+v", got)
	}
	if got := w.labels(b); len(got) != 1 {
		t.Errorf("clear touched another asset: %+v", got)
	}
}

func TestClearPredictionsRefusesAnIncompleteCall(t *testing.T) {
	w := newWorld(t)
	if err := w.clear(id.ID{}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("zero asset: %v", err)
	}
	if err := store.ClearPredictions(nil, id.Nth(1)); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("nil tx: %v", err)
	}
}

func TestPredictKitWritesTheRows(t *testing.T) {
	w := newWorld(t)
	a := w.photo()
	w.seed(a, "old", 0.1)
	_, err := catalogtest.Write(t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, speciesstoretest.Predict(tx, a, species.Prediction{Label: "Rucervus duvaucelii", Score: 0.5})
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := w.labels(a); len(got) != 1 || got[0].Label != "Rucervus duvaucelii" || got[0].Score != 0.5 {
		t.Errorf("Predict wrote %+v", got)
	}
}

func TestApplyRefusesAnIncompleteCommit(t *testing.T) {
	w := newWorld(t)
	if err := w.apply(id.ID{}, true, species.Prediction{Label: "x", Score: 0.5}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("zero asset: %v", err)
	}
}

func TestRowRules(t *testing.T) {
	w := newWorld(t)
	a := w.photo()
	w.seed(a, "x", 0.5)
	insert := `INSERT INTO species_predictions (asset_id, label, score, created_at) VALUES (?, ?, ?, 1)`
	for name, args := range map[string][]any{
		"score above 1":  {a.String(), "y", 1.5},
		"score below 0":  {a.String(), "y", -0.1},
		"repeated label": {a.String(), "x", 0.6},
		"unknown asset":  {id.Nth(999999).String(), "y", 0.6},
	} {
		if err := w.try(insert, args...); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}

func TestSearchIndexFollowsRows(t *testing.T) {
	w := newWorld(t)
	a := w.photo()
	w.seed(a, "Rucervus duvaucelii", 0.9)
	if got := w.fts("duvaucelii"); got != 1 {
		t.Errorf("indexed rows = %d, want 1", got)
	}
	w.exec(`UPDATE species_predictions SET label = 'Cervus elaphus' WHERE asset_id = ?`, a.String())
	if got := w.fts("duvaucelii"); got != 0 {
		t.Errorf("index kept the old label: %d", got)
	}
	if got := w.fts("elaphus"); got != 1 {
		t.Errorf("index missed the new label: %d", got)
	}
	if err := w.apply(a, true); err != nil {
		t.Fatal(err)
	}
	if got := w.fts("elaphus"); got != 0 {
		t.Errorf("index kept a deleted row: %d", got)
	}
}

func TestOfAssetOrder(t *testing.T) {
	w := newWorld(t)
	a := w.photo()
	w.seed(a, "low", 0.2)
	w.seed(a, "high", 0.9)
	got := w.labels(a)
	if len(got) != 2 || got[0].Label != "high" || got[0].Score != 0.9 || got[1].Label != "low" {
		t.Errorf("OfAsset = %+v", got)
	}
}
