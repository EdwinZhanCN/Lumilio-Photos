package catalog_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

func TestOpenCreatesTheCatalogWithItsIdentity(t *testing.T) {
	e := newEnv(t)
	if got := pragma(t, e, "application_id"); got != 0x4c554d4e {
		t.Fatalf("application_id = %#x, want LUMN", got)
	}
	if got := pragma(t, e, "user_version"); got != 1 {
		t.Fatalf("user_version = %d", got)
	}
	if e.cat.Path != e.path {
		t.Fatalf("Path = %q, want %q", e.cat.Path, e.path)
	}
	if st, err := os.Stat(e.path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("catalog file: %v %v", st, err)
	}
	if st, err := os.Stat(filepath.Dir(e.path)); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("parent directory: %v %v", st, err)
	}
	if e.count("catalog_probe") != 0 {
		t.Fatal("a new catalog has the schema and no rows")
	}
}

func TestReopenKeepsRows(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES (?)", "kept"); err != nil {
		t.Fatal(err)
	}
	e.close()
	e.open()
	if e.count("catalog_probe") != 1 {
		t.Fatal("the row did not survive a reopen")
	}
}

func TestOpenRequiresClockAndIDs(t *testing.T) {
	dir := privateDir(t)
	clk := clock.NewFake(epoch)
	dl := wait.WriteBackground.Start(clk)
	for name, cfg := range map[string]catalog.Config{
		"no clock": {Path: filepath.Join(dir, "a"), IDs: &id.Sequence{}},
		"no ids":   {Path: filepath.Join(dir, "b"), Clock: clk},
		"no path":  {Clock: clk, IDs: &id.Sequence{}},
		"memory":   {Path: ":memory:", Clock: clk, IDs: &id.Sequence{}},
	} {
		if c, err := catalog.Open(dl, cfg); err == nil {
			_ = c.Close(dl)
			t.Errorf("%s: Open succeeded", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err == nil {
		t.Error("a refused Open created a file")
	}
}

// makeFile writes a SQLite file with the given identity and version, and the
// statements of a testdata file (none when it is empty), through the library's
// own driver.
func makeFile(t *testing.T, path string, appID int64, version int, ddlFile string) {
	t.Helper()
	makeFileJournal(t, path, appID, version, ddlFile, false)
}

// makeFileJournal is makeFile for a file in WAL mode when wal is set, as the
// old server's catalogs are; closing the last connection leaves no sidecar.
func makeFileJournal(t *testing.T, path string, appID int64, version int, ddlFile string, wal bool) {
	t.Helper()
	d, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	d.SetMaxOpenConns(1)
	if wal {
		var mode string
		if err := d.QueryRow("PRAGMA journal_mode = WAL").Scan(&mode); err != nil || mode != "wal" {
			t.Fatalf("journal_mode: %q %v", mode, err)
		}
	}
	stmts := []string{"PRAGMA application_id = " + itoa(appID), "PRAGMA user_version = " + itoa(int64(version))}
	if ddlFile != "" {
		b, err := os.ReadFile(filepath.Join("testdata", ddlFile))
		if err != nil {
			t.Fatal(err)
		}
		stmts = append([]string{string(b)}, stmts...)
	}
	for _, s := range stmts {
		if _, err := d.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestOpenRefusesFilesThatAreNotThisCatalogAndWritesNothing(t *testing.T) {
	const (
		lumc = 0x4c554d43
		lumi = 0x4c554d49
	)
	cases := []struct {
		name    string
		appID   int64
		version int
		ddl     string
		wal     bool
		want    error
	}{
		{"old server catalog LUMC", lumc, 1, "foreign.sql", false, catalog.ErrForeignCatalog},
		{"pre-release LUMI", lumi, 1, "foreign.sql", false, catalog.ErrForeignCatalog},
		{"another application", 0x12345678, 3, "foreign.sql", false, catalog.ErrForeignCatalog},
		{"tables and no id", 0, 0, "foreign.sql", false, catalog.ErrForeignCatalog},
		{"newer version", 0x4c554d4e, 2, "foreign.sql", false, catalog.ErrCatalogNewer},
		{"old server catalog LUMC in WAL mode", lumc, 1, "foreign.sql", true, catalog.ErrForeignCatalog},
		{"foreign file in WAL mode", 0x12345678, 3, "foreign.sql", true, catalog.ErrForeignCatalog},
		{"tables and no id in WAL mode", 0, 0, "foreign.sql", true, catalog.ErrForeignCatalog},
		{"newer version in WAL mode", 0x4c554d4e, 2, "foreign.sql", true, catalog.ErrCatalogNewer},
		{"not a database", 0, 0, "", false, catalog.ErrForeignCatalog},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(privateDir(t), "catalog.sqlite3")
			if c.name == "not a database" {
				if err := os.WriteFile(path, []byte("this is not a database at all, not even close, no"), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				makeFileJournal(t, path, c.appID, c.version, c.ddl, c.wal)
			}
			for _, side := range []string{"-wal", "-shm"} {
				if _, err := os.Stat(path + side); err == nil {
					t.Fatalf("fixture left a %s", side)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			e := &env{t: t, clk: clock.NewFake(epoch), ids: &id.Sequence{}, path: path}
			cat, err := catalog.Open(e.wdl(), e.cfg())
			if err == nil {
				_ = cat.Close(e.wdl())
				t.Fatal("Open accepted it")
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("error %v, want %v", err, c.want)
			}
			after, _ := os.ReadFile(path)
			if string(before) != string(after) {
				t.Fatal("a refused file was written to")
			}
			for _, side := range []string{"-wal", "-shm"} {
				if _, err := os.Stat(path + side); err == nil {
					t.Fatalf("%s was created", side)
				}
			}
		})
	}
}

func TestOpenAdoptsAnEmptyFile(t *testing.T) {
	path := filepath.Join(privateDir(t), "catalog.sqlite3")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, clk: clock.NewFake(epoch), ids: &id.Sequence{}, path: path}
	e.open()
	defer e.close()
	if got := pragma(t, e, "application_id"); got != 0x4c554d4e {
		t.Fatalf("application_id = %#x", got)
	}
}

func TestPolicyIsSetOnEveryConnection(t *testing.T) {
	e := newEnv(t)
	w, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (map[string]int64, error) {
		out := map[string]int64{}
		for _, p := range []string{"foreign_keys", "synchronous", "busy_timeout", "temp_store", "wal_autocheckpoint", "recursive_triggers"} {
			var n int64
			if err := tx.Row("PRAGMA " + p).Scan(&n); err != nil {
				return nil, err
			}
			out[p] = n
		}
		var mode string
		if err := tx.Row("PRAGMA journal_mode").Scan(&mode); err != nil {
			return nil, err
		}
		if mode != "wal" {
			t.Errorf("writer journal_mode = %s", mode)
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"foreign_keys": 1, "synchronous": 1, "busy_timeout": 5000, "temp_store": 2, "wal_autocheckpoint": 1000, "recursive_triggers": 0}
	for k, v := range want {
		if w[k] != v {
			t.Errorf("writer %s = %d, want %d", k, w[k], v)
		}
	}
	for k, v := range map[string]int64{"foreign_keys": 1, "synchronous": 1, "busy_timeout": 5000, "temp_store": 2, "query_only": 1} {
		if got := pragma(t, e, k); got != v {
			t.Errorf("reader %s = %d, want %d", k, got, v)
		}
	}
}

func TestReaderCannotChangeTheCatalog(t *testing.T) {
	e := newEnv(t)
	_, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (struct{}, error) {
		rs := q.Rows("INSERT INTO catalog_probe (v) VALUES ('x')")
		defer func() { _ = rs.Close() }()
		for rs.Next() {
		}
		return struct{}{}, rs.Err()
	})
	if err == nil {
		t.Fatal("a reader inserted a row")
	}
	if e.count("catalog_probe") != 0 {
		t.Fatal("the row exists")
	}
}

func TestAViewIsOneSnapshot(t *testing.T) {
	e := newEnv(t)
	n1, n2, err := func() (int, int, error) {
		type pair struct{ a, b int }
		p, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (pair, error) {
			var p pair
			if err := q.Row("SELECT count(*) FROM catalog_probe").Scan(&p.a); err != nil {
				return p, err
			}
			if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('mid')"); err != nil {
				return p, err
			}
			err := q.Row("SELECT count(*) FROM catalog_probe").Scan(&p.b)
			return p, err
		})
		return p.a, p.b, err
	}()
	if err != nil {
		t.Fatal(err)
	}
	if n1 != 0 || n2 != 0 {
		t.Fatalf("view saw %d then %d, want one snapshot of 0", n1, n2)
	}
	if e.count("catalog_probe") != 1 {
		t.Fatal("the next view must see the commit")
	}
}

func TestViewWithEndedDeadlineAnswersTypedError(t *testing.T) {
	e := newEnv(t)
	_, err := catalog.View(e.cat.Reader, pastDeadline(), func(q db.Query) (int, error) { return 1, nil })
	if !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("error %v, want wait.ErrTimeout", err)
	}
}

// No driver name is registered by Open or Close (amendment 414).
func TestNoDriverIsRegistered(t *testing.T) {
	before := sql.Drivers()
	e := newEnv(t)
	during := sql.Drivers()
	e.close()
	if !slices.Equal(before, during) || !slices.Equal(before, sql.Drivers()) {
		t.Fatalf("drivers %v -> %v", before, during)
	}
}

func TestOpenCleansRelativePath(t *testing.T) {
	dir := privateDir(t)
	t.Chdir(dir)
	clk := clock.NewFake(epoch)
	dl := wait.WriteBackground.Start(clk)
	cat, err := catalog.Open(dl, catalog.Config{Path: "./x/../catalog.sqlite3", Clock: clk, IDs: &id.Sequence{}})
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close(dl)
	if !filepath.IsAbs(cat.Path) || filepath.Base(cat.Path) != "catalog.sqlite3" || strings.Contains(cat.Path, "..") {
		t.Fatalf("Path = %q", cat.Path)
	}
}

func TestOpenRefusesAParentDirectoryOthersCanReach(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "catalog.sqlite3")
	e := &env{t: t, clk: clock.NewFake(epoch), ids: &id.Sequence{}, path: path}
	if cat, err := catalog.Open(e.wdl(), e.cfg()); err == nil {
		_ = cat.Close(e.wdl())
		t.Fatal("Open accepted a 0755 parent")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("a refused Open created the file")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.open()
	e.close()
}
