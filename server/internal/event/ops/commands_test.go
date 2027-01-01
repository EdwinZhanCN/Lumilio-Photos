package ops_test

import (
	"errors"
	"reflect"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/ops"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/share"
	shareops "lumilio.dev/server/internal/share/ops"
	sharestore "lumilio.dev/server/internal/share/store"
)

const alice, bob = owner.UserID(2), owner.UserID(3)

// routes is a ReadCatalog, a WriteCatalog and a Minter that answer what they
// are told and record what they are asked.
type routes struct {
	err      error
	mintErr  error
	mutation compose.Mutation

	calls  []string
	scopes []owner.Scope
	users  []owner.UserID
	ev     id.ID
	raw    string
	nl     sharestore.NewLink
	minted shareops.NewShare
	caller owner.Scope
	rels   compose.Relations
}

func (r *routes) saw(name string, sc owner.Scope, user owner.UserID) {
	r.calls, r.scopes, r.users = append(r.calls, name), append(r.scopes, sc), append(r.users, user)
}

func (r *routes) List(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID, _ compose.ListQuery) (compose.Listed, error) {
	r.saw("list", sc, user)
	return compose.Listed{}, r.err
}

func (r *routes) Detail(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID, _ string) (compose.Detail, error) {
	r.saw("detail", sc, user)
	r.ev = ev
	return compose.Detail{}, r.err
}

func (r *routes) Assets(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID, ev string, _ string, _ int) (compose.AssetsPage, error) {
	r.saw("assets", sc, user)
	r.raw = ev
	return compose.AssetsPage{}, r.err
}

func (r *routes) Route(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID) ([]compose.Point, error) {
	r.saw("route", sc, user)
	r.ev = ev
	return nil, r.err
}

func (r *routes) EventRelations(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID) (compose.Relations, error) {
	r.saw("event relations", sc, user)
	r.ev = ev
	return r.rels, r.err
}

func (r *routes) PersonRelations(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID, _ int64) (compose.Relations, error) {
	r.saw("person relations", sc, user)
	return r.rels, r.err
}

func (r *routes) RebuildStatus(_ *catalog.Reader, _ wait.Deadline, sc owner.Scope, user owner.UserID) (store.RebuildStatus, error) {
	r.saw("status", sc, user)
	return store.RebuildStatus{}, r.err
}

func (r *routes) Merge(_ wait.Deadline, sc owner.Scope, user owner.UserID, _ []string, _ string) (compose.Mutation, error) {
	r.saw("merge", sc, user)
	return r.mutation, r.err
}

func (r *routes) Split(_ wait.Deadline, sc owner.Scope, user owner.UserID, _, _ string) (compose.Mutation, error) {
	r.saw("split", sc, user)
	return r.mutation, r.err
}

func (r *routes) AddAssets(_ wait.Deadline, sc owner.Scope, user owner.UserID, _ string, _ []string) (compose.Mutation, error) {
	r.saw("add", sc, user)
	return r.mutation, r.err
}

func (r *routes) RemoveMember(_ wait.Deadline, sc owner.Scope, user owner.UserID, _, _ string) (compose.Mutation, error) {
	r.saw("remove", sc, user)
	return r.mutation, r.err
}

func (r *routes) Patch(_ wait.Deadline, sc owner.Scope, user owner.UserID, _ string, _ event.Patch) (compose.Mutation, error) {
	r.saw("patch", sc, user)
	return r.mutation, r.err
}

func (r *routes) Share(_ wait.Deadline, user owner.UserID, ev string, nl sharestore.NewLink) (share.Link, error) {
	r.saw("share", owner.Of(user), user)
	r.raw, r.nl = ev, nl
	return share.Link{Title: nl.Title}, r.err
}

func (r *routes) RequestRebuild(_ wait.Deadline, sc owner.Scope, user owner.UserID) (store.RebuildRequest, error) {
	r.saw("rebuild", sc, user)
	return store.RebuildRequest{}, r.err
}

func (r *routes) PauseRebuilds(_ wait.Deadline, target owner.Scope, targetUser owner.UserID, _ bool, caller owner.Scope, _ owner.UserID) (store.RebuildStatus, error) {
	r.saw("pause", target, targetUser)
	r.caller = caller
	return store.RebuildStatus{}, r.err
}

func (r *routes) Mint(in shareops.NewShare) (sharestore.NewLink, string, error) {
	r.minted = in
	return sharestore.NewLink{TokenHash: []byte("h"), TokenSeed: []byte("seed"), Title: in.Title}, "token", r.mintErr
}

func newOps(r *routes) (*ops.Reads, *ops.Commands) {
	return ops.NewReads(ops.ReadsConfig{Catalog: r}), ops.NewCommands(ops.CommandsConfig{Catalog: r, Shares: r})
}

var dl = wait.Deadline{}

// Every read and correction is in the signed-in user's own scope, an
// administrator's too: no route reads another owner's events.
func TestEverythingIsInTheUsersScope(t *testing.T) {
	r := &routes{mutation: compose.Mutation{Found: true}}
	reads, cmds := newOps(r)
	_, _ = reads.List(nil, dl, alice, compose.ListQuery{})
	_, _ = reads.Detail(nil, dl, alice, "x", "")
	_, _ = reads.Assets(nil, dl, alice, "x", "", 1)
	_, _ = reads.Route(nil, dl, alice, "x")
	_, _ = reads.EventRelations(nil, dl, alice, "x")
	_, _ = reads.PersonRelations(nil, dl, alice, 1, "appears_in")
	_, _ = reads.RebuildStatus(nil, dl, alice)
	_, _ = cmds.Merge(dl, alice, nil, "")
	_, _ = cmds.Split(dl, alice, "", "")
	_, _ = cmds.AddAssets(dl, alice, "", nil)
	_, _ = cmds.RemoveMember(dl, alice, "", "")
	_, _ = cmds.Patch(dl, alice, "", event.Patch{})
	_, _, _ = cmds.Share(dl, alice, "", ops.ShareRequest{})
	if len(r.calls) != 13 {
		t.Fatalf("calls = %v", r.calls)
	}
	for i, sc := range r.scopes {
		if u, one := sc.User(); !one || u != alice || r.users[i] != alice {
			t.Errorf("%s in %v as %v", r.calls[i], sc, r.users[i])
		}
	}
}

// The id of a route names an event only in its stored form; the Assets read
// takes the text as sent.
func TestEventIDs(t *testing.T) {
	r := &routes{}
	reads, _ := newOps(r)
	ev := id.Nth(10)
	_, _ = reads.Detail(nil, dl, alice, ev.String(), "")
	if r.ev != ev {
		t.Errorf("detail of the stored form read %v", r.ev)
	}
	_, _ = reads.EventRelations(nil, dl, alice, "{"+ev.String()+"}")
	if !r.ev.IsZero() {
		t.Errorf("relations of another form read %v", r.ev)
	}
	_, _ = reads.Assets(nil, dl, alice, "{x}", "", 1)
	if r.raw != "{x}" {
		t.Errorf("assets read %q", r.raw)
	}
}

// A correction whose Event does not read back is a 404 after the write; one
// that reads back answers it; a refusal passes through.
func TestCorrected(t *testing.T) {
	sum := compose.Summary{Event: id.Nth(4), MediaCount: 2}
	for _, c := range []struct {
		m       compose.Mutation
		err     error
		wantErr error
	}{
		{compose.Mutation{Found: true, Event: sum, Pending: true}, nil, nil},
		{compose.Mutation{Found: false, Pending: true}, nil, event.ErrNotFound},
		{compose.Mutation{}, event.ErrWouldBeEmpty, event.ErrWouldBeEmpty},
	} {
		r := &routes{mutation: c.m, err: c.err}
		_, cmds := newOps(r)
		for name, f := range map[string]func() (ops.Corrected, error){
			"merge":  func() (ops.Corrected, error) { return cmds.Merge(dl, alice, nil, "") },
			"split":  func() (ops.Corrected, error) { return cmds.Split(dl, alice, "", "") },
			"add":    func() (ops.Corrected, error) { return cmds.AddAssets(dl, alice, "", nil) },
			"remove": func() (ops.Corrected, error) { return cmds.RemoveMember(dl, alice, "", "") },
			"patch":  func() (ops.Corrected, error) { return cmds.Patch(dl, alice, "", event.Patch{}) },
		} {
			got, err := f()
			if c.wantErr != nil {
				if !errors.Is(err, c.wantErr) {
					t.Errorf("%s of %+v/%v = %v", name, c.m, c.err, err)
				}
				continue
			}
			if err != nil || !reflect.DeepEqual(got.Event, sum) || !got.Pending {
				t.Errorf("%s = %+v, %v", name, got, err)
			}
		}
	}
}

// The token is minted before the write, from the request's settings; a mint
// that fails writes nothing.
func TestShareMintsThenWrites(t *testing.T) {
	r := &routes{}
	_, cmds := newOps(r)
	desc := "d"
	l, token, err := cmds.Share(dl, alice, "e", ops.ShareRequest{Title: "T", Description: &desc, ExpiresInDays: 3, AllowDownload: true, IncludeOriginals: true})
	if err != nil || token != "token" || l.Title != "T" || r.raw != "e" || string(r.nl.TokenHash) != "h" {
		t.Fatalf("share = %+v %q %v; wrote %q %+v", l, token, err, r.raw, r.nl)
	}
	m := r.minted
	if m.Title != "T" || m.Description != &desc || m.ExpiresInDays != 3 || !m.AllowDownload || !m.IncludeOriginals || m.SourceKind != "" {
		t.Errorf("minted = %+v", m)
	}
	r = &routes{mintErr: errors.New("entropy")}
	_, cmds = newOps(r)
	if _, _, err := cmds.Share(dl, alice, "e", ops.ShareRequest{Title: "T"}); err == nil || len(r.calls) != 0 {
		t.Errorf("failed mint = %v, calls %v", err, r.calls)
	}
	r = &routes{err: share.ErrSourceEmpty}
	_, cmds = newOps(r)
	if _, token, err := cmds.Share(dl, alice, "e", ops.ShareRequest{Title: "T"}); !errors.Is(err, share.ErrSourceEmpty) || token != "" {
		t.Errorf("refused share = %q, %v", token, err)
	}
}

// A person's relations are filtered to the one asked for, and the list is
// never nil.
func TestPersonRelationsFilter(t *testing.T) {
	rel := func(name string) compose.Relation { return compose.Relation{Relation: name} }
	r := &routes{rels: compose.Relations{Complete: true, SourceVersion: "v", Relations: []compose.Relation{
		rel("appears_in"), rel("co_occurs_with"), rel("appears_in"),
	}}}
	reads, _ := newOps(r)
	got, err := reads.PersonRelations(nil, dl, alice, 5, "appears_in")
	if err != nil || len(got.Relations) != 2 || !got.Complete || got.SourceVersion != "v" {
		t.Fatalf("appears_in = %+v, %v", got, err)
	}
	if got, _ := reads.PersonRelations(nil, dl, alice, 5, "none"); got.Relations == nil || len(got.Relations) != 0 {
		t.Errorf("none = %+v", got)
	}
	// the unfiltered answer is not changed under the caller
	if len(r.rels.Relations) != 3 || r.rels.Relations[1].Relation != "co_occurs_with" {
		t.Errorf("the catalog's answer changed: %+v", r.rels.Relations)
	}
}

// A pause sets the target's flag in the route's scope and answers the
// caller's own status.
func TestPauseAnswersTheCaller(t *testing.T) {
	r := &routes{}
	_, cmds := newOps(r)
	if _, err := cmds.PauseRebuilds(dl, owner.Everyone(), bob, true, alice); err != nil {
		t.Fatal(err)
	}
	if !r.scopes[0].IsEveryone() || r.users[0] != bob {
		t.Errorf("target %v %v", r.scopes[0], r.users[0])
	}
	if u, one := r.caller.User(); !one || u != alice {
		t.Errorf("caller scope %v", r.caller)
	}
	if _, err := cmds.RequestRebuild(dl, owner.Of(bob), bob); err != nil || r.users[1] != bob {
		t.Errorf("rebuild %v as %v", err, r.users)
	}
}
