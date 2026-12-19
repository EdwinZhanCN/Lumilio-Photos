package store_test

import (
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/store"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	groups = store.Groups{}
	every  = owner.Everyone()
	assets = assetstore.Assets{}
)

// world is a catalog with two users and two Repositories and every schema the
// duplicate store reads or composes.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	r1, r2     id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, speciesstore.Schema, albumstore.Schema, eventstore.Schema, stackstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)}
	d.SetNow(w.now)
	reg := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = reg("alice"), reg("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	mk := func(n uint64, path string) id.ID {
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		return r.ID
	}
	w.r1, w.r2 = mk(2001, "/data/one"), mk(2002, "/data/two")
	return w
}

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func read[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func (w *world) run(f func(tx db.Tx) error) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

// hash gives a bit pattern the 0/1 vector the pipeline stores.
func hash(h uint64) []float32 {
	v := make([]float32, duplicate.HashBits)
	for i := range v {
		if h>>uint(i)&1 == 1 {
			v[i] = 1
		}
	}
	return v
}

// photo inserts a present photo of a user in a Repository with a file size and
// a stored perceptual hash.
func (w *world) photo(user owner.UserID, repo id.ID, name string, size int64, h uint64) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repo, Name: name, Type: asset.Photo, Size: size})
		if err != nil {
			return err
		}
		return searchstore.Embeddings{}.Put(tx, in.Asset, search.EmbeddingPHash, "dct-phash-v1", hash(h), true)
	})
	return in
}

// detect runs a detection of the Repository the way the operations do: the
// candidates, the pure detection, the replacement.
func (w *world) detect(repo id.ID) duplicate.Result {
	w.t.Helper()
	scan := view(w, groups.Candidates(every, repo))
	drafts := duplicate.Detect(scan.Candidates, scan.StackOf)
	must(w, groups.Replace(every, repo, drafts))
	return duplicate.Count(drafts)
}

// pending lists the pending groups of everyone.
func (w *world) pending() []duplicate.Detail {
	w.t.Helper()
	return view(w, groups.List(every, store.Query{Status: duplicate.Pending, Limit: 100})).Groups
}

const (
	hA = 0xF0F0F0F0F0F0F0F0
	hB = 0x0123456789ABCDEF
)

// aPair is two near photos of alice in Repository one: the bigger is the
// recommended keeper.
func (w *world) aPair() (big, small assetstoretest.Inserted, group duplicate.Detail) {
	w.t.Helper()
	big = w.photo(w.alice, w.r1, "a.jpg", 3000, hA)
	small = w.photo(w.alice, w.r1, "b.jpg", 1000, hA^1)
	if got := w.detect(w.r1); got.Groups != 1 || got.AssetsAffected != 2 {
		w.t.Fatalf("detection: %+v", got)
	}
	p := w.pending()
	if len(p) != 1 {
		w.t.Fatalf("%d pending groups", len(p))
	}
	return big, small, p[0]
}

func (w *world) album(user owner.UserID, name string, members ...id.ID) album.ID {
	w.t.Helper()
	s := must(w, albumstore.Albums{}.Create(owner.Of(user), album.NewAlbum{Name: name}))
	for i, m := range members {
		must(w, albumstore.Albums{}.Add(owner.Of(user), s.ID, m, int64(i+1)))
	}
	return s.ID
}

// decide is a merge's first stage as the operations run it: the facts read in
// the scope, a Delete registered, and the decision.
func (w *world) decide(sc owner.Scope, req duplicate.MergeRequest) (duplicate.MergePlan, error) {
	w.t.Helper()
	if err := duplicate.CheckRequest(req); err != nil {
		return duplicate.MergePlan{}, err
	}
	f := view(w, groups.MergeFacts(sc, req))
	f.Trash = true
	return duplicate.DecideMerge(f, req)
}

// plan is a merge's first stage that must admit the merge.
func (w *world) plan(sc owner.Scope, req duplicate.MergeRequest) duplicate.MergePlan {
	w.t.Helper()
	p, err := w.decide(sc, req)
	if err != nil {
		w.t.Fatalf("decide %+v: %v", req, err)
	}
	return p
}

// planOf is a plan as the first stage would have made it for the group, for a
// write whose first stage another scope or an earlier state would refuse: the
// keeper and every other member.
func planOf(g duplicate.Detail, keeper id.ID, policy duplicate.Policy) duplicate.MergePlan {
	p := duplicate.MergePlan{Group: g.Group.ID, Keeper: keeper, Policy: policy.OrDefault(), Members: g.Members}
	for _, m := range g.Members {
		if m.Asset != keeper {
			p.Duplicates = append(p.Duplicates, m.Asset)
		}
	}
	return p
}

// refusedFor reports the refusal of (from, merge) for reason's text.
func refusedFor(err error, from duplicate.State, has string) bool {
	reason, ok := duplicate.RefusedFor(err, from, duplicate.EvMerge)
	return ok && strings.Contains(reason, has)
}
