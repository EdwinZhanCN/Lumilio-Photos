package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/work/states"
)

func (w *world) request(repo id.ID, limit int, tasks ...search.Task) id.ID {
	w.t.Helper()
	if len(tasks) == 0 {
		tasks = []search.Task{search.TaskOCR}
	}
	return must(w, reindex.Request(search.ReindexRequest{Repository: repo, Tasks: tasks, Limit: limit, MissingOnly: true, Priority: 1}))
}

// E1: the request writes a pending receipt of kind reindex whose subject is
// its own id, and the request row at requested revision 1.
func TestReindexRequestWritesReceiptAndRow(t *testing.T) {
	w := newWorld(t)
	rid := w.request(w.repo[w.alice], 200, search.TaskOCR, search.TaskFace)
	r, ok, err := catalogReceipt(w, rid)
	if err != nil || !ok || r.Kind != receipt.KindReindex || r.Subject != rid.String() || r.State != receipt.Pending || r.DesiredVersion != 1 {
		t.Fatalf("receipt %+v %v %v", r, ok, err)
	}
	row := view(w, reindex.Row(rid))
	want := search.ReindexRow{Receipt: rid, Repository: w.repo[w.alice], Tasks: []search.Task{search.TaskOCR, search.TaskFace}, Limit: 200, MissingOnly: true, Priority: 1, Requested: 1}
	if row == nil || !same(*row, want) {
		t.Fatalf("row %+v, want %+v", row, want)
	}
	if view(w, reindex.State(rid)) != search.ReindexPaging {
		t.Error("a new request is paging")
	}
	if view(w, reindex.Pending()) != 1 {
		t.Error("one request is pending")
	}
	// A request for every Repository has none.
	all := w.request(id.ID{}, 10)
	if row := view(w, reindex.Row(all)); row == nil || !row.Repository.IsZero() {
		t.Errorf("unscoped row %+v", row)
	}
}

func catalogReceipt(w *world, rid id.ID) (receipt.Receipt, bool, error) {
	type res struct {
		r  receipt.Receipt
		ok bool
	}
	v, err := catalogRead(w, func(q db.Query) (res, error) {
		r, ok, err := receiptstore.Get(q, rid)
		return res{r, ok}, err
	})
	return v.r, v.ok, err
}

func catalogRead[T any](w *world, f func(q db.Query) (T, error)) (T, error) {
	w.t.Helper()
	return readOf(w, db.Read[T](f))
}

// E1: a request the old function refused writes nothing, not even the receipt.
func TestReindexRequestRefusals(t *testing.T) {
	w := newWorld(t)
	base := search.ReindexRequest{Tasks: []search.Task{search.TaskOCR}, Limit: 200, Priority: 1}
	for name, mut := range map[string]func(*search.ReindexRequest){
		"no tasks":   func(r *search.ReindexRequest) { r.Tasks = nil },
		"limit 0":    func(r *search.ReindexRequest) { r.Limit = 0 },
		"limit 501":  func(r *search.ReindexRequest) { r.Limit = 501 },
		"priority 0": func(r *search.ReindexRequest) { r.Priority = 0 },
		"priority 4": func(r *search.ReindexRequest) { r.Priority = 4 },
		"blank task": func(r *search.ReindexRequest) { r.Tasks = []search.Task{" "} },
	} {
		req := base
		mut(&req)
		refuses(w, name, reindex.Request(req), is(search.ErrIncomplete))
	}
	// An unknown Repository is the schema's own refusal (a foreign key).
	req := base
	req.Repository = id.Nth(999999)
	before := w.snapshot()
	if _, err := do(w, reindex.Request(req)); err == nil {
		t.Error("a request for a Repository that does not exist")
	}
	if w.snapshot() != before {
		t.Error("a request that failed left rows behind")
	}
}

// E2, E3, E4, E5: the cells a page commit reaches, each outcome, and what each
// refusal leaves.
func TestReindexApplyEveryCell(t *testing.T) {
	w := newWorld(t)
	apply := func(rid id.ID, c search.PageClaim, cursor string) search.PageDecision {
		t.Helper()
		return must(w, reindex.ApplyWrite(rid, c, cursor))
	}
	rid := w.request(id.ID{}, 5)

	// paging x E2: the cursor and the revision move on; the applied revision stays.
	d := apply(rid, search.PageClaim{Revision: 1, More: true}, "5")
	if d.Outcome != search.CommitApplied || d.To != search.ReindexPaging || !d.Advance {
		t.Fatalf("E2: %+v", d)
	}
	row := view(w, reindex.Row(rid))
	if row.Cursor != "5" || row.Requested != 2 || row.Applied != 0 {
		t.Errorf("after E2: %+v", row)
	}

	// paging x E4: a page of an older revision is stale and changes nothing.
	before := w.snapshot()
	if d := apply(rid, search.PageClaim{Revision: 1, More: true}, "5"); d.Outcome != search.CommitStale || d.Event != search.ReindexE4PageRedeliveredOrStale || d.To != search.ReindexPaging {
		t.Errorf("E4: %+v", d)
	}
	if d := apply(rid, search.PageClaim{Revision: 9}, ""); d.Outcome != search.CommitStale {
		t.Errorf("E4 newer: %+v", d)
	}
	if w.snapshot() != before {
		t.Error("a stale page changed the catalog")
	}

	// paging x E3: the last page finishes; the applied revision is the requested one.
	d = apply(rid, search.PageClaim{Revision: 2}, "")
	if d.Outcome != search.CommitApplied || d.To != search.ReindexFinished || !d.Finish {
		t.Fatalf("E3: %+v", d)
	}
	if row := view(w, reindex.Row(rid)); row.Applied != 2 || row.Requested != 2 || row.Cursor != "5" {
		t.Errorf("after E3: %+v", row)
	}
	if view(w, reindex.State(rid)) != search.ReindexFinished || view(w, reindex.Pending()) != 0 {
		t.Error("the request is finished")
	}

	// finished x E2, E3, E5: duplicates, nothing is written.
	before = w.snapshot()
	for _, c := range []search.PageClaim{{Revision: 2, More: true}, {Revision: 2}, {Revision: 2, Disabled: true}} {
		if d := apply(rid, c, "9"); d.Outcome != search.CommitDuplicate || d.To != search.ReindexFinished {
			t.Errorf("finished %+v: %+v", c, d)
		}
	}
	// finished x E4: another revision is stale.
	if d := apply(rid, search.PageClaim{Revision: 1}, ""); d.Outcome != search.CommitStale || d.Event != search.ReindexE4PageRedeliveredOrStale {
		t.Errorf("finished E4: %+v", d)
	}
	if w.snapshot() != before {
		t.Error("a duplicate page changed the catalog")
	}

	// (none) x E2, E3, E5: stale; nothing is written.
	ghost := id.Nth(777777)
	for _, c := range []search.PageClaim{{Revision: 1, More: true}, {Revision: 1}, {Revision: 1, Disabled: true}} {
		if d := apply(ghost, c, "1"); d.Outcome != search.CommitStale || d.To != search.ReindexAbsent {
			t.Errorf("(none) %+v: %+v", c, d)
		}
	}
	if w.snapshot() != before {
		t.Error("a page of no request changed the catalog")
	}

	// paging x E5: every task was off at page time; the page finishes the request.
	rid2 := w.request(id.ID{}, 5)
	if d := apply(rid2, search.PageClaim{Revision: 1, Disabled: true}, ""); d.Outcome != search.CommitApplied || d.To != search.ReindexFinished || d.Event != search.ReindexE5SettingsDisableAllTasks {
		t.Errorf("E5: %+v", d)
	}
	if view(w, reindex.State(rid2)) != search.ReindexFinished {
		t.Error("E5 finishes")
	}

	// A claim with no receipt or revision, and a continuation with no cursor,
	// are refused and write nothing.
	rid3 := w.request(id.ID{}, 5)
	refuses(w, "no revision", reindex.ApplyWrite(rid3, search.PageClaim{}, ""), is(search.ErrIncomplete))
	refuses(w, "no receipt", reindex.ApplyWrite(id.ID{}, search.PageClaim{Revision: 1}, ""), is(search.ErrIncomplete))
	refuses(w, "no cursor", reindex.ApplyWrite(rid3, search.PageClaim{Revision: 1, More: true}, ""), is(search.ErrIncomplete))
}

// A rebuild walks its pages: the revision is the page number plus one, and the
// receipt stays pending (the composition settles it).
func TestReindexPagesWalk(t *testing.T) {
	w := newWorld(t)
	rid := w.request(id.ID{}, 3)
	for page := 1; page <= 4; page++ {
		row := view(w, reindex.Row(rid))
		if row.Requested != uint64(page) {
			t.Fatalf("page %d at revision %d", page, row.Requested)
		}
		claim := search.PageClaim{Revision: row.Requested, More: page < 4}
		next := ""
		if claim.More {
			next = "3"
		}
		if d := must(w, reindex.ApplyWrite(rid, claim, next)); d.Outcome != search.CommitApplied {
			t.Fatalf("page %d: %+v", page, d)
		}
	}
	if view(w, reindex.State(rid)) != search.ReindexFinished {
		t.Error("finished after the last page")
	}
	if got := view(w, reindex.Status(rid)); got.State != "pending" || got.Receipt != rid {
		t.Errorf("status %+v: the store leaves the receipt to the composition", got)
	}
}

func TestReindexStatus(t *testing.T) {
	w := newWorld(t)
	rid := w.request(id.ID{}, 5)
	if got := view(w, reindex.Status(rid)); got.State != "pending" || got.TerminalError != "" {
		t.Errorf("status %+v", got)
	}
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := receiptstore.SettleLastPage(tx, rid, false)
		return struct{}{}, err
	}))
	if got := view(w, reindex.Status(rid)); got.State != "completed" {
		t.Errorf("status %+v", got)
	}
	if _, err := readOf(w, reindex.Status(id.Nth(424242))); !errors.Is(err, search.ErrNotFound) {
		t.Errorf("unknown receipt: %v", err)
	}
	// A receipt of another kind is not a rebuild.
	other := id.Nth(535353)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, receiptstore.Create(tx, other, receipt.KindBackup, other.String())
	}))
	if _, err := readOf(w, reindex.Status(other)); !errors.Is(err, search.ErrNotFound) {
		t.Errorf("a backup receipt: %v", err)
	}
}

// The deriver's read (E8: a restart derives the page again from the row): one
// delivery per request that has a page to do and whose receipt is pending,
// oldest first, in the request's class; a finished request, a settled receipt
// and an empty limit give none.
func TestReindexDerive(t *testing.T) {
	w := newWorld(t)
	first := w.request(id.ID{}, 5)
	w.tick(1_000_000)
	second := must(w, reindex.Request(search.ReindexRequest{Tasks: []search.Task{search.TaskFace}, Limit: 5, Priority: 3}))
	w.tick(1_000_000)
	done := w.request(id.ID{}, 5)
	must(w, reindex.ApplyWrite(done, search.PageClaim{Revision: 1}, ""))
	failed := w.request(id.ID{}, 5)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := receiptstore.Settle(tx, failed, receipt.OnE13ReindexTerminalFailure, receipt.KindReindex, "", "boom")
		return struct{}{}, err
	}))

	plan := view(w, reindex.Derive(10))
	want := []states.Insert{
		{Kind: search.Kind, Key: search.ReindexKey{Receipt: first, Revision: 1}.String(), Group: search.GroupReindex, Priority: states.Interactive},
		{Kind: search.Kind, Key: search.ReindexKey{Receipt: second, Revision: 1}.String(), Group: search.GroupReindex, Priority: states.Maintenance},
	}
	if !same(plan.Due, want) {
		t.Fatalf("plan %+v, want %+v", plan.Due, want)
	}
	for _, in := range plan.Due {
		if !states.KnownRoute(in.Kind, in.Group) {
			t.Errorf("route %s/%s is not known", in.Kind, in.Group)
		}
		if _, err := search.ParseReindexKey(in.Key); err != nil {
			t.Errorf("key %q: %v", in.Key, err)
		}
	}
	if got := view(w, reindex.Derive(1)).Due; len(got) != 1 {
		t.Errorf("limit 1: %+v", got)
	}
	if got := view(w, reindex.Derive(0)).Due; len(got) != 0 {
		t.Errorf("limit 0: %+v", got)
	}
	// A page advances the revision: the next derive names the new key.
	must(w, reindex.ApplyWrite(first, search.PageClaim{Revision: 1, More: true}, "5"))
	if got := view(w, reindex.Derive(10)).Due; len(got) != 2 || got[0].Key != (search.ReindexKey{Receipt: first, Revision: 2}).String() {
		t.Errorf("after a page: %+v", got)
	}
}

// E7 and E9: the request goes with its Repository and with its receipt. Both
// are followers declared by this schema (followers.tsv); the rows of the
// Repository and of the receipt are written by their own stores, so the test
// holds the action the schema declares on each column.
func TestReindexRowFollowsRepositoryAndReceipt(t *testing.T) {
	w := newWorld(t)
	fk := foreignKeys(w, "asset_reindex_requests")
	if fk["repositories"] != "CASCADE" || fk["catalog_operation_receipts"] != "CASCADE" {
		t.Errorf("foreign keys %v", fk)
	}
}

func foreignKeys(w *world, table string) map[string]string {
	w.t.Helper()
	type fk struct{ table, action string }
	list := view(w, db.Read[[]fk](func(q db.Query) ([]fk, error) {
		rows := q.Rows(`SELECT "table", on_delete FROM pragma_foreign_key_list(?1)`, table)
		defer func() { _ = rows.Close() }()
		var out []fk
		for rows.Next() {
			var f fk
			if err := rows.Scan(&f.table, &f.action); err != nil {
				return nil, err
			}
			out = append(out, f)
		}
		return out, rows.Err()
	}))
	m := map[string]string{}
	for _, f := range list {
		m[f.table] = f.action
	}
	return m
}
