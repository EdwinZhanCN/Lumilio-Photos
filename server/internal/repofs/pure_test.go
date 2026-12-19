package repofs_test

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
)

func TestParseMedia(t *testing.T) {
	good := []string{"inbox/photo-a.jpg", "a", "inbox/2026/12/x y.png", "dir/.hidden.jpg", "ünï/çode.HEIC", strings.Repeat("a", 300) + ".jpg"}
	for _, v := range good {
		if p, err := repofs.ParseMedia(v); err != nil || p.String() != v || !p.IsMedia() {
			t.Errorf("%q: %v", v, err)
		}
	}
	bad := map[string]error{
		"":                   repofs.ErrPathInvalid,
		".":                  repofs.ErrPathInvalid,
		"/abs":               repofs.ErrPathInvalid,
		"C:/x":               repofs.ErrPathInvalid,
		"a\\b":               repofs.ErrPathInvalid,
		"a//b":               repofs.ErrPathInvalid,
		"a/./b":              repofs.ErrPathInvalid,
		"a/../b":             repofs.ErrPathInvalid,
		"a/b/":               repofs.ErrPathInvalid,
		"a\x00b":             repofs.ErrPathInvalid,
		"\xff\xfe":           repofs.ErrPathInvalid,
		"trailing /x":        repofs.ErrPathInvalid,
		"dir/name.":          repofs.ErrPathInvalid,
		"dir/name ":          repofs.ErrPathInvalid,
		"dir/a<b":            repofs.ErrPathInvalid,
		"dir/a:b":            repofs.ErrPathInvalid,
		"dir/a\"b":           repofs.ErrPathInvalid,
		"dir/a|b":            repofs.ErrPathInvalid,
		"dir/a?b":            repofs.ErrPathInvalid,
		"dir/a*b":            repofs.ErrPathInvalid,
		"dir/a\x1fb":         repofs.ErrPathInvalid,
		"dir/CON":            repofs.ErrPathInvalid,
		"dir/con.txt":        repofs.ErrPathInvalid,
		"dir/Nul.tar.gz":     repofs.ErrPathInvalid,
		"dir/COM1":           repofs.ErrPathInvalid,
		"lpt9/x":             repofs.ErrPathInvalid,
		".lumilio/x":         repofs.ErrPathNamespace,
		".lumiliorepo":       repofs.ErrPathNamespace,
		".lumiliorepo.lock":  repofs.ErrPathNamespace,
		".lumilioroot":       repofs.ErrPathNamespace,
		".lumilioroot.lock":  repofs.ErrPathNamespace,
		".lumilio-tmp-x/y":   repofs.ErrPathNamespace,
		".lumilio-tmp-probe": repofs.ErrPathNamespace,
	}
	for v, want := range bad {
		if _, err := repofs.ParseMedia(v); !errors.Is(err, want) {
			t.Errorf("%q: got %v, want %v", v, err, want)
		}
	}
	// COM10 and LPT0 are not reserved; a name merely starting with a reserved word is fine.
	for _, v := range []string{"dir/COM10", "dir/LPT0", "dir/console.jpg", "dir/.lumilio-x"} {
		if _, err := repofs.ParseMedia(v); err != nil {
			t.Errorf("%q: %v", v, err)
		}
	}
	// reserved names are reserved only as the first segment
	if _, err := repofs.ParseMedia("sub/.lumilio/x"); err != nil {
		t.Errorf("nested .lumilio: %v", err)
	}
}

func TestPrivateConstructors(t *testing.T) {
	a, s := id.Nth(7), id.Nth(8)
	cases := []struct {
		got  func() (repofs.Path, error)
		want string
	}{
		{func() (repofs.Path, error) { return repofs.StudioPath(a) }, ".lumilio/user/studio/" + a.String() + ".lumilio-sidecar"},
		{func() (repofs.Path, error) { return repofs.TrashDirPath(a) }, ".lumilio/trash/files/" + a.String()},
		{func() (repofs.Path, error) { return repofs.TrashFilePath(a, "p.jpg") }, ".lumilio/trash/files/" + a.String() + "/p.jpg"},
		{func() (repofs.Path, error) { return repofs.TrashInfoPath(a) }, ".lumilio/trash/info/" + a.String() + ".json"},
		{func() (repofs.Path, error) {
			return repofs.ArtifactPath(repofs.ArtifactID{SourceFence: "f", Stage: "derivatives", PipelineVersion: "asset-v1", Name: "small.webp"})
		}, ".lumilio/cache/artifacts/f/derivatives/asset-v1/small.webp"},
		{func() (repofs.Path, error) { return repofs.UploadManifestPath(s) }, ".lumilio/work/uploads/" + s.String() + "/session.json"},
		{func() (repofs.Path, error) { return repofs.UploadChunkPath(s, 3) }, ".lumilio/work/uploads/" + s.String() + "/chunk-3"},
		{func() (repofs.Path, error) { return repofs.UploadFilePath(s, "chunk-12") }, ".lumilio/work/uploads/" + s.String() + "/upload-chunk-12"},
		{func() (repofs.Path, error) { return repofs.UploadFilePath(s, "session.json") }, ".lumilio/work/uploads/" + s.String() + "/upload-session.json"},
		{func() (repofs.Path, error) { return repofs.UploadFilePath(s, "chunk-x") }, ".lumilio/work/uploads/" + s.String() + "/chunk-x"},
		{func() (repofs.Path, error) { return repofs.QuarantineUploadPath(s) }, ".lumilio/quarantine/uploads/" + s.String()},
		{func() (repofs.Path, error) { return repofs.RecoveryReceiptPath(s) }, ".lumilio/quarantine/recovery/" + s.String() + ".json"},
		{func() (repofs.Path, error) {
			p, _ := repofs.ParsePrivate(".lumilio/work/uploads/x/y.part")
			return repofs.RecoveryMovedPath(s, p)
		}, ".lumilio/quarantine/recovery/" + s.String() + "/work/uploads/x/y.part"},
	}
	for _, c := range cases {
		p, err := c.got()
		if err != nil || p.String() != c.want || !p.IsPrivate() {
			t.Errorf("want %s, got %q err %v", c.want, p, err)
		}
	}
	if _, err := repofs.UploadChunkPath(s, -1); err == nil {
		t.Error("negative chunk index accepted")
	}
	for _, name := range []string{"", "a/b", "..", ".", "a\\b", "CON"} {
		if _, err := repofs.TrashFilePath(a, name); err == nil {
			t.Errorf("trash file name %q accepted", name)
		}
	}
	if _, err := repofs.TrashDirPath(id.ID{}); err == nil {
		t.Error("zero trash id accepted")
	}
	if got, ok := repofs.StudioAsset(mustPrivate(t, ".lumilio/user/studio/"+a.String()+".lumilio-sidecar")); !ok || got != a {
		t.Error("StudioAsset")
	}
	if _, ok := repofs.StudioAsset(mustPrivate(t, ".lumilio/user/studio/not-a-uuid.lumilio-sidecar")); ok {
		t.Error("StudioAsset accepted a non-uuid")
	}
	if _, err := repofs.ParsePrivate("inbox/x"); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("ParsePrivate outside: %v", err)
	}
}

func mustPrivate(t *testing.T, s string) repofs.Path {
	t.Helper()
	p, err := repofs.ParsePrivate(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestClassify(t *testing.T) {
	for p, want := range map[string]repofs.Class{
		".lumilio/user/x": repofs.ClassUser, ".lumilio/trash/files": repofs.ClassTrash, ".lumilio/cache/CACHEDIR.TAG": repofs.ClassCache,
		".lumilio/work/tmp/a": repofs.ClassWork, ".lumilio/quarantine/uploads/x": repofs.ClassQuarantine, ".lumilio/logs/error.log": repofs.ClassLogs,
		".lumilio/unknown-child/opaque.bin": repofs.ClassUnknown, ".lumilio/.lumilio-tmp-volume-probe-1-a": repofs.ClassUnknown,
		".lumilio/stray-file": repofs.ClassUnknown,
	} {
		if got := repofs.Classify(mustPrivate(t, p)); got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
	m, _ := repofs.ParseMedia("inbox/a.jpg")
	if repofs.Classify(m) != repofs.ClassUnknown {
		t.Error("a media path has no class")
	}
}

// The class table of 4.1, cell by cell.
func TestPolicyTable(t *testing.T) {
	type row struct {
		class      repofs.Class
		atInit     bool
		perm       uint32
		disposable bool
		backup     string
	}
	want := []row{
		{repofs.ClassUser, true, 0o755, false, "include"},
		{repofs.ClassTrash, true, 0o755, false, "include"},
		{repofs.ClassCache, true, 0o755, true, "exclude"},
		{repofs.ClassWork, true, 0o700, false, "exclude"},
		{repofs.ClassQuarantine, false, 0o700, false, "include"},
		{repofs.ClassLogs, true, 0o755, true, "optional"},
	}
	got := repofs.Policies()
	if len(got) != len(want) {
		t.Fatalf("%d policies", len(got))
	}
	for i, w := range want {
		g := got[i]
		if g.Class != w.class || g.AtInit != w.atInit || uint32(g.Perm) != w.perm || g.Disposable != w.disposable || g.Backup != w.backup {
			t.Errorf("row %d: %+v, want %+v", i, g, w)
		}
	}
	if repofs.PolicyOf("nonsense").Class != repofs.ClassUnknown {
		t.Error("unknown class")
	}
}

func TestAssetSidecarPath(t *testing.T) {
	e, _ := repofs.ParseMedia("inbox/photo-a.jpg")
	p, err := repofs.AssetSidecarPath(e)
	if err != nil || p.String() != ".lumilio/user/assets/inbox/photo-a.jpg.json" {
		t.Fatalf("%v %v", p, err)
	}
	if back, ok := repofs.AssetSidecarEntry(p); !ok || back != e {
		t.Error("inverse")
	}
	// 255-byte name limit: name + ".json" over 255 bytes has no sidecar (8.2)
	ok := strings.Repeat("a", 250)   // + ".json" = 255
	long := strings.Repeat("a", 251) // + ".json" = 256
	if _, err := repofs.AssetSidecarPath(mustMedia(t, "inbox/"+ok)); err != nil {
		t.Errorf("255-byte name refused: %v", err)
	}
	if _, err := repofs.AssetSidecarPath(mustMedia(t, "inbox/"+long)); !errors.Is(err, repofs.ErrSidecarUnrepresentable) {
		t.Errorf("256-byte name: %v", err)
	}
	// 255 BYTES, not runes: 126 two-byte runes is 252 bytes + .json
	if _, err := repofs.AssetSidecarPath(mustMedia(t, strings.Repeat("é", 126))); !errors.Is(err, repofs.ErrSidecarUnrepresentable) {
		t.Errorf("byte count: %v", err)
	}
	// not the inverse: a private file under user/assets that is not the exact mirror
	for _, s := range []string{".lumilio/user/assets/x.txt", ".lumilio/user/assets/.json", ".lumilio/user/assets/a//b.json", ".lumilio/user/studio/x.json"} {
		if _, ok := repofs.AssetSidecarEntry(tryPrivate(s)); ok {
			t.Errorf("%s is not a sidecar path", s)
		}
	}
	if _, err := repofs.AssetSidecarPath(mustPrivate(t, ".lumilio/x")); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Error("a private path has no sidecar")
	}
}

func tryPrivate(s string) repofs.Path { p, _ := repofs.ParsePrivate(s); return p }

func mustMedia(t *testing.T, s string) repofs.Path {
	t.Helper()
	p, err := repofs.ParseMedia(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Property: AssetSidecarEntry inverts AssetSidecarPath for every valid media path.
func TestAssetSidecarInverseProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	alphabet := []rune("abcXYZ019 -_éü日本.()")
	for i := 0; i < 3000; i++ {
		var parts []string
		for n := 1 + rng.IntN(4); n > 0; n-- {
			var b strings.Builder
			for k := 1 + rng.IntN(12); k > 0; k-- {
				b.WriteRune(alphabet[rng.IntN(len(alphabet))])
			}
			parts = append(parts, b.String())
		}
		e, err := repofs.ParseMedia(strings.Join(parts, "/"))
		if err != nil {
			continue
		}
		sp, err := repofs.AssetSidecarPath(e)
		if err != nil {
			t.Fatalf("%q: %v", e, err)
		}
		if back, ok := repofs.AssetSidecarEntry(sp); !ok || back != e {
			t.Fatalf("%q -> %q -> %q ok=%v", e, sp, back, ok)
		}
	}
}

func TestVolumeRules(t *testing.T) {
	var zero repofs.VolumeRules
	if err := zero.Validate(); !errors.Is(err, repofs.ErrVolumeRules) {
		t.Fatalf("zero value accepted: %v", err)
	}
	if _, err := zero.PathKey("a/b"); !errors.Is(err, repofs.ErrVolumeRules) {
		t.Fatal("zero rules made a key")
	}
	if _, err := zero.NameKey("a"); !errors.Is(err, repofs.ErrVolumeRules) {
		t.Fatal("zero rules made a name key")
	}
	if _, err := (repofs.VolumeRules{Case: "weird", Norm: repofs.NormNone}).NameKey("a"); err == nil {
		t.Fatal("unknown case mode accepted")
	}
	nfc, nfd := "caf\u00e9", "cafe\u0301"
	type c struct {
		rules   repofs.VolumeRules
		a, b    string
		sameKey bool
	}
	cases := []c{
		{repofs.VolumeRules{Case: repofs.CaseSensitive, Norm: repofs.NormNone}, "A.jpg", "a.jpg", false},
		{repofs.VolumeRules{Case: repofs.CaseInsensitive, Norm: repofs.NormNone}, "A.jpg", "a.jpg", true},
		{repofs.VolumeRules{Case: repofs.CaseSensitive, Norm: repofs.NormNone}, nfc, nfd, false},
		{repofs.VolumeRules{Case: repofs.CaseSensitive, Norm: repofs.NormNFC}, nfc, nfd, true},
		{repofs.VolumeRules{Case: repofs.CaseSensitive, Norm: repofs.NormNFD}, nfc, nfd, true},
		{repofs.VolumeRules{Case: repofs.CaseSensitive, Norm: repofs.NormUnknown}, nfc, nfd, true},
		{repofs.VolumeRules{Case: repofs.CaseInsensitive, Norm: repofs.NormNFC}, "Éx", "éx", true},
	}
	for i, k := range cases {
		ka, err := k.rules.NameKey(k.a)
		if err != nil {
			t.Fatal(err)
		}
		kb, _ := k.rules.NameKey(k.b)
		if (ka == kb) != k.sameKey {
			t.Errorf("case %d (%v): %q vs %q: keys %q %q", i, k.rules, k.a, k.b, ka, kb)
		}
	}
	r := repofs.VolumeRules{Case: repofs.CaseInsensitive, Norm: repofs.NormNFC}
	if k, _ := r.PathKey("Inbox/2026/PHOTO.JPG"); k != "inbox/2026/photo.jpg" {
		t.Errorf("PathKey %q", k)
	}
	if k, err := r.PathKey(""); k != "" || err != nil {
		t.Error("empty path key")
	}
	if _, err := r.NameKey("a/b"); err == nil {
		t.Error("slash in a node name")
	}
	if _, err := r.NameKey(""); err == nil {
		t.Error("empty node name")
	}
	p := mustMedia(t, "Inbox/A/B.JPG")
	if k, _ := r.ParentKey(p); k != "inbox/a" {
		t.Errorf("ParentKey %q", k)
	}
	if k, _ := r.ParentKey(mustMedia(t, "Top.jpg")); k != "" {
		t.Errorf("ParentKey top %q", k)
	}
	// property: a key is a fixed point of the key function (idempotent)
	rng := rand.New(rand.NewPCG(5, 6))
	alphabet := []rune("aAbB eé\u0301É-_1")
	for i := 0; i < 2000; i++ {
		var b strings.Builder
		for n := 1 + rng.IntN(10); n > 0; n-- {
			b.WriteRune(alphabet[rng.IntN(len(alphabet))])
		}
		for _, rules := range []repofs.VolumeRules{r, {Case: repofs.CaseSensitive, Norm: repofs.NormNFD}} {
			k1, err := rules.NameKey(b.String())
			if err != nil {
				t.Fatal(err)
			}
			if k2, _ := rules.NameKey(k1); k1 != k2 {
				t.Fatalf("not idempotent under %v: %q -> %q -> %q", rules, b.String(), k1, k2)
			}
		}
	}
}

func TestPortableBaseAndPlacement(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg": "photo.jpg", "  photo.jpg \n": "photo.jpg", `C:\Users\x\photo.jpg`: "photo.jpg", "a/b/c.png": "c.png",
	} {
		if got, err := repofs.PortableBase(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "   ", "/", ".", "CON.jpg", "a:b.jpg", "x/..", "name."} {
		if _, err := repofs.PortableBase(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func fixedExists(taken ...string) func(repofs.Path) (bool, error) {
	set := map[string]bool{}
	for _, s := range taken {
		set[s] = true
	}
	return func(p repofs.Path) (bool, error) { return set[p.String()], nil }
}

func TestResolveTarget(t *testing.T) {
	commit := time.Date(2026, 12, 9, 23, 59, 0, 0, time.FixedZone("x", -5*3600)) // 04:59 UTC the next day
	ids := &id.Sequence{}
	base := repofs.Placement{CommitTime: commit, OriginalFilename: "photo.jpg", Duplicate: repofs.DuplicateRename}
	run := func(p repofs.Placement, taken ...string) string {
		t.Helper()
		got, err := repofs.ResolveTarget(p, fixedExists(taken...), ids)
		if err != nil {
			t.Fatal(err)
		}
		return got.String()
	}
	date, flat, cas := base, base, base
	date.Strategy, flat.Strategy, cas.Strategy = repofs.StrategyDate, repofs.StrategyFlat, repofs.StrategyCAS
	if got := run(date); got != "inbox/2026/12/photo.jpg" { // commit time in UTC: Dec 10
		t.Errorf("date: %s", got)
	}
	if got := run(flat); got != "inbox/photo.jpg" {
		t.Errorf("flat: %s", got)
	}
	cas.ContentHash = "abcdef0123456789"
	cas.OriginalFilename = "Photo.JPG"
	if got := run(cas, "inbox/ab/cd/ef/abcdef0123456789.JPG"); got != "inbox/ab/cd/ef/abcdef0123456789.JPG" {
		t.Errorf("cas has no rename: %s", got)
	}
	cas.ContentHash = "abcde" // shorter than 6: the date template applies
	if got := run(cas); got != "inbox/2026/12/Photo.JPG" {
		t.Errorf("cas short hash: %s", got)
	}
	// rename: (1), (2), ...
	if got := run(flat, "inbox/photo.jpg"); got != "inbox/photo (1).jpg" {
		t.Errorf("rename 1: %s", got)
	}
	if got := run(flat, "inbox/photo.jpg", "inbox/photo (1).jpg", "inbox/photo (2).jpg"); got != "inbox/photo (3).jpg" {
		t.Errorf("rename 3: %s", got)
	}
	// all 999 taken: base_<8 hex>.ext from a new UUID
	taken := []string{"inbox/photo.jpg"}
	for i := 1; i <= 999; i++ {
		taken = append(taken, "inbox/photo ("+itoa(i)+").jpg")
	}
	if got := run(flat, taken...); got != "inbox/photo_00000000.jpg" {
		t.Errorf("exhausted: %s", got)
	}
	// uuid mode: free name stays, a taken one gets the suffix, unchecked
	u := flat
	u.Duplicate = repofs.DuplicateUUID
	if got := run(u); got != "inbox/photo.jpg" {
		t.Errorf("uuid free: %s", got)
	}
	if got := run(u, "inbox/photo.jpg", "inbox/photo_00000000.jpg"); got != "inbox/photo_00000000.jpg" {
		t.Errorf("uuid is not checked: %s", got)
	}
	// extension keeps its case; only the last dot splits
	e := flat
	e.OriginalFilename = "my.archive.TAR.GZ"
	if got := run(e, "inbox/my.archive.TAR.GZ"); got != "inbox/my.archive.TAR (1).GZ" {
		t.Errorf("ext: %s", got)
	}
	// bad inputs
	bad := flat
	bad.Strategy = "weird"
	if _, err := repofs.ResolveTarget(bad, fixedExists(), ids); err == nil {
		t.Error("unknown strategy")
	}
	bad = flat
	bad.OriginalFilename = "CON"
	if _, err := repofs.ResolveTarget(bad, fixedExists(), ids); err == nil {
		t.Error("reserved file name")
	}
	boom := errors.New("boom")
	if _, err := repofs.ResolveTarget(flat, func(repofs.Path) (bool, error) { return false, boom }, ids); !errors.Is(err, boom) {
		t.Errorf("exists error: %v", err)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

func TestRestoreCandidate(t *testing.T) {
	o := mustMedia(t, "inbox/2026/photo.jpg")
	want := []string{"inbox/2026/photo.jpg", "inbox/2026/photo (restored).jpg", "inbox/2026/photo (restored 2).jpg", "inbox/2026/photo (restored 3).jpg"}
	for i, w := range want {
		if got, err := repofs.RestoreCandidate(o, i); err != nil || got.String() != w {
			t.Errorf("attempt %d: %v %v", i, got, err)
		}
	}
	if got, _ := repofs.RestoreCandidate(o, 999); got.String() != "inbox/2026/photo (restored 999).jpg" {
		t.Errorf("last attempt: %s", got)
	}
	if _, err := repofs.RestoreCandidate(o, repofs.MaxRestoreAttempts); err == nil {
		t.Error("attempt 1000")
	}
	if _, err := repofs.RestoreCandidate(o, -1); err == nil {
		t.Error("negative attempt")
	}
	if got, _ := repofs.RestoreCandidate(mustMedia(t, "top"), 1); got.String() != "top (restored)" {
		t.Errorf("no extension: %s", got)
	}
	if _, err := repofs.RestoreCandidate(mustPrivate(t, ".lumilio/x"), 0); err == nil {
		t.Error("private path")
	}
}
