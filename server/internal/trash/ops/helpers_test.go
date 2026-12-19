package ops_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetcompose "lumilio.dev/server/internal/asset/compose"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
	"lumilio.dev/server/internal/trash/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fixtureMtime is the modification time of every file of a rig and the one its
// entry records, so the stat tuple of the preflight is equal.
var fixtureMtime = time.Unix(0, 1_700_000_000_000_000_000)

// seqIDs makes the trash ids of a test; they never collide with the identifiers
// of the memory catalog.
type seqIDs struct{ n uint64 }

func (s *seqIDs) New() id.ID { s.n++; return id.Nth(80000 + s.n) }

// ---- the memory catalog ----
//
// memCatalog is the operations' Catalog over memory. The transaction bodies are
// tested in trash/store; what is tested here is what the operations decide: the
// order of the file steps and the writes, the claims, the rollback, the refusals.
// Its rows follow the store's: an entry has a state and a revision, a journal a
// phase and a status, a purge is refused for an entry that is no longer what was
// listed.

type mAsset struct {
	owner   owner.UserID
	content id.ID
	rating  *int
	liked   bool
}

type mEntry struct {
	id, asset, repo id.ID
	content         id.ID
	path            string
	size            int64
	mtimeNS         int64
	state           asset.EntryState
	trashID         id.ID
	revision        int64
	retained        bool
	trashedAt       time.Time
	hold            bool
}

type audit struct{ action, result, actor, confirmation string }

type memCatalog struct {
	t      *testing.T
	clk    *clock.Fake
	repos  []storagestore.Repo
	assets map[id.ID]*mAsset
	// entries is in creation order, which the listings sort from.
	entries  []*mEntry
	journals []*trash.OperationRow
	audits   []audit
	n        uint64

	// hooks
	commitTrash   error // the error of the next CommitTrash of a request (E8)
	finishRestore error // the error of the next FinishRestore of a request
	afterBegin    func() error
	// observed
	adopted []store.AdoptRecord
	failure trash.DeleteFailure
	// retention is the RetentionDays of every CommitTrash and FailDelete, in
	// call order (amendment 500).
	retention []int
	// factScopes is the scope of every DeleteFacts, in call order.
	factScopes []owner.Scope
}

var _ ops.Catalog = (*memCatalog)(nil)

func (c *memCatalog) next() id.ID { c.n++; return id.Nth(c.n) }

func (c *memCatalog) entry(eid id.ID) *mEntry {
	for _, e := range c.entries {
		if e.id == eid {
			return e
		}
	}
	return nil
}

func (c *memCatalog) journal(op string) *trash.OperationRow {
	for _, j := range c.journals {
		if j.OperationID == op {
			return j
		}
	}
	return nil
}

func (c *memCatalog) visible(sc owner.Scope, aid id.ID) bool {
	a := c.assets[aid]
	return a != nil && sc.Sees(a.owner)
}

func (c *memCatalog) Repository(_ *catalog.Reader, _ access.Stamper, _ wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	for _, r := range c.repos {
		if r.ID == rid {
			return access.Stamped[storagestore.Found]{Value: storagestore.Found{Repo: r, Found: true}}, nil
		}
	}
	return access.Stamped[storagestore.Found]{}, nil
}

func (c *memCatalog) Repositories(*catalog.Reader, wait.Deadline) ([]storagestore.Repo, error) {
	return slices.Clone(c.repos), nil
}

func (c *memCatalog) setReachability(state storage.ReachState) {
	for i := range c.repos {
		c.repos[i].Reachability = state
	}
}

func (c *memCatalog) OwnerOf(_ *catalog.Reader, _ wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	a := c.assets[aid]
	if a == nil || (!anyState && c.lifecycle(aid) != asset.LifecycleActive) {
		return 0, assetstore.ErrNotFound
	}
	return a.owner, nil
}

func (c *memCatalog) lifecycle(aid id.ID) asset.LifecycleState {
	var states []asset.EntryState
	for _, e := range c.entries {
		if e.asset == aid {
			states = append(states, e.state)
		}
	}
	l, ok := asset.Assess(states)
	if !ok {
		return asset.LifecycleActive
	}
	return l
}

func (c *memCatalog) Active(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, aid id.ID) (assetcompose.Active, error) {
	if !c.visible(sc, aid) || c.lifecycle(aid) != asset.LifecycleActive {
		return assetcompose.Active{}, assetcompose.ErrNoAsset
	}
	return assetcompose.Active{Asset: aid, Owner: c.assets[aid].owner, Content: c.assets[aid].content, Type: asset.Photo}, nil
}

func (c *memCatalog) DeleteFacts(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, assets []id.ID) ([]trash.AssetFacts, error) {
	c.factScopes = append(c.factScopes, sc)
	out := make([]trash.AssetFacts, 0, len(assets))
	for _, aid := range assets {
		f := trash.AssetFacts{Asset: aid}
		if c.visible(sc, aid) {
			for _, e := range c.entries {
				if e.asset == aid {
					f.Entries = append(f.Entries, trash.EntryFacts{
						Entry: e.id, Repository: e.repo, Asset: aid, Content: e.content, TrashID: e.trashID, Path: e.path,
						Size: e.size, MtimeNS: e.mtimeNS, State: e.state, Stat: asset.Stat{Size: e.size, MtimeNS: e.mtimeNS},
					})
				}
			}
			sort.SliceStable(f.Entries, func(i, j int) bool { return f.Entries[i].Path < f.Entries[j].Path })
		}
		out = append(out, f)
	}
	return out, nil
}

func (c *memCatalog) Content(_ *catalog.Reader, _ wait.Deadline, contents []id.ID) (map[id.ID]store.ContentIdentity, error) {
	out := map[id.ID]store.ContentIdentity{}
	for _, cid := range contents {
		out[cid] = store.ContentIdentity{Algorithm: repofs.HashAlgorithm, Hash: cid.Hex() + cid.Hex()}
	}
	return out, nil
}

func (c *memCatalog) listed(e *mEntry) store.Listed {
	l := store.Listed{
		Candidate:  trash.Candidate{Entry: e.id, Asset: e.asset, State: e.state, Revision: e.revision},
		Repository: e.repo, Path: e.path, Size: e.size, TrashID: e.trashID, At: e.trashedAt,
	}
	if e.retained {
		l.Retention = trash.Retention{Entry: e.id, TrashedAt: e.trashedAt}
		if e.hold {
			l.Retention.Hold = trash.HoldInherited
		}
	}
	return l
}

func (c *memCatalog) pick(sc owner.Scope, keep func(*mEntry) bool) []store.Listed {
	var out []store.Listed
	for _, e := range c.entries {
		if c.visible(sc, e.asset) && keep(e) {
			out = append(out, c.listed(e))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		return a.Candidate.Entry.String() < b.Candidate.Entry.String()
	})
	return out
}

func after(l []store.Listed, cur store.Cursor, limit int64) []store.Listed {
	var out []store.Listed
	for _, e := range l {
		if cur != (store.Cursor{}) && (e.At.Before(cur.TrashedAt) || (e.At.Equal(cur.TrashedAt) && e.Candidate.Entry.String() <= cur.Entry.String())) {
			continue
		}
		out = append(out, e)
		if int64(len(out)) == limit {
			break
		}
	}
	return out
}

func (c *memCatalog) TrashedOf(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, assets []id.ID) ([]store.Listed, error) {
	return c.pick(sc, func(e *mEntry) bool { return e.state == asset.EntryTrashed && slices.Contains(assets, e.asset) }), nil
}

func (c *memCatalog) MissingOf(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, assets []id.ID) ([]store.Listed, error) {
	return c.pick(sc, func(e *mEntry) bool { return e.state == asset.EntryMissing && slices.Contains(assets, e.asset) }), nil
}

func (c *memCatalog) MissingIn(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository, afterEntry id.ID, limit int64) ([]store.Listed, error) {
	got := c.pick(sc, func(e *mEntry) bool {
		return e.state == asset.EntryMissing && e.repo == repository && e.id.String() > afterEntry.String()
	})
	sort.SliceStable(got, func(i, j int) bool { return got[i].Candidate.Entry.String() < got[j].Candidate.Entry.String() })
	if int64(len(got)) > limit {
		got = got[:limit]
	}
	return got, nil
}

func (c *memCatalog) Trashed(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository id.ID, cur store.Cursor, limit int64) ([]store.Listed, error) {
	got := c.pick(sc, func(e *mEntry) bool {
		return e.state == asset.EntryTrashed && (repository.IsZero() || e.repo == repository)
	})
	return after(got, cur, limit), nil
}

func (c *memCatalog) Expired(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository id.ID, cutoff time.Time, cur store.Cursor, limit int64) ([]store.Listed, error) {
	got := c.pick(sc, func(e *mEntry) bool {
		return e.state == asset.EntryTrashed && e.repo == repository && e.retained && !e.hold && e.trashedAt.Before(cutoff)
	})
	return after(got, cur, limit), nil
}

func (c *memCatalog) Held(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error) {
	var out []id.ID
	for _, e := range c.entries {
		if e.state == asset.EntryTrashed && e.hold && (repository.IsZero() || e.repo == repository) && c.visible(sc, e.asset) && !slices.Contains(out, e.asset) {
			out = append(out, e.asset)
		}
	}
	return out, nil
}

func (c *memCatalog) Incomplete(*catalog.Reader, wait.Deadline) ([]trash.OperationRow, error) {
	var out []trash.OperationRow
	for _, j := range c.journals {
		if j.Status == trash.StatusRunning {
			out = append(out, *j)
		}
	}
	return out, nil
}

func (c *memCatalog) begin(kind string, a store.Actor, assets, entries []id.ID, payload any) (trash.OperationRow, error) {
	for _, aid := range assets {
		if c.assets[aid] == nil {
			return trash.OperationRow{}, fmt.Errorf("%w: %s", trash.ErrAssetGone, aid)
		}
	}
	request := a.RequestID
	if request == "" {
		request = c.next().String()
	}
	for _, j := range c.journals {
		if j.RequestID == request {
			return trash.OperationRow{}, trash.ErrRequestExists
		}
	}
	raw, _ := json.Marshal(payload)
	name := a.Name
	if name == "" {
		name = "server"
	}
	row := &trash.OperationRow{OperationID: c.next().String(), RequestID: request, Kind: kind, Payload: raw, Actor: name,
		TargetID: assets[0].String(), Phase: trash.PhasePrepared, Status: trash.StatusRunning}
	c.journals = append(c.journals, row)
	if c.afterBegin != nil {
		// The process dies here: the journal is begun and nothing else happened.
		if err := c.afterBegin(); err != nil {
			return *row, err
		}
	}
	return *row, nil
}

func (c *memCatalog) BeginDelete(_ ops.Lane, _ wait.Deadline, a store.Actor, plan trash.DeletePlan) (trash.OperationRow, error) {
	var entries []id.ID
	for _, m := range plan.Moves {
		entries = append(entries, m.EntryID)
	}
	return c.begin(trash.KindTrashAssets, a, plan.AssetIDs, entries, plan.Payload())
}

func (c *memCatalog) BeginRestore(_ ops.Lane, _ wait.Deadline, a store.Actor, p trash.RestorePayload) (trash.OperationRow, error) {
	return c.begin(trash.KindRestoreAssets, a, p.AssetIDs, nil, p)
}

func (c *memCatalog) Advance(_ ops.Lane, _ wait.Deadline, op string) error {
	j := c.journal(op)
	if j == nil || j.Status != trash.StatusRunning || j.Phase != trash.PhasePrepared {
		return fmt.Errorf("advance %s: not prepared", op)
	}
	j.Phase = trash.PhaseFilesystemApplied
	return nil
}

func (c *memCatalog) settle(j *trash.OperationRow, status, phase, result string) {
	j.Status, j.Phase = status, phase
	c.audits = append(c.audits, audit{action: j.Kind, result: result, actor: j.Actor})
}

func (c *memCatalog) trashed(m trash.TrashMove, at time.Time) {
	if e := c.entry(m.EntryID); e != nil {
		e.state, e.trashID, e.revision = asset.EntryTrashed, m.TrashID, e.revision+1
		e.retained, e.trashedAt, e.hold = true, at, false
	}
}

func (c *memCatalog) FailDelete(_ ops.Lane, _ wait.Deadline, in store.FailDeleteIn) (trash.OperationRow, error) {
	j := c.journal(in.OperationID)
	if j == nil || j.Status != trash.StatusRunning {
		return trash.OperationRow{}, errors.New("fail: not running")
	}
	c.failure = in.Failure
	c.retention = append(c.retention, in.RetentionDays)
	for _, k := range in.Kept {
		c.trashed(k.TrashMove, in.DeletedAt)
	}
	c.settle(j, trash.StatusRolledBack, trash.PhaseFailed, "failed")
	return *j, nil
}

func (c *memCatalog) FailRestore(_ ops.Lane, _ wait.Deadline, op string, _ bool, _ string, _ error) (trash.OperationRow, error) {
	j := c.journal(op)
	if j == nil || j.Status != trash.StatusRunning {
		return trash.OperationRow{}, errors.New("fail: not running")
	}
	c.settle(j, trash.StatusRolledBack, trash.PhaseFailed, "failed")
	return *j, nil
}

func (c *memCatalog) CommitTrash(_ ops.Lane, _ wait.Deadline, in store.CommitTrashIn) (store.Committed, error) {
	c.retention = append(c.retention, in.RetentionDays)
	if err := c.commitTrash; err != nil && in.By == trash.ByRun {
		c.commitTrash = nil
		return store.Committed{}, err
	}
	j := c.journal(in.OperationID)
	if j == nil || j.Status != trash.StatusRunning {
		return store.Committed{}, errors.New("commit: not running")
	}
	out := store.Committed{}
	for _, m := range in.Moves {
		c.trashed(m.TrashMove, in.DeletedAt)
		out.Files++
		out.Bytes += m.Size
	}
	c.settle(j, trash.StatusCompleted, trash.PhaseCompleted, trash.AuditResult(in.By))
	return out, nil
}

func (c *memCatalog) CommitRestore(_ ops.Lane, _ wait.Deadline, in store.CommitRestoreIn) (store.Restored, error) {
	j := c.journal(in.OperationID)
	if j == nil || j.Status != trash.StatusRunning {
		return store.Restored{}, errors.New("commit: not running")
	}
	out := store.Restored{}
	for _, f := range in.Files {
		if e := c.entry(f.Move.EntryID); e != nil && e.state == asset.EntryTrashed {
			e.state, e.path, e.trashID, e.retained, e.hold, e.revision = asset.EntryPresent, f.Move.RestoredPath, id.ID{}, false, false, e.revision+1
			out.Present++
		}
	}
	j.Phase = trash.PhaseCatalogCommitted
	return out, nil
}

func (c *memCatalog) FinishRestore(_ ops.Lane, _ wait.Deadline, in store.FinishRestoreIn) error {
	if err := c.finishRestore; err != nil && in.By == trash.ByRun {
		c.finishRestore = nil
		return err
	}
	j := c.journal(in.OperationID)
	if j == nil || j.Status != trash.StatusRunning || j.Phase != trash.PhaseCatalogCommitted {
		return errors.New("finish: not committed")
	}
	by := in.By
	if in.By == trash.ByRecover && in.Resumed && in.Counts.NotMoved == 0 {
		by = trash.ByRun
	}
	c.settle(j, trash.StatusCompleted, trash.PhaseCompleted, trash.AuditResult(by))
	return nil
}

func (c *memCatalog) Purge(_ ops.Lane, _ wait.Deadline, in store.PurgeIn) (store.PurgeOut, error) {
	var out store.PurgeOut
	for _, cand := range in.Entries {
		e := c.entry(cand.Entry)
		switch {
		case e == nil || e.state != cand.State || e.revision != cand.Revision:
			out.Left = append(out.Left, store.Left{Entry: cand.Entry, Err: trash.ErrEntryChanged})
			continue
		case in.Expiry != nil && (e.hold || !e.trashedAt.Before(in.Expiry.Now.AddDate(0, 0, -in.Expiry.Days))):
			out.Left = append(out.Left, store.Left{Entry: cand.Entry, Err: trash.ErrEntryChanged})
			continue
		}
		c.entries = slices.DeleteFunc(c.entries, func(x *mEntry) bool { return x.id == e.id })
		out.Purged = append(out.Purged, e.id)
		if !slices.ContainsFunc(c.entries, func(x *mEntry) bool { return x.asset == e.asset }) && c.assets[e.asset] != nil {
			delete(c.assets, e.asset)
			out.Assets = append(out.Assets, e.asset)
		}
	}
	c.audits = append(c.audits, audit{action: in.Action, result: "succeeded", actor: in.Actor.Name, confirmation: in.Confirmation})
	return out, nil
}

func (c *memCatalog) Accept(_ ops.Lane, _ wait.Deadline, sc owner.Scope, in store.AcceptIn) (store.Accepted, error) {
	var out store.Accepted
	for _, e := range c.entries {
		if e.state != asset.EntryTrashed || !e.hold || !c.visible(sc, e.asset) {
			continue
		}
		if (len(in.Assets) > 0 && !slices.Contains(in.Assets, e.asset)) || (len(in.Assets) == 0 && e.repo != in.Repository) {
			continue
		}
		e.hold, e.trashedAt = false, c.clk.Now()
		out.Entries++
	}
	if out.Entries > 0 {
		c.audits = append(c.audits, audit{action: "trash_hold_released", result: "succeeded", actor: in.Actor.Name, confirmation: in.Confirmation})
	}
	return out, nil
}

func (c *memCatalog) Adopt(_ ops.Lane, _ wait.Deadline, sc owner.Scope, in store.AdoptIn) (store.Adopted, error) {
	var out store.Adopted
	if !sc.Sees(in.Owner) {
		return out, errors.New("adopt: the scope does not see the owner")
	}
	for _, r := range in.Records {
		if slices.ContainsFunc(c.entries, func(e *mEntry) bool { return e.trashID == r.TrashID }) {
			out.Known = append(out.Known, r.TrashID)
			continue
		}
		c.adopted = append(c.adopted, r)
		aid := c.next()
		a := &mAsset{owner: in.Owner, content: c.next()}
		if r.Facts != nil {
			a.rating, a.liked = r.Facts.Rating, r.Facts.Liked
		}
		c.assets[aid] = a
		c.entries = append(c.entries, &mEntry{id: c.next(), asset: aid, repo: in.Repository, content: a.content, path: r.OriginalPath,
			size: r.Size, state: asset.EntryTrashed, trashID: r.TrashID, retained: true, trashedAt: r.DeletedAt, hold: true})
		out.Adopted++
	}
	return out, nil
}

func (c *memCatalog) count(action, result string) int {
	n := 0
	for _, a := range c.audits {
		if a.action == action && (result == "" || a.result == result) {
			n++
		}
	}
	return n
}

func (c *memCatalog) countConfirmed(action, confirmation string) int {
	n := 0
	for _, a := range c.audits {
		if a.action == action && a.confirmation == confirmation {
			n++
		}
	}
	return n
}

func (c *memCatalog) countActor(action, actor string) int {
	n := 0
	for _, a := range c.audits {
		if a.action == action && a.actor == actor {
			n++
		}
	}
	return n
}

func (c *memCatalog) journalsWhere(keep func(trash.OperationRow) bool) int {
	n := 0
	for _, j := range c.journals {
		if keep(*j) {
			n++
		}
	}
	return n
}

// retained counts the retention rows: the held ones, or the unheld ones.
func (c *memCatalog) retained(held bool) int {
	n := 0
	for _, e := range c.entries {
		if e.retained && e.hold == held {
			n++
		}
	}
	return n
}

// heldCount counts the held entries, trashed or not.
func (c *memCatalog) heldCount() int { return c.retained(true) }

// ---- the rig ----

// rig is a Repository whose tree is a real directory, two users, and the trash
// service over both with the memory catalog.
type rig struct {
	t          *testing.T
	clk        *clock.Fake
	fx         *repofstest.Fixture
	cat        *memCatalog
	svc        *ops.Service
	alice, bob owner.UserID
	repo       id.ID
	studio     []id.ID
}

func newRig(t *testing.T, opts ...repofstest.Option) *rig {
	t.Helper()
	r := &rig{t: t, clk: clock.NewFake(epoch), fx: repofstest.New(t, "", "", opts...), repo: id.Nth(1000), alice: 1, bob: 2}
	r.cat = &memCatalog{t: t, clk: r.clk, assets: map[id.ID]*mAsset{}, n: 100}
	r.cat.repos = []storagestore.Repo{{Repository: storage.Repository{
		ID: r.repo, Name: "Primary", Path: r.fx.Dir, Reachability: storage.ReachActive, Location: id.Nth(1001),
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"}, DefaultOwner: &r.alice,
	}}}
	r.svc = ops.New(ops.Config{
		Catalog: r.cat, Trash: r.fx.Gen.Trash, Scan: r.fx.Scan, Reads: r.fx.Reads, Clock: r.clk, IDs: &seqIDs{},
		RetentionDays: 30,
		Studio:        func(_ wait.Deadline, rid id.ID) error { r.studio = append(r.studio, rid); return nil },
	})
	return r
}

func (r *rig) dl() wait.Deadline { return wait.Quiesce.Start(r.clk) }

func (r *rig) admin() trash.Caller { return trash.Caller{User: r.alice, Signed: true, Admin: true} }
func (r *rig) bobCaller() trash.Caller {
	return trash.Caller{User: r.bob, Signed: true}
}

// photo is a present entry and its Asset of a user, with a file of the size and
// modification time the entry recorded.
type photoRef struct{ Asset, Entry id.ID }

func (r *rig) photo(user owner.UserID, name string) photoRef {
	r.t.Helper()
	c := r.cat
	aid, eid, content := c.next(), c.next(), c.next()
	c.assets[aid] = &mAsset{owner: user, content: content}
	c.entries = append(c.entries, &mEntry{id: eid, asset: aid, repo: r.repo, content: content, path: name, size: 1000,
		mtimeNS: fixtureMtime.UnixNano(), state: asset.EntryPresent})
	r.fx.Write(r.t, name, strings.Repeat("x", 1000), 0o644)
	if err := os.Chtimes(filepath.Join(r.fx.Dir, filepath.FromSlash(name)), fixtureMtime, fixtureMtime); err != nil {
		r.t.Fatal(err)
	}
	return photoRef{Asset: aid, Entry: eid}
}

func (r *rig) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(r.fx.Dir, filepath.FromSlash(rel)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.t.Fatal(err)
	}
	return err == nil
}

// entry is the row of an entry; it fails the test when there is none.
func (r *rig) entry(eid id.ID) mEntry {
	r.t.Helper()
	e := r.cat.entry(eid)
	if e == nil {
		r.t.Fatalf("no entry %s", eid)
	}
	return *e
}

func (r *rig) assetExists(aid id.ID) bool { return r.cat.assets[aid] != nil }

func (r *rig) setMissing(eid id.ID) {
	e := r.cat.entry(eid)
	e.state, e.revision = asset.EntryMissing, e.revision+1
}

func (r *rig) hold(eid id.ID) { r.cat.entry(eid).hold = true }

// trashFiles lists the files of the trash directory, by name.
func (r *rig) trashFiles() []string {
	r.t.Helper()
	var out []string
	_ = filepath.WalkDir(filepath.Join(r.fx.Dir, ".lumilio", "trash", "files"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, d.Name())
		}
		return nil
	})
	return out
}

func (r *rig) infoRecords() int {
	r.t.Helper()
	es, err := os.ReadDir(filepath.Join(r.fx.Dir, ".lumilio", "trash", "info"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.t.Fatal(err)
	}
	return len(es)
}

func trashPath(t *testing.T, m trash.RestoreMove) repofs.Path {
	t.Helper()
	p, err := repofs.TrashFilePath(m.TrashID, m.Name())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mediaPath(t *testing.T, rel string) repofs.Path {
	t.Helper()
	p, err := repofs.ParseMedia(rel)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
