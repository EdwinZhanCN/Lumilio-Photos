package ops_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestTargetsReadNoDisk(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.Targets(nil, w.dl())
	if err != nil || len(got) != 2 {
		t.Fatalf("targets %v %v", got, err)
	}
	for _, tg := range got {
		if !tg.Read.Allowed || !tg.Upload.Allowed {
			t.Errorf("%s: read %v upload %v on an active Repository with unknown facts", tg.Name, tg.Read, tg.Upload)
		}
	}
	if err := os.RemoveAll(w.oneDir); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	got, _ = w.svc.Targets(nil, w.dl())
	for _, tg := range got {
		if tg.ID == w.one && (tg.Read.Allowed || tg.Upload.Allowed) {
			t.Errorf("an offline Repository admits: %+v", tg)
		}
	}
}

func TestViewCarriesPoliciesAndCounts(t *testing.T) {
	w := newWorld(t)
	v, err := w.svc.View(nil, w.dl())
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if len(v.Locations) != 1 || len(v.Repositories) != 2 {
		t.Fatalf("view has %d locations and %d repositories", len(v.Locations), len(v.Repositories))
	}
	l := v.Locations[0]
	if l.Impact.CanRemove || l.Impact.BlockingReason != "default_storage_location" || l.Impact.RepositoryCount != 2 {
		t.Errorf("default location impact %+v", l.Impact)
	}
	// The Location's folder is on the same filesystem as its Repositories': one
	// pool, when grouping can be proved here at all.
	if l.Impact.Location.Path != w.root || l.GroupID == "" {
		t.Errorf("default location folder %q in pool %q", l.Impact.Location.Path, l.GroupID)
	}
	for _, g := range v.Groups {
		if g.ID == l.GroupID && g.GroupingKnown && v.Repositories[0].GroupID != g.ID {
			t.Errorf("the Location is in pool %q, its Repository in %q", l.GroupID, v.Repositories[0].GroupID)
		}
	}
	for _, rv := range v.Repositories {
		if rv.LastScanAt != nil {
			t.Errorf("%s: last scan %v with no scan", rv.Repository.Name, rv.LastScanAt)
		}
		allowed := 0
		for _, vd := range rv.Policy.Verdicts {
			if vd.Allowed() {
				allowed++
			}
		}
		if rv.Repository.ID == w.primary && allowed != 1 {
			t.Errorf("the primary admits %d actions, want verify only", allowed)
		}
		if rv.Repository.ID == w.one && allowed != 3 {
			t.Errorf("a regular active Repository admits %d actions, want verify, rename, detach", allowed)
		}
		if rv.Verification != nil || rv.Counts.Assets != 0 {
			t.Errorf("%s: verification %v counts %+v", rv.Repository.Name, rv.Verification, rv.Counts)
		}
	}
	if v.ObservedAt.IsZero() {
		t.Error("no observation time")
	}
}

// A scan that never started read nothing, so it is no last scan.
func TestScannedAt(t *testing.T) {
	queued, started, finished := time.Unix(10, 0), time.Unix(20, 0), time.Unix(30, 0)
	for _, c := range []struct {
		name string
		scan scan.Scan
		want *time.Time
	}{
		{"queued", scan.Scan{CreatedAt: queued}, nil},
		{"cancelled while queued", scan.Scan{CreatedAt: queued, FinishedAt: &finished}, nil},
		{"running", scan.Scan{CreatedAt: queued, StartedAt: &started}, &started},
		{"finished", scan.Scan{CreatedAt: queued, StartedAt: &started, FinishedAt: &finished}, &finished},
	} {
		if got := ops.ScannedAt(c.scan); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestViewCarriesTheLastScan(t *testing.T) {
	w := newWorld(t)
	if _, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(w.one, scan.Request{Trigger: scan.TriggerManual, RequestedBy: "test"})); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Begin(w.one)); err != nil {
		t.Fatal(err)
	}
	v, err := w.svc.View(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	for _, rv := range v.Repositories {
		if got := rv.LastScanAt != nil; got != (rv.Repository.ID == w.one) {
			t.Errorf("%s: last scan %v", rv.Repository.Name, rv.LastScanAt)
		}
	}
}

// The folder of a Location that is not reachable is not measured.
func TestViewMeasuresNoUnreachableLocation(t *testing.T) {
	w := newWorld(t)
	lid, gone := id.Nth(3002), filepath.Join(tempDir(t), "gone")
	if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.AddExternal(storagestore.NewLocation{ID: lid, Name: "Gone", Path: gone})); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	v, err := w.svc.View(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range v.Locations {
		if active := l.Impact.Location.Status == storage.LocationStatusActive; active != (l.Impact.Location.ID != lid) || active != (l.GroupID != "") {
			t.Errorf("%s is %s in pool %q", l.Impact.Location.Name, l.Impact.Location.Status, l.GroupID)
		}
	}
}

func TestDetachLocation(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.DetachLocation(w.dl(), req("l0"), w.loc); !errors.Is(err, storage.ErrStorageLocationNotRemovable) {
		t.Fatalf("the default: %v", err)
	}
	if err := w.svc.DetachLocation(w.dl(), req("l1"), id.Nth(404)); !errors.Is(err, storage.ErrStorageLocationNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	ext := filepath.Join(tempDir(t), "archive")
	if err := os.Mkdir(ext, 0o755); err != nil {
		t.Fatal(err)
	}
	lid := id.Nth(3001)
	if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.AddExternal(storagestore.NewLocation{ID: lid, Name: "Archive", Path: ext})); err != nil {
		t.Fatal(err)
	}
	imp, err := w.svc.LocationDetachImpact(nil, w.dl(), lid)
	if err != nil || !imp.CanRemove || !imp.FilesPreserved {
		t.Fatalf("impact %+v %v", imp, err)
	}
	if err := w.svc.DetachLocation(w.dl(), req("l2"), lid); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if f, err := catalogtest.Read(t, w.d, storagestore.Locations{}.ByID(lid)); err != nil || f.Found {
		t.Fatalf("the row stays: %v", err)
	}
	if _, err := os.Stat(ext); err != nil {
		t.Fatalf("the folder was touched: %v", err)
	}
}

func TestRepositoryDetachImpact(t *testing.T) {
	w := newWorld(t)
	imp, err := w.svc.RepositoryDetachImpact(nil, w.dl(), w.one)
	if err != nil {
		t.Fatalf("impact: %v", err)
	}
	if imp.Assets != 0 || !imp.PrivateStateFound || imp.AlbumCount != 0 {
		t.Fatalf("impact %+v", imp)
	}
	if _, err := w.svc.RepositoryDetachImpact(nil, w.dl(), id.Nth(9)); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestCandidates(t *testing.T) {
	w := newWorld(t)
	for _, d := range []string{"empty", "Full"} {
		if err := os.Mkdir(filepath.Join(w.root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(w.root, "Full", "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An existing, unregistered Repository and a directory with a broken marker.
	free := filepath.Join(w.root, "free")
	if err := os.Mkdir(free, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.Init(free); err != nil {
		t.Fatal(err)
	}
	m, _ := repofs.NewRepoMarker(id.Nth(7777), "Free", epoch, "", "")
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(free, m, id.ID{}); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(w.root, "broken")
	if err := os.Mkdir(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, repofs.RepoMarkerName), []byte(":::not yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A file at the root is no candidate; the root marker is not one either.
	if err := os.WriteFile(filepath.Join(w.root, "stray.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := w.svc.Candidates(nil, w.dl())
	if err != nil {
		t.Fatalf("candidates: %v", err)
	}
	by := map[string]ops.Candidate{}
	var names []string
	for _, c := range got {
		by[c.DirectoryName] = c
		names = append(names, c.DirectoryName)
	}
	if strings.Join(names, ",") != "broken,empty,free,Full,one,primary" {
		t.Fatalf("names, sorted without case: %v", names)
	}
	check := func(name string, class storage.CandidateClass, open bool) {
		t.Helper()
		if c := by[name]; c.Class != class || c.CanOpen != open {
			t.Errorf("%s: %s open=%v, want %s open=%v", name, c.Class, c.CanOpen, class, open)
		}
	}
	check("one", storage.CandidateRegisteredRepository, false)
	check("free", storage.CandidateExistingRepository, true)
	check("broken", storage.CandidateMarkerInvalid, false)
	check("Full", storage.CandidateNonemptyUnmarked, false)
	if c := by["empty"]; c.Class != storage.CandidateEmptyWritable {
		t.Errorf("empty: %s", c.Class)
	}
	if c := by["free"]; c.RepositoryID != id.Nth(7777).String() || c.Name != "Free" {
		t.Errorf("free: %+v", c)
	}
}

func TestDiagnosticsRedactionKeepsNoPath(t *testing.T) {
	w := newWorld(t)
	plain, err := w.svc.Diagnostics(nil, w.dl(), false)
	if err != nil || len(plain) != 3 {
		t.Fatalf("diagnostics %d %v", len(plain), err)
	}
	if !strings.HasPrefix(plain[1].Path, w.root) && !strings.HasPrefix(plain[0].Path, w.root) {
		t.Errorf("paths %q %q", plain[0].Path, plain[1].Path)
	}
	red, err := w.svc.Diagnostics(nil, w.dl(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range red {
		if strings.Contains(d.Path, w.root) || strings.Contains(d.CanonicalPath, w.root) || !strings.HasPrefix(d.Path, "<redacted:") {
			t.Errorf("redacted %q / %q", d.Path, d.CanonicalPath)
		}
	}
}

func TestRedactDetails(t *testing.T) {
	got := string(ops.RedactDetails([]byte(`{"journal_phase":"completed","outcome":{"path":"/home/me/pics","n":2},"list":["C:\\x","plain"]}`)))
	var v struct {
		Outcome struct {
			Path string
			N    int
		}
		List []string
	}
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("redacted details are not JSON: %v", err)
	}
	if !strings.HasPrefix(v.Outcome.Path, "<redacted:") || v.Outcome.N != 2 || len(v.List) != 2 || !strings.HasPrefix(v.List[0], "<redacted:") || v.List[1] != "plain" {
		t.Errorf("redacted details: %s", got)
	}
	if got := string(ops.RedactDetails([]byte(`not json`))); got != `{"redacted":true}` {
		t.Errorf("non-json details: %s", got)
	}
	if ops.RedactPath("") != "" || ops.RedactPath(" /a ") != ops.RedactPath("/a") || ops.RedactPath("/a") == ops.RedactPath("/b") {
		t.Error("RedactPath is not a stable digest")
	}
}

func TestAuditListsNewestFirst(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.Rename(w.dl(), req("a1"), w.one, "Two"); err != nil {
		t.Fatal(err)
	}
	got, err := w.svc.Audit(nil, w.dl(), storagestore.Filter{TargetType: "repository", TargetID: w.one.String()})
	if err != nil || len(got) != 1 || got[0].Action != storage.KindRenameRepository || got[0].Result != storage.AuditResultSucceeded {
		t.Fatalf("audit %+v %v", got, err)
	}
	if _, err := w.svc.Audit(nil, w.dl(), storagestore.Filter{TargetType: "repository"}); !errors.Is(err, storagestore.ErrFilter) {
		t.Fatalf("half a filter: %v", err)
	}
}
