package media

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/storage"
)

func code(t *testing.T, err error) problem.Code {
	t.Helper()
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("%v is not a refusal", err)
	}
	return r.Code
}

// Choose is the whole of I-3's decision: the derivative when it is published.
func TestChoose(t *testing.T) {
	if Choose(true) != Web || Choose(false) != Original {
		t.Fatalf("Choose = %q, %q", Choose(true), Choose(false))
	}
}

func TestParseVariant(t *testing.T) {
	for in, want := range map[string]struct {
		v  Variant
		ok bool
	}{"": {Unpinned, true}, "web": {Web, true}, "original": {Original, true}, "hls": {Unpinned, false}, "WEB": {Unpinned, false}} {
		if v, ok := ParseVariant(in); v != want.v || ok != want.ok {
			t.Errorf("ParseVariant(%q) = %q %v", in, v, ok)
		}
	}
}

// The redirect keeps the rest of the query, sorted, and names the last element
// of the path (recorded: `web?mt=token-value&variant=web`).
func TestPinnedLocation(t *testing.T) {
	for _, c := range []struct {
		path, query string
		v           Variant
		want        string
	}{
		{"/api/v1/assets/x/video/web", "", Web, "web?variant=web"},
		{"/api/v1/assets/x/video/web", "mt=token-value", Web, "web?mt=token-value&variant=web"},
		{"/api/v1/assets/x/audio/web", "variant=original&a=1", Web, "web?a=1&variant=web"},
		{"/api/v1/assets/x/audio/web", "mt=a+b%2Fc", Original, "web?mt=a+b%2Fc&variant=original"},
		{"/p/web", "%zz", Original, "web?variant=original"},
	} {
		if got := PinnedLocation(c.path, c.query, c.v); got != c.want {
			t.Errorf("PinnedLocation(%q, %q, %q) = %q, want %q", c.path, c.query, c.v, got, c.want)
		}
	}
}

func get(fs []Field, name string) (string, bool) {
	for _, f := range fs {
		if f.Name == name {
			return f.Value, true
		}
	}
	return "", false
}

func TestHeaders(t *testing.T) {
	o := OriginalHeaders("image/jpeg", `my "photo".jpg`)
	if v, _ := get(o, "Content-Disposition"); v != `inline; filename="my "photo".jpg"` {
		t.Errorf("original disposition = %s", v)
	}
	if v, _ := get(o, "Cache-Control"); v != "private, max-age=86400" {
		t.Errorf("original cache = %s", v)
	}
	w := WebHeaders(WebVideoType)
	if v, _ := get(w, "Cache-Control"); v != "private, max-age=86400" {
		t.Errorf("web cache = %s", v)
	}
	if v, _ := get(WebHeaders("audio/mpeg"), "Cache-Control"); v != "private, max-age=86400" {
		t.Errorf("web audio cache = %s", v)
	}
	if v, _ := get(w, "Accept-Ranges"); v != "bytes" {
		t.Errorf("web accept-ranges = %q", v)
	}
	if _, ok := get(w, "Content-Disposition"); ok {
		t.Error("a web representation has no Content-Disposition")
	}
	a := id.Nth(0xabcdef)
	th := ThumbnailHeaders(a, pipeline.Small, "image/webp", Observed{Seen: true, MtimeNs: 1_700_000_000_999_999_999})
	if v, _ := get(th, "ETag"); v != fmt.Sprintf(`"%s-small-1700000000"`, a.String()[:8]) {
		t.Errorf("etag = %s", v)
	}
	if v, _ := get(th, "Cache-Control"); v != "private, max-age=86400, must-revalidate" {
		t.Errorf("thumbnail cache = %s", v)
	}
	if v, _ := get(th, "Vary"); v != "Accept-Encoding" {
		t.Errorf("vary = %s", v)
	}
	if _, ok := get(ThumbnailHeaders(a, pipeline.Small, "", Observed{}), "Content-Type"); ok {
		t.Error("a thumbnail with no recorded type sets no Content-Type")
	}
}

// The Cache-Control values, pinned (DESIGN 9.5, amendment 571 (c)): the
// owner-checked answers are private to caches, the redirect and the archive
// are not stored, the export is revalidated every time.
func TestCacheControlValues(t *testing.T) {
	for _, c := range []struct{ name, got, want string }{
		{"MediaCache", MediaCache, "private, max-age=86400"},
		{"ThumbnailCache", ThumbnailCache, "private, max-age=86400, must-revalidate"},
		{"NoStore", NoStore, "no-store"},
		{"ExportCache", ExportCache, "private, max-age=0"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
		if strings.Contains(c.got, "public") {
			t.Errorf("%s = %q: an owner-checked answer is never public to caches", c.name, c.got)
		}
	}
	// No header list of an owner-checked answer carries a shared-cache directive.
	a := id.Nth(1)
	for name, fs := range map[string][]Field{
		"original":           OriginalHeaders("image/jpeg", "a.jpg"),
		"web video":          WebHeaders(WebVideoType),
		"web audio":          WebHeaders("audio/mpeg"),
		"thumbnail":          ThumbnailHeaders(a, pipeline.Small, "image/webp", Observed{Seen: true}),
		"thumbnail, no type": ThumbnailHeaders(a, pipeline.Large, "", Observed{}),
	} {
		n := 0
		for _, f := range fs {
			if f.Name == "Cache-Control" {
				n++
				if !strings.HasPrefix(f.Value, "private, ") {
					t.Errorf("%s: Cache-Control = %q", name, f.Value)
				}
			}
		}
		if n != 1 {
			t.Errorf("%s: %d Cache-Control fields, want 1", name, n)
		}
	}
}

func TestObserve(t *testing.T) {
	var o Observed
	if o.Seen {
		t.Fatal("zero Observed is seen")
	}
	Observe(&o, 7, 9)
	if !o.Seen || o.Size != 7 || o.MtimeNs != 9 || o.NotModified {
		t.Fatalf("Observed = %+v", o)
	}
	// The thumbnail's own 304 is an exact match of If-None-Match against the
	// validator of the file as opened, nothing looser (legacy: assetmedia.go:262).
	a := id.Nth(42)
	const mtime = 1_700_000_000_999_999_999
	etag := ThumbnailETag(a, pipeline.Small, mtime)
	for _, c := range []struct {
		name string
		v    Validator
		want bool
	}{
		{"exact", Validator{On: true, Asset: a, Size: pipeline.Small, IfNoneMatch: etag}, true},
		{"off", Validator{Asset: a, Size: pipeline.Small, IfNoneMatch: etag}, false},
		{"weak", Validator{On: true, Asset: a, Size: pipeline.Small, IfNoneMatch: "W/" + etag}, false},
		{"listed", Validator{On: true, Asset: a, Size: pipeline.Small, IfNoneMatch: `"x", ` + etag}, false},
		{"another size", Validator{On: true, Asset: a, Size: pipeline.Large, IfNoneMatch: etag}, false},
		{"none", Validator{On: true, Asset: a, Size: pipeline.Small}, false},
	} {
		ObserveFor(&o, 1, mtime, c.v)
		if o.NotModified != c.want {
			t.Errorf("%s: NotModified = %v", c.name, o.NotModified)
		}
	}
	if got := ModTime(1_500_000_000); !got.Equal(time.Unix(1, 500_000_000)) {
		t.Errorf("ModTime = %v", got)
	}
}

func TestAudioContentType(t *testing.T) {
	ext := func(e string) string {
		if e == ".mp3" {
			return "audio/mpeg"
		}
		return ""
	}
	for _, c := range []struct{ mime, name, want string }{
		{"audio/flac", "track.mp3", "audio/flac"},
		{"", "track.mp3", "audio/mpeg"},
		{" ", "track.unknown", "application/octet-stream"},
		{"", "noext", "application/octet-stream"},
	} {
		if got := AudioContentType(c.mime, c.name, ext); got != c.want {
			t.Errorf("AudioContentType(%q, %q) = %q, want %q", c.mime, c.name, got, c.want)
		}
	}
	if got := AudioContentType("", "x.mp3", nil); got != "application/octet-stream" {
		t.Errorf("with no lookup = %q", got)
	}
}

// Admit and Permit, cell by cell: who asks (session, token, nobody) against
// whose Asset it is (legacy ownerAccess: 401 for nobody, 403 for another user).
func TestAccessCells(t *testing.T) {
	const owned, other, admin = owner.UserID(1), owner.UserID(2), owner.UserID(9)
	type who struct {
		name   string
		caller asset.Caller
		token  string
	}
	askers := []who{
		{"owner session", asset.Caller{Signed: true, User: owned}, ""},
		{"other session", asset.Caller{Signed: true, User: other}, ""},
		{"admin session", asset.Caller{Signed: true, User: admin, Admin: true}, ""},
		{"session beats token", asset.Caller{Signed: true, User: other}, "tok"},
		{"token only", asset.Caller{}, "tok"},
		{"padded token", asset.Caller{}, "  tok\n"},
		{"blank token", asset.Caller{}, "   "},
		{"nobody", asset.Caller{}, ""},
	}
	type want struct {
		admitted, session bool
		token             string
		permit            problem.Code
	}
	cells := map[string]want{
		"owner session":       {true, true, "", ""},
		"other session":       {true, true, "", problem.AboutForbidden},
		"admin session":       {true, true, "", ""},
		"session beats token": {true, true, "", problem.AboutForbidden},
		"token only":          {true, false, "tok", ""},
		"padded token":        {true, false, "tok", ""},
		"blank token":         {false, false, "", ""},
		"nobody":              {false, false, "", ""},
	}
	for _, a := range askers {
		w := cells[a.name]
		adm, err := Admit(a.caller, a.token)
		if (err == nil) != w.admitted {
			t.Errorf("%s: Admit err = %v", a.name, err)
			continue
		}
		if err != nil {
			if c := code(t, err); c != problem.AboutUnauthorized {
				t.Errorf("%s: Admit refused with %s", a.name, c)
			}
			continue
		}
		if adm.Session != w.session || adm.Token != w.token {
			t.Errorf("%s: Admission = %+v", a.name, adm)
		}
		if !adm.Session {
			continue
		}
		perr := Permit(owned, adm.Subject)
		if w.permit == "" && perr != nil || w.permit != "" && (perr == nil || code(t, perr) != w.permit) {
			t.Errorf("%s: Permit = %v, want %q", a.name, perr, w.permit)
		}
	}
	// The holder of a token is permitted by the same function.
	for _, c := range []struct {
		s    Subject
		want problem.Code
	}{{Subject{User: owned}, ""}, {Subject{User: other}, problem.AboutForbidden}, {Subject{User: other, Admin: true}, ""}} {
		err := Permit(owned, c.s)
		if c.want == "" && err != nil || c.want != "" && (err == nil || code(t, err) != c.want) {
			t.Errorf("Permit(%+v) = %v", c.s, err)
		}
	}
	if c := code(t, InvalidToken(nil)); c != problem.AboutUnauthorized {
		t.Errorf("InvalidToken = %s", c)
	}
	if !strings.Contains(ErrNoTokenCheck.Error(), "unavailable") {
		t.Error("ErrNoTokenCheck text")
	}
}

// Availability, cell by cell: copies against the lifecycle state. Offline wins
// over trashed and missing; an Asset with no entry is never offline.
func TestAvailabilityCells(t *testing.T) {
	act, off, ident, maint := storage.ReachActive, storage.ReachOffline, storage.ReachIdentityError, storage.ReachMaintenance
	for _, c := range []struct {
		name   string
		state  asset.LifecycleState
		copies []storage.ReachState
		want   problem.Code
	}{
		{"active one active copy", asset.LifecycleActive, []storage.ReachState{act}, ""},
		{"active no copies", asset.LifecycleActive, nil, ""},
		{"active all offline", asset.LifecycleActive, []storage.ReachState{off, ident}, problem.AssetOffline},
		{"active one reachable of two", asset.LifecycleActive, []storage.ReachState{off, act}, ""},
		{"active in maintenance", asset.LifecycleActive, []storage.ReachState{maint}, problem.AssetOffline},
		{"trashed reachable", asset.LifecycleTrashed, []storage.ReachState{act}, problem.AssetTrashed},
		{"trashed no copies", asset.LifecycleTrashed, nil, problem.AssetTrashed},
		{"trashed offline", asset.LifecycleTrashed, []storage.ReachState{off}, problem.AssetOffline},
		{"missing reachable", asset.LifecycleMissing, []storage.ReachState{act}, problem.AssetMissing},
		{"missing no copies", asset.LifecycleMissing, nil, problem.AssetMissing},
		{"missing offline", asset.LifecycleMissing, []storage.ReachState{off}, problem.AssetOffline},
	} {
		err := Availability(AvailabilityFacts{Lifecycle: c.state, Copies: c.copies})
		if c.want == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err == nil || code(t, err) != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}
}

func TestExportFormatsAreClosed(t *testing.T) {
	for name, want := range map[string]string{"jpeg": "image/jpeg", "JPG": "image/jpeg", " webp ": "image/webp", "png": "image/png", "avif": "image/avif"} {
		f, ok := FormatOf(name)
		if !ok || f.MIME != want {
			t.Errorf("FormatOf(%q) = %+v %v", name, f, ok)
		}
		if VerifyExport(f.MIME) != nil {
			t.Errorf("VerifyExport(%q)", f.MIME)
		}
	}
	for _, name := range []string{"", "gif", "tiff", "jpe", "jp g"} {
		if _, ok := FormatOf(name); ok {
			t.Errorf("FormatOf(%q) is a format", name)
		}
	}
	for _, mime := range []string{"", "image/gif", "text/html", "video/mp4", "IMAGE/JPEG"} {
		if VerifyExport(mime) == nil {
			t.Errorf("VerifyExport(%q) passed", mime)
		}
	}
	if _, err := ParseExport("gif", 0, 0, 0, ""); !errors.Is(err, ErrExportFormat) {
		t.Errorf("gif: %v", err)
	}
}

// The clamps of the export parameters, over the recorded cases and a sweep.
func TestParseExportClamps(t *testing.T) {
	for _, c := range []struct {
		q, w, h    int64
		wq, ww, wh int
	}{
		{0, 0, 0, 0, 0, 0},
		{10, 320, 120, 10, 320, 120},
		{500, 99999, 99999, 100, 60000, 60000},
		{-5, -10, -1, 1, 0, 0},
		{100, 60000, 0, 100, 60000, 0},
		{1, 1, 1, 1, 1, 1},
	} {
		r, err := ParseExport("jpeg", c.q, c.w, c.h, "")
		if err != nil || r.Quality != c.wq || r.MaxWidth != c.ww || r.MaxHeight != c.wh {
			t.Errorf("ParseExport(%d,%d,%d) = %+v %v", c.q, c.w, c.h, r, err)
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		q, w, h := rng.Int64N(400)-150, rng.Int64N(200000)-50000, rng.Int64N(200000)-50000
		r, err := ParseExport("png", q, w, h, "")
		if err != nil {
			t.Fatal(err)
		}
		if (q == 0) != (r.Quality == 0) || r.Quality < 0 || r.Quality > 100 || r.MaxWidth < 0 || r.MaxWidth > 60000 || r.MaxHeight < 0 || r.MaxHeight > 60000 {
			t.Fatalf("ParseExport(%d,%d,%d) = %+v", q, w, h, r)
		}
		if q >= 1 && q <= 100 && r.Quality != int(q) {
			t.Fatalf("a quality in range changed: %d -> %d", q, r.Quality)
		}
	}
}

// The names of the recorded export cases.
func TestExportName(t *testing.T) {
	for _, c := range []struct{ original, requested, ext, want, disposition string }{
		{"photo-a.jpg", "", "jpg", "photo-a.jpg", `attachment; filename="photo-a.jpg"`},
		{"photo-a.jpg", "", "webp", "photo-a.webp", `attachment; filename="photo-a.webp"`},
		{"photo-a.jpg", "Paris at night", "png", "Paris at night.png", `attachment; filename="Paris at night.png"`},
		{"photo-a.jpg", `say "hi"`, "png", `say "hi".png`, `attachment; filename="say \"hi\".png"`},
		{"photo-a.jpg", "   ", "png", "photo-a.png", `attachment; filename="photo-a.png"`},
		{"photo-a.jpg", "../../etc/passwd", "png", "../../etc/passwd.png", `attachment; filename="../../etc/passwd.png"`},
		{"photo-a.jpg", "été", "png", "été.png", `attachment; filename="été.png"`},
		{".jpg", "", "png", "export.png", `attachment; filename="export.png"`},
		{"", "", "png", "export.png", `attachment; filename="export.png"`},
		{"a.b.c", "", "jpg", "a.b.jpg", `attachment; filename="a.b.jpg"`},
	} {
		got := ExportName(c.original, c.requested, c.ext)
		if got != c.want || ExportDisposition(got) != c.disposition {
			t.Errorf("ExportName(%q, %q, %q) = %q (%s)", c.original, c.requested, c.ext, got, ExportDisposition(got))
		}
	}
}

func TestArchiveNames(t *testing.T) {
	seen := ArchiveNames{}
	for i, want := range []string{"IMG_0001.jpg", "IMG_0001 (2).jpg", "IMG_0001 (3).jpg"} {
		if got := seen.Unique("IMG_0001.jpg"); got != want {
			t.Errorf("%d: %q, want %q", i, got, want)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"../", "asset"}, {"", "asset (2)"}, {"  ", "asset (3)"}, {"dir/sub/x.png", "x.png"}, {"/", "asset (4)"},
		{".hidden", ".hidden"}, {".hidden", "asset (2).hidden"}, {"a/../b.txt", "b.txt"},
	} {
		if got := seen.Unique(c.in); got != c.want {
			t.Errorf("Unique(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// Property: whatever names come in, an archive's entry names are distinct and
// are never empty or a path.
func TestArchiveNamesAreDistinctAndSafe(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	alphabet := []string{"a", "b", ".", "/", " ", "..", ".txt", "(2)", "é", "x.y"}
	for range 300 {
		seen := ArchiveNames{}
		var got []string
		for range rng.IntN(40) + 1 {
			var in strings.Builder
			for range rng.IntN(6) {
				in.WriteString(alphabet[rng.IntN(len(alphabet))])
			}
			name := seen.Unique(in.String())
			if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
				t.Fatalf("Unique(%q) = %q", in.String(), name)
			}
			got = append(got, name)
		}
		sorted := slices.Clone(got)
		slices.Sort(sorted)
		if len(slices.Compact(sorted)) != len(got) {
			t.Fatalf("repeated names in %q", got)
		}
	}
}

func TestArchiveFilename(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if got := ArchiveFilename(at); got != "lumilio-assets-20260304-050607.zip" {
		t.Errorf("filename = %s", got)
	}
	if got := ArchiveDisposition(at); got != `attachment; filename="lumilio-assets-20260304-050607.zip"` {
		t.Errorf("disposition = %s", got)
	}
}
