package ops_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/ops"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work/states"
)

// photo is a name the scan indexes; its bytes are not read as an image.
const (
	one   = "inbox/one.jpg"
	two   = "inbox/two.jpg"
	deep  = "albums/trip/day1/three.jpg"
	other = "albums/trip/day1/four.jpg"
)

func counters(s scan.Scan) scan.Counters { return s.Counters }

func want(t *testing.T, got, expect scan.Counters) {
	t.Helper()
	if got != expect {
		t.Fatalf("counters = %+v, want %+v", got, expect)
	}
}

func TestFirstScanIndexesAndHashesEveryFile(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put(two, "bytes of two")
	r.put(deep, "bytes of three")
	r.put("inbox/notes.txt", "not media") // an unsupported extension is not indexed
	sid := r.request("")
	got := r.run(sid)
	if got.State != scan.ScanCompleted || got.FinishedAt == nil || got.StartedAt == nil {
		t.Fatalf("scan = %+v", got)
	}
	// seen: inbox, albums, albums/trip, albums/trip/day1 and three files, and
	// the root's own two directories.
	c := counters(got)
	if c.NewEntries != 7 || c.Hashed != 3 || c.Errors != 0 || c.Missing != 0 {
		t.Fatalf("counters = %+v", c)
	}
	e, ok := r.live(one)
	if !ok || e.State != asset.EntryPresent || !e.Bound || r.assetOf(one).IsZero() {
		t.Fatalf("entry one = %+v, %v", e, ok)
	}
	if _, ok := r.row("inbox/notes.txt"); ok {
		t.Fatal("a file with an unsupported extension was indexed")
	}
	if e.Stat.QuickFingerprint == nil || *e.Stat.QuickFingerprintVersion == "" {
		t.Fatalf("a scanned file records its quick fingerprint: %+v", e.Stat)
	}
	// A Windows directory listing has neither.
	if runtime.GOOS != "windows" && (e.Stat.CtimeNS == nil || e.Stat.FileID == nil) {
		t.Fatalf("a scanned file records its change time and identity: %+v", e.Stat)
	}
}

func TestSecondScanChangesNothing(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put(deep, "bytes of three")
	r.run(r.request(""))
	second := r.run(r.request(""))
	want(t, counters(second), scan.Counters{Seen: 6})
}

func TestRemovedFileGoesMissingAndReturnsRestored(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put(two, "bytes of two")
	r.run(r.request(""))
	before := r.assetOf(one)

	r.remove(one)
	gone := r.run(r.request(""))
	if gone.Counters.Missing != 1 {
		t.Fatalf("counters = %+v", gone.Counters)
	}
	if row, ok := r.row(one); !ok || row.State != asset.EntryMissing || !row.Bound {
		t.Fatalf("one is not missing with its Asset: %+v", r.children("inbox"))
	}

	r.put(one, "bytes of one")
	back := r.run(r.request(""))
	if back.Counters.Restored != 1 {
		t.Fatalf("counters = %+v", back.Counters)
	}
	e, ok := r.live(one)
	if !ok || e.State != asset.EntryPresent || r.assetOf(one) != before {
		t.Fatalf("entry after the return = %+v, %v", e, ok)
	}
}

func TestRewrittenFileKeepsItsAssetWhenItHasNoOtherCopy(t *testing.T) {
	r := newRig(t)
	r.put(one, "first bytes")
	r.run(r.request(""))
	before := r.assetOf(one)

	r.put(one, "other bytes entirely")
	got := r.run(r.request(""))
	if got.Counters.Changed != 1 || got.Counters.Hashed != 1 {
		t.Fatalf("counters = %+v", got.Counters)
	}
	if after := r.assetOf(one); after != before {
		t.Fatalf("the Asset changed: %v -> %v", before, after)
	}
}

func TestRemovedDirectoryIsSweptChildrenFirst(t *testing.T) {
	r := newRig(t)
	r.put(deep, "bytes of three")
	r.put(other, "bytes of four")
	r.put(one, "bytes of one")
	r.run(r.request(""))

	r.remove("albums")
	got := r.run(r.request(""))
	if got.Counters.Missing != 2 {
		t.Fatalf("counters = %+v", got.Counters)
	}
	for _, rel := range []string{"albums", "albums/trip", "albums/trip/day1"} {
		if _, ok := r.live(rel); ok {
			t.Fatalf("directory %s is still live", rel)
		}
	}
	if _, ok := r.live(one); !ok {
		t.Fatal("a file outside the removed directory went with it")
	}
}

func TestCopyOfAnAssetIsAMoveWhenTheOriginalVanishes(t *testing.T) {
	r := newRig(t)
	r.put(one, "same bytes")
	r.run(r.request(""))
	// The file is moved: the same bytes at another path, the old path gone.
	r.remove(one)
	r.put(two, "same bytes")
	got := r.run(r.request(""))
	// The sweep counts the old path missing and the hash that binds the new path
	// to the same Asset counts the move: both, as the old scan credited them
	// (legacy: hash.go:300 DeleteMissingRepositoryEntriesForAsset, :322 moved).
	if got.Counters.Moved != 1 || got.Counters.Missing != 1 {
		t.Fatalf("a move counts one missing and one moved: %+v", got.Counters)
	}
	e, ok := r.live(two)
	if !ok || e.State != asset.EntryPresent {
		t.Fatalf("the new path is not present: %+v, %v", e, ok)
	}
	if c, ok := r.row(one); ok {
		t.Fatalf("the old path still has a row: %+v", c)
	}
}

func TestScopedScanWalksOnlyItsSubtree(t *testing.T) {
	r := newRig(t)
	r.put(deep, "bytes of three")
	r.put(one, "bytes of one")
	r.run(r.request(""))
	r.put(other, "bytes of four")
	r.put(two, "bytes of two")
	got := r.run(r.request("albums/trip"))
	if got.Counters.NewEntries != 1 {
		t.Fatalf("counters = %+v", got.Counters)
	}
	if _, ok := r.live(two); ok {
		t.Fatal("a scan of albums/trip indexed inbox/two.jpg")
	}
}

func TestScopeBelowAnUnknownDirectoryNarrowsToTheKnownAncestor(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.run(r.request(""))
	r.put(deep, "bytes of three")
	// albums is not known to the catalog: the scan starts at the root, as the
	// walk of a directory with no catalog ancestors waits for its parent's diff.
	got := r.run(r.request("albums/trip/day1"))
	if got.State != scan.ScanCompleted {
		t.Fatalf("scan = %+v", got)
	}
	if _, ok := r.live(deep); !ok {
		t.Fatal("the file below an unknown directory was not indexed")
	}
}

func TestOneTurnMayEndBeforeTheWalkAndTheNextResumes(t *testing.T) {
	r := newRig(t, func(c *ops.Config) { c.TurnFiles = 1 })
	r.put(one, "bytes of one")
	r.put(deep, "bytes of three")
	r.put(other, "bytes of four")
	sid := r.request("")
	turns := 0
	for {
		turn, err := r.svc.RunTurn(r.dl(), r.repo)
		if err != nil {
			t.Fatal(err)
		}
		turns++
		if !turn.More {
			break
		}
		if turns > 50 {
			t.Fatal("the walk does not end")
		}
	}
	if turns < 3 {
		t.Fatalf("a budget of one file ended the walk in %d turns", turns)
	}
	got, err := r.cat.Get(nil, r.dl(), r.repo, sid)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != scan.ScanCompleted || got.Counters.NewEntries != 7 {
		t.Fatalf("scan = %+v", got)
	}
}

func TestQueuedScanNotYetDueWaits(t *testing.T) {
	r := newRig(t)
	at := epoch.Add(time.Hour)
	if _, err := r.cat.Request(ops.Background, r.dl(), r.repo, scan.Request{Trigger: scan.TriggerSettle, NotBefore: at}); err != nil {
		t.Fatal(err)
	}
	turn, err := r.svc.RunTurn(r.dl(), r.repo)
	if err != nil {
		t.Fatal(err)
	}
	if !turn.More || !turn.NotBefore.Equal(at) || turn.State != scan.ScanQueued {
		t.Fatalf("turn = %+v", turn)
	}
	// The deriver sees it as the next due instant, and not as due work.
	plan := r.derive(epoch)
	if len(plan.Due) != 0 || !plan.Next.Equal(at) {
		t.Fatalf("plan = %+v", plan)
	}
	plan = r.derive(at)
	if len(plan.Due) != 1 || plan.Due[0].Key != r.repo.String() {
		t.Fatalf("plan at the due instant = %+v", plan)
	}
}

func TestCancelledScanEndsAtItsNextTurnAndMarksNothing(t *testing.T) {
	r := newRig(t, func(c *ops.Config) { c.TurnFiles = 1 })
	r.put(one, "bytes of one")
	r.put(deep, "bytes of three")
	sid := r.request("")
	if _, err := r.svc.RunTurn(r.dl(), r.repo); err != nil {
		t.Fatal(err)
	}
	cancelled, err := r.cat.Cancel(r.dl(), r.repo, sid)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.State == scan.ScanCancelled || !cancelled.CancelRequested {
		t.Fatalf("a running scan only has the flag set: %+v", cancelled)
	}
	turn, err := r.svc.RunTurn(r.dl(), r.repo)
	if err != nil {
		t.Fatal(err)
	}
	if turn.More || turn.State != scan.ScanCancelled {
		t.Fatalf("turn = %+v", turn)
	}
}

func TestMissingMarkerEndsTheScanOffline(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put(deep, "bytes of three")
	r.run(r.request(""))
	r.remove(".lumiliorepo")
	r.remove(one)
	// A file that appeared since stays unwalked: the scan reads nothing.
	r.put(two, "bytes of two")
	sid := r.request("")
	got := r.run(sid)
	if got.State != scan.ScanOffline || got.ErrorCode != scan.CodeOffline {
		t.Fatalf("scan = %+v", got)
	}
	want(t, counters(got), scan.Counters{})
	// Nothing was marked missing while the Repository could not be proven.
	for _, rel := range []string{one, deep} {
		if e, ok := r.live(rel); !ok || e.State != asset.EntryPresent {
			t.Fatalf("entry %s = %+v, %v", rel, e, ok)
		}
	}
	for _, rel := range []string{"inbox", "albums", "albums/trip", "albums/trip/day1"} {
		if e, ok := r.live(rel); !ok || e.State == asset.EntryMissing {
			t.Fatalf("directory %s = %+v, %v", rel, e, ok)
		}
	}
	if _, ok := r.row(two); ok {
		t.Fatal("a file the offline scan could not read was indexed")
	}
}

func TestNestedRepositoryAndSymlinkAreNotIndexed(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	r.put("nested/.lumiliorepo", "id: x")
	r.put("nested/in.jpg", "inside another repository")
	// A symlink to a file and a symlink to a directory are never followed and
	// never indexed (legacy: ListUserMediaDirectory).
	for name, target := range map[string]string{"inbox/link.jpg": "one.jpg", "linked": "inbox"} {
		if err := os.Symlink(target, filepath.Join(r.fx.Dir, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	got := r.run(r.request(""))
	for _, rel := range []string{"inbox/link.jpg", "linked"} {
		if _, ok := r.row(rel); ok {
			t.Fatalf("the symlink %s was indexed", rel)
		}
	}
	if _, ok := r.row("nested"); ok {
		t.Fatal("a nested Repository was walked")
	}
	if got.Counters.Errors != 0 {
		t.Fatalf("a nested Repository is expected, not an error: %+v", got.Counters)
	}
}

func TestPeriodicRequestsEveryRepository(t *testing.T) {
	r := newRig(t)
	if err := r.svc.RequestAllPeriodic(r.dl()); err != nil {
		t.Fatal(err)
	}
	got, err := r.cat.Latest(nil, r.dl(), r.repo)
	if err != nil {
		t.Fatal(err)
	}
	if got.Trigger != scan.TriggerPeriodic || got.State != scan.ScanQueued || got.RequestedBy != "" {
		t.Fatalf("scan = %+v", got)
	}
}

func TestInitialScanIsHandedOffOnce(t *testing.T) {
	r := newRig(t)
	if err := r.svc.RetryInitialScans(r.dl()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.cat.Latest(nil, r.dl(), r.repo); err == nil {
		t.Fatal("a scan was queued with no pending initial scan")
	}
	// An open that completed before its scan was queued is the retry's.
	began, err := wr(r.cat, storagestore.Operations{}.Begin(storagestore.BeginRequest{
		Kind: storage.KindOpenRepository, Payload: []byte(`{}`), Actor: "web:user:1", TargetType: "repository", TargetID: r.repo.String(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wr(r.cat, storagestore.Operations{}.Complete(began.Row.OperationID, []byte(`{"repository_id":"`+r.repo.String()+`","initial_scan_queued":false}`), false)); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.RetryInitialScans(r.dl()); err != nil {
		t.Fatal(err)
	}
	got, err := r.cat.Latest(nil, r.dl(), r.repo)
	if err != nil {
		t.Fatal(err)
	}
	if got.Trigger != scan.TriggerManual || got.RequestedBy != ops.InitialScanBy || got.State != scan.ScanQueued {
		t.Fatalf("scan = %+v", got)
	}
	pending, err := r.cat.PendingInitialScans(r.dl())
	if err != nil || len(pending) != 0 {
		t.Fatalf("the hand-off is recorded: %v, %v", pending, err)
	}
	// A second pass queues nothing more: the queued scan is the only one.
	if err := r.svc.RetryInitialScans(r.dl()); err != nil {
		t.Fatal(err)
	}
	list, _ := r.cat.List(nil, r.dl(), r.repo, 10, 0)
	if len(list) != 1 {
		t.Fatalf("scans = %d", len(list))
	}
}

func TestVerificationRoutesAnswerAsTheOldOnesDid(t *testing.T) {
	r := newRig(t)
	rq := ops.Within(r.dl())
	q, err := r.svc.Queue(rq, r.repo.String(), r.alice)
	if err != nil {
		t.Fatal(err)
	}
	if q.Coalesced || q.Scan.State != scan.ScanQueued || q.Scan.Trigger != scan.TriggerManual || q.Scan.RequestedBy != "alice" {
		t.Fatalf("queued = %+v", q)
	}
	again, err := r.svc.Queue(rq, r.repo.String(), r.alice)
	if err != nil || !again.Coalesced || again.Scan.ID != q.Scan.ID {
		t.Fatalf("a second request joins the queued scan: %+v, %v", again, err)
	}
	if _, err := r.svc.Queue(rq, "not-a-uuid", r.alice); err == nil {
		t.Fatal("a malformed Repository id was queued")
	}
	if _, err := r.svc.Queue(rq, id.Nth(9999).String(), r.alice); err == nil {
		t.Fatal("an unknown Repository was queued")
	}
	// A cancel of a queued scan ends it at once.
	c, err := r.svc.Cancel(rq, r.repo.String(), q.Scan.ID.String())
	if err != nil || c.State != scan.ScanCancelled || !c.CancelRequested {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	// A cancel of a finished one is answered as it is.
	c, err = r.svc.Cancel(rq, r.repo.String(), q.Scan.ID.String())
	if err != nil || c.State != scan.ScanCancelled {
		t.Fatalf("second cancel = %+v, %v", c, err)
	}
	if _, err := r.reads.Get(nil, r.dl(), r.repo.String(), id.Nth(9999).String()); err == nil {
		t.Fatal("an unknown scan was found")
	}
	if _, err := r.reads.Latest(nil, r.dl(), id.Nth(9999).String()); err == nil {
		t.Fatal("an unknown Repository has a latest scan")
	}
	list, err := r.reads.List(nil, r.dl(), id.Nth(9999).String(), 0, -3)
	if err != nil || len(list) != 0 {
		t.Fatalf("list of an unknown Repository = %v, %v", list, err)
	}
	if list, err := r.reads.List(nil, r.dl(), r.repo.String(), 0, 0); err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
}

func TestDeriverAsksForARepositoryWithPendingHashOrScanWork(t *testing.T) {
	r := newRig(t)
	if plan := r.derive(epoch); len(plan.Due) != 0 {
		t.Fatalf("nothing to do, plan = %+v", plan)
	}
	sid := r.request("")
	plan := r.derive(epoch)
	if len(plan.Due) != 1 || plan.Due[0].Kind != ops.KindScan || plan.Due[0].Priority != states.Interactive {
		t.Fatalf("a manual scan is interactive work: %+v", plan)
	}
	r.put(one, "bytes of one")
	for {
		turn, err := r.svc.RunTurn(r.dl(), r.repo)
		if err != nil {
			t.Fatal(err)
		}
		if !turn.More {
			break
		}
	}
	// The walk is done and one file waits for its hash: still work, now at the
	// class of a periodic one.
	plan = r.derive(epoch)
	if len(plan.Due) != 1 || plan.Due[0].Priority != states.Background {
		t.Fatalf("plan = %+v", plan)
	}
	r.run(sid)
	if plan := r.derive(epoch); len(plan.Due) != 0 {
		t.Fatalf("plan after the hash = %+v", plan)
	}
}

// A path whose content changes while its Asset keeps another present file
// becomes a new Asset that inherits the first one's albums (legacy: hash.go
// commitHashTx rule 2, copyUserMetadataTx); the detach preview counts the albums
// that hold an Asset of the Repository.
func TestRewrittenCopyBecomesANewAssetInTheSameAlbums(t *testing.T) {
	r := newRig(t)
	r.put(one, "same bytes")
	r.put(two, "same bytes")
	r.run(r.request(""))
	shared := r.assetOf(one)
	if shared.IsZero() || r.assetOf(two) != shared {
		t.Fatalf("two files of one content are one Asset: %v %v", shared, r.assetOf(two))
	}
	sc := owner.Of(r.alice)
	created, err := catalogtest.Write(t, r.d, albumstore.Albums{}.Create(sc, album.NewAlbum{Name: "trip"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, r.d, albumstore.Albums{}.Add(sc, created.ID, shared, 0)); err != nil {
		t.Fatal(err)
	}
	if n, err := r.svc.AlbumCount(nil, r.dl(), r.repo); err != nil || n != 1 {
		t.Fatalf("albums holding an Asset of the Repository = %d, %v", n, err)
	}

	r.put(one, "different bytes")
	got := r.run(r.request(""))
	if got.Counters.Changed != 1 || got.Counters.Hashed != 1 {
		t.Fatalf("counters = %+v", got.Counters)
	}
	fresh := r.assetOf(one)
	if fresh.IsZero() || fresh == shared || r.assetOf(two) != shared {
		t.Fatalf("assets: one %v, two %v, before %v", fresh, r.assetOf(two), shared)
	}
	ms, err := catalogtest.Read(t, r.d, albumstore.Albums{}.OfAsset(sc, fresh))
	if err != nil || len(ms) != 1 {
		t.Fatalf("the new Asset is in the albums of the one it came from: %v, %v", ms, err)
	}
}
