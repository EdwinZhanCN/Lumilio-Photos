package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
)

func exact(t *testing.T, w *world, name string) store.Tag {
	t.Helper()
	var tag store.Tag
	w.must(func(tx db.Tx) (err error) {
		tag, err = store.GetOrCreateTagExact(tx, name)
		return err
	})
	return tag
}

func TestGetOrCreateTagExact(t *testing.T) {
	w := newWorld(t)

	sea := exact(t, w, "sea")
	padded := exact(t, w, " sea")
	if sea.ID == padded.ID || padded.Name != " sea" {
		t.Fatalf("padded name must be its own tag: %+v vs %+v", sea, padded)
	}
	if got := exact(t, w, " sea"); got.ID != padded.ID {
		t.Fatalf("second resolve created another tag: %+v", got)
	}
	if got := exact(t, w, "Sea"); got.ID == sea.ID {
		t.Fatalf("no case folding expected")
	}

	blank := exact(t, w, " ")
	if blank.Name != " " || blank.ID == 0 {
		t.Fatalf("whitespace-only name must be stored as given: %+v", blank)
	}

	err := w.write(func(tx db.Tx) error {
		_, err := store.GetOrCreateTagExact(tx, "")
		return err
	})
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("empty name: want ErrInvalid, got %v", err)
	}

	if n := w.count("SELECT count(*) FROM tags WHERE category IS NULL AND is_ai_generated = 0"); n != 4 {
		t.Fatalf("new tags must have NULL category and is_ai_generated 0, got %d of 4", n)
	}
}

func TestGetOrCreateTagExactReturnsExistingUnchanged(t *testing.T) {
	w := newWorld(t)
	var made store.Tag
	w.must(func(tx db.Tx) (err error) {
		made, err = store.Tags{}.GetOrCreate(tx, "bird", "animal", true)
		return err
	})
	got := exact(t, w, "bird")
	if got != made || got.Category != "animal" || !got.IsAIMade {
		t.Fatalf("existing tag changed: %+v want %+v", got, made)
	}
	if n := w.count("SELECT count(*) FROM tags WHERE tag_name = 'bird' AND category = 'animal' AND is_ai_generated = 1"); n != 1 {
		t.Fatalf("stored row changed")
	}
}
