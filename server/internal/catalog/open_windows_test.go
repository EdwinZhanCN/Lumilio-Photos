package catalog_test

import (
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/native/hostfs/hostfstest"
)

// A directory inherits who can reach it, so Open does not refuse one: it takes
// the others' access away.
func TestOpenMakesTheParentDirectoryPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, clk: clock.NewFake(epoch), ids: &id.Sequence{}, path: filepath.Join(dir, "catalog.sqlite3")}
	e.open()
	defer e.close()
	hostfstest.CheckMode(t, dir, 0o700)
	hostfstest.CheckMode(t, e.path, 0o600)
}
