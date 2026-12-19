package compose_test

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share/compose"
)

// A caller shares their own active Assets; an administrator's scope reaches every
// owner's; both come back in the order of the identifiers, once, and an Asset in
// the trash is not offered.
func TestExplicitKeepsTheActiveAssetsTheScopeSees(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo(w.alice), w.photo(w.alice), w.photo(w.bob)
	trashed := w.photo(w.alice)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, trashed)
		return err
	})
	asked := []id.ID{c.Asset, trashed.Asset, b.Asset, id.Nth(9999), a.Asset}

	sorted := func(in ...id.ID) []id.ID {
		slices.SortFunc(in, func(x, y id.ID) int {
			switch {
			case x.String() < y.String():
				return -1
			case x.String() > y.String():
				return 1
			}
			return 0
		})
		return in
	}
	for name, c := range map[string]struct {
		scope owner.Scope
		want  []id.ID
	}{
		"alice":    {owner.Of(w.alice), sorted(a.Asset, b.Asset)},
		"bob":      {owner.Of(w.bob), sorted(c.Asset)},
		"everyone": {owner.Everyone(), sorted(a.Asset, b.Asset, c.Asset)},
		"system":   {owner.System(), nil},
		"nobody":   {owner.Scope{}, nil},
	} {
		got := view(w, compose.Sources{}.Explicit(c.scope, asked))
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
