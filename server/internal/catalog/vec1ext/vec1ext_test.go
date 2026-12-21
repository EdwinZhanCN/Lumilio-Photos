package vec1ext

import (
	"database/sql"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func open(t *testing.T) *sql.DB {
	t.Helper()
	Register()
	database, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestRegisteredWithDistances(t *testing.T) {
	database := open(t)
	var info string
	if err := database.QueryRow("SELECT vec1_info()").Scan(&info); err != nil {
		t.Fatalf("probe Vec1: %v", err)
	}
	if !strings.Contains(info, "version 0.7") {
		t.Fatalf("vec1_info() = %q, want version 0.7", info)
	}
	var l2, cosine float64
	if err := database.QueryRow("SELECT vec1_l2_distance(?, ?), vec1_cos_distance(?, ?)",
		blob(1, 0), blob(0, 1), blob(1, 0), blob(0, 1)).Scan(&l2, &cosine); err != nil {
		t.Fatalf("distances: %v", err)
	}
	if math.Abs(l2-2) > 1e-6 || math.Abs(cosine-1) > 1e-6 {
		t.Fatalf("l2² = %f, cosine = %f, want 2 and 1", l2, cosine)
	}
}

func TestVirtualTableFiltersAndDeletes(t *testing.T) {
	database := open(t)
	if _, err := database.Exec(`
		CREATE VIRTUAL TABLE vectors USING vec1(vector, owner_id);
		INSERT INTO vectors(rowid, vector, owner_id) VALUES (1, ?, 1), (2, ?, 2), (3, ?, 1);
		INSERT INTO vectors(cmd, arg) VALUES ('rebuild', '{"index":"flat","distance":"l2"}');
	`, blob(0, 0), blob(10, 10), blob(1, 1)); err != nil {
		t.Fatalf("build: %v", err)
	}
	nearest := func() int64 {
		t.Helper()
		var rowID int64
		if err := database.QueryRow(`SELECT rowid FROM vectors(?, '{"k":1}') WHERE owner_id = 1`,
			blob(0.9, 0.9)).Scan(&rowID); err != nil {
			t.Fatalf("query: %v", err)
		}
		return rowID
	}
	if got := nearest(); got != 3 {
		t.Fatalf("nearest = %d, want 3", got)
	}
	if _, err := database.Exec("DELETE FROM vectors WHERE rowid = 3"); err != nil {
		t.Fatal(err)
	}
	if got := nearest(); got != 1 {
		t.Fatalf("nearest after delete = %d, want 1", got)
	}
}

func blob(values ...float32) []byte {
	b := make([]byte, len(values)*4)
	for i, v := range values {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(v))
	}
	return b
}
