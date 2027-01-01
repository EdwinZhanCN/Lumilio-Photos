package store_test

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
)

func str(s string) *string { return &s }

func TestCreateWritesAnActiveLink(t *testing.T) {
	w := newWorld(t)
	a, b := w.photo(w.alice), w.photo(w.alice)
	l := w.share(w.alice, 0, a.Asset, b.Asset)
	if l.Status != "active" || w.state(l) != share.Active {
		t.Fatalf("%+v", l)
	}
	if !l.ExpiresAt.Equal(w.now.Add(30*24*time.Hour)) || !l.CreatedAt.Equal(w.now) || !l.UpdatedAt.Equal(w.now) {
		t.Errorf("times: %+v", l)
	}
	if l.AssetCount != 2 || len(l.AssetIDs) != 2 || l.AssetIDs[0] != a.Asset || l.AssetIDs[1] != b.Asset {
		t.Errorf("snapshot order or count: %+v", l)
	}
	if l.ViewCount != 0 || !l.RevokedAt.IsZero() || !l.LastViewedAt.IsZero() || l.Owner != w.alice {
		t.Errorf("%+v", l)
	}
	if got := w.share(w.alice, 1000, a.Asset); !got.ExpiresAt.Equal(w.now.Add(365 * 24 * time.Hour)) {
		t.Errorf("expiry is not clamped: %v", got.ExpiresAt)
	}
	if got := w.share(w.alice, 3, a.Asset); !got.ExpiresAt.Equal(w.now.Add(72 * time.Hour)) {
		t.Errorf("expiry of 3 days: %v", got.ExpiresAt)
	}
}

func TestCreateRefusals(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	as := owner.Of(w.alice)
	many := make([]id.ID, share.MaxAssets+1)
	for i := range many {
		many[i] = id.Nth(uint64(10000 + i))
	}
	for name, c := range map[string]struct {
		in   store.NewLink
		want error
	}{
		"empty":    {store.NewLink{TokenHash: []byte("h1"), TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAlbum}, share.ErrSourceEmpty},
		"too many": {store.NewLink{TokenHash: []byte("h2"), TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAlbum, AssetIDs: many}, share.ErrTooLarge},
		"bad kind": {store.NewLink{TokenHash: []byte("h3"), TokenSeed: []byte("seed"), Title: "t", SourceKind: "folder", AssetIDs: []id.ID{a.Asset}}, share.ErrInvalidSource},
	} {
		before := w.snapshot()
		if _, err := do(w, links.Create(as, c.in)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if w.snapshot() != before {
			t.Errorf("%s: a refused create wrote", name)
		}
	}
	// the limit itself is taken
	many = many[:share.MaxAssets]
	if l := must(w, links.Create(as, store.NewLink{TokenHash: []byte("h4"), TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAlbum, SourceRef: str("3"), AssetIDs: many})); l.AssetCount != share.MaxAssets {
		t.Errorf("%d", l.AssetCount)
	}
	// a token hash is unique
	if _, err := do(w, links.Create(as, store.NewLink{TokenHash: []byte("h4"), TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAlbum, AssetIDs: []id.ID{a.Asset}})); err == nil {
		t.Error("two links with one token hash")
	}
}

// Every cell of every column of share-link a Go caller raises, against the
// state it is read in; the state is derived again after each write.
func TestEveryCellOfTheOwnerAndPublicEvents(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	as := owner.Of(w.alice)
	resolve := func(l share.Link) error {
		_, err := look(w, links.Resolve(hashOf(l, w), w.now))
		return err
	}
	// build one link in each stored state; gr is the grant its token made while it was active
	var gr store.Grant
	mk := func(s share.State) share.Link {
		l := w.share(w.alice, 1, a.Asset)
		gr = w.grant(l)
		switch s {
		case share.Expired:
			w.tick(25 * time.Hour)
		case share.Revoked:
			l = must(w, links.Revoke(as, l.ID))
		case share.None, share.Active, share.Deleted:
		}
		return l
	}

	// active
	l := mk(share.Active)
	if w.state(l) != share.Active {
		t.Fatal(w.state(l))
	}
	if err := resolve(l); err != nil { // PublicAccess -> active
		t.Fatal(err)
	}
	w.tick(time.Minute)
	v := must(w, links.RecordView(gr))
	if v.ViewCount != 1 || !v.LastViewedAt.Equal(w.now) || w.state(l) != share.Active {
		t.Errorf("view: %+v", v)
	}
	if _, err := do(w, links.Delete(as, l.ID)); !errors.Is(err, share.ErrNotDeletable) { // Delete refused
		t.Errorf("delete of active: %v", err)
	}
	w.tick(time.Minute)
	p := must(w, links.Patch(as, l.ID, store.Settings{Title: str("new"), AllowDownload: new(bool)})) // UpdateSettings -> active
	if p.Title != "new" || !p.UpdatedAt.Equal(w.now) || !p.ExpiresAt.Equal(l.ExpiresAt) || w.state(l) != share.Active {
		t.Errorf("settings: %+v", p)
	}
	days := 2
	p = must(w, links.Patch(as, l.ID, store.Settings{ExtendDays: &days})) // Extend -> active, counted from the expiry
	if !p.ExpiresAt.Equal(l.ExpiresAt.Add(48*time.Hour)) || p.Title != "new" || w.state(l) != share.Active {
		t.Errorf("extend of active: %+v", p)
	}
	r := must(w, links.Revoke(as, l.ID)) // Revoke -> revoked
	if r.Status != "revoked" || !r.RevokedAt.Equal(w.now) || w.state(l) != share.Revoked {
		t.Errorf("revoke: %+v", r)
	}

	// revoked
	if err := resolve(l); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("resolve of revoked: %v", err)
	}
	before := w.snapshot()
	if _, err := do(w, links.RecordView(gr)); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("view of revoked: %v", err)
	}
	if w.snapshot() != before {
		t.Error("a refused view wrote")
	}
	w.tick(time.Hour)
	r2 := must(w, links.Revoke(as, l.ID)) // Revoke -> revoked, revoked_at kept, updated_at moves
	if !r2.RevokedAt.Equal(r.RevokedAt) || !r2.UpdatedAt.Equal(w.now) || r2.UpdatedAt.Equal(r.UpdatedAt) || w.state(l) != share.Revoked {
		t.Errorf("revoke twice: %+v", r2)
	}
	p = must(w, links.Patch(as, l.ID, store.Settings{ExtendDays: &days})) // Extend -> revoked: the expiry moves
	if !p.ExpiresAt.Equal(r2.ExpiresAt.Add(48*time.Hour)) || w.state(l) != share.Revoked {
		t.Errorf("extend of revoked: %+v", p)
	}
	must(w, links.Patch(as, l.ID, store.Settings{Description: str("d")})) // UpdateSettings -> revoked
	if w.state(l) != share.Revoked {
		t.Fatal(w.state(l))
	}
	must(w, links.Delete(as, l.ID)) // Delete -> deleted
	if w.state(l) != share.Deleted {
		t.Fatal(w.state(l))
	}

	// expired
	l = mk(share.Expired)
	if w.state(l) != share.Expired {
		t.Fatal(w.state(l))
	}
	if err := resolve(l); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("resolve of expired: %v", err)
	}
	if _, err := do(w, links.RecordView(gr)); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("view of expired: %v", err)
	}
	must(w, links.Patch(as, l.ID, store.Settings{Title: str("x")})) // UpdateSettings -> expired
	if w.state(l) != share.Expired {
		t.Fatal(w.state(l))
	}
	days = 3
	p = must(w, links.Patch(as, l.ID, store.Settings{ExtendDays: &days})) // Extend -> active, counted from now
	if !p.ExpiresAt.Equal(w.now.Add(72*time.Hour)) || w.state(l) != share.Active || p.Status != "active" {
		t.Errorf("extend of expired: %+v", p)
	}
	w.tick(100 * time.Hour)
	if w.state(l) != share.Expired {
		t.Fatal(w.state(l))
	}
	r = must(w, links.Revoke(as, l.ID)) // Revoke -> revoked, no status guard
	if w.state(l) != share.Revoked || !r.RevokedAt.Equal(w.now) {
		t.Errorf("revoke of expired: %+v", r)
	}
	l = mk(share.Expired)
	must(w, links.Delete(as, l.ID)) // Delete -> deleted
	if w.state(l) != share.Deleted {
		t.Fatal(w.state(l))
	}

	// deleted: every event refuses with not found, and writes nothing
	before = w.snapshot()
	for name, f := range map[string]func() error{
		"resolve": func() error { return resolve(l) },
		"view":    func() error { _, err := do(w, links.RecordView(gr)); return err },
		"revoke":  func() error { _, err := do(w, links.Revoke(as, l.ID)); return err },
		"extend":  func() error { _, err := do(w, links.Patch(as, l.ID, store.Settings{ExtendDays: &days})); return err },
		"update":  func() error { _, err := do(w, links.Patch(as, l.ID, store.Settings{Title: str("y")})); return err },
		"delete":  func() error { _, err := do(w, links.Delete(as, l.ID)); return err },
		"get":     func() error { _, err := look(w, links.Get(as, l.ID)); return err },
	} {
		if err := f(); !errors.Is(err, share.ErrNotFound) {
			t.Errorf("%s of a deleted link: %v", name, err)
		}
	}
	if w.snapshot() != before {
		t.Error("a refusal changed the catalog")
	}
	if err := func() error { _, err := look(w, links.Resolve([]byte("unknown"), w.now)); return err }(); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("unknown token: %v", err)
	}
	if err := func() error { _, err := look(w, links.Resolve(nil, w.now)); return err }(); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("no token: %v", err)
	}
}

// The expiry instant itself is expired for the public token and for delete
// (the machine file's boundary: expires_at <= now).
func TestTheExpiryInstantIsExpired(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	l := w.share(w.alice, 1, a.Asset)
	w.tick(24*time.Hour - time.Microsecond)
	if w.state(l) != share.Active {
		t.Fatal(w.state(l))
	}
	w.tick(time.Microsecond)
	if w.state(l) != share.Expired {
		t.Fatal(w.state(l))
	}
	if _, err := look(w, links.Resolve(hashOf(l, w), w.now)); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("%v", err)
	}
	must(w, links.Delete(owner.Of(w.alice), l.ID))
}

// Event AssetPurged, the follower share_links_follow_asset_delete: a link whose
// snapshot names the purged Asset is deleted whatever its state, the others
// stay; each against the cell of its state.
func TestAssetPurgedFollowsEveryState(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	victim, other := w.photo(w.alice), w.photo(w.alice)
	named := []share.Link{
		w.share(w.alice, 1, victim.Asset, other.Asset),                               // active, later expired
		must(w, links.Revoke(as, w.share(w.alice, 1, other.Asset, victim.Asset).ID)), // revoked
		w.share(w.alice, 400, victim.Asset),                                          // stays active
	}
	spared := []share.Link{
		w.share(w.alice, 1, other.Asset),
		must(w, links.Revoke(as, w.share(w.alice, 1, other.Asset).ID)),
		w.share(w.alice, 400, other.Asset),
	}
	w.tick(25 * time.Hour)
	pre := map[id.ID]share.State{}
	seen := map[share.State]bool{}
	for _, l := range append(append([]share.Link{}, named...), spared...) {
		pre[l.ID] = w.state(l)
		seen[pre[l.ID]] = true
	}
	for _, s := range []share.State{share.Active, share.Expired, share.Revoked} {
		if !seen[s] {
			t.Fatalf("no link in state %v before the purge", s)
		}
	}
	w.purge(victim)
	for _, l := range named {
		to, err := share.DecideAssetPurged(pre[l.ID], true)
		if err != nil || to != share.Deleted || w.state(l) != to {
			t.Errorf("link naming the purged Asset, %v before: now %v, the cell says %v, %v", pre[l.ID], w.state(l), to, err)
		}
	}
	for _, l := range spared {
		to, err := share.DecideAssetPurged(pre[l.ID], false)
		if err != nil || to != pre[l.ID] || w.state(l) != to {
			t.Errorf("link not naming it, %v before: now %v, the cell says %v, %v", pre[l.ID], w.state(l), to, err)
		}
	}
}

// INV-07: every function, with the other owner's scope, the invalid scope,
// Everyone or System, finds nothing and changes nothing.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	l := w.share(w.alice, 1, a.Asset)
	days := 1
	before := w.snapshot()
	for _, sc := range []owner.Scope{owner.Of(w.bob), {}, owner.Everyone(), owner.System()} {
		if _, ok := sc.User(); !ok {
			// only a user makes a link: no other scope has an owner to give it
			if _, e := do(w, links.Create(sc, store.NewLink{TokenHash: []byte("zz"), TokenSeed: []byte("seed"), SourceKind: "album", AssetIDs: []id.ID{a.Asset}})); !errors.Is(e, share.ErrNotFound) {
				t.Errorf("%v create: %v", sc, e)
			}
		}
		denied := map[string]error{
			"get": func() error { _, e := look(w, links.Get(sc, l.ID)); return e }(),
			"patch": func() error {
				_, e := do(w, links.Patch(sc, l.ID, store.Settings{Title: str("x"), ExtendDays: &days}))
				return e
			}(),
			"revoke": func() error { _, e := do(w, links.Revoke(sc, l.ID)); return e }(),
			"delete": func() error { _, e := do(w, links.Delete(sc, l.ID)); return e }(),
		}
		for name, err := range denied {
			if !errors.Is(err, share.ErrNotFound) {
				t.Errorf("%v %s: %v", sc, name, err)
			}
		}
		if got := view(w, links.List(sc)); len(got) != 0 {
			t.Errorf("%v lists %d", sc, len(got))
		}
	}
	if w.snapshot() != before {
		t.Error("a call with another scope changed the catalog")
	}
	if got := view(w, links.List(owner.Of(w.alice))); len(got) != 1 || got[0].ID != l.ID {
		t.Errorf("owner list: %+v", got)
	}
	// The token, not an owner, authorizes: owner A's token counts a view of A's
	// link through its grant and leaves owner B's link as it was.
	lb := w.share(w.bob, 1, w.photo(w.bob).Asset)
	bobBefore := view(w, links.Get(owner.Of(w.bob), lb.ID))
	g := w.grant(l)
	if g.Link().ID != l.ID || g.Link().Owner != w.alice {
		t.Errorf("grant of %v: %+v", l.ID, g.Link())
	}
	if v := must(w, links.RecordView(g)); v.ID != l.ID || v.ViewCount != 1 {
		t.Errorf("view through the grant: %+v", v)
	}
	if got := view(w, links.Get(owner.Of(w.bob), lb.ID)); got.ViewCount != bobBefore.ViewCount || !got.LastViewedAt.Equal(bobBefore.LastViewedAt) || !got.UpdatedAt.Equal(bobBefore.UpdatedAt) || got.Status != bobBefore.Status {
		t.Errorf("owner B's link changed: %+v -> %+v", bobBefore, got)
	}
}

// A zero Grant is refused before any statement, as a zero proof is.
func TestZeroGrantWritesNothing(t *testing.T) {
	w := newWorld(t)
	w.share(w.alice, 1, w.photo(w.alice).Asset)
	before := w.snapshot()
	if _, err := do(w, links.RecordView(store.Grant{})); !errors.Is(err, share.ErrNotFound) {
		t.Errorf("zero grant: %v", err)
	}
	if w.snapshot() != before {
		t.Error("a zero grant wrote")
	}
}

// A revoke again keeps the first revoked_at and moves updated_at; revoking an
// expired link sets revoked_at (QUESTIONS E256; amendment 443).
func TestRevokeKeepsTheFirstRevokedAt(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	l := w.share(w.alice, 1, w.photo(w.alice).Asset)
	first := must(w, links.Revoke(as, l.ID))
	w.tick(time.Hour)
	second := must(w, links.Revoke(as, l.ID))
	if !second.RevokedAt.Equal(first.RevokedAt) || !second.UpdatedAt.Equal(w.now) || !second.UpdatedAt.After(first.UpdatedAt) {
		t.Errorf("first %v/%v, second %v/%v", first.RevokedAt, first.UpdatedAt, second.RevokedAt, second.UpdatedAt)
	}
	e := w.share(w.alice, 1, w.photo(w.alice).Asset)
	w.tick(25 * time.Hour)
	if got := must(w, links.Revoke(as, e.ID)); got.RevokedAt.IsZero() || !got.RevokedAt.Equal(w.now) {
		t.Errorf("revoked expired link: %+v", got)
	}
}

func TestListIsNewestFirst(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	var ids []id.ID
	for i := 0; i < 3; i++ {
		ids = append(ids, w.share(w.alice, 1, a.Asset).ID)
		w.tick(time.Second)
	}
	got := view(w, links.List(owner.Of(w.alice)))
	if len(got) != 3 || got[0].ID != ids[2] || got[2].ID != ids[0] {
		t.Errorf("order: %+v", got)
	}
}

// Property: over any sequence of owner operations and clock steps on a few
// links, every change of a link's derived state is a step of the table from
// the state before: the event's own cell (or TTLElapses for the clock), never a
// state the cell does not name.
func TestRandomSequencesStayInTheTable(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	a := w.photo(w.alice)
	var ls []share.Link
	var gs []store.Grant
	for i := 0; i < 4; i++ {
		ls = append(ls, w.share(w.alice, 1+i, a.Asset))
		gs = append(gs, w.grant(ls[i]))
	}
	r := rand.New(rand.NewPCG(7, 99))
	for i := 0; i < 400; i++ {
		idx := r.IntN(len(ls))
		l, g := ls[idx], gs[idx]
		from := w.state(l)
		var ev share.Event
		var err error
		switch r.IntN(6) {
		case 0:
			ev = share.OnRevoke
			_, err = do(w, links.Revoke(as, l.ID))
		case 1:
			ev = share.OnDelete
			_, err = do(w, links.Delete(as, l.ID))
		case 2:
			ev = share.OnExtend
			d := r.IntN(5)
			_, err = do(w, links.Patch(as, l.ID, store.Settings{ExtendDays: &d}))
		case 3:
			ev = share.OnUpdateSettings
			_, err = do(w, links.Patch(as, l.ID, store.Settings{Title: str("t")}))
		case 4:
			ev = share.OnPublicAccess
			_, err = do(w, links.RecordView(g))
		default:
			ev = share.OnTTLElapses
			w.tick(time.Duration(r.IntN(60)) * time.Hour)
		}
		to := w.state(l)
		outs, _ := share.Table.Step(from, ev)
		named := false
		for _, o := range outs {
			named = named || o.State == to
		}
		if (ev == share.OnTTLElapses || err != nil) && from == to {
			named = true // the expiry did not pass, or the cell refused and nothing was written
		}
		if err != nil && from == to {
			if _, refusal := share.Table.Step(from, ev); refusal == nil {
				t.Fatalf("step %d: %v x %v failed (%v) but the cell takes it", i, from, ev, err)
			}
		}
		if !named {
			t.Fatalf("step %d: %v x %v -> %v (err %v) is not in the cell", i, from, ev, to, err)
		}
		if err != nil && !errors.Is(err, share.ErrNotFound) && !errors.Is(err, share.ErrNotDeletable) {
			t.Fatalf("step %d: %v", i, err)
		}
		if to == share.Deleted { // a deleted link stays deleted: replace it
			ls[idx] = w.share(w.alice, 1, a.Asset)
			gs[idx] = w.grant(ls[idx])
		}
	}
}

// Each setting a link is created with, and each one a patch writes, reads back
// in its own field through every read path (owned, token, list). The two flags
// differ and the description and source_ref differ, so a binding or a mapping
// that swaps a pair fails (DESIGN 6.2: a row maps to the model's types where
// the code did before; legacy queries/share_links.sql:1-13, 21-26).
func TestSettingsReadBackInTheirOwnFields(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice)
	as := owner.Of(w.alice)
	hash := []byte("settings-hash")
	type want struct {
		title, description, sourceRef string
		allow, originals              bool
	}
	check := func(stage string, link id.ID, x want) {
		t.Helper()
		got, err := look(w, links.Get(as, link))
		if err != nil {
			t.Fatalf("%s: get: %v", stage, err)
		}
		g, err := look(w, links.Resolve(hash, w.now))
		if err != nil {
			t.Fatalf("%s: resolve: %v", stage, err)
		}
		list := view(w, links.List(as))
		if len(list) != 1 {
			t.Fatalf("%s: list = %+v", stage, list)
		}
		for path, l := range map[string]share.Link{"owned": got, "token": g.Link(), "list": list[0]} {
			if l.Title != x.title || l.SourceKind != share.SourceAlbum ||
				l.Description == nil || *l.Description != x.description ||
				l.SourceRef == nil || *l.SourceRef != x.sourceRef ||
				l.AllowDownload != x.allow || l.IncludeOriginals != x.originals {
				t.Errorf("%s, %s: %+v, want %+v", stage, path, l, x)
			}
		}
	}
	l := must(w, links.Create(as, store.NewLink{
		TokenHash: hash, TokenSeed: []byte("seed"), Title: "Title", Description: str("desc"), SourceKind: share.SourceAlbum, SourceRef: str("ref"),
		AssetIDs: []id.ID{a.Asset}, AllowDownload: true, IncludeOriginals: false,
	}))
	created := want{title: "Title", description: "desc", sourceRef: "ref", allow: true, originals: false}
	if l.Title != created.title || l.Description == nil || *l.Description != created.description ||
		l.SourceRef == nil || *l.SourceRef != created.sourceRef || !l.AllowDownload || l.IncludeOriginals {
		t.Errorf("created: %+v", l)
	}
	check("created", l.ID, created)
	no, yes := false, true
	must(w, links.Patch(as, l.ID, store.Settings{AllowDownload: &no}))
	check("allow_download false", l.ID, want{title: "Title", description: "desc", sourceRef: "ref"})
	must(w, links.Patch(as, l.ID, store.Settings{IncludeOriginals: &yes}))
	check("include_originals true", l.ID, want{title: "Title", description: "desc", sourceRef: "ref", originals: true})
	must(w, links.Patch(as, l.ID, store.Settings{Description: str("other")}))
	check("description", l.ID, want{title: "Title", description: "other", sourceRef: "ref", originals: true})
	p := must(w, links.Patch(as, l.ID, store.Settings{Title: str("Renamed"), AllowDownload: &yes, IncludeOriginals: &no}))
	if p.Title != "Renamed" || !p.AllowDownload || p.IncludeOriginals {
		t.Errorf("patched: %+v", p)
	}
	check("title and both flags", l.ID, want{title: "Renamed", description: "other", sourceRef: "ref", allow: true})
}
