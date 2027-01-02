package ops

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/trash"
)

var (
	epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	dl    = wait.WriteForeground.Start(clock.NewFake(epoch))
	repo  = id.Nth(5)
	gid   = id.Nth(6)
	keep  = id.Nth(10)
	dup   = id.Nth(11)
)

// fakeCatalog records what the operations call, in order, and answers what a
// test sets.
type fakeCatalog struct {
	log        *[]string
	scan       store.Scan
	facts      duplicate.MergeFacts
	factsErr   error
	mergeErr   error
	merged     store.Merged
	drafts     []duplicate.Draft
	gotScope   owner.Scope
	gotReq     duplicate.MergeRequest
	gotPlan    duplicate.MergePlan
	readerSeen *catalog.Reader
	dismissErr error
	undoFacts  duplicate.UndoFacts
	undoErr    error
	page       store.Page
	members    map[id.ID]assetstore.Asset
	gotQuery   store.Query
	membersFor int
}

func (f *fakeCatalog) note(s string) { *f.log = append(*f.log, s) }

func (f *fakeCatalog) Candidates(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (store.Scan, error) {
	f.note("candidates")
	f.readerSeen, f.gotScope = r, sc
	return f.scan, nil
}

func (f *fakeCatalog) Replace(_ wait.Deadline, _ owner.Scope, _ id.ID, d []duplicate.Draft) error {
	f.note("replace")
	f.drafts = d
	return nil
}

func (f *fakeCatalog) MergeFacts(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, req duplicate.MergeRequest) (duplicate.MergeFacts, error) {
	f.note("facts")
	f.gotScope, f.gotReq = sc, req
	return f.facts, f.factsErr
}

func (f *fakeCatalog) Merge(_ wait.Deadline, _ owner.Scope, plan duplicate.MergePlan) (store.Merged, error) {
	f.note("merge")
	f.gotPlan = plan
	return f.merged, f.mergeErr
}

func (f *fakeCatalog) Dismiss(_ wait.Deadline, sc owner.Scope, _ id.ID) error {
	f.note("dismiss")
	f.gotScope = sc
	return f.dismissErr
}

func (f *fakeCatalog) UndoFacts(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (duplicate.UndoFacts, error) {
	f.note("undo-facts")
	f.gotScope = sc
	return f.undoFacts, nil
}

func (f *fakeCatalog) Undo(_ wait.Deadline, _ owner.Scope, _ id.ID) error {
	f.note("undo")
	return f.undoErr
}

func (f *fakeCatalog) Group(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (duplicate.Detail, error) {
	f.note("group")
	f.gotScope = sc
	return duplicate.Detail{Group: duplicate.Group{ID: gid}, Members: []duplicate.Member{{Asset: keep}}}, nil
}

func (f *fakeCatalog) List(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, q store.Query) (store.Page, error) {
	f.note("list")
	f.gotScope, f.gotQuery = sc, q
	return f.page, nil
}

func (f *fakeCatalog) Summary(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, r id.ID) (duplicate.Summary, error) {
	f.note("summary")
	f.gotScope = sc
	return duplicate.Summary{PendingGroups: 4}, nil
}

func (f *fakeCatalog) Members(_ *catalog.Reader, _ wait.Deadline, _ owner.Scope, d []duplicate.Detail) (map[id.ID]assetstore.Asset, error) {
	f.note("members")
	f.membersFor = len(d)
	return f.members, nil
}

type fakeTrash struct {
	log  *[]string
	err  error
	got  TrashRequest
	last wait.Deadline
}

func (f *fakeTrash) Delete(d wait.Deadline, req TrashRequest) error {
	*f.log = append(*f.log, "delete")
	f.got, f.last = req, d
	return f.err
}

func (f *fakeTrash) Restore(d wait.Deadline, req TrashRequest) error {
	*f.log = append(*f.log, "restore")
	f.got, f.last = req, d
	return f.err
}

type rig struct {
	log *[]string
	cat *fakeCatalog
	del *fakeTrash
	svc *Service
	rd  *Reads
}

func newRig() *rig {
	log := new([]string)
	cat := &fakeCatalog{log: log, facts: duplicate.MergeFacts{
		Visible: true, Status: duplicate.Pending, Method: duplicate.MethodPHash,
		Members: []duplicate.Member{{Asset: keep, FileSize: 9}, {Asset: dup, FileSize: 7}}, KeeperActive: true,
	}, merged: store.Merged{Group: gid, Keeper: keep, Duplicates: []id.ID{dup}, Recovered: 7}}
	cat.undoFacts = duplicate.UndoFacts{
		Visible: true, Group: duplicate.Group{ID: gid, Status: duplicate.Merged, Keeper: keep, AssetCount: 2, Changes: &duplicate.Changes{Trashed: []id.ID{dup}}},
		Members: []duplicate.Member{{Asset: keep, Lifecycle: asset.LifecycleActive}, {Asset: dup, Lifecycle: asset.LifecycleTrashed}},
	}
	svc := New(Config{Catalog: cat, Clock: clock.NewFake(epoch)})
	del := &fakeTrash{log: log}
	_ = svc.RegisterTrash(del) // a first registration cannot be refused; TestRegisterTrash holds it
	return &rig{log: log, cat: cat, del: del, svc: svc, rd: NewReads(ReadsConfig{Catalog: cat})}
}

func (r *rig) calls() []string { return append([]string(nil), *r.log...) }

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// asked is the merge every test asks for: the group and its keeper.
var asked = MergeIn{Request: duplicate.MergeRequest{Group: gid, Keeper: keep}}

// INV-36: the duplicates go to the trash first; the catalog merge follows, and
// only when the trash took them all.
func TestMergeDeletesFirstThenMerges(t *testing.T) {
	r := newRig()
	got, err := r.svc.Merge(dl, owner.Of(3), MergeIn{Request: asked.Request, RequestID: "key-1", User: 3})
	if err != nil || got.Recovered != 7 {
		t.Fatalf("%+v, %v", got, err)
	}
	if want := []string{"facts", "delete", "merge"}; !eq(r.calls(), want) {
		t.Fatalf("calls %v, want %v", r.calls(), want)
	}
	if r.del.got.RequestID != "key-1" || r.del.got.Actor != "web:user:3" || r.del.got.User != 3 || len(r.del.got.Assets) != 1 || r.del.got.Assets[0] != dup ||
		r.del.got.Scope != owner.Of(3) {
		t.Errorf("delete request %+v", r.del.got)
	}
	p := r.cat.gotPlan
	if len(p.Duplicates) != 1 || p.Duplicates[0] != dup || p.Keeper != keep || p.Group != gid || p.RecoveredBytes() != 7 {
		t.Errorf("the merge is not of the set that was trashed: %+v", p)
	}
}

// A refused Delete leaves the group pending and merges nothing, whatever the
// reason; it is pending x merge's refusal, and the rejection reaches the
// caller unchanged.
func TestMergeWhenTheTrashRefuses(t *testing.T) {
	r := newRig()
	r.del.err = &trash.Rejection{Reason: trash.ReasonRepositoryOffline, Asset: dup}
	_, err := r.svc.Merge(dl, owner.Of(3), asked)
	var rej *trash.Rejection
	if !errors.As(err, &rej) || !errors.Is(err, trash.ErrRejected) {
		t.Fatalf("%v", err)
	}
	if _, ok := duplicate.RefusedFor(err, duplicate.Pending, duplicate.EvMerge); !ok {
		t.Errorf("%v is not pending x merge's refusal", err)
	}
	if want := []string{"facts", "delete"}; !eq(r.calls(), want) {
		t.Errorf("calls %v, want %v", r.calls(), want)
	}
}

// Every refusal before the Delete is the table's, and moves no file.
func TestMergeRefusalsMoveNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		mod  func(*duplicate.MergeFacts)
		want error
	}{
		{"absent", func(f *duplicate.MergeFacts) { f.Visible = false }, duplicate.ErrNotFound},
		{"resolved", func(f *duplicate.MergeFacts) { f.Status = duplicate.Merged }, duplicate.ErrAlreadyResolved},
		{"keeper alone", func(f *duplicate.MergeFacts) { f.Members = f.Members[:1] }, duplicate.ErrKeeperInvalid},
		{"keeper inactive", func(f *duplicate.MergeFacts) { f.KeeperActive = false }, duplicate.ErrKeeperInvalid},
	} {
		r := newRig()
		c.mod(&r.cat.facts)
		_, err := r.svc.Merge(dl, owner.Of(3), asked)
		if !errors.Is(err, c.want) || !duplicate.Refused(err) {
			t.Errorf("%s: %v, want the table's %v", c.name, err, c.want)
		}
		if want := []string{"facts"}; !eq(r.calls(), want) {
			t.Errorf("%s: calls %v", c.name, r.calls())
		}
	}
	r := newRig()
	r.cat.factsErr = errors.New("disk")
	if _, err := r.svc.Merge(dl, owner.Of(3), asked); err == nil || duplicate.Refused(err) {
		t.Errorf("a failed read: %v", err)
	}
}

// A request without a group or a keeper is refused before the read.
func TestMergeRequestAloneBeforeTheRead(t *testing.T) {
	for _, req := range []duplicate.MergeRequest{{Keeper: keep}, {Group: gid}} {
		r := newRig()
		if _, err := r.svc.Merge(dl, owner.Of(3), MergeIn{Request: req}); !errors.Is(err, duplicate.ErrKeeperInvalid) {
			t.Errorf("%+v: %v", req, err)
		}
		if len(r.calls()) != 0 {
			t.Errorf("%+v: calls %v", req, r.calls())
		}
	}
}

// No trash at all is pending x merge's internal error, and it comes before
// the keeper's lifecycle (legacy order, service.go:869-877).
func TestMergeNoTrashBeforeTheKeeper(t *testing.T) {
	bare := newRig()
	bare.svc = New(Config{Catalog: bare.cat})
	bare.cat.facts.KeeperActive = false
	_, err := bare.svc.Merge(dl, owner.Of(3), asked)
	if !errors.Is(err, ErrNoTrash) || !duplicate.Refused(err) {
		t.Errorf("no trash: %v", err)
	}
	if want := []string{"facts"}; !eq(bare.calls(), want) {
		t.Errorf("calls %v", bare.calls())
	}
}

// The catalog stage refuses after the files went: the write decision's own
// refusal reaches the caller unchanged, a group a detection replaced
// meanwhile ErrAlreadyResolved (questions E89), a keeper or duplicate that
// cannot be read ErrMergeFailed (the group stays pending, questions E90).
func TestMergeStageTwoFailure(t *testing.T) {
	for _, c := range []struct {
		facts duplicate.WriteFacts
		want  error
	}{
		{duplicate.WriteFacts{}, duplicate.ErrAlreadyResolved},
		{duplicate.WriteFacts{Visible: true, Status: duplicate.Pending, DuplicatesPresent: true}, duplicate.ErrMergeFailed},
	} {
		r := newRig()
		_, r.cat.mergeErr = duplicate.DecideMergeWrite(c.facts)
		_, err := r.svc.Merge(dl, owner.Of(3), asked)
		if !errors.Is(err, c.want) || !duplicate.Refused(err) {
			t.Fatalf("%+v: %v", c.facts, err)
		}
		if want := []string{"facts", "delete", "merge"}; !eq(r.calls(), want) {
			t.Errorf("calls %v", r.calls())
		}
	}
}

func TestMergeActorOfNobody(t *testing.T) {
	r := newRig()
	if _, err := r.svc.Merge(dl, owner.Everyone(), asked); err != nil {
		t.Fatal(err)
	}
	if r.del.got.Actor != "web:user" || r.del.got.User != 0 {
		t.Errorf("%+v", r.del.got)
	}
}

// An undo restores what is in the trash, in the caller's scope and name, and
// only then writes; what the user restored already is left alone.
func TestUndoRestoresFirstThenWrites(t *testing.T) {
	r := newRig()
	if err := r.svc.Undo(dl, owner.Of(3), gid, 3); err != nil {
		t.Fatal(err)
	}
	if want := []string{"undo-facts", "restore", "undo"}; !eq(r.calls(), want) {
		t.Fatalf("calls %v, want %v", r.calls(), want)
	}
	if got := r.del.got; len(got.Assets) != 1 || got.Assets[0] != dup || got.Scope != owner.Of(3) || got.Actor != "web:user:3" || got.User != 3 {
		t.Errorf("restore request %+v", got)
	}
	r = newRig()
	r.cat.undoFacts.Members[1].Lifecycle = asset.LifecycleActive
	if err := r.svc.Undo(dl, owner.Of(3), gid, 3); err != nil || !eq(r.calls(), []string{"undo-facts", "undo"}) {
		t.Errorf("%v, calls %v", err, r.calls())
	}
}

func TestUndoRefusalsWriteNothing(t *testing.T) {
	r := newRig()
	r.del.err = &trash.Rejection{Reason: trash.ReasonRepositoryOffline, Asset: dup}
	err := r.svc.Undo(dl, owner.Of(3), gid, 3)
	if _, ok := duplicate.RefusedFor(err, duplicate.Merged, duplicate.EvUndo); !ok || !errors.Is(err, trash.ErrRejected) || !eq(r.calls(), []string{"undo-facts", "restore"}) {
		t.Errorf("%v, calls %v", err, r.calls())
	}
	r = newRig()
	r.cat.undoFacts.Group.AssetCount = 3
	if err := r.svc.Undo(dl, owner.Of(3), gid, 3); !errors.Is(err, duplicate.ErrUndoGone) || !eq(r.calls(), []string{"undo-facts"}) {
		t.Errorf("%v, calls %v", err, r.calls())
	}
	r = newRig()
	svc := New(Config{Catalog: r.cat, Clock: clock.NewFake(epoch)})
	if err := svc.Undo(dl, owner.Of(3), gid, 3); !errors.Is(err, ErrNoTrash) {
		t.Errorf("%v", err)
	}
}

func TestDismissIsTheCatalogsDecision(t *testing.T) {
	r := newRig()
	if err := r.svc.Dismiss(dl, owner.Of(4), gid); err != nil || r.cat.gotScope != owner.Of(4) {
		t.Fatalf("%v %v", err, r.cat.gotScope)
	}
	r.cat.dismissErr = duplicate.ErrNotFound
	if err := r.svc.Dismiss(dl, owner.Of(4), gid); !errors.Is(err, duplicate.ErrNotFound) {
		t.Errorf("%v", err)
	}
}

// A detection reads the candidates, groups them with the pure function and
// swaps the pending groups once, in the scope it was given.
func TestDetect(t *testing.T) {
	r := newRig()
	rd := &catalog.Reader{}
	r.svc = New(Config{Catalog: r.cat, Reader: rd, Clock: clock.NewFake(epoch)})
	h := make([]float32, duplicate.HashBits)
	r.cat.scan = store.Scan{Candidates: []duplicate.Candidate{
		{Asset: id.Nth(1), Owner: 1, FileSize: 20, Vector: h}, {Asset: id.Nth(2), Owner: 1, FileSize: 10, Vector: h},
		{Asset: id.Nth(3), Owner: 1, FileSize: 5},
	}}
	got, err := r.svc.Detect(dl, owner.Everyone(), repo)
	if err != nil || got.Result != (duplicate.Result{Groups: 1, PHash: 1, AssetsAffected: 2}) || !got.GeneratedAt.Equal(epoch) {
		t.Fatalf("%+v, %v", got, err)
	}
	if want := []string{"candidates", "replace"}; !eq(r.calls(), want) {
		t.Errorf("calls %v", r.calls())
	}
	if r.cat.readerSeen != rd || r.cat.gotScope != owner.Everyone() || len(r.cat.drafts) != 1 {
		t.Errorf("reader %v scope %v drafts %d", r.cat.readerSeen, r.cat.gotScope, len(r.cat.drafts))
	}
	// Nothing to group still replaces: the pending groups of the Repository go.
	r2 := newRig()
	if got, err := r2.svc.Detect(dl, owner.Everyone(), repo); err != nil || got.Result != (duplicate.Result{}) {
		t.Errorf("%+v, %v", got, err)
	}
	if want := []string{"candidates", "replace"}; !eq(r2.calls(), want) {
		t.Errorf("calls %v", r2.calls())
	}
}

// The list normalizes its page, defaults the status to pending, and reads the
// member Assets of the page once.
func TestListNormalizesAndLoadsMembers(t *testing.T) {
	r := newRig()
	r.cat.page = store.Page{Total: 9, Groups: []duplicate.Detail{{Group: duplicate.Group{ID: gid}}, {Group: duplicate.Group{ID: id.Nth(7)}}}}
	r.cat.members = map[id.ID]assetstore.Asset{keep: {ID: keep}}
	got, err := r.rd.Groups(nil, dl, owner.Of(2), Filter{Repository: repo, Limit: 500, Offset: -1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Limit != 20 || got.Offset != 0 || got.Total != 9 || len(got.Groups) != 2 {
		t.Errorf("%+v", got)
	}
	if q := r.cat.gotQuery; q.Status != duplicate.Pending || q.Limit != 20 || q.Offset != 0 || q.Repository != repo || r.cat.gotScope != owner.Of(2) {
		t.Errorf("query %+v scope %v", q, r.cat.gotScope)
	}
	if want := []string{"list", "members"}; !eq(r.calls(), want) || r.cat.membersFor != 2 {
		t.Errorf("calls %v, members for %d", r.calls(), r.cat.membersFor)
	}

	empty := newRig()
	got, err = empty.rd.Groups(nil, dl, owner.Of(2), Filter{Status: duplicate.Merged, Limit: 7, Offset: 3})
	if err != nil || len(got.Groups) != 0 || got.Limit != 7 || got.Offset != 3 || empty.cat.gotQuery.Status != duplicate.Merged {
		t.Errorf("%+v, %v", got, err)
	}
	if want := []string{"list"}; !eq(empty.calls(), want) {
		t.Errorf("an empty page reads no Assets: %v", empty.calls())
	}
}

func TestGroupAndSummary(t *testing.T) {
	r := newRig()
	r.cat.members = map[id.ID]assetstore.Asset{keep: {ID: keep}}
	g, err := r.rd.Group(nil, dl, owner.Of(2), gid)
	if err != nil || g.Detail.Group.ID != gid || len(g.Assets) != 1 {
		t.Fatalf("%+v, %v", g, err)
	}
	s, err := r.rd.Summary(nil, dl, owner.Everyone(), repo)
	if err != nil || s.PendingGroups != 4 || r.cat.gotScope != owner.Everyone() {
		t.Errorf("%+v, %v", s, err)
	}
}

// The production read catalog refuses a call with no reader instead of
// substituting one (DESIGN 9.3), and holds nothing.
func TestLiveReadsNeedAReader(t *testing.T) {
	rc := NewReadCatalog()
	if _, err := rc.Group(nil, dl, owner.Everyone(), gid); !errors.Is(err, errNoReader) {
		t.Errorf("%v", err)
	}
	if _, err := rc.List(nil, dl, owner.Everyone(), store.Query{}); !errors.Is(err, errNoReader) {
		t.Errorf("%v", err)
	}
	if _, err := rc.Summary(nil, dl, owner.Everyone(), id.ID{}); !errors.Is(err, errNoReader) {
		t.Errorf("%v", err)
	}
	if _, err := rc.Members(nil, dl, owner.Everyone(), nil); !errors.Is(err, errNoReader) {
		t.Errorf("%v", err)
	}
	if _, err := (liveCatalog{}).Candidates(nil, dl, owner.Everyone(), repo); !errors.Is(err, errNoReader) {
		t.Errorf("%v", err)
	}
	if _, err := (liveCatalog{}).MergeFacts(nil, dl, owner.Everyone(), duplicate.MergeRequest{}); !errors.Is(err, errNoReader) {
		t.Errorf("%v", err)
	}
}

// Amendment 473: the registration refuses nil and a second Delete, keeps the
// first, and a merge with nothing registered touches neither trash nor catalog
// Merge.
func TestRegisterTrash(t *testing.T) {
	r := newRig()
	if err := New(Config{}).RegisterTrash(nil); !errors.Is(err, ErrTrash) {
		t.Errorf("nil: %v", err)
	}
	second := &fakeTrash{log: r.log}
	if err := r.svc.RegisterTrash(second); !errors.Is(err, ErrTrash) {
		t.Errorf("second: %v", err)
	}
	if _, err := r.svc.Merge(dl, owner.Of(3), asked); err != nil {
		t.Fatal(err)
	}
	if len(r.del.got.Assets) == 0 || len(second.got.Assets) != 0 {
		t.Errorf("the first fake must be called: first %v second %v", r.del.got, second.got)
	}
}

func TestMergeWithNoRegistration(t *testing.T) {
	r := newRig()
	r.svc = New(Config{Catalog: r.cat})
	if _, err := r.svc.Merge(dl, owner.Of(3), asked); !errors.Is(err, ErrNoTrash) {
		t.Fatalf("%v", err)
	}
	if want := []string{"facts"}; !eq(r.calls(), want) {
		t.Errorf("calls %v", r.calls())
	}
}
