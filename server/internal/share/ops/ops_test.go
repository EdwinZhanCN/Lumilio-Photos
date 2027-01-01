package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	mediastore "lumilio.dev/server/internal/media/store"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

var dl = wait.ReadSnapshot.Start(clock.NewFake(epoch))

// rq is the Request of a test: its deadline is dl.
var rq = Within(dl)

func code(t *testing.T, err error) problem.Code {
	t.Helper()
	if err == nil {
		return ""
	}
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("%v is not a refusal", err)
	}
	return r.Code
}

// fake is a Catalog that answers what a test sets. The zero Grant is the only
// one a test can make; the reads that take it are the store's.
type fake struct {
	Catalog
	resolveErr error
	viewErr    error
	views      int
	explicit   []id.ID
	collected  []id.ID
	created    []store.NewLink
	createdIn  []owner.Scope
	asked      []browse.Params
	scopes     []owner.Scope
}

func (f *fake) Resolve(*catalog.Reader, wait.Deadline, []byte, time.Time) (store.Grant, error) {
	return store.Grant{}, f.resolveErr
}

func (f *fake) RecordView(wait.Deadline, store.Grant) error {
	f.views++
	return f.viewErr
}

func (f *fake) Explicit(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ []id.ID) ([]id.ID, error) {
	f.scopes = append(f.scopes, sc)
	return f.explicit, nil
}

func (f *fake) Collect(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, p browse.Params) ([]id.ID, error) {
	f.scopes = append(f.scopes, sc)
	f.asked = append(f.asked, p)
	return f.collected, nil
}

func (f *fake) Create(_ wait.Deadline, sc owner.Scope, in store.NewLink) (share.Link, error) {
	f.createdIn = append(f.createdIn, sc)
	f.created = append(f.created, in)
	return share.Link{ID: id.Nth(1), AssetIDs: in.AssetIDs}, nil
}

// testKeys are the keys of an installation of the tests.
var testKeys = KeysOf("root")

func newService(f *fake) *Service {
	return New(Config{Catalog: f, Clock: clock.NewFake(epoch), Keys: testKeys, Rand: sevens{}})
}

func ids(n int) []id.ID {
	out := make([]id.ID, n)
	for i := range out {
		out[i] = id.Nth(uint64(i + 10))
	}
	return out
}

func TestMetadataStillAnswersWhenTheViewIsNotCounted(t *testing.T) {
	f := &fake{viewErr: errors.New("busy")}
	if _, err := newService(f).Metadata(rq, " token "); err != nil || f.views != 1 {
		t.Errorf("metadata = %v after %d views", err, f.views)
	}
	f = &fake{resolveErr: share.ErrNotFound}
	_, err := newService(f).Metadata(rq, "token")
	if got := code(t, err); got != problem.AboutNotFound || f.views != 0 {
		t.Errorf("an unknown token = %q, %d views", got, f.views)
	}
	for _, blank := range []string{"", " ", "\t\n"} {
		f := &fake{}
		_, err := newService(f).Metadata(rq, blank)
		if got := code(t, err); got != problem.AboutNotFound || f.views != 0 {
			t.Errorf("token %q = %q", blank, got)
		}
	}
}

func TestATokenIsTrimmedBeforeItIsHashed(t *testing.T) {
	var seen [][]byte
	f := &hashing{fake: &fake{}, seen: &seen}
	if _, err := newService(f.fake).Metadata(rq, "abc"); err != nil {
		t.Fatal(err)
	}
	s := New(Config{Catalog: f, Clock: clock.NewFake(epoch), Keys: testKeys})
	for _, tok := range []string{"abc", "  abc\n"} {
		if _, err := s.Metadata(rq, tok); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 2 || !bytes.Equal(seen[0], seen[1]) || !bytes.Equal(seen[0], testKeys.hash("abc")) {
		t.Errorf("hashes %x", seen)
	}
	if bytes.Equal(testKeys.hash("abc"), KeysOf("other").hash("abc")) {
		t.Error("the key does not change the hash")
	}
}

type hashing struct {
	*fake
	seen *[][]byte
}

func (h *hashing) Resolve(_ *catalog.Reader, _ wait.Deadline, hash []byte, _ time.Time) (store.Grant, error) {
	*h.seen = append(*h.seen, hash)
	return store.Grant{}, nil
}

func TestATokenIsThirtyTwoRandomBytesAndOnlyItsHashIsKept(t *testing.T) {
	f := &fake{explicit: ids(2)}
	s := newService(f)
	_, token, err := s.Create(rq, 2, owner.Of(2), NewShare{Title: "t", SourceKind: share.SourceAssetSnapshot, AssetIDs: []string{ids(1)[0].String()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 || len(f.created) != 1 || !bytes.Equal(f.created[0].TokenHash, testKeys.hash(token)) {
		t.Errorf("token %q, created %v", token, f.created)
	}
	s.cfg.Rand = io.LimitReader(bytes.NewReader(nil), 0)
	if _, _, err := s.Create(rq, 2, owner.Of(2), NewShare{Title: "t", SourceKind: share.SourceAssetSnapshot, AssetIDs: []string{ids(1)[0].String()}}); err == nil {
		t.Error("a token was made from no randomness")
	}
}

func TestCreateRefusals(t *testing.T) {
	bigRef := "4294967296"
	blank, one := "  ", "1"
	pin := id.Nth(5).String()
	for name, c := range map[string]struct {
		in   NewShare
		want problem.Code
	}{
		"no ids":                  {NewShare{SourceKind: "asset_snapshot"}, problem.AboutBadRequest},
		"malformed id":            {NewShare{SourceKind: "asset_snapshot", AssetIDs: []string{"nope"}}, problem.AboutBadRequest},
		"malformed id with album": {NewShare{SourceKind: "album", SourceRef: &pin, AssetIDs: []string{"nope"}}, problem.AboutBadRequest},
		"nothing of them":         {NewShare{SourceKind: "asset_snapshot", AssetIDs: []string{id.Nth(1).String()}}, problem.AboutBadRequest},
		"album without ref":       {NewShare{SourceKind: "album"}, problem.AboutBadRequest},
		"album blank ref":         {NewShare{SourceKind: "album", SourceRef: &blank}, problem.AboutBadRequest},
		"album ref past 32":       {NewShare{SourceKind: "album", SourceRef: &bigRef}, problem.AboutBadRequest},
		"person text ref":         {NewShare{SourceKind: "person", SourceRef: &pin}, problem.AboutBadRequest},
		"tag without ref":         {NewShare{SourceKind: "utility_query"}, problem.AboutBadRequest},
		"pin without ref":         {NewShare{SourceKind: "pin"}, problem.AboutBadRequest},
		"pin text ref":            {NewShare{SourceKind: "pin", SourceRef: &bigRef}, problem.AboutBadRequest},
		"unknown kind":            {NewShare{SourceKind: "event"}, problem.AboutBadRequest},
		"an album of none":        {NewShare{SourceKind: "album", SourceRef: &one}, problem.AboutBadRequest},
	} {
		_, _, err := newService(&fake{}).Create(rq, 2, owner.Of(2), c.in)
		if got := code(t, err); got != c.want {
			t.Errorf("%s = %q, want %q", name, got, c.want)
		}
	}
	// A pin with no resolver is the internal error of a build without pins, not a refusal.
	_, _, err := newService(&fake{}).Create(rq, 2, owner.Of(2), NewShare{SourceKind: "pin", SourceRef: &pin})
	if err == nil || errors.As(err, new(problem.Refusal)) {
		t.Errorf("a pin without a resolver = %v", err)
	}
}

func TestASourceOfMoreThanTheBoundIsRefusedAndOneOfExactlyTheBoundIsNot(t *testing.T) {
	ref := "7"
	for n, ok := range map[int]bool{share.MaxAssets: true, share.MaxAssets + 1: false} {
		f := &fake{collected: ids(n)}
		_, _, err := newService(f).Create(rq, 2, owner.Of(2), NewShare{SourceKind: "album", SourceRef: &ref})
		if ok != (err == nil) {
			t.Errorf("%d assets: %v", n, err)
		}
		if p := f.asked[0]; p.Album == nil || *p.Album != 7 || p.Limit != share.MaxAssets+1 || p.SortBy != browse.SortDateCaptured {
			t.Errorf("the query was %+v", p)
		}
	}
	over := make([]string, share.MaxAssets+1)
	for i := range over {
		over[i] = id.Nth(uint64(i + 1)).String()
	}
	_, _, err := newService(&fake{explicit: ids(1)}).Create(rq, 2, owner.Of(2), NewShare{SourceKind: "asset_snapshot", AssetIDs: over})
	if code(t, err) != problem.AboutBadRequest {
		t.Errorf("explicit past the bound = %v", err)
	}
}

func TestSourcesReadInTheCallersScopeAndThePinInTheOwners(t *testing.T) {
	tag, person := "sunset", "3"
	f := &fake{collected: ids(1), explicit: ids(1)}
	s := newService(f)
	admin := owner.Everyone()
	for _, in := range []NewShare{
		{SourceKind: "asset_snapshot", AssetIDs: []string{ids(1)[0].String()}},
		{SourceKind: "utility_query", SourceRef: &tag},
		{SourceKind: "person", SourceRef: &person},
	} {
		if _, _, err := s.Create(rq, 2, admin, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, sc := range f.scopes {
		if !sc.IsEveryone() {
			t.Errorf("a source read in %v, want the administrator's scope", sc)
		}
	}
	if p := f.asked[0]; p.TagName == nil || *p.TagName != tag || p.TagSource == nil || *p.TagSource != "zeroshot" {
		t.Errorf("tag query %+v", p)
	}
	if p := f.asked[1]; p.Person == nil || *p.Person != 3 {
		t.Errorf("person query %+v", p)
	}
	// The link is its creator's, never the administrator's scope.
	for _, sc := range f.createdIn {
		if u, ok := sc.User(); !ok || u != 2 {
			t.Errorf("a link was created in %v, want user 2", sc)
		}
	}
	pins := &fakePins{ids: ids(2)}
	if err := s.RegisterPins(pins); err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterPins(pins); err == nil {
		t.Error("the pin resolver was registered twice")
	}
	pin := id.Nth(5)
	ref := " " + pin.String() + " "
	if _, _, err := s.Create(rq, 2, admin, NewShare{SourceKind: "pin", SourceRef: &ref}); err != nil {
		t.Fatal(err)
	}
	if pins.user != 2 || pins.pin != pin {
		t.Errorf("pin resolved for %d, %v", pins.user, pins.pin)
	}
	if last := f.created[len(f.created)-1]; *last.SourceRef != ref {
		t.Errorf("source_ref is kept as it was given: %q", *last.SourceRef)
	}
	// A pin the user does not hold is not found.
	pins.err = fmt.Errorf("pin: %w", share.ErrNotFound)
	if _, _, err := s.Create(rq, 2, admin, NewShare{SourceKind: "pin", SourceRef: &ref}); code(t, err) != problem.AboutNotFound {
		t.Errorf("an unknown pin: %v", err)
	}
}

type fakePins struct {
	ids  []id.ID
	err  error
	user owner.UserID
	pin  id.ID
}

func (p *fakePins) AssetIDs(_ *catalog.Reader, _ wait.Deadline, user owner.UserID, pin id.ID) ([]id.ID, error) {
	p.user, p.pin = user, pin
	return p.ids, p.err
}

func TestTheLinkIdOfAnOwnerRouteMustBeAnIdentifier(t *testing.T) {
	s := newService(&fake{})
	for _, raw := range []string{"", "not-a-uuid", "1"} {
		if _, err := s.Revoke(rq, 2, raw); code(t, err) != problem.AboutNotFound {
			t.Errorf("revoke %q = %v", raw, err)
		}
		if _, err := s.Patch(rq, 2, raw, Edit{}); code(t, err) != problem.AboutNotFound {
			t.Errorf("patch %q = %v", raw, err)
		}
		if err := s.Delete(rq, 2, raw); code(t, err) != problem.AboutNotFound {
			t.Errorf("delete %q = %v", raw, err)
		}
	}
}

func TestRefuseMapsTheModelsErrorsToTheOldStatuses(t *testing.T) {
	for err, want := range map[error]problem.Code{
		share.ErrNotFound:      problem.AboutNotFound,
		share.ErrNotDeletable:  problem.AboutBadRequest,
		share.ErrTooLarge:      problem.AboutBadRequest,
		share.ErrSourceEmpty:   problem.AboutBadRequest,
		share.ErrInvalidSource: problem.AboutBadRequest,
	} {
		if got := code(t, refuse(err)); got != want {
			t.Errorf("%v = %q, want %q", err, got, want)
		}
	}
	if err := errors.New("disk"); !errors.Is(refuse(err), err) {
		t.Error("another error was changed")
	}
	if refuse(nil) != nil {
		t.Error("nil was changed")
	}
}

func TestIntRefReadsAnInt32AfterTrimming(t *testing.T) {
	for in, want := range map[string]int64{"1": 1, " 42 ": 42, "-5": -5, "2147483647": 2147483647} {
		if got, err := intRef(&in); err != nil || got != want {
			t.Errorf("%q = %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"", " ", "abc", "1.5", "2147483648", "0x10"} {
		if _, err := intRef(&in); !errors.Is(err, share.ErrInvalidSource) {
			t.Errorf("%q = %v", in, err)
		}
	}
	if _, err := intRef(nil); !errors.Is(err, share.ErrInvalidSource) {
		t.Error("no ref")
	}
}

func TestDedupeKeepsTheFirstOfEachInOrder(t *testing.T) {
	err := quick.Check(func(n []uint8) bool {
		in := make([]id.ID, len(n))
		for i, v := range n {
			in[i] = id.Nth(uint64(v%7) + 1)
		}
		out := dedupe(in)
		seen := map[id.ID]bool{}
		var want []id.ID
		for _, v := range in {
			if !seen[v] {
				seen[v] = true
				want = append(want, v)
			}
		}
		return slices.Equal(out, want)
	}, nil)
	if err != nil {
		t.Error(err)
	}
}

func TestTargetsAreTheSnapshotOrTheAskedIdsThatItNames(t *testing.T) {
	all := ids(3)
	l := share.Link{AssetIDs: all}
	if got := Targets(l, nil); !slices.Equal(got, all) {
		t.Errorf("whole = %v", got)
	}
	outside := id.Nth(999)
	asked := []string{all[2].String(), "nope", outside.String(), all[0].String(), all[2].String()}
	if got, want := Targets(l, asked), []id.ID{all[2], all[0], all[2]}; !slices.Equal(got, want) {
		t.Errorf("subset = %v, want %v", got, want)
	}
	if got := Targets(l, []string{"nope"}); len(got) != 0 {
		t.Errorf("only malformed = %v", got)
	}
	// Whatever is asked, nothing outside the snapshot is named.
	err := quick.Check(func(n []uint8) bool {
		var raw []string
		for _, v := range n {
			raw = append(raw, id.Nth(uint64(v%20)).String())
		}
		for _, a := range Targets(l, raw) {
			if !slices.Contains(all, a) {
				return false
			}
		}
		return true
	}, nil)
	if err != nil {
		t.Error(err)
	}
}

// A download names an asked id at most maxTargetRepeats (2) times; later
// repeats are left out as an id outside the link is, and what is kept stays in
// the order asked (DESIGN 9.5, amendment 569).
func TestTargetsKeepAnAskedIdAtMostTwice(t *testing.T) {
	if maxTargetRepeats != 2 {
		t.Fatalf("maxTargetRepeats = %d, want 2", maxTargetRepeats)
	}
	all := ids(3)
	l := share.Link{AssetIDs: all}
	a, b, c := all[0].String(), all[1].String(), all[2].String()
	outside := id.Nth(999).String()
	cases := []struct {
		name  string
		asked []string
		want  []id.ID
	}{
		// share-public-read "download with repeated id": two entries.
		{"two repeats kept", []string{a, a}, []id.ID{all[0], all[0]}},
		{"a third dropped", []string{a, a, a}, []id.ID{all[0], all[0]}},
		{"many dropped", []string{a, a, a, a, a, a, a}, []id.ID{all[0], all[0]}},
		{"order as asked", []string{c, a, c, b, a, c, b, b, a}, []id.ID{all[2], all[0], all[2], all[1], all[0], all[1]}},
		{"outside and malformed not counted", []string{outside, a, "nope", outside, a, outside, a}, []id.ID{all[0], all[0]}},
		{"only outside", []string{outside, outside, outside}, nil},
		{"a dropped repeat does not hide a later id", []string{b, b, b, b, c}, []id.ID{all[1], all[1], all[2]}},
	}
	for _, tc := range cases {
		if got := Targets(l, tc.asked); !slices.Equal(got, tc.want) {
			t.Errorf("%s: Targets = %v, want %v", tc.name, got, tc.want)
		}
	}
	// The whole snapshot is unchanged when nothing is asked.
	if got := Targets(l, []string{}); !slices.Equal(got, all) {
		t.Errorf("empty = %v", got)
	}
}

// Over any ask: no id is named more than twice, every named id is in the link,
// and the kept ids are the asked ids, in the order asked, with an id outside
// the link and every occurrence of an id past its second left out.
func TestTargetsPropertyAtMostTwiceInAskedOrder(t *testing.T) {
	all := ids(5)
	l := share.Link{AssetIDs: all}
	err := quick.Check(func(n []uint8) bool {
		raw := make([]string, 0, len(n))
		for _, v := range n {
			switch v % 11 {
			case 10:
				raw = append(raw, "not-an-id")
			default:
				// 0..9 are ids 7..16: 10..14 are the link's (ids(5)), the rest are not.
				raw = append(raw, id.Nth(uint64(v%11)+7).String())
			}
		}
		got := Targets(l, raw)
		if len(raw) == 0 {
			// Nothing asked: the whole snapshot, as before.
			return slices.Equal(got, all)
		}
		// The reference: walk the ask, keep an id of the link fewer than two times.
		count := map[id.ID]int{}
		var want []id.ID
		for _, r := range raw {
			aid, err := id.Parse(r)
			if err != nil || !slices.Contains(all, aid) || count[aid] == 2 {
				continue
			}
			count[aid]++
			want = append(want, aid)
		}
		if !slices.Equal(got, want) {
			return false
		}
		seen := map[id.ID]int{}
		for _, g := range got {
			seen[g]++
			if seen[g] > 2 || !slices.Contains(all, g) {
				return false
			}
		}
		// got is a subsequence of the parsed ask.
		i := 0
		for _, r := range raw {
			if i < len(got) && r == got[i].String() {
				i++
			}
		}
		return i == len(got) && len(got) <= 2*len(all)
	}, &quick.Config{MaxCount: 2000})
	if err != nil {
		t.Error(err)
	}
}

func TestArchiveNameIsTheOldOne(t *testing.T) {
	if got := ArchiveName(epoch); got != "lumilio-share-20260304-050607.zip" {
		t.Error(got)
	}
}

// sevens is a source of randomness that never ends.
type sevens struct{}

func (sevens) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 7
	}
	return len(p), nil
}

func TestAnyFailureOfTheTokenReadIsNotFound(t *testing.T) {
	for _, e := range []error{share.ErrNotFound, errors.New("busy"), context.DeadlineExceeded} {
		_, err := newService(&fake{resolveErr: e}).Metadata(rq, "token")
		if got := code(t, err); got != problem.AboutNotFound {
			t.Errorf("%v = %q", e, got)
		}
	}
}

// The thumbnail's row read: a Repository the row does not resolve is the
// internal error, as the old OpenPrivate's ErrRepositoryUnresolved that is not
// offline (legacy: public.go:209-217); any other failure of the read, and an
// artifact path that does not parse, is not found (legacy: public.go:200-207).
// The row's reachability is not decided here (amendment 529): every state
// makes a stream, and the handle open decides it.
func TestAThumbnailReadFailsAsTheOldHandlerFailed(t *testing.T) {
	for _, e := range []error{share.ErrNotFound, mediastore.ErrNoAsset, mediastore.ErrNoThumbnail, errors.New("other"), context.DeadlineExceeded} {
		_, err := thumbnail(access.Stamped[mediastore.ThumbnailPlace]{}, e)
		if got := code(t, err); got != problem.AboutNotFound {
			t.Errorf("%v = %q", e, got)
		}
	}
	_, err := thumbnail(access.Stamped[mediastore.ThumbnailPlace]{}, fmt.Errorf("repository cannot be resolved: %w", storage.ErrRepositoryNotFound))
	var r problem.Refusal
	if !errors.Is(err, storage.ErrRepositoryNotFound) || errors.As(err, &r) {
		t.Errorf("unresolved repository = %v", err)
	}
	place := func(name string, r storage.ReachState) access.Stamped[mediastore.ThumbnailPlace] {
		return access.Stamped[mediastore.ThumbnailPlace]{Value: mediastore.ThumbnailPlace{
			Thumbnail:  pipelinestore.Thumbnail{Fence: id.Nth(2), Version: "v1", Name: name},
			Repository: storagestore.Repo{Repository: storage.Repository{ID: id.Nth(3), Path: "/r", Reachability: r}},
		}}
	}
	if _, err := thumbnail(place("../x", storage.ReachActive), nil); code(t, err) != problem.AboutNotFound {
		t.Errorf("an artifact path that does not parse = %v", err)
	}
	for _, r := range []storage.ReachState{storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline, storage.ReachIdentityError, ""} {
		st, err := thumbnail(place("small.webp", r), nil)
		if err != nil || len(st.at) != 1 || st.at[0].repo.Reachability != string(r) {
			t.Errorf("%q = %+v, %v", r, st.at, err)
		}
	}
}

func TestMintHashesTheTokenUnderTheKeyAndIgnoresTheSource(t *testing.T) {
	s := newService(&fake{})
	desc := "d"
	ref := "ref"
	nl, token, err := s.Mint(NewShare{Title: "T", Description: &desc, SourceKind: "album", SourceRef: &ref, AssetIDs: []string{"x"},
		ExpiresInDays: 9, AllowDownload: true, IncludeOriginals: true})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(nl.TokenHash, testKeys.hash(token)) || token == "" {
		t.Errorf("hash %x of token %q", nl.TokenHash, token)
	}
	if nl.Title != "T" || nl.Description != &desc || nl.ExpiresInDays != 9 || !nl.AllowDownload || !nl.IncludeOriginals {
		t.Errorf("settings = %+v", nl)
	}
	if nl.SourceKind != "" || nl.SourceRef != nil || nl.AssetIDs != nil {
		t.Errorf("source fields = %+v", nl)
	}
}

func TestMintFailsWhenTheSourceOfTokensFails(t *testing.T) {
	s := New(Config{Catalog: &fake{}, Clock: clock.NewFake(epoch), Keys: testKeys, Rand: bytes.NewReader(nil)})
	if _, _, err := s.Mint(NewShare{}); err == nil {
		t.Error("a failing Rand was not an error")
	}
}
