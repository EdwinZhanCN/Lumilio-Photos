package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	stackstore "lumilio.dev/server/internal/stack/store"
)

// The detect column: a group, its members and its edges are what the pure
// detection found, and a second detection replaces the pending group.
func TestDetectStoresTheGroup(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	w.photo(w.alice, w.r1, "c.jpg", 500, hB)
	grp := g.Group
	if grp.Status != duplicate.Pending || grp.Method != duplicate.MethodPHash || grp.Owner != w.alice || grp.Repository != w.r1 ||
		grp.AssetCount != 2 || grp.TotalSize != 4000 || grp.Recommended != big.Asset || !grp.Keeper.IsZero() ||
		grp.DetectionVersion != "duplicates-v2" || !grp.DetectedAt.Equal(w.now) || grp.ResolvedAt != nil {
		t.Fatalf("group %+v", grp)
	}
	d := view(w, groups.Get(every, grp.ID))
	if len(d.Members) != 2 || d.Members[0] != (duplicate.Member{Asset: big.Asset, Role: duplicate.RoleKeeper, FileSize: 3000, Path: "a.jpg", Lifecycle: asset.LifecycleActive}) ||
		d.Members[1] != (duplicate.Member{Asset: small.Asset, Role: duplicate.RoleCandidate, FileSize: 1000, Path: "b.jpg", Lifecycle: asset.LifecycleActive}) {
		t.Fatalf("members %+v", d.Members)
	}
	if len(d.Edges) != 1 || d.Edges[0].Distance != 1 || d.Edges[0].Method != duplicate.MethodPHash || d.Edges[0].A.String() >= d.Edges[0].B.String() {
		t.Fatalf("edges %+v", d.Edges)
	}
	if len(g.Edges) != 0 {
		t.Errorf("a listed group carries edges: %+v", g.Edges)
	}

	// Detecting again replaces the pending group by a new one.
	w.detect(w.r1)
	p := w.pending()
	if len(p) != 1 || p[0].Group.ID == grp.ID {
		t.Fatalf("pending after re-detection: %+v", p)
	}
	if n := w.count(`SELECT COUNT(*) FROM duplicate_group_assets`); n != 2 {
		t.Errorf("%d member rows after a replacement", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM duplicate_group_edges`); n != 1 {
		t.Errorf("%d edge rows after a replacement", n)
	}
}

// Detection reads one Repository only; another Repository's pending groups
// and every resolved group stay.
func TestReplaceKeepsOtherRepositoriesAndResolvedGroups(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, w.r1, "a.jpg", 30, hA)
	w.photo(w.alice, w.r1, "b.jpg", 20, hA)
	w.photo(w.alice, w.r2, "c.jpg", 30, hB)
	w.photo(w.alice, w.r2, "d.jpg", 20, hB)
	w.detect(w.r1)
	w.detect(w.r2)
	if p := w.pending(); len(p) != 2 {
		t.Fatalf("%d pending groups", len(p))
	}
	first := view(w, groups.List(every, store.Query{Repository: w.r1, Status: duplicate.Pending, Limit: 10})).Groups[0].Group.ID
	must(w, groups.Dismiss(every, first))
	w.detect(w.r1)
	if got := view(w, groups.List(every, store.Query{Repository: w.r1, Limit: 10})); got.Total != 2 {
		t.Errorf("repository one has %d groups: its dismissed one and a new pending one", got.Total)
	}
	if got := view(w, groups.List(every, store.Query{Repository: w.r2, Limit: 10})); got.Total != 1 {
		t.Errorf("repository two has %d groups", got.Total)
	}
	// A detection with nothing found clears the pending groups of the Repository.
	must(w, groups.Replace(every, w.r2, nil))
	if got := view(w, groups.List(every, store.Query{Repository: w.r2, Limit: 10})); got.Total != 0 {
		t.Errorf("repository two still has %d groups", got.Total)
	}
	if _, err := do(w, groups.Replace(owner.Of(w.alice), w.r1, nil)); !errors.Is(err, store.ErrScope) {
		t.Errorf("a detection in one user's scope: %v", err)
	}
}

// Photos of two owners never form a group, and a photo of a stack is not
// grouped with its stack mates (the stack of a media item counts too).
func TestCandidatesRespectOwnersAndStacks(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, w.r1, "a.jpg", 30, hA)
	w.photo(w.bob, w.r1, "b.jpg", 20, hA)
	if got := w.detect(w.r1); got.Groups != 0 {
		t.Fatalf("a group of two owners: %+v", got)
	}

	c := w.photo(w.alice, w.r1, "c.jpg", 10, hB)
	d := w.photo(w.alice, w.r1, "d.jpg", 10, hB)
	if got := w.detect(w.r1); got.Groups != 1 {
		t.Fatalf("%+v", got)
	}
	must(w, stackstore.Stacks{}.CreateManual(owner.Of(w.alice), []id.ID{c.Asset, d.Asset}))
	if got := w.detect(w.r1); got.Groups != 0 {
		t.Fatalf("a group inside a stack: %+v", got)
	}
	scan := view(w, groups.Candidates(owner.Of(w.alice), w.r1))
	if len(scan.Candidates) != 3 || len(scan.StackOf) < 2 {
		t.Errorf("alice's candidates: %d, stacks %d", len(scan.Candidates), len(scan.StackOf))
	}
	if scan := view(w, groups.Candidates(owner.Scope{}, w.r1)); len(scan.Candidates) != 0 {
		t.Errorf("the invalid scope reads %d candidates", len(scan.Candidates))
	}
}

// An Asset that is trashed is no candidate; one without a hash is none either.
func TestCandidatesAreActivePhotosWithAHash(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg", 30, hA)
	w.photo(w.alice, w.r1, "b.jpg", 20, hA)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "nohash.jpg"})
		return err
	})
	if scan := view(w, groups.Candidates(every, w.r1)); len(scan.Candidates) != 2 {
		t.Fatalf("%d candidates", len(scan.Candidates))
	}
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, a); return err })
	if scan := view(w, groups.Candidates(every, w.r1)); len(scan.Candidates) != 1 {
		t.Fatalf("%d candidates after a trash", len(scan.Candidates))
	}
}

// INV-07 (TestOwnerScope): a user reads and resolves their own groups only; a foreign group is
// not found, in every operation.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	_, _, g := w.aPair()
	gid := g.Group.ID
	alice, bob := owner.Of(w.alice), owner.Of(w.bob)

	if _, err := read(w, groups.Get(bob, gid)); !errors.Is(err, duplicate.ErrNotFound) {
		t.Errorf("bob reads alice's group: %v", err)
	}
	if _, err := do(w, groups.Dismiss(bob, gid)); !errors.Is(err, duplicate.ErrNotFound) {
		t.Errorf("bob dismisses alice's group: %v", err)
	}
	// The scope's Absent (amendment 524): the first read finds no row, 404;
	// the write, which only a lost race reaches, finds none either, 409.
	if _, err := w.decide(bob, duplicate.MergeRequest{Group: gid, Keeper: g.Members[0].Asset}); !errors.Is(err, duplicate.ErrNotFound) ||
		!refusedFor(err, duplicate.Absent, "404") {
		t.Errorf("bob merges alice's group: %v", err)
	}
	if _, err := do(w, groups.Merge(bob, planOf(g, g.Members[0].Asset, duplicate.Policy{}))); !errors.Is(err, duplicate.ErrAlreadyResolved) ||
		!refusedFor(err, duplicate.Absent, "409") {
		t.Errorf("bob's merge write of alice's group: %v", err)
	}
	if page := view(w, groups.List(bob, store.Query{Limit: 10})); page.Total != 0 || len(page.Groups) != 0 {
		t.Errorf("bob lists %+v", page)
	}
	if s := view(w, groups.Summary(bob, id.ID{})); s != (duplicate.Summary{}) {
		t.Errorf("bob's summary %+v", s)
	}
	if page := view(w, groups.List(owner.Scope{}, store.Query{Limit: 10})); page.Total != 0 {
		t.Errorf("the invalid scope lists %+v", page)
	}
	view(w, groups.Get(alice, gid))
	view(w, groups.Get(every, gid))
	if got := view(w, groups.Members(bob, []duplicate.Detail{g})); len(got) != 0 {
		t.Errorf("bob reads the member assets of alice's group: %d", len(got))
	}
	if got := view(w, groups.Members(alice, []duplicate.Detail{g})); len(got) != 2 {
		t.Errorf("alice reads %d member assets", len(got))
	}
	if s := view(w, groups.Summary(alice, id.ID{})); s.PendingGroups != 1 || s.PendingAssets != 2 || s.RecoverableAssets != 1 || s.RecoverableBytes != 1000 || s.LastDetectedAt == nil {
		t.Errorf("alice's summary %+v", s)
	}
	if st := w.count(`SELECT COUNT(*) FROM duplicate_groups WHERE status = 'pending'`); st != 1 {
		t.Errorf("a refused command changed the group: %d pending", st)
	}

	// A group with no owner is the administrator's alone.
	w.run(func(tx db.Tx) error {
		_, err := tx.Exec(`UPDATE duplicate_groups SET owner_id = NULL`)
		return err
	})
	if _, err := read(w, groups.Get(alice, gid)); !errors.Is(err, duplicate.ErrNotFound) {
		t.Errorf("alice reads an ownerless group: %v", err)
	}
	view(w, groups.Get(every, gid))
}

// INV-07: a merge never reads or changes an Asset outside its scope, even one
// that a group lists.
func TestMergeRefusesAnAssetOutsideTheScope(t *testing.T) {
	w := newWorld(t)
	big, _, g := w.aPair()
	foreign := w.photo(w.bob, w.r1, "c.jpg", 500, hA^7)
	w.run(func(tx db.Tx) error {
		_, err := tx.Exec(`INSERT INTO duplicate_group_assets (group_id, asset_id) VALUES (?1, ?2)`, g.Group.ID.String(), foreign.Asset.String())
		return err
	})
	small := foreign
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, small); return err })
	g = view(w, groups.Get(every, g.Group.ID))
	if _, err := do(w, groups.Merge(owner.Of(w.alice), planOf(g, big.Asset, duplicate.Policy{}))); !errors.Is(err, duplicate.ErrMergeFailed) ||
		!refusedFor(err, duplicate.Pending, "write fails") {
		t.Errorf("a merge read a duplicate of another owner: %v", err)
	}
	if st := w.count(`SELECT COUNT(*) FROM duplicate_groups WHERE status = 'pending'`); st != 1 {
		t.Errorf("a refused merge changed the group")
	}
}

// The dismiss column, cell by cell.
func TestDismiss(t *testing.T) {
	w := newWorld(t)
	_, _, g := w.aPair()
	gid := g.Group.ID
	if _, err := do(w, groups.Dismiss(every, id.Nth(777))); !errors.Is(err, duplicate.ErrNotFound) || !duplicate.Refused(err) {
		t.Errorf("dismiss of an absent group: %v", err)
	}
	must(w, groups.Dismiss(owner.Of(w.alice), gid))
	got := view(w, groups.Get(every, gid)).Group
	if got.Status != duplicate.Dismissed || got.ResolvedAt == nil || !got.ResolvedAt.Equal(w.now) || !got.Keeper.IsZero() {
		t.Errorf("dismissed group %+v", got)
	}
	if _, err := do(w, groups.Dismiss(every, gid)); !errors.Is(err, duplicate.ErrAlreadyResolved) {
		t.Errorf("dismiss twice: %v", err)
	}
	if _, err := do(w, groups.Merge(every, planOf(g, g.Members[0].Asset, duplicate.Policy{}))); !errors.Is(err, duplicate.ErrAlreadyResolved) ||
		!refusedFor(err, duplicate.Dismissed, "409") {
		t.Errorf("merge of a dismissed group: %v", err)
	}
	if _, err := w.decide(every, duplicate.MergeRequest{Group: gid, Keeper: g.Members[0].Asset}); !refusedFor(err, duplicate.Dismissed, "409") {
		t.Errorf("first stage of a merge of a dismissed group: %v", err)
	}
	s := view(w, groups.Summary(every, id.ID{}))
	if s.DismissedGroups != 1 || s.PendingGroups != 0 || s.PendingAssets != 0 || s.RecoverableBytes != 0 || s.LastDetectedAt == nil {
		t.Errorf("summary %+v", s)
	}
	if one := view(w, groups.Summary(every, w.r2)); one != (duplicate.Summary{}) {
		t.Errorf("another Repository's summary %+v", one)
	}
	// The next detection allows a new pending group over the same assets; the
	// dismissed one stays.
	w.detect(w.r1)
	if page := view(w, groups.List(every, store.Query{Limit: 10})); page.Total != 2 {
		t.Errorf("%d groups after detecting again", page.Total)
	}
	dismissed := view(w, groups.List(every, store.Query{Status: duplicate.Dismissed, Limit: 10}))
	if dismissed.Total != 1 || dismissed.Groups[0].Group.ID != gid {
		t.Errorf("dismissed groups %+v", dismissed)
	}
}

// The list orders pending groups by detection and resolved ones by resolution,
// and pages them.
func TestListOrderAndPaging(t *testing.T) {
	w := newWorld(t)
	for i, name := range []string{"a", "b", "c"} {
		h := uint64(hB) << uint(i*3)
		w.photo(w.alice, w.r1, name+"1.jpg", 30, h)
		w.photo(w.alice, w.r1, name+"2.jpg", 20, h)
	}
	w.detect(w.r1)
	page := view(w, groups.List(every, store.Query{Status: duplicate.Pending, Limit: 2}))
	if page.Total != 3 || len(page.Groups) != 2 {
		t.Fatalf("page %d of %d", len(page.Groups), page.Total)
	}
	for i := 1; i < len(page.Groups); i++ {
		if page.Groups[i-1].Group.ID.String() < page.Groups[i].Group.ID.String() {
			t.Errorf("groups tied on time are not ordered by descending identifier")
		}
	}
	rest := view(w, groups.List(every, store.Query{Status: duplicate.Pending, Limit: 2, Offset: 2}))
	if len(rest.Groups) != 1 || rest.Total != 3 {
		t.Errorf("second page %d of %d", len(rest.Groups), rest.Total)
	}
	if page.Groups[0].Group.ID == rest.Groups[0].Group.ID || page.Groups[1].Group.ID == rest.Groups[0].Group.ID {
		t.Errorf("pages overlap")
	}
	for _, d := range page.Groups {
		if len(d.Members) != 2 {
			t.Errorf("group %s lists %d members", d.Group.ID, len(d.Members))
		}
	}
	// A later resolution is listed first among the resolved.
	ids := []id.ID{page.Groups[0].Group.ID, page.Groups[1].Group.ID}
	must(w, groups.Dismiss(every, ids[0]))
	w.d.SetNow(w.now.Add(time.Second))
	must(w, groups.Dismiss(every, ids[1]))
	done := view(w, groups.List(every, store.Query{Status: duplicate.Dismissed, Limit: 10})).Groups
	if len(done) != 2 || done[0].Group.ID != ids[1] || done[1].Group.ID != ids[0] {
		t.Errorf("resolved order %+v", done)
	}
}

// The merge: the keeper takes the duplicates' albums, tags, highest rating,
// likes and description by the policy, the roles are set, the group is merged.
func TestMerge(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	keeper, dup := big.Asset, small.Asset
	user := w.alice
	w.album(user, "kept", keeper)
	albumB := w.album(user, "only the duplicate's", dup)
	w.run(func(tx db.Tx) error {
		tag, err := assetstore.Tags{}.GetOrCreate(tx, "beach", "", false)
		if err != nil {
			return err
		}
		if err := (assetstore.Tags{}).AddIfMissing(tx, dup, tag.ID, 1, assetstore.SourceUser); err != nil {
			return err
		}
		five, one := int64(5), int64(1)
		if err := assets.SetRating(tx, dup, &five); err != nil {
			return err
		}
		if err := assets.SetRating(tx, keeper, &one); err != nil {
			return err
		}
		if err := assets.SetLiked(tx, dup, true); err != nil {
			return err
		}
		return assets.SetDescription(tx, dup, "a sunset")
	})

	plan := w.plan(owner.Of(user), duplicate.MergeRequest{Group: g.Group.ID, Keeper: keeper})
	if len(plan.Duplicates) != 1 || plan.Duplicates[0] != dup {
		t.Fatalf("plan %+v", plan)
	}
	// The trash's Delete of the duplicates comes between the two stages.
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, small); return err })
	got := must(w, groups.Merge(owner.Of(user), plan))
	if got.Keeper != keeper || got.Recovered != 1000 || len(got.Duplicates) != 1 {
		t.Fatalf("merged %+v", got)
	}

	d := view(w, groups.Get(every, g.Group.ID))
	if d.Group.Status != duplicate.Merged || d.Group.Keeper != keeper || d.Group.ResolvedAt == nil {
		t.Errorf("group %+v", d.Group)
	}
	roles := map[id.ID]duplicate.Role{}
	for _, m := range d.Members {
		roles[m.Asset] = m.Role
	}
	if roles[keeper] != duplicate.RoleKeeper || roles[dup] != duplicate.RoleDuplicate {
		t.Errorf("roles %v", roles)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE asset_id = ?1`, keeper.String()); n != 2 {
		t.Errorf("the keeper is in %d albums", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE asset_id = ?1 AND album_id = ?2`, keeper.String(), int64(albumB)); n != 1 {
		t.Error("the keeper did not join the duplicate's album")
	}
	if n := w.count(`SELECT COUNT(*) FROM asset_tags WHERE asset_id = ?1 AND source = 'user'`, keeper.String()); n != 1 {
		t.Errorf("the keeper has %d user tags", n)
	}
	a := view(w, db.Read[assetstore.Asset](func(q db.Query) (assetstore.Asset, error) { return assets.ByID(q, keeper) }))
	if a.Rating == nil || *a.Rating != 5 || !a.Liked || duplicate.DescriptionOf(a.SpecificMetadata) != "a sunset" {
		t.Errorf("the keeper's facts: rating %v liked %v specific %q", a.Rating, a.Liked, a.SpecificMetadata)
	}
	if _, err := do(w, groups.Merge(every, plan)); !errors.Is(err, duplicate.ErrAlreadyResolved) || !refusedFor(err, duplicate.Merged, "409") {
		t.Errorf("merge twice: %v", err)
	}
	if _, err := do(w, groups.Dismiss(every, g.Group.ID)); !errors.Is(err, duplicate.ErrAlreadyResolved) {
		t.Errorf("dismiss a merged group: %v", err)
	}
	s := view(w, groups.Summary(every, id.ID{}))
	if s.MergedGroups != 1 || s.PendingGroups != 0 {
		t.Errorf("summary %+v", s)
	}
}

// A policy that selects only some of the metadata merges only that.
func TestMergePolicySelects(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	w.run(func(tx db.Tx) error {
		five := int64(5)
		if err := assets.SetRating(tx, small.Asset, &five); err != nil {
			return err
		}
		return assets.SetLiked(tx, small.Asset, true)
	})
	w.album(w.alice, "dup's", small.Asset)
	must(w, groups.Merge(every, w.plan(every, duplicate.MergeRequest{Group: g.Group.ID, Keeper: big.Asset, Policy: duplicate.Policy{Liked: true}})))
	a := view(w, db.Read[assetstore.Asset](func(q db.Query) (assetstore.Asset, error) { return assets.ByID(q, big.Asset) }))
	if a.Rating != nil && *a.Rating != 0 || !a.Liked {
		t.Errorf("rating %v liked %v", a.Rating, a.Liked)
	}
	if n := w.count(`SELECT COUNT(*) FROM album_assets WHERE asset_id = ?1`, big.Asset.String()); n != 0 {
		t.Errorf("the keeper joined %d albums with the albums flag off", n)
	}
}

// The first stage over the stored facts: every refusal of the merge column
// before the Delete is its cell's, in the old order, and an inactive keeper is
// read as such.
func TestMergeFirstStage(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	gid := g.Group.ID
	for _, c := range []struct {
		name string
		req  duplicate.MergeRequest
		from duplicate.State
		has  string
	}{
		{"keeper outside", duplicate.MergeRequest{Group: gid, Keeper: id.Nth(99)}, duplicate.Pending, "keeper is not a member"},
		{"duplicate outside", duplicate.MergeRequest{Group: gid, Keeper: big.Asset, Duplicates: []id.ID{id.Nth(99)}}, duplicate.Pending, "named duplicate"},
		{"keeper its own", duplicate.MergeRequest{Group: gid, Keeper: big.Asset, Duplicates: []id.ID{big.Asset}}, duplicate.Pending, "named duplicate"},
		{"keeper as duplicates", duplicate.MergeRequest{Group: gid, Keeper: small.Asset, Duplicates: []id.ID{small.Asset}}, duplicate.Pending, "named duplicate"},
		{"unknown group", duplicate.MergeRequest{Group: id.Nth(5), Keeper: big.Asset}, duplicate.Absent, "404"},
	} {
		_, err := w.decide(every, c.req)
		if !refusedFor(err, c.from, c.has) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// A request without a keeper reads nothing: it is refused as the request
	// alone is, and is no cell's.
	f, err := catalogtest.Read(t, w.d, groups.MergeFacts(every, duplicate.MergeRequest{Group: gid}))
	if !errors.Is(err, duplicate.ErrKeeperInvalid) || f.Visible {
		t.Errorf("a request without a keeper read %+v: %v", f, err)
	}
	if r := new(table.Refusal); errors.As(err, &r) {
		t.Errorf("a request without a keeper is refused by a cell: %v", err)
	}
	f = view(w, groups.MergeFacts(every, duplicate.MergeRequest{Group: gid, Keeper: big.Asset}))
	if !f.Visible || f.Status != duplicate.Pending || !f.KeeperActive || len(f.Members) != 2 || f.Trash {
		t.Errorf("facts %+v", f)
	}
	// The keeper is trashed between the group and the merge.
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, big); return err })
	if f := view(w, groups.MergeFacts(every, duplicate.MergeRequest{Group: gid, Keeper: big.Asset})); f.KeeperActive {
		t.Error("a trashed keeper is active")
	}
	if _, err := w.decide(every, duplicate.MergeRequest{Group: gid, Keeper: big.Asset}); !refusedFor(err, duplicate.Pending, "not an active Asset") ||
		!errors.Is(err, duplicate.ErrKeeperInvalid) {
		t.Errorf("an inactive keeper: %v", err)
	}
	// The write onto a keeper trashed after the Delete: E90, the group left
	// pending.
	if _, err := do(w, groups.Merge(every, planOf(g, big.Asset, duplicate.Policy{}))); !errors.Is(err, duplicate.ErrMergeFailed) ||
		!refusedFor(err, duplicate.Pending, "write fails") {
		t.Errorf("a merge onto a trashed keeper: %v", err)
	}
	if st := w.count(`SELECT COUNT(*) FROM duplicate_groups WHERE status = 'pending'`); st != 1 {
		t.Errorf("a failed merge changed the group")
	}
}

// E89: a detection that replaces the group between the first stage and the
// write leaves the write no row; it is Absent x merge's second refusal (409),
// not the 404 of the first read, and nothing is merged onto the keeper.
func TestMergeOfAGroupADetectionReplaced(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	w.run(func(tx db.Tx) error {
		five := int64(5)
		return assets.SetRating(tx, small.Asset, &five)
	})
	plan := w.plan(owner.Of(w.alice), duplicate.MergeRequest{Group: g.Group.ID, Keeper: big.Asset})
	w.detect(w.r1)
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, small); return err })
	_, err := do(w, groups.Merge(owner.Of(w.alice), plan))
	if !errors.Is(err, duplicate.ErrAlreadyResolved) || errors.Is(err, duplicate.ErrNotFound) || !refusedFor(err, duplicate.Absent, "replaced") {
		t.Fatalf("merge of a replaced group: %v", err)
	}
	a := view(w, db.Read[assetstore.Asset](func(q db.Query) (assetstore.Asset, error) { return assets.ByID(q, big.Asset) }))
	if a.Rating != nil && *a.Rating == 5 {
		t.Error("the refused write took the duplicate's rating onto the keeper")
	}
}

// Members of a group that are not active (trashed by the merge's own first
// stage) are left out of the Assets read.
func TestMembersLeaveOutInactive(t *testing.T) {
	w := newWorld(t)
	big, small, g := w.aPair()
	if got := view(w, groups.Members(every, []duplicate.Detail{g})); len(got) != 2 {
		t.Fatalf("%d member assets", len(got))
	}
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, small); return err })
	got := view(w, groups.Members(every, []duplicate.Detail{g}))
	if _, ok := got[big.Asset]; len(got) != 1 || !ok {
		t.Errorf("member assets %v", got)
	}
}

// A purged Asset leaves its group as a member and an edge, and the group's
// keeper columns go to NULL (the declared actions of followers.tsv).
func TestPurgedAssetLeavesItsGroup(t *testing.T) {
	w := newWorld(t)
	big, _, g := w.aPair()
	w.run(func(tx db.Tx) error {
		if _, err := assetstoretest.Trash(tx, big); err != nil {
			return err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{big.Entry}})
		return err
	})
	d := view(w, groups.Get(every, g.Group.ID))
	if len(d.Members) != 1 || len(d.Edges) != 0 || !d.Group.Recommended.IsZero() {
		t.Errorf("group after a purge: %+v", d)
	}
}
