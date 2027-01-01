package catalog

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

// A checkpoint that a reader keeps busy is an error of Fold, which then
// removes nothing: the -wal still holds the commits it could not fold (6.1,
// "busy is an error"; amendment 539).
func TestFoldOfABusyCheckpointIsAnErrorAndKeepsTheWAL(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "c.sqlite3")
	// A writer that leaves its commits in the -wal while it is open.
	w := openPool(dsn(path, url.Values{"_journal_mode": {"WAL"}}), nil, 1)
	defer func() { _ = w.Close() }()
	schema, err := os.ReadFile("testdata/probe.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		string(schema),
		"INSERT INTO catalog_probe_stamp (at, ident) VALUES (1, 'in the wal')",
	} {
		if _, err := w.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	// A reader whose read transaction pins the -wal's frames.
	r := openPool(dsn(path, url.Values{"mode": {"ro"}}), nil, 1)
	defer func() { _ = r.Close() }()
	conn, err := r.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	reading := func(stmt string) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	reading("BEGIN")
	var n int
	if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM catalog_probe_stamp").Scan(&n); err != nil || n != 1 {
		t.Fatalf("read: %d rows, %v", n, err)
	}
	walSize := func() int64 {
		t.Helper()
		st, err := os.Stat(path + "-wal")
		if err != nil {
			t.Fatalf("-wal: %v", err)
		}
		return st.Size()
	}
	if walSize() == 0 {
		t.Fatal("the -wal is empty before Fold")
	}
	err = Fold(wait.WriteBackground.Start(clk), path)
	if err == nil || !strings.Contains(err.Error(), "remained busy") {
		t.Fatalf("Fold under a reader = %v, want the busy checkpoint's error", err)
	}
	if walSize() == 0 {
		t.Fatal("Fold emptied the -wal of a busy checkpoint")
	}
	reading("COMMIT")
}
