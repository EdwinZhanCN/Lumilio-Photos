package compose_test

import (
	"testing"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	scanstore "lumilio.dev/server/internal/scan/store"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/sidecar"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload/compose"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

type world struct {
	t     *testing.T
	d     *catalogtest.DB
	alice owner.UserID
	repo  id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, sidecarstore.Schema, albumstore.Schema, uploadstore.Schema, scanstore.Schema)
	d.SetNow(epoch)
	w := &world{t: t, d: d, repo: id.Nth(2000)}
	got, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("h")}))
	if err != nil {
		t.Fatal(err)
	}
	w.alice = got.User.ID
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: w.repo, Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	return w
}

func write[T any](w *world, f db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, f)
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func read[T any](w *world, f db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, f)
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func (w *world) known(path, seed string) scanstore.KnownContent {
	return scanstore.KnownContent{
		Repository: w.repo, Owner: w.alice, Path: path, PathKey: path, ParentKey: "", Type: asset.Photo, MimeType: "image/jpeg",
		FullHash: assetstoretest.Hash(seed), Stat: asset.Stat{Size: 10, MtimeNS: 1000},
	}
}

// The known-content bind, when the new Asset inherits another's user facts
// (the in-place carry-over rule), copies them in its own transaction and then
// restores the sidecar facts last (amendments 449, 450).
func TestBindKnownCopiesTheUserFactsOfTheCarriedOverAsset(t *testing.T) {
	w := newWorld(t)
	scope := owner.Of(w.alice)
	first := write(w, compose.BindKnown(scope, w.known("one.jpg", "one"), nil))
	// A second file of the same content keeps the first Asset from being re-pointed.
	write(w, compose.BindKnown(scope, w.known("copy.jpg", "one"), nil))
	rating := int64(4)
	write(w, func(tx db.Tx) (struct{}, error) {
		return struct{}{}, (assetstore.Assets{}).SetRatingAndLiked(tx, first.Asset, &rating, true)
	})
	second := write(w, compose.BindKnown(scope, w.known("one.jpg", "two"), nil))
	if !second.Created || second.CopyFrom != first.Asset || second.Asset == first.Asset {
		t.Fatalf("second = %+v, first %+v", second.KnownBound, first.KnownBound)
	}
	got := read(w, func(q db.Query) (assetstore.Asset, error) { return (assetstore.Assets{}).ByID(q, second.Asset) })
	if got.Rating == nil || *got.Rating != 4 || !got.Liked {
		t.Errorf("the new Asset inherited rating %v liked %v", got.Rating, got.Liked)
	}
	if second.Restore != sidecar.RestoreNone {
		t.Errorf("restore = %q with no sidecar", second.Restore)
	}
}

// A sidecar record is applied after the bind, in its transaction.
func TestBindKnownRestoresTheSidecarFacts(t *testing.T) {
	w := newWorld(t)
	rating := 5
	rec := sidecar.Record{
		Content:   sidecar.Content{HashAlgorithm: "blake3-v1", ContentHash: assetstoretest.Hash("sidecar"), Size: 10},
		Facts:     sidecar.Facts{Rating: &rating, Liked: true},
		UpdatedAt: epoch,
	}
	got := write(w, compose.BindKnown(owner.Of(w.alice), w.known("s.jpg", "sidecar"), &rec))
	if got.Restore != sidecar.RestoreApplied {
		t.Errorf("restore = %q", got.Restore)
	}
	a := read(w, func(q db.Query) (assetstore.Asset, error) { return (assetstore.Assets{}).ByID(q, got.Asset) })
	if a.Rating == nil || *a.Rating != 5 || !a.Liked {
		t.Errorf("asset = %+v", a)
	}
}

// A refusal of any step fails the whole transaction: nothing is bound.
func TestBindKnownIsOneTransaction(t *testing.T) {
	w := newWorld(t)
	k := w.known("bad.jpg", "bad")
	k.Owner = 0
	if _, err := catalogtest.Write(t, w.d, compose.BindKnown(owner.Of(w.alice), k, nil)); err == nil {
		t.Fatal("an invalid known content was bound")
	}
	n := read(w, func(q db.Query) (int, error) {
		var n int
		return n, q.Row("SELECT COUNT(*) FROM repository_entries WHERE kind = 'file'").Scan(&n)
	})
	if n != 0 {
		t.Errorf("entries = %d", n)
	}
}

func TestPrecheckAndRecorded(t *testing.T) {
	w := newWorld(t)
	got := write(w, compose.BindKnown(owner.Of(w.alice), w.known("p.jpg", "p"), nil))
	if rec := read(w, compose.Recorded(w.repo, assetstoretest.Hash("p"))); rec == nil || rec.Asset != got.Asset || rec.Entry != got.Entry {
		t.Errorf("recorded = %+v", rec)
	}
	if rec := read(w, compose.Recorded(w.repo, assetstoretest.Hash("nothing"))); rec != nil {
		t.Errorf("recorded = %+v", rec)
	}
	if rec := read(w, compose.Recorded(id.Nth(3000), assetstoretest.Hash("p"))); rec != nil {
		t.Errorf("another Repository: %+v", rec)
	}
	m := read(w, compose.Precheck(owner.Of(w.alice), w.repo, []compose.File{{Hash: assetstoretest.Hash("p"), Size: 10}, {Hash: assetstoretest.Hash("p"), Size: 11}}))
	if len(m) != 2 || m[0] == nil || m[0].AssetID != got.Asset.String() || m[0].Filename != "p.jpg" || m[1] != nil {
		t.Errorf("precheck = %+v", m)
	}
	if m := read(w, compose.Precheck(owner.Of(w.alice), id.Nth(3000), []compose.File{{Hash: assetstoretest.Hash("p"), Size: 10}})); m[0] != nil {
		t.Errorf("another Repository's precheck: %+v", m)
	}
}

// The precheck matches only Assets of its scope (DESIGN 6.3, INV-07, amendment
// 571, B-571a): alice's Asset matches by its full hash and by its quick
// fingerprint for alice and for owner.Everyone(), never for bob; the invalid
// scope runs no statement and matches nothing.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	bob, err := catalogtest.Write(t, w.d, authstore.Users{}.Register(authstore.Registration{Username: "bob", PasswordHash: "h", UserHandle: []byte("b")}))
	if err != nil {
		t.Fatal(err)
	}
	quick, version := assetstoretest.Hash("quick"), compose.QuickFingerprintVersion
	k := w.known("p.jpg", "p")
	k.Stat.QuickFingerprint, k.Stat.QuickFingerprintVersion = &quick, &version
	got := write(w, compose.BindKnown(owner.Of(w.alice), k, nil))
	files := []compose.File{
		{Hash: assetstoretest.Hash("p"), Size: 10},
		{Hash: quick, Size: 10, IsQuick: true, FingerprintVersion: &version},
	}
	for name, c := range map[string]struct {
		sc   owner.Scope
		want bool
	}{
		"alice":    {owner.Of(w.alice), true},
		"everyone": {owner.Everyone(), true},
		"bob":      {owner.Of(bob.User.ID), false},
		"invalid":  {owner.Of(0), false},
	} {
		m := read(w, compose.Precheck(c.sc, w.repo, files))
		if len(m) != len(files) {
			t.Fatalf("%s: %d results", name, len(m))
		}
		for i, r := range m {
			switch {
			case c.want && (r == nil || r.AssetID != got.Asset.String() || r.Filename != "p.jpg"):
				t.Errorf("%s: file %d = %+v, want alice's Asset", name, i, r)
			case !c.want && r != nil:
				t.Errorf("%s: file %d = %+v, want no match", name, i, r)
			}
		}
	}
}
