package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// The follower of amendment 425: a new user gives every unowned Repository to
// the Host Owner, in the registering transaction.
func TestHostOwnerFollower(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	p := primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r1")
	if p.DefaultOwner != nil || r.DefaultOwner != nil {
		t.Fatal("a Repository made before any user is unowned")
	}
	first := register(t, d, "alice")
	for _, rid := range []id.ID{p.ID, r.ID} {
		got := read(t, d, repos.ByID(rid)).Repo
		if got.DefaultOwner == nil || *got.DefaultOwner != first {
			t.Fatalf("repository %s owner = %v, want the first user %d", rid, got.DefaultOwner, first)
		}
	}
	// A second user never takes a Repository: the primary pins the Host Owner.
	d.SetNow(epoch.Add(time.Hour))
	register(t, d, "bob")
	if got := read(t, d, repos.ByID(p.ID)).Repo; *got.DefaultOwner != first {
		t.Fatalf("a later user took the primary: %d", *got.DefaultOwner)
	}
	// A Repository still unowned goes to the Host Owner, never to the new user.
	newRepo := write(t, d, repos.Create(store.NewRepository{ID: id.Nth(2003), Name: "n", Path: "/data/r2", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}))
	if newRepo.DefaultOwner != nil {
		t.Fatal("expected an unowned Repository")
	}
	register(t, d, "carol")
	if got := read(t, d, repos.ByID(newRepo.ID)).Repo; got.DefaultOwner == nil || *got.DefaultOwner != first {
		t.Fatalf("unowned Repository went to %v, want the Host Owner %d", got.DefaultOwner, first)
	}
	if got := read(t, d, repos.HostOwner()); got != first {
		t.Fatalf("HostOwner = %d, want %d", got, first)
	}
}

func TestHostOwnerWithoutUsers(t *testing.T) {
	d := open(t)
	if got := read(t, d, repos.HostOwner()); got != 0 {
		t.Fatalf("no user, HostOwner = %d", got)
	}
}

func TestCreateRoleCells(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	// (none): a regular Repository needs the primary first.
	writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2010), Name: "x", Path: "/data/x", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}), storage.ErrPrimaryRepositoryRequired)
	if n := count(t, d, "SELECT COUNT(*) FROM repositories"); n != 0 {
		t.Fatalf("a refusal wrote %d rows", n)
	}
	// An open of an existing tree without a primary is refused (UNKNOWN cell, conservative).
	writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2011), Name: "x", Path: "/data/x", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnOpenExistingRegular, Role: storage.RoleRegular}), storage.ErrPrimaryRepositoryRequired)
	p := primary(t, d, loc)
	if p.Role != storage.RolePrimary || p.Reachability != storage.ReachActive || p.Activity != storage.ActivityIdle {
		t.Fatalf("primary row = %+v", p)
	}
	// primary: another primary, by create or adopt.
	for _, ev := range []storage.RoleEvent{storage.RoleOnCreatePrimary, storage.RoleOnAdoptPrimary} {
		writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2012), Name: "y", Path: "/data/y", Location: loc.ID, Rules: rules, Event: ev, Role: storage.RolePrimary}), storage.ErrPrimaryRepositoryExists)
	}
	// An existing tree opened as the primary is not allowed.
	writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2013), Name: "y", Path: "/data/y", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnOpenExistingPrimary, Role: storage.RolePrimary}), storage.ErrPathNotAllowed)
	// Regular ones by create, open and register-copy.
	for i, ev := range []storage.RoleEvent{storage.RoleOnCreateRegular, storage.RoleOnOpenExistingRegular, storage.RoleOnRegisterCopy} {
		r := repoAt(t, d, uint64(2020+i), loc, "/data/reg"+string(rune('a'+i)), ev, storage.RoleRegular)
		if r.Role != storage.RoleRegular {
			t.Fatalf("%s: role %s", ev, r.Role)
		}
	}
	// A role the table does not give the event is refused: a regular row by create-primary.
	writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2030), Name: "z", Path: "/data/z", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RoleRegular}), storage.ErrPrimaryRepositoryExists)
	// One path, one Repository.
	writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2031), Name: "z", Path: "/data/primary", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}), storage.ErrRepositoryExistsAtPath)
	// A volume that was never measured cannot register a Repository.
	for _, bad := range []storage.VolumeRules{{}, {Case: "sensitive", Norm: "unknown"}, {Case: "weird", Norm: "nfc"}} {
		writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2032), Name: "z", Path: "/data/q", Location: loc.ID, Rules: bad,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}), storage.ErrVolumeUnqualified)
	}
	// The Location must exist.
	writeErr(t, d, repos.Create(store.NewRepository{ID: id.Nth(2033), Name: "z", Path: "/data/q", Location: id.Nth(9999), Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}), storage.ErrStorageLocationNotFound)
	if got := read(t, d, repos.RuntimeFacts()); !got.HasPrimary || !got.HasDefaultLocation {
		t.Fatalf("runtime facts = %+v", got)
	}
}

func TestMaintenanceLifecycle(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	before := write(t, d, repos.BeginMaintenance(r.ID))
	if before.Reachability != storage.ReachActive || before.Activity != storage.ActivityIdle {
		t.Fatalf("BeginMaintenance answers the row as it was: %+v", before)
	}
	got := read(t, d, repos.ByID(r.ID)).Repo
	if got.Reachability != storage.ReachMaintenance || got.Activity != storage.ActivityPausedMaintenance {
		t.Fatalf("row = %s / %s", got.Reachability, got.Activity)
	}
	// A second entry is busy, a reconcile skips, an admission is busy.
	writeErr(t, d, repos.BeginMaintenance(r.ID), storage.ErrRepositoryBusy)
	if rc := write(t, d, repos.Reconcile(r.ID, store.SeenPresentValid, false)); !rc.Skipped || rc.Changed {
		t.Fatalf("reconcile of a maintenance row without ownership: %+v", rc)
	}
	if dec := storage.Upload(got.Repository, storage.WriteFacts{}); dec.Allowed || storage.AdmissionOf(dec) != storage.AdmissionBusy {
		t.Fatalf("a Repository in maintenance admits: %+v", dec)
	}
	// Activity is refused while it is in maintenance.
	writeErr(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h1"), storage.ErrRepositoryBusy)
	// Cut over to another path, still in maintenance.
	ext := externalLocation(t, d, 1002, "/mnt/ext")
	moved := write(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/mnt/ext/r", Location: ext.ID, Rules: &storage.VolumeRules{Case: "insensitive", Norm: "nfd"}}))
	if moved.Path != "/mnt/ext/r" || moved.Location != ext.ID || moved.Rules.Case != "insensitive" || moved.Reachability != storage.ReachMaintenance {
		t.Fatalf("cutover = %+v", moved)
	}
	// End it offline: maintenance-end allows offline, and activity goes idle.
	end := write(t, d, repos.EndMaintenance(r.ID, storage.ReachOffline, store.EndByCommand))
	if end.Reachability != storage.ReachOffline || end.Activity != storage.ActivityIdle {
		t.Fatalf("ended = %s / %s", end.Reachability, end.Activity)
	}
	// Ending a row that is not in maintenance is refused, and so is a cutover.
	writeErr(t, d, repos.EndMaintenance(r.ID, storage.ReachActive, store.EndByCommand), storage.ErrRepositoryBusy)
	writeErr(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/elsewhere", Location: loc.ID}), storage.ErrRepositoryBusy)
	// Rekey-finish returns a maintenance row to active only.
	write(t, d, repos.BeginMaintenance(r.ID))
	writeErr(t, d, repos.EndMaintenance(r.ID, storage.ReachOffline, store.EndByRekey), storage.ErrRepositoryBusy)
	if back := write(t, d, repos.EndMaintenance(r.ID, storage.ReachActive, store.EndByRekey)); back.Reachability != storage.ReachActive {
		t.Fatalf("rekey-finish = %s", back.Reachability)
	}
	// A cutover onto another Repository's path is refused.
	write(t, d, repos.BeginMaintenance(r.ID))
	writeErr(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/data/primary", Location: loc.ID}), storage.ErrRepositoryExistsAtPath)
}

func TestMaintenanceIsBusyWhileActivityIsHeld(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	write(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h1"))
	writeErr(t, d, repos.BeginMaintenance(r.ID), storage.ErrRepositoryBusy)
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Reachability != storage.ReachActive || got.Activity != storage.ActivityImporting {
		t.Fatalf("a refusal changed the row: %s / %s", got.Reachability, got.Activity)
	}
}

func TestReconcileReachability(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	steps := []struct {
		seen    store.Seen
		want    storage.ReachState
		changed bool
	}{
		{store.SeenAbsent, storage.ReachOffline, true},
		{store.SeenAbsent, storage.ReachOffline, false},
		{store.SeenIdentity, storage.ReachIdentityError, true},
		{store.SeenUnreadable, storage.ReachIdentityError, false},
		{store.SeenPresentValid, storage.ReachActive, true},
		{store.SeenOwnershipLost, storage.ReachOffline, true},
		{store.SeenPresentValid, storage.ReachActive, true},
	}
	for i, s := range steps {
		got := write(t, d, repos.Reconcile(r.ID, s.seen, false))
		if got.Repo.Reachability != s.want || got.Changed != s.changed || got.Skipped {
			t.Fatalf("step %d: %s changed=%v skipped=%v, want %s changed=%v", i, got.Repo.Reachability, got.Changed, got.Skipped, s.want, s.changed)
		}
	}
	// A maintenance flag no command owns is released by a pass that holds the lease.
	write(t, d, repos.BeginMaintenance(r.ID))
	if got := write(t, d, repos.Reconcile(r.ID, store.SeenOwnershipLost, true)); !got.Skipped {
		t.Fatal("ownership-lost never claims a maintenance row")
	}
	got := write(t, d, repos.Reconcile(r.ID, store.SeenAbsent, true))
	if got.Skipped || !got.Changed || got.Repo.Reachability != storage.ReachActive || got.Repo.Activity != storage.ActivityIdle {
		t.Fatalf("released = %+v", got)
	}
	writeErr(t, d, repos.Reconcile(id.Nth(9998), store.SeenAbsent, false), storage.ErrRepositoryNotFound)
}

func TestActivityLease(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	got := write(t, d, repos.BeginActivity(r.ID, storage.ActivityProcessing, "h1"))
	if got.Activity != storage.ActivityProcessing || got.Holder != "h1" {
		t.Fatalf("begin = %s %q", got.Activity, got.Holder)
	}
	// A second holder is busy; the wrong holder or activity releases nothing.
	writeErr(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h2"), storage.ErrRepositoryBusy)
	if ok := write(t, d, repos.FinishActivity(r.ID, storage.ActivityProcessing, "h2")); ok {
		t.Fatal("another holder released the lease")
	}
	if ok := write(t, d, repos.FinishActivity(r.ID, storage.ActivityImporting, "h1")); ok {
		t.Fatal("a release of another activity wrote")
	}
	// A stale clear of a later holder's row writes nothing; the holder's own does.
	if ok := write(t, d, repos.StaleClear(r.ID, store.Clear{Holder: "h2"})); ok {
		t.Fatal("a stale clear took another holder's row")
	}
	if ok := write(t, d, repos.FinishActivity(r.ID, storage.ActivityProcessing, "h1")); !ok {
		t.Fatal("the holder could not release")
	}
	if ok := write(t, d, repos.FinishActivity(r.ID, storage.ActivityProcessing, "h1")); ok {
		t.Fatal("a second release wrote (the idle no-op)")
	}
	// Stale clear by token, and a forced clear of whatever is held.
	write(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h3"))
	if ok := write(t, d, repos.StaleClear(r.ID, store.Clear{Holder: "h3"})); !ok {
		t.Fatal("stale clear by token did not write")
	}
	write(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h4"))
	if ok := write(t, d, repos.StaleClear(r.ID, store.Clear{Any: true})); !ok {
		t.Fatal("forced clear did not write")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityIdle || got.Holder != "" {
		t.Fatalf("after clear: %s %q", got.Activity, got.Holder)
	}
	// Only an active Repository takes an activity.
	write(t, d, repos.Reconcile(r.ID, store.SeenAbsent, false))
	writeErr(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h5"), storage.ErrRepositoryBusy)
}

func TestResetHeldAtStartup(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	a := regular(t, d, 2002, loc, "/data/a")
	b := regular(t, d, 2003, loc, "/data/b")
	c := regular(t, d, 2004, loc, "/data/c")
	write(t, d, repos.BeginActivity(a.ID, storage.ActivityImporting, "x"))
	write(t, d, repos.BeginActivity(b.ID, storage.ActivityProcessing, "y"))
	write(t, d, repos.PauseLowSpace(c.ID))
	if n := write(t, d, repos.ResetHeld()); n != 2 {
		t.Fatalf("ResetHeld = %d, want 2", n)
	}
	if got := read(t, d, repos.ByID(c.ID)).Repo; got.Activity != storage.ActivityPausedLowSpace {
		t.Fatalf("a pause survives a restart: %s", got.Activity)
	}
}

func TestCapacityPauseAndResume(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	if !write(t, d, repos.PauseLowSpace(r.ID)) {
		t.Fatal("an idle Repository was not paused")
	}
	got := read(t, d, repos.ByID(r.ID)).Repo
	if got.Activity != storage.ActivityPausedLowSpace {
		t.Fatalf("activity = %s", got.Activity)
	}
	if dec := storage.Upload(got.Repository, storage.WriteFacts{}); storage.AdmissionOf(dec) != storage.AdmissionLowSpace {
		t.Fatalf("admission of a low-space pause = %v", dec)
	}
	if write(t, d, repos.PauseLowSpace(r.ID)) {
		t.Fatal("pausing twice wrote")
	}
	if !write(t, d, repos.ResumeLowSpace(r.ID)) {
		t.Fatal("resume did not write")
	}
	if write(t, d, repos.ResumeLowSpace(r.ID)) {
		t.Fatal("resume of an idle Repository wrote")
	}
	// A held activity is not paused; a manual pause is not resumed by capacity.
	write(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h"))
	if write(t, d, repos.PauseLowSpace(r.ID)) {
		t.Fatal("capacity-short took a held activity")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityImporting || got.Holder != "h" {
		t.Fatalf("a held row changed under PauseLowSpace: %s %q", got.Activity, got.Holder)
	}
	if write(t, d, repos.ResumeManual(r.ID)) {
		t.Fatal("manual resume of a held activity wrote")
	}
	// The holder's release leaves idle; the next look pauses it.
	held := read(t, d, repos.ByID(r.ID)).Repo
	write(t, d, repos.FinishActivity(r.ID, held.Activity, "h"))
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityIdle {
		t.Fatalf("after release: %s", got.Activity)
	}
	if !write(t, d, repos.PauseLowSpace(r.ID)) {
		t.Fatal("the next PauseLowSpace did not pause the released row")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityPausedLowSpace {
		t.Fatalf("next look: %s", got.Activity)
	}
}

func TestDeleteRepositoryRules(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	p := primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	del := func(rid id.ID) error {
		_, err := catalogtestWrite(t, d, func(tx dbTx) (struct{}, error) { return struct{}{}, store.DeleteRepository(tx, rid) })
		return err
	}
	// Only a Repository in maintenance is detached.
	if err := del(r.ID); !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("detach of an active Repository: %v", err)
	}
	// The primary is protected even in maintenance.
	write(t, d, repos.BeginMaintenance(p.ID))
	if err := del(p.ID); !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("detach of the primary: %v", err)
	}
	write(t, d, repos.BeginMaintenance(r.ID))
	if err := del(r.ID); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if got := read(t, d, repos.ByID(r.ID)); got.Found {
		t.Fatal("the row is still there")
	}
	if err := del(r.ID); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Fatalf("second detach: %v", err)
	}
}

func TestUpdateKeepsMachineColumns(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	write(t, d, repos.Reconcile(r.ID, store.SeenAbsent, false))
	got := write(t, d, repos.Update(r.ID, store.Update{Name: "renamed", Config: []byte(`{"a":1}`)}))
	if got.Name != "renamed" || string(got.Config) != `{"a":1}` || got.Reachability != storage.ReachOffline {
		t.Fatalf("update = %+v", got)
	}
	writeErr(t, d, repos.Update(id.Nth(9998), store.Update{Name: "x"}), storage.ErrRepositoryNotFound)
}

func TestListOrderAndByLocation(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	ext := externalLocation(t, d, 1002, "/mnt/e")
	d.SetNow(epoch.Add(time.Minute))
	regular(t, d, 2002, ext, "/mnt/e/a")
	all := read(t, d, repos.List())
	if len(all) != 2 || all[0].ID != id.Nth(2002) {
		t.Fatalf("List is newest first: %v", all)
	}
	if got := read(t, d, repos.ByLocation(ext.ID)); len(got) != 1 || got[0].ID != id.Nth(2002) {
		t.Fatalf("ByLocation = %v", got)
	}
	if got := read(t, d, repos.ByPath("/data/primary")); !got.Found || got.Repo.Role != storage.RolePrimary {
		t.Fatalf("ByPath = %+v", got)
	}
	if got := read(t, d, repos.Primary()); !got.Found {
		t.Fatal("Primary")
	}
}

func TestPrimaryIsInsertedOnlyByTheSetupWrites(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	for _, ev := range []storage.RoleEvent{storage.RoleOnCreatePrimary, storage.RoleOnAdoptPrimary} {
		if _, err := catalogtestWriteLoc(t, d, repos.Create(store.NewRepository{ID: id.Nth(2040), Name: "p", Path: "/data/p", Location: loc.ID, Rules: rules, Event: ev, Role: storage.RolePrimary})); err == nil {
			t.Fatalf("Create accepted a primary by %s", ev)
		}
		if n := count(t, d, "SELECT COUNT(*) FROM repositories"); n != 0 {
			t.Fatalf("Create inserted a primary by %s", ev)
		}
	}
	got := write(t, d, repos.CreatePrimary(store.NewRepository{ID: id.Nth(2041), Name: "p", Path: "/data/p", Location: loc.ID, Rules: rules}))
	if got.Role != storage.RolePrimary {
		t.Fatalf("role = %s", got.Role)
	}
	writeErr(t, d, repos.AdoptPrimary(store.NewRepository{ID: id.Nth(2042), Name: "q", Path: "/data/q", Location: loc.ID, Rules: rules}), storage.ErrPrimaryRepositoryExists)

	d2 := open(t)
	loc2 := defaultLocation(t, d2)
	if got := write(t, d2, repos.AdoptPrimary(store.NewRepository{ID: id.Nth(2043), Name: "a", Path: "/data/a", Location: loc2.ID, Rules: rules})); got.Role != storage.RolePrimary {
		t.Fatalf("adopt role = %s", got.Role)
	}
}

// The list is newest first by the instant the Repository was created, and a
// registered copy carries the creation time of the marker it was copied from, so
// it ties with its original and follows it in insertion order (legacy:
// ORDER BY created_at DESC; addRepository stores config.CreatedAt).
func TestListOrdersByCreationThenInsertion(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	at := epoch.Add(-time.Hour)
	mk := func(n uint64, path string, created time.Time) id.ID {
		return write(t, d, repos.Create(store.NewRepository{ID: id.Nth(n), Name: "same", Path: path, Location: loc.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular, CreatedAt: created})).ID
	}
	// The identifiers sort against the insertion order, so only the insertion
	// order can explain the answer.
	first, second := mk(9002, "/data/a", at), mk(9001, "/data/b", at)
	newest := mk(9003, "/data/c", epoch)
	got := read(t, d, repos.List())
	var order []id.ID
	for _, r := range got {
		if r.Role == storage.RoleRegular {
			order = append(order, r.ID)
		}
	}
	if len(order) != 3 || order[0] != newest || order[1] != first || order[2] != second {
		t.Fatalf("order = %v, want newest, then the two that tie in insertion order", order)
	}
}

// Amendment 487, point 1: an idle Repository that is not active is refused
// busy by repository-reachability's begin-activity and stays idle.
func TestBeginActivityRefusesARowThatIsNotActive(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	for _, seen := range []store.Seen{store.SeenAbsent, store.SeenIdentity} {
		want := write(t, d, repos.Reconcile(r.ID, seen, false)).Repo.Reachability
		for _, act := range []storage.ActivityState{storage.ActivityImporting, storage.ActivityProcessing} {
			_, err := catalogtestWriteLoc(t, d, repos.BeginActivity(r.ID, act, "h"))
			if !errors.Is(err, storage.ErrRepositoryBusy) || !storage.Refused(err) {
				t.Fatalf("%s: begin %s = %v, want the table's busy refusal", want, act, err)
			}
			got := read(t, d, repos.ByID(r.ID)).Repo
			if got.Reachability != want || got.Activity != storage.ActivityIdle || got.Holder != "" {
				t.Fatalf("%s: a refusal changed the row: %s / %s %q", want, got.Reachability, got.Activity, got.Holder)
			}
		}
	}
}

// Amendment 487, point 2: the capacity monitor's capacity-short leaves an idle
// row that is not active idle (`-> idle`), writing nothing.
func TestPauseLowSpaceLeavesAnInactiveIdleRow(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	write(t, d, repos.Reconcile(r.ID, store.SeenAbsent, false))
	before := read(t, d, repos.ByID(r.ID)).Repo
	d.SetNow(before.UpdatedAt.Add(time.Hour)) // a write would stamp a later updated_at
	if write(t, d, repos.PauseLowSpace(r.ID)) {
		t.Fatal("an offline idle row was paused")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityIdle || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("an offline idle row changed: %s, updated %v -> %v", got.Activity, before.UpdatedAt, got.UpdatedAt)
	}
	// The outcome is read from the cell: a cell with no `-> idle` leaves the
	// offline row no outcome to take, an error and no write.
	restore := withActivityCell(t, table.Go(storage.ActivityIdle, storage.ActivityOnCapacityShort, storage.ActivityPausedLowSpace))
	if _, err := catalogtest.Write(t, d, repos.PauseLowSpace(r.ID)); err == nil || storage.Refused(err) {
		t.Fatalf("a cell with no `-> idle`: %v, want the no-outcome error", err)
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityIdle || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("the no-outcome error wrote: %s, updated %v -> %v", got.Activity, before.UpdatedAt, got.UpdatedAt)
	}
	restore()
	// A maintenance pause is refused (answered false), the row as it was.
	write(t, d, repos.Reconcile(r.ID, store.SeenPresentValid, false))
	write(t, d, repos.BeginMaintenance(r.ID))
	if write(t, d, repos.PauseLowSpace(r.ID)) {
		t.Fatal("a maintenance row was paused for low space")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityPausedMaintenance {
		t.Fatalf("maintenance row: %s", got.Activity)
	}
}

// Amendment 487, point 2, the pre-write look: an active idle row the pre-write
// check found not writable is left idle (it returns ErrRepositoryReadOnly
// before any pause, capacity_guard.go:63-64); a writable short volume pauses.
func TestPauseLowSpaceLookPreWrite(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	before := read(t, d, repos.ByID(r.ID)).Repo
	d.SetNow(before.UpdatedAt.Add(time.Hour))
	if write(t, d, repos.PauseLowSpaceLook(r.ID, storage.CapacityLook{PreWrite: true})) {
		t.Fatal("a pre-write look of an unwritable directory paused the row")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityIdle || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("an unwritable pre-write look changed the row: %s, updated %v -> %v", got.Activity, before.UpdatedAt, got.UpdatedAt)
	}
	if !write(t, d, repos.PauseLowSpaceLook(r.ID, storage.CapacityLook{PreWrite: true, Writable: true})) {
		t.Fatal("a writable pre-write look did not pause the row")
	}
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityPausedLowSpace || !got.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("after the pre-write pause: %s, updated %v -> %v", got.Activity, before.UpdatedAt, got.UpdatedAt)
	}
}

// Amendment 488: a `paused / low_space` row that is not active is refused by
// repository-reachability's capacity-recovered column and keeps its pause; an
// active one resumes.
func TestResumeLowSpaceRefusesARowThatIsNotActive(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	for i, seen := range []store.Seen{store.SeenAbsent, store.SeenIdentity} {
		r := regular(t, d, uint64(2002+i), loc, fmt.Sprintf("/data/r%d", i))
		if !write(t, d, repos.PauseLowSpace(r.ID)) {
			t.Fatal("an active idle row was not paused")
		}
		reach := write(t, d, repos.Reconcile(r.ID, seen, false)).Repo.Reachability
		if reach == storage.ReachActive {
			t.Fatalf("seen %d left the row active", seen)
		}
		before := read(t, d, repos.ByID(r.ID)).Repo
		d.SetNow(before.UpdatedAt.Add(time.Hour))
		ok, err := catalogtest.Write(t, d, repos.ResumeLowSpace(r.ID))
		if ok || err != nil {
			t.Fatalf("%s: resume = %v, %v; want false, nil", reach, ok, err)
		}
		got := read(t, d, repos.ByID(r.ID)).Repo
		if got.Reachability != reach || got.Activity != storage.ActivityPausedLowSpace || !got.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("%s: a refused resume changed the row: %s / %s, updated %v -> %v", reach, got.Reachability, got.Activity, before.UpdatedAt, got.UpdatedAt)
		}
		write(t, d, repos.Reconcile(r.ID, store.SeenPresentValid, false))
		if !write(t, d, repos.ResumeLowSpace(r.ID)) {
			t.Fatalf("%s: the row made active again was not resumed", reach)
		}
		if got := read(t, d, repos.ByID(r.ID)).Repo; got.Reachability != storage.ReachActive || got.Activity != storage.ActivityIdle {
			t.Fatalf("%s: after resume: %s / %s", reach, got.Reachability, got.Activity)
		}
	}
}

// withActivityCell replaces one cell of storage.ActivityTable until the
// returned restore runs (or the test ends), to show that a store function
// takes its outcome from the cell. No test of this package runs in parallel.
func withActivityCell(t *testing.T, c table.Cell[storage.ActivityState, storage.ActivityEvent]) (restore func()) {
	t.Helper()
	orig := storage.ActivityTable
	var cells []table.Cell[storage.ActivityState, storage.ActivityEvent]
	for _, s := range orig.States() {
		for _, e := range orig.Events() {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outs, refusal := orig.Step(s, e)
			cell := table.Cell[storage.ActivityState, storage.ActivityEvent]{From: s, Event: e, Next: outs}
			var r *table.Refusal
			if errors.As(refusal, &r) {
				cell.Refuses, cell.Reason = true, r.Reason
			}
			cells = append(cells, cell)
		}
	}
	storage.ActivityTable = table.New("repository-activity", orig.States(), orig.Events(), cells...)
	restore = func() { storage.ActivityTable = orig }
	t.Cleanup(restore)
	return restore
}

// Amendment 487, point 3: a stale clear of a token the pass listed writes
// nothing once the row carries another holder, a pre-write pause or a
// maintenance (`-> s`); an idle row is the cell's refusal. All answer false
// without an error.
func TestStaleClearOfAListedTokenLeavesWhatTheRowBecame(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	listed := store.Clear{Holder: "h1"}
	check := func(step string, act storage.ActivityState, holder string) {
		t.Helper()
		before := read(t, d, repos.ByID(r.ID)).Repo
		d.SetNow(before.UpdatedAt.Add(time.Hour)) // a write would stamp a later updated_at
		if write(t, d, repos.StaleClear(r.ID, listed)) {
			t.Fatalf("%s: the stale clear wrote", step)
		}
		got := read(t, d, repos.ByID(r.ID)).Repo
		if got.Activity != act || got.Holder != holder || !got.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("%s: %s %q (updated %v -> %v), want %s %q unchanged", step, got.Activity, got.Holder, before.UpdatedAt, got.UpdatedAt, act, holder)
		}
	}
	check("idle", storage.ActivityIdle, "")
	write(t, d, repos.BeginActivity(r.ID, storage.ActivityImporting, "h1"))
	write(t, d, repos.FinishActivity(r.ID, storage.ActivityImporting, "h1"))
	write(t, d, repos.BeginActivity(r.ID, storage.ActivityProcessing, "h2"))
	check("a new holder", storage.ActivityProcessing, "h2")
	// `-> s` is the cell's outcome, not a shortcut: a cell without it refuses
	// the clear of the listed token, and nothing is written.
	restore := withActivityCell(t, table.Go(storage.ActivityProcessing, storage.ActivityOnStaleClear, storage.ActivityIdle))
	before := read(t, d, repos.ByID(r.ID)).Repo
	writeErr(t, d, repos.StaleClear(r.ID, listed), storage.ErrRepositoryBusy)
	if got := read(t, d, repos.ByID(r.ID)).Repo; got.Activity != storage.ActivityProcessing || got.Holder != "h2" || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("a refused stale clear changed the row: %s %q", got.Activity, got.Holder)
	}
	restore()
	write(t, d, repos.FinishActivity(r.ID, storage.ActivityProcessing, "h2"))
	write(t, d, repos.PauseLowSpace(r.ID))
	check("a low-space pause", storage.ActivityPausedLowSpace, "")
	write(t, d, repos.ResumeLowSpace(r.ID))
	write(t, d, repos.BeginMaintenance(r.ID))
	check("a maintenance", storage.ActivityPausedMaintenance, "")
}
