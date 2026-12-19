package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	stages     = store.Stages{}
	thumbnails = store.Thumbnails{}
)

// world is a catalog with one user and two Repositories.
type world struct {
	t      *testing.T
	d      *catalogtest.DB
	alice  owner.UserID
	r1, r2 id.ID
	now    time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	w.alice = r.User.ID
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	mk := func(n uint64, path string) id.ID {
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		return r.ID
	}
	w.r1, w.r2 = mk(2001, "/data/one"), mk(2002, "/data/two")
	return w
}

func (w *world) tick(d time.Duration) {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
}

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) run(f func(tx db.Tx) error) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	w.run(func(tx db.Tx) error { _, err := tx.Exec(query, args...); return err })
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

func (w *world) text(query string, args ...any) string {
	w.t.Helper()
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		var s *string
		err := q.Row(query, args...).Scan(&s)
		if s == nil {
			return "", err
		}
		return *s, err
	}))
}

// asset makes a present, bound entry and its Asset through the fixture seam, so
// no stage is requested.
func (w *world) asset(name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: name, Type: typ})
		return err
	})
	return in
}

func (w *world) identity(in assetstoretest.Inserted, stage pipeline.Stage) store.Identity {
	w.t.Helper()
	f := view(w, stages.Facts(in.Asset, stage, w.now))
	if f.Row == nil {
		w.t.Fatalf("no row for %s", stage)
	}
	return store.Identity{Asset: in.Asset, Fence: in.Content, Stage: stage, Version: pipeline.Version, Desired: f.Row.Desired}
}

func (w *world) request(in assetstoretest.Inserted, class pipeline.Class, correlation id.ID, ss ...pipeline.Stage) {
	w.t.Helper()
	must(w, stages.Request(store.Request{Asset: in.Asset, Content: in.Content, Stages: ss, Version: pipeline.Version, Class: class, Correlation: correlation}))
}

func (w *world) state(in assetstoretest.Inserted, stage pipeline.Stage) pipeline.StageState {
	w.t.Helper()
	return view(w, stages.State(in.Asset, stage, w.now))
}

func (w *world) status(in assetstoretest.Inserted) string {
	w.t.Helper()
	return w.text(`SELECT json_extract(status, '$.state') FROM assets WHERE asset_id = ?1`, in.Asset.String())
}

func (w *world) ack(a store.Ack) pipeline.Outcome {
	w.t.Helper()
	return must(w, stages.Acknowledge(a))
}

func (w *world) fail(x store.Failed) pipeline.Outcome {
	w.t.Helper()
	return must(w, stages.FailWrite(x))
}

// receipt makes a pending receipt of kind.
func (w *world) receipt(kind receipt.Kind) id.ID {
	w.t.Helper()
	var rid id.ID
	w.run(func(tx db.Tx) error {
		rid = tx.NewID()
		return receiptstore.Create(tx, rid, kind, rid.String())
	})
	return rid
}

// reindexReceipt makes a pending reindex receipt and its request, paging at
// revision 1, through the table's writer.
func (w *world) reindexReceipt() id.ID {
	w.t.Helper()
	return must(w, searchstore.Reindex{}.Request(search.ReindexRequest{Tasks: []search.Task{search.TaskOCR}, Limit: 100, MissingOnly: true, Priority: 1}))
}

func (w *world) receiptState(rid id.ID) (state, code string) {
	w.t.Helper()
	return w.text(`SELECT state FROM catalog_operation_receipts WHERE receipt_id = ?1`, rid.String()),
		w.text(`SELECT terminal_error FROM catalog_operation_receipts WHERE receipt_id = ?1`, rid.String())
}

var digestColumns = map[string][]string{
	"asset_pipeline_state":          {"asset_id", "stage", "source_content_id", "pipeline_version", "desired_version", "applied_version", "priority", "terminal_error", "updated_at"},
	"asset_pipeline_failures":       {"asset_id", "stage", "source_content_id", "pipeline_version", "desired_version", "failure_count", "retry_after", "failure_code", "updated_at"},
	"asset_pipeline_receipt_stages": {"receipt_id", "asset_id", "stage", "desired_version"},
	"thumbnails":                    {"asset_id", "size", "artifact_fence", "artifact_version", "artifact_name", "mime_type", "repository_id", "created_at"},
	"assets":                        {"asset_id", "status", "updated_at", "content_id"},
	"catalog_operation_receipts":    {"receipt_id", "kind", "state", "applied_version", "terminal_error", "updated_at"},
}

var digestOrder = []string{"asset_pipeline_state", "asset_pipeline_failures", "asset_pipeline_receipt_stages", "thumbnails", "assets", "catalog_operation_receipts"}

func (w *world) digest(table string) string {
	w.t.Helper()
	expr := ""
	for i, c := range digestColumns[table] {
		if i > 0 {
			expr += " || ',' || "
		}
		expr += "quote(" + c + ")"
	}
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		var out *string
		err := q.Row(`SELECT group_concat(r, '|') FROM (SELECT ` + expr + ` AS r FROM ` + table + ` ORDER BY 1)`).Scan(&out)
		if out == nil {
			return "", err
		}
		return *out, err
	}))
}

func (w *world) snapshot() string {
	w.t.Helper()
	out := ""
	for _, t := range digestOrder {
		out += t + "=" + w.digest(t) + ";"
	}
	return out
}

// unchanged runs x, which must succeed without writing a row (DESIGN 14: a
// refusal changes nothing).
func unchanged[T any](w *world, name string, x db.Write[T]) T {
	w.t.Helper()
	before := w.snapshot()
	v, err := do(w, x)
	if err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
	if after := w.snapshot(); after != before {
		w.t.Errorf("%s changed the catalog:\n%s\n%s", name, before, after)
	}
	return v
}
