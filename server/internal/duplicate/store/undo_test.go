package store_test

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// facts is everything a merge can change of an Asset, as text.
func (w *world) facts(aid id.ID) string {
	w.t.Helper()
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		a, err := assets.ByID(q, aid)
		if err != nil {
			return "", err
		}
		rating := "none"
		if a.Rating != nil {
			rating = fmt.Sprint(*a.Rating)
		}
		out := fmt.Sprintf("rating %s liked %v description %q", rating, a.Liked, duplicate.DescriptionOf(a.SpecificMetadata))
		in, err := albumstore.Albums{}.OfAsset(every, aid)(q)
		if err != nil {
			return "", err
		}
		for _, m := range in {
			out += fmt.Sprintf(" album %s", m.Name)
		}
		tags, err := assetstore.Tags{}.ForAsset(q, aid)
		for _, t := range tags {
			out += fmt.Sprintf(" tag %s %v %s", t.Tag.Name, t.Confidence, t.Source)
		}
		return out, err
	}))
}

// restore brings a trashed fixture back to its path.
func (w *world) restore(in assetstoretest.Inserted, path string) {
	w.t.Helper()
	w.run(func(tx db.Tx) error {
		cur, err := assetstore.Entries{}.Get(tx, in.Entry)
		if err != nil {
			return err
		}
		_, err = assetstore.Entries{}.Restore(tx, assetstore.RestoreCommit{Entry: in.Entry, Path: path, PathKey: path, Stat: cur.Stat})
		return err
	})
}

// merged is aPair merged into its bigger photo, which had facts of its own; the
// smaller is in the trash. before is the keeper's facts before the merge.
func (w *world) merged() (keeper, dup assetstoretest.Inserted, gid id.ID, before string) {
	w.t.Helper()
	keeper, dup, g := w.aPair()
	w.album(w.alice, "kept", keeper.Asset)
	w.album(w.alice, "both", keeper.Asset, dup.Asset)
	w.album(w.alice, "trip", dup.Asset)
	w.run(func(tx db.Tx) error {
		tag := func(name string, a id.ID, confidence float64, source string) error {
			t, err := assetstore.Tags{}.GetOrCreate(tx, name, "", false)
			if err != nil {
				return err
			}
			return assetstore.Tags{}.Add(tx, a, t.ID, confidence, source)
		}
		one, five := int64(1), int64(5)
		return errors.Join(
			tag("beach", dup.Asset, 1, assetstore.SourceUser),
			tag("sea", keeper.Asset, 0.25, assetstore.SourceAI), tag("sea", dup.Asset, 1, assetstore.SourceUser),
			tag("sun", keeper.Asset, 1, assetstore.SourceUser),
			assets.SetRating(tx, keeper.Asset, &one), assets.SetRating(tx, dup.Asset, &five),
			assets.SetLiked(tx, dup.Asset, true), assets.SetDescription(tx, dup.Asset, "a sunset"),
		)
	})
	before = w.facts(keeper.Asset)
	plan := w.plan(owner.Of(w.alice), duplicate.MergeRequest{Group: g.Group.ID, Keeper: keeper.Asset})
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, dup); return err })
	must(w, groups.Merge(owner.Of(w.alice), plan))
	if w.facts(keeper.Asset) == before {
		w.t.Fatal("the merge changed nothing")
	}
	return keeper, dup, g.Group.ID, before
}

// An undo gives the keeper back exactly what it had, and the group is as its
// detection left it: it can be merged and undone again.
func TestUndo(t *testing.T) {
	w := newWorld(t)
	keeper, dup, gid, before := w.merged()
	alice := owner.Of(w.alice)
	d := view(w, groups.Get(alice, gid))
	if !duplicate.CanUndo(d.Group, d.Members) {
		t.Fatalf("a fresh merge cannot be undone: %+v", d)
	}
	for range 2 {
		f := view(w, groups.UndoFacts(alice, gid))
		f.Trash = true
		if back, err := duplicate.DecideUndo(f); err != nil || len(back) != 1 || back[0] != dup.Asset {
			t.Fatalf("to restore: %v, %v", back, err)
		}
		w.restore(dup, "b.jpg")
		must(w, groups.Undo(alice, gid))
		if got := w.facts(keeper.Asset); got != before {
			t.Errorf("the keeper has\n%s, had\n%s", got, before)
		}
		d = view(w, groups.Get(alice, gid))
		if d.Group.Status != duplicate.Pending || !d.Group.Keeper.IsZero() || d.Group.ResolvedAt != nil || d.Group.AssetCount != 2 ||
			d.Members[0].Role != duplicate.RoleKeeper || d.Members[1].Role != duplicate.RoleCandidate || duplicate.CanUndo(d.Group, d.Members) {
			t.Errorf("group %+v", d)
		}
		if _, err := do(w, groups.Undo(alice, gid)); !errors.Is(err, duplicate.ErrNotMerged) {
			t.Errorf("undone twice: %v", err)
		}
		plan := w.plan(alice, duplicate.MergeRequest{Group: gid, Keeper: keeper.Asset})
		w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, dup); return err })
		must(w, groups.Merge(alice, plan))
	}
}

// What the user did to the keeper after the merge survives the undo.
func TestUndoKeepsTheUsersOwnChanges(t *testing.T) {
	w := newWorld(t)
	keeper, dup, gid, _ := w.merged()
	w.run(func(tx db.Tx) error {
		three := int64(3)
		return errors.Join(assets.SetRating(tx, keeper.Asset, &three), assets.SetDescription(tx, keeper.Asset, "my words"))
	})
	w.album(w.alice, "later", keeper.Asset)
	w.restore(dup, "b.jpg")
	must(w, groups.Undo(every, gid))
	want := `rating 3 liked false description "my words" album both album kept album later tag sea 0.25 ai tag sun 1 user`
	if got := w.facts(keeper.Asset); got != want {
		t.Errorf("the keeper has\n%s, want\n%s", got, want)
	}
}

// Another user's album that a duplicate was in is left again too.
func TestUndoOfAnAlbumOfAnotherUser(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	s := must(w, albumstore.Albums{}.Create(owner.Of(w.bob), album.NewAlbum{Name: "bob's"}))
	must(w, albumstore.Albums{}.Add(every, s.ID, small.Asset, 1))
	alice := owner.Of(w.alice)
	before := w.facts(big.Asset)
	must(w, groups.Merge(alice, w.plan(alice, duplicate.MergeRequest{Group: g.Group.ID, Keeper: big.Asset})))
	if w.facts(big.Asset) == before {
		t.Fatal("the keeper did not join the album")
	}
	must(w, groups.Undo(alice, g.Group.ID))
	if got := w.facts(big.Asset); got != before {
		t.Errorf("the keeper has\n%s, had\n%s", got, before)
	}
}

// A merge that lost a photo for good, or is another user's, is not undone.
func TestUndoRefusals(t *testing.T) {
	w := newWorld(t)
	keeper, dup, gid, _ := w.merged()
	if _, err := do(w, groups.Undo(owner.Of(w.bob), gid)); !errors.Is(err, duplicate.ErrNotFound) {
		t.Errorf("another user's: %v", err)
	}
	after := w.facts(keeper.Asset)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{dup.Entry}})
		return err
	})
	d := view(w, groups.Get(every, gid))
	if duplicate.CanUndo(d.Group, d.Members) {
		t.Errorf("%+v can be undone", d)
	}
	if _, err := do(w, groups.Undo(every, gid)); !errors.Is(err, duplicate.ErrUndoGone) {
		t.Errorf("a purged duplicate: %v", err)
	}
	if got := w.facts(keeper.Asset); got != after {
		t.Errorf("a refused undo changed the keeper to %s", got)
	}
}

// A photo purged before the merge is no photo of it.
func TestUndoOfAGroupThatLostAPhotoBeforeItsMerge(t *testing.T) {
	w := newWorld(t)
	big := w.photo(w.alice, w.r1, "a.jpg", 3000, hA)
	w.photo(w.alice, w.r1, "b.jpg", 2000, hA^1)
	c := w.photo(w.alice, w.r1, "c.jpg", 1000, hA^2)
	w.detect(w.r1)
	w.run(func(tx db.Tx) error {
		if _, err := assetstoretest.Trash(tx, c); err != nil {
			return err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{c.Entry}})
		return err
	})
	gid := w.pending()[0].Group.ID
	must(w, groups.Merge(every, w.plan(every, duplicate.MergeRequest{Group: gid, Keeper: big.Asset})))
	d := view(w, groups.Get(every, gid))
	if !duplicate.CanUndo(d.Group, d.Members) {
		t.Errorf("%+v cannot be undone", d)
	}
}
