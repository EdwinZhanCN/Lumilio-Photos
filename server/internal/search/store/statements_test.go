package store_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
)

// The texts the store ran before its statements moved to queries.sql
// (amendment 482), where the generated one is not the same text: sqlc v1.30.0
// reads an unqualified asset_id as ambiguous, and sqlc.arg renumbers the
// parameters. Each runs beside the store's read over the same catalog.
const (
	oldDocumentsAfter = `SELECT a.asset_id, a.owner_id, COALESCE((SELECT MIN(occ.repository_id) FROM active_asset_occurrences occ WHERE occ.asset_id = a.asset_id), ''),
			a.type, a.lifecycle_state, m.revision, ti.text_content
		FROM ocr_results r
		JOIN assets a ON a.asset_id = r.asset_id
		JOIN ocr_index_metadata m ON m.asset_id = r.asset_id
		LEFT JOIN ocr_text_items ti ON ti.asset_id = r.asset_id
		WHERE r.asset_id IN (SELECT asset_id FROM ocr_results WHERE asset_id > ?1 ORDER BY asset_id LIMIT ?3) AND (?2 IS NULL OR a.owner_id = ?2)
		ORDER BY a.asset_id, ti.id`
	oldOutboxRevisions = `SELECT
			(SELECT revision FROM ocr_index_metadata WHERE asset_id = ?1),
			(SELECT revision FROM ocr_index_outbox WHERE asset_id = ?1)`
)

func oldOwnerArg(sc owner.Scope) any {
	if u, one := sc.User(); one {
		return int64(u)
	}
	return nil
}

// docLine is a document as one comparable line.
func docLine(d search.OCRSource) string {
	return fmt.Sprintf("%s|%d|%s|%s|%s|%d|%s", d.Asset, d.Owner, d.Repository, d.AssetType, d.LifecycleState, d.Revision, strings.Join(d.TextItems, "/"))
}

func oldDocuments(w *world, sc owner.Scope, after id.ID, batch int) []string {
	w.t.Helper()
	last := ""
	if !after.IsZero() {
		last = after.String()
	}
	return view(w, db.Read[[]string](func(q db.Query) ([]string, error) {
		rows := q.Rows(oldDocumentsAfter, last, oldOwnerArg(sc), batch)
		defer func() { _ = rows.Close() }()
		docs := map[string]*search.OCRSource{}
		var order []string
		for rows.Next() {
			var (
				s    string
				text *string
				d    search.OCRSource
			)
			if err := rows.Scan(&s, &d.Owner, &d.Repository, &d.AssetType, &d.LifecycleState, &d.Revision, &text); err != nil {
				return nil, err
			}
			cur, ok := docs[s]
			if !ok {
				a, err := id.Parse(s)
				if err != nil {
					return nil, err
				}
				d.Asset = a
				cur = &d
				docs[s] = cur
				order = append(order, s)
			}
			if text != nil {
				cur.TextItems = append(cur.TextItems, *text)
			}
		}
		sort.Strings(order)
		out := make([]string, 0, len(order))
		for _, s := range order {
			out = append(out, docLine(*docs[s]))
		}
		return out, rows.Err()
	}))
}

// DocumentsAfter's generated text (the page's ocr_results aliased, its
// parameters renumbered) reads what the old text read, for every scope, page
// size and starting point.
func TestDocumentsAfterMatchesTheOldStatement(t *testing.T) {
	w := newWorld(t)
	var assets []id.ID
	for i, n := range []string{"a", "b", "c", "d", "e", "f"} {
		u := w.alice
		if i%3 == 1 {
			u = w.bob
		}
		in := w.photo(u, n+".jpg")
		assets = append(assets, in.Asset)
		switch i {
		case 2:
			w.saveOCR(in.Asset) // a result with no items
		case 4:
			w.saveOCR(in.Asset, n, n+"2", n+"3")
			w.trash(in)
		default:
			w.saveOCR(in.Asset, n)
		}
	}
	w.photo(w.alice, "none.jpg")
	sort.Slice(assets, func(i, j int) bool { return assets[i].String() < assets[j].String() })
	starts := append([]id.ID{{}}, assets...)
	compared := 0
	for _, sc := range []owner.Scope{sys, owner.Everyone(), owner.Of(w.alice), owner.Of(w.bob)} {
		for _, batch := range []int{1, 2, 3, 10} {
			for _, after := range starts {
				var got []string
				for _, d := range view(w, ocr.DocumentsAfter(sc, after, batch)) {
					got = append(got, docLine(d))
				}
				want := oldDocuments(w, sc, after, batch)
				if strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Errorf("scope %v batch %d after %v:\n got %v\nwant %v", sc, batch, after, got, want)
				}
				compared += len(want)
			}
		}
	}
	if compared == 0 {
		t.Fatal("the old statement read nothing")
	}
}

// loadOutbox's generated text (each subquery's asset_id qualified) reads the
// revisions the old text read, in every state of the outbox machine.
func TestOutboxRevisionsMatchTheOldStatement(t *testing.T) {
	w := newWorld(t)
	none := w.photo(w.alice, "none.jpg").Asset
	pending := w.photo(w.alice, "pending.jpg").Asset
	w.saveOCR(pending, "x")
	w.saveOCR(pending, "y")
	clean := w.photo(w.alice, "clean.jpg").Asset
	rev := w.saveOCR(clean, "z")
	must(w, outbox.Rebuilt([]search.OutboxEntry{{Asset: clean, Revision: rev}}))
	purged := w.photo(w.bob, "purged.jpg")
	w.saveOCR(purged.Asset, "p")
	w.purge(purged)
	for _, a := range []id.ID{none, pending, clean, purged.Asset, id.Nth(9999)} {
		var meta, box *int64
		view(w, db.Read[struct{}](func(q db.Query) (struct{}, error) {
			return struct{}{}, q.Row(oldOutboxRevisions, a.String()).Scan(&meta, &box)
		}))
		wantState := search.OutboxOf(meta != nil, box != nil)
		var wantRev int64
		if meta != nil {
			wantRev = *meta
		}
		if got := view(w, outbox.State(a)); got != wantState {
			t.Errorf("%v: state %v, old text %v", a, got, wantState)
		}
		if got := view(w, outbox.Revision(a)); got != wantRev {
			t.Errorf("%v: revision %d, old text %d", a, got, wantRev)
		}
	}
}
