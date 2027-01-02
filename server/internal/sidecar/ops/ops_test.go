package ops_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/compose"
	"lumilio.dev/server/internal/sidecar/ops"
	"lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
)

// The transaction bodies are sidecar/store's and sidecar/compose's and are
// tested there (Plan, Acknowledge, Locate). What is tested here is the operations' own: the disk
// step of a pass over a real Repository tree, what it hands to the
// acknowledgement, the outcome of a delivery, and the Studio record's checks.

var (
	repoID   = id.Nth(1000) // the id of the repofstest marker, fx.Repo.ID: a handle open reads the marker (amendment 472)
	asset1   = id.Nth(10)
	entry1   = id.Nth(11)
	alice    = owner.UserID(2)
	bob      = owner.UserID(3)
	baseTime = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
)

// fakeCatalog scripts what the operations read and records what they write.
type fakeCatalog struct {
	saved         sidecar.StudioEdit
	savedEdited   bool
	listErr       error
	mirrored      []sidecar.StudioEdit
	mirroredRepo  id.ID
	unread        []id.ID
	mirroredAsked time.Time

	assets   store.DuePage
	removals store.DueRemovals
	targets  map[id.ID][]store.Target
	repos    map[id.ID]storagestore.Repo
	held     map[string]store.Holders // by path key
	owner    owner.UserID
	ownerErr error
	located  compose.Located
	locErr   error
	beginErr error

	acked     []compose.Pass
	ackErr    error
	dueLimits []int
	begun     []string
	ended     []string
	// calls is the order of the request path's reads, and scopes the scope
	// each Locate was given.
	calls   []string
	readers []*catalog.Reader
	scopes  []owner.Scope
	// events is shared with the registry: what the catalog and the registry
	// saw, in order.
	events *[]string
}

func (f *fakeCatalog) DueAssets(_ wait.Deadline, _ time.Time, limit int) (store.DuePage, error) {
	f.dueLimits = append(f.dueLimits, limit)
	return f.assets, nil
}
func (f *fakeCatalog) DueRemovals(wait.Deadline, time.Time, int) (store.DueRemovals, error) {
	return f.removals, nil
}
func (f *fakeCatalog) Targets(_ wait.Deadline, a id.ID) ([]store.Target, error) {
	return f.targets[a], nil
}
func (f *fakeCatalog) Repository(_ access.Stamper, _ wait.Deadline, r id.ID) (access.Stamped[storagestore.Found], error) {
	repo, ok := f.repos[r]
	return access.Stamped[storagestore.Found]{Value: storagestore.Found{Repo: repo, Found: ok}}, nil
}
func (f *fakeCatalog) Holders(_ wait.Deadline, _ id.ID, _, key string, _ id.ID) (store.Holders, error) {
	return f.held[key], nil
}
func (f *fakeCatalog) Acknowledge(_ wait.Deadline, p compose.Pass) (compose.Acknowledged, error) {
	f.acked = append(f.acked, p)
	return compose.Acknowledged{}, f.ackErr
}
func (f *fakeCatalog) OwnerOf(r *catalog.Reader, _ wait.Deadline, _ id.ID) (owner.UserID, error) {
	f.readers = append(f.readers, r)
	f.calls = append(f.calls, "owner")
	return f.owner, f.ownerErr
}
func (f *fakeCatalog) Locate(r *catalog.Reader, _ access.Stamper, _ wait.Deadline, sc owner.Scope, _ id.ID) (access.Stamped[compose.Located], error) {
	f.calls = append(f.calls, "locate")
	f.readers = append(f.readers, r)
	f.scopes = append(f.scopes, sc)
	if f.locErr != nil {
		return access.Stamped[compose.Located]{}, f.locErr
	}
	return access.Stamped[compose.Located]{Value: f.located}, nil
}
func (f *fakeCatalog) SaveStudioEdit(_ wait.Deadline, e sidecar.StudioEdit, edited bool) error {
	f.event("list")
	f.saved, f.savedEdited = e, edited
	return f.listErr
}

func (f *fakeCatalog) MirrorStudioEdits(_ wait.Deadline, repository id.ID, found store.Found) error {
	f.mirrored, f.mirroredRepo, f.mirroredAsked, f.unread = found.Edits, repository, found.Asked, found.Unread
	return nil
}

func (f *fakeCatalog) EditedAssets(_ *catalog.Reader, _ wait.Deadline, _ owner.Scope, q store.EditedQuery) (store.EditedPage, error) {
	return store.EditedPage{Total: q.Limit}, nil
}

func (f *fakeCatalog) event(s string) {
	if f.events != nil {
		*f.events = append(*f.events, s)
	}
}
func (f *fakeCatalog) BeginStudio(_ wait.Deadline, _ id.ID, holder string) error {
	f.begun = append(f.begun, holder)
	f.event("begin")
	return f.beginErr
}
func (f *fakeCatalog) EndStudio(_ wait.Deadline, _ id.ID, holder string) error {
	f.ended = append(f.ended, holder)
	f.event("finish")
	return nil
}

// registry is the generation's holder registry, recording when it registers
// and unregisters against what the catalog saw.
type registry struct {
	events *[]string
	live   map[string]bool
	during []string // the holders live when fn ran
}

func (r *registry) WithActivity(holder string, fn func() error) error {
	if holder == "" || r.live[holder] {
		return errors.New("holder refused")
	}
	r.live[holder] = true
	*r.events = append(*r.events, "register")
	r.during = append(r.during, holder)
	defer func() {
		delete(r.live, holder)
		*r.events = append(*r.events, "unregister")
	}()
	return fn()
}

// countingFiles counts the sidecar writes and deletes that reach the files.
type countingFiles struct {
	ops.Sidecars
	writes, deletes int
}

func (c *countingFiles) WriteSidecar(repo repofs.Repo, entry repofs.Path, rec repofs.SidecarRecord) (repofs.SidecarSkip, error) {
	c.writes++
	return c.Sidecars.WriteSidecar(repo, entry, rec)
}

func (c *countingFiles) DeleteSidecar(repo repofs.Repo, entry repofs.Path) (repofs.SidecarSkip, error) {
	c.deletes++
	return c.Sidecars.DeleteSidecar(repo, entry)
}

// busyFiles refuses every handle, as an access barrier does (INV-52).
type busyFiles struct{}

func (busyFiles) WriteSidecar(repofs.Repo, repofs.Path, repofs.SidecarRecord) (repofs.SidecarSkip, error) {
	return "", repofs.ErrBusy
}
func (busyFiles) DeleteSidecar(repofs.Repo, repofs.Path) (repofs.SidecarSkip, error) {
	return "", repofs.ErrBusy
}
func (busyFiles) WriteStudio(repofs.Repo, id.ID, []byte) error { return repofs.ErrBusy }
func (busyFiles) ReadAll(repofs.Repo, repofs.Path, int64) ([]byte, error) {
	return nil, repofs.ErrBusy
}
func (busyFiles) WithStream(repofs.Repo, repofs.Path, func(io.ReadSeeker, int64, int64) error) error {
	return repofs.ErrBusy
}
func (busyFiles) WithHandle(repofs.Repo, func(repofs.Handle) error) error { return repofs.ErrBusy }

type world struct {
	t      *testing.T
	fx     *repofstest.Fixture
	cat    *fakeCatalog
	clk    *clock.Fake
	svc    *ops.Service
	reg    *registry
	events []string
	reads  ops.StudioReads
	// originals is what the request opens an original with.
	originals ops.Originals
}

type option func(*ops.Config)

func busyRepository(c *ops.Config) { c.Sidecars, c.Reads = busyFiles{}, busyFiles{} }

// counting wraps the files the pass writes with, handing the wrapper out.
func counting(out **countingFiles) option {
	return func(c *ops.Config) {
		*out = &countingFiles{Sidecars: c.Sidecars}
		c.Sidecars = *out
	}
}

func newWorld(t *testing.T, opts ...option) *world {
	t.Helper()
	fx := repofstest.New(t, "", "")
	w := &world{t: t, fx: fx, clk: clock.NewFake(baseTime), cat: &fakeCatalog{
		targets: map[id.ID][]store.Target{},
		repos: map[id.ID]storagestore.Repo{fx.Repo.ID: {Repository: storage.Repository{
			ID: fx.Repo.ID, Path: fx.Dir, Location: id.Nth(1001), Reachability: storage.ReachActive,
			Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		}}},
		held:  map[string]store.Holders{},
		owner: alice,
	}}
	w.cat.events = &w.events
	w.reg = &registry{events: &w.events, live: map[string]bool{}}
	w.reads = fx.Reads
	cfg := ops.Config{Catalog: w.cat, Clock: w.clk, IDs: &id.Sequence{}, Sidecars: fx.Gen.Sidecars, Reads: fx.Reads, Scan: fx.Scan, Records: fx.Reads, Activities: w.reg}
	for _, o := range opts {
		o(&cfg)
	}
	if _, ok := cfg.Reads.(busyFiles); ok {
		w.reads = busyFiles{}
	}
	w.originals = cfg.Reads
	w.svc = ops.New(cfg)
	return w
}

func (w *world) dl() wait.Deadline { return wait.DeliveryProjection.Start(w.clk) }

func (w *world) deliver() work.Outcome {
	return w.svc.Drain(w.dl(), work.Delivery{Kind: compose.Kind, Group: compose.Group, Key: compose.DrainKey})
}

func rating(n int) *int { return &n }

// due is an Asset at revision 1 with the facts given.
func due(facts sidecar.Facts) store.Due {
	return store.Due{Asset: asset1, Revision: 1, UpdatedAt: baseTime.Add(-time.Hour), Facts: facts}
}

func (w *world) queue(d store.Due, targets ...store.Target) {
	w.cat.assets = store.DuePage{Assets: []store.Due{d}}
	w.cat.targets[d.Asset] = targets
}

// target is the present entry a.jpg of the Asset, with its content identity.
func target(path string) store.Target {
	return store.Target{
		Entry: entry1, Repository: repoID, Path: path, State: "present",
		Content: sidecar.Content{HashAlgorithm: sidecar.HashAlgorithm, ContentHash: "0123abcd", Size: 1000},
	}
}

// sidecarFile is the sidecar of a media path, nil when it is not there.
func (w *world) sidecarFile(media string) []byte {
	w.t.Helper()
	p, err := repofs.ParseMedia(media)
	if err != nil {
		w.t.Fatal(err)
	}
	sc, err := repofs.AssetSidecarPath(p)
	if err != nil {
		w.t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(w.fx.Dir, filepath.FromSlash(sc.String())))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return b
}

func (w *world) onlyPass() compose.Pass {
	w.t.Helper()
	if len(w.cat.acked) != 1 {
		w.t.Fatalf("%d acknowledgements", len(w.cat.acked))
	}
	return w.cat.acked[0]
}

// E3 of the outbox, E1 of the entry: a pass writes the sidecar, in the one
// encoding of the model (INV-55), and hands the entry to the acknowledgement.
func TestPassWritesTheSidecarAndHandsItToTheAcknowledgement(t *testing.T) {
	w := newWorld(t)
	facts := sidecar.Facts{Rating: rating(4), Liked: true, Tags: []string{"b", "a", "b"}}
	w.queue(due(facts), target("a.jpg"))
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome %+v", got)
	}
	b := w.sidecarFile("a.jpg")
	rec, err := sidecar.Decode(b)
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, b)
	}
	if rec.Rating == nil || *rec.Rating != 4 || !rec.Liked || len(rec.Tags) != 2 || rec.ContentHash != "0123abcd" || rec.Size != 1000 || !rec.UpdatedAt.Equal(baseTime.Add(-time.Hour)) {
		t.Fatalf("record %+v", rec)
	}
	if again, err := sidecar.Encode(rec); err != nil || string(again) != string(b) {
		t.Fatalf("the model encodes it otherwise: %v\n%s\n%s", err, again, b)
	}
	p := w.onlyPass()
	if len(p.Assets) != 1 || p.Assets[0].Asset != asset1 || p.Assets[0].Revision != 1 || p.Assets[0].Retry != 0 ||
		len(p.Assets[0].Entries) != 1 || p.Assets[0].Entries[0] != (compose.EntryDone{Entry: entry1, Path: "a.jpg"}) {
		t.Fatalf("pass %+v", p)
	}
	// a pass writes the same bytes again at the same revision
	w.queue(due(facts), target("a.jpg"))
	w.deliver()
	if string(w.sidecarFile("a.jpg")) != string(b) {
		t.Fatal("the second pass wrote other bytes")
	}
}

// An entry that already holds the revision at its current path is not touched.
func TestAnEntryThatReachedTheRevisionIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	tg := target("a.jpg")
	tg.Record = &sidecar.EntryRow{Entry: entry1, Asset: asset1, Path: "a.jpg", Revision: 1}
	w.queue(due(sidecar.Facts{Rating: rating(1)}), tg)
	w.deliver()
	if w.sidecarFile("a.jpg") != nil {
		t.Fatal("a reached entry was written")
	}
	if p := w.onlyPass(); len(p.Assets[0].Entries) != 0 {
		t.Fatalf("%+v", p)
	}
}

// Empty facts: the sidecar is removed and the directories it leaves empty.
func TestEmptyFactsRemoveTheSidecar(t *testing.T) {
	w := newWorld(t)
	w.queue(due(sidecar.Facts{Rating: rating(3)}), target("dir/a.jpg"))
	w.deliver()
	if w.sidecarFile("dir/a.jpg") == nil {
		t.Fatal("no sidecar")
	}
	w.cat.acked = nil
	w.queue(due(sidecar.Facts{Rating: rating(0)}), target("dir/a.jpg"))
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome %+v", got)
	}
	if w.sidecarFile("dir/a.jpg") != nil {
		t.Fatal("the sidecar of empty facts is still there")
	}
	if _, err := os.Stat(filepath.Join(w.fx.Dir, ".lumilio", "user", "assets", "dir")); err == nil {
		t.Fatal("the emptied mirror directory is still there")
	}
	if p := w.onlyPass(); len(p.Assets[0].Entries) != 1 || p.Assets[0].Entries[0].Skip != "" {
		t.Fatalf("%+v", p)
	}
}

// A name over the limit is a typed skip; once recorded for the same path it
// holds without another try, whatever the facts.
func TestANameOverTheLimitIsATypedSkipThatHolds(t *testing.T) {
	var files *countingFiles
	w := newWorld(t, counting(&files))
	name := ""
	for len(name) < 250 {
		name += "x"
	}
	name += ".jpg"
	w.queue(due(sidecar.Facts{Liked: true}), target(name))
	w.deliver()
	if p := w.onlyPass(); p.Assets[0].Entries[0].Skip != sidecar.SkipNameTooLong {
		t.Fatalf("%+v", p)
	}
	// the record is behind the next revision, same path: the skip is decided by the path alone
	w.cat.acked = nil
	tried := files.writes
	if tried == 0 {
		t.Fatal("the first pass did not try the name")
	}
	tg := target(name)
	tg.Record = &sidecar.EntryRow{Entry: entry1, Asset: asset1, Path: name, Revision: 1, Skip: sidecar.SkipNameTooLong}
	d := due(sidecar.Facts{Liked: true})
	d.Revision = 2
	w.queue(d, tg)
	w.deliver()
	if p := w.onlyPass(); p.Assets[0].Entries[0].Skip != sidecar.SkipNameTooLong {
		t.Fatalf("%+v", p)
	}
	// held: no write was tried again
	if files.writes != tried {
		t.Fatalf("the held name was tried again: %d writes, %d before", files.writes, tried)
	}
}

// A rename left the old sidecar: removed unless another entry holds that path.
func TestARenameReleasesTheOldSidecarUnlessHeld(t *testing.T) {
	for _, held := range []bool{false, true} {
		w := newWorld(t)
		w.queue(due(sidecar.Facts{Rating: rating(2)}), target("a.jpg"))
		w.deliver()
		// The world's rules say case-sensitive; a volume that folds case (APFS
		// by default) has one sidecar for both names, and no old one to release.
		if w.sidecarFile("A.jpg") != nil {
			t.Skip("the test directory's volume folds case")
		}
		w.cat.acked = nil
		tg := target("A.jpg")
		tg.Record = &sidecar.EntryRow{Entry: entry1, Asset: asset1, Path: "a.jpg", Revision: 1}
		d := due(sidecar.Facts{Rating: rating(2)})
		d.Revision = 2
		w.queue(d, tg)
		w.cat.held["a.jpg"] = store.Holders{Held: held}
		w.deliver()
		if w.sidecarFile("A.jpg") == nil {
			t.Fatalf("held %v: no sidecar at the new path", held)
		}
		if got := w.sidecarFile("a.jpg") != nil; got != held {
			t.Errorf("held %v: the old sidecar is there: %v", held, got)
		}
	}
}

// A missing entry leaves a path another entry holds alone.
func TestAMissingEntryLeavesAHeldPathAlone(t *testing.T) {
	w := newWorld(t)
	tg := target("a.jpg")
	tg.State = "missing"
	w.cat.held["a.jpg"] = store.Holders{Occupied: true}
	w.queue(due(sidecar.Facts{Rating: rating(2)}), tg)
	w.deliver()
	if w.sidecarFile("a.jpg") != nil {
		t.Fatal("a missing entry wrote over a held path")
	}
	if p := w.onlyPass(); len(p.Assets[0].Entries) != 1 {
		t.Fatalf("the entry is still reached: %+v", p)
	}
}

// An entry in a Repository that is not active is left for when it is: the
// Asset is acknowledged with no entry and no retry.
func TestAnInactiveRepositoryIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	r := w.cat.repos[repoID]
	r.Reachability = storage.ReachOffline
	w.cat.repos[repoID] = r
	w.queue(due(sidecar.Facts{Rating: rating(2)}), target("a.jpg"))
	w.deliver()
	p := w.onlyPass()
	if w.sidecarFile("a.jpg") != nil || len(p.Assets[0].Entries) != 0 || p.Assets[0].Retry != 0 {
		t.Fatalf("%+v", p)
	}
}

// E4: a Repository that refuses the handle defers the Asset by the busy retry.
func TestABusyRepositoryDefersTheAsset(t *testing.T) {
	w := newWorld(t, busyRepository)
	w.queue(due(sidecar.Facts{Rating: rating(2)}), target("a.jpg"))
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome %+v", got)
	}
	if p := w.onlyPass(); p.Assets[0].Retry != sidecar.BusyRetry || len(p.Assets[0].Entries) != 0 {
		t.Fatalf("%+v", p)
	}
}

// A content identity the format cannot carry is a failure of the entry, retried
// in a minute; the others go on.
func TestAnEntryThatCannotBeWrittenIsRetriedInAMinute(t *testing.T) {
	w := newWorld(t)
	bad := target("a.jpg")
	bad.Content = sidecar.Content{}
	good := target("b.jpg")
	good.Entry = id.Nth(12)
	w.queue(due(sidecar.Facts{Rating: rating(2)}), bad, good)
	w.deliver()
	p := w.onlyPass()
	if p.Assets[0].Retry != sidecar.FailureRetry || len(p.Assets[0].Entries) != 1 || p.Assets[0].Entries[0].Path != "b.jpg" {
		t.Fatalf("%+v", p)
	}
	if w.sidecarFile("b.jpg") == nil {
		t.Fatal("the entry after the failure was not written")
	}
}

func (w *world) removal(path string, superseded bool) store.DueRemoval {
	return store.DueRemoval{RemovalRow: sidecar.RemovalRow{Repository: repoID, Path: path, UpdatedAt: baseTime}, Superseded: superseded}
}

// asset-sidecar-removal E3: the file is taken away; a superseded removal and a
// held path are dropped with the file left; a busy Repository defers.
func TestRemovals(t *testing.T) {
	w := newWorld(t)
	w.queue(due(sidecar.Facts{Rating: rating(2)}), target("a.jpg"), func() store.Target { t := target("b.jpg"); t.Entry = id.Nth(12); return t }(),
		func() store.Target { t := target("c.jpg"); t.Entry = id.Nth(13); return t }())
	w.deliver()
	w.cat.acked = nil
	w.cat.assets = store.DuePage{}
	w.cat.held["c.jpg"] = store.Holders{Held: true}
	w.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{w.removal("a.jpg", false), w.removal("b.jpg", true), w.removal("c.jpg", false), w.removal("not/a/media/.lumilio/x", false)}}
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome %+v", got)
	}
	if w.sidecarFile("a.jpg") != nil {
		t.Error("a removal left its file")
	}
	if w.sidecarFile("b.jpg") == nil || w.sidecarFile("c.jpg") == nil {
		t.Error("a superseded or held sidecar was removed")
	}
	p := w.onlyPass()
	if len(p.Removals) != 4 {
		t.Fatalf("%+v", p)
	}
	for _, r := range p.Removals {
		if r.Retry != 0 || !r.UpdatedAt.Equal(baseTime) || r.Repository != repoID {
			t.Errorf("%+v", r)
		}
	}
}

func TestABusyRepositoryDefersItsRemovals(t *testing.T) {
	w := newWorld(t, busyRepository)
	w.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{w.removal("a.jpg", false), w.removal("b.jpg", false)}}
	w.deliver()
	p := w.onlyPass()
	if len(p.Removals) != 2 || p.Removals[0].Retry != sidecar.BusyRetry || p.Removals[1].Retry != sidecar.BusyRetry {
		t.Fatalf("%+v", p)
	}
}

// A held path is read through the Repository's volume rule: a rule that cannot
// key the path counts it as held.
func TestAPathTheVolumeRuleCannotKeyIsHeld(t *testing.T) {
	w := newWorld(t)
	// the sidecar is there, written under the rule that keys the path
	w.queue(due(sidecar.Facts{Rating: rating(2)}), target("a.jpg"))
	w.deliver()
	if w.sidecarFile("a.jpg") == nil {
		t.Fatal("the sidecar was not written")
	}
	w.cat.acked, w.cat.assets = nil, store.DuePage{}
	r := w.cat.repos[repoID]
	r.Rules = storage.VolumeRules{}
	w.cat.repos[repoID] = r
	w.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{w.removal("a.jpg", false)}}
	w.deliver()
	if p := w.onlyPass(); len(p.Removals) != 1 || p.Removals[0].Retry != 0 {
		t.Fatalf("%+v", p)
	}
	if w.sidecarFile("a.jpg") == nil {
		t.Fatal("a path the rule cannot key lost its sidecar")
	}
}

// The outcomes of a delivery.
func TestDrainOutcomes(t *testing.T) {
	w := newWorld(t)
	got := w.svc.Drain(w.dl(), work.Delivery{Key: "all:1:1"})
	if want := work.Cancel(ops.UnknownArguments("all:1:1")); got != want {
		t.Errorf("unknown arguments: %+v, want %+v", got, want)
	}
	// nothing due: stale, and nothing is acknowledged
	if got := w.deliver(); got != work.Stale() || len(w.cat.acked) != 0 {
		t.Errorf("nothing due: %+v", got)
	}
	// a pass cut at the batch size asks to run again, with the floor work gives it
	w.queue(due(sidecar.Facts{Rating: rating(1)}), target("a.jpg"))
	w.cat.assets.More = true
	if got := w.deliver(); got != work.More(0) {
		t.Errorf("more: %+v", got)
	}
	if len(w.cat.dueLimits) == 0 || w.cat.dueLimits[len(w.cat.dueLimits)-1] != sidecar.DefaultBatchSize {
		t.Errorf("limits %v", w.cat.dueLimits)
	}
	// a pass that left nothing is done
	w.cat.assets.More = false
	if got := w.deliver(); got != work.Done() {
		t.Errorf("done: %+v", got)
	}
	// a failed acknowledgement is retried with its error, never done
	ackErr := errors.New("catalog busy")
	w.cat.ackErr = ackErr
	if got := w.deliver(); got != work.Retry(ackErr) {
		t.Errorf("ack error: %+v", got)
	}
}

// A Repository row that is gone fails the pass: it is read again by the retry.
func TestAMissingRepositoryRowFailsThePass(t *testing.T) {
	w := newWorld(t)
	delete(w.cat.repos, repoID)
	w.queue(due(sidecar.Facts{Rating: rating(1)}), target("a.jpg"))
	if got := w.deliver(); got == work.Done() || got == work.Stale() || len(w.cat.acked) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestRegistrationsAndSources(t *testing.T) {
	w := newWorld(t)
	rs := w.svc.Registrations()
	if len(rs) != 1 || rs[0].Kind != "rebuild_projection_batch" || rs[0].Group != "asset_sidecar" || rs[0].Budget != wait.DeliveryProjection || rs[0].Handler == nil {
		t.Fatalf("%+v", rs)
	}
	if ss := w.svc.Sources(); len(ss) != 1 || ss[0].Read == nil || ss[0].Name == "" {
		t.Fatalf("%+v", ss)
	}
	if !w.svc.Now().Equal(baseTime) {
		t.Fatal(w.svc.Now())
	}
}

// ---------------------------------------------------------------------------
// The Studio record (amendment 239).

func (w *world) locatable(name string, repo storagestore.Repo) {
	w.fx.Write(w.t, name, "original", 0o644)
	w.cat.owner = alice
	w.cat.located = compose.Located{
		Asset: asset1, OriginalFilename: name, MimeType: "image/jpeg", Hash: "abcd", Size: 8,
		Places: []compose.Place{{Entry: entry1, Path: name, Repository: repo}},
	}
}

func refusalCode(t *testing.T, err error) problem.Code {
	t.Helper()
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not a refusal: %v", err)
	}
	return r.Code
}

func TestStudioRecordRoundTrip(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	l, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	if l.Source.StoragePath != "a.jpg" || l.Source.OriginalFilename != "a.jpg" || l.Source.Hash != "abcd" || l.Source.FileSize != 8 || l.Repository() != repoID {
		t.Fatalf("source %+v", l.Source)
	}
	if got, err := w.svc.ReadStudio(w.reads, w.dl(), l); err != nil || got != nil {
		t.Fatalf("a record never written reads as nil: %q, %v", got, err)
	}
	if err := w.svc.WriteStudio(w.dl(), l, []byte(`{"version": 1}`)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := w.svc.ReadStudio(w.reads, w.dl(), l); err != nil || string(got) != `{"version": 1}` {
		t.Fatalf("read back %q, %v", got, err)
	}
	disk, err := os.ReadFile(filepath.Join(w.fx.Dir, ".lumilio", "user", "studio", asset1.String()+".lumilio-sidecar"))
	if err != nil || string(disk) != `{"version": 1}` {
		t.Fatalf("on disk %q, %v", disk, err)
	}
	// the processing activity was taken and released by one holder
	if len(w.cat.begun) != 1 || len(w.cat.ended) != 1 || w.cat.begun[0] != w.cat.ended[0] {
		t.Fatalf("activity begun %v ended %v", w.cat.begun, w.cat.ended)
	}
}

func TestStudioLocateRefusals(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	for _, tc := range []struct {
		name string
		who  asset.Caller
		want problem.Code
	}{
		{"anonymous", asset.Caller{}, problem.AuthAuthenticationRequired},
		{"another user", asset.Caller{Signed: true, User: bob}, problem.OutOfScope},
	} {
		if _, err := w.svc.Locate(nil, w.originals, w.dl(), tc.who, asset1); refusalCode(t, err) != tc.want {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: bob, Admin: true}, asset1); err != nil {
		t.Errorf("an administrator: %v", err)
	}
	w.cat.locErr = compose.ErrNoAsset
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1); refusalCode(t, err) != problem.AboutNotFound {
		t.Errorf("an Asset the scope does not see: %v", err)
	}
	w.cat.locErr = errors.New("catalog")
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1); err == nil || errors.As(err, new(problem.Refusal)) {
		t.Errorf("a failed read: %v", err)
	}
}

// The original is gone from the disk: an internal error, as the old locator's
// ErrAssetUnavailable was; no present entry is the same.
func TestStudioLocateOfAMissingOriginal(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	if err := os.Remove(filepath.Join(w.fx.Dir, "a.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1); err == nil || errors.As(err, new(problem.Refusal)) {
		t.Errorf("a missing original: %v", err)
	}
	w.cat.located.Places = nil
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1); err == nil || errors.As(err, new(problem.Refusal)) {
		t.Errorf("no present entry: %v", err)
	}
}

// The first place that opens keeps the record; an offline one is passed over,
// and only when none opens is it a conflict.
func TestStudioLocateTakesTheFirstPlaceThatOpens(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	off := w.cat.repos[repoID]
	off.ID, off.Reachability = id.Nth(2001), storage.ReachOffline
	w.cat.located.Places = append([]compose.Place{{Entry: id.Nth(12), Path: "gone.jpg", Repository: off}}, w.cat.located.Places...)
	l, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
	if err != nil || l.Repository() != repoID {
		t.Fatalf("%v %v", l, err)
	}
	w.cat.located.Places = w.cat.located.Places[:1]
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1); refusalCode(t, err) != problem.AboutConflict {
		t.Fatalf("%v", err)
	}
}

func TestStudioBusy(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	l, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
	if err != nil {
		t.Fatal(err)
	}
	// another holder has the Repository's activity: the write is busy and writes nothing
	w.cat.beginErr = storage.ErrRepositoryBusy
	if err := w.svc.WriteStudio(w.dl(), l, []byte(`{}`)); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("%v", err)
	}
	if len(w.cat.ended) != 0 {
		t.Fatal("the other holder's activity was released")
	}
	if _, err := os.Stat(filepath.Join(w.fx.Dir, ".lumilio", "user", "studio", asset1.String()+".lumilio-sidecar")); err == nil {
		t.Fatal("a record was written under another holder's activity")
	}
	// any other failure of the lease is not busy
	w.cat.beginErr = errors.New("catalog")
	if err := w.svc.WriteStudio(w.dl(), l, []byte(`{}`)); err == nil || errors.As(err, new(problem.Refusal)) {
		t.Fatalf("%v", err)
	}
}

// A barrier on the Repository refuses the handle at once: busy, with the lease released.
func TestStudioBusyHandle(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	l, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
	if err != nil {
		t.Fatal(err)
	}
	busy := newWorld(t, busyRepository)
	busy.locatable("a.jpg", busy.cat.repos[repoID])
	if _, err := busy.svc.Locate(nil, busy.originals, busy.dl(), asset.Caller{Signed: true, User: alice}, asset1); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("locate: %v", err)
	}
	// a handle refused after the lease was taken releases it
	if err := busy.svc.WriteStudio(busy.dl(), l, []byte(`{}`)); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("write: %v", err)
	}
	if len(busy.cat.begun) != 1 || len(busy.cat.ended) != 1 {
		t.Fatalf("begun %v ended %v", busy.cat.begun, busy.cat.ended)
	}
	if _, err := busy.svc.ReadStudio(busy.reads, busy.dl(), l); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("read: %v", err)
	}
}

// DESIGN 6.3 "Asset access on the request path": the owner is read first
// (404), then the caller is authorized (401 before 403), and only then is the
// Asset read, with the Asset's own scope, whoever the caller is.
func TestLocateOrdersNotFoundBeforeUnauthorizedBeforeForbidden(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	nobody, other := asset.Caller{}, asset.Caller{Signed: true, User: bob}

	// an Asset that is not there is 404 for everybody, nobody included
	w.cat.ownerErr = assetstore.ErrNotFound
	for _, who := range []asset.Caller{nobody, other} {
		if _, err := w.svc.Locate(nil, w.originals, w.dl(), who, asset1); refusalCode(t, err) != problem.AboutNotFound {
			t.Errorf("%+v: %v", who, err)
		}
	}
	if len(w.cat.scopes) != 0 {
		t.Fatal("the Asset was read for a caller of an Asset that is not there")
	}
	w.cat.ownerErr = nil

	// then nobody is 401 and another user 403, and neither reads the Asset
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), nobody, asset1); refusalCode(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("nobody: %v", err)
	}
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), other, asset1); refusalCode(t, err) != problem.OutOfScope {
		t.Errorf("another user: %v", err)
	}
	if len(w.cat.scopes) != 0 {
		t.Fatal("the Asset was read for a caller who may not see it")
	}

	// the owner and an administrator read it in the Asset's own partition
	w.cat.calls = nil
	for _, who := range []asset.Caller{{Signed: true, User: alice}, {Signed: true, User: bob, Admin: true}} {
		if _, err := w.svc.Locate(nil, w.originals, w.dl(), who, asset1); err != nil {
			t.Fatalf("%+v: %v", who, err)
		}
	}
	for i, sc := range w.cat.scopes {
		if u, one := sc.User(); !one || u != alice {
			t.Errorf("read %d in scope %v, want the owner's", i, sc)
		}
	}
	if got := fmt.Sprint(w.cat.calls); got != "[owner locate owner locate]" {
		t.Errorf("reads %s", got)
	}
}

// The Studio PUT's activity is registered for the whole of its begin, its file
// write, its listing and its finish (DESIGN 6.6, amendment 445).
func TestWriteStudioRunsInsideTheActivityRegistration(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	l, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.svc.WriteStudio(w.dl(), l, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(w.events); got != "[register begin list finish unregister]" {
		t.Fatalf("events %s", got)
	}
	if len(w.reg.during) != 1 || !strings.HasPrefix(w.reg.during[0], "sidecar-studio:") || w.cat.begun[0] != w.reg.during[0] || w.cat.ended[0] != w.reg.during[0] {
		t.Fatalf("holder %v, begun %v, ended %v", w.reg.during, w.cat.begun, w.cat.ended)
	}
	if len(w.reg.live) != 0 {
		t.Fatalf("still registered: %v", w.reg.live)
	}
	// a begin the catalog refuses still unregisters, and finishes nothing
	w.events = w.events[:0]
	w.cat.beginErr = storage.ErrRepositoryBusy
	if err := w.svc.WriteStudio(w.dl(), l, []byte(`{}`)); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("%v", err)
	}
	if got := fmt.Sprint(w.events); got != "[register begin unregister]" || len(w.reg.live) != 0 {
		t.Fatalf("events %s, live %v", got, w.reg.live)
	}
}

// A Repository under maintenance is busy at the open of a handle, and busy wins
// over offline in the joined refusal (legacy: storage/repository_fs.go:176-185,
// api/httpx/problem.go:36-41).
func TestStudioLocateOfARepositoryUnderMaintenanceIsBusy(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	who := asset.Caller{Signed: true, User: alice}
	maint := w.cat.repos[repoID]
	maint.Reachability = storage.ReachMaintenance
	w.cat.located.Places = []compose.Place{{Entry: entry1, Path: "a.jpg", Repository: maint}}
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), who, asset1); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("maintenance: %v", err)
	}
	off := maint
	off.ID, off.Reachability = id.Nth(2001), storage.ReachOffline
	for name, places := range map[string][]compose.Place{
		"offline then maintenance": {{Entry: id.Nth(12), Path: "b.jpg", Repository: off}, {Entry: entry1, Path: "a.jpg", Repository: maint}},
		"maintenance then offline": {{Entry: entry1, Path: "a.jpg", Repository: maint}, {Entry: id.Nth(12), Path: "b.jpg", Repository: off}},
	} {
		w.cat.located.Places = places
		if _, err := w.svc.Locate(nil, w.originals, w.dl(), who, asset1); refusalCode(t, err) != problem.RepositoryBusy {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.cat.located.Places = []compose.Place{{Entry: id.Nth(12), Path: "b.jpg", Repository: off}}
	if _, err := w.svc.Locate(nil, w.originals, w.dl(), who, asset1); refusalCode(t, err) != problem.AboutConflict {
		t.Errorf("offline alone: %v", err)
	}
}

// The PUT has no request reader: it reads on the service's own and opens the
// original with the service's own reads.
func TestLocateForWriteReadsOnTheServicesReader(t *testing.T) {
	own := &catalog.Reader{}
	w := newWorld(t, func(c *ops.Config) { c.Reader = own })
	w.locatable("a.jpg", w.cat.repos[repoID])
	if _, err := w.svc.LocateForWrite(w.dl(), asset.Caller{Signed: true, User: alice}, asset1); err != nil {
		t.Fatal(err)
	}
	if len(w.cat.readers) != 2 || w.cat.readers[0] != own || w.cat.readers[1] != own {
		t.Fatalf("readers %v", w.cat.readers)
	}
}

// The GET opens the original with the request's reads, not the service's.
func TestLocateOpensOnTheRequestsReads(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	who := asset.Caller{Signed: true, User: alice}
	if _, err := w.svc.Locate(nil, busyFiles{}, w.dl(), who, asset1); refusalCode(t, err) != problem.RepositoryBusy {
		t.Fatalf("the request's reads were not used: %v", err)
	}
}

// The production catalog reads on the reader it is given: a nil one is refused,
// and a reader other than the wiring's is the one used.
func TestLiveCatalogReadsOnTheGivenReader(t *testing.T) {
	// The two readers have one schema and the Asset is in the request's only:
	// a fallback to the wiring's reader answers not found, and a read on the
	// wiring's reader instead of the given one does too (DESIGN 9.3).
	wiring := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	request, user, aid := seededCatalog(t, t.TempDir(), id.Nth(1001))
	cat := ops.NewCatalog(wiring.Reader(), nil, nil)
	dl := wait.ReadSnapshot.Start(clock.NewFake(baseTime))
	if _, err := cat.OwnerOf(nil, dl, aid); err == nil || errors.Is(err, assetstore.ErrNotFound) {
		t.Fatalf("nil reader: %v", err)
	}
	if _, err := cat.Locate(nil, access.Stamper{}, dl, owner.Scope{}, aid); err == nil || errors.Is(err, compose.ErrNoAsset) {
		t.Fatalf("nil reader: %v", err)
	}
	// amendment 533: catalogtest's Reader is the request's real reader
	if got, err := cat.OwnerOf(request.Reader(), dl, aid); err != nil || got != user {
		t.Fatalf("OwnerOf on the given reader: %v %v", got, err)
	}
	sc, err := asset.Authorize(user, asset.Caller{Signed: true, User: user})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := cat.Locate(request.Reader(), access.Stamper{}, dl, sc, aid); err != nil || len(got.Value.Places) != 1 {
		t.Fatalf("Locate on the given reader: %+v %v", got, err)
	}
}

// The GET's reads run on the request's reader (DESIGN 9.3), whichever it is.
func TestLocateReadsOnTheRequestsReader(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	r := &catalog.Reader{}
	if _, err := w.svc.Locate(r, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1); err != nil {
		t.Fatal(err)
	}
	if len(w.cat.readers) != 2 || w.cat.readers[0] != r || w.cat.readers[1] != r {
		t.Fatalf("readers %v", w.cat.readers)
	}
}

// A Repository whose root or marker is not what its row says is answered as the
// old OpenContext was, through the real handle open (amendment 472): an
// unplugged root and a missing marker are 409, a marker of another Repository
// is internal, busy still wins, and a Studio read never takes it for an absent
// record.
func TestStudioLocateOnAnUnreachableTree(t *testing.T) {
	locate := func(w *world) error {
		_, err := locate2(w)
		return err
	}
	t.Run("missing root", func(t *testing.T) {
		w := newWorld(t)
		w.locatable("a.jpg", w.cat.repos[repoID])
		if err := os.RemoveAll(w.fx.Dir); err != nil {
			t.Fatal(err)
		}
		if err := locate(w); refusalCode(t, err) != problem.AboutConflict {
			t.Fatalf("%v", err)
		}
	})
	t.Run("missing marker", func(t *testing.T) {
		w := newWorld(t)
		w.locatable("a.jpg", w.cat.repos[repoID])
		if err := os.Remove(filepath.Join(w.fx.Dir, ".lumiliorepo")); err != nil {
			t.Fatal(err)
		}
		if err := locate(w); refusalCode(t, err) != problem.AboutConflict {
			t.Fatalf("%v", err)
		}
	})
	t.Run("another id", func(t *testing.T) {
		w := newWorld(t)
		row := w.cat.repos[repoID]
		row.ID = id.Nth(2999)
		w.locatable("a.jpg", row)
		err := locate(w)
		if err == nil || errors.As(err, new(problem.Refusal)) || !errors.Is(err, repofs.ErrMarkerIdentity) {
			t.Fatalf("%v", err)
		}
	})
	t.Run("busy joined with offline is busy", func(t *testing.T) {
		w := newWorld(t)
		w.locatable("a.jpg", w.cat.repos[repoID])
		busy := w.cat.repos[repoID]
		busy.ID, busy.Reachability = id.Nth(2003), storage.ReachMaintenance
		w.cat.located.Places = append(w.cat.located.Places, compose.Place{Entry: id.Nth(12), Path: "b.jpg", Repository: busy})
		if err := os.RemoveAll(w.fx.Dir); err != nil {
			t.Fatal(err)
		}
		if err := locate(w); refusalCode(t, err) != problem.RepositoryBusy {
			t.Fatalf("%v", err)
		}
	})
	t.Run("ReadStudio on a removed root is an error, not no record", func(t *testing.T) {
		w := newWorld(t)
		w.locatable("a.jpg", w.cat.repos[repoID])
		l, err := locate2(w)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(w.fx.Dir); err != nil {
			t.Fatal(err)
		}
		got, err := w.svc.ReadStudio(w.reads, w.dl(), l)
		if err == nil || got != nil || !errors.Is(err, repofs.ErrOffline) {
			t.Fatalf("%q %v", got, err)
		}
	})
}

// locate2 locates the one Asset of a world as its owner.
func locate2(w *world) (ops.Located, error) {
	return w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
}

// seenRepos records the Repo of every handle call the locate makes, and makes
// the open on the real reads.
type seenRepos struct {
	ops.Originals
	repos []repofs.Repo
}

func (s *seenRepos) WithStream(repo repofs.Repo, p repofs.Path, fn func(io.ReadSeeker, int64, int64) error) error {
	s.repos = append(s.repos, repo)
	// The locate's fn only proves the open (studio.go); it is not forwarded,
	// as nothing may run inside a handle that this file cannot read (rule
	// no-wait-holding-handle).
	_ = fn
	return s.Originals.WithStream(repo, p, func(io.ReadSeeker, int64, int64) error { return nil })
}

// The locate does not decide a row's reachability before the handle call: the
// row's text is carried in the Repo, and the refusal is the real handle open's,
// answered as before (amendment 529; DESIGN 11's handle-open table; legacy:
// storage/repository_fs.go:176-185 through api/assets/assets.go:941-944).
func TestStudioLocateLeavesTheRowsReachabilityToTheHandle(t *testing.T) {
	for _, tc := range []struct {
		row      storage.ReachState
		code     problem.Code
		sentinel error
		text     string
	}{
		{storage.ReachMaintenance, problem.RepositoryBusy, repofs.ErrBusy, "repository is under maintenance"},
		{storage.ReachOffline, problem.AboutConflict, repofs.ErrOffline, "reachability=offline"},
		{storage.ReachIdentityError, problem.AboutConflict, repofs.ErrOffline, "reachability=identity_error"},
		{storage.ReachRecoveryRequired, problem.AboutConflict, repofs.ErrOffline, "reachability=recovery_required"},
		{"", problem.AboutConflict, repofs.ErrOffline, "no repository row"},
	} {
		t.Run(string(tc.row), func(t *testing.T) {
			w := newWorld(t)
			row := w.cat.repos[repoID]
			row.Reachability = tc.row
			w.locatable("a.jpg", row)
			seen := &seenRepos{Originals: w.originals}
			_, err := w.svc.Locate(nil, seen, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
			if len(seen.repos) != 1 || seen.repos[0].Reachability != string(tc.row) {
				t.Fatalf("handle calls %+v: the row's reachability was decided before the handle", seen.repos)
			}
			if refusalCode(t, err) != tc.code || !errors.Is(err, tc.sentinel) || !strings.Contains(err.Error(), tc.text) {
				t.Fatalf("%v", err)
			}
			if errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, storage.ErrRepositoryOffline) {
				t.Fatalf("an inline refusal: %v", err)
			}
		})
	}
}

// Admission comes before the row's reachability, as in the old OpenContext: a
// Repository a barrier covers is busy whatever its row reads, an offline one
// included (DESIGN 11, amendment 529; legacy:
// storage/repository_fs.go:124-161). The busy refusal wins over an offline
// place in the joined answer, in either order (api/httpx/problem.go:36-41).
func TestStudioLocateUnderABarrierIsBusyWhateverTheRowReads(t *testing.T) {
	who := asset.Caller{Signed: true, User: alice}
	for _, row := range []storage.ReachState{storage.ReachActive, storage.ReachOffline, storage.ReachIdentityError, ""} {
		t.Run(string(row), func(t *testing.T) {
			w := newWorld(t)
			coord := access.New(w.clk)
			reads := repofs.NewReads(repofs.Env{Admit: coord})
			r := w.cat.repos[repoID]
			r.Reachability = row
			w.locatable("a.jpg", r)
			b := coord.Enter(repoID)
			_, err := w.svc.Locate(nil, reads, w.dl(), who, asset1)
			if refusalCode(t, err) != problem.RepositoryBusy || !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) {
				t.Fatalf("%v", err)
			}
			b.Leave()
			if row != storage.ReachActive {
				return
			}
			if _, err := w.svc.Locate(nil, reads, w.dl(), who, asset1); err != nil {
				t.Fatalf("after the barrier: %v", err)
			}
		})
	}
	t.Run("joined with an offline place", func(t *testing.T) {
		w := newWorld(t)
		coord := access.New(w.clk)
		reads := repofs.NewReads(repofs.Env{Admit: coord})
		barred := w.cat.repos[repoID]
		off := barred
		off.ID, off.Reachability = id.Nth(2001), storage.ReachOffline
		w.locatable("a.jpg", barred)
		b := coord.Enter(repoID)
		defer b.Leave()
		for name, places := range map[string][]compose.Place{
			"offline first": {{Entry: id.Nth(12), Path: "a.jpg", Repository: off}, {Entry: entry1, Path: "a.jpg", Repository: barred}},
			"barred first":  {{Entry: entry1, Path: "a.jpg", Repository: barred}, {Entry: id.Nth(12), Path: "a.jpg", Repository: off}},
		} {
			w.cat.located.Places = places
			_, err := w.svc.Locate(nil, reads, w.dl(), who, asset1)
			if refusalCode(t, err) != problem.RepositoryBusy || !errors.Is(err, repofs.ErrBusy) || !errors.Is(err, repofs.ErrOffline) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

// A removal carries the row's reachability into its handle, and the real
// handle open refuses a row that is not active, as the old OpenContext did
// (amendment 529; legacy: assetsidecar/removal.go:73-87): maintenance waits
// for the busy retry, any other state a minute; the file stays.
func TestARemovalInARepositoryThatIsNotActiveWaits(t *testing.T) {
	for _, tc := range []struct {
		row   storage.ReachState
		retry time.Duration
	}{
		{storage.ReachMaintenance, sidecar.BusyRetry},
		{storage.ReachOffline, sidecar.FailureRetry},
		{storage.ReachIdentityError, sidecar.FailureRetry},
	} {
		t.Run(string(tc.row), func(t *testing.T) {
			w := newWorld(t)
			w.queue(due(sidecar.Facts{Rating: rating(2)}), target("a.jpg"))
			w.deliver()
			if w.sidecarFile("a.jpg") == nil {
				t.Fatal("no sidecar to remove")
			}
			w.cat.acked, w.cat.assets = nil, store.DuePage{}
			r := w.cat.repos[repoID]
			r.Reachability = tc.row
			w.cat.repos[repoID] = r
			w.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{w.removal("a.jpg", false)}}
			w.deliver()
			p := w.onlyPass()
			if len(p.Removals) != 1 || p.Removals[0].Retry != tc.retry {
				t.Fatalf("%+v", p)
			}
			if w.sidecarFile("a.jpg") == nil {
				t.Fatal("a sidecar was removed in a Repository that is not active")
			}
		})
	}
}

// A removal whose Repository refuses the handle is deferred whole, as the old
// drain's OpenContext deferred every removal of the Repository before it
// looked at one (legacy: assetsidecar/removal.go:73-87): a path with no sidecar
// to remove waits with the others instead of completing (E4, not E3).
func TestARefusedRepositoryDefersEveryRemoval(t *testing.T) {
	for _, tc := range []struct {
		row   storage.ReachState
		retry time.Duration
	}{
		{storage.ReachOffline, sidecar.FailureRetry},
		{storage.ReachMaintenance, sidecar.BusyRetry},
	} {
		t.Run(string(tc.row), func(t *testing.T) {
			w := newWorld(t)
			r := w.cat.repos[repoID]
			r.Reachability = tc.row
			w.cat.repos[repoID] = r
			// an application-owned path (no media path) and a name whose
			// sidecar name is over the portable limit never reach a handle
			// of their own
			long := strings.Repeat("n", 250) + ".jpg"
			w.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{w.removal(".lumilio/x", false), w.removal(long, false), w.removal("a.jpg", false)}}
			w.deliver()
			p := w.onlyPass()
			if len(p.Removals) != 3 {
				t.Fatalf("%+v", p)
			}
			for _, rm := range p.Removals {
				if rm.Retry != tc.retry {
					t.Errorf("%s: retry %v, want %v", rm.Path, rm.Retry, tc.retry)
				}
			}
		})
	}
}

// live is a Repository row in a real catalog over the fixture's tree, read
// through the production catalog adapter, with a real Coordinator admitting
// the fixture's handles (DESIGN 11, amendment 530).
type live struct {
	*world
	db    *catalogtest.DB
	coord *access.Coordinator
	user  owner.UserID
	asset id.ID
}

// rowsFromCatalog is the fake catalog with the Repository row and the Studio
// locate read through the production adapter.
type rowsFromCatalog struct {
	*fakeCatalog
	live ops.Catalog
	// afterRepository runs once after the first Repository read.
	afterRepository func()
}

func (c *rowsFromCatalog) Repository(st access.Stamper, dl wait.Deadline, r id.ID) (access.Stamped[storagestore.Found], error) {
	f, err := c.live.Repository(st, dl, r)
	if c.afterRepository != nil {
		c.afterRepository()
		c.afterRepository = nil
	}
	return f, err
}
func (c *rowsFromCatalog) OwnerOf(r *catalog.Reader, dl wait.Deadline, a id.ID) (owner.UserID, error) {
	return c.live.OwnerOf(r, dl, a)
}
func (c *rowsFromCatalog) Locate(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, a id.ID) (access.Stamped[compose.Located], error) {
	return c.live.Locate(r, st, dl, sc, a)
}

func newLive(t *testing.T) (*live, *rowsFromCatalog) {
	t.Helper()
	clk := clock.NewFake(baseTime)
	coord := access.New(clk)
	fx := repofstest.New(t, "", "", func(e *repofs.Env) { e.Admit = coord })
	d, user, aid := seededCatalog(t, fx.Dir, fx.Repo.Location)
	fx.Write(t, "a.jpg", "original", 0o644)

	adapter := ops.NewCatalog(d.Reader(), nil, nil)
	w := &world{t: t, fx: fx, clk: clk, cat: &fakeCatalog{targets: map[id.ID][]store.Target{}, held: map[string]store.Holders{}}}
	w.reg = &registry{events: &w.events, live: map[string]bool{}}
	w.reads, w.originals = fx.Reads, fx.Reads
	rows := &rowsFromCatalog{fakeCatalog: w.cat, live: adapter}
	w.svc = ops.New(ops.Config{Catalog: rows, Reader: d.Reader(), Clock: clk, IDs: &id.Sequence{},
		Sidecars: fx.Gen.Sidecars, Reads: fx.Reads, Stamper: coord.Stamper(), Activities: w.reg})
	return &live{world: w, db: d, coord: coord, user: user, asset: aid}, rows
}

// seededCatalog is a real catalog with one user, the Repository repoID at dir
// in the Location loc, and one active Asset of the user at a.jpg there.
func seededCatalog(t *testing.T, dir string, loc id.ID) (*catalogtest.DB, owner.UserID, id.ID) {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	d.SetNow(baseTime)
	reg, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatal(err)
	}
	l, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: loc, Name: "Default", Path: filepath.Dir(dir)}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: repoID, Name: "primary", Path: dir, Location: l.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	in, err := catalogtest.Write(t, d, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: reg.User.ID, Repository: repoID, Name: "a.jpg", Type: asset.Photo}))
	if err != nil {
		t.Fatal(err)
	}
	return d, reg.User.ID, in.Asset
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on.
func (l *live) commitBarrier() {
	l.t.Helper()
	b := l.coord.Enter(repoID)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		l.t.Fatal(err)
	}
}

// A Studio locate after a committed barrier is admitted: the row is read
// through access.View with the generation's Stamper, so its handle carries a
// cutover at or above the commit (amendment 530). A zero Cutover would be
// refused busy for good.
func TestStudioLocateAfterACommittedBarrierIsAdmitted(t *testing.T) {
	l, _ := newLive(t)
	who := asset.Caller{Signed: true, User: l.user}
	l.commitBarrier()
	got, err := l.svc.Locate(l.db.Reader(), l.fx.Reads, l.dl(), who, l.asset)
	if err != nil {
		t.Fatalf("locate after a committed barrier: %v", err)
	}
	if got.Repository() != repoID {
		t.Fatalf("located in %s", got.Repository())
	}
	if _, err := l.svc.LocateForWrite(l.dl(), who, l.asset); err != nil {
		t.Fatalf("locate for write after a committed barrier: %v", err)
	}
}

// A drain pass after a committed barrier is admitted, and a pass whose row
// was stamped before a commit is deferred for the busy retry; the next pass
// reads the row again and is admitted (amendment 530).
func TestDrainAfterACommittedBarrierIsAdmitted(t *testing.T) {
	queue := func(l *live) {
		l.cat.acked = nil
		l.queue(due(sidecar.Facts{Rating: rating(3)}), target("a.jpg"))
	}
	t.Run("after the commit", func(t *testing.T) {
		l, _ := newLive(t)
		l.commitBarrier()
		queue(l)
		l.deliver()
		p := l.onlyPass()
		if len(p.Assets) != 1 || p.Assets[0].Retry != 0 || len(p.Assets[0].Entries) != 1 || l.sidecarFile("a.jpg") == nil {
			t.Fatalf("%+v", p)
		}
		// a removal after the commit is admitted too
		l.cat.acked, l.cat.assets = nil, store.DuePage{}
		l.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{l.removal("a.jpg", false)}}
		l.deliver()
		if p := l.onlyPass(); len(p.Removals) != 1 || p.Removals[0].Retry != 0 || l.sidecarFile("a.jpg") != nil {
			t.Fatalf("%+v", p)
		}
	})
	t.Run("stamped before the commit", func(t *testing.T) {
		l, rows := newLive(t)
		rows.afterRepository = l.commitBarrier
		queue(l)
		l.deliver()
		p := l.onlyPass()
		if len(p.Assets) != 1 || p.Assets[0].Retry != sidecar.BusyRetry || len(p.Assets[0].Entries) != 0 || l.sidecarFile("a.jpg") != nil {
			t.Fatalf("a handle stamped before the commit was not deferred busy: %+v", p)
		}
		queue(l)
		l.deliver()
		p = l.onlyPass()
		if len(p.Assets) != 1 || p.Assets[0].Retry != 0 || len(p.Assets[0].Entries) != 1 || l.sidecarFile("a.jpg") == nil {
			t.Fatalf("the next pass was not admitted: %+v", p)
		}
	})
	t.Run("removal stamped before the commit", func(t *testing.T) {
		l, rows := newLive(t)
		rows.afterRepository = l.commitBarrier
		l.cat.removals = store.DueRemovals{Rows: []store.DueRemoval{l.removal("a.jpg", false)}}
		l.deliver()
		if p := l.onlyPass(); len(p.Removals) != 1 || p.Removals[0].Retry != sidecar.BusyRetry {
			t.Fatalf("%+v", p)
		}
		l.cat.acked = nil
		l.deliver()
		if p := l.onlyPass(); len(p.Removals) != 1 || p.Removals[0].Retry != 0 {
			t.Fatalf("the next pass was not admitted: %+v", p)
		}
	})
}

// bind is a fixture function of a transaction with its value (the fixture seam
// of asset-core): this test names no transaction and writes no body (rule
// tx-capability).
func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}

// A save lists the record it wrote while it still holds the Repository, and one
// that is no edit any more goes from the list. A list that fails is no failure
// of the save: the record is on disk.
func TestStudioSaveIsListed(t *testing.T) {
	w := newWorld(t)
	w.locatable("a.jpg", w.cat.repos[repoID])
	l, err := w.svc.Locate(nil, w.originals, w.dl(), asset.Caller{Signed: true, User: alice}, asset1)
	if err != nil {
		t.Fatal(err)
	}
	save := func(data string) {
		t.Helper()
		w.events = nil
		if err := w.svc.WriteStudio(w.dl(), l, []byte(data)); err != nil {
			t.Fatal(err)
		}
		if i, j := slices.Index(w.events, "list"), slices.Index(w.events, "finish"); i < 0 || j < i {
			t.Errorf("order %v", w.events)
		}
	}
	save(`{"version":1,"adjustments":{"exposure":1},"updated_at":"2026-01-02T03:04:05Z"}`)
	want := sidecar.StudioEdit{Asset: asset1, Repository: repoID, EditedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	if w.cat.saved != want || !w.cat.savedEdited {
		t.Errorf("listed %+v, %v", w.cat.saved, w.cat.savedEdited)
	}
	save(`{"version":1,"adjustments":{"exposure":0},"updated_at":"2026-01-02T03:04:06Z"}`)
	if w.cat.savedEdited {
		t.Error("a reset record is listed")
	}
	w.cat.listErr = errors.New("catalog")
	save(`{"version":1,"adjustments":{"exposure":1}}`)
}

// The mirror of a Repository is what its records say: edits with their times,
// without the reset, the unreadable and the files that are no record.
func TestMirrorStudio(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.MirrorStudio(w.dl(), repoID); err != nil || len(w.cat.mirrored) != 0 || w.cat.mirroredRepo != repoID || !w.cat.mirroredAsked.Equal(w.clk.Now()) {
		t.Fatalf("no record: %v, %+v of %v asked %v", err, w.cat.mirrored, w.cat.mirroredRepo, w.cat.mirroredAsked)
	}
	dir := filepath.Join(w.fx.Dir, ".lumilio", "user", "studio")
	old := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	write := func(name, data string) {
		t.Helper()
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600), os.Chtimes(filepath.Join(dir, name), old, old)); err != nil {
			t.Fatal(err)
		}
	}
	name := func(n uint64) string { return id.Nth(n).String() + ".lumilio-sidecar" }
	write(name(1), `{"adjustments":{"rotation":90},"updated_at":"2026-01-02T03:04:05Z"}`)
	write(name(2), `{"adjustments":{"rotation":0}}`)
	write(name(3), `{`)
	write(name(4), `{"layers":[{"id":"a"}]}`)
	write(name(5), `{"adjustments":{"rotation":90}}`+strings.Repeat(" ", 8<<20))
	write("notes.txt", `{"layers":[{"id":"a"}]}`)
	if err := w.svc.MirrorStudio(w.dl(), repoID); err != nil {
		t.Fatal(err)
	}
	want := []sidecar.StudioEdit{
		{Asset: id.Nth(1), Repository: repoID, EditedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		{Asset: id.Nth(4), Repository: repoID, EditedAt: old},
	}
	slices.SortFunc(w.cat.mirrored, func(a, b sidecar.StudioEdit) int { return strings.Compare(a.Asset.String(), b.Asset.String()) })
	if len(w.cat.mirrored) != 2 || w.cat.mirrored[0] != want[0] || w.cat.mirrored[1].Asset != want[1].Asset || !w.cat.mirrored[1].EditedAt.Equal(old) {
		t.Errorf("mirrored %+v, want %+v", w.cat.mirrored, want)
	}
	if !slices.Equal(w.cat.unread, []id.ID{id.Nth(5)}) {
		t.Errorf("unread %v, want the one over the limit", w.cat.unread)
	}
	if err := w.svc.MirrorStudio(w.dl(), id.Nth(99)); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Errorf("an unknown Repository: %v", err)
	}
}

// A Repository that cannot be read keeps its list.
func TestMirrorStudioOfABusyRepository(t *testing.T) {
	w := newWorld(t, func(c *ops.Config) { c.Records = busyFiles{} })
	dir := filepath.Join(w.fx.Dir, ".lumilio", "user", "studio")
	if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, id.Nth(1).String()+".lumilio-sidecar"), []byte(`{}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.MirrorStudio(w.dl(), repoID); !errors.Is(err, repofs.ErrBusy) || !w.cat.mirroredRepo.IsZero() {
		t.Errorf("%v, mirrored %v", err, w.cat.mirroredRepo)
	}
}
