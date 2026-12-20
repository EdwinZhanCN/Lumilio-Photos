package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/statefs"
)

// The list skips what is not a finished snapshot (a directory, a name that
// does not parse, a missing manifest, a size other than the manifest's),
// names restore points, and is newest first; a missing directory is an empty
// list, never nil.
func TestListSkipsAndOrders(t *testing.T) {
	r := newRig(t)
	if es, err := r.svc.List(); err != nil || es == nil || len(es) != 0 {
		t.Fatalf("missing directory: %v, %v", es, err)
	}
	older := r.backup()
	newer := r.backup()

	// A restore point: a copy of a pair under the protected prefix.
	rp := statefs.RestorePointPrefix + statefs.SnapshotName(epoch.Add(time.Hour))
	copyFile(t, filepath.Join(r.backups, older), filepath.Join(r.backups, rp))
	copyFile(t, filepath.Join(r.backups, statefs.ManifestName(older)), filepath.Join(r.backups, statefs.ManifestName(rp)))
	// Not snapshots.
	mustMkdir(t, filepath.Join(r.backups, statefs.SnapshotName(epoch.Add(2*time.Hour))))
	mustWrite(t, filepath.Join(r.backups, "notes.txt"), "x")
	noManifest := statefs.SnapshotName(epoch.Add(3 * time.Hour))
	copyFile(t, filepath.Join(r.backups, older), filepath.Join(r.backups, noManifest))
	resized := statefs.SnapshotName(epoch.Add(4 * time.Hour))
	mustWrite(t, filepath.Join(r.backups, resized), "short")
	copyFile(t, filepath.Join(r.backups, statefs.ManifestName(older)), filepath.Join(r.backups, statefs.ManifestName(resized)))

	es, err := r.svc.List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range es {
		got = append(got, e.Name)
		if e.RestorePoint != (e.Name == rp) || e.AppVersion != "dev" || e.SQLiteVersion == "" || e.SizeBytes <= 0 {
			t.Errorf("entry %+v", e)
		}
	}
	if want := []string{rp, newer, older}; !equal(got, want) {
		t.Errorf("list = %v, want %v", got, want)
	}
}

func TestResolvePathTakesOnlySnapshotNames(t *testing.T) {
	r := newRig(t)
	good := statefs.SnapshotName(epoch)
	for _, name := range []string{good, statefs.RestorePointPrefix + good, statefs.PreUpgradePrefix + good} {
		p, err := r.svc.ResolvePath(name)
		if err != nil || p != filepath.Join(r.backups, name) {
			t.Errorf("%q: %q, %v", name, p, err)
		}
	}
	for _, name := range []string{"", "x.sqlite3", "../" + good, "a/" + good, good + ".tmp", statefs.ManifestName(good), "restore-point-x"} {
		if _, err := r.svc.ResolvePath(name); !errors.Is(err, backup.ErrInvalidName) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// Delete removes the snapshot, then its manifest; a snapshot that is not
// there is ErrNoBackup and an invalid name ErrInvalidName.
func TestDelete(t *testing.T) {
	r := newRig(t)
	name := r.backup()
	if err := r.svc.Delete(name); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{name, statefs.ManifestName(name)} {
		if _, err := os.Stat(filepath.Join(r.backups, p)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still there: %v", p, err)
		}
	}
	if err := r.svc.Delete(name); !errors.Is(err, ops.ErrNoBackup) || errors.Is(err, backup.ErrInvalidName) {
		t.Errorf("second delete: %v", err)
	}
	if err := r.svc.Delete("../x"); !errors.Is(err, backup.ErrInvalidName) {
		t.Errorf("invalid: %v", err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
