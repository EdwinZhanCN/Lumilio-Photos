package store_test

import (
	"errors"
	"math/rand/v2"
	"testing"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

func TestCreateInsertsAndUpdatesInPlace(t *testing.T) {
	w := newWorld(t)
	first := must(w, creds.Create(owner.Of(w.alice), w.alice, store.NewCredential{
		ID: id.Nth(1), Provider: "icloud", DisplayName: "Mine", IdentityHash: "h", MaskedIdentity: "a***@x",
		Auth: store.AuthResult{Status: cloud.CredPendingChallenge, PublicConfig: map[string]string{"domain": "com"}, Secret: []byte("s1"), ArtifactDir: "/dir"},
	}))
	c := first.Credential
	if !first.Created || c.ID != id.Nth(1) || c.Status != cloud.CredPendingChallenge || c.Owner != w.alice || c.DisplayName != "Mine" ||
		c.MaskedIdentity != "a***@x" || c.IdentityHash != "h" || string(c.Secret) != "s1" || c.ArtifactDir != "/dir" || c.PublicConfig["domain"] != "com" ||
		c.CreatedAt.IsZero() || !c.CreatedAt.Equal(c.UpdatedAt) {
		t.Fatalf("insert = %+v created %v", c, first.Created)
	}

	// The same identity by the same owner updates the row: its id, display
	// name and identity stay, a nil secret, nil public config and an empty
	// artifact directory leave what is stored.
	w.tick()
	second := must(w, creds.Create(owner.Of(w.alice), w.alice, store.NewCredential{
		ID: id.Nth(2), Provider: "icloud", DisplayName: "Other", IdentityHash: "h", MaskedIdentity: "zzz",
		Auth: store.AuthResult{Status: cloud.CredConnected},
	}))
	u := second.Credential
	if second.Created || u.ID != c.ID || u.DisplayName != "Mine" || u.MaskedIdentity != "a***@x" || u.Status != cloud.CredConnected ||
		string(u.Secret) != "s1" || u.ArtifactDir != "/dir" || u.PublicConfig["domain"] != "com" || !u.UpdatedAt.After(c.UpdatedAt) || !u.CreatedAt.Equal(c.CreatedAt) {
		t.Fatalf("update = %+v created %v", u, second.Created)
	}
	// A new secret, config and directory replace the stored ones.
	third := must(w, creds.Create(owner.Of(w.alice), w.alice, store.NewCredential{
		Provider: "icloud", IdentityHash: "h", Auth: store.AuthResult{Status: cloud.CredConnected, PublicConfig: map[string]string{"domain": "cn"}, Secret: []byte("s2"), ArtifactDir: "/dir2"},
	})).Credential
	if string(third.Secret) != "s2" || third.ArtifactDir != "/dir2" || third.PublicConfig["domain"] != "cn" {
		t.Fatalf("replace = %+v", third)
	}

	// Another owner's identity is refused; the same identity under another
	// provider is another credential.
	if _, err := do(w, creds.Create(owner.Of(w.bob), w.bob, store.NewCredential{Provider: "icloud", IdentityHash: "h", Auth: store.AuthResult{Status: cloud.CredConnected}})); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("another owner: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM cloud_credentials`); n != 1 {
		t.Errorf("credentials = %d", n)
	}
	other := must(w, creds.Create(owner.Of(w.bob), w.bob, store.NewCredential{ID: id.Nth(3), Provider: "other", IdentityHash: "h", Auth: store.AuthResult{Status: cloud.CredConnected}}))
	if !other.Created || other.Credential.Owner != w.bob {
		t.Errorf("same hash, other provider: %+v", other)
	}
	// An administrator updates anyone's credential and keeps its owner.
	adm := must(w, creds.Create(owner.Everyone(), w.admin, store.NewCredential{Provider: "icloud", IdentityHash: "h", Auth: store.AuthResult{Status: cloud.CredConnected}})).Credential
	if adm.Owner != w.alice {
		t.Errorf("owner after an administrator's update = %v", adm.Owner)
	}
}

// An administrator's scope is Everyone and carries no user id: a new identity
// is owned by the administrator as the actor, an existing one of another owner
// is updated in place and keeps its owner (sync_service.go:981-1025).
func TestAdministratorCreates(t *testing.T) {
	w := newWorld(t)
	ins := must(w, creds.Create(owner.Everyone(), w.admin, store.NewCredential{ID: id.Nth(1), Provider: "icloud", IdentityHash: "new",
		Auth: store.AuthResult{Status: cloud.CredConnected}}))
	if !ins.Created || ins.Credential.Owner != w.admin || ins.Credential.ID != id.Nth(1) {
		t.Fatalf("admin insert = %+v", ins)
	}
	theirs := w.credentialIn(w.alice, "theirs", cloud.CredError)
	w.tick()
	upd := must(w, creds.Create(owner.Everyone(), w.admin, store.NewCredential{ID: w.nid(), Provider: theirs.Provider, IdentityHash: theirs.IdentityHash,
		Auth: store.AuthResult{Status: cloud.CredConnected}}))
	if upd.Created || upd.Credential.ID != theirs.ID || upd.Credential.Owner != w.alice || upd.Credential.Status != cloud.CredConnected {
		t.Fatalf("admin update = %+v", upd)
	}
	// A single user's scope still cannot create for another actor. Absent x
	// create names no refusal (amendment 525), so it is the caller's error,
	// not a 403, and nothing is inserted.
	if _, err := do(w, creds.Create(owner.Of(w.alice), w.bob, store.NewCredential{ID: w.nid(), Provider: "icloud", IdentityHash: "x",
		Auth: store.AuthResult{Status: cloud.CredConnected}})); !errors.Is(err, cloud.ErrInvalid) || errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("another actor: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM cloud_credentials WHERE identity_hash = 'x'`); n != 0 {
		t.Errorf("another actor's credential inserted: %d", n)
	}
}

func TestCreateRefusals(t *testing.T) {
	w := newWorld(t)
	ok := store.NewCredential{ID: id.Nth(1), Provider: "icloud", IdentityHash: "h", Auth: store.AuthResult{Status: cloud.CredConnected}}
	for name, c := range map[string]struct {
		scope owner.Scope
		actor owner.UserID
		edit  func(*store.NewCredential)
	}{
		"status disabled": {owner.Of(w.alice), w.alice, func(n *store.NewCredential) { n.Auth.Status = cloud.CredDisabled }},
		"status removed":  {owner.Of(w.alice), w.alice, func(n *store.NewCredential) { n.Auth.Status = cloud.CredRemoved }},
		"no provider":     {owner.Of(w.alice), w.alice, func(n *store.NewCredential) { n.Provider = "" }},
		"no identity":     {owner.Of(w.alice), w.alice, func(n *store.NewCredential) { n.IdentityHash = "" }},
		"no id":           {owner.Of(w.alice), w.alice, func(n *store.NewCredential) { n.ID = id.ID{} }},
		"scope is nobody": {owner.Scope{}, w.alice, func(*store.NewCredential) {}},
		"actor is nobody": {owner.Everyone(), 0, func(*store.NewCredential) {}},
	} {
		n := ok
		c.edit(&n)
		if _, err := do(w, creds.Create(c.scope, c.actor, n)); !errors.Is(err, cloud.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM cloud_credentials`); n != 0 {
		t.Errorf("a refused create wrote %d rows", n)
	}
}

// Rows of cloud-credential.md, one operation per column: the state the
// operation leaves for every state it starts from. "!" is a refusal of the
// table that writes nothing, "=" an event the cell ignores (no write), "~" an error-to-error cell (state kept, updated_at written).
func TestCredentialCellsThroughTheStore(t *testing.T) {
	states := []cloud.CredentialState{cloud.CredConnected, cloud.CredPendingChallenge, cloud.CredDisabled, cloud.CredError, cloud.CredRemoved}
	type op struct {
		name string
		run  func(w *world, user owner.UserID, c cloud.Credential) (cloud.Credential, error)
		want map[cloud.CredentialState]string
	}
	connected := store.AuthResult{Status: cloud.CredConnected}
	pending := store.AuthResult{Status: cloud.CredPendingChallenge}
	ops := []op{
		{"create", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			r, err := do(w, creds.Create(owner.Of(u), u, store.NewCredential{Provider: c.Provider, IdentityHash: c.IdentityHash, Auth: connected}))
			return r.Credential, err
		}, map[cloud.CredentialState]string{"connected": "connected", "pending_challenge": "connected", "disabled": "connected", "error": "connected", "removed": "connected"}},
		{"create pending", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			r, err := do(w, creds.Create(owner.Of(u), u, store.NewCredential{Provider: c.Provider, IdentityHash: c.IdentityHash, Auth: pending}))
			return r.Credential, err
		}, map[cloud.CredentialState]string{"connected": "pending_challenge", "pending_challenge": "pending_challenge", "disabled": "pending_challenge", "error": "pending_challenge", "removed": "pending_challenge"}},
		{"verify-ok", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.Verify(owner.Of(u), c.ID, true, &connected))
		}, map[cloud.CredentialState]string{"connected": "connected", "pending_challenge": "connected", "disabled": "!", "error": "connected", "removed": "!"}},
		{"verify-ok pending", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.Verify(owner.Of(u), c.ID, true, &pending))
		}, map[cloud.CredentialState]string{"connected": "pending_challenge", "pending_challenge": "!", "disabled": "!", "error": "pending_challenge", "removed": "!"}},
		{"verify-fail", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.Verify(owner.Of(u), c.ID, true, nil))
		}, map[cloud.CredentialState]string{"connected": "error", "pending_challenge": "error", "disabled": "error", "error": "~", "removed": "="}},
		{"disconnect", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.Disconnect(owner.Of(u), c.ID))
		}, map[cloud.CredentialState]string{"connected": "disabled", "pending_challenge": "disabled", "disabled": "disabled", "error": "disabled", "removed": "!"}},
		{"remove", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			r, err := do(w, creds.Remove(owner.Of(u), c.ID))
			return r.Credential, err
		}, map[cloud.CredentialState]string{"connected": "removed", "pending_challenge": "removed", "disabled": "removed", "error": "removed", "removed": "removed"}},
		{"reconnect-no-password", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.ReconnectSession(owner.Of(u), c.ID))
		}, map[cloud.CredentialState]string{"connected": "connected", "pending_challenge": "connected", "disabled": "connected", "error": "connected", "removed": "!"}},
		{"reconnect-password", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.ReconnectPassword(owner.Of(u), c.ID, connected))
		}, map[cloud.CredentialState]string{"connected": "connected", "pending_challenge": "connected", "disabled": "connected", "error": "connected", "removed": "!"}},
		{"reconnect-password pending", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			return do(w, creds.ReconnectPassword(owner.Of(u), c.ID, pending))
		}, map[cloud.CredentialState]string{"connected": "pending_challenge", "pending_challenge": "pending_challenge", "disabled": "pending_challenge", "error": "pending_challenge", "removed": "!"}},
		{"import-forceauth-fail", func(w *world, u owner.UserID, c cloud.Credential) (cloud.Credential, error) {
			_, err := do(w, creds.ForceAuthFailed(owner.System(), c.ID))
			return w.credentialRow(c.ID), err
		}, map[cloud.CredentialState]string{"connected": "error", "pending_challenge": "error", "disabled": "=", "error": "~", "removed": "="}},
	}
	for _, o := range ops {
		for _, from := range states {
			w := newWorld(t)
			c := w.credentialIn(w.alice, "c", from)
			w.tick()
			got, err := o.run(w, w.alice, c)
			want := o.want[from]
			after := w.credentialRow(c.ID)
			switch want {
			case "!":
				if !refusal(err) || after.Status != from || !after.UpdatedAt.Equal(c.UpdatedAt) {
					t.Errorf("%s from %s: want refusal, got %v (status %s, written %v)", o.name, from, err, after.Status, !after.UpdatedAt.Equal(c.UpdatedAt))
				}
			case "~":
				// the state stays, and updated_at is written (UpdateCloudCredentialStatus)
				if err != nil || after.Status != from || !after.UpdatedAt.After(c.UpdatedAt) {
					t.Errorf("%s from %s: want a write that keeps the state, got %v (status %s)", o.name, from, err, after.Status)
				}
			case "=":
				if err != nil || after.Status != from || !after.UpdatedAt.Equal(c.UpdatedAt) {
					t.Errorf("%s from %s: want no change, got %v (status %s)", o.name, from, err, after.Status)
				}
			default:
				if err != nil || string(after.Status) != want || (o.name != "import-forceauth-fail" && got.Status != after.Status) {
					t.Errorf("%s from %s: %v, status %s, want %s", o.name, from, err, after.Status, want)
				}
			}
			if o.name == "import-forceauth-fail" {
				continue // the import's own call: no caller, no owner refusal
			}
			// The same cell for a caller who does not own the row: its first
			// outcome, the owner refusal, stepped and unwritten (amendment 525).
			w = newWorld(t)
			c = w.credentialIn(w.alice, "c", from)
			w.tick()
			_, err = o.run(w, w.bob, c)
			after = w.credentialRow(c.ID)
			if !errors.Is(err, cloud.ErrAccessDenied) || !refusal(err) || after.Status != from || !after.UpdatedAt.Equal(c.UpdatedAt) {
				t.Errorf("%s from %s by another user: %v (status %s, written %v)", o.name, from, err, after.Status, !after.UpdatedAt.Equal(c.UpdatedAt))
			}
		}
	}
}

func TestVerifyWithoutPendingEntryWritesNothing(t *testing.T) {
	w := newWorld(t)
	// Every row names the verify-ok cell's refusal (error's since amendment
	// 494), wrapped in cloud.ErrNoPendingChallenge.
	for _, from := range []cloud.CredentialState{cloud.CredConnected, cloud.CredPendingChallenge, cloud.CredDisabled, cloud.CredError, cloud.CredRemoved} {
		c := w.credentialIn(w.alice, "c-"+string(from), from)
		w.tick()
		for _, res := range []*store.AuthResult{{Status: cloud.CredConnected}, nil} {
			if _, err := do(w, creds.Verify(owner.Of(w.alice), c.ID, false, res)); !errors.Is(err, cloud.ErrNoPendingChallenge) || !refusal(err) {
				t.Errorf("%s: %v", from, err)
			}
		}
		if after := w.credentialRow(c.ID); after.Status != from || !after.UpdatedAt.Equal(c.UpdatedAt) {
			t.Errorf("%s changed to %s", from, after.Status)
		}
	}
}

func TestMissingCredentialRefusesEveryOperation(t *testing.T) {
	w := newWorld(t)
	gone := id.Nth(9)
	sc := owner.Of(w.alice)
	for name, err := range map[string]error{
		"get":        func() error { _, e := do(w, wrap(creds.Get(sc, gone))); return e }(),
		"disconnect": func() error { _, e := do(w, creds.Disconnect(sc, gone)); return e }(),
		"remove":     func() error { _, e := do(w, creds.Remove(sc, gone)); return e }(),
		"verify":     func() error { _, e := do(w, creds.Verify(sc, gone, true, nil)); return e }(),
		"session":    func() error { _, e := do(w, creds.ReconnectSession(sc, gone)); return e }(),
		"password": func() error {
			_, e := do(w, creds.ReconnectPassword(sc, gone, store.AuthResult{Status: cloud.CredConnected}))
			return e
		}(),
		"check":     func() error { _, e := catalogRead(w, creds.CheckReconnect(sc, gone, true)); return e }(),
		"forceauth": func() error { _, e := do(w, creds.ForceAuthFailed(owner.System(), gone)); return e }(),
	} {
		if !errors.Is(err, cloud.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRemoveRetiresInPlace(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	b := w.bind(w.alice, w.r1, c, map[string]string{"album": "x"})
	other := w.credential(w.alice, "b")
	w.bind(w.alice, w.r1, other, nil)
	w.tick()
	r := must(w, creds.Remove(owner.Of(w.alice), c.ID))
	got := r.Credential
	if got.Status != cloud.CredRemoved || got.Secret != nil || got.PublicConfig != nil || got.ArtifactDir != "" || got.MaskedIdentity != "" ||
		got.IdentityHash != c.IdentityHash || got.DisplayName != c.DisplayName {
		t.Errorf("retired = %+v", got)
	}
	if r.Previous.ArtifactDir != "/state/cloud/a" || r.Previous.Status != cloud.CredConnected {
		t.Errorf("previous = %+v", r.Previous)
	}
	// The bindings of the credential are disabled in the same transaction; another credential's are not.
	if bb := view(w, binds.Get(owner.System(), w.r1, c.ID)); bb == nil || bb.Enabled || !bb.UpdatedAt.After(b.UpdatedAt) {
		t.Errorf("binding after remove = %+v", bb)
	}
	if bb := view(w, binds.Get(owner.System(), w.r1, other.ID)); bb == nil || !bb.Enabled {
		t.Errorf("another credential's binding = %+v", bb)
	}
	// Removed credentials are hidden from lists and still found by identity.
	if l := view(w, creds.List(owner.Of(w.alice))); len(l) != 1 || l[0].ID != other.ID {
		t.Errorf("list = %+v", l)
	}
	if f := view(w, creds.ByIdentity(owner.System(), "icloud", c.IdentityHash)); f == nil || f.ID != c.ID {
		t.Errorf("by identity = %+v", f)
	}
	// A second remove is idempotent; create revives it (identity hash kept).
	if r2 := must(w, creds.Remove(owner.Of(w.alice), c.ID)); r2.Credential.Status != cloud.CredRemoved {
		t.Errorf("second remove = %+v", r2)
	}
	rev := must(w, creds.Create(owner.Of(w.alice), w.alice, store.NewCredential{ID: w.nid(), Provider: "icloud", IdentityHash: c.IdentityHash,
		Auth: store.AuthResult{Status: cloud.CredConnected, Secret: []byte("new")}}))
	if rev.Created || rev.Credential.ID != c.ID || rev.Credential.Status != cloud.CredConnected || string(rev.Credential.Secret) != "new" {
		t.Errorf("revival = %+v", rev)
	}
	if l := view(w, creds.List(owner.Of(w.alice))); len(l) != 2 {
		t.Errorf("list after revival = %d", len(l))
	}
}

func TestListOrderAndScope(t *testing.T) {
	w := newWorld(t)
	var ids []id.ID
	for _, n := range []string{"a", "b", "c"} {
		ids = append(ids, w.credential(w.alice, n).ID)
		w.tick()
	}
	bobs := w.credential(w.bob, "d")
	l := view(w, creds.List(owner.Of(w.alice)))
	if len(l) != 3 || l[0].ID != ids[2] || l[1].ID != ids[1] || l[2].ID != ids[0] {
		t.Errorf("alice's list, newest first: %+v", l)
	}
	if all := view(w, creds.List(owner.Everyone())); len(all) != 4 {
		t.Errorf("everyone's list = %d", len(all))
	}
	if l := view(w, creds.List(owner.Of(w.bob))); len(l) != 1 || l[0].ID != bobs.ID {
		t.Errorf("bob's list = %+v", l)
	}
	if l := view(w, creds.List(owner.Scope{})); len(l) != 0 {
		t.Errorf("the invalid scope lists %d", len(l))
	}
}

// Invariant (INV-07): an owner's reads and writes do not reach another
// owner's credentials, runs or bindings; the invalid scope reaches none.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	mine := w.credential(w.alice, "mine")
	w.bind(w.alice, w.r1, mine, nil)
	run := w.start(w.alice, w.r1, mine)
	bob, nobody := owner.Of(w.bob), owner.Scope{}
	for _, sc := range []owner.Scope{bob, nobody} {
		checks := map[string]error{
			"get":        func() error { _, e := catalogRead(w, creds.Get(sc, mine.ID)); return e }(),
			"check":      func() error { _, e := catalogRead(w, creds.CheckReconnect(sc, mine.ID, false)); return e }(),
			"disconnect": func() error { _, e := do(w, creds.Disconnect(sc, mine.ID)); return e }(),
			"remove":     func() error { _, e := do(w, creds.Remove(sc, mine.ID)); return e }(),
			"verify":     func() error { _, e := do(w, creds.Verify(sc, mine.ID, true, nil)); return e }(),
			"session":    func() error { _, e := do(w, creds.ReconnectSession(sc, mine.ID)); return e }(),
			"password": func() error {
				_, e := do(w, creds.ReconnectPassword(sc, mine.ID, store.AuthResult{Status: cloud.CredConnected}))
				return e
			}(),
			"bind": func() error {
				_, e := do(w, binds.Bind(sc, store.BindRequest{Repository: w.r2, Credential: mine.ID}))
				return e
			}(),
			"start": func() error {
				_, e := do(w, runs.Start(sc, store.StartRequest{Repository: w.r1, Credential: mine.ID}))
				return e
			}(),
			"by identity": func() error { _, e := catalogRead(w, creds.ByIdentity(sc, mine.Provider, mine.IdentityHash)); return e }(),
			"forceauth":   func() error { _, e := do(w, creds.ForceAuthFailed(sc, mine.ID)); return e }(),
			"get binding": func() error { _, e := catalogRead(w, binds.Get(sc, w.r1, mine.ID)); return e }(),
			"mark":        func() error { _, e := do(w, runs.MarkStarted(sc, run.ID)); return e }(),
			"counts":      func() error { _, e := do(w, runs.AddCounts(sc, run.ID, store.Counts{Failed: 1})); return e }(),
			"finish":      func() error { _, e := do(w, runs.Finish(sc, run.ID, cloud.FinishCancelled, "")); return e }(),
			"get run":     func() error { _, e := catalogRead(w, runs.Get(sc, run.ID)); return e }(),
			"cancel":      func() error { _, e := do(w, runs.BeginCancel(sc, run.ID)); return e }(),
			"finalize":    func() error { _, e := do(w, runs.FinalizeCancel(sc, run.ID)); return e }(),
			"resume":      func() error { _, e := do(w, runs.Resume(sc, run.ID, id.ID{}, nil)); return e }(),
		}
		for name, err := range checks {
			if !errors.Is(err, cloud.ErrAccessDenied) {
				t.Errorf("%s as %v: %v", name, sc, err)
			}
		}
		if l := view(w, binds.List(sc, w.r1)); len(l) != 0 {
			t.Errorf("%v lists %d bindings", sc, len(l))
		}
	}
	// Neither scope sees the active run, and recovery by them settles none.
	for _, sc := range []owner.Scope{bob, nobody} {
		if got := view(w, runs.Active(sc, w.r1)); got != nil {
			t.Errorf("%v sees the active run %v", sc, *got)
		}
		if got := must(w, runs.Recover(sc)); got != (store.Recovered{}) {
			t.Errorf("%v recovered %+v", sc, got)
		}
	}
	if got := view(w, runs.Active(owner.Of(w.alice), w.r1)); got == nil || *got != cloud.RunQueued {
		t.Errorf("the owner's active run = %v", got)
	}
	if after := w.credentialRow(mine.ID); after.Status != cloud.CredConnected || !after.UpdatedAt.Equal(mine.UpdatedAt) {
		t.Errorf("a refused write changed the row: %+v", after)
	}
	if got := w.run(run.ID); got.Status != cloud.RunQueued {
		t.Errorf("a refused write changed the run: %s", got.Status)
	}
	if l := view(w, binds.List(owner.Everyone(), w.r1)); len(l) != 1 {
		t.Errorf("everyone lists %d bindings", len(l))
	}
}

// Invariant (DESIGN 5.3, questions.md E74): over any sequence of operations
// by any caller, every change of a credential's status is a cell of the table
// for the event the operation raises, and a refused operation changes nothing.
func TestCredentialStatusFollowsTheTable(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	connected := store.AuthResult{Status: cloud.CredConnected}
	pending := store.AuthResult{Status: cloud.CredPendingChallenge}
	type step struct {
		ev  cloud.CredentialEvent
		run func(w *world, sc owner.Scope, c id.ID) error
	}
	steps := []step{
		{cloud.CredOnCreate, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.Create(sc, actorOf(sc), store.NewCredential{Provider: "icloud", IdentityHash: "hash-c", Auth: connected}))
			return err
		}},
		{cloud.CredOnCreate, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.Create(sc, actorOf(sc), store.NewCredential{Provider: "icloud", IdentityHash: "hash-c", Auth: pending}))
			return err
		}},
		{cloud.CredOnVerifyOk, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.Verify(sc, c, true, &connected))
			return err
		}},
		{cloud.CredOnVerifyFail, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.Verify(sc, c, true, nil))
			return err
		}},
		{cloud.CredOnDisconnect, func(w *world, sc owner.Scope, c id.ID) error { _, err := do(w, creds.Disconnect(sc, c)); return err }},
		{cloud.CredOnRemove, func(w *world, sc owner.Scope, c id.ID) error { _, err := do(w, creds.Remove(sc, c)); return err }},
		{cloud.CredOnReconnectNoPassword, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.ReconnectSession(sc, c))
			return err
		}},
		{cloud.CredOnReconnectPassword, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.ReconnectPassword(sc, c, pending))
			return err
		}},
		{cloud.CredOnImportForceauthFail, func(w *world, sc owner.Scope, c id.ID) error {
			_, err := do(w, creds.ForceAuthFailed(owner.System(), c))
			return err
		}},
	}
	for seed := 0; seed < 8; seed++ {
		w := newWorld(t)
		c := w.credential(w.alice, "c")
		for i := 0; i < 40; i++ {
			s := steps[rng.IntN(len(steps))]
			sc := owner.Of(w.alice)
			if rng.IntN(5) == 0 {
				sc = owner.Of(w.bob)
			}
			before := w.credentialRow(c.ID)
			w.tick()
			err := s.run(w, sc, c.ID)
			after := w.credentialRow(c.ID)
			if err != nil && (after.Status != before.Status || !after.UpdatedAt.Equal(before.UpdatedAt)) {
				t.Fatalf("seed %d step %d (%s): refused with %v but the row changed %s -> %s", seed, i, s.ev, err, before.Status, after.Status)
			}
			if after.Status != before.Status {
				outs, _ := cloud.CredentialTable.Step(before.Status, s.ev)
				ok := false
				for _, o := range outs {
					switch o.Kind {
					case table.To:
						ok = ok || o.State == after.Status
					case table.Recomputed:
						// a recomputed outcome is one of the states the result of an authentication can take
						ok = ok || cloud.IsAuthState(after.Status)
					case table.Deleted:
					}
				}
				if !ok {
					t.Fatalf("seed %d step %d: %s x %s led to %s, which is not an outcome of the cell", seed, i, before.Status, s.ev, after.Status)
				}
			}
		}
	}
}
