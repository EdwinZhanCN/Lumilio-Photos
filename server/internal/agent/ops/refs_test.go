package ops

import (
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// dbWriter runs the bracket's writes on a test catalog; before, when set,
// runs first, in the window between the write's reservation and its
// transaction, and after right after the transaction, before the bracket's
// Settle or Release (DESIGN 6.4 "The test of the invariant": the window is an
// interleaving point).
type dbWriter struct {
	w             *refsWorld
	before, after func()
}

func (d dbWriter) create(x db.Write[agentstore.Created]) (agentstore.Created, error) {
	if d.before != nil {
		d.before()
	}
	made, err := catalogtest.Write(d.w.t, d.w.d, x)
	if d.after != nil {
		d.after()
	}
	return made, err
}

func (d dbWriter) chat(x db.Write[agentcompose.Begun]) (agentcompose.Begun, error) {
	if d.before != nil {
		d.before()
	}
	begun, err := catalogtest.Write(d.w.t, d.w.d, x)
	if d.after != nil {
		d.after()
	}
	return begun, err
}

// tool is a tool's create of thread through the bracket, hint its hint.
func (w *refsWorld) tool(on refWriter, thread, hint string, ids ...id.ID) (agent.Ref, error) {
	out, err := numbered(w.s.counters, w.s.cfg.Clock, on, w.user, toolRef(thread, agent.Plan{Op: "search_text"}, hint, hint, ids, false))
	return out.Created.Ref, err
}

// chat is the chat's write of thread through the bracket.
func (w *refsWorld) chat(on refWriter, thread string, refs ...agentcompose.NewRef) (agentcompose.Begun, error) {
	out, err := numbered(w.s.counters, w.s.cfg.Clock, on, w.user, chatRefs(agentcompose.ChatWrite{Thread: thread, Mode: "free", Refs: refs}))
	return out.Begun, err
}

// attachment is a chat ref of no member, named by hint.
func attachment(hint string) agentcompose.NewRef {
	return agentcompose.NewRef{Plan: agent.Plan{Op: "context.selected"}, Hint: hint, Summary: hint}
}

// refusedPin is a pin mention's chat ref whose member is not the user's:
// the create refuses it in its membership read and the chat drops it
// (amendment 554).
func refusedPin(hint string) agentcompose.NewRef {
	return agentcompose.NewRef{Plan: agent.Plan{Op: "context.pin"}, Hint: hint, Summary: hint, IDs: []id.ID{id.Nth(4242)}, Pin: id.Nth(77)}
}

// TestNumbered: a tool's create inside the bracket reserves its number and
// releases it when it does not commit, so a refused create takes no number,
// seeded or not; one that commits settles the counter at its sequence; two
// creates of one turn beside each other take the next numbers (DESIGN 6.4
// "Agent ref counters", amendments 553, 555, 557; legacy: store.go:93-98,
// :116). The floors show in the sequences the real store gives.
func TestNumbered(t *testing.T) {
	w := newRefsWorld(t)
	plain := dbWriter{w: w}
	// Unseeded: the floor is 0 (the store's largest + 1), and the create seeds.
	a, err := w.tool(plain, "t", "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.tool(plain, "t", "x", id.Nth(4242)); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatalf("refusal: %v", err)
	}
	if f := nextFloor(w.s.counters, w.user, "t"); f != 1 {
		t.Fatalf("the refused create left %d, want 1", f)
	}
	b, err := w.tool(plain, "t", "b")
	if err != nil {
		t.Fatal(err)
	}
	if a.Sequence != 1 || b.Sequence != 2 {
		t.Fatalf("sequences %d %d, want 1 2", a.Sequence, b.Sequence)
	}
	if f := nextFloor(w.s.counters, w.user, "t"); f != 2 {
		t.Fatalf("floor %d, want 2", f)
	}
	// Two creates of one turn beside each other: the second reserves while
	// the first has not committed, and takes the next number.
	var inner agent.Ref
	outer, err := w.tool(dbWriter{w: w, before: func() {
		var err error
		if inner, err = w.tool(plain, "t", "c"); err != nil {
			t.Fatal(err)
		}
	}}, "t", "c")
	if err != nil {
		t.Fatal(err)
	}
	if outer.Sequence != 3 || inner.Sequence != 4 {
		t.Fatalf("overlapping sequences %d %d, want 3 4", outer.Sequence, inner.Sequence)
	}
	if got := w.refIDs(); !slices.Equal(got, []string{"r1_a", "r2_b", "r3_c", "r4_c"}) {
		t.Fatalf("stored %v", got)
	}
	// A refused create on an unseeded thread: its floor-0 reservation is
	// released, so the entry it made is gone, and once a get seeds the
	// thread the next create numbers from that seed (amendment 555).
	must(w, agentstore.Threads{}.Ensure(owner.Of(w.user), "u", "free", nil, nil))
	if _, err := w.tool(dbWriter{w: w, before: func() {
		if e, ok := entry(w.s.counters, w.user, "u"); !ok || e.unseeded != 1 {
			t.Fatalf("in flight during the create: %v %+v", ok, e)
		}
	}}, "u", "x", id.Nth(4242)); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatalf("unseeded refusal: %v", err)
	}
	if e, ok := entry(w.s.counters, w.user, "u"); ok {
		t.Fatalf("the refused unseeded create left an entry %+v", e)
	}
	seedRead(w.s.counters, w.user, "u", 3, w.s.cfg.Clock.Now())
	if r, err := w.tool(plain, "u", "y"); err != nil || r.Sequence != 4 {
		t.Fatalf("the create after the raise: %d %v, want 4", r.Sequence, err)
	}
}

// TestNumberedChat: the chat reserves one number per ref inside the
// bracket and settles at the largest it created, giving back the numbers of
// refused pin mentions past it; a chat whose every ref is refused releases
// its block, and one with no ref reserves nothing (DESIGN 6.4, 6.3
// compose.Chat, amendments 554, 557; legacy: inject.go:161, :277).
func TestNumberedChat(t *testing.T) {
	w := newRefsWorld(t)
	sc := owner.Of(w.user)
	seedRead(w.s.counters, w.user, "t", 1, w.s.cfg.Clock.Now())
	var during counterWant
	begun, err := w.chat(dbWriter{w: w, before: func() {
		e, ok := entry(w.s.counters, w.user, "t")
		during = counterWant{ok, e.n, e.raised, e.unseeded, e.seeded, e.forgotten, e.reads}
	}}, "t", attachment("selected"), refusedPin("pin"))
	if err != nil {
		t.Fatal(err)
	}
	if during != (counterWant{true, 3, 1, 0, 1, false, 0}) {
		t.Fatalf("the chat's reservation %+v, want a block of 2 from 1", during)
	}
	if len(begun.Refs) != 2 || begun.Refs[0].ID != "r2_selected" || begun.Refs[1].ID != "" {
		t.Fatalf("begun refs %+v", begun.Refs)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 2 || e.seeded != 0 {
		t.Fatalf("after the chat %+v: the refused mention's number is not given back", e)
	}
	finish := func() {
		t.Helper()
		must(w, agentstore.Runs{}.Finish(sc, "t", begun.Run.ID, agent.RunCompleted, agent.FinishStream))
	}
	finish()
	// Every ref refused: the run is begun, the block released.
	if begun, err = w.chat(dbWriter{w: w}, "t", refusedPin("p1"), refusedPin("p2")); err != nil {
		t.Fatal(err)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 2 || e.seeded != 0 || begun.Run.ID.IsZero() {
		t.Fatalf("after a chat of refused refs %+v, run %v", e, begun.Run.ID)
	}
	finish()
	// No ref: nothing reserved, nothing created.
	if begun, err = w.chat(dbWriter{w: w, before: func() {
		if e, _ := entry(w.s.counters, w.user, "t"); e.seeded != 0 || e.unseeded != 0 {
			t.Fatalf("a chat of no ref reserved: %+v", e)
		}
	}}, "t"); err != nil || len(begun.Refs) != 0 {
		t.Fatalf("a chat of no ref: %+v %v", begun.Refs, err)
	}
	// A chat refused as a whole (the thread is bound) releases its block.
	if _, err := w.chat(dbWriter{w: w}, "t", attachment("selected")); err == nil {
		t.Fatal("a chat of a bound thread was taken")
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 2 || e.seeded != 0 {
		t.Fatalf("after a refused chat %+v", e)
	}
	if got := w.refIDs(); !slices.Equal(got, []string{"r2_selected"}) {
		t.Fatalf("stored %v", got)
	}
}

// TestChatBesideAbandonedTool is amendment 557's trace through the real
// store: a run is cancelled and finished, its tool call abandoned before its
// reservation (eino's CancelImmediate); a new chat reserves, then the
// abandoned tool reserves and commits, then the chat commits. Both take
// numbers of the one bracket, so they take distinct ones, though they name
// one hint: seeded (a get raised the counter to 2 after the finish), the
// chat's block is 3 and the tool takes 4; unseeded (nothing raised it), both
// take MAX + 1 in their serialized transactions. Before 557 the chat read N
// without reserving, the tool reserved N too, and both committed N + 1, the
// upsert keeping one ref (legacy: ref/store.go:104-136, inject.go:161).
func TestChatBesideAbandonedTool(t *testing.T) {
	for _, seeded := range []bool{true, false} {
		w := newRefsWorld(t)
		plain := dbWriter{w: w}
		for _, h := range []string{"a", "b"} {
			if _, err := w.tool(plain, "t", h); err != nil {
				t.Fatal(err)
			}
		}
		// The cancelled run's finish, no longer bound (its rows kept).
		w.s.finished(w.user, "t", agentstore.Finished{Status: agent.RunCancelled})
		if _, ok := entry(w.s.counters, w.user, "t"); ok {
			t.Fatal("the cancelled finish kept the entry")
		}
		if seeded {
			if _, te := (&runDeps{s: w.s, user: w.user, thread: "t", dl: dl(w.s)}).resolve("r2_b"); te != nil {
				t.Fatal(te)
			}
		}
		var tool agent.Ref
		begun, err := w.chat(dbWriter{w: w, before: func() {
			var err error
			if tool, err = w.tool(plain, "t", "selected"); err != nil {
				t.Fatal(err)
			}
		}}, "t", attachment("selected"))
		if err != nil {
			t.Fatal(err)
		}
		chat := begun.Refs[0]
		want := []int64{3, 4}
		if !seeded {
			want = []int64{4, 3}
		}
		if chat.Sequence != want[0] || tool.Sequence != want[1] {
			t.Fatalf("seeded %v: the chat took %d and the tool %d, want %v", seeded, chat.Sequence, tool.Sequence, want)
		}
		if got := w.refIDs(); !slices.Equal(got, []string{"r1_a", "r2_b", "r3_selected", "r4_selected"}) {
			t.Fatalf("seeded %v: stored %v", seeded, got)
		}
		if e, _ := entry(w.s.counters, w.user, "t"); e.n != 4 || e.unseeded != 0 || e.seeded != 0 {
			t.Fatalf("seeded %v: the counter after both %+v", seeded, e)
		}
	}
}

// TestResolveRaises: a tool's read of a ref whose members are the user's
// seeds a new generation's counter with the ref's sequence; an unknown ref
// raises nothing (agent-ref G, amendment 553; legacy: store.go:219).
func TestResolveRaises(t *testing.T) {
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, agentstore.Schema)
	reg, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{
		Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatal(err)
	}
	user := reg.User.ID
	sc := owner.Of(user)
	if _, err := catalogtest.Write(t, d, agentstore.Threads{}.Ensure(sc, "t", "free", nil, nil)); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"a", "b", "c"} {
		if _, err := catalogtest.Write(t, d, agentstore.Refs{}.Create(sc, "t", 0, agent.Plan{Op: "search_text"}, h, h, nil, false)); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := newTestSession(t)
	s.cfg.Reader = d.Reader()
	deps := &runDeps{s: s, user: user, thread: "t", dl: dl(s)}
	if _, te := deps.resolve("r9_x"); te == nil {
		t.Fatal("an unknown ref resolved")
	}
	if f := nextFloor(s.counters, user, "t"); f != 0 {
		t.Fatalf("an unknown ref raised %d", f)
	}
	if _, te := deps.resolve("r2_b"); te != nil {
		t.Fatalf("resolve: %v", te)
	}
	if f := nextFloor(s.counters, user, "t"); f != 2 {
		t.Fatalf("the read seeded %d, want 2", f)
	}

	// A ref with a member trashed is not found and raises nothing (agent-ref
	// M; legacy: store.go:174-178, :210-214).
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatal(err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	repo, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2001), Name: "/data/r1", Path: "/data/r1", Location: loc.Location.ID,
		Rules: rules, Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	}))
	if err != nil {
		t.Fatal(err)
	}
	in, err := catalogtest.Write(t, d, bindTx(assetstoretest.Insert, assetstoretest.Fixture{Owner: user, Repository: repo.ID, Name: "p.jpg"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, agentstore.Refs{}.Create(sc, "t", 7, agent.Plan{Op: "search_text"}, "m", "m", []id.ID{in.Asset}, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, bindTx(assetstoretest.Trash, in)); err != nil {
		t.Fatal(err)
	}
	if _, te := deps.resolve("r8_m"); te == nil {
		t.Fatal("a ref of a trashed member resolved")
	}
	if f := nextFloor(s.counters, user, "t"); f != 2 {
		t.Fatalf("a refused read raised to %d", f)
	}
}

// bindTx fixes a fixture helper's argument, leaving its transaction.
func bindTx[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}

// refsWorld is a catalog of one user with the thread "t" and a Repository
// for the user's photos, and a service that reads it.
type refsWorld struct {
	t    *testing.T
	d    *catalogtest.DB
	s    *Service
	user owner.UserID
	repo id.ID
}

func newRefsWorld(t *testing.T) *refsWorld {
	t.Helper()
	w := &refsWorld{t: t, d: catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, agentstore.Schema)}
	w.s, _ = newTestSession(t)
	w.s.cfg.Reader = w.d.Reader()
	w.d.SetNow(w.s.cfg.Clock.Now()) // one instant for the catalog and the service
	reg := must(w, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	w.user = reg.User.ID
	must(w, agentstore.Threads{}.Ensure(owner.Of(w.user), "t", "free", nil, nil))
	loc := must(w, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	must(w, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	repo := must(w, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2001), Name: "/data/r1", Path: "/data/r1", Location: loc.Location.ID,
		Rules: rules, Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	}))
	w.repo = repo.ID
	return w
}

// must writes x in one transaction of the world's catalog.
func must[T any](w *refsWorld, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

// refIDs lists the thread's refs' ids, sorted.
func (w *refsWorld) refIDs() []string {
	w.t.Helper()
	refs, err := catalogtest.Read(w.t, w.d, agentstore.Refs{}.List(owner.Of(w.user), "t", w.s.cfg.Clock.Now()))
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, r := range refs {
		out = append(out, r.ID)
	}
	slices.Sort(out)
	return out
}

// TestUnseededReservationsTrace is amendment 555's trace through the real
// Refs.Create, its steps in the trace's order: on an unseeded thread with no
// refs, tool creates A and B reserve, A commits and settles, C reserves, B
// commits and settles, then C. C reserves while B's floor-0 reservation is
// in flight, so its floor is 0 too: the three take 1, 2 and 3 and no create
// overwrites another's ref (legacy: ref/store.go:104-136).
func TestUnseededReservationsTrace(t *testing.T) {
	w := newRefsWorld(t)
	c, now := w.s.counters, w.s.cfg.Clock.Now()
	create := func(floor int64) agent.Ref {
		t.Helper()
		made := must(w, agentstore.Refs{}.Create(owner.Of(w.user), "t", floor, agent.Plan{Op: "search_text"}, "x", "x", nil, false))
		c.Settle(w.user, "t", floor, 1, made.Ref.Sequence, now)
		return made.Ref
	}
	fa := c.Reserve(w.user, "t", 1, now)
	fb := c.Reserve(w.user, "t", 1, now)
	ra := create(fa)
	fc := c.Reserve(w.user, "t", 1, now)
	rb := create(fb)
	rc := create(fc)
	if got := []string{ra.ID, rb.ID, rc.ID}; !slices.Equal(got, []string{"r1_x", "r2_x", "r3_x"}) {
		t.Fatalf("created %v", got)
	}
	if got := w.refIDs(); !slices.Equal(got, []string{"r1_x", "r2_x", "r3_x"}) {
		t.Fatalf("stored %v", got)
	}
	if fa != 0 || fb != 0 || fc != 0 {
		t.Fatalf("floors %d %d %d, want 0 0 0", fa, fb, fc)
	}
	if e, _ := entry(c, w.user, "t"); e.n != 3 || e.unseeded != 0 {
		t.Fatalf("counter {N %d, in flight %d}, want {3, 0}", e.n, e.unseeded)
	}
}

// TestChatPinMentionRefused: a pin mention whose snapshot was the user's at
// prepareChat's read but whose member is trashed before the chat
// transaction is refused by the create, and the transaction goes on: the run
// is begun, no ref is made or numbered, and the mention is dropped as
// not_found at its place among the dropped mentions (amendment 554 §1;
// legacy: inject.go:104-110, :277-288), and its reservation is released
// with nothing left in flight (amendment 557). Chat has no seam between its
// reads and its transaction, so the test runs the two halves as Chat does,
// the write inside the bracket.
func TestChatPinMentionRefused(t *testing.T) {
	w := newRefsWorld(t)
	sc := owner.Of(w.user)
	photo := must(w, bindTx(assetstoretest.Insert, assetstoretest.Fixture{Owner: w.user, Repository: w.repo, Name: "p.jpg"}))
	made := must(w, agentstore.Refs{}.Create(sc, "t", 0, agent.Plan{Op: "search_text"}, "s", "s", []id.ID{photo.Asset}, false))
	pin := must(w, agentstore.Pins{}.Create(sc, agentstore.NewPin{Thread: "t", Ref: made.Ref.ID, Title: "Trip", Mode: "frozen", Now: w.s.cfg.Clock.Now()}))
	req := ChatRequest{Thread: "t", Mode: "free", Query: "q", Mentions: []MentionItem{
		{Type: "bogus", ID: "x", Label: "X"},
		{Type: "pin", ID: pin.ID.String(), Label: "My pin"},
		{Type: "bogus", ID: "y", Label: "Y"},
	}}
	p, err := w.s.prepareChat(dl(w.s), w.user, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.refs) != 1 || p.refs[0].contextType != "pin" {
		t.Fatalf("prepared refs %+v", p.refs)
	}
	must(w, bindTx(assetstoretest.Trash, photo))
	var refs []agentcompose.NewRef
	for _, pr := range p.refs {
		refs = append(refs, pr.ref)
	}
	begun, err := w.chat(dbWriter{w: w}, "t", refs...)
	if err != nil {
		t.Fatal(err)
	}
	if begun.Run.ID.IsZero() || len(begun.Refs) != 1 || begun.Refs[0].ID != "" {
		t.Fatalf("begun run %v refs %+v", begun.Run.ID, begun.Refs)
	}
	attached, dropped := chatBindings(p, begun.Refs)
	if largest := largestSeq(begun.Refs); attached != nil || largest != 0 {
		t.Fatalf("attached %+v, largest %d", attached, largest)
	}
	want := []DroppedMention{
		{"bogus", "x", "X", "unsupported_type"},
		{"pin", pin.ID.String(), "My pin", "not_found"},
		{"bogus", "y", "Y", "unsupported_type"},
	}
	if !slices.Equal(dropped, want) {
		t.Fatalf("dropped %+v, want %+v", dropped, want)
	}
	if got := w.refIDs(); !slices.Equal(got, []string{made.Ref.ID}) {
		t.Fatalf("stored %v", got)
	}
	if _, ok := entry(w.s.counters, w.user, "t"); ok {
		t.Fatal("the refused mention's reservation was kept")
	}
}

// TestForgetBesideSeededReservation is amendment 556's test through the
// real Refs.Create: on a thread of two refs seeded at 2, tool create A
// reserves floor 2; a cancelled finish of a run no longer bound to the
// thread forgets the counter, rows kept; a second create B reserves and
// commits first, then A. A's reservation holds the entry, so B's floor is 3,
// past A's, and the two take 3 and 4: no create overwrites the other's ref,
// and the entry goes with the last reservation (legacy: ref/store.go:104-136,
// :277-283, the delete and the create under one mutex). B committing first
// is the order in which a floor of 0, MAX + 1 = 3, would have collided.
func TestForgetBesideSeededReservation(t *testing.T) {
	w := newRefsWorld(t)
	c, now := w.s.counters, w.s.cfg.Clock.Now()
	create := func(floor int64) agent.Ref {
		t.Helper()
		made := must(w, agentstore.Refs{}.Create(owner.Of(w.user), "t", floor, agent.Plan{Op: "search_text"}, "x", "x", nil, false))
		c.Settle(w.user, "t", floor, 1, made.Ref.Sequence, now)
		return made.Ref
	}
	create(c.Reserve(w.user, "t", 1, now))
	create(c.Reserve(w.user, "t", 1, now))
	fa := c.Reserve(w.user, "t", 1, now)
	w.s.finished(w.user, "t", agentstore.Finished{Status: agent.RunCancelled})
	if f := nextFloor(c, w.user, "t"); f != 3 {
		t.Fatalf("floor beside the forgotten reservation %d, want 3", f)
	}
	fb := c.Reserve(w.user, "t", 1, now)
	if f := nextFloor(c, w.user, "t"); f != 4 {
		t.Fatalf("floor after the second reservation %d, want 4", f)
	}
	rb := create(fb)
	if _, ok := entry(c, w.user, "t"); !ok {
		t.Fatal("the entry went while A is in flight")
	}
	ra := create(fa)
	if fa != 2 || fb != 3 || ra.Sequence == rb.Sequence {
		t.Fatalf("floors %d %d took %d and %d", fa, fb, ra.Sequence, rb.Sequence)
	}
	if got := w.refIDs(); !slices.Equal(got, []string{"r1_x", "r2_x", "r3_x", "r4_x"}) {
		t.Fatalf("stored %v", got)
	}
	if _, ok := entry(c, w.user, "t"); ok {
		t.Fatal("the forgotten entry outlived its last reservation")
	}
	// Settled in the amendment's order, the first first, the same holds.
	if _, te := (&runDeps{s: w.s, user: w.user, thread: "t", dl: dl(w.s)}).resolve("r4_x"); te != nil { // a get of r4_x
		t.Fatal(te)
	}
	fc := c.Reserve(w.user, "t", 1, now)
	w.s.finished(w.user, "t", agentstore.Finished{Status: agent.RunCancelled})
	fd := c.Reserve(w.user, "t", 1, now)
	if f := nextFloor(c, w.user, "t"); fc != 4 || fd != 5 || f != 6 {
		t.Fatalf("floors %d %d, then %d", fc, fd, f)
	}
	rc, rd := create(fc), create(fd)
	if rc.Sequence != 5 || rd.Sequence != 6 {
		t.Fatalf("took %d and %d, want 5 and 6", rc.Sequence, rd.Sequence)
	}
	if _, ok := entry(c, w.user, "t"); ok {
		t.Fatal("the forgotten entry outlived its last reservation")
	}
	// Beside floor-0 reservations the floor is 0, and they take MAX + 1.
	fe := c.Reserve(w.user, "t", 1, now)
	w.s.finished(w.user, "t", agentstore.Finished{Status: agent.RunCancelled})
	ff := c.Reserve(w.user, "t", 1, now)
	if f := nextFloor(c, w.user, "t"); fe != 0 || ff != 0 || f != 0 {
		t.Fatalf("an unseeded thread's floors %d %d, then %d", fe, ff, f)
	}
	rf, re := create(ff), create(fe)
	if rf.Sequence != 7 || re.Sequence != 8 {
		t.Fatalf("took %d and %d, want 7 and 8", rf.Sequence, re.Sequence)
	}
	if _, ok := entry(c, w.user, "t"); ok {
		t.Fatal("the forgotten unseeded entry outlived its last reservation")
	}
}

// windowReads is the service's refReader with the read's window opened:
// before runs between the bracket's BeginRead and the snapshot, snapped
// right after the snapshot with what it answered, after between the
// snapshot and the bracket's EndRead (DESIGN 6.4 "The test of the
// invariant": the read bracket takes its reader as an interface). calls,
// when set, counts the reads it ran.
type windowReads struct {
	inner         catalogReads
	calls         *int
	before, after func()
	snapped       func(ids []string)
}

func (w windowReads) open() {
	if w.calls != nil {
		*w.calls++
	}
	if w.before != nil {
		w.before()
	}
}

func (w windowReads) close(ids []string) {
	if w.snapped != nil {
		w.snapped(ids)
	}
	if w.after != nil {
		w.after()
	}
}

func (w windowReads) get(dl wait.Deadline, r db.Read[agentcompose.RefRead]) (agentcompose.RefRead, error) {
	w.open()
	got, err := w.inner.get(dl, r)
	var ids []string
	if err == nil && got.Authorized {
		ids = []string{got.Ref.ID}
	}
	w.close(ids)
	return got, err
}

func (w windowReads) list(dl wait.Deadline, r db.Read[[]agent.Ref]) ([]agent.Ref, error) {
	w.open()
	refs, err := w.inner.list(dl, r)
	var ids []string
	for _, x := range refs {
		ids = append(ids, x.ID)
	}
	w.close(ids)
	return refs, err
}

func (w windowReads) pin(dl wait.Deadline, x db.Write[agentcompose.PinMade]) (agentcompose.PinMade, error) {
	w.open()
	made, err := w.inner.pin(dl, x)
	w.close(nil)
	return made, err
}

// TestNumberedInterleavedInvariant drives both brackets over the real store
// (DESIGN 6.4 "The test of the invariant", amendments 557, 558, 559): tools'
// creates and chats of one to three refs, some pin mentions refused, run
// through numbered, and gets of stored refs and the ledger's list run
// through readRefs. Each write's window, from its reservation to its
// transaction, and each read's window, from its BeginRead through its
// snapshot to its EndRead, is opened to other actions a seeded schedule
// picks (other writes and reads, nested in turn, and cancelled finishes,
// bound ones deleting the thread's rows). A read attempted inside a seeded
// write's window runs readRefs under a deadline made from wait.TryOnly: it
// must run no read and change no entry, and is attempted again once nothing
// is in flight. Every created sequence is checked against the invariant as
// DESIGN words it: (i) no live row another create of its counter epoch
// committed has it, and (ii) it is above every live row that a create of
// the epoch committed before its reservation or that a read of the epoch
// answered from a snapshot taken before its commit. A row a bound finish
// deleted is out of the check, the one exemption; a commit of a stored row's
// id replaces it only when the row is of an earlier epoch and no read of the
// commit's epoch answered it. Tools and chats share one hint, so a sequence
// names one ref id.
func TestNumberedInterleavedInvariant(t *testing.T) {
	type row struct {
		id       string
		seq      int64
		epoch    int
		tick     int
		live     bool
		seeded   bool
		replaced bool
	}
	type answer struct {
		rows  []*row
		epoch int
		snap  int
	}
	type window struct {
		seeded     bool
		floor, top int64
	}
	drawn := map[string]int{}
	for seed := uint64(1); seed <= 40; seed++ {
		r := rand.New(rand.NewPCG(seed, 5591))
		w := newRefsWorld(t)
		sc := owner.Of(w.user)
		var (
			rows    []*row
			byID    = map[string]*row{}
			reads   []*answer
			refused []string // the targets of refused reads, "" the ledger
			windows []window // the write windows open, innermost last
			reading int      // the read windows open
			epoch   int
			present bool
			tick    int
			run     id.ID // the run the last chat began, while bound
			writes  int
		)
		observe := func() {
			tick++
			_, ok := entry(w.s.counters, w.user, "t")
			if ok && !present {
				epoch++
			}
			present = ok
		}
		seededOpen := func() bool {
			for _, x := range windows {
				if x.seeded {
					return true
				}
			}
			return false
		}
		check := func(kind string, at, reserved, committed int, seeded bool, made agent.Ref) {
			seq := made.Sequence
			for _, x := range rows {
				if !x.live || x.epoch != at {
					continue
				}
				if x.seq == seq {
					t.Fatalf("seed %d: a %s took %d, a live row the epoch's create took", seed, kind, seq)
				}
				if x.tick < reserved && seq <= x.seq {
					t.Fatalf("seed %d: a %s took %d, not above live row %d committed before its reservation", seed, kind, seq, x.seq)
				}
			}
			for _, a := range reads {
				if a.epoch != at || a.snap >= committed {
					continue
				}
				for _, x := range a.rows {
					if x.live && seq <= x.seq {
						t.Fatalf("seed %d: a %s took %d, not above live row %d a read answered at tick %d before its commit at %d", seed, kind, seq, x.seq, a.snap, committed)
					}
				}
			}
			x := &row{id: made.ID, seq: seq, epoch: at, tick: committed, live: true, seeded: seeded}
			if old := byID[made.ID]; old != nil && old.live {
				// The upsert of a stored row: allowed only across epochs and
				// for a row no read of the commit's epoch answered.
				if old.epoch >= at {
					t.Fatalf("seed %d: a %s of epoch %d replaced %s of epoch %d", seed, kind, at, old.id, old.epoch)
				}
				for _, a := range reads {
					if a.epoch == at && slices.Contains(a.rows, old) {
						t.Fatalf("seed %d: a %s replaced %s, which a read of its epoch answered at tick %d", seed, kind, old.id, a.snap)
					}
				}
				old.live = false
				x.replaced = true
				drawn["commit replaced an older epoch's row"]++
			}
			rows = append(rows, x)
			byID[made.ID] = x
		}
		var act func(depth int)
		nested := func(depth int) {
			for range r.IntN(3) {
				if depth < 3 {
					drawn["in a window"]++
					act(depth + 1)
				}
			}
		}
		// writeWindow is a write's writer: at its window's start, right
		// after its Reserve, it notes the epoch, the instant and whether
		// the write is seeded (one kind in flight: the entry has a seeded
		// reservation exactly when this one is) and its block, then runs
		// other actions; right after its transaction it notes the commit.
		writeWindow := func(depth, size int, at, reserved, committed *int, seeded *bool) dbWriter {
			return dbWriter{w: w, before: func() {
				observe()
				*at, *reserved = epoch, tick
				e, _ := entry(w.s.counters, w.user, "t")
				*seeded = e.seeded > 0
				if e.reads != reading {
					t.Fatalf("seed %d: the entry counts %d reads, %d read windows open", seed, e.reads, reading)
				}
				if reading > 0 {
					drawn["reserve while a read was in flight"]++
					if *seeded {
						t.Fatalf("seed %d: a seeded reservation beside %d reads", seed, reading)
					}
				}
				windows = append(windows, window{seeded: *seeded, floor: e.n - int64(size), top: e.n})
				nested(depth)
				observe()
			}, after: func() {
				windows = windows[:len(windows)-1]
				observe()
				*committed = tick
				if *at != epoch || !present {
					t.Fatalf("seed %d: a write committed in epoch %d (present %v), reserved in %d", seed, epoch, present, *at)
				}
			}}
		}
		// read is a get of the stored ref named target, or the ledger's list
		// when target is "", through the read bracket.
		read := func(depth int, target string, retried bool) {
			rd := getRef("t", target)
			if target == "" {
				rd = ledgerRef("t")
			}
			inner := catalogReads{w.s, w.s.cfg.Reader}
			if e, _ := entry(w.s.counters, w.user, "t"); (e.seeded > 0) != seededOpen() {
				t.Fatalf("seed %d: the entry %+v, seeded windows open %v", seed, e, seededOpen())
			}
			if seededOpen() {
				before, had := entry(w.s.counters, w.user, "t")
				calls := 0
				_, err := readRefs(w.s.counters, w.s.cfg.Clock, windowReads{inner: inner, calls: &calls}, wait.TryOnly.Start(w.s.cfg.Clock), w.user, rd)
				after, has := entry(w.s.counters, w.user, "t")
				if !errors.Is(err, wait.ErrTimeout) || calls != 0 || had != has || before != after {
					t.Fatalf("seed %d: a read inside a seeded window answered %v after %d reads, the entry %+v -> %+v", seed, err, calls, before, after)
				}
				if x := byID[target]; x != nil {
					for _, win := range windows {
						if win.seeded && x.seq > win.floor && x.seq <= win.top {
							drawn["read refused inside a seeded block"]++
							break
						}
					}
				}
				refused = append(refused, target)
				return
			}
			a := &answer{}
			_, err := readRefs(w.s.counters, w.s.cfg.Clock, windowReads{inner: inner, before: func() {
				reading++
				observe()
				a.epoch = epoch
				nested(depth)
				observe()
				a.snap = tick
			}, snapped: func(ids []string) {
				for _, i := range ids {
					if x := byID[i]; x != nil {
						a.rows = append(a.rows, x)
						if retried && x.replaced && x.seeded {
							drawn["read answered a row a seeded write replaced"]++
						}
					}
				}
				reads = append(reads, a)
			}, after: func() {
				nested(depth)
				observe()
				if a.epoch != epoch || !present {
					t.Fatalf("seed %d: a read of epoch %d ends in epoch %d (present %v)", seed, a.epoch, epoch, present)
				}
				reading--
			}}, dl(w.s), w.user, rd)
			if err != nil && !errors.Is(err, agent.ErrNotFound) {
				t.Fatal(err)
			}
			observe() // the EndRead may have removed a forgotten entry
		}
		act = func(depth int) {
			switch k := r.IntN(9); {
			case k <= 2:
				var at, reserved, committed int
				var seeded bool
				writes++
				ids := []id.ID(nil)
				if r.IntN(6) == 0 {
					ids = []id.ID{id.Nth(4242)} // refused
				}
				ref, err := w.tool(writeWindow(depth, 1, &at, &reserved, &committed, &seeded), "t", "x", ids...)
				if err == nil {
					drawn["tool create"]++
					check("tool", at, reserved, committed, seeded, ref)
				}
			case k <= 4:
				var at, reserved, committed int
				var seeded bool
				writes++
				var refs []agentcompose.NewRef
				for range 1 + r.IntN(3) {
					if r.IntN(4) == 0 {
						refs = append(refs, refusedPin("x"))
					} else {
						refs = append(refs, attachment("x"))
					}
				}
				begun, err := w.chat(writeWindow(depth, len(refs), &at, &reserved, &committed, &seeded), "t", refs...)
				if err == nil {
					run = begun.Run.ID
					for _, made := range begun.Refs {
						if made.ID != "" {
							drawn["chat create"]++
							check("chat", at, reserved, committed, seeded, made)
						}
					}
				}
			case k <= 6:
				// A get of a stored ref, one inside the innermost seeded
				// block in flight when there is one, or the ledger's list.
				refs, err := catalogtest.Read(t, w.d, agentstore.Refs{}.List(sc, "t", w.s.cfg.Clock.Now()))
				if err != nil {
					t.Fatal(err)
				}
				target := ""
				if len(refs) > 0 && r.IntN(4) != 0 {
					target = refs[r.IntN(len(refs))].ID
					if len(windows) > 0 && windows[len(windows)-1].seeded && r.IntN(2) == 0 {
						win := windows[len(windows)-1]
						for _, x := range refs {
							if x.Sequence > win.floor && x.Sequence <= win.top {
								target = x.ID
							}
						}
					}
				}
				read(depth, target, false)
			case k == 7:
				// A cancelled finish: of the bound run, which deletes the
				// thread's rows, or of one no longer bound.
				if !run.IsZero() && r.IntN(2) == 0 {
					done := must(w, agentstore.Runs{}.Finish(sc, "t", run, agent.RunCancelled, agent.FinishRestart))
					if done.Plan.DeleteRefs {
						drawn["bound delete"]++
						for _, x := range rows {
							x.live = false
						}
						clear(byID)
					}
					run = id.ID{}
				}
				w.s.finished(w.user, "t", agentstore.Finished{Status: agent.RunCancelled})
			default:
				// The run completes, the thread unbound for the next chat.
				if !run.IsZero() {
					must(w, agentstore.Runs{}.Finish(sc, "t", run, agent.RunCompleted, agent.FinishStream))
					run = id.ID{}
				}
			}
			observe()
		}
		for range 30 {
			// Nothing is in flight between top-level actions: the reads
			// refused inside a seeded window are attempted again.
			for len(refused) > 0 {
				target := refused[0]
				refused = refused[1:]
				read(0, target, true)
			}
			if r.IntN(4) == 0 {
				// A cancelled finish of a run no longer bound forgets the
				// counter, the rows kept, and a get of any stored ref seeds
				// the next epoch, often below stored rows, as a get after a
				// restart or a sweep does (the reviewers' traces of
				// amendments 558 and 559).
				w.s.finished(w.user, "t", agentstore.Finished{Status: agent.RunCancelled})
				observe()
				refs, err := catalogtest.Read(t, w.d, agentstore.Refs{}.List(sc, "t", w.s.cfg.Clock.Now()))
				if err != nil {
					t.Fatal(err)
				}
				if len(refs) > 0 {
					read(0, refs[r.IntN(len(refs))].ID, false)
					drawn["reseed"]++
				}
			}
			act(0)
		}
		if writes == 0 {
			t.Fatalf("seed %d: no write", seed)
		}
		if e, ok := entry(w.s.counters, w.user, "t"); e.unseeded != 0 || e.seeded != 0 || e.reads != 0 || (ok && e.forgotten) || reading != 0 {
			t.Fatalf("seed %d: %+v after every write and read ended", seed, e)
		}
	}
	for _, k := range []string{"in a window", "chat create", "tool create", "bound delete", "reseed",
		"read refused inside a seeded block", "read answered a row a seeded write replaced",
		"reserve while a read was in flight", "commit replaced an older epoch's row"} {
		if drawn[k] == 0 {
			t.Fatalf("no schedule drew a %s", k)
		}
	}
}

// TestGiveBackKeepsRaiseTrace is the reviewers' trace of amendment 558
// through the real store, by Settle and by Release, as amendment 559 changes
// it: after a restart a get of r1_x seeds the counter at 1 beside the stored
// rows r2_viewing and r3_viewing; a chat of three refs reserves (1, 4]; a
// get of r3_viewing attempted in its window, under a deadline made from
// wait.TryOnly, is refused and raises nothing; both pin mentions are
// refused, and the chat commits r2_selected (Settle at 2) or, every ref
// refused, nothing (Release), the give-back to 2 or 1. The get then answers
// the stored r3_viewing and raises to 3, so the next tool create with the
// hint viewing takes 4 and r3_viewing is left as it was (legacy:
// ref/store.go:164-165, :219, the get under the mutex and its raise never
// undone).
func TestGiveBackKeepsRaiseTrace(t *testing.T) {
	for _, settled := range []bool{true, false} {
		w := newRefsWorld(t)
		sc := owner.Of(w.user)
		for _, h := range []string{"x", "viewing", "viewing"} { // the earlier generation's rows
			must(w, agentstore.Refs{}.Create(sc, "t", 0, agent.Plan{Op: "search_text"}, h, "before", nil, false))
		}
		deps := &runDeps{s: w.s, user: w.user, thread: "t", dl: dl(w.s)}
		if _, te := deps.resolve("r1_x"); te != nil {
			t.Fatal(te)
		}
		refs := []agentcompose.NewRef{attachment("selected"), refusedPin("p1"), refusedPin("p2")}
		if !settled {
			refs[0] = refusedPin("p0")
		}
		var (
			during        counterWant
			before, after refCounter
			calls         int
			refused       error
		)
		begun, err := w.chat(dbWriter{w: w, before: func() {
			e, ok := entry(w.s.counters, w.user, "t")
			during = counterWant{ok, e.n, e.raised, e.unseeded, e.seeded, e.forgotten, e.reads}
			before = e
			// A tool's get in the bracket, its reads counted.
			_, refused = readRefs(w.s.counters, w.s.cfg.Clock, windowReads{inner: catalogReads{w.s, w.s.cfg.Reader}, calls: &calls},
				wait.TryOnly.Start(w.s.cfg.Clock), w.user, getRef("t", "r3_viewing"))
			tryOnly := &runDeps{s: w.s, user: w.user, thread: "t", dl: wait.TryOnly.Start(w.s.cfg.Clock)}
			if _, te := tryOnly.resolve("r3_viewing"); te == nil {
				t.Fatal("a get inside the chat's block was answered")
			}
			after, _ = entry(w.s.counters, w.user, "t")
		}}, "t", refs...)
		if err != nil {
			t.Fatal(err)
		}
		if during != (counterWant{true, 4, 1, 0, 1, false, 0}) || after != before {
			t.Fatalf("settled %v: in the chat's window %+v, after the refused gets %+v, want the block (1, 4] unchanged", settled, during, after)
		}
		if !errors.Is(refused, wait.ErrTimeout) || calls != 0 {
			t.Fatalf("settled %v: the get in the chat's window answered %v after %d reads", settled, refused, calls)
		}
		var made []string
		for _, r := range begun.Refs {
			made = append(made, r.ID)
		}
		want := []string{"r2_selected", "", ""}
		giveBack := int64(2)
		if !settled {
			want, giveBack = []string{"", "", ""}, 1
		}
		if !slices.Equal(made, want) {
			t.Fatalf("settled %v: the chat made %q, want %q", settled, made, want)
		}
		if e, _ := entry(w.s.counters, w.user, "t"); e.n != giveBack || e.seeded != 0 {
			t.Fatalf("settled %v: after the give-back %+v, want N = %d", settled, e, giveBack)
		}
		got, te := deps.resolve("r3_viewing")
		if te != nil || got.Summary != "before" {
			t.Fatalf("settled %v: the get after the chat answered %+v %v", settled, got, te)
		}
		if e, _ := entry(w.s.counters, w.user, "t"); e.n != 3 {
			t.Fatalf("settled %v: after the get %+v, want N = 3", settled, e)
		}
		tool, err := w.tool(dbWriter{w: w}, "t", "viewing")
		if err != nil {
			t.Fatal(err)
		}
		if tool.ID != "r4_viewing" {
			t.Fatalf("settled %v: the tool made %s, want r4_viewing", settled, tool.ID)
		}
		stored, err := catalogtest.Read(t, w.d, agentstore.Refs{}.List(sc, "t", w.s.cfg.Clock.Now()))
		if err != nil {
			t.Fatal(err)
		}
		gotRows := map[string]string{}
		for _, r := range stored {
			gotRows[r.ID] = r.Summary
		}
		wantRows := map[string]string{"r1_x": "before", "r2_viewing": "before", "r3_viewing": "before", "r4_viewing": "viewing"}
		if settled {
			wantRows["r2_selected"] = "selected"
		}
		if !maps.Equal(gotRows, wantRows) {
			t.Fatalf("settled %v: stored %v, want %v", settled, gotRows, wantRows)
		}
	}
}

// restartWorld is 559's starting point: the earlier generation stored
// r1_x, r2_selected and r3_viewing, all with the summary "before", and
// after the restart the HTTP hydration of r1_x seeded the counter at 1.
func restartWorld(t *testing.T) *refsWorld {
	t.Helper()
	w := newRefsWorld(t)
	sc := owner.Of(w.user)
	for _, h := range []string{"x", "selected", "viewing"} {
		must(w, agentstore.Refs{}.Create(sc, "t", 0, agent.Plan{Op: "search_text"}, h, "before", nil, false))
	}
	if _, err := w.s.Ref(w.d.Reader(), dl(w.s), w.user, "t", "r1_x"); err != nil {
		t.Fatal(err)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 1 || e.reads != 0 {
		t.Fatalf("the seed %+v, want N = 1", e)
	}
	return w
}

// summaries is the thread's stored refs, id to summary.
func (w *refsWorld) summaries() map[string]string {
	w.t.Helper()
	stored, err := catalogtest.Read(w.t, w.d, agentstore.Refs{}.List(owner.Of(w.user), "t", w.s.cfg.Clock.Now()))
	if err != nil {
		w.t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range stored {
		out[r.ID] = r.Summary
	}
	return out
}

// TestReadInsideSeededChatTrace is amendment 559's trace through the real
// store: after a restart a get seeds 1 beside the stored r2_selected and
// r3_viewing; a chat [selected, viewing] reserves (1, 3]; the hydration of
// r3_viewing attempted in its window, under a deadline made from
// wait.TryOnly, is refused (404, the wait's timeout) and raises nothing; the
// chat commits r2_selected and r3_viewing over the stored rows of their
// ids, rows no read of the epoch answered; the get then answers the chat's
// r3_viewing, as the old get after the upsert did (legacy:
// ref/store.go:164-165, :219; inject.go:161, :277). Before 559 the get
// answered the stored row, which the chat then overwrote.
func TestReadInsideSeededChatTrace(t *testing.T) {
	w := restartWorld(t)
	var (
		during        counterWant
		before, after refCounter
		refused       error
		bracket       error
		calls         int
	)
	if _, err := w.chat(dbWriter{w: w, before: func() {
		e, ok := entry(w.s.counters, w.user, "t")
		during = counterWant{ok, e.n, e.raised, e.unseeded, e.seeded, e.forgotten, e.reads}
		before = e
		// The hydration's read in the bracket, its reads counted, then the
		// same through the route's Service.Ref for its answer.
		_, bracket = readRefs(w.s.counters, w.s.cfg.Clock, windowReads{inner: catalogReads{w.s, w.d.Reader()}, calls: &calls},
			wait.TryOnly.Start(w.s.cfg.Clock), w.user, getRef("t", "r3_viewing"))
		_, refused = w.s.Ref(w.d.Reader(), wait.TryOnly.Start(w.s.cfg.Clock), w.user, "t", "r3_viewing")
		after, _ = entry(w.s.counters, w.user, "t")
	}}, "t", attachment("selected"), attachment("viewing")); err != nil {
		t.Fatal(err)
	}
	if during != (counterWant{true, 3, 1, 0, 1, false, 0}) || after != before {
		t.Fatalf("the chat's block %+v, after the refused gets %+v, want (1, 3] unchanged", during, after)
	}
	if !errors.Is(bracket, wait.ErrTimeout) || calls != 0 {
		t.Fatalf("the bracket in the chat's window answered %v after %d reads, want its wait's timeout and none", bracket, calls)
	}
	if !errors.Is(refused, ErrNotFound) || !errors.Is(refused, wait.ErrTimeout) {
		t.Fatalf("the get in the chat's window answered %v, want the 404 of its wait", refused)
	}
	got, err := w.s.Ref(w.d.Reader(), dl(w.s), w.user, "t", "r3_viewing")
	if err != nil || got.Summary != "viewing" || got.Sequence != 3 {
		t.Fatalf("the get after the chat answered %+v %v, want the chat's r3_viewing", got, err)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 3 || e.reads != 0 || e.seeded != 0 {
		t.Fatalf("after the get %+v, want N = 3", e)
	}
	want := map[string]string{"r1_x": "before", "r2_selected": "selected", "r3_viewing": "viewing"}
	if got := w.summaries(); !maps.Equal(got, want) {
		t.Fatalf("stored %v, want %v", got, want)
	}
}

// TestChatBesideReadInFlight is the converse of 559's trace through the
// real store: after the same restart and seed, a get of r3_viewing is in
// flight (its window opened between its snapshot and its EndRead) while a
// chat [selected, viewing] reserves: the chat is handed floor 0 and commits
// r4_selected and r5_viewing, MAX + 1 onward, the stored r3_viewing the get
// answered is unchanged, and after the get's EndRead N = 5 (amendment 559;
// the old mutex ran the chat's creates after the get, legacy:
// ref/store.go:164-165, :219).
func TestChatBesideReadInFlight(t *testing.T) {
	w := restartWorld(t)
	var during counterWant
	var made []string
	out, err := readRefs(w.s.counters, w.s.cfg.Clock, windowReads{inner: catalogReads{w.s, w.d.Reader()}, after: func() {
		begun, err := w.chat(dbWriter{w: w, before: func() {
			e, ok := entry(w.s.counters, w.user, "t")
			during = counterWant{ok, e.n, e.raised, e.unseeded, e.seeded, e.forgotten, e.reads}
		}}, "t", attachment("selected"), attachment("viewing"))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range begun.Refs {
			made = append(made, r.ID)
		}
	}}, dl(w.s), w.user, getRef("t", "r3_viewing"))
	if err != nil || out.Got.Ref.Summary != "before" || out.Got.Ref.Sequence != 3 {
		t.Fatalf("the get answered %+v %v, want the stored r3_viewing", out.Got, err)
	}
	if during != (counterWant{true, 1, 1, 1, 0, false, 1}) {
		t.Fatalf("the chat's reservation beside the read %+v, want floor 0", during)
	}
	if !slices.Equal(made, []string{"r4_selected", "r5_viewing"}) {
		t.Fatalf("the chat made %v, want r4_selected and r5_viewing", made)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 5 || e.reads != 0 || e.unseeded != 0 {
		t.Fatalf("after the get's EndRead %+v, want N = 5", e)
	}
	want := map[string]string{"r1_x": "before", "r2_selected": "before", "r3_viewing": "before", "r4_selected": "selected", "r5_viewing": "viewing"}
	if got := w.summaries(); !maps.Equal(got, want) {
		t.Fatalf("stored %v, want %v", got, want)
	}
}

// TestReadWaitsForSeededChat: the hydration of r3_viewing started inside
// the chat's window under the request's deadline waits on seededEnded,
// ending nothing and with no read in flight, until the chat's Settle; the
// bracket's notify then wakes it, and it answers the chat's r3_viewing (the
// old get blocked on the mutex the create held, legacy:
// ref/store.go:104-136, :164-165; amendment 559).
func TestReadWaitsForSeededChat(t *testing.T) {
	w := restartWorld(t)
	clk := w.s.cfg.Clock.(*clock.Fake)
	g := run.NewGroup(clk)
	var (
		got     agent.Ref
		gerr    error
		waiting counterWant
	)
	if _, err := w.chat(dbWriter{w: w, before: func() {
		g.Go("hydration", func(wait.Deadline) {
			got, gerr = w.s.Ref(w.d.Reader(), dl(w.s), w.user, "t", "r3_viewing")
		})
		clk.BlockUntil(1) // the hydration waits on seededEnded
		e, ok := entry(w.s.counters, w.user, "t")
		waiting = counterWant{ok, e.n, e.raised, e.unseeded, e.seeded, e.forgotten, e.reads}
	}}, "t", attachment("selected"), attachment("viewing")); err != nil {
		t.Fatal(err)
	}
	// Joined on the fake clock, which nothing advances from here: a wake
	// that never comes is bounded by the test binary's -timeout, as
	// BlockUntil is (DESIGN 6.5, 13; amendment 410).
	if _, err := g.Wait(wait.Cleanup.Start(clk)); err != nil {
		t.Fatalf("the hydration did not end: %v", err)
	}
	if waiting != (counterWant{true, 3, 1, 0, 1, false, 0}) {
		t.Fatalf("while the hydration waits %+v, want the chat's block alone", waiting)
	}
	if gerr != nil || got.Summary != "viewing" || got.Sequence != 3 {
		t.Fatalf("the hydration answered %+v %v, want the chat's r3_viewing", got, gerr)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 3 || e.reads != 0 || e.seeded != 0 {
		t.Fatalf("after the hydration %+v, want N = 3", e)
	}
}

// TestReadExpiresDuringWait: on a thread whose run completed, so that its
// refs expire, a get of r1_x started inside a seeded tool create's window
// waits on seededEnded while r1_x expires; once woken it judges visibility at
// the instant it takes after the wait, so r1_x is not found, as the old Get
// read its clock once it held the scope's mutex (legacy:
// ref/store.go:164-168; amendment 559).
func TestReadExpiresDuringWait(t *testing.T) {
	w := restartWorld(t)
	sc := owner.Of(w.user)
	begun := must(w, agentstore.Runs{}.Begin(sc, "t"))
	must(w, agentstore.Runs{}.Finish(sc, "t", begun.ID, agent.RunCompleted, agent.FinishStream))
	clk := w.s.cfg.Clock.(*clock.Fake)
	clk.Advance(agent.RefTTL - time.Second) // r1_x expires a second from now
	started := clk.Now()
	g := run.NewGroup(clk)
	var gerr error
	if _, err := w.tool(dbWriter{w: w, before: func() {
		g.Go("hydration", func(wait.Deadline) {
			_, gerr = w.s.Ref(w.d.Reader(), dl(w.s), w.user, "t", "r1_x")
		})
		clk.BlockUntil(1)            // the hydration waits on seededEnded
		clk.Advance(2 * time.Second) // r1_x expires, within the wait's ReadSnapshot
	}}, "t", "x"); err != nil {
		t.Fatal(err)
	}
	// Joined on the fake clock, which nothing advances from here: a wake
	// that never comes is bounded by the test binary's -timeout, as
	// BlockUntil is (DESIGN 6.5, 13; amendment 410).
	if _, err := g.Wait(wait.Cleanup.Start(clk)); err != nil {
		t.Fatalf("the hydration did not end: %v", err)
	}
	if !errors.Is(gerr, ErrNotFound) || errors.Is(gerr, wait.ErrTimeout) {
		t.Fatalf("the hydration answered %v, want the 404 of r1_x expired after its wait", gerr)
	}
	// The row is still stored, visible at the instant the get started: the
	// instant after the wait alone refused it.
	if _, err := catalogtest.Read(t, w.d, agentstore.Refs{}.Get(sc, "t", "r1_x", started)); err != nil {
		t.Fatalf("r1_x at the get's start: %v", err)
	}
	if e, _ := entry(w.s.counters, w.user, "t"); e.n != 2 || e.reads != 0 || e.seeded != 0 {
		t.Fatalf("after the hydration %+v, want N = 2 and nothing in flight", e)
	}
}
