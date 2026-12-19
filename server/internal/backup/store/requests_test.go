package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/work/states"
)

func open(t *testing.T) *catalogtest.DB {
	t.Helper()
	return catalogtest.Open(t, receiptstore.Schema, store.Schema)
}

func pending(t *testing.T, d *catalogtest.DB) []store.Request {
	t.Helper()
	rs, err := catalogtest.Read(t, d, store.Requests{}.Pending(100))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func get(t *testing.T, d *catalogtest.DB, rid id.ID) store.Request {
	t.Helper()
	r, err := catalogtest.Read(t, d, store.Requests{}.Get(rid))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// E1 and E2 from the (none) row: a pending backup receipt whose subject is
// its own id, and the request row with its force and class, in one write.
func TestRequestCreatesTheReceiptAndTheRow(t *testing.T) {
	d := open(t)
	forced, err := catalogtest.Write(t, d, store.Requests{}.Request(true, states.Interactive))
	if err != nil {
		t.Fatal(err)
	}
	periodic, err := catalogtest.Write(t, d, store.Requests{}.Request(false, states.Maintenance))
	if err != nil {
		t.Fatal(err)
	}
	if r := get(t, d, forced); r.State != backup.RequestPending || !r.Force || r.Class != states.Interactive || r.Receipt != forced {
		t.Errorf("forced: %+v", r)
	}
	if r := get(t, d, periodic); r.State != backup.RequestPending || r.Force || r.Class != states.Maintenance {
		t.Errorf("periodic: %+v", r)
	}
	rc, err := catalogtest.Read(t, d, receiptstore.Receipts{}.Get(forced))
	if err != nil || rc == nil {
		t.Fatalf("receipt: %v, %v", rc, err)
	}
	if rc.Kind != receipt.KindBackup || rc.Subject != forced.String() || rc.State != receipt.Pending {
		t.Errorf("receipt %+v", rc)
	}
	if got := pending(t, d); len(got) != 2 || got[0].Receipt != forced || got[1].Receipt != periodic {
		t.Errorf("pending %+v: oldest first", got)
	}
}

// A request of an invalid class writes nothing.
func TestRequestOfAnInvalidClassWritesNothing(t *testing.T) {
	d := open(t)
	if _, err := catalogtest.Write(t, d, store.Requests{}.Request(true, states.Class(7))); !errors.Is(err, receiptstore.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if got := pending(t, d); len(got) != 0 {
		t.Errorf("rows written: %+v", got)
	}
}

// Get of an unknown receipt is the (none) row.
func TestGetOfNoRequestIsNone(t *testing.T) {
	d := open(t)
	if r := get(t, d, id.Nth(4242)); r.State != backup.RequestNone {
		t.Errorf("%+v", r)
	}
}

// E6: pending is completed once; a second settle is OutcomeDuplicate and (none)
// OutcomeStale, and neither writes.
func TestSettleCellByCell(t *testing.T) {
	d := open(t)
	rid, err := catalogtest.Write(t, d, store.Requests{}.Request(true, states.Interactive))
	if err != nil {
		t.Fatal(err)
	}
	to, err := catalogtest.Write(t, d, store.Requests{}.Settle(rid))
	if err != nil || to != backup.RequestCompleted {
		t.Fatalf("settle: %v, %v", to, err)
	}
	if r := get(t, d, rid); r.State != backup.RequestCompleted {
		t.Errorf("after settle: %+v", r)
	}
	if _, err = catalogtest.Write(t, d, store.Requests{}.Settle(rid)); !errors.Is(err, backup.ErrDuplicate) || !backup.Refused(err) {
		t.Errorf("second settle: %v", err)
	}
	if _, err := catalogtest.Write(t, d, store.Requests{}.Settle(id.Nth(999))); !errors.Is(err, backup.ErrStale) || !backup.Refused(err) {
		t.Errorf("settle of none: %v", err)
	}
	if got := pending(t, d); len(got) != 0 {
		t.Errorf("a settled request is still pending: %+v", got)
	}

}

func TestPendingLimit(t *testing.T) {
	d := open(t)
	for range 3 {
		if _, err := catalogtest.Write(t, d, store.Requests{}.Request(false, states.Maintenance)); err != nil {
			t.Fatal(err)
		}
	}
	rs, err := catalogtest.Read(t, d, store.Requests{}.Pending(2))
	if err != nil || len(rs) != 2 {
		t.Errorf("limit 2: %d, %v", len(rs), err)
	}
	if _, err := catalogtest.Read(t, d, store.Requests{}.Pending(0)); !errors.Is(err, receiptstore.ErrInvalid) {
		t.Errorf("limit 0: %v", err)
	}
}

// withRequestCell swaps one cell of catalog-backup-request for a test.
func withRequestCell(t *testing.T, c table.Cell[backup.RequestState, backup.RequestEvent]) {
	t.Helper()
	orig := backup.RequestTable
	var cells []table.Cell[backup.RequestState, backup.RequestEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[backup.RequestState, backup.RequestEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			cells = append(cells, cell)
		}
	}
	backup.RequestTable = table.New("catalog-backup-request", orig.States(), orig.Events(), cells...)
	t.Cleanup(func() { backup.RequestTable = orig })
}

// The create is decided by the (none) row's cell: a refusing cell or one that
// names another state than the receipt store creates writes nothing.
func TestRequestIsDecidedByTheNoneRow(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		withRequestCell(t, table.Refuse[backup.RequestState, backup.RequestEvent](backup.RequestNone, backup.RequestOnE1RequestForced, "test"))
		d := open(t)
		if _, err := catalogtest.Write(t, d, store.Requests{}.Request(true, states.Interactive)); !backup.Refused(err) {
			t.Fatalf("err = %v", err)
		}
		if got := pending(t, d); len(got) != 0 {
			t.Errorf("written: %+v", got)
		}
		// E2 keeps its own cell.
		if _, err := catalogtest.Write(t, d, store.Requests{}.Request(false, states.Maintenance)); err != nil {
			t.Errorf("periodic: %v", err)
		}
	})
	t.Run("another state", func(t *testing.T) {
		withRequestCell(t, table.Go(backup.RequestNone, backup.RequestOnE2RequestPeriodic, backup.RequestCompleted))
		d := open(t)
		if _, err := catalogtest.Write(t, d, store.Requests{}.Request(false, states.Maintenance)); !errors.Is(err, backup.ErrTarget) {
			t.Fatalf("err = %v", err)
		}
		if got := pending(t, d); len(got) != 0 {
			t.Errorf("written: %+v", got)
		}
	})
}

// The settle is decided by its cell: a pending cell that refuses writes nothing.
func TestSettleIsDecidedByItsCell(t *testing.T) {
	withRequestCell(t, table.Refuse[backup.RequestState, backup.RequestEvent](backup.RequestPending, backup.RequestOnE6ReceiptApplied, "test"))
	d := open(t)
	rid, err := catalogtest.Write(t, d, store.Requests{}.Request(true, states.Interactive))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, store.Requests{}.Settle(rid)); !backup.Refused(err) {
		t.Fatalf("err = %v", err)
	}
	if r := get(t, d, rid); r.State != backup.RequestPending {
		t.Errorf("written: %+v", r)
	}
}
