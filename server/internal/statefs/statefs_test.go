package statefs_test

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/statefs"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)

func TestNamesCellByCell(t *testing.T) {
	stamp := "20260304T050607.123456Z"
	cases := []struct {
		name                         string
		routine, protected, snapshot bool
	}{
		{stamp + "-library.sqlite3", true, false, true},
		{"restore-point-" + stamp + "-library.sqlite3", false, true, true},
		{"pre-upgrade-" + stamp + "-library.sqlite3", false, true, true},
		{"other-" + stamp + "-library.sqlite3", false, false, false},
		{stamp + "-library.sqlite3.tmp", false, false, false},
		{stamp + "-library-manifest.json", false, false, false},
		{"20260304T050607Z-library.sqlite3", false, false, false},
		{"restore-point-garbage-library.sqlite3", false, false, false},
		{"", false, false, false},
	}
	for _, c := range cases {
		if got := statefs.IsRoutineName(c.name); got != c.routine {
			t.Errorf("IsRoutineName(%q) = %v", c.name, got)
		}
		if got := statefs.IsProtectedName(c.name); got != c.protected {
			t.Errorf("IsProtectedName(%q) = %v", c.name, got)
		}
		if _, got := statefs.ParseSnapshotName(c.name); got != c.snapshot {
			t.Errorf("ParseSnapshotName(%q) = %v", c.name, got)
		}
	}
	if got := statefs.ManifestName(stamp + "-library.sqlite3"); got != stamp+"-library-manifest.json" {
		t.Errorf("ManifestName = %q", got)
	}
}

func TestNameRoundTrip(t *testing.T) {
	f := func(sec int64, micro uint32) bool {
		tm := time.Unix(sec%4e9, int64(micro%1_000_000)*1000).UTC()
		if tm.Year() < 1000 || tm.Year() > 9999 {
			return true
		}
		back, ok := statefs.ParseName(statefs.SnapshotName(tm))
		return ok && back.Equal(tm)
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestBoxRoundTripAndTamper(t *testing.T) {
	f := func(plain, root, scope string) bool {
		b, err := statefs.NewBox(root, scope)
		if err != nil {
			return false
		}
		ct, err := b.Encrypt(plain)
		if err != nil {
			return false
		}
		got, err := b.Decrypt(ct)
		if err != nil || got != plain {
			return false
		}
		ct[len(ct)-1] ^= 1
		_, err = b.Decrypt(ct)
		return err != nil
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestBoxScopesAreIndependent(t *testing.T) {
	a, err := statefs.NewBox("root", "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := statefs.NewBox("root", "b")
	if err != nil {
		t.Fatal(err)
	}
	ct, _ := a.Encrypt("x")
	if _, err := b.Decrypt(ct); err == nil {
		t.Fatal("another scope opened it")
	}
	if _, err := a.Decrypt([]byte{1, 2}); !errors.Is(err, statefs.ErrInvalidCiphertext) {
		t.Fatalf("short ciphertext: %v", err)
	}
}

func TestDeriveIsLegacyDerivation(t *testing.T) {
	want := sha256.Sum256([]byte("scope\x00root"))
	if got := statefs.DeriveScopedSecret("root", "scope"); string(got) != string(want[:]) {
		t.Fatal("derivation changed")
	}
}

func TestSecretKeyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "key")
	for _, bad := range []string{"", "  ", "relative/key"} {
		if _, err := statefs.LoadOrCreateSecretKey(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	first, err := statefs.LoadOrCreateSecretKey(path)
	if err != nil || len(first) != 64 {
		t.Fatalf("create: %q %v", first, err)
	}
	st, _ := os.Stat(path)
	dst, _ := os.Stat(filepath.Dir(path))
	if st.Mode().Perm() != 0o600 || dst.Mode().Perm() != 0o700 {
		t.Fatalf("modes %v %v", st.Mode().Perm(), dst.Mode().Perm())
	}
	if raw, _ := os.ReadFile(path); string(raw) != first+"\n" {
		t.Fatalf("file %q", raw)
	}
	_ = os.Chmod(path, 0o644)
	second, err := statefs.LoadOrCreateSecretKey(path)
	if err != nil || second != first {
		t.Fatalf("reload: %q %v", second, err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatal("mode not tightened")
	}
	empty := filepath.Join(dir, "empty")
	_ = os.WriteFile(empty, []byte(" \n"), 0o600)
	if _, err := statefs.LoadOrCreateSecretKey(empty); err == nil {
		t.Fatal("empty key file accepted")
	}
}

func produceBytes(data string, m statefs.Manifest) func(string) (statefs.Manifest, error) {
	return func(p string) (statefs.Manifest, error) { return m, os.WriteFile(p, []byte(data), 0o644) }
}

func TestWritePair(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "backups")
	clk := clock.NewFake(epoch)
	p, err := statefs.WritePair(clk, dir, "", produceBytes("db", statefs.Manifest{LibraryID: "lib"}))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p.Path) != "20260304T050607.123456Z-library.sqlite3" ||
		filepath.Base(p.ManifestPath) != "20260304T050607.123456Z-library-manifest.json" {
		t.Fatalf("names %s %s", p.Path, p.ManifestPath)
	}
	sum := sha256.Sum256([]byte("db"))
	m, err := statefs.ReadManifest(p.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if m.FormatVersion != 1 || m.DatabaseSize != 2 || m.LibraryID != "lib" || !m.CreatedAt.Equal(epoch) ||
		m.SHA256 != hexOf(sum[:]) {
		t.Fatalf("manifest %+v", m)
	}
	for _, f := range []string{p.Path, p.ManifestPath} {
		if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", f, st.Mode().Perm())
		}
	}
	// Same instant: refused, nothing disturbed.
	if _, err := statefs.WritePair(clk, dir, "", produceBytes("x", statefs.Manifest{})); err == nil {
		t.Fatal("second pair at one instant accepted")
	}
	if got, _ := os.ReadFile(p.Path); string(got) != "db" {
		t.Fatal("existing snapshot overwritten")
	}
	// A failing producer leaves nothing.
	clk.Advance(time.Second)
	_, err = statefs.WritePair(clk, dir, statefs.RestorePointPrefix, func(p string) (statefs.Manifest, error) {
		_ = os.WriteFile(p, []byte("half"), 0o600)
		return statefs.Manifest{}, errors.New("boom")
	})
	if err == nil {
		t.Fatal("producer error swallowed")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("leftovers: %v", entries)
	}
}

func hexOf(b []byte) string {
	const h = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, c := range b {
		out = append(out, h[c>>4], h[c&15])
	}
	return string(out)
}

func TestPruneAndLatest(t *testing.T) {
	dir := t.TempDir()
	clk := clock.NewFake(epoch)
	if _, ok := statefs.LatestRoutine(dir); ok {
		t.Fatal("latest of an empty dir")
	}
	var names []string
	for i := 0; i < 4; i++ {
		p, err := statefs.WritePair(clk, dir, "", produceBytes("d", statefs.Manifest{}))
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.Base(p.Path))
		clk.Advance(time.Minute)
	}
	rp, err := statefs.WritePair(clk, dir, statefs.RestorePointPrefix, produceBytes("d", statefs.Manifest{}))
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "x.tmp")
	fresh := filepath.Join(dir, "y.tmp")
	_ = os.WriteFile(stale, nil, 0o600)
	_ = os.WriteFile(fresh, nil, 0o600)
	_ = os.Chtimes(stale, epoch.Add(-3*time.Hour), epoch.Add(-3*time.Hour))
	clk.Advance(time.Minute)
	_ = os.Chtimes(fresh, clk.Now(), clk.Now())

	removed, err := statefs.Prune(clk, dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 3 {
		t.Fatalf("removed %v", removed)
	}
	for i, n := range names {
		for _, f := range []string{n, statefs.ManifestName(n)} {
			ok, _ := statefs.Exists(filepath.Join(dir, f))
			if ok != (i >= 2) {
				t.Errorf("%s exists=%v", f, ok)
			}
		}
	}
	if ok, _ := statefs.Exists(rp.Path); !ok {
		t.Fatal("restore point pruned")
	}
	if ok, _ := statefs.Exists(stale); ok {
		t.Fatal("stale tmp kept")
	}
	if ok, _ := statefs.Exists(fresh); !ok {
		t.Fatal("fresh tmp removed")
	}
	got, ok := statefs.LatestRoutine(dir)
	if !ok || !got.Equal(epoch.Add(3*time.Minute)) {
		t.Fatalf("latest %v %v", got, ok)
	}
	// A snapshot without its manifest does not count.
	_ = os.Remove(filepath.Join(dir, statefs.ManifestName(names[3])))
	got, _ = statefs.LatestRoutine(dir)
	if !got.Equal(epoch.Add(2 * time.Minute)) {
		t.Fatalf("latest without manifest %v", got)
	}
	if r, err := statefs.Prune(clk, filepath.Join(dir, "none"), 1); err != nil || r != nil {
		t.Fatalf("absent dir: %v %v", r, err)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	for _, v := range []string{"one", "two"} {
		if err := statefs.WriteFileAtomic(p, []byte(v)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(p); string(got) != v {
			t.Fatalf("got %q", got)
		}
	}
	if ok, _ := statefs.Exists(p + statefs.TmpSuffix); ok {
		t.Fatal("tmp left")
	}
}

func TestRemoveTree(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "cloud", "cred")
	if err := statefs.PrivateDir(filepath.Join(dir, "nested")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "nested")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("PrivateDir: %v %v", fi, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := statefs.RemoveTree(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tree remains: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(base, "cloud")); err != nil {
		t.Fatalf("parent must stay: %v", err)
	}
	if err := statefs.RemoveTree(dir); err != nil {
		t.Fatalf("absent dir: %v", err)
	}
}

func TestRemoveTreeRefusals(t *testing.T) {
	base := t.TempDir()
	keep := filepath.Join(base, "keep")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)
	for _, dir := range []string{"", ".", "/", "./", "a/.."} {
		err := statefs.RemoveTree(dir)
		if dir == "a/.." {
			// Cleans to ".", the working directory.
			if err == nil {
				t.Errorf("%q not refused", dir)
			}
			continue
		}
		want := "statefs: remove " + strconv.Quote(dir) + ": refused"
		if err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %q", dir, err, want)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a refusal removed something: %v", err)
	}
}

// The file steps of the restore journal go through statefs (DESIGN 6.1: the
// rename into place and the directory sync are backup's through statefs).
func TestFileSteps(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")
	if err := os.WriteFile(a, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := statefs.CopyNew(a, b); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(b); string(got) != "data" {
		t.Errorf("copy %q", got)
	}
	if info, _ := os.Stat(b); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	if err := statefs.CopyNew(a, b); err == nil {
		t.Error("CopyNew over an existing file")
	}
	if err := statefs.CopyNew(filepath.Join(dir, "missing"), c); err == nil {
		t.Error("CopyNew of a missing file")
	}
	if ok, _ := statefs.Exists(c); ok {
		t.Error("a failed copy left its destination")
	}
	if err := statefs.Rename(b, c); err != nil {
		t.Fatal(err)
	}
	if ok, _ := statefs.Exists(b); ok {
		t.Error("rename left its source")
	}
	if err := statefs.Remove(c); err != nil {
		t.Fatal(err)
	}
	if err := statefs.Remove(c); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("remove of an absent file: %v", err)
	}
	if err := statefs.RemoveIfPresent(c); err != nil {
		t.Errorf("RemoveIfPresent of an absent file: %v", err)
	}
	if err := statefs.RemoveIfPresent(""); err != nil {
		t.Errorf("RemoveIfPresent of \"\": %v", err)
	}
	if err := statefs.RemoveIfPresent(a); err != nil {
		t.Fatal(err)
	}
	if ok, _ := statefs.Exists(a); ok {
		t.Error("RemoveIfPresent left the file")
	}
	sub := filepath.Join(dir, "sub")
	if err := statefs.Mkdir(sub); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(sub); !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Errorf("mkdir %v", info.Mode())
	}
	if err := statefs.Mkdir(filepath.Join(dir, "x", "y")); err == nil {
		t.Error("Mkdir made a parent")
	}
}
