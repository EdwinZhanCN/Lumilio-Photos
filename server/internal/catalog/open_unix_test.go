//go:build unix

package catalog_test

import (
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
)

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
