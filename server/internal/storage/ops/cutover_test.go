package ops_test

import (
	"bytes"
	"errors"
	"io"
	"testing"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/store"
)

// commitBarrier is a committed path or identity change of a Repository: a
// handle whose cutover was read before it is refused from now on (DESIGN 11,
// amendment 530).
func (w *world) commitBarrier(rid id.ID) {
	w.t.Helper()
	b := w.coord.Enter(rid)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		w.t.Fatal(err)
	}
}

// commitDuringNextStamp commits a barrier on rid inside the next stamped read,
// after its sequence was read and before its row is.
func (w *world) commitDuringNextStamp(rid id.ID) {
	w.cat.duringStamp = func() { w.commitBarrier(rid) }
}

// Admit's generation is the cutover of the access.View that read its row: a
// commit before the read is carried (a zero Cutover would not be), and a
// commit after the sequence was read is not (a sequence read after the row
// would be) (DESIGN 11, amendment 530).
func TestAdmitCarriesTheCutoverReadBeforeItsRow(t *testing.T) {
	w := newWorld(t)
	w.commitBarrier(w.one)
	got, err := w.svc.Admit(nil, w.dl(), w.one, 1)
	if err != nil || got.Generation() != 1 {
		t.Fatalf("after a committed barrier: generation %d, %v", got.Generation(), err)
	}
	w.commitDuringNextStamp(w.one)
	got, err = w.svc.Admit(nil, w.dl(), w.one, 1)
	if err != nil || got.Generation() != 1 {
		t.Fatalf("a commit inside the row's snapshot: generation %d, want the sequence read before it (1), %v", got.Generation(), err)
	}
	if w.cat.duringStamp != nil {
		t.Fatal("Admit did not read its row through a stamped read")
	}
	if got, err = w.svc.Admit(nil, w.dl(), w.one, 1); err != nil || got.Generation() != 2 {
		t.Fatalf("the next admission: generation %d, %v", got.Generation(), err)
	}
}

// The recovery's reads after a committed barrier are admitted: openRecovery
// makes its Repo from the row of a stamped read, so the Lifecycle, Scan and
// Reads handles carry the current cutover. A Repo whose row was stamped
// before a commit is refused busy, and the next read is admitted
// (amendment 530).
func TestRecoveryHandlesAfterACommittedBarrierAreAdmitted(t *testing.T) {
	f := newStudioFixture(t)
	f.commitBarrier(f.rid)
	it := inventoryItem(t, f) // ListReceipts, and the Lstat of each item
	if !it.Present {
		t.Fatal("the Studio item's Lstat was refused after a committed barrier")
	}
	if got := f.export(t, it.ItemID); got != studioJSON(f.old, studioHash, 10, "2026/a.jpg") {
		t.Fatalf("export after a committed barrier: %q", got)
	}
	f.cat.content = []assetstore.Entry{{AssetID: id.Nth(4100), Path: "2026/b.jpg"}}
	f.prove(t)
	f.commitBarrier(f.rid)
	if got, err := f.svc.ReassociateStudio(f.dl(), f.rid); err != nil || got.Reassociated != 1 {
		t.Fatalf("reassociate after a committed barrier: %+v %v", got, err)
	}

	f.commitDuringNextStamp(f.rid)
	if _, err := f.svc.Inventory(f.dl(), f.rid); !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("inventory stamped before a commit: %v", err)
	}
	f.commitDuringNextStamp(f.rid)
	err := f.svc.ExportItem(f.dl(), f.rid, it.ItemID, func(ops.RecoveryItem) (io.Writer, error) { return io.Discard, nil })
	if !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("export stamped before a commit: %v", err)
	}
	if _, err := f.svc.Inventory(f.dl(), f.rid); err != nil {
		t.Fatalf("the next read: %v", err)
	}
}

// inventoryItem is the Studio item as Inventory describes it.
func inventoryItem(t *testing.T, f *studioFixture) ops.RecoveryItem {
	t.Helper()
	inv, err := f.svc.Inventory(f.dl(), f.rid)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range inv.Items {
		if it.Class == repofs.ClassItemStudio {
			return it
		}
	}
	t.Fatal("no Studio item")
	return ops.RecoveryItem{}
}

func (f *studioFixture) export(t *testing.T, item string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := f.svc.ExportItem(f.dl(), f.rid, item, func(ops.RecoveryItem) (io.Writer, error) { return &buf, nil }); err != nil {
		t.Fatalf("export: %v", err)
	}
	return buf.String()
}

// reachCatalog answers the Repository's row with the reachability the test
// names; everything else is the studio fixture's catalog.
type reachCatalog struct {
	*studioCatalog
	reach storage.ReachState
}

func (c *reachCatalog) StampedRepository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[store.Found], error) {
	s, err := c.studioCatalog.StampedRepository(r, st, dl, rid)
	if err == nil && s.Value.Found {
		s.Value.Repo.Reachability = c.reach
	}
	return s, err
}

// The recovery reads answer the row's reachability as the old recovery's own
// open did, before any handle (legacy: storage/recovery/service.go:646-668;
// DESIGN 11, amendment 529: LifecycleFS does not decide it, and openRecovery
// makes its own checks): maintenance is busy, every other state that is not
// active is unreachable, with or without a barrier on the Repository. An
// active row under a barrier is refused by the handle's admission, and an
// active row with no barrier is read, its items present.
func TestRecoveryReadsAnswerTheRowsReachability(t *testing.T) {
	f := newStudioFixture(t)
	item := f.item(t).ItemID
	for _, reach := range []storage.ReachState{
		storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline, storage.ReachIdentityError,
		storage.ReachRecoveryRequired, storage.ReachState("unknown"),
	} {
		for _, barrier := range []bool{false, true} {
			cat := &reachCatalog{studioCatalog: f.cat, reach: reach}
			svc := ops.New(ops.Config{
				Catalog: cat, Clock: f.clk, IDs: &id.Sequence{}, Coordinator: f.coord, Lifecycle: f.fs.Lifecycle,
				DefaultPath: f.root, Host: "test-host", Scan: f.scanFS, Reads: f.reads, TokenKey: bytes.Repeat([]byte{7}, 32),
			})
			var b *access.Barrier
			if barrier {
				b = f.coord.Enter(f.rid)
			}
			inv, ierr := svc.Inventory(f.dl(), f.rid)
			eerr := svc.ExportItem(f.dl(), f.rid, item, func(ops.RecoveryItem) (io.Writer, error) { return io.Discard, nil })
			var rerr error
			if !barrier || reach != storage.ReachActive {
				// an active row under a barrier would wait for its lease
				_, rerr = svc.ReassociateStudio(f.dl(), f.rid)
			}
			b.Leave()
			name := string(reach)
			if barrier {
				name += " under a barrier"
			}
			switch {
			case reach == storage.ReachActive && !barrier:
				if ierr != nil || eerr != nil || rerr != nil {
					t.Errorf("%s: %v / %v / %v", name, ierr, eerr, rerr)
				}
				present := false
				for _, it := range inv.Items {
					present = present || (it.ItemID == item && it.Present)
				}
				if !present {
					t.Errorf("%s: the item's Lstat was refused", name)
				}
			case reach == storage.ReachActive:
				for _, err := range []error{ierr, eerr} {
					if !errors.Is(err, repofs.ErrBusy) || errors.Is(err, ops.ErrRecoveryOffline) {
						t.Errorf("%s: %v", name, err)
					}
				}
			case reach == storage.ReachMaintenance:
				for _, err := range []error{ierr, eerr, rerr} {
					if !errors.Is(err, ops.ErrRecoveryOffline) || !errors.Is(err, storage.ErrRepositoryBusy) {
						t.Errorf("%s: %v", name, err)
					}
				}
			default:
				for _, err := range []error{ierr, eerr, rerr} {
					if !errors.Is(err, ops.ErrRecoveryOffline) || errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, repofs.ErrBusy) {
						t.Errorf("%s: %v", name, err)
					}
				}
			}
		}
	}
}

// The work recovery of a start after a committed barrier is admitted: the
// Repositories are read through one stamped read and each Repo carries its
// cutover; a commit after that sequence was read leaves the work for the next
// start (amendment 530).
func TestRecoverWorkAfterACommittedBarrier(t *testing.T) {
	stale := ".lumilio/work/tmp/stale.bin"
	t.Run("committed before", func(t *testing.T) {
		w := newWorld(t)
		w.writeAt(w.oneDir, stale, "x")
		w.commitBarrier(w.one)
		if err := w.svc.RecoverWork(w.dl()); err != nil {
			t.Fatal(err)
		}
		if w.exists(w.oneDir, stale) {
			t.Fatal("the work recovery was refused after a committed barrier")
		}
	})
	t.Run("committed after the sequence was read", func(t *testing.T) {
		w := newWorld(t)
		w.writeAt(w.oneDir, stale, "x")
		w.commitDuringNextStamp(w.one)
		if err := w.svc.RecoverWork(w.dl()); err != nil {
			t.Fatal(err)
		}
		if !w.exists(w.oneDir, stale) {
			t.Fatal("a Repo stamped before the commit was admitted")
		}
		if err := w.svc.RecoverWork(w.dl()); err != nil {
			t.Fatal(err)
		}
		if w.exists(w.oneDir, stale) {
			t.Fatal("the next start did not recover the work")
		}
	})
}

// enterOnFirstAdmit enters a barrier on the Repository at the first admission
// it is asked for, then admits through the coordinator: the barrier is entered
// after the receipts were read (through the Lifecycle handle) and before the
// first item's Lstat (through this Scan handle).
type enterOnFirstAdmit struct {
	coord *access.Coordinator
	rid   id.ID
	b     *access.Barrier
}

func (a *enterOnFirstAdmit) Admit(r repofs.Repo) (func(), error) {
	if a.b == nil {
		a.b = a.coord.Enter(a.rid)
	}
	return a.coord.Admit(r)
}

// An item's Lstat refused by a barrier entered after the receipts were read is
// the read's refusal, busy, not an absent file: Inventory does not answer the
// item missing and the export does not answer it not found (legacy:
// storage/recovery/service.go:659-662; DESIGN INV-52).
func TestRecoveryItemLstatRefusedByABarrierIsBusy(t *testing.T) {
	f := newStudioFixture(t)
	item := f.item(t).ItemID
	for _, name := range []string{"inventory", "export"} {
		adm := &enterOnFirstAdmit{coord: f.coord, rid: f.rid}
		svc := ops.New(ops.Config{
			Catalog: f.cat, Clock: f.clk, IDs: &id.Sequence{}, Coordinator: f.coord, Lifecycle: f.fs.Lifecycle,
			DefaultPath: f.root, Host: "test-host", Scan: repofs.NewScanFS(repofs.Env{Admit: adm}), Reads: f.reads,
			TokenKey: bytes.Repeat([]byte{7}, 32),
		})
		var err error
		if name == "inventory" {
			_, err = svc.Inventory(f.dl(), f.rid)
		} else {
			err = svc.ExportItem(f.dl(), f.rid, item, func(ops.RecoveryItem) (io.Writer, error) { return io.Discard, nil })
		}
		if adm.b == nil {
			t.Fatalf("%s: no Lstat was asked for", name)
		}
		adm.b.Leave()
		if !errors.Is(err, repofs.ErrBusy) || errors.Is(err, ops.ErrItemNotFound) || errors.Is(err, ops.ErrRecoveryOffline) {
			t.Errorf("%s: %v, want busy", name, err)
		}
	}
	if it := f.item(t); it.ItemID != item {
		t.Fatalf("the next read: %+v", it)
	}
}

// The production Catalog's stamped reads carry the cutover read before their
// row: after a real coordinator committed a barrier on the Repository, a
// handle made from StampedRepository's or StampedRepositories' row and Cutover
// is admitted, and the same row with a zero Cutover is refused busy (DESIGN
// 11, amendment 530).
func TestProductionCatalogStampedReadsAreAdmittedAfterACommit(t *testing.T) {
	w := newWorld(t)
	w.commitBarrier(w.one)
	cat := ops.NewCatalog(w.d.Reader(), nil, nil)
	p, err := repofs.ParsePrivate(".lumilio/repository.json")
	if err != nil {
		t.Fatal(err)
	}
	lstat := func(name string, r store.Repo, c repofs.Cutover) {
		t.Helper()
		h := repofs.Repo{ID: r.ID, Location: r.Location, Dir: r.Path, Cutover: c, Reachability: string(r.Reachability),
			Rules: repofs.VolumeRules{Case: repofs.CaseMode(r.Rules.Case), Norm: repofs.Normalization(r.Rules.Norm)}}
		if _, err := w.scanFS.Lstat(h, p); errors.Is(err, repofs.ErrBusy) {
			t.Errorf("%s: refused after a committed barrier: %v", name, err)
		}
		h.Cutover = repofs.Cutover{}
		if _, err := w.scanFS.Lstat(h, p); !errors.Is(err, repofs.ErrBusy) {
			t.Errorf("%s with a zero Cutover: %v, want busy", name, err)
		}
	}

	one, err := cat.StampedRepository(nil, w.coord.Stamper(), w.dl(), w.one)
	if err != nil || !one.Value.Found {
		t.Fatalf("StampedRepository: %+v %v", one, err)
	}
	lstat("StampedRepository", one.Value.Repo, one.Cutover)

	all, err := cat.StampedRepositories(nil, w.coord.Stamper(), w.dl())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range all.Value {
		if r.ID == w.one {
			found = true
			lstat("StampedRepositories", r, all.Cutover)
		}
	}
	if !found {
		t.Fatal("StampedRepositories did not list the Repository")
	}
}
