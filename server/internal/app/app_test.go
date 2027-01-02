package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
)

func TestRunServesHealthAndEndsCleanly(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	s := startServer(t, dir)
	s.awaitReady()
	for path, want := range map[string]string{
		"/api/v1/health":       `{"status":"ok","version":"dev"}`,
		"/api/v1/health/live":  `{"status":"ok"}`,
		"/api/v1/health/ready": `{"status":"ok"}`,
		"/api/server":          `{"product":"lumilio-photos","product_version":"dev","contract_version":"1.13","oldest_compatible_contract_version":"1.0"}`,
	} {
		if code, body := s.get(path); code != 200 || strings.TrimSpace(body) != want {
			t.Errorf("GET %s = %d %q, want 200 %s", path, code, body, want)
		}
	}
	if err := s.stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Everything the first run held is released: a second run in the same
	// state starts, which needs the process lock and the catalog again.
	s2 := startServer(t, dir)
	s2.awaitReady()
	if err := s2.stop(); err != nil {
		t.Fatalf("second Run: %v", err)
	}
}

func TestStepsRunInSlotThenRegistrationOrder(t *testing.T) {
	isolate(t)
	var order []string
	add := func(unit string, batch int, slot int) {
		Register(Wiring{Unit: unit, Batch: batch, Wire: func(g *Gen) error {
			return g.Step(slot, unit, func(wait.Deadline) error { order = append(order, unit); return nil })
		}})
	}
	// Registered in an order that is neither the batch's nor the slot's: a
	// later batch in 5.1 runs before an earlier one in 5.2, an earlier batch
	// in 7.2 after a later one in 7.1.
	add("c-step7.1", 30, StepReconcile)
	add("h-step7.2", 5, StepStores)
	add("b-step4-late", 20, StepRecover)
	add("a-step4-early", 10, StepRecover)
	add("d-step2", 40, StepClaim)
	add("e-step6", 5, StepSettle)
	add("g-step5.2", 10, StepWork)
	add("f-step5.1", 50, StepTrash)
	s := startServer(t, t.TempDir())
	s.awaitReady()
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	want := "d-step2 a-step4-early b-step4-late f-step5.1 g-step5.2 e-step6 c-step7.1 h-step7.2"
	if got := strings.Join(order, " "); got != want {
		t.Errorf("steps ran as %q, want %q", got, want)
	}
}

func TestSlotName(t *testing.T) {
	for _, c := range []struct {
		slot int
		want string
	}{
		{StepClaim, "2"}, {StepRecover, "4"}, {StepTrash, "5.1"}, {StepWork, "5.2"},
		{StepSettle, "6"}, {StepReconcile, "7.1"}, {StepStores, "7.2"}, {50, "?50"},
	} {
		if got := slotName(c.slot); got != c.want {
			t.Errorf("slotName(%d) = %q, want %q", c.slot, got, c.want)
		}
	}
}

func TestAFailingStepStopsStartupAndReleasesEverything(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	boom := errors.New("boom")
	Register(Wiring{Unit: "x", Batch: 1, Wire: func(g *Gen) error {
		return g.Step(StepRecover, "fails", func(wait.Deadline) error { return boom })
	}})
	s := startServer(t, dir)
	if err := s.done.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.runErr, boom) || s.starts.Load() != 0 {
		t.Fatalf("Run = %v after %d starts, want boom and no start", s.runErr, s.starts.Load())
	}
	if errors.Is(s.runErr, ErrOwnershipRetained) {
		t.Error("a failed step is a complete generation: it must not retain ownership")
	}
	if want := "startup step 4 (fails)"; !strings.Contains(s.runErr.Error(), want) {
		t.Errorf("Run = %q, want it to name the slot as %q", s.runErr, want)
	}
	// The catalog closed and the lock was released: the same state serves.
	isolate(t)
	s2 := startServer(t, dir)
	s2.awaitReady()
	if err := s2.stop(); err != nil {
		t.Fatal(err)
	}
}

func TestWiringRefusals(t *testing.T) {
	isolate(t)
	for _, slot := range []int{3, 5, 30, 50} {
		if err := (&Gen{}).Step(slot, "no such slot", nil); err == nil {
			t.Errorf("Step(%d) was accepted: it is not a startup slot (DESIGN 8.2)", slot)
		}
	}
	if err := (&Gen{}).Loop("not-on-the-list", nil); err == nil {
		t.Error("a loop off the list of 8.2 was accepted")
	}
	g := &Gen{}
	if err := g.Loop("scan-periodic", nil); err != nil {
		t.Fatal(err)
	}
	if err := g.Loop("scan-periodic", nil); err == nil {
		t.Error("a loop registered twice was accepted")
	}

	Register(Wiring{Unit: "u", Wire: func(*Gen) error { return nil }})
	Register(Wiring{Unit: "u", Wire: func(*Gen) error { return nil }})
	Register(Wiring{Unit: "v"})
	if registerError == nil {
		t.Fatal("two wirings of one unit and a wiring with no Wire function were accepted")
	}
	s := startServer(t, t.TempDir())
	if err := s.done.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		t.Fatal(err)
	}
	if s.runErr == nil || s.starts.Load() != 0 {
		t.Errorf("Run started with a bad registry: %v", s.runErr)
	}
}

// The list is step 8 of DESIGN 8.2, name for name and in its order
// (amendment 565 put classifier-prototypes last).
func TestLoopNamesAreStepEightsList(t *testing.T) {
	want := []string{
		"deriver", "dispatcher", "storage-reconciler", "capacity-monitor", "scan-periodic", "scan-watcher",
		"trash-maintenance", "upload-staging-sweep", "upload-manifest-writer", "lumen-discovery",
		"backup-periodic", "agent-janitor", "artifact-cleaner", "initial-scan-retry", "classifier-prototypes",
		"vector-index", "server-announcer", "meaning-maps",
	}
	if !slices.Equal(LoopNames, want) {
		t.Errorf("LoopNames = %v, want %v (DESIGN 8.2 step 8)", LoopNames, want)
	}
	if err := (&Gen{}).Loop("classifier-prototypes", func(wait.Deadline) {}); err != nil {
		t.Errorf("classifier-prototypes was refused: %v", err)
	}
}

func TestRegisteredLoopsStartInTheListsNames(t *testing.T) {
	isolate(t)
	var started []string
	Register(Wiring{Unit: "scan", Batch: 23, Wire: func(g *Gen) error {
		started = g.StartedLoops()
		return g.Loop("scan-periodic", func(wait.Deadline) {})
	}})
	var after []string
	Register(Wiring{Unit: "zz", Batch: 99, Wire: func(g *Gen) error {
		after = g.StartedLoops()
		return nil
	}})
	s := startServer(t, t.TempDir())
	s.awaitReady()
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(started, ",") != "deriver,dispatcher" {
		t.Errorf("before any unit loop: %v", started)
	}
	if strings.Join(after, ",") != "deriver,dispatcher,scan-periodic" {
		t.Errorf("after scan's loop: %v (names follow the order of 8.2)", after)
	}
}

type fakeRestorer struct {
	applies, completes, rollbacks int
	applyFirst                    bool
	afterComplete                 func()
	rollbackErr                   error
	rollbackFailed                []error
}

func (f *fakeRestorer) Apply(wait.Deadline, string) (bool, error) {
	f.applies++
	return f.applyFirst && f.applies == 1, nil
}
func (f *fakeRestorer) Complete(wait.Deadline, string, *catalog.Reader) error {
	f.completes++
	if f.afterComplete != nil {
		f.afterComplete()
	}
	return nil
}
func (f *fakeRestorer) Rollback(wait.Deadline, string, error) error {
	f.rollbacks++
	return f.rollbackErr
}
func (f *fakeRestorer) InstallFailed(string) {}
func (f *fakeRestorer) RollbackFailed(_ string, cause error) {
	f.rollbackFailed = append(f.rollbackFailed, cause)
}

func TestARestoreRestartsTheGenerationInTheSameProcess(t *testing.T) {
	isolate(t)
	fr := &fakeRestorer{applyFirst: true}
	RegisterRestorer(fr)
	var gens []*Gen
	Register(Wiring{Unit: "backup", Batch: 26, Wire: func(g *Gen) error {
		gens = append(gens, g)
		return nil
	}})
	s := startServer(t, t.TempDir())
	s.awaitReady()
	if len(gens) != 1 || !gens[0].PostRestore {
		t.Fatalf("first generation: %d made, post-restore %v", len(gens), len(gens) == 1 && gens[0].PostRestore)
	}
	gens[0].RequestRestart()
	// The next generation serves in the same process.
	s.awaitStarts(2)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if fr.applies != 2 || fr.completes != 1 || fr.rollbacks != 0 || len(gens) != 2 || gens[1].PostRestore {
		t.Errorf("applies %d completes %d rollbacks %d generations %d", fr.applies, fr.completes, fr.rollbacks, len(gens))
	}
}

func TestAnIncompleteQuiesceRetainsOwnership(t *testing.T) {
	isolate(t)
	Register(Wiring{Unit: "trash", Batch: 25, Wire: func(g *Gen) error {
		g.Quiescer("trash-ops", func(wait.Deadline) error { return errors.New("a file step is hung") })
		return nil
	}})
	// Not t.TempDir: what the server keeps open cannot be removed on Windows.
	dir, err := os.MkdirTemp("", "lumilio-retained-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	s := startServer(t, dir)
	s.awaitReady()
	err = s.stop()
	if !errors.Is(err, ErrOwnershipRetained) {
		t.Fatalf("Run = %v, want ErrOwnershipRetained: nothing may be released after an incomplete quiesce (DESIGN 8.3)", err)
	}
}

func TestSchemasAreHandedInBatchOrder(t *testing.T) {
	isolate(t)
	schemaTable = nil
	RegisterSchema(6, "storage", "S")
	RegisterSchema(4, "auth", "A")
	RegisterSchema(10, "b", "B")
	RegisterSchema(10, "a", "A2")
	RegisterSchema(4, "auth", "A") // the same text twice is one entry
	if registerError != nil {
		t.Fatal(registerError)
	}
	if got := strings.Join(orderedSchemas(), ","); got != "A,S,A2,B" {
		t.Errorf("schemas = %s", got)
	}
	RegisterSchema(4, "auth", "other")
	if registerError == nil {
		t.Error("one schema name with two texts was accepted")
	}
}

func TestThePlaceholderOriginPolicyRefusesClosed(t *testing.T) {
	pol := placeholderOrigin()
	if _, err := pol.Resolve(httpapi.Facts{RemoteAddr: "not an address"}); err == nil {
		t.Error("a request with no peer address resolved")
	}
	o, err := pol.Resolve(httpapi.Facts{RemoteAddr: "[::ffff:10.0.0.1]:80", XForwardedFor: "1.2.3.4"})
	if err != nil || o.ClientIP.String() != "10.0.0.1" {
		t.Errorf("Resolve = %+v, %v: no forwarded header is believed", o, err)
	}
	if pol.Trusted(httpapi.Facts{}, nil) == nil || pol.CORSAllowed("http://a.example") {
		t.Error("the placeholder trusts an origin")
	}
}

func TestAnInstalledOriginPolicyReplacesThePlaceholder(t *testing.T) {
	isolate(t)
	Register(Wiring{Unit: "auth", Batch: 15, Wire: func(g *Gen) error {
		p := placeholderOrigin()
		p.Resolve = func(httpapi.Facts) (httpapi.Origin, error) {
			return httpapi.Origin{}, errors.New("refused by the installed policy")
		}
		g.SetOriginPolicy(p)
		return nil
	}})
	s := startServer(t, t.TempDir())
	s.awaitReady()
	if code, _ := s.get("/api/v1/health/live"); code != 400 {
		t.Errorf("health under a refusing policy = %d, want 400 (the old probes had no exemption)", code)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
}

func TestAFailureAfterCompleteDoesNotRollBack(t *testing.T) {
	isolate(t)
	boom := errors.New("serving failed")
	fr := &fakeRestorer{applyFirst: true}
	RegisterRestorer(fr)
	var g0 *Gen
	fr.afterComplete = func() { g0.fail(boom) }
	Register(Wiring{Unit: "backup", Batch: 26, Wire: func(g *Gen) error { g0 = g; return nil }})
	s := startServer(t, t.TempDir())
	if err := s.done.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.runErr, boom) || fr.rollbacks != 0 || fr.applies != 1 {
		t.Errorf("Run = %v, rollbacks %d, applies %d: want the error, no rollback, no new generation", s.runErr, fr.rollbacks, fr.applies)
	}
}

func TestAFailedRollbackIsRecorded(t *testing.T) {
	isolate(t)
	rb := errors.New("cannot restore the previous catalog")
	fr := &fakeRestorer{applyFirst: true, rollbackErr: rb}
	RegisterRestorer(fr)
	Register(Wiring{Unit: "x", Batch: 1, Wire: func(g *Gen) error {
		return g.Step(StepRecover, "fails", func(wait.Deadline) error { return errors.New("boom") })
	}})
	s := startServer(t, t.TempDir())
	if err := s.done.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.runErr, rb) || len(fr.rollbackFailed) != 1 || !errors.Is(fr.rollbackFailed[0], rb) {
		t.Errorf("Run = %v, recorded %v: want the rollback failure recorded and returned", s.runErr, fr.rollbackFailed)
	}
}

func TestAFailureBeforeTheCoordinatorExistsShutsDownWhatWasMade(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	cfg := testConfig(t, dir)
	cfg.Execution.MemoryMiB = 1 // an invalid budget fails between catalog.Open and access.New
	err := Run(context.Background(), cfg, Options{})
	if err == nil || errors.Is(err, ErrOwnershipRetained) {
		t.Fatalf("Run = %v, want a classified startup error", err)
	}
	// The catalog closed and the lock was released: the same state serves.
	s := startServer(t, dir)
	s.awaitReady()
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
}
