package ops_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	"lumilio.dev/server/internal/asset/ops"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

const (
	admin = owner.UserID(1)
	alice = owner.UserID(2)
	bob   = owner.UserID(3)
)

var testNow = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

var (
	a1   = id.Nth(11)
	repo = id.Nth(2001)
)

// fake scripts the catalog and records what the operations asked.
type fake struct {
	owners map[id.ID]owner.UserID // an Asset with no entry does not exist
	active map[id.ID]bool         // an Asset with no entry is active
	typ    asset.Type
	places []compose.Place

	exif     string
	limit    int
	readErr  error
	writeErr error
	beginErr error
	endErr   error

	reg       *registry // the registry the Service under test was given
	beganLive bool      // the holder was live when BeginWork was called
	endedLive bool      // the holder was live when EndWork was called

	calls    []string
	scopes   []owner.Scope
	anyState []bool
	doc      json.RawMessage
	stages   []pipeline.Stage
	rating   int64
	liked    bool
	tagName  string
	tagID    int64
	holder   string
	released bool
}

func (f *fake) OwnerOf(_ *catalog.Reader, _ wait.Deadline, a id.ID, anyState bool) (owner.UserID, error) {
	f.anyState = append(f.anyState, anyState)
	u, ok := f.owners[a]
	if !ok || (!anyState && f.active != nil && !f.active[a]) {
		return 0, assetstore.ErrNotFound
	}
	return u, nil
}

func (f *fake) call(name string, sc owner.Scope) {
	f.calls, f.scopes = append(f.calls, name), append(f.scopes, sc)
}

func (f *fake) Detail(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (compose.Read, error) {
	f.call("detail", sc)
	return compose.Read{}, f.readErr
}

func (f *fake) Exif(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (string, error) {
	f.call("exif", sc)
	return f.exif, f.readErr
}

func (f *fake) Tags(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) ([]assetstore.TagOn, error) {
	f.call("tags", sc)
	return nil, f.readErr
}

func (f *fake) Vocabulary(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ string, limit int) ([]assetstore.Tag, error) {
	f.call("vocabulary", sc)
	f.limit = limit
	return nil, f.readErr
}

func (f *fake) Active(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, a id.ID) (compose.Active, error) {
	f.call("active", sc)
	return compose.Active{Asset: a, Type: f.typ, Content: id.Nth(99)}, f.readErr
}

func (f *fake) Places(_ *catalog.Reader, _ access.Stamper, _ wait.Deadline, sc owner.Scope, _ id.ID) (access.Stamped[[]compose.Place], error) {
	f.call("places", sc)
	if f.readErr != nil {
		return access.Stamped[[]compose.Place]{}, f.readErr
	}
	return access.Stamped[[]compose.Place]{Value: f.places}, nil
}

func (f *fake) Rate(_ wait.Deadline, sc owner.Scope, _ id.ID, rating int64) error {
	f.call("rate", sc)
	f.rating = rating
	return f.writeErr
}

func (f *fake) Like(_ wait.Deadline, sc owner.Scope, _ id.ID, liked bool) error {
	f.call("like", sc)
	f.liked = liked
	return f.writeErr
}

func (f *fake) RateAndLike(_ wait.Deadline, sc owner.Scope, _ id.ID, rating int64, liked bool) error {
	f.call("rate-and-like", sc)
	f.rating, f.liked = rating, liked
	return f.writeErr
}

func (f *fake) Describe(_ wait.Deadline, sc owner.Scope, _ id.ID, _ string) error {
	f.call("describe", sc)
	return f.writeErr
}

func (f *fake) SetSpecific(_ wait.Deadline, sc owner.Scope, _ id.ID, doc json.RawMessage) error {
	f.call("set-specific", sc)
	f.doc = doc
	return f.writeErr
}

func (f *fake) AddTag(_ wait.Deadline, sc owner.Scope, _ id.ID, name string) (assetstore.Tag, error) {
	f.call("add-tag", sc)
	f.tagName = name
	return assetstore.Tag{ID: 7, Name: name}, f.writeErr
}

func (f *fake) RemoveTag(_ wait.Deadline, sc owner.Scope, _ id.ID, tagID int64) error {
	f.call("remove-tag", sc)
	f.tagID = tagID
	return f.writeErr
}

func (f *fake) Reprocess(_ wait.Deadline, sc owner.Scope, _ id.ID, stages []pipeline.Stage) (compose.Reprocessed, error) {
	f.call("reprocess", sc)
	f.stages = stages
	return compose.Reprocessed{Receipt: id.Nth(500)}, f.writeErr
}

func (f *fake) BeginWork(_ wait.Deadline, _ id.ID, holder string) error {
	f.call("begin", owner.Scope{})
	f.holder = holder
	f.beganLive = f.reg != nil && f.reg.live[holder]
	return f.beginErr
}

func (f *fake) EndWork(_ wait.Deadline, _ id.ID, holder string) error {
	f.call("end", owner.Scope{})
	f.released = holder == f.holder
	f.endedLive = f.reg != nil && f.reg.live[holder]
	return f.endErr
}

// stream scripts the open of an original: err for every Repository, or the
// Repository's own entry in errs.
type stream struct {
	err    error
	errs   map[id.ID]error
	opened []id.ID
	repos  []repofs.Repo // the handles the opens were given
}

func (s *stream) WithStream(r repofs.Repo, _ repofs.Path, _ func(io.ReadSeeker, int64, int64) error) error {
	s.opened = append(s.opened, r.ID)
	s.repos = append(s.repos, r)
	if err, ok := s.errs[r.ID]; ok {
		return err
	}
	return s.err
}

// registry is the generation's holder registry: it records the holders live
// while the function ran.
type registry struct {
	seen []string        // every holder registered, in order
	live map[string]bool // the holders registered right now
}

func (r *registry) WithActivity(holder string, fn func() error) error {
	if r.live == nil {
		r.live = map[string]bool{}
	}
	r.seen = append(r.seen, holder)
	r.live[holder] = true
	defer delete(r.live, holder)
	return fn()
}

func newFake() *fake {
	return &fake{
		owners: map[id.ID]owner.UserID{a1: alice},
		typ:    asset.Photo,
		places: []compose.Place{{Entry: id.Nth(30), Path: "a.jpg", Repository: activeRepo()}},
	}
}

func activeRepo() storagestore.Repo {
	return storagestore.Repo{Repository: storage.Repository{
		ID: repo, Path: "/data/one", Location: id.Nth(1001), Reachability: storage.ReachActive,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
	}}
}

func newService(f *fake, s *stream, reg *registry) *ops.Service {
	f.reg = reg
	return ops.New(ops.Config{Catalog: f, Clock: clock.NewFake(testNow), IDs: &id.Sequence{}, Reads: s, Activities: reg})
}

func problemCode(t *testing.T, err error) problem.Code {
	t.Helper()
	code, ok := codeOf(err)
	if !ok {
		t.Fatalf("%v is no Problem", err)
	}
	return code
}

func codeOf(err error) (problem.Code, bool) {
	var r problem.Refusal
	if errors.As(err, &r) {
		return r.Code, true
	}
	return "", false
}

// The access order of every per-Asset route is the old one: a missing Asset is
// 404 before an anonymous caller is 401 before another user is 403, and the
// scope of every later read and write is the Asset's owner's, an
// administrator's too (DESIGN 6.3, amendment 445). A read takes an Asset in any
// state, a change an active one.
func TestAccessOrder(t *testing.T) {
	routes := []struct {
		name   string
		anyAll bool // a read: any lifecycle state
		call   func(f *fake, who asset.Caller, a id.ID) error
	}{
		{"detail", true, func(f *fake, who asset.Caller, a id.ID) error {
			_, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Detail(nil, wait.Deadline{}, who, a)
			return err
		}},
		{"exif", true, func(f *fake, who asset.Caller, a id.ID) error {
			f.exif = `{}`
			_, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Exif(nil, wait.Deadline{}, who, a)
			return err
		}},
		{"tags", true, func(f *fake, who asset.Caller, a id.ID) error {
			_, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Tags(nil, wait.Deadline{}, who, a)
			return err
		}},
		{"rate", false, func(f *fake, who asset.Caller, a id.ID) error {
			return newService(f, &stream{}, &registry{}).Rate(wait.Deadline{}, who, a, 3)
		}},
		{"like", false, func(f *fake, who asset.Caller, a id.ID) error {
			return newService(f, &stream{}, &registry{}).Like(wait.Deadline{}, who, a, true)
		}},
		{"rate-and-like", false, func(f *fake, who asset.Caller, a id.ID) error {
			return newService(f, &stream{}, &registry{}).RateAndLike(wait.Deadline{}, who, a, 3, true)
		}},
		{"describe", false, func(f *fake, who asset.Caller, a id.ID) error {
			return newService(f, &stream{}, &registry{}).Describe(wait.Deadline{}, who, a, "d")
		}},
		{"update-specific", false, func(f *fake, who asset.Caller, a id.ID) error {
			return newService(f, &stream{}, &registry{}).UpdateSpecific(wait.Deadline{}, who, a, json.RawMessage(`{}`))
		}},
		{"add-tag", false, func(f *fake, who asset.Caller, a id.ID) error {
			_, err := newService(f, &stream{}, &registry{}).AddTag(wait.Deadline{}, who, a, "t")
			return err
		}},
		{"remove-tag", false, func(f *fake, who asset.Caller, a id.ID) error {
			return newService(f, &stream{}, &registry{}).RemoveTag(wait.Deadline{}, who, a, 4)
		}},
		{"reprocess", false, func(f *fake, who asset.Caller, a id.ID) error {
			_, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, who, a, nil, false)
			return err
		}},
	}
	nobody := asset.Caller{}
	owner1 := asset.Caller{Signed: true, User: alice}
	other := asset.Caller{Signed: true, User: bob}
	adm := asset.Caller{Signed: true, User: admin, Admin: true}
	for _, r := range routes {
		t.Run(r.name, func(t *testing.T) {
			f := newFake()
			if err := r.call(f, owner1, id.Nth(404)); problemCode(t, err) != problem.AboutNotFound {
				t.Errorf("a missing Asset: %v", err)
			}
			if err := r.call(f, nobody, id.Nth(404)); problemCode(t, err) != problem.AboutNotFound {
				t.Errorf("a missing Asset, anonymous: the 404 comes first: %v", err)
			}
			if len(f.calls) != 0 {
				t.Errorf("a refused request read or wrote: %v", f.calls)
			}
			if err := r.call(f, nobody, a1); problemCode(t, err) != problem.AuthAuthenticationRequired {
				t.Errorf("anonymous: %v", err)
			}
			if err := r.call(f, other, a1); problemCode(t, err) != problem.AuthPermissionDenied {
				t.Errorf("another user: %v", err)
			}
			if len(f.calls) != 0 {
				t.Errorf("a refused request read or wrote: %v", f.calls)
			}
			for _, who := range []asset.Caller{owner1, adm} {
				f.calls, f.scopes = nil, nil
				if err := r.call(f, who, a1); err != nil {
					t.Fatalf("%+v: %v", who, err)
				}
				if len(f.scopes) == 0 {
					t.Fatalf("%+v: nothing was asked", who)
				}
				for i, sc := range f.scopes {
					if f.calls[i] == "begin" || f.calls[i] == "end" {
						continue // the Repository's activity has no scope
					}
					if u, ok := sc.User(); !ok || u != alice {
						t.Errorf("%+v: %s ran in scope %v, want the owner's own", who, f.calls[i], sc)
					}
				}
			}
			for _, any := range f.anyState {
				if any != r.anyAll {
					t.Errorf("anyState = %v, want %v", any, r.anyAll)
					break
				}
			}
		})
	}
}

// A trashed Asset is readable and not changeable: the change is 404.
func TestChangeNeedsAnActiveAsset(t *testing.T) {
	f := newFake()
	f.active = map[id.ID]bool{a1: false}
	who := asset.Caller{Signed: true, User: alice}
	if _, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Tags(nil, wait.Deadline{}, who, a1); err != nil {
		t.Errorf("a read of a trashed Asset: %v", err)
	}
	if err := newService(f, &stream{}, &registry{}).Rate(wait.Deadline{}, who, a1, 1); problemCode(t, err) != problem.AboutNotFound {
		t.Errorf("a change of a trashed Asset: %v", err)
	}
}

// An Asset that a purge took between the authorization and the statement is
// not found.
func TestPurgeRace(t *testing.T) {
	f := newFake()
	f.writeErr = compose.ErrNoAsset
	who := asset.Caller{Signed: true, User: alice}
	if err := newService(f, &stream{}, &registry{}).Like(wait.Deadline{}, who, a1, true); problemCode(t, err) != problem.AboutNotFound {
		t.Errorf("like: %v", err)
	}
	if _, err := newService(f, &stream{}, &registry{}).AddTag(wait.Deadline{}, who, a1, "x"); problemCode(t, err) != problem.AboutNotFound {
		t.Errorf("add tag: %v", err)
	}
	f.readErr = compose.ErrNoAsset
	if _, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Tags(nil, wait.Deadline{}, who, a1); problemCode(t, err) != problem.AboutNotFound {
		t.Errorf("tags: %v", err)
	}
}

func TestWritesCarryTheirValues(t *testing.T) {
	f := newFake()
	svc := newService(f, &stream{}, &registry{})
	who := asset.Caller{Signed: true, User: alice}
	if err := svc.RateAndLike(wait.Deadline{}, who, a1, 4, true); err != nil || f.rating != 4 || !f.liked {
		t.Errorf("rate and like: %v %d %v", err, f.rating, f.liked)
	}
	if err := svc.RemoveTag(wait.Deadline{}, who, a1, 9999); err != nil || f.tagID != 9999 {
		t.Errorf("remove tag: %v %d", err, f.tagID)
	}
	tag, err := svc.AddTag(wait.Deadline{}, who, a1, "  padded  ")
	if err != nil || f.tagName != "  padded  " || tag.ID != 7 {
		t.Errorf("add tag: %v %q %+v: the store trims, not the operation", err, f.tagName, tag)
	}
}

// The PUT of the document decodes it into the Asset's own type before it
// writes, and a document the type cannot decode writes nothing.
func TestUpdateSpecific(t *testing.T) {
	f := newFake()
	svc := newService(f, &stream{}, &registry{})
	who := asset.Caller{Signed: true, User: alice}
	if err := svc.UpdateSpecific(wait.Deadline{}, who, a1, json.RawMessage(`{"camera_make":"X","codec":"h264"}`)); err != nil {
		t.Fatal(err)
	}
	if string(f.doc) != `{"camera_make":"X"}` {
		t.Errorf("stored %s", f.doc)
	}
	f.calls, f.doc = nil, nil
	err := svc.UpdateSpecific(wait.Deadline{}, who, a1, json.RawMessage(`"text"`))
	if !errors.Is(err, ops.ErrSpecificMetadata) {
		t.Fatalf("a string: %v", err)
	}
	if _, isProblem := codeOf(err); isProblem {
		t.Errorf("the old answer is an untyped internal error: %v", err)
	}
	if slices.Contains(f.calls, "set-specific") {
		t.Error("a refused document was written")
	}
}

func TestVocabularyLimit(t *testing.T) {
	f := newFake()
	r := ops.NewReads(ops.ReadsConfig{Catalog: f})
	for _, c := range []struct{ in, want int }{{0, 20}, {-5, 20}, {1, 1}, {100, 100}, {500, 500}} {
		if _, err := r.Vocabulary(nil, wait.Deadline{}, owner.Everyone(), "", c.in); err != nil || f.limit != c.want {
			t.Errorf("limit %d: asked %d, %v", c.in, f.limit, err)
		}
	}
}

func TestExif(t *testing.T) {
	who := asset.Caller{Signed: true, User: alice}
	for _, c := range []struct {
		name, raw string
		want      problem.Code
		isProblem bool
		err       bool
	}{
		{"stored", `{"Make":"Canon","N":1.5}`, "", false, false},
		{"none stored", ``, problem.AboutNotFound, true, true},
		{"not json", `{`, "", false, true},
	} {
		f := newFake()
		f.exif = c.raw
		m, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Exif(nil, wait.Deadline{}, who, a1)
		switch {
		case !c.err && (err != nil || m["Make"] != "Canon" || m["N"] != 1.5):
			t.Errorf("%s: %v %v", c.name, m, err)
		case c.err && err == nil:
			t.Errorf("%s: no error", c.name)
		case c.err:
			code, isProblem := codeOf(err)
			if isProblem != c.isProblem || code != c.want {
				t.Errorf("%s: %v", c.name, err)
			}
		}
	}
	f := newFake()
	f.exif, f.readErr = `{}`, compose.ErrNoAsset
	if _, err := ops.NewReads(ops.ReadsConfig{Catalog: f}).Exif(nil, wait.Deadline{}, who, a1); problemCode(t, err) != problem.AboutNotFound {
		t.Errorf("a failed read is not found: %v", err)
	}
}

// Reprocess: the stages are checked before the Asset is looked at, the receipt
// transaction runs inside the Repository's processing activity and the holder
// is registered for as long as it runs.
func TestReprocess(t *testing.T) {
	who := asset.Caller{Signed: true, User: alice}

	t.Run("a bad stage is checked first, even for a missing Asset and for nobody", func(t *testing.T) {
		f := newFake()
		_, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, asset.Caller{}, id.Nth(404), []string{"queue"}, false)
		if problemCode(t, err) != problem.AboutBadRequest {
			t.Errorf("%v", err)
		}
		if len(f.anyState) != 0 {
			t.Error("the Asset was read")
		}
	})

	t.Run("accepted", func(t *testing.T) {
		f, s, reg := newFake(), &stream{}, &registry{}
		got, err := newService(f, s, reg).Reprocess(wait.Deadline{}, who, a1, nil, false)
		if err != nil || got.Receipt != id.Nth(500) {
			t.Fatalf("%+v %v", got, err)
		}
		want := []pipeline.Stage{pipeline.Analyze, pipeline.Enrich, pipeline.Derivatives}
		if !slices.Equal(f.stages, want) {
			t.Errorf("stages %v, want %v", f.stages, want)
		}
		if len(reg.seen) != 1 || reg.seen[0] != f.holder || len(f.holder) < len("reprocess:") {
			t.Errorf("registered %v, begun with %q", reg.seen, f.holder)
		}
		if !f.beganLive || !f.endedLive {
			t.Errorf("holder live at begin %v, at end %v; both must be true", f.beganLive, f.endedLive)
		}
		if len(reg.live) != 0 {
			t.Errorf("still live after Reprocess: %v", reg.live)
		}
		if !f.released {
			t.Error("the activity was not released with its token")
		}
		order := f.calls[len(f.calls)-3:]
		if !slices.Equal(order, []string{"begin", "reprocess", "end"}) {
			t.Errorf("order %v", f.calls)
		}
		if len(s.opened) != 1 || s.opened[0] != repo {
			t.Errorf("opened %v", s.opened)
		}
	})

	t.Run("the activity is released when the transaction fails", func(t *testing.T) {
		f, reg := newFake(), &registry{}
		f.writeErr = errors.New("disk")
		if _, err := newService(f, &stream{}, reg).Reprocess(wait.Deadline{}, who, a1, nil, false); err == nil {
			t.Fatal("no error")
		}
		if !f.released {
			t.Error("not released")
		}
		if !f.beganLive || !f.endedLive || len(reg.live) != 0 {
			t.Errorf("live at begin %v, at end %v, after %v", f.beganLive, f.endedLive, reg.live)
		}
	})

	t.Run("a release that fails after the commit is the request's error", func(t *testing.T) {
		f := newFake()
		f.endErr = errors.New("release")
		_, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, who, a1, nil, false)
		if !errors.Is(err, f.endErr) {
			t.Errorf("%v", err)
		}
		if _, ok := codeOf(err); ok {
			t.Errorf("%v is a Problem; legacy answers 500", err)
		}
	})

	t.Run("the task list is the request", func(t *testing.T) {
		f := newFake()
		if _, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, who, a1, []string{"enrich"}, false); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.stages, []pipeline.Stage{pipeline.Enrich}) {
			t.Errorf("%v", f.stages)
		}
	})

	t.Run("busy repository", func(t *testing.T) {
		f := newFake()
		f.beginErr = storage.ErrRepositoryBusy
		_, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, who, a1, nil, false)
		if problemCode(t, err) != problem.RepositoryBusy {
			t.Errorf("%v", err)
		}
		if slices.Contains(f.calls, "reprocess") || slices.Contains(f.calls, "end") {
			t.Errorf("a refused begin went on: %v", f.calls)
		}
	})

	t.Run("a Repository the activity cannot find is busy", func(t *testing.T) {
		f := newFake()
		f.beginErr = storage.ErrRepositoryNotFound
		_, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, who, a1, nil, false)
		if problemCode(t, err) != problem.RepositoryBusy {
			t.Errorf("%v", err)
		}
	})

	t.Run("any other refused begin is a conflict", func(t *testing.T) {
		f := newFake()
		f.beginErr = storage.ErrRepositoryOffline
		_, err := newService(f, &stream{}, &registry{}).Reprocess(wait.Deadline{}, who, a1, nil, false)
		if problemCode(t, err) != problem.AboutConflict {
			t.Errorf("%v", err)
		}
	})

	locate := func(name string, mutate func(*fake, *stream), want problem.Code, isProblem bool) {
		t.Run(name, func(t *testing.T) {
			f, s := newFake(), &stream{}
			mutate(f, s)
			_, err := newService(f, s, &registry{}).Reprocess(wait.Deadline{}, who, a1, nil, false)
			if err == nil {
				t.Fatal("no error")
			}
			code, ok := codeOf(err)
			if ok != isProblem || code != want {
				t.Errorf("%v (%v %q), want %q", err, ok, code, want)
			}
			if slices.Contains(f.calls, "begin") {
				t.Error("the activity was begun")
			}
		})
	}
	locate("no present original is internal", func(f *fake, _ *stream) { f.places = nil }, "", false)
	// What the handle open answers for the row's reachability (DESIGN 11,
	// amendment 529): its busy and offline errors are mapped as the open's.
	offline := fmt.Errorf("%w: reachability=offline", repofs.ErrOffline)
	maintenance := fmt.Errorf("%w: repository is under maintenance", repofs.ErrBusy)
	locate("an open refused offline is a conflict", func(_ *fake, s *stream) { s.err = offline }, problem.AboutConflict, true)
	locate("an open refused for maintenance is busy", func(_ *fake, s *stream) { s.err = maintenance }, problem.RepositoryBusy, true)
	locate("busy wins over offline", func(f *fake, s *stream) {
		off, busy := activeRepo(), activeRepo()
		off.ID, busy.ID = id.Nth(2002), id.Nth(2003)
		f.places = []compose.Place{{Path: "a.jpg", Repository: off}, {Path: "b.jpg", Repository: busy}}
		s.errs = map[id.ID]error{off.ID: offline, busy.ID: maintenance}
	}, problem.RepositoryBusy, true)
	locate("busy wins over offline when busy is first", func(f *fake, s *stream) {
		busy, off := activeRepo(), activeRepo()
		busy.ID, off.ID = id.Nth(2003), id.Nth(2002)
		f.places = []compose.Place{{Path: "a.jpg", Repository: busy}, {Path: "b.jpg", Repository: off}}
		s.errs = map[id.ID]error{busy.ID: maintenance, off.ID: offline}
	}, problem.RepositoryBusy, true)
	locate("an original that does not open is internal", func(_ *fake, s *stream) { s.err = errors.New("no such file") }, "", false)
	locate("an unplugged root is a conflict", func(_ *fake, s *stream) { s.err = fmt.Errorf("%w: /mnt/x: no such file", repofs.ErrOffline) },
		problem.AboutConflict, true)
	locate("an unplugged root joined with busy is busy", func(f *fake, s *stream) {
		busy := activeRepo()
		busy.ID = id.Nth(2003)
		f.places = []compose.Place{{Path: "a.jpg", Repository: activeRepo()}, {Path: "b.jpg", Repository: busy}}
		s.errs = map[id.ID]error{repo: repofs.ErrOffline, busy.ID: maintenance}
	}, problem.RepositoryBusy, true)
	locate("an admitted handle refused as busy is busy", func(_ *fake, s *stream) { s.err = repofs.ErrBusy }, problem.RepositoryBusy, true)
	locate("an entry of a Repository with no row is internal", func(f *fake, _ *stream) {
		f.places = []compose.Place{{Path: "a.jpg", Missing: true}}
	}, "", false)
	locate("an unparsable path is internal", func(f *fake, _ *stream) { f.places[0].Path = "../x" }, "", false)

	t.Run("the next original opens when the first does not", func(t *testing.T) {
		f, s, reg := newFake(), &stream{}, &registry{}
		off := activeRepo()
		off.ID = id.Nth(2002)
		f.places = []compose.Place{{Path: "a.jpg", Repository: off}, {Path: "b.jpg", Repository: activeRepo()}}
		s.errs = map[id.ID]error{off.ID: offline}
		if _, err := newService(f, s, reg).Reprocess(wait.Deadline{}, who, a1, nil, false); err != nil {
			t.Fatal(err)
		}
		if len(reg.seen) != 1 || !slices.Equal(s.opened, []id.ID{off.ID, repo}) {
			t.Errorf("registered %v, opened %v", reg.seen, s.opened)
		}
	})

	// locate decides no row's reachability before the handle call: every
	// place whose path parses and whose row was read goes to the open, with
	// its row's reachability and the cutover of the read, and the open's
	// answer is the place's (DESIGN 11, amendment 529: "No caller decides a
	// row's reachability before a handle call on it").
	t.Run("the open decides the row's reachability", func(t *testing.T) {
		for _, state := range []storage.ReachState{storage.ReachMaintenance, storage.ReachOffline, storage.ReachIdentityError,
			storage.ReachRecoveryRequired, ""} {
			f, s, reg := newFake(), &stream{}, &registry{}
			f.places[0].Repository.Reachability = state
			if _, err := newService(f, s, reg).Reprocess(wait.Deadline{}, who, a1, nil, false); err != nil {
				t.Errorf("%q: the open admitted it, locate refused: %v", state, err)
			}
			if len(s.repos) != 1 || s.repos[0].Reachability != string(state) || s.repos[0].Dir != "/data/one" {
				t.Errorf("%q: the open was given %+v", state, s.repos)
			}
		}
	})
}

// A Repository whose root or marker is not what its row says is answered as the
// old OpenContext was, through the real handle open (amendment 472): an
// unplugged root and a missing marker are 409, a marker of another Repository
// is internal.
func TestReprocessLocateOnARealTree(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(t *testing.T, fx *repofstest.Fixture, row *storagestore.Repo)
		want   problem.Code
		isProb bool
	}{
		{"missing root", func(t *testing.T, fx *repofstest.Fixture, _ *storagestore.Repo) {
			if err := os.RemoveAll(fx.Dir); err != nil {
				t.Fatal(err)
			}
		}, problem.AboutConflict, true},
		{"missing marker", func(t *testing.T, fx *repofstest.Fixture, _ *storagestore.Repo) {
			if err := os.Remove(filepath.Join(fx.Dir, ".lumiliorepo")); err != nil {
				t.Fatal(err)
			}
		}, problem.AboutConflict, true},
		{"another id", func(_ *testing.T, _ *repofstest.Fixture, row *storagestore.Repo) { row.ID = id.Nth(2999) }, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := repofstest.New(t, "", "")
			fx.Write(t, "a.jpg", "x", 0o644)
			f := newFake()
			row := activeRepo()
			row.ID, row.Location, row.Path = fx.Repo.ID, fx.Repo.Location, fx.Dir
			c.break_(t, fx, &row)
			f.places = []compose.Place{{Path: "a.jpg", Repository: row}}
			reg := &registry{}
			f.reg = reg
			svc := ops.New(ops.Config{Catalog: f, Clock: clock.NewFake(testNow), IDs: &id.Sequence{}, Reads: fx.Reads, Activities: reg})
			_, err := svc.Reprocess(wait.Deadline{}, asset.Caller{User: alice, Signed: true}, a1, nil, false)
			if err == nil {
				t.Fatal("no error")
			}
			code, ok := codeOf(err)
			if ok != c.isProb || code != c.want {
				t.Errorf("%v (%v %q), want %q", err, ok, code, c.want)
			}
			if c.name == "another id" && !errors.Is(err, repofs.ErrMarkerIdentity) {
				t.Errorf("another id: %v is not repofs.ErrMarkerIdentity", err)
			}
		})
	}
}
