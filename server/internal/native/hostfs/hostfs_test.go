package hostfs

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestMountForPrefersChildMount(t *testing.T) {
	mounts, err := ParseMountInfo(strings.NewReader(strings.Join([]string{
		"20 1 0:20 / / rw,relatime - overlay overlay rw",
		"21 20 0:21 / /srv/lumilio rw,relatime - ext4 /dev/root rw",
		"22 21 0:22 / /srv/lumilio/media rw,relatime - xfs /dev/mapper/media rw",
		"23 20 0:23 / /srv/lumilio-other rw - btrfs /dev/x rw",
		"garbage",
		"24 20 0:24 / /nosep rw",
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 4 {
		t.Fatalf("parsed %d mounts, want 4", len(mounts))
	}
	cases := []struct{ path, fs string }{
		{"/srv/lumilio/media/repo-a", "xfs"},
		{"/srv/lumilio/media", "xfs"},
		{"/srv/lumilio/x", "ext4"},
		{"/srv/lumilio-other/x", "btrfs"}, // prefix of a name is not a parent
		{"/etc", "overlay"},
		{"/srv/lumilio/media/../a", "ext4"},
	}
	for _, c := range cases {
		m, ok := MountFor(mounts, c.path)
		if !ok || m.Filesystem != c.fs {
			t.Errorf("MountFor(%q) = %q,%v want %q", c.path, m.Filesystem, ok, c.fs)
		}
	}
	if _, ok := MountFor(mounts, "relative"); ok {
		t.Error("relative path matched a mount")
	}
	if !MountPointIn(mounts, "/srv/lumilio/media/") || MountPointIn(mounts, "/srv/lumilio/media/x") {
		t.Error("MountPointIn wrong")
	}
}

func TestDecodeMountInfoPath(t *testing.T) {
	cases := map[string]string{
		`/a\040b`: "/a b",
		`/a\011b`: "/a\tb",
		`/a\134b`: `/a\b`,
		`/a\xyz`:  `/a\xyz`,
		`/a\04`:   `/a\04`,
		`/plain`:  "/plain",
		`\134040`: " ",      // legacy two steps: the decoded backslash is decoded again
		`/a\400`:  `/a\400`, // out of byte range stays as written
		``:        ``,
	}
	for in, want := range cases {
		if got := decodeMountInfoPath(in); got != want {
			t.Errorf("decode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFilesystemNames(t *testing.T) {
	network := map[string]bool{"nfs": true, "NFS4": true, " cifs ": true, "smbfs": true, "9p": true, "fuse.sshfs": true,
		"ext4": false, "xfs": false, "fuse.mergerfs": false, "": false, "overlay": false}
	for name, want := range network {
		if got := IsNetworkFilesystem(name); got != want {
			t.Errorf("IsNetworkFilesystem(%q) = %v", name, got)
		}
	}
	lock := map[string]bool{"nfs": true, "nfs4": true, "nfsd": true, "cifs": true, "smb3": false, "smbfs": true,
		"afpfs": true, "webdav.x": true, "9p": true, "ext4": false, "overlay": false, "": false}
	for name, want := range lock {
		if got := LockUnsupportedFilesystem(name); got != want {
			t.Errorf("LockUnsupportedFilesystem(%q) = %v", name, got)
		}
	}
}

func TestCapacityKeyCells(t *testing.T) {
	cases := []struct{ kind, id, fs, want string }{
		{capacityKindLinuxStatfs, "0000000100000002", "ext4", "linux-statfs:ext4:0000000100000002"},
		{capacityKindLinuxStatfs, " ABCD ", " XFS ", "linux-statfs:xfs:abcd"},
		{capacityKindLinuxStatfs, "", "ext4", ""},
		{capacityKindLinuxStatfs, "01", "", ""},
		{"", "01", "ext4", ""},
		{capacityKindLinuxStatfs, "01", "nfs4", ""},
		{capacityKindLinuxStatfs, "01", "cifs", ""},
		{capacityKindLinuxStatfs, "01", "smb3", ""},
		{capacityKindLinuxStatfs, "01", "fuse.mergerfs", ""},
		{capacityKindDarwinStatfs, "01", "macfuse", ""},
		{capacityKindLinuxStatfs, "01", "virtiofs", ""},
		{capacityKindLinuxStatfs, "01", "drvfs", ""},
		{capacityKindLinuxStatfs, "01", "9p", ""},
		{capacityKindLinuxStatfs, "01", "overlay", "linux-statfs:overlay:01"},
	}
	for _, c := range cases {
		if got := capacityKey(c.kind, c.id, c.fs); got != c.want {
			t.Errorf("capacityKey(%q,%q,%q) = %q, want %q", c.kind, c.id, c.fs, got, c.want)
		}
	}
}

func info(key string, known bool, total, avail uint64) PathInfo {
	return PathInfo{CapacityGroupKey: key, CapacityKnown: known, TotalBytes: total, AvailableBytes: avail}
}

func TestGroupCapacityByBackingStorage(t *testing.T) {
	got := GroupCapacityByBackingStorage([]PathInfo{
		info("k1", true, 100, 40),
		info("", true, 50, 5),
		info("k1", true, 120, 30),
		info("", true, 50, 5),
		info("k2", false, 0, 0),
		info("k2", true, 10, 1),
		info(" k1 ", true, 90, 60),
	})
	want := []CapacityGroup{
		{Key: "k1", GroupingKnown: true, CapacityKnown: true, TotalBytes: 120, AvailableBytes: 30, MemberIndices: []int{0, 2, 6}},
		{CapacityKnown: true, TotalBytes: 50, AvailableBytes: 5, MemberIndices: []int{1}},
		{CapacityKnown: true, TotalBytes: 50, AvailableBytes: 5, MemberIndices: []int{3}},
		{Key: "k2", GroupingKnown: true, MemberIndices: []int{4, 5}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if g := GroupCapacityByBackingStorage(nil); len(g) != 0 {
		t.Fatalf("empty input gave %v", g)
	}
}

// TestGroupCapacityInvariants checks INV-42 over every sequence of up to four
// samples drawn from a small alphabet: members partition the input in order,
// an unproven path is alone, a proven group never overstates the pool, and a
// group with an unproven member carries no figure.
func TestGroupCapacityInvariants(t *testing.T) {
	alphabet := []PathInfo{
		info("", false, 0, 0), info("", true, 10, 3), info("a", false, 0, 0),
		info("a", true, 10, 3), info("a", true, 20, 1), info("b", true, 7, 7),
	}
	var walk func(prefix []PathInfo)
	walk = func(prefix []PathInfo) {
		if len(prefix) > 0 {
			checkGroups(t, prefix)
		}
		if len(prefix) == 4 {
			return
		}
		for _, a := range alphabet {
			walk(append(append([]PathInfo(nil), prefix...), a))
		}
	}
	walk(nil)
}

func checkGroups(t *testing.T, in []PathInfo) {
	t.Helper()
	groups := GroupCapacityByBackingStorage(in)
	seen := make([]bool, len(in))
	first := -1
	for _, g := range groups {
		if g.GroupingKnown != (g.Key != "") {
			t.Fatalf("%v: GroupingKnown/Key disagree: %+v", in, g)
		}
		if !g.GroupingKnown && len(g.MemberIndices) != 1 {
			t.Fatalf("%v: unproven group merged: %+v", in, g)
		}
		if g.MemberIndices[0] <= first {
			t.Fatalf("%v: groups not in first-seen order", in)
		}
		first = g.MemberIndices[0]
		allKnown := true
		var maxTotal, minAvail uint64
		minAvail = ^uint64(0)
		for j, i := range g.MemberIndices {
			if seen[i] {
				t.Fatalf("%v: member %d twice", in, i)
			}
			seen[i] = true
			if j > 0 && i <= g.MemberIndices[j-1] {
				t.Fatalf("%v: members out of input order", in)
			}
			if g.GroupingKnown && in[i].CapacityGroupKey != g.Key {
				t.Fatalf("%v: member of another key", in)
			}
			allKnown = allKnown && in[i].CapacityKnown
			maxTotal = max(maxTotal, in[i].TotalBytes)
			minAvail = min(minAvail, in[i].AvailableBytes)
		}
		if g.CapacityKnown != allKnown {
			t.Fatalf("%v: CapacityKnown = %v, members all known = %v", in, g.CapacityKnown, allKnown)
		}
		if g.CapacityKnown && (g.TotalBytes != maxTotal || g.AvailableBytes != minAvail) {
			t.Fatalf("%v: figure %d/%d, want %d/%d", in, g.TotalBytes, g.AvailableBytes, maxTotal, minAvail)
		}
		if !g.CapacityKnown && (g.TotalBytes != 0 || g.AvailableBytes != 0) {
			t.Fatalf("%v: figure without capacity: %+v", in, g)
		}
	}
	for i, s := range seen {
		if !s {
			t.Fatalf("%v: member %d in no group", in, i)
		}
	}
}

func TestCloudSyncProvider(t *testing.T) {
	cases := map[string]string{
		"/Users/a/Library/Mobile Documents/com~apple~CloudDocs": "iCloud Drive",
		`C:\Users\a\iCloudDrive\Photos`:                         "iCloud Drive",
		"/home/a/Dropbox/photos":                                "Dropbox",
		"/mnt/Google Drive/x":                                   "Google Drive",
		`C:\Users\a\OneDrive - Contoso\Pics`:                    "OneDrive",
		"/home/a/Creative Cloud Files":                          "Creative Cloud",
		"/srv/photos":                                           "",
		"":                                                      "",
	}
	for p, want := range cases {
		if got := CloudSyncProvider(p); got != want {
			t.Errorf("CloudSyncProvider(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestPrivateModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := IsPrivate(dir); err != nil || p {
		t.Fatalf("0755 dir private = %v, %v", p, err)
	}
	if err := ApplyDirectoryMode(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "secret")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, _ := IsPrivate(file); p {
		t.Fatal("0644 file reported private")
	}
	if err := ApplyFileMode(file, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, file} {
		if ok, err := IsPrivate(p); err != nil || !ok {
			t.Fatalf("%s private = %v, %v", p, ok, err)
		}
	}
	if _, err := IsPrivate(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing path gave no error")
	}
}

func TestLockOneTryAndInspect(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".lumiliorepo.lock")
	if info, err := InspectLock(path); err != nil || info != (LockInfo{}) {
		t.Fatalf("missing lock file: %+v, %v", info, err)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	held, err := TryLock(path, true, at)
	if err != nil {
		t.Fatal(err)
	}
	if !held.SameFile(path) {
		t.Fatal("SameFile false for the held file")
	}
	if _, err := TryLock(path, true, at); !errors.Is(err, ErrLockHeld) {
		t.Fatalf("second exclusive try = %v, want ErrLockHeld", err)
	}
	if _, err := TryLock(path, false, at); !errors.Is(err, ErrLockHeld) {
		t.Fatalf("shared try against exclusive = %v, want ErrLockHeld", err)
	}
	info, err := InspectLock(path)
	if err != nil || !strings.HasPrefix(info.Holder, "pid:") || !info.AcquiredAt.Equal(at) {
		t.Fatalf("InspectLock = %+v, %v", info, err)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("lock file mode: %v, %v", st, err)
	}
	held.Release()
	held.Release()
	if info, err := InspectLock(path); err != nil || info != (LockInfo{}) {
		t.Fatalf("after release: %+v, %v", info, err)
	}
	again, err := TryLock(path, true, at)
	if err != nil {
		t.Fatalf("relock after release: %v", err)
	}
	again.Release()
}

func TestSharedLocksCoexist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	a, err := TryLock(path, false, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := TryLock(path, false, time.Time{})
	if err != nil {
		t.Fatalf("second shared: %v", err)
	}
	if _, err := TryLock(path, true, time.Time{}); !errors.Is(err, ErrLockHeld) {
		t.Fatalf("exclusive against shared = %v", err)
	}
	a.Release()
	b.Release()
}

func TestLockOnNilAndMissingDir(t *testing.T) {
	var l *Lock
	l.Release()
	if l.SameFile("x") {
		t.Fatal("nil lock SameFile")
	}
	if _, err := TryLock(filepath.Join(t.TempDir(), "no", "dir", "l"), true, time.Time{}); err == nil {
		t.Fatal("lock in a missing directory succeeded")
	}
}

func TestRequireMaterializable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jpg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RequireMaterializable(dir); err != nil {
		t.Fatalf("plain tree: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", ".IMG_1.jpg.icloud"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RequireMaterializable(dir); !errors.Is(err, ErrUnavailableCloudPlaceholder) {
		t.Fatalf("icloud stub = %v", err)
	}
	if err := RequireMaterializable(filepath.Join(dir, "missing")); !errors.Is(err, ErrUnavailableCloudPlaceholder) {
		t.Fatalf("missing root = %v", err)
	}
}

func TestRequireWritableAndSyncDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := RequireWritable(dir); err != nil {
		t.Fatal(err)
	}
	if err := RequireWritable(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing directory writable")
	}
	d, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := SyncDirectory(d); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 0 {
		t.Fatalf("probe files left behind: %v", left)
	}
}
