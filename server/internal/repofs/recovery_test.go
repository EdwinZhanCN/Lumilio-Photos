package repofs_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
)

func studioRec(asset id.ID, hash string) string {
	return `{"version":1,"asset_id":"` + asset.String() + `","source":{"storage_path":"inbox/p.jpg","file_size":9,"hash":"` + hash + `"}}`
}

// A Repository directory as storage-recovery-items recorded it: a studio
// record, a failed upload, a staged file in work/, an unknown child, a log,
// trash, a sidecar, the cache.
func populate(t *testing.T, f *repofstest.Fixture) {
	t.Helper()
	f.Write(t, ".lumilio/user/studio/"+id.Nth(200).String()+".lumilio-sidecar", studioRec(id.Nth(200), strings.Repeat("a", 64)), 0o644)
	f.Write(t, ".lumilio/user/studio/"+id.Nth(201).String()+".lumilio-sidecar", `{"version":2,"asset_id":"x"}`, 0o644)
	f.Write(t, ".lumilio/user/assets/inbox/p.jpg.json", "{}", 0o644)
	f.Write(t, ".lumilio/user/stray.txt", "x", 0o644)
	f.Write(t, ".lumilio/quarantine/uploads/"+id.Nth(210).String()+"/abandoned.part", "part", 0o600)
	f.Write(t, ".lumilio/work/uploads/"+id.Nth(211).String()+"/abandoned.part", "wp", 0o600)
	f.Write(t, ".lumilio/work/tmp/"+id.Nth(212).String(), "tmp", 0o600)
	f.Write(t, ".lumilio/unknown-child/opaque.bin", "?", 0o644)
	f.Write(t, ".lumilio/.lumilio-tmp-volume-probe-1-a", "", 0o644)
	f.Write(t, ".lumilio/trash/files/"+id.Nth(220).String()+"/p.jpg", "abcd", 0o600)
	f.Write(t, ".lumilio/trash/info/"+id.Nth(220).String()+".json", "{}", 0o600)
	f.Write(t, ".lumilio/trash/loose", "x", 0o600)
	f.Write(t, ".lumilio/logs/operations.log", "12345", 0o644)
}

func planInput(f *repofstest.Fixture, ev repofs.RecoveryEvent) repofs.PlanInput {
	return repofs.PlanInput{Event: ev, Actor: "system", SourceRepositoryID: f.Repo.ID, RepositoryID: f.Repo.ID, Now: time.Date(2026, 12, 9, 10, 0, 0, 0, local8)}
}

func TestPlanPreservationInventory(t *testing.T) {
	f := repofstest.New(t, "", "")
	populate(t, f)
	before := repofstest.Snapshot(t, f.Dir)
	plan, err := f.Gen.Lifecycle.PlanPreservation(f.Repo, planInput(f, repofs.EventOpen))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, repofstest.Snapshot(t, f.Dir)) {
		t.Fatal("planning changed the tree")
	}
	rc := plan.Receipt
	if plan.Empty() || rc == nil || rc.Event != repofs.EventOpen || len(plan.Moves) != 2 {
		t.Fatalf("%+v", plan)
	}
	byPath := map[string]repofs.RecoveryItem{}
	for _, it := range rc.Items {
		byPath[it.Path] = it
		if it.ItemID != repofs.RecoveryItemID(rc.ReceiptID, it.Path) {
			t.Errorf("item id of %s", it.Path)
		}
	}
	type want struct {
		class  repofs.StateClass
		disp   repofs.Disposition
		detail string
	}
	cases := map[string]want{
		".lumilio/user/studio/" + id.Nth(200).String() + ".lumilio-sidecar": {repofs.ClassItemStudio, repofs.DispPreserved, ""},
		".lumilio/user/studio/" + id.Nth(201).String() + ".lumilio-sidecar": {repofs.ClassItemStudio, repofs.DispUnreadable, "Studio record version 2"},
		".lumilio/user/stray.txt": {repofs.ClassItemUnknown, repofs.DispPreserved, ""},
		".lumilio/quarantine/uploads/" + id.Nth(210).String() + "/abandoned.part": {repofs.ClassItemStaging, repofs.DispPreserved, ""},
		".lumilio/work/uploads/" + id.Nth(211).String() + "/abandoned.part":       {repofs.ClassItemStaging, repofs.DispMoved, ""},
		".lumilio/work/tmp/" + id.Nth(212).String():                               {repofs.ClassItemTemp, repofs.DispMoved, ""},
		".lumilio/unknown-child/opaque.bin":                                       {repofs.ClassItemUnknown, repofs.DispPreserved, ""},
		".lumilio/.lumilio-tmp-volume-probe-1-a":                                  {repofs.ClassItemUnknown, repofs.DispPreserved, ""},
		".lumilio/trash/loose":                                                    {repofs.ClassItemUnknown, repofs.DispPreserved, ""},
	}
	for p, w := range cases {
		it, ok := byPath[p]
		if !ok || it.Class != w.class || it.Disposition != w.disp || !strings.Contains(it.Detail, w.detail) {
			t.Errorf("%s: %+v", p, it)
		}
	}
	if len(rc.Items) != len(cases) {
		for p := range byPath {
			if _, ok := cases[p]; !ok {
				t.Errorf("unexpected item %s", p)
			}
		}
	}
	if it := byPath[".lumilio/user/studio/"+id.Nth(200).String()+".lumilio-sidecar"]; it.AssetID != id.Nth(200).String() {
		t.Errorf("studio asset: %+v", it)
	}
	if it := byPath[".lumilio/work/tmp/"+id.Nth(212).String()]; it.MovedTo != ".lumilio/quarantine/recovery/"+rc.ReceiptID+"/work/tmp/"+id.Nth(212).String() {
		t.Errorf("moved_to: %s", it.MovedTo)
	}
	// the areas left in place are summarised, not listed
	if rc.Trash != (repofs.Summary{Files: 2, Bytes: 6}) || rc.AssetSidecars.Files != 1 || rc.Logs != (repofs.Summary{Files: 2, Bytes: 5}) || rc.Derived.Files != 1 {
		t.Errorf("summaries: trash %+v sidecars %+v logs %+v derived %+v", rc.Trash, rc.AssetSidecars, rc.Logs, rc.Derived)
	}
}

func TestApplyAndRollbackPreservation(t *testing.T) {
	f := repofstest.New(t, "", "")
	populate(t, f)
	before := repofstest.Snapshot(t, f.Dir)
	lc := f.Gen.Lifecycle
	plan, _ := lc.PlanPreservation(f.Repo, planInput(f, repofs.EventRegisterCopy))
	if err := lc.ApplyPreservation(f.Repo, plan); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	rid := plan.ReceiptID()
	if snap[".lumilio/quarantine/recovery/"+rid+".json"].Mode != mode(0o644) ||
		snap[".lumilio/quarantine/recovery"].Mode.Perm() != mode(0o700) {
		t.Errorf("receipt/dirs modes: %v %v", snap[".lumilio/quarantine/recovery/"+rid+".json"].Mode, snap[".lumilio/quarantine"].Mode)
	}
	if snap[".lumilio/quarantine/recovery/"+rid+"/work/uploads/"+id.Nth(211).String()+"/abandoned.part"].Content != "wp" ||
		snap[".lumilio/quarantine/recovery/"+rid+"/work/tmp/"+id.Nth(212).String()].Content != "tmp" {
		t.Errorf("moves: %v", repofstest.Names(snap))
	}
	if snap[".lumilio/quarantine/recovery/"+rid+"/work/uploads"].Mode.Perm() != mode(0o700) {
		t.Error("moved directories are 0700")
	}
	if _, ok := snap[".lumilio/work/uploads/"+id.Nth(211).String()]; ok {
		t.Error("the emptied session directory stays")
	}
	for name := range snap {
		if strings.Contains(name, ".json.tmp-") {
			t.Errorf("receipt temp left: %s", name)
		}
	}
	// the receipt reads back, and a second Apply of the same plan is idempotent
	rcs, bad, err := lc.ListReceipts(f.Repo)
	if err != nil || len(rcs) != 1 || len(bad) != 0 || rcs[0].ReceiptID != rid || len(rcs[0].Items) != len(plan.Receipt.Items) {
		t.Fatalf("%+v %v %v", rcs, bad, err)
	}
	if err := lc.ApplyPreservation(f.Repo, plan); err != nil {
		t.Fatalf("apply again: %v", err)
	}
	// a later inventory skips the earlier receipt and what it moved
	plan2, err := lc.PlanPreservation(f.Repo, planInput(f, repofs.EventOpen))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range plan2.Receipt.Items {
		if strings.Contains(it.Path, "/quarantine/recovery/") {
			t.Errorf("a receipt or its directory was listed: %s", it.Path)
		}
	}
	if len(plan2.Moves) != 0 {
		t.Errorf("moves again: %+v", plan2.Moves)
	}
	// rollback puts everything back and removes the receipt and the lazily made directories
	if err := lc.RollbackPreservation(f.Repo, plan); err != nil {
		t.Fatal(err)
	}
	after := repofstest.Snapshot(t, f.Dir)
	for name := range after {
		if strings.HasPrefix(name, ".lumilio/quarantine/recovery") {
			t.Errorf("rollback left %s", name)
		}
	}
	for name, n := range before {
		if strings.HasPrefix(name, ".lumilio/work/") || n.Mode.IsRegular() {
			if a, ok := after[name]; !ok || a.Content != n.Content {
				t.Errorf("%s not restored", name)
			}
		}
	}
	if _, ok := after[".lumilio/quarantine/uploads/"+id.Nth(210).String()+"/abandoned.part"]; !ok {
		t.Error("a preserved failed upload was disturbed")
	}
}

func TestApplyFinishesAMoveTheCrashInterrupted(t *testing.T) {
	f := repofstest.New(t, "", "")
	populate(t, f)
	lc := f.Gen.Lifecycle
	plan, _ := lc.PlanPreservation(f.Repo, planInput(f, repofs.EventRegisterCopy))
	if len(plan.Moves) == 0 {
		t.Fatal("no moves planned")
	}
	if err := lc.ApplyPreservation(f.Repo, plan); err != nil {
		t.Fatal(err)
	}
	// the crash left a file under both names
	mv := plan.Moves[0]
	if err := os.MkdirAll(filepath.Dir(filepath.Join(f.Dir, mv.From)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(f.Dir, mv.To), filepath.Join(f.Dir, mv.From)); err != nil {
		t.Fatal(err)
	}
	if err := lc.ApplyPreservation(f.Repo, plan); err != nil {
		t.Fatalf("finishing the move: %v", err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	if _, ok := snap[mv.From]; ok {
		t.Errorf("%s stays beside %s", mv.From, mv.To)
	}
	if _, ok := snap[mv.To]; !ok {
		t.Errorf("%s is gone", mv.To)
	}
	// a different file at the destination is not finished: the move is refused
	other := plan.Moves[len(plan.Moves)-1]
	f.Write(t, other.From, "different", 0o600)
	if err := lc.ApplyPreservation(f.Repo, plan); !errors.Is(err, repofs.ErrDestinationExists) {
		t.Errorf("a different file at the destination: %v", err)
	}
}

func TestPreservationMovesCopyOnAVolumeWithoutLinks(t *testing.T) {
	f := repofstest.New(t, "", "", repofstest.WithLink(noLinkVolume))
	populate(t, f)
	lc := f.Gen.Lifecycle
	plan, _ := lc.PlanPreservation(f.Repo, planInput(f, repofs.EventRegisterCopy))
	before := repofstest.Snapshot(t, f.Dir)
	if err := lc.ApplyPreservation(f.Repo, plan); err != nil {
		t.Fatal(err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	for _, mv := range plan.Moves {
		if _, ok := snap[mv.From]; ok {
			t.Errorf("%s stays", mv.From)
		}
		if snap[mv.To].Content != before[mv.From].Content {
			t.Errorf("%s: %q", mv.To, snap[mv.To].Content)
		}
	}
	if err := lc.RollbackPreservation(f.Repo, plan); err != nil {
		t.Fatal(err)
	}
	for _, mv := range plan.Moves {
		if repofstest.Snapshot(t, f.Dir)[mv.From].Content != before[mv.From].Content {
			t.Errorf("%s not restored", mv.From)
		}
	}
}

func TestPlanPreservationEmptyAndFresh(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	// the init'ed tree holds only the tag and empty logs: a receipt exists, with only counts
	plan, err := lc.PlanPreservation(f.Repo, planInput(f, repofs.EventAdopt))
	if err != nil || plan.Empty() || len(plan.Receipt.Items) != 0 || plan.Receipt.Derived.Files != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	// "none is written when .lumilio/ is absent or empty"
	if err := os_RemoveAll(f.Dir, ".lumilio"); err != nil {
		t.Fatal(err)
	}
	plan, err = lc.PlanPreservation(f.Repo, planInput(f, repofs.EventAdopt))
	if err != nil || !plan.Empty() || !plan.PrivateRootAbsent {
		t.Fatalf("absent: %+v %v", plan, err)
	}
	if err := lc.ApplyPreservation(f.Repo, plan); err != nil {
		t.Errorf("apply of an empty plan: %v", err)
	}
	if err := lc.Init(f.Dir); err != nil {
		t.Fatal(err)
	}
	// a fresh private root made by the registration is removed whole by its rollback
	if err := lc.RollbackPreservation(f.Repo, plan); err != nil {
		t.Fatal(err)
	}
	if _, ok := repofstest.Snapshot(t, f.Dir)[".lumilio"]; ok {
		t.Error("the fresh private root survived")
	}
	// an existing empty .lumilio gives no receipt
	if err := os_Mkdir(f.Dir, ".lumilio"); err != nil {
		t.Fatal(err)
	}
	plan, err = lc.PlanPreservation(f.Repo, planInput(f, repofs.EventOpen))
	if err != nil || !plan.Empty() || plan.PrivateRootAbsent {
		t.Errorf("empty: %+v %v", plan, err)
	}
}

func TestPlanItemLimit(t *testing.T) {
	f := repofstest.New(t, "", "")
	for i := 0; i < repofs.RecoveryItemLimit+7; i++ {
		f.Write(t, ".lumilio/work/tmp/f"+itoa(i), "", 0o600)
	}
	plan, err := f.Gen.Lifecycle.PlanPreservation(f.Repo, planInput(f, repofs.EventStartup))
	if err != nil {
		t.Fatal(err)
	}
	// the move is planned before the item is added: all are moved, 2000 listed
	if len(plan.Receipt.Items) != repofs.RecoveryItemLimit || plan.Receipt.ItemsTruncated != 7 || len(plan.Moves) != repofs.RecoveryItemLimit+7 {
		t.Errorf("%d items, %d truncated, %d moves", len(plan.Receipt.Items), plan.Receipt.ItemsTruncated, len(plan.Moves))
	}
}

func TestReceiptListing(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	mk := func(n uint64, at time.Time) repofs.Receipt {
		return repofs.Receipt{ReceiptID: id.Nth(n).String(), Event: repofs.EventStartup, RecordedAt: at, SourceRepositoryID: f.Repo.ID.String(), RepositoryID: f.Repo.ID.String()}
	}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, rc := range []repofs.Receipt{mk(3, t0.Add(time.Hour)), mk(1, t0), mk(2, t0)} {
		if err := lc.WriteReceipt(f.Repo, rc); err != nil {
			t.Fatal(err)
		}
	}
	// a receipt whose name differs from its id, a bad format, a leftover temp, a directory
	f.Write(t, ".lumilio/quarantine/recovery/"+id.Nth(9).String()+".json", func() string { b, _ := mk(8, t0).Marshal(); return string(b) }(), 0o644)
	f.Write(t, ".lumilio/quarantine/recovery/"+id.Nth(10).String()+".json", `{"format":2}`, 0o644)
	f.Write(t, ".lumilio/quarantine/recovery/"+id.Nth(11).String()+".json.tmp-x", "half", 0o644)
	rcs, bad, err := lc.ListReceipts(f.Repo)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, rc := range rcs {
		order = append(order, rc.ReceiptID)
	}
	if !reflect.DeepEqual(order, []string{id.Nth(1).String(), id.Nth(2).String(), id.Nth(3).String()}) {
		t.Errorf("oldest first, ties by id: %v", order)
	}
	if !reflect.DeepEqual(bad, []string{id.Nth(10).String() + ".json", id.Nth(9).String() + ".json"}) && !reflect.DeepEqual(bad, []string{id.Nth(9).String() + ".json", id.Nth(10).String() + ".json"}) {
		t.Errorf("unreadable: %v", bad)
	}
	// no recovery directory: nothing, no error
	g := repofstest.New(t, "", "")
	if rcs, bad, err := g.Gen.Lifecycle.ListReceipts(g.Repo); err != nil || len(rcs) != 0 || len(bad) != 0 {
		t.Errorf("%v %v %v", rcs, bad, err)
	}
	// a rewrite goes through work/tmp: no temp is left
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") {
			t.Errorf("temp left: %s", name)
		}
	}
}

func TestStudioReassociation(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	old, nw := id.Nth(300), id.Nth(301)
	oldRec := studioRec(old, strings.Repeat("b", 64))
	f.Write(t, ".lumilio/user/studio/"+old.String()+".lumilio-sidecar", oldRec, 0o644)
	rewritten, err := repofs.RewriteStudio([]byte(oldRec), nw, "inbox/new.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if err := lc.PublishStudio(f.Repo, nw, rewritten); err != nil {
		t.Fatal(err)
	}
	// publishing again with the same bytes is accepted; with other bytes it conflicts and nothing moves
	if err := lc.PublishStudio(f.Repo, nw, rewritten); err != nil {
		t.Errorf("same bytes: %v", err)
	}
	if err := lc.PublishStudio(f.Repo, nw, []byte("{}")); !errors.Is(err, repofs.ErrImmutableConflict) {
		t.Errorf("other bytes: %v", err)
	}
	snap := repofstest.Snapshot(t, f.Dir)
	n := snap[".lumilio/user/studio/"+nw.String()+".lumilio-sidecar"]
	if n.Content != string(rewritten) || n.Mode != mode(0o644) {
		t.Errorf("%+v", n)
	}
	if _, ok := snap[".lumilio/user/studio/"+old.String()+".lumilio-sidecar"]; !ok {
		t.Error("the old name was removed before the receipt named the new record")
	}
	if err := lc.RemoveStudio(f.Repo, old); err != nil {
		t.Fatal(err)
	}
	if err := lc.RemoveStudio(f.Repo, old); err != nil {
		t.Errorf("already gone: %v", err)
	}
	if _, ok := repofstest.Snapshot(t, f.Dir)[".lumilio/user/studio/"+old.String()+".lumilio-sidecar"]; ok {
		t.Error("old name remains")
	}
	for name := range repofstest.Snapshot(t, f.Dir) {
		if strings.HasPrefix(name, ".lumilio/work/tmp/") {
			t.Errorf("temp left: %s", name)
		}
	}
}

func TestDeleteRecoveryItem(t *testing.T) {
	f := repofstest.New(t, "", "")
	lc := f.Gen.Lifecycle
	rid := id.Nth(400)
	item := func(class repofs.StateClass, disp repofs.Disposition, p string) repofs.RecoveryItem {
		return repofs.RecoveryItem{Class: class, Path: p, Disposition: disp}
	}
	tid := id.Nth(4).String()
	// the receipt's class and disposition decide (9.3), not where the bytes are
	items := map[string]struct {
		it repofs.RecoveryItem
		ok bool
	}{
		"temp":                   {item(repofs.ClassItemTemp, repofs.DispMoved, ".lumilio/work/tmp/abc"), true},
		"staging":                {item(repofs.ClassItemStaging, repofs.DispPreserved, ".lumilio/quarantine/uploads/"+id.Nth(2).String()+"/f"), true},
		"studio":                 {item(repofs.ClassItemStudio, repofs.DispUnreadable, ".lumilio/user/studio/"+id.Nth(1).String()+".lumilio-sidecar"), true},
		"unknown child":          {item(repofs.ClassItemUnknown, repofs.DispPreserved, ".lumilio/unknown-child/x"), true},
		"unknown user asset":     {item(repofs.ClassItemUnknown, repofs.DispPreserved, ".lumilio/user/assets/stray.txt"), true},
		"unknown recovery notes": {item(repofs.ClassItemUnknown, repofs.DispPreserved, ".lumilio/quarantine/recovery/notes.txt"), true},
		"leftover receipt temp":  {item(repofs.ClassItemUnknown, repofs.DispPreserved, ".lumilio/quarantine/recovery/"+id.Nth(3).String()+".json.tmp-z"), true},
		"moved unknown":          {repofs.RecoveryItem{Class: repofs.ClassItemUnknown, Path: ".lumilio/foo", MovedTo: ".lumilio/quarantine/recovery/" + rid.String() + "/foo", Disposition: repofs.DispMoved}, true},
		"studio reassociated":    {item(repofs.ClassItemStudio, repofs.DispReassociated, ".lumilio/user/studio/"+id.Nth(5).String()+".lumilio-sidecar"), false},
		"trash":                  {item(repofs.ClassItemTrash, repofs.DispPreserved, ".lumilio/trash/files/"+tid+"/p.jpg"), false},
		"sidecars":               {item(repofs.ClassItemAssetSidecars, repofs.DispPreserved, ".lumilio/user/assets/inbox/p.jpg.json"), false},
		"derived":                {item(repofs.ClassItemDerived, repofs.DispPreserved, ".lumilio/cache/CACHEDIR.TAG"), false},
		"logs":                   {item(repofs.ClassItemLogs, repofs.DispPreserved, ".lumilio/logs/operations.log"), false},
	}
	for _, c := range items {
		f.Write(t, c.it.CurrentPath(), "x", 0o644)
	}
	// a symlink under trash/files is an unknown item and goes with a plain Remove
	linkDir := ".lumilio/trash/files/" + id.Nth(6).String()
	if err := os.MkdirAll(filepath.Join(f.Dir, linkDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("x", filepath.Join(f.Dir, linkDir, "l")); err != nil {
		t.Fatal(err)
	}
	items["symlink"] = struct {
		it repofs.RecoveryItem
		ok bool
	}{item(repofs.ClassItemUnknown, repofs.DispPreserved, linkDir+"/l"), true}
	for name, c := range items {
		err := lc.DeleteRecoveryItem(f.Repo, c.it)
		_, exists := repofstest.Snapshot(t, f.Dir)[c.it.CurrentPath()]
		switch {
		case c.ok && err != nil:
			t.Errorf("%s: %v", name, err)
		case !c.ok && !errors.Is(err, repofs.ErrNotDeletable):
			t.Errorf("%s was not refused: %v", name, err)
		case exists == c.ok:
			t.Errorf("%s: deletable=%v but exists=%v", name, c.ok, exists)
		}
	}
	if err := lc.DeleteRecoveryItem(f.Repo, items["temp"].it); err != nil {
		t.Errorf("already gone: %v", err)
	}
	if err := lc.DeleteRecoveryItem(f.Repo, item(repofs.ClassItemUnknown, repofs.DispPreserved, ".lumilio/work")); !errors.Is(err, repofs.ErrNotDeletable) {
		t.Errorf("a directory: %v", err)
	}
	if err := lc.DeleteRecoveryItem(f.Repo, item(repofs.ClassItemUnknown, repofs.DispPreserved, "inbox/a.jpg")); err == nil {
		t.Error("a media path was accepted")
	}
	if b, err := lc.ReadPrivate(f.Repo, mustPrivate(t, ".lumilio/trash/loose-none"), 0); err == nil {
		t.Errorf("read of a missing file: %q", b)
	}
	if _, err := lc.ReadPrivate(f.Repo, media(t, "inbox/a.jpg"), 0); !errors.Is(err, repofs.ErrPathNamespace) {
		t.Errorf("ReadPrivate of a media path: %v", err)
	}
}
