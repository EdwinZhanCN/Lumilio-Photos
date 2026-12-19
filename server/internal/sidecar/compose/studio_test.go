package compose_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/sidecar/compose"
)

// Locate reads an active Asset, its content identity and its present entries
// with their Repositories, in the order media I/O prefers.
func TestLocateReadsTheAssetAndItsPlaces(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.duplicate(in, w.r2, "b.jpg", "a.jpg")
	l := view(w, compose.Studio{}.Locate(owner.Of(w.alice), in.Asset))
	if l.Asset != in.Asset || l.OriginalFilename != "a.jpg" || l.MimeType == "" || l.Hash != assetstoretest.Hash("a.jpg") || l.Size != 1000 {
		t.Fatalf("%+v", l)
	}
	if len(l.Places) != 2 || l.Places[0].Repository.ID != w.r1 || l.Places[0].Path != "a.jpg" || l.Places[1].Repository.ID != w.r2 || l.Places[1].Path != "b.jpg" {
		t.Fatalf("places %+v", l.Places)
	}
	if l.Places[0].Repository.Path != "/data/one" || l.Places[0].Repository.Rules.Case != "sensitive" {
		t.Fatalf("repository %+v", l.Places[0].Repository)
	}
}

// The old GetAsset answered an active Asset only: an unknown one and a trashed
// one are not found.
func TestLocateOfAnAssetThatIsNotActive(t *testing.T) {
	w := newWorld(t)
	if _, err := catalogtest.Read(t, w.d, compose.Studio{}.Locate(owner.Of(w.alice), id.Nth(99))); !errors.Is(err, compose.ErrNoAsset) {
		t.Fatalf("unknown: %v", err)
	}
	in := w.photo("a.jpg")
	w.trashEntry(in)
	if _, err := catalogtest.Read(t, w.d, compose.Studio{}.Locate(owner.Of(w.alice), in.Asset)); !errors.Is(err, compose.ErrNoAsset) {
		t.Fatalf("trashed: %v", err)
	}
}

// DESIGN 6.3 (amendment 174): Locate reads only what its scope sees. The
// Asset is its owner's, so another user and the invalid scope find nothing,
// and Everyone and System see it.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	bob := w.alice + 1
	for name, c := range map[string]struct {
		sc   owner.Scope
		seen bool
	}{
		"owner":      {owner.Of(w.alice), true},
		"another":    {owner.Of(bob), false},
		"invalid":    {owner.Scope{}, false},
		"everyone":   {owner.Everyone(), true},
		"the system": {owner.System(), true},
	} {
		_, err := catalogtest.Read(t, w.d, compose.Studio{}.Locate(c.sc, in.Asset))
		if c.seen && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !c.seen && !errors.Is(err, compose.ErrNoAsset) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
