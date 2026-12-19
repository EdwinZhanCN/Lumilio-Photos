package ops_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/ops"
	"lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/settings"
)

const (
	alice = owner.UserID(2)
	bob   = owner.UserID(3)
	carol = owner.UserID(4)
)

var (
	a1, a2  = id.Nth(1), id.Nth(2)
	unknown = id.Nth(99)
	dl      = wait.Deadline{}
)

// fake scripts the catalog and records what the operations asked.
type fake struct {
	albums map[album.ID]album.Album // an album with no entry does not exist
	assets map[id.ID]owner.UserID   // an Asset with no entry does not exist
	// inactive lists Assets that exist but are not active.
	inactive map[id.ID]bool
	photos   map[id.ID]bool

	summary    album.Summary
	summaryErr error
	updated    store.Updated
	writeErr   error
	candidates []store.Candidate
	enrichErr  error // of the call numbered failAt
	failAt     int

	scopes      []owner.Scope
	calls       []string
	sawAnyState []bool
	addedAt     int64
	listed      [2]int64
	enriched    [][]store.Candidate
	updatedWith album.Changes
	deleted     []album.Album
	removed     []album.Album
}

func (f *fake) AlbumOwner(_ *catalog.Reader, _ wait.Deadline, aid album.ID) (owner.UserID, error) {
	a, ok := f.albums[aid]
	if !ok {
		return 0, album.ErrNotFound
	}
	return a.Owner, nil
}

func (f *fake) AssetOwner(_ *catalog.Reader, _ wait.Deadline, a id.ID, anyState bool) (owner.UserID, error) {
	f.sawAnyState = append(f.sawAnyState, anyState)
	u, ok := f.assets[a]
	if !ok || (!anyState && f.inactive[a]) {
		return 0, assetstore.ErrNotFound
	}
	return u, nil
}

func (f *fake) Get(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, aid album.ID) (album.Album, error) {
	f.scopes = append(f.scopes, sc)
	a, ok := f.albums[aid]
	if !ok || !sc.Sees(a.Owner) {
		return album.Album{}, album.ErrNotFound
	}
	return a, nil
}

func (f *fake) Summary(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ album.ID, _ id.ID) (album.Summary, error) {
	f.scopes = append(f.scopes, sc)
	return f.summary, f.summaryErr
}

func (f *fake) List(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID, limit, offset int64) (store.Page, error) {
	f.scopes, f.listed = append(f.scopes, sc), [2]int64{limit, offset}
	return store.Page{}, nil
}

func (f *fake) Members(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ album.ID, _ id.ID) ([]store.Member, error) {
	f.scopes = append(f.scopes, sc)
	return nil, nil
}

func (f *fake) OfAsset(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) ([]album.Membership, error) {
	f.scopes = append(f.scopes, sc)
	return nil, nil
}

func (f *fake) BioCandidates(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ album.ID) ([]store.Candidate, error) {
	f.calls = append(f.calls, "candidates")
	f.scopes = append(f.scopes, sc)
	return f.candidates, nil
}

func (f *fake) EnrichCandidate(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, a id.ID) (store.Candidate, error) {
	f.calls = append(f.calls, "candidate")
	// As the store: an Asset whose owner the scope does not see is not found.
	if u, ok := f.assets[a]; !ok || !sc.Sees(u) {
		return store.Candidate{}, assetstore.ErrNotFound
	}
	return store.Candidate{Asset: a, Content: id.Nth(500), Photo: f.photos[a]}, nil
}

func (f *fake) ListUsers(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _, _ int) (store.UserListing, error) {
	f.scopes = append(f.scopes, sc)
	return store.UserListing{}, nil
}

func (f *fake) Create(_ wait.Deadline, sc owner.Scope, n album.NewAlbum) (album.Summary, error) {
	f.calls = append(f.calls, "create")
	f.scopes = append(f.scopes, sc)
	if f.writeErr != nil {
		return album.Summary{}, f.writeErr
	}
	if _, err := album.DecideCreate(n); err != nil {
		return album.Summary{}, err
	}
	return album.Summary{Album: album.Album{Name: n.Name, Cover: n.Cover}}, nil
}

func (f *fake) Update(_ wait.Deadline, sc owner.Scope, _ album.Album, ch album.Changes) (store.Updated, error) {
	f.calls = append(f.calls, "update")
	f.scopes = append(f.scopes, sc)
	f.updatedWith = ch
	return f.updated, f.writeErr
}

func (f *fake) Delete(_ wait.Deadline, sc owner.Scope, cur album.Album) error {
	f.calls = append(f.calls, "delete")
	f.scopes = append(f.scopes, sc)
	f.deleted = append(f.deleted, cur)
	return f.writeErr
}

func (f *fake) Add(_ wait.Deadline, sc owner.Scope, _ album.ID, _ id.ID, position int64) error {
	f.calls = append(f.calls, "add")
	f.scopes = append(f.scopes, sc)
	f.addedAt = position
	return f.writeErr
}

func (f *fake) Remove(_ wait.Deadline, sc owner.Scope, cur album.Album, _ id.ID) error {
	f.calls = append(f.calls, "remove")
	f.scopes = append(f.scopes, sc)
	f.removed = append(f.removed, cur)
	return f.writeErr
}

func (f *fake) Move(_ wait.Deadline, sc owner.Scope, _ album.ID, _ id.ID, position int64) error {
	f.calls = append(f.calls, "move")
	f.scopes = append(f.scopes, sc)
	f.addedAt = position
	return f.writeErr
}

func (f *fake) RequestEnrich(_ wait.Deadline, _ owner.Scope, batch []store.Candidate) (int, error) {
	f.calls = append(f.calls, "enrich")
	f.enriched = append(f.enriched, batch)
	if f.enrichErr != nil && len(f.enriched) == f.failAt {
		return 0, f.enrichErr
	}
	return len(batch), nil
}

type fakeML struct {
	ml    settings.ML
	err   error
	reads int
}

func (m *fakeML) ML(*catalog.Reader, wait.Deadline) (settings.ML, error) {
	m.reads++
	return m.ml, m.err
}

type fakeNodes struct{ offers map[string]bool }

func (n fakeNodes) Available(task string) bool { return n.offers[task] }

func newFake() *fake {
	return &fake{
		albums: map[album.ID]album.Album{
			1: {ID: 1, Owner: alice, Name: "plain", Type: album.Default},
			2: {ID: 2, Owner: alice, Name: "bio", Type: album.Bio},
			3: {ID: 3, Owner: bob, Name: "bob's", Type: album.Default},
		},
		assets: map[id.ID]owner.UserID{a1: alice, a2: bob},
		photos: map[id.ID]bool{a1: true},
	}
}

// service is the operations over f, with BioCLIP enabled and offered when on.
func service(f *fake, on bool) (*ops.Service, *fakeML) {
	ml := &fakeML{ml: settings.ML{BioCLIPEnabled: on}}
	return ops.New(ops.Config{Catalog: f, ML: ml, Inference: fakeNodes{offers: map[string]bool{lumen.TaskSpeciesClassify: on}}}), ml
}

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

func str(s string) *string { return &s }

func TestAnAlbumIsAuthorizedAgainstItsOwnerInThatOwnersScope(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	if err := s.Delete(dl, asUser(alice), 1); err != nil {
		t.Fatalf("the owner: %v", err)
	}
	if err := s.Delete(dl, asAdmin(bob), 1); err != nil {
		t.Fatalf("an administrator: %v", err)
	}
	// Both ran in the album's own partition, the administrator's too.
	for i, sc := range f.scopes {
		if u, one := sc.User(); !one || u != alice {
			t.Errorf("step %d ran in scope %v, want alice's", i, sc)
		}
	}
	if err := s.Delete(dl, asUser(bob), 1); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user: %v", err)
	}
	if err := s.Delete(dl, asset.Caller{}, 1); code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("nobody: %v", err)
	}
	// A missing album is 404 before the caller is looked at: for nobody and for another user alike.
	for _, who := range []asset.Caller{asUser(alice), asUser(bob), {}} {
		if err := s.Delete(dl, who, 99); code(t, err) != problem.AboutNotFound {
			t.Errorf("unknown album as %+v: %v", who, err)
		}
	}
	if len(f.deleted) != 2 || f.deleted[0].ID != 1 {
		t.Errorf("deleted %v", f.deleted)
	}
}

func TestCreateChecksTheRequestBeforeWriting(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	cover := "0f8fad5b-d9cb-469f-a165-70867728950e"
	for name, n := range map[string]ops.NewAlbum{
		"unknown type":    {Name: "x", Type: str("film")},
		"malformed cover": {Name: "x", Cover: str("nope")},
		"upper cover":     {Name: "x", Cover: str("0F8FAD5B-D9CB-469F-A165-70867728950E")},
	} {
		if _, err := s.Create(dl, asUser(alice), n); code(t, err) != problem.AboutBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused request wrote: %v", f.calls)
	}
	if _, err := s.Create(dl, asset.Caller{}, ops.NewAlbum{Name: "x"}); code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("nobody: %v", err)
	}
	// An empty cover is no cover; an administrator creates for themselves.
	out, err := s.Create(dl, asAdmin(bob), ops.NewAlbum{Name: "x", Cover: str(""), Type: str("bio")})
	if err != nil || !out.Cover.IsZero() {
		t.Fatalf("empty cover: %+v, %v", out, err)
	}
	if u, one := f.scopes[len(f.scopes)-1].User(); !one || u != bob {
		t.Errorf("an administrator's create ran in scope %v", f.scopes[len(f.scopes)-1])
	}
	if out, err = s.Create(dl, asUser(alice), ops.NewAlbum{Name: "x", Cover: &cover}); err != nil || out.Cover.String() != cover {
		t.Fatalf("cover: %+v, %v", out, err)
	}
	// The empty type passes the check and is the catalog's refusal: album/invalid.
	if _, err := s.Create(dl, asUser(alice), ops.NewAlbum{Name: "x", Type: str("")}); code(t, err) != problem.AlbumInvalid {
		t.Errorf("empty type: %v", err)
	}
	f.writeErr = album.ErrInvalid // a cover that names no Asset
	if _, err := s.Create(dl, asUser(alice), ops.NewAlbum{Name: "x", Cover: &cover}); code(t, err) != problem.AlbumInvalid {
		t.Errorf("unknown cover: %v", err)
	}
	f.writeErr = errors.New("disk")
	if _, err := s.Create(dl, asUser(alice), ops.NewAlbum{Name: "x"}); err == nil || errors.As(err, new(problem.Refusal)) {
		t.Errorf("another failure must stay a plain error: %v", err)
	}
}

func TestListIsTheCallersOwnEvenForAnAdministrator(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	if _, err := s.List(nil, dl, asAdmin(bob), id.ID{}, 5, 7); err != nil {
		t.Fatal(err)
	}
	if u, one := f.scopes[0].User(); !one || u != bob || f.listed != [2]int64{5, 7} {
		t.Errorf("scope %v, page %v", f.scopes[0], f.listed)
	}
	if _, err := s.List(nil, dl, asset.Caller{}, id.ID{}, 5, 7); code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("nobody: %v", err)
	}
}

func TestGetAnswersEveryFailureOfTheSummaryAs404(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	f.summary = album.Summary{AssetCount: 4}
	if out, err := s.Get(nil, dl, asUser(alice), 1, ""); err != nil || out.AssetCount != 4 {
		t.Fatalf("get: %+v, %v", out, err)
	}
	// The Repository is read after the album: an unknown album is 404 whatever
	// the text, and a text that is no UUID is 400 for the owner.
	if _, err := s.Get(nil, dl, asUser(alice), 99, "nope"); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown album, bad repository: %v", err)
	}
	if _, err := s.Get(nil, dl, asUser(bob), 1, "nope"); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user's album, bad repository: %v", err)
	}
	if _, err := s.Get(nil, dl, asUser(alice), 1, " nope "); code(t, err) != problem.AboutBadRequest {
		t.Errorf("bad repository: %v", err)
	}
	if _, err := s.Get(nil, dl, asUser(alice), 1, "  "); err != nil {
		t.Errorf("blank repository: %v", err)
	}
	f.summaryErr = errors.New("boom")
	if _, err := s.Get(nil, dl, asUser(alice), 1, ""); code(t, err) != problem.AboutNotFound {
		t.Errorf("summary failure: %v", err)
	}
	if _, err := s.Get(nil, dl, asUser(bob), 1, ""); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user: %v", err)
	}
}

// The old order of an update: the type and a non-empty cover before the album,
// an empty cover after it.
func TestUpdateOrderOfRefusals(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	if _, err := s.Update(dl, asUser(alice), 99, ops.Edit{Type: str("film")}); code(t, err) != problem.AboutBadRequest {
		t.Errorf("a bad type for an unknown album: %v", err)
	}
	if _, err := s.Update(dl, asUser(alice), 99, ops.Edit{Cover: str("nope")}); code(t, err) != problem.AboutBadRequest {
		t.Errorf("a bad cover for an unknown album: %v", err)
	}
	if _, err := s.Update(dl, asUser(alice), 99, ops.Edit{Cover: str("")}); code(t, err) != problem.AboutNotFound {
		t.Errorf("an empty cover for an unknown album: %v", err)
	}
	if _, err := s.Update(dl, asUser(bob), 1, ops.Edit{Cover: str("")}); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("an empty cover for another user's album: %v", err)
	}
	if _, err := s.Update(dl, asUser(alice), 1, ops.Edit{Cover: str("")}); code(t, err) != problem.AboutBadRequest {
		t.Errorf("an empty cover for the owner's album: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused update wrote: %v", f.calls)
	}
	cover := "0f8fad5b-d9cb-469f-a165-70867728950e"
	if _, err := s.Update(dl, asAdmin(bob), 1, ops.Edit{Name: str("n"), Description: str("d"), Type: str("bio"), Cover: &cover}); err != nil {
		t.Fatal(err)
	}
	ch := f.updatedWith
	if *ch.Name != "n" || *ch.Description != "d" || *ch.Type != "bio" || ch.Cover.String() != cover {
		t.Errorf("changes = %+v", ch)
	}
	if u, one := f.scopes[len(f.scopes)-1].User(); !one || u != alice {
		t.Errorf("an administrator's update ran in scope %v", f.scopes[len(f.scopes)-1])
	}
	f.writeErr = album.ErrInvalid
	if _, err := s.Update(dl, asUser(alice), 1, ops.Edit{Type: str("")}); code(t, err) != problem.AlbumInvalid {
		t.Errorf("empty type: %v", err)
	}
}

func TestPromotionQueuesTheMissingPhotosWhenBioCLIPIsAvailable(t *testing.T) {
	cand := []store.Candidate{{Asset: a1, Content: id.Nth(500), Photo: true}}
	for name, c := range map[string]struct {
		on, promoted bool
		want         int // RequestEnrich calls
	}{
		"promoted and available": {true, true, 1},
		"promoted, unavailable":  {false, true, 0},
		"not promoted":           {true, false, 0},
	} {
		f := newFake()
		f.candidates = cand
		f.updated = store.Updated{Promoted: c.promoted, Summary: album.Summary{Album: album.Album{ID: 1, Owner: alice, Type: album.Bio}}}
		s, _ := service(f, c.on)
		if _, err := s.Update(dl, asUser(alice), 1, ops.Edit{Type: str("bio")}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(f.enriched) != c.want {
			t.Errorf("%s: %d requests", name, len(f.enriched))
		}
	}
	// A failure of the enrichment is not the update's.
	f := newFake()
	f.candidates, f.enrichErr, f.failAt = cand, errors.New("busy"), 1
	f.updated = store.Updated{Promoted: true, Summary: album.Summary{Album: album.Album{ID: 1, Owner: alice, Type: album.Bio}}}
	s, _ := service(f, true)
	if _, err := s.Update(dl, asUser(alice), 1, ops.Edit{Type: str("bio")}); err != nil {
		t.Fatalf("the update failed with the enrichment: %v", err)
	}
}

// On every album route the album's owner is read first: absent is 404 for
// whoever asks, another user is 403, an administrator passes in the owner's
// scope (amendment 461).
func TestAlbumRoutesAnswer404Before403(t *testing.T) {
	routes := map[string]func(s *ops.Service, who asset.Caller, aid album.ID) error{
		"delete": func(s *ops.Service, who asset.Caller, aid album.ID) error { return s.Delete(dl, who, aid) },
		"remove": func(s *ops.Service, who asset.Caller, aid album.ID) error { return s.RemoveAsset(dl, who, aid, a1) },
		"move":   func(s *ops.Service, who asset.Caller, aid album.ID) error { return s.MoveAsset(dl, who, aid, a1, 1) },
		"add":    func(s *ops.Service, who asset.Caller, aid album.ID) error { return s.AddAsset(dl, who, aid, a1, nil) },
		"assets": func(s *ops.Service, who asset.Caller, aid album.ID) error {
			_, err := s.Assets(nil, dl, who, aid, id.ID{})
			return err
		},
	}
	for name, route := range routes {
		f := newFake()
		s, _ := service(f, false)
		if err := route(s, asUser(carol), 99); code(t, err) != problem.AboutNotFound {
			t.Errorf("%s: absent album as another user: %v", name, err)
		}
		if err := route(s, asUser(carol), 1); code(t, err) != problem.AuthPermissionDenied {
			t.Errorf("%s: another user's album: %v", name, err)
		}
		f.scopes = nil
		if err := route(s, asAdmin(carol), 1); err != nil {
			t.Errorf("%s: administrator: %v", name, err)
		}
		if len(f.scopes) == 0 {
			t.Errorf("%s: no scope seen", name)
		}
		for _, sc := range f.scopes {
			if u, one := sc.User(); !one || u != alice {
				t.Errorf("%s: administrator ran in scope %v, want the album owner's", name, sc)
			}
		}
	}
}

func TestAddAssetOrderOfRefusalsAndPosition(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	f.inactive = map[id.ID]bool{a1: true}
	// The album comes first, then the Asset, which must be active.
	if err := s.AddAsset(dl, asUser(alice), 99, unknown, nil); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown album and asset: %v", err)
	}
	if err := s.AddAsset(dl, asUser(bob), 1, unknown, nil); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user's album, unknown asset: %v", err)
	}
	if err := s.AddAsset(dl, asUser(alice), 1, unknown, nil); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown asset: %v", err)
	}
	if err := s.AddAsset(dl, asUser(alice), 1, a1, nil); code(t, err) != problem.AboutNotFound {
		t.Errorf("trashed asset: %v", err)
	}
	for _, anyState := range f.sawAnyState {
		if anyState {
			t.Error("an add read an Asset in any lifecycle state")
		}
	}
	f.inactive = nil
	if err := s.AddAsset(dl, asUser(alice), 1, a2, nil); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user's asset: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused add wrote: %v", f.calls)
	}
	// No body is position 0; a position is kept; an administrator may put
	// another user's Asset in an album.
	f.addedAt = 77
	if err := s.AddAsset(dl, asUser(alice), 1, a1, nil); err != nil || f.addedAt != 0 {
		t.Errorf("no position: %v, %d", err, f.addedAt)
	}
	p := int64(-4)
	if err := s.AddAsset(dl, asUser(alice), 1, a1, &p); err != nil || f.addedAt != -4 {
		t.Errorf("position: %v, %d", err, f.addedAt)
	}
	if err := s.AddAsset(dl, asAdmin(bob), 1, a2, nil); err != nil {
		t.Errorf("an administrator's cross-user add: %v", err)
	}
	if u, one := f.scopes[len(f.scopes)-1].User(); !one || u != alice {
		t.Errorf("the add ran in scope %v, want the album owner's", f.scopes[len(f.scopes)-1])
	}
}

func TestAddToAlbumChecksTheAssetBeforeTheAlbum(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	if err := s.AddToAlbum(dl, asUser(alice), unknown, 99); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown asset: %v", err)
	}
	if err := s.AddToAlbum(dl, asUser(alice), a2, 99); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user's asset, unknown album: %v", err)
	}
	if err := s.AddToAlbum(dl, asUser(alice), a1, 99); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown album: %v", err)
	}
	if err := s.AddToAlbum(dl, asUser(alice), a1, 3); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user's album: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused add wrote: %v", f.calls)
	}
	f.addedAt = 5
	if err := s.AddToAlbum(dl, asUser(alice), a1, 1); err != nil || f.addedAt != 0 {
		t.Errorf("add: %v, %d", err, f.addedAt)
	}
}

// A photo that joins a bio album is queued when BioCLIP is available; nothing
// else is, and a failure of the queueing leaves the membership.
func TestAddingToABioAlbumQueuesPhotos(t *testing.T) {
	for name, c := range map[string]struct {
		album album.ID
		a     id.ID
		on    bool
		want  int
	}{
		"photo, bio, available":  {2, a1, true, 1},
		"photo, bio, off":        {2, a1, false, 0},
		"photo, default album":   {1, a1, true, 0},
		"not a photo, bio album": {2, id.Nth(5), true, 0},
	} {
		f := newFake()
		f.assets[id.Nth(5)] = alice
		s, _ := service(f, c.on)
		if err := s.AddAsset(dl, asUser(alice), c.album, c.a, nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(f.enriched) != c.want {
			t.Errorf("%s: %d requests", name, len(f.enriched))
		}
		if c.want == 1 && (len(f.enriched[0]) != 1 || f.enriched[0][0].Asset != c.a) {
			t.Errorf("%s: requested %v", name, f.enriched)
		}
	}
	f := newFake()
	f.enrichErr, f.failAt = errors.New("busy"), 1
	s, _ := service(f, true)
	if err := s.AddAsset(dl, asUser(alice), 2, a1, nil); err != nil {
		t.Fatalf("the add failed with the enrichment: %v", err)
	}
	// A settings failure is no failure of the add either, and the Asset is not queued.
	f = newFake()
	s, ml := service(f, true)
	ml.err = errors.New("settings")
	if err := s.AddAsset(dl, asUser(alice), 2, a1, nil); err != nil || len(f.enriched) != 0 {
		t.Fatalf("settings failure: %v, %d requests", err, len(f.enriched))
	}
}

func TestRemoveAndMoveAreTheOwnersAndAnswerSuccessWhateverWasThere(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	if err := s.RemoveAsset(dl, asUser(alice), 2, unknown); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(f.removed) != 1 || f.removed[0].Type != album.Bio {
		t.Errorf("the album passed is the one read: %+v", f.removed)
	}
	if err := s.MoveAsset(dl, asUser(alice), 1, unknown, 9); err != nil || f.addedAt != 9 {
		t.Fatalf("move: %v, %d", err, f.addedAt)
	}
	for _, err := range []error{s.RemoveAsset(dl, asUser(bob), 1, a1), s.MoveAsset(dl, asUser(bob), 1, a1, 1)} {
		if code(t, err) != problem.AuthPermissionDenied {
			t.Errorf("another user: %v", err)
		}
	}
	for _, err := range []error{s.RemoveAsset(dl, asUser(alice), 99, a1), s.MoveAsset(dl, asUser(alice), 99, a1, 1)} {
		if code(t, err) != problem.AboutNotFound {
			t.Errorf("unknown album: %v", err)
		}
	}
	if err := s.RemoveAsset(dl, asAdmin(bob), 1, a1); err != nil {
		t.Fatal(err)
	}
}

// AssetAlbums reads in the scope it is handed and widens nothing: an
// administrator who is handed alice's scope reads in alice's, a user handed
// Everyone would read in it (the route hands c.Read.Scope).
func TestAssetAlbumsReadsInTheScopeItIsHanded(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	for _, c := range []struct {
		who asset.Caller
		sc  owner.Scope
	}{{asAdmin(bob), owner.Of(alice)}, {asUser(alice), owner.Of(alice)}, {asAdmin(bob), owner.Everyone()}} {
		f.scopes = nil
		if _, err := s.AssetAlbums(nil, dl, c.who, c.sc, a1); err != nil {
			t.Fatal(err)
		}
		if len(f.scopes) != 1 || f.scopes[0] != c.sc {
			t.Errorf("handed %v, read in %v", c.sc, f.scopes)
		}
	}
}

// An administrator adds user B's photo to user A's bio album: the photo is
// read in its own owner's scope and queued (legacy GetAssetByIDAny).
func TestAnAdministratorsCrossUserAddToABioAlbumQueuesThePhoto(t *testing.T) {
	f := newFake()
	f.photos[a2] = true // bob's photo, alice's bio album 2
	s, _ := service(f, true)
	if err := s.AddAsset(dl, asAdmin(bob), 2, a2, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.enriched) != 1 || len(f.enriched[0]) != 1 || f.enriched[0][0].Asset != a2 {
		t.Fatalf("requested %v", f.enriched)
	}
	f = newFake()
	f.photos[a2] = true
	s, _ = service(f, true)
	if err := s.AddToAlbum(dl, asAdmin(bob), a2, 2); err != nil {
		t.Fatal(err)
	}
	if len(f.enriched) != 1 {
		t.Fatalf("by the Asset route: requested %v", f.enriched)
	}
}

func TestAssetAlbumsScopeAndOrderOfRefusals(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	f.inactive = map[id.ID]bool{a1: true}
	if _, err := s.AssetAlbums(nil, dl, asUser(alice), owner.Of(alice), a1); code(t, err) != problem.AboutNotFound {
		t.Errorf("trashed asset: %v", err)
	}
	f.inactive = nil
	if _, err := s.AssetAlbums(nil, dl, asset.Caller{}, owner.Scope{}, unknown); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown asset for nobody: %v", err)
	}
	if _, err := s.AssetAlbums(nil, dl, asset.Caller{}, owner.Scope{}, a1); code(t, err) != problem.AuthAuthenticationRequired {
		t.Errorf("nobody: %v", err)
	}
	if _, err := s.AssetAlbums(nil, dl, asUser(bob), owner.Of(bob), a1); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user: %v", err)
	}
	if len(f.scopes) != 0 {
		t.Fatalf("a refused read read: %v", f.scopes)
	}
	if _, err := s.AssetAlbums(nil, dl, asUser(alice), owner.Of(alice), a1); err != nil {
		t.Fatal(err)
	}
	if u, one := f.scopes[0].User(); !one || u != alice {
		t.Errorf("the owner reads in scope %v", f.scopes[0])
	}
	if _, err := s.AssetAlbums(nil, dl, asAdmin(bob), owner.Everyone(), a1); err != nil {
		t.Fatal(err)
	}
	if !f.scopes[1].IsEveryone() {
		t.Errorf("an administrator reads in scope %v", f.scopes[1])
	}
}

func TestRebuildRefusalsInTheOldOrder(t *testing.T) {
	f := newFake()
	s, ml := service(f, false)
	if _, err := s.Rebuild(dl, asUser(alice), 1); code(t, err) != problem.AboutBadRequest {
		t.Errorf("not a bio album: %v", err)
	}
	if ml.reads != 0 {
		t.Errorf("the settings were read for an album that is not a bio album")
	}
	if _, err := s.Rebuild(dl, asUser(alice), 2); code(t, err) != problem.AboutServiceUnavailable {
		t.Errorf("unavailable: %v", err)
	}
	if _, err := s.Rebuild(dl, asUser(bob), 2); code(t, err) != problem.AuthPermissionDenied {
		t.Errorf("another user: %v", err)
	}
	if _, err := s.Rebuild(dl, asUser(alice), 99); code(t, err) != problem.AboutNotFound {
		t.Errorf("unknown: %v", err)
	}
	ml.err = errors.New("settings")
	if _, err := s.Rebuild(dl, asUser(alice), 2); err == nil || errors.As(err, new(problem.Refusal)) {
		t.Errorf("a settings failure is a plain error: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused rebuild asked for candidates: %v", f.calls)
	}
	// BioCLIP on in the settings but offered by no node is unavailable too.
	ml.err, ml.ml = nil, settings.ML{BioCLIPEnabled: true}
	if _, err := ops.New(ops.Config{Catalog: f, ML: ml, Inference: fakeNodes{}}).Rebuild(dl, asUser(alice), 2); code(t, err) != problem.AboutServiceUnavailable {
		t.Errorf("no node: %v", err)
	}
}

func TestRebuildQueuesInBatches(t *testing.T) {
	f := newFake()
	for i := range 130 {
		f.candidates = append(f.candidates, store.Candidate{Asset: id.Nth(uint64(1000 + i)), Content: id.Nth(uint64(2000 + i)), Photo: true})
	}
	s, _ := service(f, true)
	n, err := s.Rebuild(dl, asAdmin(bob), 2)
	if err != nil || n != 130 {
		t.Fatalf("queued %d, %v", n, err)
	}
	if len(f.enriched) != 3 || len(f.enriched[0]) != 64 || len(f.enriched[1]) != 64 || len(f.enriched[2]) != 2 {
		t.Fatalf("batches = %d", len(f.enriched))
	}
	if f.enriched[2][1].Asset != f.candidates[129].Asset || f.enriched[1][0].Asset != f.candidates[64].Asset {
		t.Error("the batches are not the candidates in order")
	}
	if u, one := f.scopes[len(f.scopes)-1].User(); !one || u != alice {
		t.Errorf("an administrator's rebuild read in scope %v", f.scopes[len(f.scopes)-1])
	}
	// A failed batch ends the run with what was queued, as a plain error.
	f.enriched, f.enrichErr, f.failAt = nil, errors.New("busy"), 2
	n, err = s.Rebuild(dl, asUser(alice), 2)
	if n != 64 || err == nil || errors.As(err, new(problem.Refusal)) || !errors.Is(err, f.enrichErr) {
		t.Fatalf("queued %d, %v", n, err)
	}
	// Nothing to queue is a success of zero.
	f.candidates, f.enriched, f.enrichErr = nil, nil, nil
	if n, err = s.Rebuild(dl, asUser(alice), 2); err != nil || n != 0 || len(f.enriched) != 0 {
		t.Fatalf("no candidates: %d, %v", n, err)
	}
}

func TestListUsersPassesTheScope(t *testing.T) {
	f := newFake()
	s, _ := service(f, false)
	if _, err := s.ListUsers(nil, dl, owner.Everyone(), 20, 0); err != nil {
		t.Fatal(err)
	}
	if !f.scopes[0].IsEveryone() {
		t.Errorf("scope %v", f.scopes[0])
	}
}

// Adding a photo already in a bio album requests its enrichment again: the old
// add inserted with ON CONFLICT DO NOTHING and requested BioCLIP whatever the
// insert did (legacy: assets_00.sql:150-153, albums.go:280-289; sweep batch 19,
// migration/sweeps/album.md).
func TestReAddingAPhotoToABioAlbumRequestsItAgain(t *testing.T) {
	f := newFake()
	s, _ := service(f, true)
	for i := 0; i < 2; i++ {
		if err := s.AddAsset(dl, asUser(alice), 2, a1, nil); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if len(f.enriched) != 2 || f.enriched[0][0].Asset != a1 || f.enriched[1][0].Asset != a1 {
		t.Fatalf("requests = %v, want two of %v", f.enriched, a1)
	}
}
