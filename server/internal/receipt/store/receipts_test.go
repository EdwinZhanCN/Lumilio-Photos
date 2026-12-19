package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/receipt"
	"lumilio.dev/server/internal/receipt/store"
)

var rs store.Receipts

func open(t *testing.T) *catalogtest.DB {
	t.Helper()
	return catalogtest.Open(t, store.Schema)
}

func w[T any](t *testing.T, d *catalogtest.DB, x db.Write[T]) T {
	t.Helper()
	v, err := catalogtest.Write(t, d, x)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	return v
}

func get(t *testing.T, d *catalogtest.DB, rid id.ID) *receipt.Receipt {
	t.Helper()
	v, err := catalogtest.Read(t, d, rs.Get(rid))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCreateEveryKindPending(t *testing.T) {
	d := open(t)
	for i, k := range receipt.Kinds {
		rid := id.Nth(uint64(i + 1))
		w(t, d, rs.Create(rid, k, "subject"))
		r := get(t, d, rid)
		if r == nil || r.State != receipt.Pending || r.Kind != k || r.DesiredVersion != 1 || r.AppliedVersion != 0 || r.TerminalError != "" {
			t.Fatalf("%s: %+v", k, r)
		}
	}
}

func TestCreateRefusedOnExistingRowAtEveryState(t *testing.T) {
	d := open(t)
	rid := id.Nth(1)
	w(t, d, rs.Create(rid, receipt.KindBackup, "s"))
	for step := 0; step < 3; step++ {
		if _, err := catalogtest.Write(t, d, rs.Create(rid, receipt.KindBackup, "s")); err == nil {
			t.Fatalf("step %d: second create accepted", step)
		}
		if step == 0 {
			w(t, d, rs.SettleBackup(rid, receipt.KindBackup, ""))
		}
	}
	if get(t, d, rid).State != receipt.Completed {
		t.Fatal("state changed by refused create")
	}
}

func TestCreateInvalid(t *testing.T) {
	d := open(t)
	for _, c := range []struct {
		rid  id.ID
		kind receipt.Kind
		sub  string
	}{{id.ID{}, receipt.KindBackup, "s"}, {id.Nth(1), "nope", "s"}, {id.Nth(1), receipt.KindBackup, " "}} {
		if _, err := catalogtest.Write(t, d, rs.Create(c.rid, c.kind, c.sub)); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestIngestSettleOnceAndFences(t *testing.T) {
	d := open(t)
	rid, commit := id.Nth(1), id.Nth(2)
	w(t, d, rs.Create(rid, receipt.KindIngest, commit.String()))
	if _, err := catalogtest.Write(t, d, rs.SettleIngest(rid, id.Nth(3), "")); !errors.Is(err, store.ErrKindMismatch) {
		t.Fatalf("wrong commit: %v", err)
	}
	if get(t, d, rid).State != receipt.Pending {
		t.Fatal("a fenced settle changed the row")
	}
	if o := w(t, d, rs.SettleIngest(rid, commit, "")); o != store.Applied {
		t.Fatalf("first settle %v", o)
	}
	r := get(t, d, rid)
	if r.State != receipt.Completed || r.AppliedVersion != 1 || r.TerminalError != "" {
		t.Fatalf("%+v", r)
	}
	// redelivery, and a later terminal verdict, change nothing
	if o := w(t, d, rs.SettleIngest(rid, commit, "")); o != store.Duplicate {
		t.Fatalf("redelivery %v", o)
	}
	if o := w(t, d, rs.SettleIngest(rid, commit, receipt.CodeStagingQuarantined)); o != store.Duplicate {
		t.Fatalf("late failure %v", o)
	}
	if get(t, d, rid).State != receipt.Completed {
		t.Fatal("a completed receipt moved")
	}
	if o := w(t, d, rs.SettleIngest(id.Nth(9), commit, "")); o != store.Stale {
		t.Fatalf("no row %v", o)
	}
}

func TestIngestFailureKeepsCodeAndNeverCompletes(t *testing.T) {
	d := open(t)
	rid, commit := id.Nth(1), id.Nth(2)
	w(t, d, rs.Create(rid, receipt.KindIngest, commit.String()))
	if o := w(t, d, rs.SettleIngest(rid, commit, receipt.CodeCommitMissing)); o != store.Applied {
		t.Fatal(o)
	}
	r := get(t, d, rid)
	if r.State != receipt.Failed || r.TerminalError != receipt.CodeCommitMissing || r.AppliedVersion != 0 {
		t.Fatalf("%+v", r)
	}
	if o := w(t, d, rs.SettleIngest(rid, commit, "")); o != store.Duplicate || get(t, d, rid).State != receipt.Failed {
		t.Fatal("a failed receipt was completed")
	}
}

func TestBackupKindMustMatch(t *testing.T) {
	d := open(t)
	rid := id.Nth(1)
	w(t, d, rs.Create(rid, receipt.KindBackup, rid.String()))
	if _, err := catalogtest.Write(t, d, rs.SettleBackup(rid, receipt.KindIngest, "")); !errors.Is(err, store.ErrKindMismatch) {
		t.Fatal(err)
	}
	if o := w(t, d, rs.SettleBackup(rid, receipt.KindBackup, "")); o != store.Applied {
		t.Fatal(o)
	}
}

func TestLinkedEventsHonourKindGuards(t *testing.T) {
	d := open(t)
	cases := []struct {
		kind receipt.Kind
		ev   receipt.Event
		code string
		ok   bool
		to   receipt.State
	}{
		{receipt.KindReprocess, receipt.OnE11LinkedStagesApplied, "", true, receipt.Completed},
		{receipt.KindRetry, receipt.OnE10LinkedStageTerminal, "stage_failed", true, receipt.Failed},
		{receipt.KindReindex, receipt.OnE13ReindexTerminalFailure, "boom", true, receipt.Failed},
		{receipt.KindRebuild, receipt.OnE14RebuildScopesPublished, "", true, receipt.Completed},
		{receipt.KindRebuild, receipt.OnE11LinkedStagesApplied, "", false, receipt.Pending},
		{receipt.KindIngest, receipt.OnE10LinkedStageTerminal, "x", false, receipt.Pending},
	}
	for i, c := range cases {
		rid := id.Nth(uint64(100 + i))
		w(t, d, rs.Create(rid, c.kind, "s"))
		_, err := catalogtest.Write(t, d, rs.Settle(rid, c.ev, "", "", c.code))
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, receipt.ErrKind)) {
			t.Errorf("%s %s: %v", c.kind, c.ev, err)
		}
		if got := get(t, d, rid); got.State != c.to || (c.ok && got.TerminalError != c.code) || (!c.ok && got.TerminalError != "") {
			t.Errorf("%s %s: %+v", c.kind, c.ev, got)
		}
	}
	// a failure without a code is refused
	rid := id.Nth(500)
	w(t, d, rs.Create(rid, receipt.KindRetry, "s"))
	if _, err := catalogtest.Write(t, d, rs.Settle(rid, receipt.OnE10LinkedStageTerminal, "", "", "")); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestPendingIngestOrderAndFilter(t *testing.T) {
	d := open(t)
	a, b, c, o := id.Nth(1), id.Nth(2), id.Nth(3), id.Nth(4)
	cb := id.Nth(12)
	w(t, d, rs.Create(a, receipt.KindIngest, id.Nth(11).String()))
	w(t, d, rs.Create(b, receipt.KindIngest, cb.String()))
	w(t, d, rs.Create(c, receipt.KindIngest, id.Nth(13).String()))
	w(t, d, rs.Create(o, receipt.KindBackup, "o"))
	w(t, d, func(tx db.Tx) (struct{}, error) {
		_, err := store.SettleIngest(tx, b, cb, "")
		return struct{}{}, err
	})
	got, err := catalogtest.Read(t, d, rs.PendingIngest(10))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != a.String() || got[1].ID != c.String() {
		t.Fatalf("%+v", got)
	}
}

func TestBackupSettleRefusesTerminalErrorAndEmptyKind(t *testing.T) {
	d := open(t)
	rid := id.Nth(1)
	w(t, d, rs.Create(rid, receipt.KindBackup, "s"))
	if _, err := catalogtest.Write(t, d, rs.SettleBackup(rid, receipt.KindBackup, "boom")); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("code on completing event: %v", err)
	}
	if r := get(t, d, rid); r.State != receipt.Pending || r.TerminalError != "" {
		t.Fatalf("%+v", r)
	}
	ing := id.Nth(2)
	w(t, d, rs.Create(ing, receipt.KindIngest, "c"))
	if _, err := catalogtest.Write(t, d, rs.Settle(ing, receipt.OnE9BackupDone, "", "", "")); err == nil {
		t.Fatal("E9 with empty kind accepted")
	}
	if r := get(t, d, ing); r.State != receipt.Pending {
		t.Fatalf("%+v", r)
	}
}

func TestSettleIngestOnOtherKindIsStale(t *testing.T) {
	d := open(t)
	rid := id.Nth(1)
	w(t, d, rs.Create(rid, receipt.KindBackup, "s"))
	if o := w(t, d, rs.SettleIngest(rid, id.Nth(2), "")); o != store.Stale {
		t.Fatalf("%v", o)
	}
	if get(t, d, rid).State != receipt.Pending {
		t.Fatal("row changed")
	}
}

// updatedAt reads the row's updated_at, which the model does not carry.
func updatedAt(t *testing.T, d *catalogtest.DB, rid id.ID) int64 {
	t.Helper()
	v, err := catalogtest.Read(t, d, db.Read[int64](func(q db.Query) (int64, error) {
		var at int64
		err := q.Row(`SELECT updated_at FROM catalog_operation_receipts WHERE receipt_id = ?1`, rid.String()).Scan(&at)
		return at, err
	}))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// E12 takes the outstanding-links fact (amendment 491): outstanding is
// Waiting and writes nothing; none outstanding completes the receipt as a
// settle does; a settled receipt is Duplicate whatever the fact; a missing
// one is Stale; another kind is ErrKind and unchanged; and the generic
// Settle refuses E12 with ErrNeedsFacts and writes nothing.
func TestSettleLastPage(t *testing.T) {
	d := open(t)
	rid := id.Nth(1)
	w(t, d, rs.Create(rid, receipt.KindReindex, rid.String()))
	before, at := *get(t, d, rid), updatedAt(t, d, rid)
	d.SetNow(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))

	if _, err := catalogtest.Write(t, d, rs.Settle(rid, receipt.OnE12ReindexLastPage, receipt.KindReindex, "", "")); !errors.Is(err, receipt.ErrNeedsFacts) {
		t.Fatalf("generic settle of E12: %v, want ErrNeedsFacts", err)
	}
	if got := *get(t, d, rid); got != before || updatedAt(t, d, rid) != at {
		t.Fatalf("generic settle of E12 wrote: %+v", got)
	}

	if o := w(t, d, rs.SettleLastPage(rid, true)); o != store.Waiting {
		t.Fatalf("outstanding: %s, want waiting", o)
	}
	if got := *get(t, d, rid); got != before || updatedAt(t, d, rid) != at {
		t.Fatalf("waiting wrote: %+v (updated_at %d, was %d)", got, updatedAt(t, d, rid), at)
	}

	if o := w(t, d, rs.SettleLastPage(rid, false)); o != store.Applied {
		t.Fatalf("none outstanding: %s, want applied", o)
	}
	got := *get(t, d, rid)
	if got.State != receipt.Completed || got.AppliedVersion != got.DesiredVersion || got.TerminalError != "" {
		t.Fatalf("completed row: %+v", got)
	}
	if updatedAt(t, d, rid) == at {
		t.Fatal("completion did not write updated_at")
	}
	for _, outstanding := range []bool{true, false} {
		if o := w(t, d, rs.SettleLastPage(rid, outstanding)); o != store.Duplicate {
			t.Errorf("again, outstanding=%v: %s, want duplicate", outstanding, o)
		}
	}
	if again := *get(t, d, rid); again != got {
		t.Errorf("duplicate changed the row: %+v", again)
	}

	if o := w(t, d, rs.SettleLastPage(id.Nth(999), false)); o != store.Stale {
		t.Errorf("missing: %s, want stale", o)
	}
	if _, err := catalogtest.Write(t, d, rs.SettleLastPage(id.ID{}, false)); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("zero id: %v, want ErrInvalid", err)
	}

	retry := id.Nth(2)
	w(t, d, rs.Create(retry, receipt.KindRetry, "s"))
	for _, outstanding := range []bool{true, false} {
		if _, err := catalogtest.Write(t, d, rs.SettleLastPage(retry, outstanding)); !errors.Is(err, receipt.ErrKind) {
			t.Errorf("retry receipt, outstanding=%v: %v, want ErrKind", outstanding, err)
		}
	}
	if r := get(t, d, retry); r.State != receipt.Pending || r.AppliedVersion != 0 {
		t.Errorf("retry receipt changed: %+v", r)
	}

	// A receipt E10 failed while its request was paging: the last page is
	// Duplicate and the row stays failed (PC:252's state='pending' misses).
	failed := id.Nth(3)
	w(t, d, rs.Create(failed, receipt.KindReindex, failed.String()))
	w(t, d, rs.Settle(failed, receipt.OnE10LinkedStageTerminal, "", "", "stage_failed"))
	for _, outstanding := range []bool{true, false} {
		if o := w(t, d, rs.SettleLastPage(failed, outstanding)); o != store.Duplicate {
			t.Errorf("failed receipt, outstanding=%v: %s, want duplicate", outstanding, o)
		}
	}
	if r := get(t, d, failed); r.State != receipt.Failed || r.TerminalError != "stage_failed" {
		t.Errorf("failed receipt changed: %+v", r)
	}
}

func TestOutcomeStrings(t *testing.T) {
	for o, want := range map[store.Outcome]string{store.Applied: "applied", store.Duplicate: "duplicate", store.Stale: "stale", store.Waiting: "waiting"} {
		if o.String() != want {
			t.Errorf("%d: %s, want %s", int(o), o, want)
		}
	}
}
