package store_test

import (
	"errors"
	"fmt"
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
	"lumilio.dev/server/internal/kernel/table"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	reindex    = store.Reindex{}
	outbox     = store.OCROutbox{}
	pass       = store.OCRPass{}
	ocr        = store.OCRResults{}
	embeddings = store.Embeddings{}
	vindex     = store.VectorIndex{}
	sys        = owner.System()
)

// world is a catalog with two users, each with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), repo: map[owner.UserID]id.ID{}}
	d.SetNow(w.now)
	reg := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = reg("alice"), reg("bob")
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
	for i, u := range []owner.UserID{w.alice, w.bob} {
		path := "/data/r" + string(rune('1'+i))
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(uint64(2001 + i)), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		w.repo[u] = r.ID
	}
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

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

// exec runs a statement on a table of the search schema (the machines' own
// rows, to put a state in place that no function of the store reaches).
func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	}))
}

func (w *world) insert(user owner.UserID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: typ})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("insert %s: %v", name, err)
	}
	return in
}

func (w *world) photo(user owner.UserID, name string) assetstoretest.Inserted {
	return w.insert(user, name, asset.Photo)
}

func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, in)
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("trash: %v", err)
	}
}

func (w *world) purge(in assetstoretest.Inserted) {
	w.t.Helper()
	w.trash(in)
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("purge: %v", err)
	}
}

// saveOCR writes an OCR result of one text per item.
func (w *world) saveOCR(a id.ID, texts ...string) int64 {
	w.t.Helper()
	var items []search.OCRItem
	for _, s := range texts {
		items = append(items, search.OCRItem{Text: s, Confidence: 0.9, Box: db.JSON(`[]`), Length: int64(len(s))})
	}
	must(w, ocr.ApplyWrite(a, "ocr-model", 12, items))
	return view(w, outbox.Revision(a))
}

// digestColumns are the columns a refused call must not change.
var digestColumns = map[string][]string{
	"asset_reindex_requests":        {"receipt_id", "repository_id", "tasks", "page_limit", "cursor", "missing_only", "reset_semantic", "priority", "requested_revision", "applied_revision", "updated_at"},
	"ocr_index_metadata":            {"asset_id", "revision", "updated_at"},
	"ocr_index_outbox":              {"asset_id", "revision", "updated_at"},
	"ocr_projection_pipeline_state": {"scope", "source_revision", "projection_version", "applied_revision", "cursor", "terminal_error", "updated_at"},
	"ocr_results":                   {"asset_id", "model_id", "total_count", "processing_time_ms", "updated_at"},
	"ocr_text_items":                {"id", "asset_id", "text_content", "confidence", "bounding_box", "text_length", "area_pixels"},
	"semantic_vector_index_state":   {"id", "mode", "row_count", "trained_row_count", "rebuild_pending", "config", "updated_at"},
	"search_embeddings":             {"id", "asset_id", "space_id", "frame_ts_ms", "length(vector)", "model_id"},
	"embeddings":                    {"id", "asset_id", "embedding_type", "embedding_model", "space_id", "is_primary"},
	"embedding_spaces":              {"id", "embedding_type", "model_id", "dimensions", "search_enabled", "is_default_search", "updated_at"},
	"asset_quality_scores":          {"asset_id", "score", "model_version", "updated_at"},
	"catalog_operation_receipts":    {"receipt_id", "kind", "subject_id", "state", "applied_version", "terminal_error"},
}

var digestOrder = []string{"asset_reindex_requests", "ocr_index_metadata", "ocr_index_outbox", "ocr_projection_pipeline_state", "ocr_results",
	"ocr_text_items", "semantic_vector_index_state", "search_embeddings", "embeddings", "embedding_spaces", "asset_quality_scores", "catalog_operation_receipts"}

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

// snapshot is the digest of every table of the search unit and of the receipts.
func (w *world) snapshot() string {
	w.t.Helper()
	out := ""
	for _, t := range digestOrder {
		out += t + "=" + w.digest(t) + ";"
	}
	return out
}

// refuses runs x, which must fail with an error want accepts, and checks that
// no table changed (DESIGN 14: a refusal changes nothing).
func refuses[T any](w *world, name string, x db.Write[T], want func(error) bool) {
	w.t.Helper()
	before := w.snapshot()
	_, err := do(w, x)
	if err == nil || !want(err) {
		w.t.Errorf("%s: got %v", name, err)
	}
	if after := w.snapshot(); after != before {
		w.t.Errorf("%s changed the catalog:\n%s\n%s", name, before, after)
	}
}

// unchanged runs x, which must succeed without writing a row.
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

func is(target error) func(error) bool { return func(err error) bool { return errors.Is(err, target) } }

// tableRefusal is a refusal of a cell of the machine's table.
func tableRefusal(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

func vec(vals ...float32) []float32 { return vals }

func readOf[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

// same compares two values that hold no pointer by their Go syntax.
func same(a, b any) bool { return fmt.Sprintf("%#v", a) == fmt.Sprintf("%#v", b) }

func sameHits(a, b []search.Hit) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Asset != y.Asset || x.Distance != y.Distance || (x.FrameTs == nil) != (y.FrameTs == nil) || (x.FrameTs != nil && *x.FrameTs != *y.FrameTs) {
			return false
		}
	}
	return true
}
