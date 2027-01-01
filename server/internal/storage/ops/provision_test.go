package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
)

func (w *world) create(key, name, dir string, c ops.Consent) (ops.Created, error) {
	return w.svc.CreateRepository(w.dl(), req(key), ops.CreateSpec{Name: name, Directory: dir, Consent: c})
}

func TestAssessWritesNothingAndSignsTheFacts(t *testing.T) {
	w := newWorld(t)
	before := w.cat.writes
	a, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "holiday")
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if a.Class.Support != policy.Supported || a.Class.Problem != "" || !a.Class.CanCreate || a.Directory != "holiday" || a.Location != w.loc {
		t.Fatalf("assessment %+v", a.Assessment)
	}
	if len(a.Token) < 10 || a.Token[:3] != "v1." || a.Path != filepath.Join(w.root, "holiday") || a.ExistingID() != "" {
		t.Fatalf("token %q path %q existing %q", a.Token, a.Path, a.ExistingID())
	}
	if w.cat.writes != before {
		t.Fatalf("the review wrote %d rows", w.cat.writes-before)
	}
	again, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "holiday")
	if err != nil || again.Token != a.Token {
		t.Fatalf("the same facts, the same token: %q %q %v", again.Token, a.Token, err)
	}
	other, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "work")
	if err != nil || other.Token == a.Token {
		t.Fatalf("another target, another token: %v", err)
	}
	// A changed marker is a changed token.
	if err := os.MkdirAll(a.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Path, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "holiday")
	if err != nil || changed.Token == a.Token || changed.Class.CanCreate {
		t.Fatalf("a changed target: %v %+v", err, changed.Class)
	}
	// setup_primary is always <default>/primary.
	prim, err := w.svc.AssessPrimary(w.dl())
	if err != nil || prim.Directory != "primary" || prim.Intent != policy.IntentSetupPrimary || prim.ExistingID() != w.primary.String() {
		t.Fatalf("primary %+v %v", prim.Assessment, err)
	}
}

func TestAssessRefusals(t *testing.T) {
	w := newWorld(t)
	for _, dir := range []string{"", "a/b", "..", "bad!", " lead"} {
		if _, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, dir); !errors.Is(err, ops.ErrInvalidDirectory) {
			t.Errorf("%q: %v", dir, err)
		}
	}
	if _, err := w.svc.Assess(w.dl(), "nonsense", id.ID{}, "x"); !errors.Is(err, storage.ErrPathNotAllowed) {
		t.Errorf("unknown intent: %v", err)
	}
	if _, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.Nth(404), "x"); !errors.Is(err, storage.ErrStorageLocationNotFound) {
		t.Errorf("unknown location: %v", err)
	}
	// A name that differs from an existing folder only by case.
	if _, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "ONE"); !errors.Is(err, ops.ErrDirectoryConflict) {
		t.Errorf("case conflict: %v", err)
	}
}

func TestCreateRepository(t *testing.T) {
	w := newWorld(t)
	got, err := w.create("create-1", "Holiday", "holiday", ops.Consent{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	dir := filepath.Join(w.root, "holiday")
	repo := got.Repository
	if repo.Name != "Holiday" || repo.Path != dir || repo.Role != storage.RoleRegular || repo.Location != w.loc || repo.Reachability != storage.ReachActive {
		t.Fatalf("row %+v", repo)
	}
	if got.Receipt.Kind != storage.KindCreateRepository || got.Receipt.Status != "completed" || got.Receipt.Replayed {
		t.Fatalf("receipt %+v", got.Receipt)
	}
	if rd := w.fs.Lifecycle.ReadRepoMarker(dir); rd.State != repofs.MarkerValid || rd.Marker.ID() != repo.ID || rd.Marker.Name() != "Holiday" {
		t.Fatalf("marker %+v", rd)
	}
	if rep, err := w.fs.Lifecycle.Validate(dir); err != nil || len(rep.Missing) != 0 {
		t.Fatalf("tree %+v %v", rep, err)
	}
	if !w.coord.Owns(access.KindRepository, dir) {
		t.Fatal("the claim of the created tree is not held")
	}
	if len(w.audit("create_repository", "succeeded")) != 1 {
		t.Fatalf("audit rows %v", w.audit("", ""))
	}
	if cfg := ops.DecodeConfig(repo.Config); cfg.StorageStrategy != "date" || cfg.LocalSettings.HandleDuplicateFilenames != "rename" || cfg.ID != repo.ID.String() {
		t.Fatalf("config %+v", cfg)
	}
	// The same key replays the receipt, creates nothing more.
	again, err := w.create("create-1", "Holiday", "holiday", ops.Consent{})
	if err != nil || !again.Receipt.Replayed || again.Repository.ID != repo.ID {
		t.Fatalf("replay %+v %v", again, err)
	}
	if _, err := w.create("create-1", "Other", "holiday", ops.Consent{}); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Fatalf("another payload under the key: %v", err)
	}
}

func TestCreateRepositoryRefusals(t *testing.T) {
	w := newWorld(t)
	if _, err := w.create("a", " bad", "x", ops.Consent{}); !errors.Is(err, ops.ErrInvalidName) {
		t.Errorf("name: %v", err)
	}
	if _, err := w.create("b", "X", "bad/dir", ops.Consent{}); !errors.Is(err, ops.ErrInvalidDirectory) {
		t.Errorf("directory: %v", err)
	}
	if _, err := w.svc.CreateRepository(w.dl(), req("c"), ops.CreateSpec{Name: "X", Directory: "x", Strategy: "nope"}); !errors.Is(err, ops.ErrInvalidName) {
		t.Errorf("strategy: %v", err)
	}
	// A target that already holds a registered Repository.
	if _, err := w.create("d", "Again", "one", ops.Consent{}); err == nil {
		t.Error("a folder that holds a registered repository was created over")
	}
	// A valid, unregistered marker is never opened implicitly.
	loose := filepath.Join(w.root, "loose")
	w.looseTree(loose, id.Nth(3001), "Loose")
	var ef *ops.ExistingFound
	if _, err := w.create("e", "Loose", "loose", ops.Consent{}); !errors.As(err, &ef) || ef.RepositoryID != id.Nth(3001).String() {
		t.Errorf("existing marker: %v", err)
	}
	// A marker this build cannot read is a recovery fact, and is kept.
	broken := filepath.Join(w.root, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, ".lumiliorepo"), []byte(":\n- not a marker ["), 0o644); err != nil {
		t.Fatal(err)
	}
	var mi *ops.MarkerInvalid
	if _, err := w.create("f", "Broken", "broken", ops.Consent{}); !errors.As(err, &mi) {
		t.Errorf("invalid marker: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(broken, ".lumiliorepo")); err != nil || string(b) != ":\n- not a marker [" {
		t.Errorf("the invalid marker was touched: %q %v", b, err)
	}
	// An identity registered elsewhere is a conflict with its actions.
	copyDir := filepath.Join(w.root, "copy-of-one")
	w.copyTree(w.oneDir, copyDir)
	var rc *ops.RepositoryConflict
	if _, err := w.create("g", "Copy", "copy-of-one", ops.Consent{}); !errors.As(err, &rc) || rc.RepositoryID != w.one.String() || len(rc.Actions) == 0 {
		t.Errorf("identity conflict: %v", err)
	}
	// Failed commands leave a failed journal row and no half-made tree.
	if j := w.journal("e"); j == nil || j.Status != storage.StatusRolledBack {
		t.Errorf("journal of a refused create: %+v", j)
	}
	if w.incomplete() != 0 {
		t.Errorf("%d journal rows left running", w.incomplete())
	}
}

func TestCreateWithoutThePrimaryIsRefused(t *testing.T) {
	w := buildWorld(t, false)
	if _, err := w.create("np", "First", "first", ops.Consent{}); !errors.Is(err, storage.ErrPrimaryRepositoryRequired) {
		t.Fatalf("no primary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.root, "first")); !os.IsNotExist(err) {
		t.Fatalf("a refused create left the target behind: %v", err)
	}
	if j := w.journal("np"); j == nil || j.Status != storage.StatusRolledBack {
		t.Fatalf("journal %+v", j)
	}
}

// A target with no risk needs no review, but a review that is sent must be the
// target's own; the retry of a create is its replay, though the target the token
// was given for has changed since.
func TestCreatePlainTargetReadsTheToken(t *testing.T) {
	w := newWorld(t)
	if _, err := w.create("none", "p1", "p1", ops.Consent{Acknowledged: []string{"x"}}); err != nil {
		t.Errorf("no token: %v", err)
	}
	other, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "p2")
	if err != nil {
		t.Fatal(err)
	}
	for key, tok := range map[string]string{"forged": "v1.0000", "other": other.Token} {
		var ref *policy.Refusal
		if _, err := w.create(key, "p3", "p3", ops.Consent{Token: tok}); !errors.As(err, &ref) || ref.Problem != problem.StorageAssessmentStale {
			t.Errorf("%s token: %v", key, err)
		}
	}
	made, err := w.create("own", "p2", "p2", ops.Consent{Token: other.Token})
	if err != nil {
		t.Fatalf("its own token: %v", err)
	}
	again, err := w.create("own", "p2", "p2", ops.Consent{Token: other.Token})
	if err != nil || !again.Receipt.Replayed || again.Repository.ID != made.Repository.ID {
		t.Errorf("replay %+v %v", again, err)
	}
	if _, err := w.create("own", "p4", "p4", ops.Consent{Token: "v1.0000"}); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Errorf("another create under the key: %v", err)
	}
}

func TestCreateRiskGate(t *testing.T) {
	w := newWorld(t)
	// An external Location makes every target there a non_default_location risk.
	extID := id.Nth(1002)
	w.addExternal(extID, "Archive")
	spec := func(key string, c ops.Consent) error {
		_, err := w.svc.CreateRepository(w.dl(), req(key), ops.CreateSpec{Name: "Arch", Directory: "arch", Location: extID, Consent: c})
		return err
	}
	var ref *policy.Refusal
	if err := spec("r1", ops.Consent{}); !errors.As(err, &ref) || ref.Problem != problem.StorageConfirmationRequired || ref.Token == "" || len(ref.Risks) != 1 || ref.Risks[0] != policy.RiskNonDefault {
		t.Fatalf("no token: %v", err)
	}
	token := ref.Token
	rejected := func(stage string) int {
		n := 0
		for _, e := range w.audit("create_repository", "rejected") {
			if e.FailureStage == stage {
				n++
			}
		}
		return n
	}
	if rejected("risk_confirmation") != 1 {
		t.Fatalf("the refusal was not audited: %v", w.audit("", ""))
	}
	if err := spec("r2", ops.Consent{Token: "v1.stale", Acknowledged: []string{"non_default_location"}}); !errors.As(err, &ref) || ref.Problem != problem.StorageAssessmentStale {
		t.Fatalf("stale: %v", err)
	}
	if err := spec("r3", ops.Consent{Token: token}); !errors.As(err, &ref) || ref.Problem != problem.StorageConfirmationRequired {
		t.Fatalf("no acknowledgement: %v", err)
	}
	if rejected("assessment_stale") != 1 || rejected("risk_confirmation") != 2 {
		t.Fatalf("audit %v", w.audit("create_repository", "rejected"))
	}
	for _, e := range w.audit("create_repository", "rejected") {
		if !strings.Contains(string(e.DetailsJSON), "assessment_token_present") {
			t.Errorf("details %s", e.DetailsJSON)
		}
		if e.TargetName == "" {
			t.Errorf("a refused create has no name: %+v", e)
		}
	}
	if w.incomplete() != 0 || w.journal("r1") != nil || w.journal("r3") != nil {
		t.Fatal("a refusal before the journal began wrote a journal row")
	}
	got, err := w.svc.CreateRepository(w.dl(), req("r4"), ops.CreateSpec{Name: "Arch", Directory: "arch", Location: extID, Consent: ops.Consent{Token: token, Acknowledged: []string{"non_default_location"}}})
	if err != nil || len(got.Acknowledged) != 1 || got.Repository.Location != extID {
		t.Fatalf("admitted: %+v %v", got, err)
	}
	// A server-internal actor is not asked.
	if _, err := w.svc.CreateRepository(w.dl(), ops.Request{RequestID: "r5", Actor: "server:test"}, ops.CreateSpec{Name: "Two", Directory: "two", Location: extID}); err != nil {
		t.Fatalf("server actor: %v", err)
	}
}

func TestCreateUnsupportedTargetIsRefusedBeforeConsent(t *testing.T) {
	w := newWorld(t)
	// A target the sample cannot be taken for (a file in the way) is unknown.
	if err := os.WriteFile(filepath.Join(w.root, "blocked"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var ref *policy.Refusal
	_, err := w.create("u1", "Blocked", "blocked", ops.Consent{Token: "x"})
	if !errors.As(err, &ref) || ref.Stage != "storage_support" {
		t.Fatalf("blocked target: %v", err)
	}
	if len(w.audit("create_repository", "rejected")) != 1 {
		t.Fatalf("audit %v", w.audit("", ""))
	}
}

func TestUnavailableProofIsTheOnlyWayToReconnect(t *testing.T) {
	w := newWorld(t)
	moved := filepath.Join(w.root, "moved")
	// The original is online: nothing to reconnect.
	_, err := w.svc.ReconnectRepository(w.dl(), req("rc1"), w.one, ops.ReconnectDest{Location: w.loc, Path: moved})
	if !errors.Is(err, policy.ErrOriginalOnline) {
		t.Fatalf("online: %v", err)
	}
	// Move the tree; the original is now positively absent.
	if err := os.Rename(w.oneDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachOffline {
		t.Fatalf("reachability %s", r.Reachability)
	}
	got, err := w.svc.ReconnectRepository(w.dl(), req("rc2"), w.one, ops.ReconnectDest{Location: w.loc, Path: moved})
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if got.Repository.Path != moved || got.Repository.Reachability != storage.ReachActive || got.Receipt.Kind != storage.KindReconnectRepository || got.Receipt.Status != "completed" {
		t.Fatalf("answer %+v", got)
	}
	if len(w.audit("update_repository_location", "succeeded")) != 1 {
		t.Fatalf("audit %v", w.audit("", ""))
	}
	if !w.coord.Owns(access.KindRepository, moved) {
		t.Error("the claim of the new path is not held")
	}
	// The same key replays; the row already at the new path is not "online".
	again, err := w.svc.ReconnectRepository(w.dl(), req("rc2"), w.one, ops.ReconnectDest{Location: w.loc, Path: moved})
	if err != nil || !again.Receipt.Replayed {
		t.Fatalf("replay %+v %v", again, err)
	}
	if _, err := w.svc.ReconnectRepository(w.dl(), req("rc2"), w.one, ops.ReconnectDest{Location: w.loc, Path: filepath.Join(w.root, "other")}); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Fatalf("another destination under the key: %v", err)
	}
}

func TestReconnectRefusals(t *testing.T) {
	w := newWorld(t)
	moved := filepath.Join(w.root, "moved")
	if err := os.Rename(w.oneDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	// A destination that holds another identity.
	w.looseTree(filepath.Join(w.root, "elsewhere"), id.Nth(3002), "Else")
	if _, err := w.svc.ReconnectRepository(w.dl(), req("x1"), w.one, ops.ReconnectDest{Location: w.loc, Path: filepath.Join(w.root, "elsewhere")}); !errors.Is(err, ops.ErrRepositoryIDMismatch) {
		t.Errorf("another identity: %v", err)
	}
	// A destination with no marker.
	if _, err := w.svc.ReconnectRepository(w.dl(), req("x2"), w.one, ops.ReconnectDest{Location: w.loc, Path: filepath.Join(w.root, "nothing")}); !errors.Is(err, ops.ErrRepositoryMarkerInvalid) {
		t.Errorf("no marker: %v", err)
	}
	// The primary is protected.
	if _, err := w.svc.ReconnectRepository(w.dl(), req("x3"), w.primary, ops.ReconnectDest{Location: w.loc, Path: moved}); err == nil {
		t.Error("the primary was reconnected")
	}
	if _, err := w.svc.ReconnectRepository(w.dl(), req("x4"), id.Nth(99), ops.ReconnectDest{Location: w.loc, Path: moved}); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Errorf("unknown: %v", err)
	}
}
