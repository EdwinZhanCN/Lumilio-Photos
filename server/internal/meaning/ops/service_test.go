package ops

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/store"
	peoplestore "lumilio.dev/server/internal/people/store"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var start = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// kit is Catalog over the test kit's catalog: the shipped statements.
type kit struct {
	t *testing.T
	d *catalogtest.DB
	// beforeJoin runs between placing pictures and writing them.
	beforeJoin func()
	// beforePublish runs between computing a map and writing it; its error is
	// Publish's.
	beforePublish func() error
	// beforeNames runs between naming a map and writing the names.
	beforeNames func()
}

func (k *kit) Due(wait.Deadline) ([]store.Due, error) {
	return catalogtest.Read(k.t, k.d, maps.Due())
}
func (k *kit) Space(wait.Deadline) (*search.Space, error) {
	return catalogtest.Read(k.t, k.d, embeddings.Default(search.EmbeddingSemantic))
}
func (k *kit) Head(_ wait.Deadline, user owner.UserID) (*meaning.Head, error) {
	return catalogtest.Read(k.t, k.d, maps.Head(user))
}
func (k *kit) Assets(_ wait.Deadline, user owner.UserID, space int64) ([]id.ID, error) {
	return catalogtest.Read(k.t, k.d, maps.Assets(user, space))
}
func (k *kit) Arrived(_ wait.Deadline, user owner.UserID, limit int) ([]id.ID, error) {
	return catalogtest.Read(k.t, k.d, maps.Arrived(user, limit))
}
func (k *kit) Vectors(_ wait.Deadline, space int64, assets []id.ID) ([]store.Vector, error) {
	return catalogtest.Read(k.t, k.d, maps.Vectors(space, assets))
}
func (k *kit) Points(_ wait.Deadline, user owner.UserID) ([]meaning.Placed, error) {
	return catalogtest.Read(k.t, k.d, maps.Points(user))
}
func (k *kit) Reread(_ wait.Deadline, user owner.UserID, space int64) (float64, error) {
	return catalogtest.Read(k.t, k.d, maps.Reread(user, space))
}
func (k *kit) Regions(_ wait.Deadline, user owner.UserID) ([]meaning.Area, error) {
	return catalogtest.Read(k.t, k.d, maps.Regions(user))
}
func (k *kit) Nearest(_ wait.Deadline, user owner.UserID, nq searchstore.NearestQuery) ([]search.Hit, error) {
	return catalogtest.Read(k.t, k.d, embeddings.Nearest(owner.Of(user), nq))
}
func (k *kit) Publish(_ wait.Deadline, user owner.UserID, c store.Computed) error {
	if k.beforePublish != nil {
		if err := k.beforePublish(); err != nil {
			return err
		}
	}
	_, err := catalogtest.Write(k.t, k.d, maps.Publish(user, c))
	return err
}
func (k *kit) Join(_ wait.Deadline, user owner.UserID, on meaning.Head, points []meaning.Placed, seen []id.ID) error {
	if k.beforeJoin != nil {
		k.beforeJoin()
	}
	_, err := catalogtest.Write(k.t, k.d, maps.Join(user, on, points, seen))
	return err
}
func (k *kit) Correct(_ wait.Deadline, user owner.UserID, region id.ID, c store.Correction) (meaning.Area, error) {
	return catalogtest.Write(k.t, k.d, maps.Correct(user, region, c))
}

func (k *kit) Divided(_ wait.Deadline, space int64) ([]store.Divided, error) {
	return catalogtest.Read(k.t, k.d, maps.Divided(space))
}
func (k *kit) Subjects(_ wait.Deadline, user owner.UserID) (store.Subjects, error) {
	return catalogtest.Read(k.t, k.d, maps.Subjects(user))
}
func (k *kit) Counted(_ wait.Deadline, user owner.UserID, kind meaning.Kind) ([]meaning.Counted, error) {
	return catalogtest.Read(k.t, k.d, maps.Counted(user, kind))
}
func (k *kit) SaveNames(_ wait.Deadline, user owner.UserID, n store.Naming) error {
	if k.beforeNames != nil {
		k.beforeNames()
	}
	_, err := catalogtest.Write(k.t, k.d, maps.SaveNames(user, n))
	return err
}
func (k *kit) Words(_ wait.Deadline, space int64) ([]store.Word, error) {
	return catalogtest.Read(k.t, k.d, maps.Words(space))
}
func (k *kit) SaveWords(_ wait.Deadline, space int64, learned []store.Word) error {
	_, err := catalogtest.Write(k.t, k.d, maps.SaveWords(space, learned))
	return err
}

type world struct {
	*kit
	clk        *clock.Fake
	svc        *Service
	alice, bob owner.UserID
	n          int
	vectors    map[id.ID][]float32
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{kit: &kit{t: t, d: catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema,
		receiptstore.Schema, searchstore.Schema, peoplestore.Schema, speciesstore.Schema, albumstore.Schema, placestore.Schema, store.Schema)}, clk: clock.NewFake(start), vectors: map[id.ID][]float32{}}
	w.d.SetNow(start)
	for i, name := range []string{"alice", "bob"} {
		r, err := catalogtest.Write(t, w.d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("h-" + name)}))
		if err != nil {
			t.Fatal(err)
		}
		*[]*owner.UserID{&w.alice, &w.bob}[i] = r.User.ID
	}
	loc, err := catalogtest.Write(t, w.d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	w.svc = New(Config{Catalog: w.kit, Clock: w.clk, IDs: &ids{next: 500_000}})
	return w
}

// ids are identifiers no other source of a test makes.
type ids struct{ next uint64 }

func (s *ids) New() id.ID { s.next++; return id.Nth(s.next) }

func (w *world) pass(d time.Duration) {
	w.clk.Advance(d)
	w.d.SetNow(w.clk.Now())
}

// vector is a picture of a subject: a direction of its own, with a little of
// the picture itself.
func vector(subject, picture int) []float32 {
	v := make([]float32, search.CanonicalDim)
	v[subject*7] = 1
	for i := 1; i <= 4; i++ {
		v[100+(picture*37*i)%600] += 0.12
	}
	return v
}

// add puts pictures of a subject in the library; read ones have a vector.
func (w *world) add(user owner.UserID, subject, n int, read bool) []assetstoretest.Inserted {
	w.t.Helper()
	out, err := catalogtest.Write(w.t, w.d, func(tx db.Tx) ([]assetstoretest.Inserted, error) {
		var out []assetstoretest.Inserted
		for range n {
			w.n++
			in, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: id.Nth(2000), Name: fmt.Sprintf("%d-%d.jpg", subject, w.n)})
			if err != nil {
				return nil, err
			}
			out = append(out, in)
			if read {
				w.vectors[in.Asset] = vector(subject, w.n)
				if err := embeddings.Put(tx, in.Asset, search.EmbeddingSemantic, "m", w.vectors[in.Asset], true); err != nil {
					return nil, err
				}
			}
		}
		return out, nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	if _, err := catalogtest.Write(w.t, w.d, func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(query, args...)
		return struct{}{}, err
	}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) look() {
	w.t.Helper()
	if err := w.svc.Look(wait.DeliveryProjection.Start(w.clk)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) shown(user owner.UserID) Map {
	w.t.Helper()
	m, err := Reads{}.Map(w.d.Reader(), wait.ReadSnapshot.Start(w.clk), user)
	if err != nil {
		w.t.Fatal(err)
	}
	return m
}

func (w *world) detail(a id.ID) (Detail, error) {
	return Reads{}.Detail(w.d.Reader(), wait.ReadSnapshot.Start(w.clk), w.alice, a)
}

func subjectOf(name string) (s int) { _, _ = fmt.Sscanf(name, "%d-", &s); return s }

func TestMapOfACollection(t *testing.T) {
	w := newWorld(t)
	if m := w.shown(w.alice); m.Head != nil || len(m.Points) != 0 {
		t.Fatalf("a map before anything was read: %+v", m.Head)
	}
	var all []assetstoretest.Inserted
	for subject := range 6 {
		all = append(all, w.add(w.alice, subject, 40, true)...)
	}
	w.add(w.bob, 1, 3, true)
	unread := w.add(w.alice, 9, 2, false)
	w.look()

	m := w.shown(w.alice)
	if m.Head == nil || m.Head.Revision != 1 || m.Head.Computed != 240 || len(m.Points) != 240 || len(m.Areas) < 5 {
		t.Fatalf("head %+v, %d points, %d areas", m.Head, len(m.Points), len(m.Areas))
	}
	if b := w.shown(w.bob); len(b.Points) != 3 || len(b.Areas) != 0 {
		t.Errorf("bob sees %d points in %d areas", len(b.Points), len(b.Areas))
	}
	u, err := Reads{}.Unread(w.d.Reader(), wait.ReadSnapshot.Start(w.clk), w.alice, 1)
	if err != nil || u.Total != 2 || len(u.Assets) != 1 {
		t.Errorf("unread %+v, %v", u, err)
	}
	// Nothing is due: the next look changes nothing.
	w.pass(time.Hour)
	w.look()
	if again := w.shown(w.alice); !slices.Equal(again.Points, m.Points) || again.Head.Revision != 1 {
		t.Error("a look with nothing new changed the map")
	}

	// A region holds its points and those of the regions inside it.
	for _, a := range m.Areas {
		inside := map[id.ID]bool{a.ID: true}
		for _, b := range m.Areas { // parents come first
			inside[b.ID] = inside[b.ID] || inside[b.Parent]
		}
		var want []id.ID
		for _, p := range m.Points {
			if inside[p.Region] {
				want = append(want, p.Asset)
			}
		}
		slices.SortFunc(want, func(x, y id.ID) int { return strings.Compare(x.String(), y.String()) })
		for sc, want := range map[owner.Scope][]id.ID{owner.Of(w.alice): want, owner.Everyone(): want, owner.Of(w.bob): {}, {}: {}} {
			got, err := catalogtest.Read(t, w.d, maps.RegionAssets(sc, a.ID.String()))
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("region at level %d for %v: %d assets, want %d, %v", a.Level, sc, len(got), len(want), err)
			}
		}
	}

	// A file that is not the face of its media item any more is in no region.
	region := m.Areas[0].ID.String()
	before, _ := catalogtest.Read(t, w.d, maps.RegionAssets(owner.Of(w.alice), region))
	face := func(shown bool) {
		if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (struct{}, error) {
			to := any(nil)
			if shown {
				to = before[0].String()
			}
			_, err := tx.Exec(`UPDATE media_items SET primary_asset_id = ?1 WHERE media_item_id =
				(SELECT media_item_id FROM media_item_assets WHERE asset_id = ?2)`, to, before[0].String())
			return struct{}{}, err
		}); err != nil {
			t.Fatal(err)
		}
	}
	face(false)
	if got, err := catalogtest.Read(t, w.d, maps.RegionAssets(owner.Of(w.alice), region)); err != nil || !slices.Equal(got, before[1:]) {
		t.Errorf("%d assets without the file, want %d, %v", len(got), len(before)-1, err)
	}
	face(true)

	// A picture sits beside pictures of its subject.
	d, err := w.detail(all[0].Asset)
	if err != nil || d.Region.IsZero() || len(d.Beside) != Neighbours {
		t.Fatalf("detail %+v, %v", d, err)
	}
	for _, n := range d.Beside {
		if subjectOf(n.Name) != 0 || n.Asset == all[0].Asset {
			t.Errorf("beside %s: %s", d.Name, n.Name)
		}
	}
	around, err := catalogtest.Read(t, w.d, maps.Around(w.alice, all[0].Asset))
	if n := len(around); err != nil || n == 0 || !around[0].Parent.IsZero() || around[n-1].ID != d.Region || n > 1 && around[n-1].Parent != around[n-2].ID {
		t.Errorf("the regions around it: %+v, %v", around, err)
	}
	if _, err := catalogtest.Read(t, w.d, maps.Around(w.bob, all[0].Asset)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the regions around another's asset: %v", err)
	}
	if around, err := catalogtest.Read(t, w.d, maps.Around(w.alice, unread[0].Asset)); err != nil || around != nil {
		t.Errorf("the regions around an asset not on the map: %+v, %v", around, err)
	}
	if d, err := w.detail(unread[0].Asset); err != nil || d.Beside != nil || !d.Region.IsZero() {
		t.Errorf("an unread picture: %+v, %v", d, err)
	}

	// A trashed picture leaves the map, and the map's revision stays.
	if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (assetstore.TrashOutcome, error) { return assetstoretest.Trash(tx, all[0]) }); err != nil {
		t.Fatal(err)
	}
	if m := w.shown(w.alice); len(m.Points) != 239 || m.Head.Revision != 1 {
		t.Errorf("%d points after one went", len(m.Points))
	}
	if _, err := w.detail(all[0].Asset); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a trashed picture: %v", err)
	}
}

// What is read between two computations joins the map: the rest holds still, and
// a client that holds the map reads just the new ones.
func TestPicturesJoin(t *testing.T) {
	w := newWorld(t)
	for subject := range 6 {
		w.add(w.alice, subject, 40, true)
	}
	w.look()
	before := w.shown(w.alice)
	w.pass(time.Hour)
	fresh := w.add(w.alice, 2, 3, true)
	w.look()
	after := w.shown(w.alice)
	if after.Head.Revision != 1 || after.Head.LastSeq != 3 || len(after.Points) != 243 || !slices.Equal(after.Points[:240], before.Points) {
		t.Fatalf("head %+v, %d points", after.Head, len(after.Points))
	}
	dl := wait.ReadSnapshot.Start(w.clk)
	got, err := Reads{}.Arrivals(w.d.Reader(), dl, w.alice, 1, 1)
	if err != nil || len(got.Points) != 2 || got.Points[0].Seq != 2 {
		t.Fatalf("arrivals after 1: %+v, %v", got, err)
	}
	home := map[id.ID]meaning.Placed{}
	for _, p := range before.Points {
		home[p.Asset] = p
	}
	for _, p := range after.Points[240:] {
		if !slices.ContainsFunc(fresh, func(in assetstoretest.Inserted) bool { return in.Asset == p.Asset }) {
			t.Fatalf("%v joined", p.Asset)
		}
		d, err := w.detail(p.Asset)
		if err != nil {
			t.Fatal(err)
		}
		near := math.Inf(1)
		for _, n := range d.Beside {
			if h, old := home[n.Asset]; old {
				near = min(near, math.Hypot(h.At.X-p.At.X, h.At.Y-p.At.Y))
			}
		}
		if near > 0.2 || p.Region.IsZero() {
			t.Errorf("joined %.2f from its nearest neighbour, in %v", near, p.Region)
		}
	}
	// Another revision than the one on hand: nothing to add.
	if got, err := (Reads{}).Arrivals(w.d.Reader(), dl, w.alice, 7, 0); err != nil || len(got.Points) != 0 || got.Head.Revision != 1 {
		t.Errorf("arrivals of another revision: %+v, %v", got, err)
	}
	// Reading a picture again leaves it where it is, and tells it again.
	if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (struct{}, error) {
		return struct{}{}, embeddings.Put(tx, fresh[0].Asset, search.EmbeddingSemantic, "m", vector(5, 1), true)
	}); err != nil {
		t.Fatal(err)
	}
	w.look()
	again := w.shown(w.alice)
	i := slices.IndexFunc(after.Points, func(p meaning.Placed) bool { return p.Asset == fresh[0].Asset })
	j := slices.IndexFunc(again.Points, func(p meaning.Placed) bool { return p.Asset == fresh[0].Asset })
	if j != len(again.Points)-1 || again.Points[j].At != after.Points[i].At || again.Points[j].Seq != 4 || again.Head.LastSeq != 4 {
		t.Errorf("a picture read again: %+v, was %+v", again.Points[j], after.Points[i])
	}
	if due, err := w.Due(dl); err != nil || len(due) != 0 {
		t.Errorf("still due: %v, %v", due, err)
	}
}

// A grown collection is computed again: the person's corrections stay with
// their regions.
func TestCorrectionsFollowTheirRegion(t *testing.T) {
	w := newWorld(t)
	for subject := range 6 {
		w.add(w.alice, subject, 40, true)
	}
	w.look()
	first := w.shown(w.alice)
	dl := wait.WriteForeground.Start(w.clk)
	named, hidden, empty, yes := first.Areas[0], first.Areas[1], "", true
	name := "Our mountains"
	if a, err := w.svc.Correct(dl, w.alice, named.ID, store.Correction{Name: &name}); err != nil || a.Custom != name || a.Hidden {
		t.Fatalf("renamed %+v, %v", a, err)
	}
	if a, err := w.svc.Correct(dl, w.alice, hidden.ID, store.Correction{Hidden: &yes}); err != nil || a.Custom != "" || !a.Hidden {
		t.Fatalf("hidden %+v, %v", a, err)
	}
	if _, err := w.svc.Correct(dl, w.bob, named.ID, store.Correction{Name: &empty}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("bob corrected alice's region: %v", err)
	}
	w.pass(time.Hour)
	for subject := range 6 {
		w.add(w.alice, subject, 6, true)
	}
	w.look()
	second := w.shown(w.alice)
	if second.Head.Revision != 2 || second.Head.LastSeq != 0 || len(second.Points) != 276 {
		t.Fatalf("head %+v, %d points", second.Head, len(second.Points))
	}
	kept := 0
	for _, a := range second.Areas {
		switch a.ID {
		case named.ID:
			if a.Custom != name {
				t.Errorf("the named region is %+v", a)
			}
			kept++
		case hidden.ID:
			if !a.Hidden {
				t.Errorf("the hidden region is %+v", a)
			}
			kept++
		}
	}
	if kept != 2 {
		t.Errorf("%d of the two corrected regions are there", kept)
	}
	// A name taken away gives the region its own again.
	if a, err := w.svc.Correct(dl, w.alice, named.ID, store.Correction{Name: &empty}); err != nil || a.Custom != "" {
		t.Errorf("name taken away: %+v, %v", a, err)
	}
}

// A map that is computed while pictures are being placed on it refuses them;
// the next look places them on the new one.
func TestJoinOnAMapComputedMeanwhile(t *testing.T) {
	w := newWorld(t)
	w.add(w.alice, 1, 40, true)
	w.look()
	w.pass(time.Hour)
	w.add(w.alice, 1, 1, true)
	w.beforeJoin = func() { w.exec(`UPDATE meaning_maps SET revision = revision + 1`) }
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 40 {
		t.Fatalf("%d points", len(m.Points))
	}
	w.beforeJoin = nil
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 41 || m.Head.LastSeq != 1 {
		t.Errorf("%d points, head %+v", len(m.Points), m.Head)
	}
}

// A batch whose pictures are nearest one another joins where its subject is,
// each in a place of its own.
func TestBurstJoins(t *testing.T) {
	w := newWorld(t)
	for subject := range 6 {
		w.add(w.alice, subject, 250, true)
	}
	w.look()
	before := w.shown(w.alice)
	w.pass(time.Hour)
	fresh := map[id.ID]bool{}
	out, err := catalogtest.Write(t, w.d, func(tx db.Tx) ([]id.ID, error) {
		var out []id.ID
		for n := range 100 {
			in, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: id.Nth(2000), Name: fmt.Sprintf("burst-%d.jpg", n)})
			if err != nil {
				return nil, err
			}
			v := vector(2, 3)
			v[700] = 0.3 + float32(n)*1e-4
			out = append(out, in.Asset)
			if err := embeddings.Put(tx, in.Asset, search.EmbeddingSemantic, "m", v, true); err != nil {
				return nil, err
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range out {
		fresh[a] = true
	}
	w.look()
	after := w.shown(w.alice)
	if after.Head.Revision != 1 || len(after.Points) != 1600 {
		t.Fatalf("head %+v, %d points", after.Head, len(after.Points))
	}
	var home []meaning.Placed
	for _, p := range before.Points {
		if d, err := w.detail(p.Asset); err != nil {
			t.Fatal(err)
		} else if subjectOf(d.Name) == 2 {
			home = append(home, p)
		}
	}
	// A hundred places of this map cover a disc of about a tenth of its side.
	taken, total := map[meaning.Point]bool{}, 0.0
	for _, p := range after.Points {
		if !fresh[p.Asset] {
			continue
		}
		near := math.Inf(1)
		for _, h := range home {
			near = min(near, math.Hypot(h.At.X-p.At.X, h.At.Y-p.At.Y))
		}
		if p.Region.IsZero() || taken[p.At] || near > 0.25 {
			t.Fatalf("one of the burst is at %v in %v, %.2f from its subject (taken: %v)", p.At, p.Region, near, taken[p.At])
		}
		taken[p.At] = true
		total += near
	}
	if mean := total / 100; mean > 0.08 {
		t.Errorf("the burst is %.2f from its subject on average", mean)
	}
}

// A picture out of the trash is told to a client that read the map without it.
func TestRestoredPictureArrives(t *testing.T) {
	w := newWorld(t)
	in := w.add(w.alice, 1, 20, true)[0]
	w.look()
	trash := func(state string) {
		w.exec(`UPDATE assets SET lifecycle_state = ?2 WHERE asset_id = ?1`, in.Asset.String(), state)
	}
	trash("trashed")
	if m := w.shown(w.alice); len(m.Points) != 19 || m.Head.LastSeq != 0 {
		t.Fatalf("%d points, head %+v", len(m.Points), m.Head)
	}
	trash("active")
	w.look()
	got, err := Reads{}.Arrivals(w.d.Reader(), wait.ReadSnapshot.Start(w.clk), w.alice, 1, 0)
	if err != nil || len(got.Points) != 1 || got.Points[0].Asset != in.Asset {
		t.Errorf("arrivals %+v, %v", got, err)
	}
}

// What is in the trash makes no region.
func TestTrashedPicturesShapeNothing(t *testing.T) {
	w := newWorld(t)
	for subject := range 6 {
		for i, in := range w.add(w.alice, subject, 40, true) {
			if i >= 4 {
				w.exec(`UPDATE assets SET lifecycle_state = 'trashed' WHERE asset_id = ?1`, in.Asset.String())
			}
		}
	}
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 24 || len(m.Areas) != 0 || m.Head.Computed != 24 {
		t.Errorf("%d points in %d areas, head %+v", len(m.Points), len(m.Areas), m.Head)
	}
}

func (w *world) readAgain(model string, in ...assetstoretest.Inserted) {
	w.t.Helper()
	if _, err := catalogtest.Write(w.t, w.d, func(tx db.Tx) (struct{}, error) {
		for _, a := range in {
			if err := embeddings.Put(tx, a.Asset, search.EmbeddingSemantic, model, w.vectors[a.Asset], true); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

// A reset semantic index takes the pictures off the map until they are read
// again. They come back where they were; the map is computed from the new
// vectors once nearly all are read, and the person's corrections are still on it.
func TestResetIndex(t *testing.T) {
	w := newWorld(t)
	var all []assetstoretest.Inserted
	for subject := range 6 {
		all = append(all, w.add(w.alice, subject, 40, true)...)
	}
	w.look()
	before := w.shown(w.alice)
	name, dl := "Our mountains", wait.WriteForeground.Start(w.clk)
	if _, err := w.svc.Correct(dl, w.alice, before.Areas[0].ID, store.Correction{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (struct{}, error) { return struct{}{}, embeddings.Reset(tx) }); err != nil {
		t.Fatal(err)
	}
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 0 {
		t.Errorf("%d points without a vector", len(m.Points))
	}
	w.readAgain("another", all[:30]...)
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 30 || m.Head.Revision != 1 {
		t.Errorf("%d points, head %+v", len(m.Points), m.Head)
	}
	w.pass(time.Minute)
	w.readAgain("another", all[30:230]...)
	w.look()
	m := w.shown(w.alice)
	if len(m.Points) != 230 || m.Head.Revision != 2 {
		t.Errorf("%d points, head %+v", len(m.Points), m.Head)
	}
	if !slices.ContainsFunc(m.Areas, func(a meaning.Area) bool { return a.ID == before.Areas[0].ID && a.Custom == name }) {
		t.Error("the region's name is gone")
	}
}

// When the rest is not read, the map is computed from what there is.
func TestResetIndexPartlyReadAgain(t *testing.T) {
	w := newWorld(t)
	in := w.add(w.alice, 1, 20, true)
	w.look()
	if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (struct{}, error) { return struct{}{}, embeddings.Reset(tx) }); err != nil {
		t.Fatal(err)
	}
	w.readAgain("another", in[:5]...)
	w.look()
	w.pass(59 * time.Minute)
	w.look()
	if m := w.shown(w.alice); m.Head.Revision != 1 {
		t.Errorf("head %+v before the reading came to rest", m.Head)
	}
	w.pass(time.Minute)
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 5 || m.Head.Revision != 2 {
		t.Errorf("%d points, head %+v", len(m.Points), m.Head)
	}
}

// A correction made while a map is computed is not lost: that map is thrown
// away, and the next one follows the corrected region.
func TestCorrectionWhileComputing(t *testing.T) {
	w := newWorld(t)
	for subject := range 6 {
		w.add(w.alice, subject, 40, true)
	}
	w.look()
	first := w.shown(w.alice).Areas[0].ID
	w.pass(time.Hour)
	w.add(w.alice, 1, 30, true)
	name := "Our mountains"
	w.beforePublish = func() error {
		_, err := w.svc.Correct(wait.WriteForeground.Start(w.clk), w.alice, first, store.Correction{Name: &name})
		return err
	}
	w.look()
	if m := w.shown(w.alice); m.Head.Revision != 1 {
		t.Fatalf("head %+v: published over a correction", m.Head)
	}
	w.beforePublish = nil
	w.look()
	m := w.shown(w.alice)
	if m.Head.Revision != 2 || !slices.ContainsFunc(m.Areas, func(a meaning.Area) bool { return a.ID == first && a.Custom == name }) {
		t.Errorf("head %+v, areas %+v", m.Head, m.Areas)
	}
}

// A step that fails is tried again later and later, and at once when it
// succeeded since.
func TestFailedStepWaits(t *testing.T) {
	w := newWorld(t)
	w.add(w.alice, 1, 5, true)
	tries, broken := 0, errors.New("disk full")
	w.beforePublish = func() error { tries++; return broken }
	for range 1440 {
		_ = w.svc.Look(wait.DeliveryProjection.Start(w.clk))
		w.pass(Interval)
	}
	// In two hours: at 0, 5, 15, 35, 75 seconds and so on, doubling.
	if tries != 11 {
		t.Errorf("%d tries in two hours", tries)
	}
	w.beforePublish = nil
	w.pass(maxRetry)
	w.look()
	if m := w.shown(w.alice); len(m.Points) != 5 {
		t.Errorf("%d points", len(m.Points))
	}
}

// A video is where the mean of its frames puts it, once.
func TestVideo(t *testing.T) {
	w := newWorld(t)
	w.add(w.alice, 1, 10, true)
	in, err := catalogtest.Write(t, w.d, func(tx db.Tx) (assetstoretest.Inserted, error) {
		in, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: id.Nth(2000), Name: "v.mp4", Type: asset.Video})
		if err != nil {
			return in, err
		}
		return in, embeddings.PutFrames(tx, in.Asset, "m", []search.Frame{{TsMs: 0, Vector: vector(1, 50)}, {TsMs: 1000, Vector: vector(1, 51)}})
	})
	if err != nil {
		t.Fatal(err)
	}
	w.look()
	n := 0
	for _, p := range w.shown(w.alice).Points {
		if p.Asset == in.Asset {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the video is on the map %d times", n)
	}
	d, err := w.detail(in.Asset)
	if err != nil || len(d.Beside) != Neighbours {
		t.Errorf("detail %+v, %v", d, err)
	}
}

// Videos of many frames do not crowd out the pictures a picture sits beside.
func TestNeighboursBesideVideos(t *testing.T) {
	w := newWorld(t)
	in := w.add(w.alice, 1, 10, true)[0]
	if _, err := catalogtest.Write(t, w.d, func(tx db.Tx) (struct{}, error) {
		for n := range 2 {
			v, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: id.Nth(2000), Name: fmt.Sprintf("v%d.mp4", n), Type: asset.Video})
			if err != nil {
				return struct{}{}, err
			}
			frames := make([]search.Frame, 32)
			for i := range frames {
				frames[i] = search.Frame{TsMs: int32(i) * 1000, Vector: w.vectors[in.Asset]}
			}
			if err := embeddings.PutFrames(tx, v.Asset, "m", frames); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	w.look()
	if d, err := w.detail(in.Asset); err != nil || len(d.Beside) != Neighbours {
		t.Errorf("detail %+v, %v", d, err)
	}
}

// The loop looks at its start, then every Interval, and ends with the stop.
func TestRun(t *testing.T) {
	w := newWorld(t)
	w.add(w.alice, 1, 5, true)
	stop := wait.NewStop(w.clk)
	done := make(chan struct{})
	go func() { defer close(done); w.svc.Run(stop.Deadline()) }()
	w.clk.BlockUntil(1)
	if m := w.shown(w.alice); len(m.Points) != 5 {
		t.Errorf("%d points after the first look", len(m.Points))
	}
	stop.Cancel()
	<-done
}

// What was found in a picture is told with it.
func TestDetailOfFindings(t *testing.T) {
	w := newWorld(t)
	in := w.add(w.alice, 1, 1, true)[0]
	if _, err := catalogtest.Write(t, w.d, searchstore.OCRResults{}.ApplyWrite(in.Asset, "ocr", 1, []search.OCRItem{
		{Text: "Opening\n hours", Confidence: 0.9, Box: db.JSON(`[]`)}, {Text: "9 to 5", Confidence: 0.9, Box: db.JSON(`[]`)},
	})); err != nil {
		t.Fatal(err)
	}
	w.exec(`INSERT INTO species_predictions (asset_id, label, score, created_at) VALUES (?1, 'Pica pica', 0.9, 1), (?1, 'Corvus', 0.2, 1)`, in.Asset.String())
	d, err := w.detail(in.Asset)
	if err != nil || d.Text != "Opening hours 9 to 5" || !slices.Equal(d.Species, []string{"Pica pica"}) || d.Faces != 0 {
		t.Errorf("found %+v, %v", d, err)
	}
}
