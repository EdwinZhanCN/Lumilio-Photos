package ops_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/ops"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func TestStatusFollowsThePhase(t *testing.T) {
	w := newWorld(t)
	st, err := w.svc.Status(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	if st != (setup.Status{RuntimeState: "initializing", NextRegistrationRole: "admin", RegistrationOpen: true}) {
		t.Fatalf("empty: %+v", st)
	}
	w.admin()
	st, _ = w.svc.Status(nil, w.dl())
	if !st.AdminInitialized || st.Initialized || st.NextRegistrationRole != "user" || st.RegistrationOpen {
		t.Fatalf("admin only: %+v", st)
	}
	if ready, _ := w.svc.Ready(w.dl()); ready {
		t.Fatal("ready before the primary exists")
	}
	if _, err := w.svc.CreatePrimary(w.dl(), req("k1"), ops.CreateSpec{Name: "Primary"}); err != nil {
		t.Fatal(err)
	}
	st, _ = w.svc.Status(nil, w.dl())
	if !st.Initialized || !st.PrimaryRepositoryInitialized || st.RuntimeState != "active" {
		t.Fatalf("after create: %+v", st)
	}
	if ready, _ := w.svc.Ready(w.dl()); !ready {
		t.Fatal("not ready after the primary exists")
	}
}

func TestReconcileIsAWarningOnly(t *testing.T) {
	w := newWorld(t)
	w.admin()
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	w.cat.failWrite = func(name string) error {
		if name == "reconcile" {
			return errors.New("disk full")
		}
		return nil
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatalf("a failed reconcile must only warn: %v", err)
	}
}

func TestPrimaryTargetReviewStates(t *testing.T) {
	w := newWorld(t)
	w.admin()
	tg, err := w.svc.PrimaryTarget(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	if tg.SetupComplete || tg.DefaultStorage.State != storage.DefaultStorageReady || tg.Review == nil {
		t.Fatalf("fresh: %+v", tg)
	}
	if tg.Defaults.Strategy != "date" || tg.Defaults.DuplicateHandling != "rename" || tg.Defaults.StorageLocation != w.root {
		t.Fatalf("defaults = %+v", tg.Defaults)
	}
	if tg.Review.State != setup.PrimaryCreatable || len(tg.Review.Actions) != 2 || tg.Review.Actions[0] != "create" {
		t.Fatalf("absent target: %+v", tg.Review)
	}

	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	w.write(".lumilio/mystery.bin", "?")
	tg, _ = w.svc.PrimaryTarget(nil, w.dl())
	rv := tg.Review
	if rv.State != setup.PrimaryAdoptable || rv.Existing == nil || rv.Existing.RepositoryID != rid.String() || rv.Existing.Name != "Leftover" {
		t.Fatalf("adoptable: %+v", rv)
	}
	if rv.Recovery == nil || rv.Recovery.Receipt.Trash.Files != 1 {
		t.Fatalf("recovery preview = %+v", rv.Recovery)
	}
	unknown := 0
	for _, it := range rv.Recovery.Receipt.Items {
		if it.Class == repofs.ClassItemUnknown {
			unknown++
		}
	}
	if unknown != 1 {
		t.Fatalf("unknown items = %d", unknown)
	}
	// The review wrote nothing to the tree: no receipt exists yet.
	if w.exists(".lumilio/quarantine") && w.exists(".lumilio/quarantine/recovery") {
		t.Fatal("the review wrote a recovery receipt")
	}
	if w.primary().Found {
		t.Fatal("the review registered a repository")
	}

	// A missing inbox is a layout repair.
	if err := removeAll(w.primaryDir() + "/inbox"); err != nil {
		t.Fatal(err)
	}
	tg, _ = w.svc.PrimaryTarget(nil, w.dl())
	if tg.Review.State != setup.PrimaryLayoutRepairable || len(tg.Review.LayoutMissing) != 1 || tg.Review.LayoutMissing[0] != "inbox" {
		t.Fatalf("repairable: %+v", tg.Review)
	}

	// A marker nobody can parse keeps its bytes and is invalid.
	w.write(".lumiliorepo", "not: [yaml")
	tg, _ = w.svc.PrimaryTarget(nil, w.dl())
	if tg.Review.State != setup.PrimaryMarkerInvalid {
		t.Fatalf("corrupt marker: %+v", tg.Review)
	}
}

func TestPrimaryTargetOfAFinishedSetupReportsOnlyCompletion(t *testing.T) {
	w := newWorld(t)
	w.admin()
	if _, err := w.svc.CreatePrimary(w.dl(), req("k"), ops.CreateSpec{Name: "P"}); err != nil {
		t.Fatal(err)
	}
	tg, err := w.svc.PrimaryTarget(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	if !tg.SetupComplete || tg.Review != nil {
		t.Fatalf("target = %+v", tg)
	}
}

func TestDefaultStorageStates(t *testing.T) {
	w := newWorld(t)
	w.admin()
	other := t.TempDir()
	// The configured path is not the registered one: path_changed.
	w2 := ops.New(ops.Config{Catalog: w.cat, Storage: &fakeStorage{w}, Clock: w.clk, IDs: w.ids, Coordinator: w.coord, Lifecycle: w.fs.Lifecycle, DefaultPath: other})
	tg, err := w2.PrimaryTarget(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	if tg.DefaultStorage.State != storage.DefaultStoragePathChanged || tg.Review != nil || !tg.DefaultStorage.Registered {
		t.Fatalf("path changed: %+v", tg)
	}
	// An absent path that is not the registered one is the move the bootstrap
	// decides, and the review is not offered.
	w3 := ops.New(ops.Config{Catalog: w.cat, Storage: &fakeStorage{w}, Clock: w.clk, IDs: w.ids, Coordinator: w.coord, Lifecycle: w.fs.Lifecycle, DefaultPath: w.root + "/missing"})
	tg, _ = w3.PrimaryTarget(nil, w.dl())
	if tg.DefaultStorage.State != storage.DefaultStorageOffline || tg.Review != nil {
		t.Fatalf("missing path: %+v", tg.DefaultStorage)
	}
}

func TestCreatePrimary(t *testing.T) {
	w := newWorld(t)
	// No administrator: the write refuses and the tree is cleaned up.
	noUser := storageops.Request{RequestID: "none", Actor: "web:setup"}
	if _, err := w.svc.CreatePrimary(w.dl(), noUser, ops.CreateSpec{Name: "P"}); !errors.Is(err, setup.ErrAdminRequired) {
		t.Fatalf("no admin: %v", err)
	}
	if w.exists("") {
		t.Fatal("a refused create left its folder behind")
	}
	if row := w.journal("none"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal of the refusal = %+v", row)
	}
	w.admin()
	if _, err := w.svc.CreatePrimary(w.dl(), req("bad"), ops.CreateSpec{Name: " "}); !errors.Is(err, storageops.ErrInvalidName) {
		t.Fatalf("invalid name: %v", err)
	}
	if _, err := w.svc.CreatePrimary(w.dl(), req("bad2"), ops.CreateSpec{Name: "P", Strategy: "tree"}); !errors.Is(err, storageops.ErrInvalidName) {
		t.Fatalf("invalid strategy: %v", err)
	}
	got, err := w.svc.CreatePrimary(w.dl(), req("k1"), ops.CreateSpec{Name: "Family", Strategy: "flat"})
	if err != nil {
		t.Fatal(err)
	}
	r := got.Repository
	if r.Role != storage.RolePrimary || r.Name != "Family" || r.Path != w.primaryDir() || r.Location != w.loc || r.DefaultOwner == nil {
		t.Fatalf("repository = %+v", r)
	}
	rd := w.fs.Lifecycle.ReadRepoMarker(w.primaryDir())
	if rd.State != repofs.MarkerValid || rd.Marker.ID() != r.ID || rd.Marker.Strategy() != "flat" || rd.Marker.Name() != "Family" {
		t.Fatalf("marker = %+v", rd)
	}
	if row := w.journal("k1"); row == nil || row.Status != storage.StatusCompleted || row.Kind != storage.KindCreateRepository {
		t.Fatalf("journal = %+v", row)
	}
	// The same key answers the same Repository.
	again, err := w.svc.CreatePrimary(w.dl(), req("k1"), ops.CreateSpec{Name: "Family", Strategy: "flat"})
	if err != nil || again.Repository.ID != r.ID {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	// Another key refuses: a Primary exists.
	if _, err := w.svc.CreatePrimary(w.dl(), req("k2"), ops.CreateSpec{Name: "Again"}); !errors.Is(err, storage.ErrPrimaryRepositoryExists) {
		t.Fatalf("second primary: %v", err)
	}
}

func TestCreatePrimaryNeverOpensAnExistingMarker(t *testing.T) {
	w := newWorld(t)
	w.admin()
	w.looseTree(id.Nth(9001), "Leftover")
	_, err := w.svc.CreatePrimary(w.dl(), req("k"), ops.CreateSpec{Name: "P"})
	// The consent gate admits (no risk), the journal's plan finds the marker.
	var found *storageops.ExistingFound
	if !errors.As(err, &found) || found.RepositoryID != id.Nth(9001).String() {
		t.Fatalf("create over a leftover: %v", err)
	}
	if rd := w.fs.Lifecycle.ReadRepoMarker(w.primaryDir()); rd.State != repofs.MarkerValid || rd.Marker.Name() != "Leftover" {
		t.Fatal("the leftover marker was touched")
	}
	if w.primary().Found {
		t.Fatal("a Primary was registered")
	}
}

// A create over a folder that holds files and no marker is refused (legacy:
// storage/repo_manager.go:765-773 ErrRepositoryTargetNotEmpty): nothing is
// registered and the user's file stays where it is.
func TestCreatePrimaryRefusesANonEmptyUnmarkedFolder(t *testing.T) {
	w := newWorld(t)
	w.admin()
	w.write("holiday.jpg", "the user's file")
	_, err := w.svc.CreatePrimary(w.dl(), req("k"), ops.CreateSpec{Name: "P"})
	if !errors.Is(err, repofs.ErrNotEmpty) {
		t.Fatalf("create over a non-empty folder: %v, want repofs.ErrNotEmpty", err)
	}
	if w.primary().Found {
		t.Fatal("a Primary was registered")
	}
	b, rerr := os.ReadFile(filepath.Join(w.primaryDir(), "holiday.jpg"))
	if rerr != nil || string(b) != "the user's file" {
		t.Fatalf("the user's file: %q, %v", b, rerr)
	}
	if w.exists(".lumiliorepo") || w.exists("inbox") || w.exists(".lumilio") {
		t.Fatal("the refused create left repository structure in the user's folder")
	}
}

func TestCreatePrimaryConsent(t *testing.T) {
	w := newWorld(t)
	w.admin()
	// A target on a network filesystem is refused by the consent gate before
	// any journal or file (DESIGN 11, "Where DecideRisk runs").
	w.filesystem = "nfs"
	_, err := w.svc.CreatePrimary(w.dl(), req("k"), ops.CreateSpec{Name: "P"})
	var ref *policy.Refusal
	if !errors.As(err, &ref) || ref.Stage != "storage_support" {
		t.Fatalf("a target on nfs: err = %v, want the gate's storage_support policy.Refusal", err)
	}
	if row := w.journal("k"); row != nil {
		t.Fatalf("a refusal wrote a journal row: %+v", row)
	}
	if w.primary().Found || w.exists("inbox") || w.exists(".lumiliorepo") {
		t.Fatal("a refused create touched the target or the catalog")
	}
}

func TestAdoptPrimary(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	if err := removeAll(w.primaryDir() + "/inbox"); err != nil {
		t.Fatal(err)
	}
	tg, err := w.svc.PrimaryTarget(nil, w.dl())
	if err != nil {
		t.Fatal(err)
	}
	token := tg.Review.Assessed.Token
	spec := ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: token}}

	// The token and the identity bind the command to the review.
	if _, err := w.svc.AdoptPrimary(w.dl(), req("a0"), ops.AdoptSpec{ExpectedRepositoryID: rid.String()}); err == nil {
		t.Fatal("an adoption without a token was admitted")
	}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("a1"), ops.AdoptSpec{ExpectedRepositoryID: id.Nth(1).String(), Consent: spec.Consent}); !errors.Is(err, ops.ErrAssessmentStale) {
		t.Fatalf("another identity: %v", err)
	}
	if w.primary().Found {
		t.Fatal("a refused adoption registered a Primary")
	}

	got, err := w.svc.AdoptPrimary(w.dl(), req("a2"), spec)
	if err != nil {
		t.Fatal(err)
	}
	r := got.Repository
	if r.ID != rid || r.Role != storage.RolePrimary || r.Name != "Leftover" || r.Path != w.primaryDir() {
		t.Fatalf("adopted = %+v", r)
	}
	// The row keeps the marker's creation time, as the old adoption stored
	// config.CreatedAt (legacy: repo_manager.go:416).
	if !r.CreatedAt.Equal(markerMade) {
		t.Fatalf("created_at = %v, want the marker's %v", r.CreatedAt, markerMade)
	}
	if len(got.LayoutRepaired) != 1 || got.LayoutRepaired[0] != "inbox" || !w.exists("inbox") {
		t.Fatalf("layout repaired = %v", got.LayoutRepaired)
	}
	if got.ReceiptID == "" || got.Receipt == nil || got.Receipt.Trash.Files != 1 || got.Replayed {
		t.Fatalf("receipt = %q %+v replayed=%v", got.ReceiptID, got.Receipt, got.Replayed)
	}
	if row := w.journal("a2"); row == nil || row.Status != storage.StatusCompleted || row.Kind != storage.KindAdoptPrimaryRepository {
		t.Fatalf("journal = %+v", row)
	}
	// The marker and the originals are not written: the marker still says what
	// the leftover said.
	if rd := w.fs.Lifecycle.ReadRepoMarker(w.primaryDir()); rd.State != repofs.MarkerValid || rd.Marker.ID() != rid {
		t.Fatalf("marker = %+v", rd)
	}
	// The payload carries the layout repair the review listed (legacy:
	// setup_primary.go:243-250,309), so the retry of the same key, whose review
	// has nothing left to repair, hashes differently: a reused key (legacy:
	// lifecycle_operation.go:284-286; INV-47), not the replay of the result.
	if row := w.journal("a2"); !strings.Contains(string(row.Payload), `"layout_repair":["inbox"]`) {
		t.Fatalf("payload = %s", row.Payload)
	}
	if again, err := w.svc.AdoptPrimary(w.dl(), req("a2"), spec); !errors.Is(err, storage.ErrLifecycleRequestConflict) || again.Replayed {
		t.Fatalf("retry of a layout-repairing adoption = %+v, %v; want ErrLifecycleRequestConflict", again, err)
	}
	// Setup is complete: a new adoption is refused.
	if _, err := w.svc.AdoptPrimary(w.dl(), req("a3"), spec); err == nil {
		t.Fatal("a second adoption was admitted")
	}
}

func TestAdoptRefusesWhatIsNotAdoptable(t *testing.T) {
	w := newWorld(t)
	w.admin()
	// Nothing at the target: the review has no identity to expect.
	tg, _ := w.svc.PrimaryTarget(nil, w.dl())
	spec := ops.AdoptSpec{ExpectedRepositoryID: id.Nth(9001).String(), Consent: storageops.Consent{Token: tg.Review.Assessed.Token}}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("x"), spec); !errors.Is(err, ops.ErrAssessmentStale) {
		t.Fatalf("empty target: %v", err)
	}
	// An obstruction where a directory belongs.
	rid := id.Nth(9002)
	w.looseTree(rid, "Leftover")
	if err := removeAll(w.primaryDir() + "/.lumilio/trash"); err != nil {
		t.Fatal(err)
	}
	w.write(".lumilio/trash", "a file where a directory belongs")
	tg, _ = w.svc.PrimaryTarget(nil, w.dl())
	spec = ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: tg.Review.Assessed.Token}}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("y"), spec); !errors.Is(err, ops.ErrLayoutObstructed) {
		t.Fatalf("obstructed layout: %v", err)
	}
	if w.primary().Found || !w.exists(".lumilio/trash") {
		t.Fatal("an obstructed adoption changed the tree or the catalog")
	}
}

func TestAdoptRollsBackWhenTheCatalogWriteFails(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	tg, _ := w.svc.PrimaryTarget(nil, w.dl())
	spec := ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: tg.Review.Assessed.Token}}
	w.cat.failWrite = func(name string) error {
		if name == "adopt-primary" {
			return errors.New("disk full")
		}
		return nil
	}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("c1"), spec); err == nil {
		t.Fatal("the adoption succeeded with a failing write")
	}
	w.cat.failWrite = nil
	if row := w.journal("c1"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal status = %v", row)
	}
	if w.primary().Found {
		t.Fatal("a failed adoption registered a Primary")
	}
	if !w.exists(".lumilio/trash/files/a.jpg") {
		t.Fatal("the trash file was lost")
	}
	if rd := w.fs.Lifecycle.ReadRepoMarker(w.primaryDir()); rd.State != repofs.MarkerValid || rd.Marker.ID() != rid {
		t.Fatalf("marker = %+v", rd)
	}
	// The tree is adoptable again by choice, under a new key.
	tg, _ = w.svc.PrimaryTarget(nil, w.dl())
	spec.Consent.Token = tg.Review.Assessed.Token
	if _, err := w.svc.AdoptPrimary(w.dl(), req("c2"), spec); err != nil {
		t.Fatalf("adopt after the rollback: %v", err)
	}
}

// crashedAdoption leaves what a process that died after the first step of an
// adoption leaves: the receipt written and the layout completed on disk, the
// journal row running at `filesystem_applied`, no Repository row.
func (w *world) crashedAdoption(rid id.ID, key string) (receiptID string) {
	w.t.Helper()
	path := w.primaryDir()
	barrier := w.coord.Enter(rid)
	defer barrier.Leave()
	if err := barrier.Drain(w.dl()); err != nil {
		w.t.Fatal(err)
	}
	fs := barrier.Lifecycle(w.fs.Lifecycle)
	rules, err := fs.QualifyVolume(path)
	if err != nil {
		w.t.Fatal(err)
	}
	repo := repofs.Repo{ID: rid, Location: w.loc, Dir: path, Rules: rules}
	missing, err := fs.Validate(path)
	if err != nil {
		w.t.Fatal(err)
	}
	plan, err := fs.PlanPreservation(repo, repofs.PlanInput{Event: repofs.EventAdopt, SourceRepositoryID: rid, RepositoryID: rid, Now: epoch})
	if err != nil {
		w.t.Fatal(err)
	}
	if err := fs.ApplyPreservation(repo, plan); err != nil {
		w.t.Fatal(err)
	}
	if err := fs.Init(path); err != nil {
		w.t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"path": path, "storage_location_id": w.loc.String(), "repository_id": rid.String()})
	st, _ := json.Marshal(map[string]any{"repository_id": rid.String(), "planned": true, "preservation": plan,
		"path_case": string(rules.Case), "path_normalization": string(rules.Norm),
		"inbox_created": slices.Contains(missing.Missing, repofs.Inbox)})
	began, err := catalogtest.Write(w.t, w.d, opRows.Begin(storagestore.BeginRequest{
		RequestID: key, Kind: storage.KindAdoptPrimaryRepository, Payload: payload, Actor: "web:user:1",
		TargetType: "repository", TargetID: rid.String(), State: st,
	}))
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := catalogtest.Write(w.t, w.d, opRows.Advance(began.Row.OperationID, storage.PhaseFilesystemApplied, st)); err != nil {
		w.t.Fatal(err)
	}
	return plan.ReceiptID()
}

func (w *world) receiptExists(receiptID string) bool {
	w.t.Helper()
	rid, err := id.Parse(receiptID)
	if err != nil {
		w.t.Fatal(err)
	}
	p, err := repofs.RecoveryReceiptPath(rid)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.exists(p.String())
}

func TestRecoveryRollsBackAnAdoptionThatDiedAfterItsFiles(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	receipt := w.crashedAdoption(rid, "crash")
	if !w.receiptExists(receipt) {
		t.Fatal("the crash left no receipt")
	}
	w.restart()
	w.recoverAdoptions()
	if row := w.journal("crash"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal status = %v", row)
	}
	if w.receiptExists(receipt) {
		t.Fatal("the receipt of the rolled back adoption stayed")
	}
	if !w.exists(".lumilio/trash/files/a.jpg") || w.primary().Found {
		t.Fatal("recovery lost the private state or registered the tree")
	}
}

func TestRecoveryRefusesAnAdoptionWhoseMarkerIsGone(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	w.crashedAdoption(rid, "crash")
	if err := removeAll(w.primaryDir() + "/.lumiliorepo"); err != nil {
		t.Fatal(err)
	}
	w.restart()
	w.recoverAdoptions()
	// Undecided: the row stays running and the tree is left as it is.
	if row := w.journal("crash"); row == nil || row.Status != storage.StatusRunning {
		t.Fatalf("journal status = %v", row)
	}
}

func TestRecoveryFinishesACommittedAdoption(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.looseTree(rid, "Leftover")
	tg, _ := w.svc.PrimaryTarget(nil, w.dl())
	spec := ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: tg.Review.Assessed.Token}}
	// The row commits but the journal's completion does not.
	w.cat.failWrite = func(name string) error {
		if name == "complete" {
			return errors.New("crash")
		}
		return nil
	}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("d1"), spec); err == nil {
		t.Fatal("the adoption succeeded with a failing completion")
	}
	w.cat.failWrite = nil
	if !w.primary().Found {
		t.Fatal("the registration did not commit")
	}
	w.restart()
	w.recoverAdoptions()
	if row := w.journal("d1"); row == nil || row.Status != storage.StatusCompleted {
		t.Fatalf("journal status = %v", row)
	}
	if !w.primary().Found {
		t.Fatal("recovery undid a committed adoption")
	}
}

func TestDecisionOfAnAdoptionRowAtRecovery(t *testing.T) {
	// The cells of lifecycle-operation for adopt_primary_repository.
	cases := []struct {
		name                          string
		rowFound, pathEq, valid, same bool
		want                          string
	}{
		{"row, marker and path agree", true, true, true, true, "completed"},
		{"row with another path", true, false, true, true, "stays"},
		{"row with another identity", true, true, true, false, "stays"},
		{"no row, marker is the adopted one", false, false, true, true, "rolled back"},
		{"no row, marker gone", false, false, false, false, "stays"},
		{"no row, another identity", false, false, true, false, "stays"},
	}
	for _, c := range cases {
		if got := ops.DecideAdoptForTest(c.rowFound, c.pathEq, c.valid, c.same); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// inboxless is an adoptable tree whose `inbox/` is missing (layout_repairable).
func (w *world) inboxless(rid id.ID) ops.AdoptSpec {
	w.t.Helper()
	w.looseTree(rid, "Leftover")
	w.write(".lumilio/trash/files/a.jpg", "trashed")
	if err := removeAll(w.primaryDir() + "/inbox"); err != nil {
		w.t.Fatal(err)
	}
	tg, err := w.svc.PrimaryTarget(nil, w.dl())
	if err != nil {
		w.t.Fatal(err)
	}
	if tg.Review.State != setup.PrimaryLayoutRepairable {
		w.t.Fatalf("review = %s, want layout_repairable", tg.Review.State)
	}
	return ops.AdoptSpec{ExpectedRepositoryID: rid.String(), Consent: storageops.Consent{Token: tg.Review.Assessed.Token}}
}

func (w *world) wantLayoutRepairable(why string) {
	w.t.Helper()
	tg, err := w.svc.PrimaryTarget(nil, w.dl())
	if err != nil {
		w.t.Fatal(err)
	}
	if tg.Review.State != setup.PrimaryLayoutRepairable {
		w.t.Fatalf("%s: review = %s, want layout_repairable", why, tg.Review.State)
	}
}

func TestRolledBackAdoptionRemovesTheInboxItCreated(t *testing.T) {
	w := newWorld(t)
	w.admin()
	spec := w.inboxless(id.Nth(9001))
	w.cat.failWrite = func(name string) error {
		if name == "adopt-primary" {
			return errors.New("disk full")
		}
		return nil
	}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("i1"), spec); err == nil {
		t.Fatal("the adoption succeeded with a failing write")
	}
	w.cat.failWrite = nil
	if row := w.journal("i1"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal status = %v", row)
	}
	if w.exists("inbox") {
		t.Fatal("the rollback left the inbox its repair created")
	}
	w.wantLayoutRepairable("after the rollback")
}

func TestRecoveredAdoptionRemovesTheInboxItCreated(t *testing.T) {
	w := newWorld(t)
	w.admin()
	rid := id.Nth(9001)
	w.inboxless(rid)
	w.crashedAdoption(rid, "crash")
	if !w.exists("inbox") {
		t.Fatal("the crashed adoption did not create the inbox")
	}
	w.restart()
	w.recoverAdoptions()
	if row := w.journal("crash"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal status = %v", row)
	}
	if w.exists("inbox") {
		t.Fatal("the recovery left the inbox the repair created")
	}
	w.wantLayoutRepairable("after the recovery")
}

func TestRollbackKeepsAnInboxWithAFileInIt(t *testing.T) {
	w := newWorld(t)
	w.admin()
	spec := w.inboxless(id.Nth(9001))
	w.cat.failWrite = func(name string) error {
		if name == "adopt-primary" {
			// The repair made the inbox; a file lands in it before the rollback.
			w.write("inbox/new.jpg", "x")
			return errors.New("disk full")
		}
		return nil
	}
	if _, err := w.svc.AdoptPrimary(w.dl(), req("i2"), spec); err == nil {
		t.Fatal("the adoption succeeded with a failing write")
	}
	w.cat.failWrite = nil
	if row := w.journal("i2"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal status = %v", row)
	}
	if !w.exists("inbox/new.jpg") {
		t.Fatal("the rollback removed an inbox with a file in it")
	}
}
