package store_test

import (
	"slices"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/classifier/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	defs   = store.Definitions{}
	frames = store.Frames{}
	at     = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
)

func open(t *testing.T) *catalogtest.DB {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema, store.Schema)
	d.SetNow(at)
	return d
}

func read[T any](t *testing.T, d *catalogtest.DB, r db.Read[T]) T {
	t.Helper()
	v, err := catalogtest.Read(t, d, r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return v
}

func slugs(ds []classifier.Definition) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Slug)
	}
	return out
}

type stored struct {
	negNull   bool
	model     string
	dims      int64
	builtAt   int64
	updatedAt int64
}

func row(t *testing.T, d *catalogtest.DB, slug string) stored {
	t.Helper()
	return read(t, d, func(q db.Query) (stored, error) {
		var s stored
		var model *string
		var dims, built *int64
		err := q.Row(`SELECT negative_prototype IS NULL, prototype_model, prototype_dimensions, prototype_built_at, updated_at FROM classifier_definitions WHERE slug = ?`, slug).
			Scan(&s.negNull, &model, &dims, &built, &s.updatedAt)
		if model != nil {
			s.model = *model
		}
		if dims != nil {
			s.dims = *dims
		}
		if built != nil {
			s.builtAt = *built
		}
		return s, err
	})
}

// The three seed rows are read back by Enabled in id order, word for word
// (MIG:2749-2772): no prototype yet, threshold 0.03, the old prompts.
func TestSeedRowsAreEnabled(t *testing.T) {
	d := open(t)
	got := read(t, d, defs.Enabled())
	if want := []string{"documents", "receipts", "illustration"}; !slices.Equal(slugs(got), want) {
		t.Fatalf("enabled %v, want %v", slugs(got), want)
	}
	for i, def := range got {
		if def.ID != int64(i+1) || def.Threshold != 0.03 || !def.Enabled || def.Category != "smart_album" || def.Positive != nil || def.Model != "" || def.Dimensions != 0 {
			t.Errorf("seed %d: %+v", i, def)
		}
	}
	if got[1].TagName != "receipt" || got[1].DisplayName != "Receipts" || len(got[1].PositivePrompts) != 5 || got[1].NegativePrompts[3] != "a photo of people" {
		t.Errorf("receipts %+v", got[1])
	}
	if len(got[2].PositivePrompts) != 10 || got[2].PositivePrompts[9] != "a screenshot of a digital comic" {
		t.Errorf("illustration prompts %v", got[2].PositivePrompts)
	}
	created := read(t, d, func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(`SELECT count(*) FROM classifier_definitions WHERE created_at = 0 AND updated_at = 0 AND prototype_built_at IS NULL`).Scan(&n)
		return n, err
	})
	if created != 3 {
		t.Errorf("%d seed rows created and updated at 0", created)
	}
}

// Scored is empty on a fresh catalog and holds a definition once its
// prototypes are saved; the save writes the model, the dimensions and both
// instants at tx.Now().
func TestScoredAfterSave(t *testing.T) {
	d := open(t)
	if got := read(t, d, defs.Scored()); len(got) != 0 {
		t.Fatalf("scored on a fresh catalog: %v", slugs(got))
	}
	if _, err := catalogtest.Write(t, d, defs.SavePrototypes(2, db.Vector{0.6, 0.8}, db.Vector{1, 0}, "siglip")); err != nil {
		t.Fatal(err)
	}
	got := read(t, d, defs.Scored())
	if len(got) != 1 || got[0].Slug != "receipts" || got[0].Model != "siglip" || got[0].Dimensions != 2 ||
		!slices.Equal(got[0].Positive, []float32{0.6, 0.8}) || !slices.Equal(got[0].Negative, []float32{1, 0}) {
		t.Fatalf("scored %+v", got)
	}
	s := row(t, d, "receipts")
	if s.negNull || s.builtAt != at.UnixMicro() || s.updatedAt != at.UnixMicro() {
		t.Errorf("stored %+v", s)
	}
	if u := row(t, d, "documents"); u.updatedAt != 0 || u.model != "" {
		t.Errorf("another definition was written: %+v", u)
	}
}

// A save with no negative prototype writes NULL, an empty one as much as a
// nil one.
func TestSaveWithoutNegativeWritesNull(t *testing.T) {
	d := open(t)
	for _, neg := range []db.Vector{nil, {}} {
		if _, err := catalogtest.Write(t, d, defs.SavePrototypes(1, db.Vector{0, 1}, db.Vector{1, 0}, "m")); err != nil {
			t.Fatal(err)
		}
		if _, err := catalogtest.Write(t, d, defs.SavePrototypes(1, db.Vector{0, 1}, neg, "m")); err != nil {
			t.Fatal(err)
		}
		if s := row(t, d, "documents"); !s.negNull || s.dims != 2 {
			t.Errorf("negative %v: stored %+v", neg, s)
		}
		got := read(t, d, defs.Scored())
		if len(got) != 1 || got[0].Negative != nil {
			t.Errorf("negative %v: scored %+v", neg, got)
		}
	}
}

// A save of an id no definition has writes nothing and is no error.
func TestSaveOfUnknownIDWritesNothing(t *testing.T) {
	d := open(t)
	if _, err := catalogtest.Write(t, d, defs.SavePrototypes(99, db.Vector{1}, nil, "m")); err != nil {
		t.Fatalf("unknown id: %v", err)
	}
	if got := read(t, d, defs.Scored()); len(got) != 0 {
		t.Errorf("scored %v", slugs(got))
	}
	n := read(t, d, func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(`SELECT count(*) FROM classifier_definitions`).Scan(&n)
		return n, err
	})
	if n != 3 {
		t.Errorf("%d definitions", n)
	}
}

// A disabled definition is read by neither.
func TestDisabledIsNotRead(t *testing.T) {
	d := open(t)
	if _, err := catalogtest.Write(t, d, defs.SavePrototypes(3, db.Vector{1}, nil, "m")); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(`UPDATE classifier_definitions SET enabled = 0 WHERE id = 3`)
		return struct{}{}, err
	})); err != nil {
		t.Fatal(err)
	}
	if got := slugs(read(t, d, defs.Enabled())); !slices.Equal(got, []string{"documents", "receipts"}) {
		t.Errorf("enabled %v", got)
	}
	if got := read(t, d, defs.Scored()); len(got) != 0 {
		t.Errorf("scored %v", slugs(got))
	}
}

// library is a catalog with alice's photo a (vector 3,4), bob's photo b
// (vector 0,2) and alice's trashed photo c, each with a semantic vector in
// the default space sp.
type library struct {
	d          *catalogtest.DB
	alice, bob owner.UserID
	a, b       assetstoretest.Inserted
	sp         int64
}

func newLibrary(t *testing.T) library {
	t.Helper()
	d := open(t)
	users := map[string]owner.UserID{}
	for _, name := range []string{"alice", "bob"} {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("h-" + name)}))
		if err != nil {
			t.Fatal(err)
		}
		users[name] = r.User.ID
	}
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatal(err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	insert := func(who, name string, vec []float32) assetstoretest.Inserted {
		t.Helper()
		in, err := catalogtest.Write(t, d, db.Write[assetstoretest.Inserted](func(tx db.Tx) (assetstoretest.Inserted, error) {
			in, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: users[who], Repository: id.Nth(2000), Name: name})
			if err != nil {
				return in, err
			}
			return in, searchstore.Embeddings{}.Put(tx, in.Asset, search.EmbeddingSemantic, "m", vec, true)
		}))
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	a := insert("alice", "a.jpg", []float32{3, 4})
	b := insert("bob", "b.jpg", []float32{0, 2})
	c := insert("alice", "c.jpg", []float32{1, 0})
	if _, err := catalogtest.Write(t, d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, c)
		return struct{}{}, err
	})); err != nil {
		t.Fatal(err)
	}
	sp := read(t, d, searchstore.Embeddings{}.Default(search.EmbeddingSemantic))
	if sp == nil {
		t.Fatal("no default space")
	}
	return library{d: d, alice: users["alice"], bob: users["bob"], a: a, b: b, sp: sp.ID}
}

func assets(fs []classifier.Frame) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Asset)
	}
	slices.Sort(out)
	return out
}

// The preview's frames are, in the administrator's scope, every owner's
// active Assets' vectors in the space: a trashed Asset's are not read, nor
// another space's.
func TestActiveFrames(t *testing.T) {
	l := newLibrary(t)
	got := read(t, l.d, frames.Active(owner.Everyone(), l.sp))
	byAsset := map[string][]float32{}
	for _, f := range got {
		byAsset[f.Asset] = f.Vector
	}
	if len(got) != 2 || !slices.Equal(byAsset[l.a.Asset.String()], []float32{0.6, 0.8}) || !slices.Equal(byAsset[l.b.Asset.String()], []float32{0, 1}) {
		t.Errorf("frames %+v", got)
	}
	if got := read(t, l.d, frames.Active(owner.Everyone(), l.sp+1)); len(got) != 0 {
		t.Errorf("another space: %+v", got)
	}
}

// TestOwnerScope reads the frames as each scope (INV-07, amendment 174): a
// user's scope sees that user's vectors only, Everyone and System every
// owner's, and the invalid scope nothing.
func TestOwnerScope(t *testing.T) {
	l := newLibrary(t)
	a, b := l.a.Asset.String(), l.b.Asset.String()
	both := []string{a, b}
	slices.Sort(both)
	for _, c := range []struct {
		sc   owner.Scope
		want []string
	}{
		{owner.Of(l.alice), []string{a}},
		{owner.Of(l.bob), []string{b}},
		{owner.Everyone(), both},
		{owner.System(), both},
		{owner.Scope{}, nil},
	} {
		if got := assets(read(t, l.d, frames.Active(c.sc, l.sp))); !slices.Equal(got, c.want) {
			t.Errorf("scope %v: %v, want %v", c.sc, got, c.want)
		}
	}
}
