package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func source(r id.ID, c cloud.Credential) cloud.Source {
	return cloud.Source{Repository: r, Credential: c.ID, Provider: c.Provider}
}

func TestBindInsertsUpdatesAndResets(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")
	w.tick()
	b := w.bind(w.alice, w.r1, c, map[string]string{"album": "one"})
	if b.Repository != w.r1 || b.Credential != c.ID || b.Owner != w.alice || b.Provider != "icloud" || !b.Enabled || !b.LastRun.IsZero() ||
		b.RemoteScope["album"] != "one" || !b.CreatedAt.Equal(b.UpdatedAt) {
		t.Fatalf("bind = %+v", b)
	}
	if got := w.bind(w.alice, w.r2, c, nil); got.RemoteScope != nil {
		t.Errorf("an empty scope is %v", got.RemoteScope)
	}
	src := source(w.r1, c)
	must(w, curs.Save(src, "page-3"))
	run := w.start(w.alice, w.r1, c)
	must(w, runs.MarkStarted(owner.System(), run.ID))
	must(w, runs.Finish(owner.System(), run.ID, cloud.FinishCancelled, ""))

	// Binding again replaces the scope, keeps the creation time and the last run,
	// enables the binding and deletes the cursor of the source.
	w.tick()
	b2 := w.bind(w.alice, w.r1, c, map[string]string{"album": "two"})
	if b2.RemoteScope["album"] != "two" || !b2.CreatedAt.Equal(b.CreatedAt) || !b2.UpdatedAt.After(b.UpdatedAt) || b2.LastRun != run.ID || !b2.Enabled {
		t.Errorf("rebind = %+v", b2)
	}
	if got := view(w, curs.Get(src)); got != "" {
		t.Errorf("the cursor survived a bind: %q", got)
	}
	if l := view(w, binds.List(sc, w.r1)); len(l) != 1 {
		t.Errorf("list = %+v", l)
	}
}

func TestBindRefusals(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")
	if _, err := do(w, binds.Bind(sc, store.BindRequest{Repository: id.Nth(404), Credential: c.ID})); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown repository: %v", err)
	}
	if _, err := do(w, binds.Bind(sc, store.BindRequest{Repository: w.r1, Credential: id.Nth(404)})); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("unknown credential: %v", err)
	}
	for _, st := range []cloud.CredentialState{cloud.CredPendingChallenge, cloud.CredDisabled, cloud.CredError, cloud.CredRemoved} {
		x := w.credentialIn(w.alice, "x-"+string(st), st)
		if _, err := do(w, binds.Bind(sc, store.BindRequest{Repository: w.r1, Credential: x.ID})); !errors.Is(err, cloud.ErrNotConnected) {
			t.Errorf("bind of a %s credential: %v", st, err)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM repository_cloud_bindings`); n != 0 {
		t.Errorf("refused binds wrote %d rows", n)
	}
}

// questions.md E80: a bind is refused while an import run of the Repository is
// active, and then neither the binding nor the cursor changes.
func TestBindRefusedWhileAnImportIsActive(t *testing.T) {
	for _, st := range cloud.ActiveRunStates {
		w := newWorld(t)
		c := w.credential(w.alice, "a")
		w.bind(w.alice, w.r1, c, map[string]string{"album": "one"})
		src := source(w.r1, c)
		must(w, curs.Save(src, "page-3"))
		w.runIn(w.alice, w.r1, c, st)
		other := w.credential(w.alice, "b") // even another credential's bind: the Repository is held
		if _, err := do(w, binds.Bind(owner.Of(w.alice), store.BindRequest{Repository: w.r1, Credential: c.ID, RemoteScope: map[string]string{"album": "two"}})); !errors.Is(err, cloud.ErrImportRunning) {
			t.Errorf("bind while %s: %v", st, err)
		}
		if _, err := do(w, binds.Bind(owner.Of(w.alice), store.BindRequest{Repository: w.r1, Credential: other.ID})); !errors.Is(err, cloud.ErrImportRunning) {
			t.Errorf("another credential's bind while %s: %v", st, err)
		}
		if b := view(w, binds.Get(owner.System(), w.r1, c.ID)); b.RemoteScope["album"] != "one" {
			t.Errorf("the binding changed: %+v", b)
		}
		if got := view(w, curs.Get(src)); got != "page-3" {
			t.Errorf("the cursor changed: %q", got)
		}
		if b := view(w, binds.Get(owner.System(), w.r1, other.ID)); b != nil {
			t.Errorf("a refused bind left %+v", b)
		}
	}
}

func TestCursors(t *testing.T) {
	w := newWorld(t)
	c, d := w.credential(w.alice, "a"), w.credential(w.alice, "b")
	a1, a2, b1 := source(w.r1, c), source(w.r2, c), source(w.r1, d)
	if got := view(w, curs.Get(a1)); got != "" {
		t.Errorf("no cursor = %q", got)
	}
	must(w, curs.Save(a1, "p1"))
	must(w, curs.Save(a2, "q1"))
	must(w, curs.Save(b1, "r1"))
	w.tick()
	must(w, curs.Save(a1, "p2")) // save-page over Saved
	must(w, curs.Save(a1, ""))   // an empty cursor is a value
	if got := view(w, curs.Get(a1)); got != "" {
		t.Errorf("overwritten = %q", got)
	}
	must(w, curs.Save(a1, "p3"))
	if view(w, curs.Get(a1)) != "p3" || view(w, curs.Get(a2)) != "q1" || view(w, curs.Get(b1)) != "r1" {
		t.Error("cursors of other sources changed")
	}
	if n := w.count(`SELECT COUNT(*) FROM cloud_sync_cursors`); n != 3 {
		t.Errorf("rows = %d", n)
	}
	// The provider is part of the key.
	other := a1
	other.Provider = "other"
	must(w, curs.Save(other, "z"))
	if view(w, curs.Get(a1)) != "p3" || view(w, curs.Get(other)) != "z" {
		t.Error("provider is not part of the key")
	}
	for _, bad := range []cloud.Source{{}, {Repository: w.r1}, {Repository: w.r1, Credential: c.ID}} {
		if _, err := do(w, curs.Save(bad, "x")); !errors.Is(err, cloud.ErrInvalid) {
			t.Errorf("source %+v: %v", bad, err)
		}
	}
	// A cursor is not kept for a credential that does not exist.
	if _, err := do(w, curs.Save(cloud.Source{Repository: w.r1, Credential: id.Nth(404), Provider: "icloud"}, "x")); err == nil {
		t.Error("a cursor for a missing credential was saved")
	}
}

func TestSyncFiles(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	s := source(w.r1, c)
	need := func(key, etag string) bool { return view(w, files.NeedsDownload(s, key, etag)) }

	if !need("k", "e1") {
		t.Error("an unknown file is skipped")
	}
	asset := w.asset(w.alice, w.r1, "a.jpg").Asset
	must(w, files.Mark(s, "k", "e1", asset))
	if f := view(w, files.Get(s, "k")); f == nil || f.Etag != "e1" || f.Asset != asset || f.State() != cloud.FileSynced || f.LocalHash != "" || !f.SyncedAt.Valid {
		t.Errorf("synced = %+v", f)
	}
	if need("k", "e1") || !need("k", "e2") || !need("other", "e1") {
		t.Error("list-check disagrees with the stored etag")
	}
	// The other source of the same key is another row.
	if !view(w, files.NeedsDownload(source(w.r2, c), "k", "e1")) {
		t.Error("a file synced into one Repository is skipped in another")
	}
	// A deduped file records its etag with no Asset (Synced-deduped).
	must(w, files.Mark(s, "d", "e1", id.ID{}))
	if f := view(w, files.Get(s, "d")); f == nil || !f.Asset.IsZero() || f.State() != cloud.FileSyncedDeduped || need("d", "e1") {
		t.Errorf("deduped = %+v", f)
	}
	// Synced-deduped x materialized with an Asset is Synced.
	must(w, files.Mark(s, "d", "e2", asset))
	if f := view(w, files.Get(s, "d")); f.State() != cloud.FileSynced || f.Etag != "e2" {
		t.Errorf("deduped then synced = %+v", f)
	}
	// Synced x materialized with an Asset stays Synced; deduped again, the
	// upsert writes asset_id NULL: Synced-deduped (amendment 494).
	must(w, files.Mark(s, "d", "e4", asset))
	if f := view(w, files.Get(s, "d")); f.State() != cloud.FileSynced || f.Asset != asset || f.Etag != "e4" {
		t.Errorf("synced then synced = %+v", f)
	}
	must(w, files.Mark(s, "k", "e3", id.ID{}))
	if f := view(w, files.Get(s, "k")); f.State() != cloud.FileSyncedDeduped || !f.Asset.IsZero() || f.Etag != "e3" || need("k", "e3") {
		t.Errorf("synced then deduped = %+v", f)
	}
	for _, bad := range []struct {
		s   cloud.Source
		key string
	}{{cloud.Source{}, "k"}, {s, ""}} {
		if _, err := do(w, files.Mark(bad.s, bad.key, "e", id.ID{})); !errors.Is(err, cloud.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// questions.md E82: purging an Asset clears the file row's Asset (Synced to
// Synced-deduped) and keeps its etag, so the file is not downloaded again.
func TestAssetPurgeKeepsTheEtag(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	s := source(w.r1, c)
	in := w.asset(w.alice, w.r1, "a.jpg")
	must(w, files.Mark(s, "k", "e1", in.Asset))
	w.purgeAsset(in)
	f := view(w, files.Get(s, "k"))
	if f == nil || !f.Asset.IsZero() || f.State() != cloud.FileSyncedDeduped || f.Etag != "e1" {
		t.Fatalf("after the purge = %+v", f)
	}
	if view(w, files.NeedsDownload(s, "k", "e1")) {
		t.Error("a file whose Asset was deleted is downloaded again")
	}
}

// The repository-delete cells and the other couplings are the references of
// the schema with the actions of followers.tsv. The one function that deletes a
// Repository has one caller built later (storage/compose.RemoveRepository) and
// no test helper package, so the cascade is held through the declared action:
// the database runs it, whichever store deletes the row.
func TestForeignKeyActions(t *testing.T) {
	w := newWorld(t)
	want := map[string]string{
		"cloud_credentials.owner_id>users":                               "NO ACTION",
		"cloud_import_runs.repository_id>repositories":                   "CASCADE",
		"cloud_import_runs.credential_id>cloud_credentials":              "RESTRICT",
		"cloud_import_runs.owner_id>users":                               "NO ACTION",
		"cloud_import_runs.resume_of_run_id>cloud_import_runs":           "SET NULL",
		"cloud_sync_cursors.repository_id>repositories":                  "CASCADE",
		"cloud_sync_cursors.credential_id>cloud_credentials":             "CASCADE",
		"cloud_sync_files.repository_id>repositories":                    "CASCADE",
		"cloud_sync_files.asset_id>assets":                               "SET NULL",
		"cloud_sync_files.credential_id>cloud_credentials":               "CASCADE",
		"repository_cloud_bindings.repository_id>repositories":           "CASCADE",
		"repository_cloud_bindings.credential_id>cloud_credentials":      "RESTRICT",
		"repository_cloud_bindings.owner_id>users":                       "NO ACTION",
		"repository_cloud_bindings.last_import_run_id>cloud_import_runs": "SET NULL",
	}
	got := map[string]string{}
	for _, tbl := range []string{"cloud_credentials", "cloud_import_runs", "cloud_sync_cursors", "cloud_sync_files", "repository_cloud_bindings"} {
		rows := view(w, db.Read[[][3]string](func(q db.Query) ([][3]string, error) {
			rs := q.Rows(`SELECT "from", "table", on_delete FROM pragma_foreign_key_list(?1)`, tbl)
			defer func() { _ = rs.Close() }()
			var out [][3]string
			for rs.Next() {
				var r [3]string
				if err := rs.Scan(&r[0], &r[1], &r[2]); err != nil {
					return nil, err
				}
				out = append(out, r)
			}
			return out, rs.Err()
		}))
		for _, r := range rows {
			got[tbl+"."+r[0]+">"+r[1]] = r[2]
		}
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: on delete %q, want %q", k, got[k], v)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("unexpected reference %s", k)
		}
	}
}

// A retired credential keeps its cursors and files (cloud-sync-cursor x
// credential-remove, E81; cloud-sync-file rows are untouched) and its runs.
func TestRemoveKeepsSyncState(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	w.bind(w.alice, w.r1, c, nil)
	s := source(w.r1, c)
	must(w, curs.Save(s, "p"))
	must(w, files.Mark(s, "k", "e", id.ID{}))
	run := w.start(w.alice, w.r1, c)
	must(w, creds.Remove(owner.Of(w.alice), c.ID))
	if view(w, curs.Get(s)) != "p" || view(w, files.Get(s, "k")) == nil || w.run(run.ID).Status != cloud.RunQueued {
		t.Error("removing a credential changed its sync state or its runs")
	}
}
