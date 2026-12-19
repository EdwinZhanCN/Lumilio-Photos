package catalogtest_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

func schema(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWriteReadAndSetNow(t *testing.T) {
	d := catalogtest.Open(t, schema(t))
	at := time.Date(2030, 5, 6, 7, 8, 9, 0, time.UTC)
	d.SetNow(at)
	got, err := catalogtest.Write(t, d, func(tx db.Tx) (id.ID, error) {
		i := tx.NewID()
		_, err := tx.Exec("INSERT INTO catalogtest_probe (id, at) VALUES (?, ?)", i, db.TimeOf(tx.Now()))
		return i, err
	})
	if err != nil || got != id.Nth(1) {
		t.Fatalf("write: %v %v", got, err)
	}
	var stored db.Time
	if _, err := catalogtest.Read(t, d, func(q db.Query) (struct{}, error) {
		return struct{}{}, q.Row("SELECT at FROM catalogtest_probe").Scan(&stored)
	}); err != nil {
		t.Fatal(err)
	}
	if !stored.Equal(at) {
		t.Fatalf("stored %v, want %v", stored.Time, at)
	}
	_, err = catalogtest.Read(t, d, func(q db.Query) (int, error) {
		var n int
		return n, q.Row("SELECT 1 FROM catalogtest_probe WHERE id = 'none'").Scan(&n)
	})
	if !errors.Is(err, db.ErrNoRows) {
		t.Fatalf("error %v", err)
	}
}

// Probe runs its function inside the snapshot and answers 1; Reader is the
// catalog's own reader.
func TestProbeRunsInTheSnapshot(t *testing.T) {
	d := catalogtest.Open(t)
	ran := 0
	got, err := catalogtest.Read(t, d, catalogtest.Probe(func() { ran++ }))
	if err != nil || got != 1 || ran != 1 {
		t.Fatalf("probe: %d %v, ran %d times", got, err, ran)
	}
	if d.Reader() == nil {
		t.Fatal("no reader")
	}
}
