package catalog_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

func TestTransactCommitsAndViewSeesIt(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES (?)", "a"); err != nil {
		t.Fatal(err)
	}
	if e.count("catalog_probe") != 1 {
		t.Fatal("committed row not visible")
	}
}

func TestBodyErrorRollsBackAndIsReturnedAsItIs(t *testing.T) {
	e := newEnv(t)
	sentinel := errors.New("refused by the body")
	_, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (int, error) {
		if _, err := tx.Exec("INSERT INTO catalog_probe (v) VALUES ('x')"); err != nil {
			return 0, err
		}
		return 7, sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("error %v is not the body's own", err)
	}
	if e.count("catalog_probe") != 0 {
		t.Fatal("a failed body left its row")
	}
	// No error of one submission rolls back another.
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('y')"); err != nil {
		t.Fatal(err)
	}
	if e.count("catalog_probe") != 1 {
		t.Fatal("next submission lost")
	}
}

func TestPanicRollsBackAndTheWriterGoesOn(t *testing.T) {
	e := newEnv(t)
	_, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (int, error) {
		if _, err := tx.Exec("INSERT INTO catalog_probe (v) VALUES ('x')"); err != nil {
			return 0, err
		}
		var x any = "text"
		return x.(int), nil // a runtime panic: the type assertion fails
	})
	var pe *catalog.PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("error %v", err)
	}
	if e.count("catalog_probe") != 0 {
		t.Fatal("panicking body left its row")
	}
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('after')"); err != nil {
		t.Fatalf("the writer did not go on: %v", err)
	}
}

func TestBodyThatLeavesRowsOpenDoesNotBlockTheWriter(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('a'), ('b')"); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (struct{}, error) {
		rs := tx.Rows("SELECT v FROM catalog_probe")
		rs.Next()
		return struct{}{}, nil // never closed
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('c')"); err != nil {
		t.Fatal(err)
	}
}

// Now is one instant for the whole transaction, in UTC, truncated to the
// microsecond; the schema functions answer the same instant and the next
// identifiers of the source (6.2, 6.3).
func TestTxClockAndIdentifiers(t *testing.T) {
	e := newEnv(t)
	type seen struct {
		now1, now2 time.Time
		first      id.ID
	}
	s, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (seen, error) {
		var s seen
		s.now1 = tx.Now()
		e.clk.Advance(time.Hour) // time moves; the transaction's instant does not
		s.now2 = tx.Now()
		s.first = tx.NewID()
		_, err := tx.Exec("INSERT INTO catalog_probe (v, at) VALUES ('t', ?)", db.TimeOf(tx.Now()))
		return s, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !s.now1.Equal(s.now2) {
		t.Fatalf("Now changed inside a transaction: %v %v", s.now1, s.now2)
	}
	if s.now1.Location() != time.UTC || s.now1.Nanosecond() != 123456000 {
		t.Fatalf("Now = %v, want UTC truncated to the microsecond", s.now1)
	}
	if s.first != id.Nth(1) {
		t.Fatalf("NewID = %v, want the first of the sequence", s.first)
	}
	type stamp struct {
		at    db.Time
		ident id.ID
		col   db.Time
	}
	got, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (stamp, error) {
		var st stamp
		if err := q.Row("SELECT at, ident FROM catalog_probe_stamp").Scan(&st.at, &st.ident); err != nil {
			return st, err
		}
		err := q.Row("SELECT at FROM catalog_probe WHERE v = 't'").Scan(&st.col)
		return st, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.at.Equal(s.now1) || !got.col.Equal(s.now1) {
		t.Fatalf("tx_now() = %v, column = %v, want %v", got.at.Time, got.col.Time, s.now1)
	}
	if got.ident != id.Nth(2) {
		t.Fatalf("tx_new_id() = %v, want the second of the sequence", got.ident)
	}
	// The next transaction sees the advanced clock.
	n, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (time.Time, error) { return tx.Now(), nil })
	if err != nil || !n.Equal(s.now1.Add(time.Hour)) {
		t.Fatalf("next Now = %v %v", n, err)
	}
}

func TestStatementArguments(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v, at) VALUES ('t', ?)", epoch); err == nil {
		t.Fatal("a time.Time argument was bound")
	}
	if err := e.exec("INSERT INTO catalog_probe (v, at) VALUES ('t', ?)", &epoch); err == nil {
		t.Fatal("a *time.Time argument was bound")
	}
	if e.count("catalog_probe") != 0 {
		t.Fatal("a refused statement changed something")
	}
	want := id.Nth(42)
	if err := e.exec("INSERT INTO catalog_probe (v, at, ident) VALUES ('t', ?, ?)", db.TimeOf(epoch), want); err != nil {
		t.Fatal(err)
	}
	type row struct {
		at    db.Time
		ident id.ID
		raw   int64
	}
	r, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (row, error) {
		var r row
		err := q.Row("SELECT at, ident, at FROM catalog_probe").Scan(&r.at, &r.ident, &r.raw)
		return r, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !r.at.Valid || !r.at.Equal(epoch.Truncate(time.Microsecond)) || r.ident != want || r.raw != epoch.UnixMicro() {
		t.Fatalf("row = %+v", r)
	}
	// An argument whose Encode fails is an error of the statement.
	if err := e.exec("INSERT INTO catalog_probe (v, at) VALUES ('z', ?)", db.Time{Valid: true}); err == nil {
		t.Fatal("a valid zero instant was bound")
	}
}

func TestNoRowsAndRows(t *testing.T) {
	e := newEnv(t)
	_, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (int, error) {
		var n int
		return n, q.Row("SELECT id FROM catalog_probe WHERE v = 'none'").Scan(&n)
	})
	if !errors.Is(err, db.ErrNoRows) {
		t.Fatalf("error %v, want db.ErrNoRows", err)
	}
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('a'), ('b'), ('c')"); err != nil {
		t.Fatal(err)
	}
	vs, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) ([]string, error) {
		rs := q.Rows("SELECT v FROM catalog_probe ORDER BY v")
		defer func() { _ = rs.Close() }()
		var out []string
		for rs.Next() {
			var v string
			if err := rs.Scan(&v); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, rs.Err()
	})
	if err != nil || len(vs) != 3 || vs[0] != "a" || vs[2] != "c" {
		t.Fatalf("rows %v %v", vs, err)
	}
	// A failing query surfaces through Rows.Err and Row.Scan, not as a panic.
	_, err = catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (struct{}, error) {
		rs := q.Rows("SELECT nope FROM catalog_probe")
		defer func() { _ = rs.Close() }()
		for rs.Next() {
		}
		return struct{}{}, rs.Err()
	})
	if err == nil {
		t.Fatal("bad SQL gave no error")
	}
}

func TestUniqueViolationAndForeignKeys(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('dup')"); err != nil {
		t.Fatal(err)
	}
	err := e.exec("INSERT INTO catalog_probe (v) VALUES ('dup')")
	if err == nil || !catalog.IsUniqueViolation(err) {
		t.Fatalf("error %v is not a unique violation", err)
	}
	if catalog.IsUniqueViolation(errors.New("other")) || catalog.IsUniqueViolation(nil) {
		t.Fatal("IsUniqueViolation accepts what is not one")
	}
	if err := e.exec("INSERT INTO catalog_probe_child (probe_id) VALUES (999)"); err == nil {
		t.Fatal("foreign keys are not enforced on the write connection")
	}
}

func TestChangedIsRaisedOnlyByCommitsThatChangedRows(t *testing.T) {
	e := newEnv(t)
	w := e.cat.Writer.Changed().Waiter()
	quiet := func() bool {
		return errors.Is(w.Wait(pastDeadline()), wait.ErrTimeout)
	}
	if !quiet() {
		t.Fatal("signalled before any commit")
	}
	// A commit that changed nothing raises nothing.
	if _, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (int, error) {
		var n int
		return n, tx.Row("SELECT count(*) FROM catalog_probe").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.exec("DELETE FROM catalog_probe WHERE v = 'absent'"); err != nil {
		t.Fatal(err)
	}
	if !quiet() {
		t.Fatal("a commit that changed no row raised the signal")
	}
	// A rolled back body raises nothing.
	_, _ = catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (int, error) {
		_, _ = tx.Exec("INSERT INTO catalog_probe (v) VALUES ('rolled')")
		return 0, errors.New("no")
	})
	if !quiet() {
		t.Fatal("a rolled back transaction raised the signal")
	}
	// A commit that changed a row raises it, for the background handle too.
	if _, err := catalog.Transact(e.cat.Writer.Background(), e.wdl(), func(tx db.Tx) (int, error) {
		_, err := tx.Exec("INSERT INTO catalog_probe (v) VALUES ('kept')")
		return 0, err
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.Wait(pastDeadline()); err != nil {
		t.Fatalf("signal after a changing commit: %v", err)
	}
	if !quiet() {
		t.Fatal("one commit raised the signal twice")
	}
	// A change made only by a trigger or a cascade counts too.
	if err := e.exec("DELETE FROM catalog_probe"); err != nil {
		t.Fatal(err)
	}
	if err := w.Wait(pastDeadline()); err != nil {
		t.Fatalf("signal after a delete: %v", err)
	}
}

func TestLaneHandles(t *testing.T) {
	e := newEnv(t)
	fg := e.cat.Writer
	bg := fg.Background()
	if bg == fg || bg.Background() != bg || fg.Background() != bg {
		t.Fatal("Background is one idempotent handle")
	}
	if fg.Changed() != bg.Changed() {
		t.Fatal("both handles of a writer share one signal")
	}
	other := newEnv(t)
	if other.cat.Writer.Changed() == fg.Changed() {
		t.Fatal("the signal belongs to one Open")
	}
}
