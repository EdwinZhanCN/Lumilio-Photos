package ops_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

// scriptAdmit is a rig's admission of the Repository's handle calls, scripted:
// each call takes the next answer of script (nil admits; an empty script admits
// everything), calls counts the calls, and after runs when an admitted call
// has ended.
type scriptAdmit struct {
	script []error
	calls  int
	after  func()
}

func (a *scriptAdmit) Admit(repofs.Repo) (func(), error) {
	a.calls++
	if len(a.script) > 0 {
		err := a.script[0]
		a.script = a.script[1:]
		if err != nil {
			return nil, err
		}
	}
	return func() {
		if a.after != nil {
			a.after()
		}
	}, nil
}

func newScripted(t *testing.T) (*rig, *scriptAdmit) {
	t.Helper()
	adm := &scriptAdmit{}
	return newRig(t, func(e *repofs.Env) { e.Admit = adm }), adm
}

// consumed fails the test when a scripted answer was not taken: the calls are
// not the ones the test meant.
func (a *scriptAdmit) consumed(t *testing.T) {
	t.Helper()
	if len(a.script) != 0 {
		t.Fatalf("%d scripted answers left", len(a.script))
	}
}

// errRemoval is an ordinary removal error; repofs.ErrBusy is a refusal of the
// Repository (admission, barrier).
var errRemoval = errors.New("injected removal failure")

func (r *rig) hasRecord(trashID id.ID) bool {
	return r.exists(filepath.ToSlash(filepath.Join(".lumilio", "trash", "info", trashID.String()+".json")))
}

func (r *rig) onlyJournal() trash.OperationRow {
	r.t.Helper()
	if len(r.cat.journals) == 0 {
		r.t.Fatal("no journal")
	}
	return *r.cat.journals[len(r.cat.journals)-1]
}

func (r *rig) trashPayload(j trash.OperationRow) trash.TrashPayload {
	r.t.Helper()
	var p trash.TrashPayload
	if err := jsonUnmarshal(j.Payload, &p); err != nil {
		r.t.Fatal(err)
	}
	return p
}

// crashedDelete is a Delete killed right after its journal began, with the
// record of every move staged (F1) and no file moved.
func (r *rig) crashedDelete(ps ...photoRef) trash.TrashPayload {
	r.t.Helper()
	ids := make([]id.ID, 0, len(ps))
	for _, p := range ps {
		ids = append(ids, p.Asset)
	}
	r.cat.afterBegin = func() error { return errCrash }
	if _, err := r.svc.Delete(r.dl(), r.admin(), ids, ""); !errors.Is(err, errCrash) {
		r.t.Fatalf("the crash: %v", err)
	}
	r.cat.afterBegin = nil
	p := r.trashPayload(r.onlyJournal())
	for _, mv := range p.Moves {
		if err := r.fx.Gen.Trash.MakeTrashDir(r.fx.Repo, mv.TrashID); err != nil {
			r.t.Fatal(err)
		}
		if err := r.fx.Gen.Trash.WriteInfo(r.fx.Repo, repofs.TrashRecord{
			TrashID: mv.TrashID, RepositoryID: mv.RepositoryID, OriginalPath: mv.Path, AssetID: mv.AssetID,
			HashAlgorithm: mv.HashAlgorithm, ContentHash: mv.ContentHash, Size: mv.Size, MtimeNs: mv.MtimeNS,
			DeletedAt: p.DeletedAt, Actor: "test",
		}); err != nil {
			r.t.Fatal(err)
		}
		if !r.hasRecord(mv.TrashID) {
			r.t.Fatal("record not staged")
		}
	}
	return p
}

// ---- review finding 1: the loop checks its stop before the first pass ----

type countIncomplete struct {
	*memCatalog
	incomplete int
}

func (c *countIncomplete) Incomplete(rd *catalog.Reader, dl wait.Deadline) ([]trash.OperationRow, error) {
	c.incomplete++
	return c.memCatalog.Incomplete(rd, dl)
}

// `not_started` x M5 -> stopped (QUESTIONS E276): a loop whose stop already
// ended runs no pass (no recovery, no rebuild, no expiry) and is stopped.
func TestAMaintenanceLoopWhoseStopEndedRunsNoPass(t *testing.T) {
	r := newRig(t)
	cat := &countIncomplete{memCatalog: r.cat}
	studio := 0
	svc := ops.New(ops.Config{
		Catalog: cat, Trash: r.fx.Gen.Trash, Scan: r.fx.Scan, Reads: r.fx.Reads, Clock: r.clk, IDs: &seqIDs{}, RetentionDays: 30,
		Studio: func(wait.Deadline, id.ID) error { studio++; return nil },
	})
	stop, cancel := r.dl().WithCancel()
	cancel()
	m := ops.NewMaintenance()
	svc.RunMaintenanceOn(stop, m)
	if cat.incomplete != 0 || studio != 0 {
		t.Fatalf("a pass ran: recovery %d, studio %d", cat.incomplete, studio)
	}
	if m.State() != trash.PassStopped {
		t.Fatalf("machine %s", m.State())
	}
}

// ---- review finding 2: Delete and Restore read the selection in UniqueIDs order ----

func sortedPair(t *testing.T, r *rig) (a, b photoRef) {
	t.Helper()
	a, b = r.photo(r.alice, "d/a.jpg"), r.photo(r.alice, "d/b.jpg")
	if strings.Compare(a.Asset.String(), b.Asset.String()) >= 0 {
		t.Fatal("the fixture's ids are not in creation order")
	}
	return a, b
}

// A request [B, A] decides A first, as the old Delete did over uniqueIDs: B has
// no file (asset_missing) and A is pending_hash (file_changed); the answer is
// A's refusal.
func TestDeleteDecidesTheSelectionInTheOrderOfItsIDs(t *testing.T) {
	r := newRig(t)
	a, b := sortedPair(t, r)
	r.cat.entry(a.Entry).state = asset.EntryPendingHash
	r.setMissing(b.Entry)
	_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{b.Asset, a.Asset}, "")
	if rej := rejection(t, err, trash.ReasonFileChanged); rej.Asset != a.Asset {
		t.Fatalf("rejection %+v", rej)
	}
}

// The journal's target is the first Asset of the sorted selection, for a Delete
// and a Restore named [B, A].
func TestTheJournalTargetIsTheLowestID(t *testing.T) {
	r := newRig(t)
	a, b := sortedPair(t, r)
	if _, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{b.Asset, a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.onlyJournal(); got.Kind != trash.KindTrashAssets || got.TargetID != a.Asset.String() {
		t.Fatalf("delete journal target %s, want %s", got.TargetID, a.Asset)
	}
	if _, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{b.Asset, a.Asset}, ""); err != nil {
		t.Fatal(err)
	}
	if got := r.onlyJournal(); got.Kind != trash.KindRestoreAssets || got.TargetID != a.Asset.String() {
		t.Fatalf("restore journal target %s, want %s", got.TargetID, a.Asset)
	}
}

// ---- review finding 3: recovery checks the stop between two moves ----

// A trash journal of two moves whose stop ends after the first move: the
// second move is not looked at, and the journal stays running for the next
// pass (pass_recover x M5, amendment 070).
func TestTrashRecoveryChecksTheStopBetweenTwoMoves(t *testing.T) {
	r, adm := newScripted(t)
	a, b := sortedPair(t, r)
	p := r.crashedDelete(a, b)
	first, second := p.Moves[0].TrashID, p.Moves[1].TrashID
	dl, cancel := r.dl().WithCancel()
	cancelled := false
	adm.after = func() {
		if !cancelled && !r.hasRecord(first) {
			cancelled = true
			cancel()
			adm.calls = 0
		}
	}
	res := r.svc.Pass(dl)
	if !cancelled {
		t.Fatal("the first move was not recovered")
	}
	if !errors.Is(res.Recover, wait.ErrCancelled) {
		t.Fatalf("recovery: %v", res.Recover)
	}
	if adm.calls != 0 || !r.hasRecord(second) {
		t.Fatalf("the second move was recovered: %d calls, record %v", adm.calls, r.hasRecord(second))
	}
	if j := r.onlyJournal(); j.Status != trash.StatusRunning {
		t.Fatalf("journal %s", j.Status)
	}
}

// The same for a restore journal of two moves.
func TestRestoreRecoveryChecksTheStopBetweenTwoMoves(t *testing.T) {
	r, adm := newScripted(t)
	a, b := sortedPair(t, r)
	r.trashAll(r.admin(), a.Asset, b.Asset)
	r.cat.afterBegin = func() error { return errCrash }
	if _, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset}, ""); !errors.Is(err, errCrash) {
		t.Fatalf("the crash: %v", err)
	}
	r.cat.afterBegin = nil
	dl, cancel := r.dl().WithCancel()
	// The calls of the pass: the open of the Repository, then the two looks
	// of the first move (the trash path, the restored path).
	adm.calls = 0
	adm.after = func() {
		if adm.calls == 3 {
			cancel()
		}
	}
	res := r.svc.Pass(dl)
	if !errors.Is(res.Recover, wait.ErrCancelled) {
		t.Fatalf("recovery: %v", res.Recover)
	}
	if adm.calls != 3 {
		t.Fatalf("calls after the stop: %d", adm.calls-3)
	}
	if j := r.onlyJournal(); j.Status != trash.StatusRunning || j.Phase != trash.PhasePrepared {
		t.Fatalf("journal %s %s", j.Status, j.Phase)
	}
}

// ---- review finding 4: a removal error is ignored, a refusal is not ----

// F4 after a failed write of the record: an ordinary removal error of the
// cleanup is ignored and the Delete is rolled back; a refusal stops the
// rollback, the journal stays running (E14).
func TestTheCleanupOfAFailedRecordWrite(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removal error
		running bool
	}{{"ordinary", errRemoval, false}, {"refused", repofs.ErrBusy, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r, adm := newScripted(t)
			a := r.photo(r.alice, "d/a.jpg")
			r.cat.afterBegin = func() error {
				// MakeTrashDir, WriteInfo, then the cleanup's RemoveRecord.
				adm.script = []error{nil, errors.New("injected write failure"), tc.removal}
				return nil
			}
			_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "")
			rejection(t, err, trash.ReasonMoveFailed)
			adm.consumed(t)
			checkRunning(t, r, tc.running)
		})
	}
}

// F4 after a failed move: the same.
func TestTheCleanupOfAFailedMove(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removal error
		running bool
	}{{"ordinary", errRemoval, false}, {"refused", repofs.ErrBusy, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r, adm := newScripted(t)
			a := r.photo(r.alice, "d/a.jpg")
			r.cat.afterBegin = func() error {
				// MakeTrashDir, WriteInfo, MoveNoReplace, then the cleanup's
				// RemoveRecord.
				adm.script = []error{nil, nil, errors.New("injected move failure"), tc.removal}
				return nil
			}
			_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset}, "")
			rejection(t, err, trash.ReasonMoveFailed)
			adm.consumed(t)
			checkRunning(t, r, tc.running)
			if !r.exists("d/a.jpg") {
				t.Fatal("the file moved")
			}
		})
	}
}

// F5a then F8: the record of a file put back by the rollback is removed; an
// ordinary removal error is ignored and the rollback goes on to its failure
// write; a refusal stops it, the journal stays running (E14).
func TestTheRemovalOfARecordAfterTheFileWentBack(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removal error
		running bool
	}{{"ordinary", errRemoval, false}, {"refused", repofs.ErrBusy, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r, adm := newScripted(t)
			a, b := sortedPair(t, r)
			r.cat.afterBegin = func() error {
				adm.script = []error{
					nil, nil, nil, // a: MakeTrashDir, WriteInfo, MoveNoReplace
					nil, nil, errors.New("injected move failure"), // b fails to move
					nil,        // b's cleanup
					nil,        // a's MoveBack
					tc.removal, // a's RemoveRecord
				}
				return nil
			}
			_, err := r.svc.Delete(r.dl(), r.admin(), []id.ID{a.Asset, b.Asset}, "")
			rejection(t, err, trash.ReasonMoveFailed)
			adm.consumed(t)
			checkRunning(t, r, tc.running)
			if !r.exists("d/a.jpg") || !r.exists("d/b.jpg") {
				t.Fatal("a file is not at its original path")
			}
		})
	}
}

func checkRunning(t *testing.T, r *rig, running bool) {
	t.Helper()
	j := r.onlyJournal()
	if running && j.Status != trash.StatusRunning {
		t.Fatalf("a refused removal: journal %s %s, want running", j.Status, j.Phase)
	}
	if !running && (j.Status != trash.StatusRolledBack || j.Phase != trash.PhaseFailed) {
		t.Fatalf("an ignored removal error: journal %s %s, want rolled back", j.Status, j.Phase)
	}
}

// F10 then F8 in the recovery of a trash journal: a move not done has its record
// removed; an ordinary removal error is ignored and the journal is committed; a
// refusal ends the journal's work for this pass (E11).
func TestTrashRecoveryRemovalErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removal error
		running bool
	}{{"ordinary", errRemoval, false}, {"refused", repofs.ErrBusy, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r, adm := newScripted(t)
			a := r.photo(r.alice, "d/a.jpg")
			p := r.crashedDelete(a)
			// The open, the two looks of the move, then its RemoveRecord.
			adm.script = []error{nil, nil, nil, tc.removal}
			res := r.svc.Pass(r.dl())
			adm.consumed(t)
			if !r.hasRecord(p.Moves[0].TrashID) {
				t.Fatal("the record was removed")
			}
			j := r.onlyJournal()
			if tc.running {
				if j.Status != trash.StatusRunning || !errors.Is(res.Recover, repofs.ErrBusy) {
					t.Fatalf("journal %s, recovery %v", j.Status, res.Recover)
				}
				return
			}
			if j.Status != trash.StatusCompleted || res.Recover != nil {
				t.Fatalf("journal %s, recovery %v", j.Status, res.Recover)
			}
		})
	}
}

// F8 in the recovery of a committed restore: an ordinary removal error is
// ignored and the journal completes; a refusal leaves it catalog_committed for
// the next pass (R12).
func TestRestoreRecoveryRemovalErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		removal error
		running bool
	}{{"ordinary", errRemoval, false}, {"refused", repofs.ErrBusy, true}} {
		t.Run(tc.name, func(t *testing.T) {
			r, adm := newScripted(t)
			a := r.photo(r.alice, "d/a.jpg")
			r.trashAll(r.admin(), a.Asset)
			r.cat.finishRestore = errors.New("writer deadline")
			if _, err := r.svc.Restore(r.dl(), r.admin(), []id.ID{a.Asset}, ""); err != nil {
				t.Fatal(err)
			}
			// The open, the look at the trash path, then its RemoveRecord.
			adm.script = []error{nil, nil, tc.removal}
			r.svc.Pass(r.dl())
			adm.consumed(t)
			j := r.onlyJournal()
			if tc.running && (j.Status != trash.StatusRunning || j.Phase != trash.PhaseCatalogCommitted) {
				t.Fatalf("journal %s %s, want catalog_committed", j.Status, j.Phase)
			}
			if !tc.running && j.Status != trash.StatusCompleted {
				t.Fatalf("journal %s %s, want completed", j.Status, j.Phase)
			}
		})
	}
}
