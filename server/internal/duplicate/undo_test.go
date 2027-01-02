package duplicate

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
)

// mergedFacts is a merge of three members, the first kept and the others in
// the trash.
func mergedFacts() UndoFacts {
	m := members(10, 30, 20, 10)
	m[0].Lifecycle, m[1].Lifecycle, m[2].Lifecycle = asset.LifecycleActive, asset.LifecycleTrashed, asset.LifecycleTrashed
	return UndoFacts{Visible: true, Group: Group{
		Status: Merged, Keeper: m[0].Asset, AssetCount: 3, Changes: &Changes{Trashed: []id.ID{m[1].Asset, m[2].Asset}},
	}, Members: m, Trash: true}
}

// The undo column before the Restore, every cell and refusal.
func TestDecideUndo(t *testing.T) {
	got, err := DecideUndo(mergedFacts())
	if err != nil || !slices.Equal(got, []id.ID{id.Nth(11), id.Nth(12)}) {
		t.Fatalf("%v, %v", got, err)
	}
	for _, c := range []struct {
		name   string
		mod    func(*UndoFacts)
		want   error
		from   State
		reason string
	}{
		{"absent", func(f *UndoFacts) { f.Visible = false }, ErrNotFound, Absent, reasonNotFound},
		{"pending", func(f *UndoFacts) { f.Group.Status = Pending }, ErrNotMerged, Pending, reasonNotMerged},
		{"dismissed", func(f *UndoFacts) { f.Group.Status = Dismissed }, ErrNotMerged, Dismissed, reasonNotMerged},
		{"a member purged", func(f *UndoFacts) { f.Members = f.Members[:2] }, ErrUndoGone, Merged, reasonUndoGone},
		{"the keeper trashed", func(f *UndoFacts) { f.Members[0].Lifecycle = asset.LifecycleTrashed }, ErrUndoGone, Merged, reasonUndoGone},
		{"the keeper purged", func(f *UndoFacts) { f.Group.Keeper = id.ID{} }, ErrUndoGone, Merged, reasonUndoGone},
		{"a later merge stands", func(f *UndoFacts) { f.Group.Superseded = true }, ErrSuperseded, Merged, reasonSuperseded},
		{"no trash", func(f *UndoFacts) { f.Trash = false }, ErrNoTrash, Merged, reasonUndoNoTrash},
	} {
		f := mergedFacts()
		c.mod(&f)
		_, err := DecideUndo(f)
		if reason, ok := RefusedFor(err, c.from, EvUndo); !errors.Is(err, c.want) || !ok || reason != c.reason {
			t.Errorf("%s: %v", c.name, err)
		}
		if can := CanUndo(f.Group, f.Members); can != (errors.Is(c.want, ErrNoTrash) || errors.Is(c.want, ErrNotFound)) {
			t.Errorf("%s: can undo %v", c.name, can)
		}
	}
	if err := RefuseRestore(nil); err != nil {
		t.Error(err)
	}
}

// The write decides again: a group that lost a member meanwhile, or that
// another undo took back, is refused.
func TestDecideUndoWrite(t *testing.T) {
	f := mergedFacts()
	if to, err := DecideUndoWrite(f); err != nil || to != Pending {
		t.Errorf("%s, %v", to, err)
	}
	lost := mergedFacts()
	lost.Members = lost.Members[:2]
	if _, err := DecideUndoWrite(lost); !errors.Is(err, ErrUndoGone) || !Refused(err) {
		t.Errorf("a member purged: %v", err)
	}
	f.Group.Status = Pending
	if _, err := DecideUndoWrite(f); !errors.Is(err, ErrNotMerged) {
		t.Errorf("undone twice: %v", err)
	}
	if _, err := DecideUndoWrite(UndoFacts{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("no row: %v", err)
	}
}

func rated(n int64) *int64 { return &n }

// What a merge changed, through its stored form, less what the user changed
// after it.
func TestChanges(t *testing.T) {
	before := KeeperFacts{
		Holder: Holder{Rating: rated(2)},
		Albums: []AlbumLink{{1, 100}},
		Tags:   []TagLink{{1, 0.5, "ai"}, {2, 1, "user"}},
	}
	after := KeeperFacts{
		Holder: Holder{Rating: rated(5), Liked: true, Description: "a sunset"},
		Albums: []AlbumLink{{1, 100}, {2, 200}, {3, 300}},
		Tags:   []TagLink{{1, 0.9, "user"}, {2, 1, "user"}, {3, 0.1, "ai"}},
	}
	want := Changes{
		Albums: []AlbumLink{{2, 200}, {3, 300}},
		Tags:   []TagChange{{Was: &TagLink{1, 0.5, "ai"}, Now: TagLink{1, 0.9, "user"}}, {Now: TagLink{3, 0.1, "ai"}}},
		Rating: &RatingChange{Was: rated(2), Now: 5}, Liked: true, Description: "a sunset",
	}
	stored, err := json.Marshal(ChangesOf(before, after))
	if err != nil {
		t.Fatal(err)
	}
	var got Changes
	if err := json.Unmarshal(stored, &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%s, %v", stored, err)
	}
	if left := got.Since(after); !reflect.DeepEqual(left, want) {
		t.Errorf("nothing changed since: %+v", left)
	}
	// Album 2 was left and joined again by hand, tag 3 removed, the rating, the
	// like and the description changed.
	now := KeeperFacts{
		Holder: Holder{Rating: rated(4), Description: "my words"},
		Albums: []AlbumLink{{1, 100}, {2, 999}, {3, 300}, {4, 400}},
		Tags:   []TagLink{{1, 0.9, "user"}},
	}
	if left := got.Since(now); !reflect.DeepEqual(left, Changes{Albums: []AlbumLink{{3, 300}}, Tags: want.Tags[:1]}) {
		t.Errorf("after the user's own changes: %+v", left)
	}
	if none := ChangesOf(after, after); !reflect.DeepEqual(none, Changes{}) {
		t.Errorf("a merge that changed nothing: %+v", none)
	}
}

func TestWithoutDescription(t *testing.T) {
	got, err := WithoutDescription(`{"description":"x","camera":"Y"}`)
	if err != nil || got != `{"camera":"Y"}` {
		t.Errorf("%s, %v", got, err)
	}
	if _, err := WithoutDescription(`[]`); err == nil {
		t.Error("a list has no description")
	}
}
