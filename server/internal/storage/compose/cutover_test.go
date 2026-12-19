package compose_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var cutAudit = storage.AuditInput{Actor: "web:user:1", Action: "update_repository_location", TargetType: "repository",
	ConfirmationType: "update_location", Result: storage.AuditResultSucceeded}

// identity gives the Repository's one entry a change time and file id the way a
// scan does: an observation that finds the file unchanged and records its tuple.
func (w *world) identity(in assetstoretest.Inserted) {
	w.t.Helper()
	ctime, fileID := int64(5), "1:2"
	if err := w.run(func(tx db.Tx) error {
		e, err := (assetstore.Entries{}).Get(tx, in.Entry)
		if err != nil {
			return err
		}
		st := e.Stat
		st.CtimeNS, st.FileID = &ctime, &fileID
		_, err = (assetstore.Entries{}).Observe(tx, e.ID, e.Revision, asset.EntryOnA3Unchanged, assetstore.Observation{Path: e.Path, Stat: st})
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE entry_id = ?1 AND ctime_ns IS NOT NULL AND file_id IS NOT NULL`, in.Entry.String()); n != 1 {
		w.t.Fatalf("the entry records no identity before the move: %d", n)
	}
}

func (w *world) cutOver(audit storage.AuditInput) error {
	w.t.Helper()
	audit.TargetID = w.r1.String()
	_, err := catalogtest.Write(w.t, w.d, compose.CutOverRepository(w.r1, storagestore.Cutover{Path: "/mnt/one", Location: id.Nth(1001)}, audit))
	return err
}

// A relocation re-anchors the scan index in the cutover's own transaction
// (legacy: repo_relocate_observation.go:25-65, repo_reconnect.go:384;
// amendment 477, repository-entry D3): every entry forgets its change time and
// file identity, the running scan ends cancelled, and one full manual scan is
// queued by the lifecycle.
func TestCutOverReanchorsTheScanIndex(t *testing.T) {
	w := newWorld(t)
	w.identity(w.photo(w.r1, "a.jpg", "a"))
	running, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(w.r1, scan.Request{Trigger: scan.TriggerPeriodic}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Begin(w.r1)); err != nil {
		t.Fatal(err)
	}
	w.maintenance(w.r1)
	if err := w.cutOver(cutAudit); err != nil {
		t.Fatalf("cutover: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE repository_id = ?1 AND (ctime_ns IS NOT NULL OR file_id IS NOT NULL)`, w.r1.String()); n != 0 {
		t.Fatalf("%d entries keep an identity of the old volume", n)
	}
	got, err := catalogtest.Read(t, w.d, scanstore.Scans{}.Get(w.r1, running.Scan.ID))
	if err != nil || got.State != scan.ScanCancelled || !got.CancelRequested || got.FinishedAt == nil {
		t.Fatalf("the running scan ends cancelled with the flag and finished_at: %+v, %v", got, err)
	}
	cur, err := catalogtest.Read(t, w.d, scanstore.Scans{}.Current(w.r1))
	if err != nil || cur.Queued == nil || cur.Running != nil {
		t.Fatalf("one queued scan, none running: %+v, %v", cur, err)
	}
	if q := cur.Queued; q.Trigger != scan.TriggerManual || q.RequestedBy != compose.LifecycleScanBy || q.Scope != "" {
		t.Fatalf("queued scan = %+v", q)
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1 AND status = 'queued'`, w.r1.String()); n != 1 {
		t.Fatalf("%d queued scans", n)
	}
}

// A queued scan is widened, not joined by a second: whole Repository, due now,
// its trigger and requester kept (legacy :47-57).
func TestCutOverWidensTheQueuedScan(t *testing.T) {
	w := newWorld(t)
	q, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(w.r1, scan.Request{
		Trigger: scan.TriggerPeriodic, Scope: "2024/trip", RequestedBy: "scheduler", NotBefore: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}))
	if err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE scan_id = ?1 AND scope_path = '2024/trip' AND not_before IS NOT NULL`, q.Scan.ID.String()); n != 1 {
		t.Fatal("the queued scan starts scoped and delayed")
	}
	w.maintenance(w.r1)
	if err := w.cutOver(cutAudit); err != nil {
		t.Fatalf("cutover: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1`, w.r1.String()); n != 1 {
		t.Fatalf("%d scans, want the one widened", n)
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE scan_id = ?1 AND status = 'queued' AND scope_path = '' AND not_before IS NULL
		AND trigger = 'periodic' AND requested_by = 'scheduler'`, q.Scan.ID.String()); n != 1 {
		t.Fatal("the queued scan is not widened to scope '' and not_before NULL with trigger and requester kept")
	}
}

// With nothing queued or running, the relocation queues one manual scan by the
// lifecycle (legacy :58-63).
func TestCutOverQueuesTheLifecycleScan(t *testing.T) {
	w := newWorld(t)
	w.maintenance(w.r1)
	if err := w.cutOver(cutAudit); err != nil {
		t.Fatalf("cutover: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1 AND status = 'queued' AND trigger = 'manual'
		AND requested_by = ?2 AND scope_path = ''`, w.r1.String(), compose.LifecycleScanBy); n != 1 {
		t.Fatal("no single manual lifecycle scan queued")
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1`, w.r1.String()); n != 1 {
		t.Fatalf("%d scans", n)
	}
}

// An audit that cannot be written fails the cutover whole: the running scan,
// the queued scan and the entries' identities are as they were.
func TestCutOverFailingAuditLeavesTheScanIndex(t *testing.T) {
	w := newWorld(t)
	w.identity(w.photo(w.r1, "a.jpg", "a"))
	running, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(w.r1, scan.Request{Trigger: scan.TriggerPeriodic}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Begin(w.r1)); err != nil {
		t.Fatal(err)
	}
	queued, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(w.r1, scan.Request{Trigger: scan.TriggerPeriodic, Scope: "x", RequestedBy: "scheduler"}))
	if err != nil {
		t.Fatal(err)
	}
	w.maintenance(w.r1)
	bad := cutAudit
	bad.Action = "" // ErrAuditInvalid: an action is 1 to 100 bytes
	if err := w.cutOver(bad); err == nil {
		t.Fatal("a refused audit must fail the cutover")
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE repository_id = ?1 AND ctime_ns IS NOT NULL AND file_id IS NOT NULL`, w.r1.String()); n != 1 {
		t.Fatal("the entry lost its identity")
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE scan_id = ?1 AND status = 'walking' AND finished_at IS NULL`, running.Scan.ID.String()); n != 1 {
		t.Fatal("the running scan changed")
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE scan_id = ?1 AND status = 'queued' AND scope_path = 'x'`, queued.Scan.ID.String()); n != 1 {
		t.Fatal("the queued scan changed")
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1`, w.r1.String()); n != 2 {
		t.Fatalf("%d scans, want 2", n)
	}
}
