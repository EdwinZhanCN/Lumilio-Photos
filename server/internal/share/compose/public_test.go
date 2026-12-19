package compose_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/compose"
	sharestore "lumilio.dev/server/internal/share/store"
)

// A grant reads an Asset its link names whatever the owner of the Asset is, and
// in any lifecycle state; one it does not name is share.ErrNotFound.
func TestPublicReadsTheNamedAssetsOfAnyOwnerAndState(t *testing.T) {
	w := newWorld(t)
	mine, theirs, trashed, unnamed := w.photo(w.alice), w.photo(w.bob), w.photo(w.bob), w.photo(w.bob)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, trashed)
		return err
	})
	for _, in := range []assetstoretest.Inserted{mine, theirs, trashed} {
		w.thumbnail(in, "small")
	}
	g := w.grantOf(mine.Asset, theirs.Asset, trashed.Asset)

	for name, in := range map[string]assetstoretest.Inserted{"own": mine, "another owner's": theirs, "trashed": trashed} {
		l, err := look(w, compose.Public{}.Locate(g, in.Asset))
		if err != nil || l.Asset != in.Asset || (name != "trashed" && len(l.Places) == 0) || (name == "trashed" && l.Lifecycle != asset.LifecycleTrashed) {
			t.Errorf("locate %s = %+v, %v", name, l, err)
		}
		p, err := look(w, compose.Public{}.Thumbnail(g, in.Asset, "small"))
		if err != nil || p.Asset != in.Asset || p.Repository.ID != w.repo {
			t.Errorf("thumbnail %s = %+v, %v", name, p, err)
		}
	}
	if _, err := look(w, compose.Public{}.Locate(g, unnamed.Asset)); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("locate unnamed = %v", err)
	}
	if _, err := look(w, compose.Public{}.Thumbnail(g, unnamed.Asset, "small")); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("thumbnail unnamed = %v", err)
	}
}

// A zero grant and an unnamed id read nothing: no statement is made.
func TestPublicAnswersNotFoundWithNoStatementForAZeroGrantOrAnUnnamedId(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	g := w.grantOf(a.Asset)
	for name, run := range map[string]func(q db.Query) error{
		"zero locate": func(q db.Query) error {
			_, err := compose.Public{}.Locate(sharestore.Grant{}, a.Asset)(q)
			return err
		},
		"zero thumbnail": func(q db.Query) error {
			_, err := compose.Public{}.Thumbnail(sharestore.Grant{}, a.Asset, "small")(q)
			return err
		},
		"unnamed locate": func(q db.Query) error {
			_, err := compose.Public{}.Locate(g, id.Nth(7777))(q)
			return err
		},
		"unnamed thumbnail": func(q db.Query) error {
			_, err := compose.Public{}.Thumbnail(g, id.Nth(7777), "small")(q)
			return err
		},
	} {
		var n int
		if err := run(noStatement{&n}); !errors.Is(err, share.ErrNotFound) || n != 0 {
			t.Errorf("%s = %v after %d statements", name, err, n)
		}
	}
}

// An Asset the link names that was purged is mediastore.ErrNoAsset.
func TestPublicAnAssetPurgedIsNoAsset(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	g := w.grantOf(a.Asset)
	w.run(func(tx db.Tx) error {
		if _, err := assetstoretest.Trash(tx, a); err != nil {
			return err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{a.Entry}})
		return err
	})
	if _, err := look(w, compose.Public{}.Locate(g, a.Asset)); !errors.Is(err, mediastore.ErrNoAsset) {
		t.Errorf("locate = %v", err)
	}
	if _, err := look(w, compose.Public{}.Thumbnail(g, a.Asset, "small")); !errors.Is(err, mediastore.ErrNoAsset) {
		t.Errorf("thumbnail = %v", err)
	}
}

// noStatement is a Query that counts the statements made on it, and fails each.
type noStatement struct{ n *int }

var errStatement = errors.New("a statement was made")

func (q noStatement) Rows(string, ...any) db.Rows { *q.n++; return failed{} }
func (q noStatement) Row(string, ...any) db.Row   { *q.n++; return failed{} }

type failed struct{}

func (failed) Scan(...any) error { return errStatement }
func (failed) Next() bool        { return false }
func (failed) Err() error        { return errStatement }
func (failed) Close() error      { return nil }
