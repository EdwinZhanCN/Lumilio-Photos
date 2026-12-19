package ops_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
)

// addUser makes the one user that is the Host Owner.
func (w *world) addUser() {
	w.t.Helper()
	if _, err := catalogtest.Write(w.t, w.d, authstore.Users{}.Register(authstore.Registration{Username: "root", PasswordHash: "x", UserHandle: []byte{1}})); err != nil {
		w.t.Fatal(err)
	}
}

const studioHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func studioJSON(asset id.ID, hash string, size int64, source string) string {
	rec := map[string]any{"version": 1, "asset_id": asset.String(), "rating": 4,
		"source": map[string]any{"storage_path": source, "file_size": size, "hash": hash}}
	b, _ := json.MarshalIndent(rec, "", "  ")
	return string(b)
}

func (w *world) writeAt(dir, rel, data string) {
	w.t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) exists(dir, rel string) bool {
	_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil
}

func studioRel(asset id.ID) string {
	p, _ := repofs.StudioPath(asset)
	return p.String()
}

// withPrivateState is an unregistered Repository with the private state of an
// earlier registration: a Studio record and a staged upload.
func (w *world) withPrivateState(dir string, rid, oldAsset id.ID) {
	w.looseTree(dir, rid, "Archive")
	w.writeAt(dir, studioRel(oldAsset), studioJSON(oldAsset, studioHash, 10, "2026/a.jpg"))
	w.writeAt(dir, ".lumilio/work/uploads/"+id.Nth(5001).String()+"/upload.part", "partial")
}

func TestOpenCandidatePreservesPrivateStateAndRegisters(t *testing.T) {
	w := newWorld(t)
	w.addUser()
	dir := filepath.Join(w.root, "archive")
	rid, old := id.Nth(4001), id.Nth(4002)
	w.withPrivateState(dir, rid, old)
	w.writeAt(dir, "2026/a.jpg", "media")

	got, err := w.svc.OpenCandidate(w.dl(), req("open-1"), "archive", ops.Consent{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got.Repository.ID != rid || got.Repository.Path != dir || got.Repository.Name != "Archive" || got.Repository.Role != storage.RoleRegular ||
		got.Receipt.Kind != storage.KindOpenRepository || got.Receipt.Status != "completed" {
		t.Fatalf("answer %+v", got)
	}
	if got.Repository.DefaultOwner == nil || *got.Repository.DefaultOwner != 1 {
		t.Fatalf("owner %v", got.Repository.DefaultOwner)
	}
	if !w.exists(dir, "2026/a.jpg") || w.fs.Lifecycle.ReadRepoMarker(dir).State != repofs.MarkerValid {
		t.Fatal("original media and the marker are never moved")
	}
	inv, err := w.svc.Inventory(w.dl(), rid)
	if err != nil {
		t.Fatalf("inventory: %v", err)
	}
	if len(inv.Receipts) != 1 || inv.Receipts[0].Event != repofs.EventOpen || inv.Receipts[0].SourceRepositoryID != rid.String() {
		t.Fatalf("receipts %+v", inv.Receipts)
	}
	var studio, staging *ops.RecoveryItem
	for i := range inv.Items {
		if inv.Items[i].Class == repofs.ClassItemStudio {
			studio = &inv.Items[i]
		}
		if inv.Items[i].Class == repofs.ClassItemStaging {
			staging = &inv.Items[i]
		}
	}
	if studio == nil || studio.Disposition != repofs.DispPreserved || !studio.Present || len(studio.Actions) != 2 {
		t.Fatalf("studio item %+v", studio)
	}
	if staging == nil || staging.Disposition != repofs.DispMoved || !staging.Present {
		t.Fatalf("staging item %+v", staging)
	}
	if w.exists(dir, ".lumilio/work/uploads/"+id.Nth(5001).String()+"/upload.part") {
		t.Fatal("uncommitted staging stayed in the work tree")
	}
	if len(w.audit("open_repository", "succeeded")) != 1 {
		t.Fatalf("audit %v", w.audit("", ""))
	}
	// A retry of the same key is the same receipt.
	again, err := w.svc.OpenCandidate(w.dl(), req("open-1"), "archive", ops.Consent{})
	if err != nil || !again.Receipt.Replayed {
		t.Fatalf("replay %+v %v", again, err)
	}
}

func TestOpenCandidateRefusals(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.OpenCandidate(w.dl(), req("o1"), "nothing", ops.Consent{}); !errors.Is(err, ops.ErrNoHostOwner) {
		t.Errorf("no Host Owner: %v", err)
	}
	w.addUser()
	if _, err := w.svc.OpenCandidate(w.dl(), req("o2"), "bad/dir", ops.Consent{}); !errors.Is(err, ops.ErrInvalidDirectory) {
		t.Errorf("directory: %v", err)
	}
	w.writeAt(filepath.Join(w.root, "plain"), "note.txt", "not a repository")
	if _, err := w.svc.OpenCandidate(w.dl(), req("o3"), "plain", ops.Consent{}); !errors.Is(err, ops.ErrRepositoryMarkerInvalid) {
		t.Errorf("no marker: %v", err)
	}
	// A registered path cannot be opened again.
	if _, err := w.svc.OpenCandidate(w.dl(), req("o4"), "one", ops.Consent{}); !errors.Is(err, storage.ErrRepositoryExistsAtPath) {
		t.Errorf("registered path: %v", err)
	}
	// An identity registered elsewhere is a conflict with the Web's choices.
	w.copyTree(w.oneDir, filepath.Join(w.root, "one-copy"))
	var rc *ops.RepositoryConflict
	if _, err := w.svc.OpenCandidate(w.dl(), req("o5"), "one-copy", ops.Consent{}); !errors.As(err, &rc) || rc.RepositoryID != w.one.String() {
		t.Errorf("identity conflict: %v", err)
	}
	if w.incomplete() != 0 {
		t.Errorf("%d journals left running", w.incomplete())
	}
	// A refused open changed no file: the copy keeps its private state.
	if rd := w.fs.Lifecycle.ReadRepoMarker(filepath.Join(w.root, "one-copy")); rd.Marker.ID() != w.one {
		t.Errorf("the marker of a refused open changed: %+v", rd)
	}
}

// A marker copied beside nothing is no repository: the tree it needs is not
// there, so the candidate is invalid, offers no resolution and cannot be opened
// (legacy: validateRepository needs .lumilio and inbox/ to be readable).
func TestMarkerWithoutATreeIsInvalid(t *testing.T) {
	w := newWorld(t)
	w.addUser()
	dir := filepath.Join(w.root, "marker-only")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rd := w.fs.Lifecycle.ReadRepoMarker(w.oneDir)
	if rd.State != repofs.MarkerValid {
		t.Fatalf("marker of one: %v", rd.State)
	}
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(dir, rd.Marker, id.ID{}); err != nil {
		t.Fatal(err)
	}
	got, err := w.svc.Candidates(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, c := range got {
		if c.DirectoryName == "marker-only" {
			found = true
			if c.Class != storage.CandidateMarkerInvalid || len(c.Resolutions) != 0 || c.CanOpen {
				t.Errorf("candidate = %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("marker-only is not listed")
	}
	var rc *ops.RepositoryConflict
	_, err = w.svc.OpenCandidate(w.dl(), req("o-tree"), "marker-only", ops.Consent{})
	if err == nil || errors.As(err, &rc) {
		t.Errorf("open = %v, want a plain refusal", err)
	}
	// A directory that is not there cannot give the runtime lock the open needs.
	if _, err := w.svc.OpenCandidate(w.dl(), req("o-gone"), "nonexistent", ops.Consent{}); !errors.Is(err, ops.ErrOwnershipUnavailable) {
		t.Errorf("open of nothing = %v", err)
	}
}

func TestResolveCandidateAddSeparateMintsANewIdentity(t *testing.T) {
	w := newWorld(t)
	w.addUser()
	copyDir := filepath.Join(w.root, "one-copy")
	w.copyTree(w.oneDir, copyDir)
	got, err := w.svc.ResolveCandidate(w.dl(), req("cp-1"), "one-copy", "add_separate", ops.Consent{})
	if err != nil {
		t.Fatalf("add_separate: %v", err)
	}
	if got.Repository.ID == w.one || got.Repository.Path != copyDir || got.Receipt.Kind != storage.KindRegisterRepositoryCopy || got.Receipt.Status != "completed" {
		t.Fatalf("answer %+v", got)
	}
	if rd := w.fs.Lifecycle.ReadRepoMarker(copyDir); rd.State != repofs.MarkerValid || rd.Marker.ID() != got.Repository.ID {
		t.Fatalf("the marker names %v, want the new identity", rd.Marker.ID())
	}
	if w.repo(w.one).Path != w.oneDir {
		t.Fatal("the original registration changed")
	}
	// The primary's copy cannot be registered.
	primCopy := filepath.Join(w.root, "primary-copy")
	w.copyTree(filepath.Join(w.root, "primary"), primCopy)
	if _, err := w.svc.ResolveCandidate(w.dl(), req("cp-2"), "primary-copy", "add_separate", ops.Consent{}); !errors.Is(err, storage.ErrPathNotAllowed) {
		t.Errorf("a copy of the primary: %v", err)
	}
	if rd := w.fs.Lifecycle.ReadRepoMarker(primCopy); rd.Marker.ID() != w.primary {
		t.Error("the refused copy's marker changed")
	}
	if _, err := w.svc.ResolveCandidate(w.dl(), req("cp-3"), "one-copy", "nonsense", ops.Consent{}); !errors.Is(err, ops.ErrResolution) {
		t.Errorf("resolution: %v", err)
	}
}

func TestResolveCandidateUpdateLocationIsAReconnect(t *testing.T) {
	w := newWorld(t)
	w.addUser()
	moved := filepath.Join(w.root, "moved")
	if err := os.Rename(w.oneDir, moved); err != nil {
		t.Fatal(err)
	}
	// Online or not, the registered path decides: the row still says active, and
	// the proof of the registered path (gone) admits it.
	got, err := w.svc.ResolveCandidate(w.dl(), req("ul-1"), "moved", "update_location", ops.Consent{})
	if err != nil {
		t.Fatalf("update_location: %v", err)
	}
	if got.Repository.ID != w.one || got.Repository.Path != moved || got.Receipt.Kind != storage.KindReconnectRepository {
		t.Fatalf("answer %+v", got)
	}
	// A second candidate with the same identity while the original is online is
	// refused: nothing to reconnect.
	w.copyTree(moved, filepath.Join(w.root, "again"))
	if _, err := w.svc.ResolveCandidate(w.dl(), req("ul-2"), "again", "update_location", ops.Consent{}); !errors.Is(err, policy.ErrOriginalOnline) {
		t.Errorf("online original: %v", err)
	}
	// An unregistered identity cannot be resolved.
	w.looseTree(filepath.Join(w.root, "stranger"), id.Nth(4100), "Stranger")
	if _, err := w.svc.ResolveCandidate(w.dl(), req("ul-3"), "stranger", "update_location", ops.Consent{}); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Errorf("unregistered identity: %v", err)
	}
}

func TestRecoveryOfAnInterruptedCreateAndOpen(t *testing.T) {
	// A create whose catalog write never committed: the journal row stays
	// running, the tree carries the new marker. Recovery rolls it back.
	w := newWorld(t)
	w.cat.writes = 0
	// Fail the catalog create (the last write of a create before completion).
	w.cat.failWrite = func(n int) error {
		if n >= 4 {
			return errors.New("the process died")
		}
		return nil
	}
	_, err := w.create("die", "Dead", "dead", ops.Consent{})
	w.cat.failWrite = nil
	if err == nil {
		t.Fatal("the withdrawn writes did not fail the command")
	}
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if w.incomplete() != 0 {
		t.Fatalf("%d rows left running after recovery", w.incomplete())
	}
	if rd := w.fs.Lifecycle.ReadRepoMarker(filepath.Join(w.root, "dead")); rd.State == repofs.MarkerValid {
		t.Fatal("a rolled-back create left its marker")
	}
}

// studioWorld is a world whose Studio reads are scripted: the scan, the content
// and the live entries come from the test.
type studioCatalog struct {
	*testCatalog
	scan    scan.Scan
	pending bool
	content []assetstore.Entry
	live    map[string]assetstore.Entry
}

func (c *studioCatalog) LatestScan(*catalog.Reader, wait.Deadline, id.ID) (scan.Scan, error) {
	return c.scan, nil
}
func (c *studioCatalog) PendingHash(*catalog.Reader, wait.Deadline, id.ID) (bool, error) {
	return c.pending, nil
}
func (c *studioCatalog) PresentByContent(_ *catalog.Reader, _ wait.Deadline, _ id.ID, hash string, size int64) ([]assetstore.Entry, error) {
	if hash != studioHash || size != 10 {
		return nil, nil
	}
	return c.content, nil
}
func (c *studioCatalog) LiveEntryByKey(_ *catalog.Reader, _ wait.Deadline, _ id.ID, key string) (assetstore.Entry, bool, error) {
	e, ok := c.live[key]
	return e, ok, nil
}

type studioFixture struct {
	*world
	svc *ops.Service
	cat *studioCatalog
	rid id.ID
	dir string
	old id.ID
}

func newStudioFixture(t *testing.T) *studioFixture {
	t.Helper()
	w := newWorld(t)
	w.addUser()
	f := &studioFixture{world: w, rid: id.Nth(4001), old: id.Nth(4002), dir: filepath.Join(w.root, "archive")}
	w.withPrivateState(f.dir, f.rid, f.old)
	if _, err := w.svc.OpenCandidate(w.dl(), req("open"), "archive", ops.Consent{}); err != nil {
		t.Fatalf("open: %v", err)
	}
	f.cat = &studioCatalog{testCatalog: w.cat, live: map[string]assetstore.Entry{}}
	f.svc = ops.New(ops.Config{
		Catalog: f.cat, Clock: w.clk, IDs: &id.Sequence{}, Coordinator: w.coord, Lifecycle: w.fs.Lifecycle,
		DefaultPath: w.root, Host: "test-host", Scan: w.scanFS, Reads: w.reads, TokenKey: bytes.Repeat([]byte{7}, 32),
	})
	return f
}

func (f *studioFixture) prove(t *testing.T) {
	t.Helper()
	fin := epoch.Add(time.Hour)
	f.cat.scan = scan.Scan{ID: id.Nth(9000), Repository: f.rid, State: scan.ScanCompleted, FinishedAt: &fin}
	f.clk.Advance(time.Minute)
}

func (f *studioFixture) item(t *testing.T) repofs.RecoveryItem {
	t.Helper()
	rd, err := f.svc.Inventory(f.dl(), f.rid)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range rd.Items {
		if it.Class == repofs.ClassItemStudio {
			return it.RecoveryItem
		}
	}
	t.Fatal("no Studio item")
	return repofs.RecoveryItem{}
}

func TestReassociateStudioWaitsUntilTheContentIsProven(t *testing.T) {
	f := newStudioFixture(t)
	asset := id.Nth(4100)
	f.cat.content = []assetstore.Entry{{AssetID: asset, Path: "2026/a.jpg"}}
	// No scan yet: nothing is decided.
	for name, mutate := range map[string]func(){
		"no scan": func() {},
		"scan before": func() {
			fin := epoch.Add(-time.Hour)
			f.cat.scan = scan.Scan{ID: id.Nth(9), State: scan.ScanCompleted, FinishedAt: &fin}
		},
		"scan not done": func() {
			fin := epoch.Add(time.Hour)
			f.cat.scan = scan.Scan{ID: id.Nth(9), State: scan.ScanWalking, FinishedAt: &fin}
		},
		"an entry waits": func() { f.prove(t); f.cat.pending = true },
	} {
		mutate()
		got, err := f.svc.ReassociateStudio(f.dl(), f.rid)
		if err != nil || got.Reassociated != 0 || got.Ambiguous != 0 {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
		if it := f.item(t); it.Disposition != repofs.DispPreserved {
			t.Fatalf("%s: disposition %s", name, it.Disposition)
		}
	}
}

func TestReassociateStudioPublishesThenRemovesTheOldName(t *testing.T) {
	f := newStudioFixture(t)
	asset := id.Nth(4100)
	f.cat.content = []assetstore.Entry{{AssetID: asset, Path: "2026/b.jpg"}}
	f.prove(t)
	got, err := f.svc.ReassociateStudio(f.dl(), f.rid)
	if err != nil || got.Reassociated != 1 {
		t.Fatalf("reassociate: %+v %v", got, err)
	}
	if !f.exists(f.dir, studioRel(asset)) || f.exists(f.dir, studioRel(f.old)) {
		t.Fatal("the record is published under its Asset and the old name is removed")
	}
	b, _ := os.ReadFile(filepath.Join(f.dir, studioRel(asset)))
	var rec map[string]any
	if err := json.Unmarshal(b, &rec); err != nil || rec["asset_id"] != asset.String() || rec["rating"] != float64(4) ||
		rec["source"].(map[string]any)["storage_path"] != "2026/b.jpg" {
		t.Fatalf("rewritten record %s", b)
	}
	it := f.item(t)
	if it.Disposition != repofs.DispReassociated || it.ResolvedAssetID != asset.String() || it.ResolvedAt == nil {
		t.Fatalf("receipt item %+v", it)
	}
	if len(f.audit("studio_reassociated", "succeeded")) != 1 {
		t.Fatalf("audit %v", f.audit("", ""))
	}
	// Repeating changes nothing.
	again, err := f.svc.ReassociateStudio(f.dl(), f.rid)
	if err != nil || again.Reassociated != 0 || again.Ambiguous != 0 {
		t.Fatalf("again %+v %v", again, err)
	}
	// A crash between the receipt and the removal leaves the old name; the next
	// pass finishes it without a second move.
	f.writeAt(f.dir, studioRel(f.old), studioJSON(f.old, studioHash, 10, "2026/a.jpg"))
	if _, err := f.svc.ReassociateStudio(f.dl(), f.rid); err != nil {
		t.Fatal(err)
	}
	if f.exists(f.dir, studioRel(f.old)) || !f.exists(f.dir, studioRel(asset)) {
		t.Fatal("the superseded record was not finished off")
	}
	// A reassociated record is live state: it cannot be deleted.
	if _, err := f.svc.DeleteItem(f.dl(), req("del"), f.rid, it.ItemID); !errors.Is(err, ops.ErrItemNotDeletable) {
		t.Fatalf("delete of live state: %v", err)
	}
}

func TestReassociateStudioConflictLeavesTheItemPreserved(t *testing.T) {
	f := newStudioFixture(t)
	asset := id.Nth(4100)
	f.cat.content = []assetstore.Entry{{AssetID: asset, Path: "2026/b.jpg"}}
	f.writeAt(f.dir, studioRel(asset), `{"version":1,"asset_id":"x","other":true}`)
	f.prove(t)
	_, err := f.svc.ReassociateStudio(f.dl(), f.rid)
	if !errors.Is(err, repofs.ErrImmutableConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if it := f.item(t); it.Disposition != repofs.DispPreserved {
		t.Fatalf("disposition %s", it.Disposition)
	}
	if !f.exists(f.dir, studioRel(f.old)) {
		t.Fatal("the old record went although the new name was not published")
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, studioRel(asset))); !strings.Contains(string(b), `"other":true`) {
		t.Fatalf("the existing record was overwritten: %s", b)
	}
}

func TestReassociateStudioAmbiguousAndSourceReplaced(t *testing.T) {
	f := newStudioFixture(t)
	a, b := id.Nth(4100), id.Nth(4101)
	f.prove(t)
	f.cat.content = nil
	got, err := f.svc.ReassociateStudio(f.dl(), f.rid)
	if err != nil || got.Ambiguous != 1 {
		t.Fatalf("none: %+v %v", got, err)
	}
	it := f.item(t)
	if it.Disposition != repofs.DispAmbiguous || it.Detail != "no present file in the Repository has the record's content" || it.ResolvedAssetID != "" {
		t.Fatalf("item %+v", it)
	}
	// An ambiguous item is not decided again, and may be deleted.
	if again, err := f.svc.ReassociateStudio(f.dl(), f.rid); err != nil || again.Ambiguous != 0 {
		t.Fatalf("again %+v %v", again, err)
	}
	del, err := f.svc.DeleteItem(f.dl(), req("del-1"), f.rid, it.ItemID)
	if err != nil || del.Disposition != repofs.DispDeleted || del.Present || len(del.Actions) != 0 {
		t.Fatalf("delete %+v %v", del, err)
	}
	if f.exists(f.dir, studioRel(f.old)) || len(f.audit("recovery_item_deleted", "succeeded")) != 1 {
		t.Fatal("the record stayed or the decision was not audited")
	}
	if again, err := f.svc.DeleteItem(f.dl(), req("del-2"), f.rid, it.ItemID); err != nil || again.Disposition != repofs.DispDeleted {
		t.Fatalf("a deleted item deletes again: %+v %v", again, err)
	}

	// Two Assets; a replaced source; an unreadable record.
	g := newStudioFixture(t)
	g.prove(t)
	g.cat.content = []assetstore.Entry{{AssetID: a, Path: "x"}, {AssetID: b, Path: "y"}}
	if r, err := g.svc.ReassociateStudio(g.dl(), g.rid); err != nil || r.Ambiguous != 1 || g.item(t).Detail != "the record's content is bound to more than one Asset" {
		t.Fatalf("two: %+v %v %s", r, err, g.item(t).Detail)
	}
	h := newStudioFixture(t)
	h.prove(t)
	h.cat.content = []assetstore.Entry{{AssetID: a, Path: "2026/a.jpg"}}
	rules := repofs.VolumeRules{Case: repofs.CaseMode(h.repo(h.rid).Rules.Case), Norm: repofs.Normalization(h.repo(h.rid).Rules.Norm)}
	mp, _ := repofs.ParseMedia("2026/a.jpg")
	key, err := rules.Key(mp)
	if err != nil {
		t.Fatal(err)
	}
	h.cat.live[key] = assetstore.Entry{AssetID: b, Kind: "file"}
	if r, err := h.svc.ReassociateStudio(h.dl(), h.rid); err != nil || r.Ambiguous != 1 || h.item(t).Detail != "the file at the record's source path has different content" {
		t.Fatalf("replaced: %+v %v %s", r, err, h.item(t).Detail)
	}
	u := newStudioFixture(t)
	u.prove(t)
	u.writeAt(u.dir, studioRel(u.old), `{"version":2}`)
	if r, err := u.svc.ReassociateStudio(u.dl(), u.rid); err != nil || r.Ambiguous != 1 || u.item(t).Disposition != repofs.DispUnreadable || u.item(t).Detail != "not a Studio record this build reads" {
		t.Fatalf("unreadable: %+v %v %+v", r, err, u.item(t))
	}
}

func TestRecoveryExportAndRefusals(t *testing.T) {
	f := newStudioFixture(t)
	inv, err := f.svc.Inventory(f.dl(), f.rid)
	if err != nil {
		t.Fatal(err)
	}
	var staging ops.RecoveryItem
	for _, it := range inv.Items {
		if it.Class == repofs.ClassItemStaging {
			staging = it
		}
	}
	var buf bytes.Buffer
	var seen ops.RecoveryItem
	err = f.svc.ExportItem(f.dl(), f.rid, staging.ItemID, func(it ops.RecoveryItem) (io.Writer, error) {
		seen = it
		return &buf, nil
	})
	if err != nil || buf.String() != "partial" || seen.ItemID != staging.ItemID || seen.Size != 7 {
		t.Fatalf("export %q %+v %v", buf.String(), seen, err)
	}
	refused := errors.New("no headers")
	if err := f.svc.ExportItem(f.dl(), f.rid, staging.ItemID, func(ops.RecoveryItem) (io.Writer, error) { return nil, refused }); !errors.Is(err, refused) {
		t.Errorf("a refusal of begin: %v", err)
	}
	// A file that cannot be opened is refused before the transport begins:
	// begin (which writes the answer's headers) is never called.
	if err := os.Remove(filepath.Join(f.dir, filepath.FromSlash(staging.CurrentPath()))); err != nil {
		t.Fatal(err)
	}
	began := false
	err = f.svc.ExportItem(f.dl(), f.rid, staging.ItemID, func(ops.RecoveryItem) (io.Writer, error) { began = true; return &buf, nil })
	if err == nil || began {
		t.Errorf("an item whose file is gone: began=%v err=%v", began, err)
	}
	if err := f.svc.ExportItem(f.dl(), f.rid, id.Nth(1).String(), nil); !errors.Is(err, ops.ErrItemNotFound) {
		t.Errorf("unknown item: %v", err)
	}
	if _, err := f.svc.Inventory(f.dl(), id.Nth(777)); !errors.Is(err, ops.ErrRecoveryOffline) {
		t.Errorf("unknown repository: %v", err)
	}
	// An offline Repository is unavailable; one in maintenance is busy.
	if err := os.RemoveAll(f.dir); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Reconcile(f.dl()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Inventory(f.dl(), f.rid); !errors.Is(err, ops.ErrRecoveryOffline) {
		t.Errorf("offline: %v", err)
	}
	if _, err := f.svc.ReassociateStudio(f.dl(), f.rid); !errors.Is(err, ops.ErrRecoveryOffline) {
		t.Errorf("offline reassociate: %v", err)
	}
}

func TestAnOpenWhoseCatalogWriteFailsRollsBackThePrivateState(t *testing.T) {
	w := newWorld(t)
	w.addUser()
	dir := filepath.Join(w.root, "archive")
	rid, old := id.Nth(4001), id.Nth(4002)
	w.withPrivateState(dir, rid, old)
	staged := ".lumilio/work/uploads/" + id.Nth(5001).String() + "/upload.part"
	w.cat.writes = 0
	w.cat.failWrite = func(n int) error {
		if n == 4 { // begin, plan, filesystem phase, then the catalog row
			return errors.New("the catalog refused")
		}
		return nil
	}
	_, err := w.svc.OpenCandidate(w.dl(), req("rb"), "archive", ops.Consent{})
	w.cat.failWrite = nil
	if err == nil {
		t.Fatal("the withdrawn write did not fail the open")
	}
	if !w.exists(dir, staged) || !w.exists(dir, studioRel(old)) {
		t.Fatal("the private state is not back where it was")
	}
	if rd, err := os.ReadDir(filepath.Join(dir, ".lumilio", "quarantine", "recovery")); err == nil && len(rd) > 0 {
		t.Fatalf("the recovery receipt stayed: %v", rd)
	}
	if w.coord.Owns(access.KindRepository, dir) {
		t.Fatal("the claim of a rolled-back open is still held")
	}
	if j := w.journal("rb"); j == nil || j.Status != storage.StatusRolledBack {
		t.Fatalf("journal %+v", j)
	}
	// The same tree opens afterwards.
	if _, err := w.svc.OpenCandidate(w.dl(), req("rb2"), "archive", ops.Consent{}); err != nil {
		t.Fatalf("open after the rollback: %v", err)
	}
}

func TestViewCountsTheRecoveryItemsWithADecisionToTake(t *testing.T) {
	f := newStudioFixture(t)
	v, err := f.svc.View(nil, f.dl())
	if err != nil {
		t.Fatal(err)
	}
	inv, err := f.svc.Inventory(f.dl(), f.rid)
	if err != nil {
		t.Fatal(err)
	}
	want := int64(0)
	for _, it := range inv.Items {
		if it.Present && len(it.Actions) > 0 {
			want++
		}
	}
	if want == 0 {
		t.Fatal("the fixture has no item with an action")
	}
	for _, rv := range v.Repositories {
		if rv.Repository.ID == f.rid && rv.RecoveryItemCount != want {
			t.Errorf("recovery_item_count %d, want %d", rv.RecoveryItemCount, want)
		}
		if rv.Repository.ID != f.rid && rv.RecoveryItemCount != 0 {
			t.Errorf("%s counts %d", rv.Repository.ID, rv.RecoveryItemCount)
		}
	}
}
