package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/stack"
	"lumilio.dev/server/internal/stack/ops"
	"lumilio.dev/server/internal/stack/store"
)

const (
	alice = owner.UserID(2)
	bob   = owner.UserID(3)
)

// fake scripts the catalog and records what the operations asked.
type fake struct {
	owners map[id.ID]owner.UserID // an Asset with no entry does not exist
	active map[id.ID]bool         // an Asset with no entry is active

	info    store.Info
	item    store.MediaItemInfo
	readErr error
	writeEr error
	removed bool
	created int

	sawAnyState []bool
	scopes      []owner.Scope
	created2    [][]id.ID
	removedOf   []id.ID
	detected    []id.ID
}

func (f *fake) OwnerOf(_ *catalog.Reader, _ wait.Deadline, a id.ID, anyState bool) (owner.UserID, error) {
	f.sawAnyState = append(f.sawAnyState, anyState)
	u, ok := f.owners[a]
	if !ok || (!anyState && f.active != nil && !f.active[a]) {
		return 0, assetstore.ErrNotFound
	}
	return u, nil
}

func (f *fake) Stack(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (store.Info, error) {
	f.scopes = append(f.scopes, sc)
	return f.info, f.readErr
}

func (f *fake) MediaItem(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (store.MediaItemInfo, error) {
	f.scopes = append(f.scopes, sc)
	return f.item, f.readErr
}

func (f *fake) CreateManual(_ wait.Deadline, sc owner.Scope, assets []id.ID) (store.Info, error) {
	f.scopes = append(f.scopes, sc)
	f.created2 = append(f.created2, assets)
	return f.info, f.writeEr
}

func (f *fake) RemoveMember(_ wait.Deadline, sc owner.Scope, a id.ID) (bool, error) {
	f.scopes = append(f.scopes, sc)
	f.removedOf = append(f.removedOf, a)
	return f.removed, f.writeEr
}

func (f *fake) Detect(_ wait.Deadline, sc owner.Scope, r id.ID) (store.Detected, error) {
	f.scopes = append(f.scopes, sc)
	f.detected = append(f.detected, r)
	return store.Detected{Created: f.created}, f.writeEr
}

var (
	a1, a2  = id.Nth(1), id.Nth(2)
	unknown = id.Nth(99)
	dl      = wait.Deadline{}
)

func newFake() *fake {
	return &fake{owners: map[id.ID]owner.UserID{a1: alice, a2: alice}, info: store.Info{ID: id.Nth(900), Kind: stack.KindManual}}
}

func svc(f *fake) *ops.Service { return ops.New(ops.Config{Catalog: f}) }

func asUser(u owner.UserID) asset.Caller  { return asset.Caller{Signed: true, User: u} }
func asAdmin(u owner.UserID) asset.Caller { return asset.Caller{Signed: true, User: u, Admin: true} }

func code(t *testing.T, err error) problem.Code {
	t.Helper()
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not a refusal: %v", err)
	}
	return r.Code
}

func TestReadsAreAuthorizedAgainstTheAssetsOwner(t *testing.T) {
	f := newFake()
	s := svc(f)

	if _, err := s.Stack(nil, dl, asUser(alice), a1); err != nil {
		t.Fatalf("the owner: %v", err)
	}
	if _, err := s.Stack(nil, dl, asAdmin(bob), a1); err != nil {
		t.Fatalf("an administrator: %v", err)
	}
	// both ran in the Asset's own partition, the administrator's too
	for i, sc := range f.scopes {
		if u, one := sc.User(); !one || u != alice {
			t.Errorf("read %d ran in scope %v, want alice's", i, sc)
		}
	}
	if _, err := s.Stack(nil, dl, asUser(bob), a1); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user: %v", err)
	}
	if _, err := s.Stack(nil, dl, asset.Caller{}, a1); code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("nobody: %v", err)
	}
	if _, err := s.Stack(nil, dl, asUser(alice), unknown); code(t, err) != problem.AboutNotFound {
		t.Errorf("an unknown asset: %v", err)
	}
	if _, err := s.MediaItem(nil, dl, asUser(bob), a1); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("media item of another user's asset: %v", err)
	}
	for _, anyState := range f.sawAnyState {
		if !anyState {
			t.Error("a read asked for an active Asset only: the reads take any lifecycle state")
		}
	}
}

func TestReadFailures(t *testing.T) {
	f := newFake()
	s := svc(f)
	f.readErr = stack.ErrNotFound
	if _, err := s.Stack(nil, dl, asUser(alice), a1); code(t, err) != problem.AboutNotFound {
		t.Errorf("no stack: %v", err)
	}
	f.readErr = stack.ErrNoMediaItem
	if _, err := s.MediaItem(nil, dl, asUser(alice), a1); code(t, err) != problem.AboutNotFound {
		t.Errorf("no media item: %v", err)
	}
	boom := errors.New("boom")
	f.readErr = boom
	// legacy: any failure of either read is a 404
	if _, err := s.Stack(nil, dl, asUser(alice), a1); code(t, err) != problem.AboutNotFound {
		t.Errorf("another stack failure: %v", err)
	}
	if _, err := s.MediaItem(nil, dl, asUser(alice), a1); code(t, err) != problem.AboutNotFound {
		t.Errorf("another media item failure: %v", err)
	}
}

func TestCreateChecksEveryAssetBeforeWriting(t *testing.T) {
	f := newFake()
	f.owners[id.Nth(3)] = bob
	s := svc(f)

	if _, err := s.Create(dl, asUser(alice), []id.ID{a1, id.Nth(3)}); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user's asset: %v", err)
	}
	if _, err := s.Create(dl, asUser(alice), []id.ID{a1, unknown}); code(t, err) != problem.AboutNotFound {
		t.Errorf("an unknown asset: %v", err)
	}
	if len(f.created2) != 0 {
		t.Fatalf("a refused request wrote: %v", f.created2)
	}
	f.active = map[id.ID]bool{a1: true, a2: false}
	if _, err := s.Create(dl, asUser(alice), []id.ID{a1, a2}); code(t, err) != problem.AboutNotFound {
		t.Errorf("an inactive asset: %v", err)
	}
	for _, anyState := range f.sawAnyState {
		if anyState {
			t.Error("a change read an Asset in any lifecycle state")
		}
	}
	f.active = nil
	if _, err := s.Create(dl, asUser(alice), []id.ID{a1, a2}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if u, one := f.scopes[len(f.scopes)-1].User(); !one || u != alice || len(f.created2) != 1 {
		t.Errorf("a user's create ran in scope %v", f.scopes[len(f.scopes)-1])
	}
	// An administrator stacks anyone's: the write sees everyone.
	if _, err := s.Create(dl, asAdmin(bob), []id.ID{a1, id.Nth(3)}); err != nil {
		t.Fatalf("admin create: %v", err)
	}
	if !f.scopes[len(f.scopes)-1].IsEveryone() {
		t.Errorf("an administrator's create ran in scope %v", f.scopes[len(f.scopes)-1])
	}
}

func TestCreateMapsItsRefusals(t *testing.T) {
	f := newFake()
	s := svc(f)
	for _, tc := range []struct {
		err  error
		want problem.Code
	}{
		{stack.ErrAlreadyStacked, problem.AboutConflict},
	} {
		f.writeEr = tc.err
		if _, err := s.Create(dl, asUser(alice), []id.ID{a1, a2}); code(t, err) != tc.want {
			t.Errorf("%v: %v", tc.err, err)
		}
	}
	// a committed create whose normalize dissolved the stack answers an Info
	// of no kind: the old answer of that commit (B7)
	f.writeEr, f.info = nil, store.Info{ID: id.Nth(900)}
	if _, err := s.Create(dl, asUser(alice), []id.ID{a1, a2}); code(t, err) != problem.StackOwnersDiffer || !errors.Is(err, stack.ErrScopeDiffers) {
		t.Errorf("a dissolved create: %v", err)
	}
	f.info = store.Info{ID: id.Nth(900), Kind: stack.KindManual}
	// the old server answered a plain error, a 500, for these
	for _, e := range []error{stack.ErrTooFew, stack.ErrNoMediaItem} {
		f.writeEr = e
		_, err := s.Create(dl, asUser(alice), []id.ID{a1, a2})
		var r problem.Refusal
		if !errors.Is(err, e) || errors.As(err, &r) {
			t.Errorf("%v: %v", e, err)
		}
	}
}

func TestRemoveAnswersSuccessWhateverWasThere(t *testing.T) {
	f := newFake()
	s := svc(f)
	for _, removed := range []bool{true, false} {
		f.removed = removed
		if err := s.Remove(dl, asUser(alice), a1); err != nil {
			t.Errorf("removed=%v: %v", removed, err)
		}
	}
	if u, one := f.scopes[0].User(); !one || u != alice {
		t.Errorf("scope %v", f.scopes[0])
	}
	if err := s.Remove(dl, asUser(bob), a1); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user: %v", err)
	}
	if err := s.Remove(dl, asUser(alice), unknown); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown: %v", err)
	}
	if len(f.removedOf) != 2 {
		t.Errorf("%d removals asked", len(f.removedOf))
	}
}

func TestDetectRunsOverEveryOwner(t *testing.T) {
	f := newFake()
	f.created = 3
	n, err := svc(f).Detect(dl, id.Nth(7))
	if err != nil || n != 3 || len(f.detected) != 1 || f.detected[0] != id.Nth(7) || !f.scopes[0].IsEveryone() {
		t.Errorf("%d %v %v %v", n, err, f.detected, f.scopes)
	}
	boom := errors.New("boom")
	f.writeEr = boom
	if _, err := svc(f).Detect(dl, id.Nth(7)); !errors.Is(err, boom) {
		t.Errorf("%v", err)
	}
}
