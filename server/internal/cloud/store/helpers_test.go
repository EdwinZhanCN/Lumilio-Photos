package store_test

import (
	"errors"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	creds = store.Credentials{}
	runs  = store.ImportRuns{}
	binds = store.Bindings{}
	curs  = store.Cursors{}
	files = store.SyncFiles{}
)

// world is a catalog with two users and four Repositories.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	admin      owner.UserID // an administrator's own user; its scope is Everyone
	repos      [4]id.ID
	r1, r2     id.ID
	next       uint64
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, next: 5000, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)}
	d.SetNow(w.now)
	reg := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob, w.admin = reg("alice"), reg("bob"), reg("root")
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
	for i := range w.repos {
		path := "/data/r" + string(rune('1'+i))
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(uint64(2001 + i)), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		w.repos[i] = r.ID
	}
	w.r1, w.r2 = w.repos[0], w.repos[1]
	return w
}

// tick moves the transaction clock on, so a write shows in updated_at.
func (w *world) tick() time.Time {
	w.now = w.now.Add(time.Minute)
	w.d.SetNow(w.now)
	return w.now
}

func (w *world) nid() id.ID { w.next++; return id.Nth(w.next) }

func (w *world) write(f func(tx db.Tx) error) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
	return err
}

func (w *world) must(f func(tx db.Tx) error) {
	w.t.Helper()
	if err := w.write(f); err != nil {
		w.t.Fatalf("write: %v", err)
	}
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

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

// credential makes a connected credential of user with a distinct identity.
func (w *world) credential(user owner.UserID, name string) cloud.Credential {
	w.t.Helper()
	return w.credentialIn(user, name, cloud.CredConnected)
}

func (w *world) credentialIn(user owner.UserID, name string, state cloud.CredentialState) cloud.Credential {
	w.t.Helper()
	res := must(w, creds.Create(owner.Of(user), user, store.NewCredential{
		ID: w.nid(), Provider: "icloud", DisplayName: name, IdentityHash: "hash-" + name, MaskedIdentity: name + "@x",
		Auth: store.AuthResult{Status: cloud.CredConnected, PublicConfig: map[string]string{"domain": "com"}, Secret: []byte("sealed-" + name), ArtifactDir: "/state/cloud/" + name},
	}))
	c := res.Credential
	switch state {
	case cloud.CredConnected:
	case cloud.CredPendingChallenge:
		c = must(w, creds.ReconnectPassword(owner.Of(user), c.ID, store.AuthResult{Status: cloud.CredPendingChallenge}))
	case cloud.CredDisabled:
		c = must(w, creds.Disconnect(owner.Of(user), c.ID))
	case cloud.CredError:
		c = must(w, creds.Verify(owner.Of(user), c.ID, true, nil))
	case cloud.CredRemoved:
		c = must(w, creds.Remove(owner.Of(user), c.ID)).Credential
	case cloud.CredAbsent:
		w.t.Fatal("no credential is absent")
	}
	if c.Status != state {
		w.t.Fatalf("credential in %s, wanted %s", c.Status, state)
	}
	return c
}

func (w *world) bind(user owner.UserID, repo id.ID, c cloud.Credential, scope map[string]string) cloud.Binding {
	w.t.Helper()
	return must(w, binds.Bind(owner.Of(user), store.BindRequest{Repository: repo, Credential: c.ID, RemoteScope: scope}))
}

func (w *world) start(user owner.UserID, repo id.ID, c cloud.Credential) cloud.ImportRun {
	w.t.Helper()
	return must(w, runs.Start(owner.Of(user), store.StartRequest{Repository: repo, Credential: c.ID, Run: w.nid()}))
}

// runIn makes a run of a fresh credential on repo in the given state.
func (w *world) runIn(user owner.UserID, repo id.ID, c cloud.Credential, state cloud.ImportRunState) cloud.ImportRun {
	w.t.Helper()
	if view(w, binds.Get(owner.System(), repo, c.ID)) == nil {
		w.bind(user, repo, c, nil)
	}
	run := w.start(user, repo, c)
	sc := owner.Of(user)
	switch state {
	case cloud.RunQueued:
	case cloud.RunRunning:
		run = must(w, runs.MarkStarted(owner.System(), run.ID))
	case cloud.RunCancelling:
		run = must(w, runs.BeginCancel(sc, run.ID))
	case cloud.RunCancelled:
		run = must(w, runs.FinalizeCancel(sc, run.ID))
	case cloud.RunCompleted, cloud.RunFailed, cloud.RunInterrupted:
		must(w, runs.MarkStarted(owner.System(), run.ID))
		f := map[cloud.ImportRunState]cloud.Finish{cloud.RunCompleted: cloud.FinishOK, cloud.RunFailed: cloud.FinishError, cloud.RunInterrupted: cloud.FinishCancelled}[state]
		msg := ""
		if f == cloud.FinishError {
			msg = "boom"
		}
		run = must(w, runs.Finish(owner.System(), run.ID, f, msg)).Run
	case cloud.RunAbsent:
		w.t.Fatal("no run is absent")
	}
	if run.Status != state {
		w.t.Fatalf("run in %s, wanted %s", run.Status, state)
	}
	return run
}

func (w *world) run(rid id.ID) cloud.ImportRun {
	w.t.Helper()
	return view(w, runs.Get(owner.Everyone(), rid))
}

func (w *world) credentialRow(cid id.ID) cloud.Credential {
	w.t.Helper()
	return view(w, creds.Get(owner.Everyone(), cid))
}

func (w *world) asset(user owner.UserID, repo id.ID, name string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	w.must(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: repo, Name: name})
		return err
	})
	return in
}

// purgeAsset trashes and then purges the only entry of an inserted Asset, the
// way the trash unit deletes permanently.
func (w *world) purgeAsset(in assetstoretest.Inserted) {
	w.t.Helper()
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
	w.must(func(tx db.Tx) error {
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return err
	})
}

func refusal(err error) bool { return errors.As(err, new(*table.Refusal)) }

func catalogRead[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

// wrap turns a read into a write, to run it through the one helper.
func wrap[T any](r db.Read[T]) db.Write[T] {
	return func(tx db.Tx) (T, error) { return r(tx) }
}

// actorOf is the user of a single-user scope.
func actorOf(sc owner.Scope) owner.UserID {
	u, _ := sc.User()
	return u
}
