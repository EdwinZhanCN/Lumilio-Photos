package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/agent/ops"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/llm"
	llmops "lumilio.dev/server/internal/llm/ops"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// The agent-janitor pass over the generation's catalog (DESIGN 6.4 "Agent
// conversations", amendment 551): the refs past their lifetime of threads
// that are not running are deleted, the fresh ones kept; the ref counters
// untouched for RefTTL are forgotten (amendment 553).
func TestAgentJanitorSweepsExpiredRefs(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	reg, err := catalog.Transact(cat.Writer, wait.WriteForeground.Start(clk), authstore.Users{}.Register(authstore.Registration{
		Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	sc := owner.Of(reg.User.ID)
	svc := ops.New(ops.Config{
		Foreground: cat.Writer, Background: cat.Writer.Background(), Reader: cat.Reader, Clock: clk,
		Log: slog.New(slog.DiscardHandler),
	})
	counters := svc.RefCounters()
	// A thread with one ref and a finished run: no longer active, so the
	// sweep reaches its refs once they expire.
	idleRef := func(thread string) {
		t.Helper()
		dl := wait.WriteForeground.Start(clk)
		if _, err := catalog.Transact(cat.Writer, dl, agentstore.Threads{}.Ensure(sc, thread, "free", nil, nil)); err != nil {
			t.Fatal(err)
		}
		// Numbered as a tool's create is (DESIGN 6.4 "Agent ref counters",
		// amendments 553, 555, 557): a reserved floor, then its Settle.
		floor := counters.Reserve(reg.User.ID, thread, 1, clk.Now())
		made, err := catalog.Transact(cat.Writer, dl, agentstore.Refs{}.Create(sc, thread, floor, agent.Plan{Op: "search_text"}, "", thread, nil, false))
		if err != nil {
			t.Fatal(err)
		}
		counters.Settle(reg.User.ID, thread, floor, 1, made.Ref.Sequence, clk.Now())
		run, err := catalog.Transact(cat.Writer, dl, agentstore.Runs{}.Begin(sc, thread))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.Transact(cat.Writer, dl, agentstore.Runs{}.Finish(sc, thread, run.ID, agent.RunCompleted, agent.FinishStream)); err != nil {
			t.Fatal(err)
		}
	}
	start := clk.Now()
	idleRef("old")
	clk.Advance(agent.RefTTL + time.Minute)
	idleRef("fresh")

	svc.Sweep(wait.Cleanup.Start(clk))

	rows := func(thread string) int {
		t.Helper()
		// Listed at the start, so a row is seen while it is still stored.
		got, err := catalog.View(cat.Reader, wait.ReadSnapshot.Start(clk), agentstore.Refs{}.List(sc, thread, start))
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if n := rows("old"); n != 0 {
		t.Errorf("the expired ref is kept: %d", n)
	}
	if n := rows("fresh"); n != 1 {
		t.Errorf("the fresh ref: %d", n)
	}
	// The same pass forgets the counter no create raised for RefTTL and
	// keeps the fresh one (agent-ref S).
	if f := probeFloor(counters, clk, reg.User.ID, "old"); f != 0 {
		t.Errorf("the idle counter is kept: %d", f)
	}
	if f := probeFloor(counters, clk, reg.User.ID, "fresh"); f != 1 {
		t.Errorf("the fresh counter: %d", f)
	}
}

// probeFloor is the floor a reservation of one number would hand now,
// given back at once: RefCounters has no step that reads N (DESIGN 6.4 "Agent
// ref counters", amendment 557), so the probe is a Reserve and its Release,
// which leave the entry as it was but for its touch.
func probeFloor(c *ops.RefCounters, clk clock.Clock, user owner.UserID, thread string) int64 {
	f := c.Reserve(user, thread, 1, clk.Now())
	c.Release(user, thread, f, 1)
	return f
}

// seedCounter raises the thread's counter to seq as a get that answered a
// ref of that sequence does: the read bracket's BeginRead and EndRead with
// nothing between (DESIGN 6.4 "Agent ref counters", amendment 559; Raise is
// gone).
func seedCounter(t *testing.T, c *ops.RefCounters, clk clock.Clock, user owner.UserID, thread string, seq int64) {
	t.Helper()
	if !c.BeginRead(user, thread, clk.Now()) {
		t.Fatalf("a read of %s was refused", thread)
	}
	c.EndRead(user, thread, seq, clk.Now())
}

// agentWorld is a generation's catalog with one user, a Repository and
// three of the user's photos, for the agent service's ref numbering.
type agentWorld struct {
	t        *testing.T
	clk      *clock.Fake
	cat      *catalog.Catalog
	user     owner.UserID
	photos   []id.ID
	inserted []assetstoretest.Inserted
}

var errNoLLM = errors.New("no LLM in this test")

func newAgentWorld(t *testing.T) *agentWorld {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	w := &agentWorld{t: t, clk: clk, cat: cat}
	reg := agentMust(w, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	w.user = reg.User.ID
	loc := agentMust(w, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	agentMust(w, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	}))
	repo := agentMust(w, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2001), Name: "/data/r1", Path: "/data/r1", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	}))
	for i := range 3 {
		in := agentMust(w, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: w.user, Repository: repo.ID, Name: fmt.Sprintf("p%d.jpg", i)}))
		w.photos = append(w.photos, in.Asset)
		w.inserted = append(w.inserted, in)
	}
	return w
}

func agentMust[T any](w *agentWorld, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalog.Transact(w.cat.Writer, wait.WriteForeground.Start(w.clk), x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

// generation is the agent service of one generation over the world's
// catalog; its chat stops at the LLM configuration, after its transaction.
func (w *agentWorld) generation() *ops.Service {
	return ops.New(ops.Config{
		Foreground: w.cat.Writer, Background: w.cat.Writer.Background(), Reader: w.cat.Reader, Clock: w.clk,
		Log: slog.New(slog.DiscardHandler),
		LLM: func(*catalog.Reader, wait.Deadline) (llm.Config, error) { return llm.Config{}, errNoLLM },
	})
}

func (w *agentWorld) attach(svc *ops.Service, kind string, ids ...id.ID) error {
	w.t.Helper()
	item := ops.ContextItem{Type: kind, Label: "Attached"}
	for _, a := range ids {
		item.AssetIDs = append(item.AssetIDs, a.String())
	}
	_, err := svc.Chat(wait.Cleanup.Start(w.clk), w.user, ops.ChatRequest{Thread: "th-refs", Mode: "free",
		Query: "q", Context: []ops.ContextItem{item}})
	return err
}

func (w *agentWorld) hydrates(svc *ops.Service, thread, ref string) bool {
	w.t.Helper()
	_, err := svc.Ref(w.cat.Reader, wait.ReadSnapshot.Start(w.clk), w.user, thread, ref)
	if err != nil && !errors.Is(err, ops.ErrNotFound) {
		w.t.Fatalf("hydrate %s: %v", ref, err)
	}
	return err == nil
}

// TestAgentRefCounterAfterRestart is the judge recording agent-refs-hydrate,
// steps 0-36, over two generations (DESIGN 6.4 "Agent ref counters",
// amendment 553): before the restart r1_selected and r2_viewing are made and
// a refused attachment moves nothing; after it the counter is lost, the
// hydration of r1_selected seeds 1, and the next attachment is r2_selected,
// beside r2_viewing; r3_selected and r4_selected are not found.
func TestAgentRefCounterAfterRestart(t *testing.T) {
	w := newAgentWorld(t)
	first := w.generation()
	if err := w.attach(first, "selection", w.photos...); !errors.Is(err, errNoLLM) {
		t.Fatalf("first attachment: %v", err)
	}
	if err := w.attach(first, "viewing", w.photos[0]); !errors.Is(err, errNoLLM) {
		t.Fatalf("viewing attachment: %v", err)
	}
	if err := w.attach(first, "selection", w.photos[0], id.Nth(4242)); !errors.Is(err, ops.ErrNotFound) || errors.Is(err, errNoLLM) {
		t.Fatalf("an unknown asset was attached, or not refused as not found: %v", err)
	}
	for _, ref := range []string{"r1_selected", "r2_viewing"} {
		if !w.hydrates(first, "th-refs", ref) {
			t.Fatalf("%s before the restart", ref)
		}
	}
	if w.hydrates(first, "th-refs", "r3_selected") {
		t.Fatal("the refused attachment made r3_selected")
	}

	second := w.generation() // the restart: a new generation's counters
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 0 {
		t.Fatalf("a new generation starts seeded: %d", f)
	}
	if !w.hydrates(second, "th-refs", "r1_selected") {
		t.Fatal("r1_selected after the restart")
	}
	if w.hydrates(second, "unrelated-thread", "r1_selected") {
		t.Fatal("r1_selected in another thread")
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 1 {
		t.Fatalf("the hydration seeded %d, want 1", f)
	}
	if err := w.attach(second, "selection", w.photos[0]); !errors.Is(err, errNoLLM) {
		t.Fatalf("attachment after the restart: %v", err)
	}
	// The chat raised the counter to what it created, before any read of it.
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 2 {
		t.Fatalf("the counter after the attachment: %d, want 2", f)
	}
	for _, ref := range []string{"r3_selected", "r4_selected", "r2_selected", "r2_viewing"} {
		want := ref[1] == '2'
		if got := w.hydrates(second, "th-refs", ref); got != want {
			t.Errorf("%s found %v, want %v", ref, got, want)
		}
	}
}

// TestAgentPinCreateRaisesCounter: a pin made from a ref raises the thread's
// counter to the ref's sequence, a refused one does not (agent-ref G,
// amendment 553).
func TestAgentPinCreateRaisesCounter(t *testing.T) {
	w := newAgentWorld(t)
	first := w.generation()
	if err := w.attach(first, "selection", w.photos...); !errors.Is(err, errNoLLM) {
		t.Fatalf("attachment: %v", err)
	}
	second := w.generation()
	if _, err := second.CreatePin(wait.Cleanup.Start(w.clk), w.user, ops.NewPin{Thread: "th-refs", Ref: "r9_selected"}); !errors.Is(err, ops.ErrNotFound) {
		t.Fatalf("a pin of an unknown ref: %v", err)
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 0 {
		t.Fatalf("a refused pin create raised %d", f)
	}
	if _, err := second.CreatePin(wait.Cleanup.Start(w.clk), w.user, ops.NewPin{Thread: "th-refs", Ref: "r1_selected", Mode: "frozen"}); err != nil {
		t.Fatalf("pin: %v", err)
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 1 {
		t.Fatalf("the pin create raised %d, want 1", f)
	}
}

// TestAgentShareResolverTouchesLivePin: the share-link create's pin resolver
// writes a live pin's refresh after a replay that answered, on the agent
// service's own writer (DESIGN 6.3, amendment 554; legacy:
// sharing/service.go:232, pins.go:242-245).
func TestAgentShareResolverTouchesLivePin(t *testing.T) {
	w := newAgentWorld(t)
	sc := owner.Of(w.user)
	agentMust(w, agentstore.Threads{}.Ensure(sc, "th-pin", "free", nil, nil))
	made := agentMust(w, agentstore.Refs{}.Create(sc, "th-pin", 0, agent.Plan{Op: "filter_assets", Payload: []byte(`{"limit":10}`)}, "f", "s", nil, false))
	pin := agentMust(w, agentstore.Pins{}.Create(sc, agentstore.NewPin{Thread: "th-pin", Ref: made.Ref.ID, Mode: "live", Now: w.clk.Now()}))
	if pin.Mode != agent.PinLive || !pin.LastRefresh.IsZero() {
		t.Fatalf("pin: %+v", pin)
	}
	w.clk.Advance(time.Minute)
	svc := w.generation()
	if _, err := svc.AssetIDs(w.cat.Reader, wait.Cleanup.Start(w.clk), w.user, pin.ID); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got, err := catalog.View(w.cat.Reader, wait.ReadSnapshot.Start(w.clk), agentstore.Pins{}.Get(sc, pin.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastRefresh.Equal(w.clk.Now()) {
		t.Fatalf("refresh %v, want %v", got.LastRefresh, w.clk.Now())
	}
}

// TestAgentShareResolverRefusesAnUnknownPin: a pin the user does not hold,
// unknown or another user's, is share.ErrNotFound to the share-link create,
// which answers it 404 (not the internal error), and nothing is written.
func TestAgentShareResolverRefusesAnUnknownPin(t *testing.T) {
	w := newAgentWorld(t)
	svc := w.generation()
	_, err := svc.AssetIDs(w.cat.Reader, wait.Cleanup.Start(w.clk), w.user, id.Nth(4242))
	if !errors.Is(err, share.ErrNotFound) {
		t.Fatalf("an unknown pin: %v, want share.ErrNotFound", err)
	}
}

// TestAgentRefOfTrashedMember: the hydration of a ref with a member trashed
// is not found and raises nothing, as the old Get's membership check
// (agent-ref M; legacy: ref/store.go:174-178, :210-214; judge
// agent-pins-live-frozen step 23).
func TestAgentRefOfTrashedMember(t *testing.T) {
	w := newAgentWorld(t)
	if err := w.attach(w.generation(), "selection", w.photos...); !errors.Is(err, errNoLLM) {
		t.Fatalf("attachment: %v", err)
	}
	agentMust(w, bind(assetstoretest.Trash, w.inserted[0]))
	second := w.generation()
	if w.hydrates(second, "th-refs", "r1_selected") {
		t.Fatal("a ref of a trashed member was served")
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 0 {
		t.Fatalf("a refused hydration raised %d", f)
	}
}

// fakeLLM is an OpenAI-compatible chat endpoint on loopback that streams one
// call of the tool named tool when the request carries no tool result (none
// when tool is empty), and otherwise the answer "ok".
func fakeLLM(t *testing.T, tool string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read request", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if tool != "" && !bytes.Contains(body, []byte(`"role":"tool"`)) {
			fmt.Fprintf(w, "data: %s\n\n", `{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call-1","type":"function","function":{"name":"`+tool+`","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
		} else {
			fmt.Fprintf(w, "data: %s\n\n", `{"id":"c2","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// modelGeneration is the agent service of one generation whose chat model
// is the real OpenAI client of llm/ops talking to srv, with its run group.
func (w *agentWorld) modelGeneration(srv *httptest.Server) (*ops.Service, *run.Group) {
	group := run.NewGroup(w.clk)
	cfg := llm.Config{AgentEnabled: true, Provider: "OpenAI", APIKey: "k", ModelName: "m", BaseURL: srv.URL}
	return ops.New(ops.Config{
		Foreground: w.cat.Writer, Background: w.cat.Writer.Background(), Reader: w.cat.Reader, Clock: w.clk,
		Group: group, Log: slog.New(slog.DiscardHandler),
		LLM:    func(*catalog.Reader, wait.Deadline) (llm.Config, error) { return cfg, nil },
		Models: llmops.NewChatModel,
	}), group
}

// drain takes the session's items to its end and answers the run's status.
func drain(t *testing.T, dl wait.Deadline, ss *ops.Session) agent.RunState {
	t.Helper()
	for {
		it, err := ss.Take(dl)
		if err != nil {
			t.Fatalf("take: %v", err)
		}
		if it.Kind == ops.ItemClose || it.Kind == ops.ItemCancelled || it.Kind == ops.ItemFailed {
			return ss.End(it)
		}
	}
}

// join waits for the generation's run goroutines to return on their own
// (a pump returns once it has finished its run), then stops the group.
func join(t *testing.T, dl wait.Deadline, group *run.Group) {
	t.Helper()
	if _, err := group.Wait(dl); err != nil {
		t.Fatalf("join: %v (%v)", err, group.Running())
	}
	group.Stop()
}

// TestAgentChatLedgerRaisesCounter: a chat whose agent is built lists the
// thread's ledger, and that list raises a new generation's counter to the
// largest sequence it read, though the chat itself created no ref (agent-ref
// L, amendment 553; legacy: ref/store.go:235, :308). A run that completes
// keeps it.
func TestAgentChatLedgerRaisesCounter(t *testing.T) {
	w := newAgentWorld(t)
	first := w.generation()
	if err := w.attach(first, "selection", w.photos...); !errors.Is(err, errNoLLM) {
		t.Fatalf("first attachment: %v", err)
	}
	if err := w.attach(first, "viewing", w.photos[0]); !errors.Is(err, errNoLLM) {
		t.Fatalf("viewing attachment: %v", err)
	}
	second, group := w.modelGeneration(fakeLLM(t, ""))
	dl := wait.Cleanup.Start(w.clk)
	ss, err := second.Chat(dl, w.user, ops.ChatRequest{Thread: "th-refs", Mode: "free", Query: "q"})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 2 {
		t.Fatalf("the ledger raised %d, want 2", f)
	}
	if got := drain(t, dl, ss); got != agent.RunCompleted {
		t.Fatalf("the run ended %q", got)
	}
	join(t, dl, group)
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 2 {
		t.Fatalf("the counter after the run: %d, want 2", f)
	}
}

// TestAgentToolCreateSeededFloor: a producer tool's create on a seeded
// thread numbers from the floor the counter reserved, not from the store's
// largest: the counter at 5 over a thread of two refs, the model's
// filter_assets call makes r6_filter where the store's largest + 1 is 3, and
// settles the counter at 6 (DESIGN 6.4 "Agent ref counters", amendments 553,
// 555; agent-ref C).
func TestAgentToolCreateSeededFloor(t *testing.T) {
	w := newAgentWorld(t)
	first := w.generation()
	if err := w.attach(first, "selection", w.photos...); !errors.Is(err, errNoLLM) {
		t.Fatalf("first attachment: %v", err)
	}
	if err := w.attach(first, "viewing", w.photos[0]); !errors.Is(err, errNoLLM) {
		t.Fatalf("viewing attachment: %v", err)
	}
	second, group := w.modelGeneration(fakeLLM(t, "filter_assets"))
	seedCounter(t, second.RefCounters(), w.clk, w.user, "th-refs", 5)
	dl := wait.Cleanup.Start(w.clk)
	ss, err := second.Chat(dl, w.user, ops.ChatRequest{Thread: "th-refs", Mode: "free", Query: "q"})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if got := drain(t, dl, ss); got != agent.RunCompleted {
		t.Fatalf("the run ended %q", got)
	}
	join(t, dl, group)
	refs, err := catalog.View(w.cat.Reader, wait.ReadSnapshot.Start(w.clk), agentstore.Refs{}.List(owner.Of(w.user), "th-refs", w.clk.Now()))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"r1_selected", "r2_viewing", "r6_filter"}) {
		t.Fatalf("refs %v", ids)
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 6 {
		t.Fatalf("the counter after the create: %d, want 6", f)
	}
}

// TestAgentCancelledFinishForgets: each committed finish answered cancelled
// forgets the thread's counter: the pump's finish of a run whose stream left
// (agent-chat-stream DC), and the cancel of a run no handle holds
// (FinishNoHandle) (agent-ref D, amendment 553; legacy:
// agent_service.go:504-506, :531, ref/store.go:277-283).
func TestAgentCancelledFinishForgets(t *testing.T) {
	w := newAgentWorld(t)
	first := w.generation()
	if err := w.attach(first, "selection", w.photos...); !errors.Is(err, errNoLLM) {
		t.Fatalf("attachment: %v", err)
	}
	second, group := w.modelGeneration(fakeLLM(t, ""))
	dl := wait.Cleanup.Start(w.clk)
	ss, err := second.Chat(dl, w.user, ops.ChatRequest{Thread: "th-refs", Mode: "free", Query: "q"})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 1 {
		t.Fatalf("the counter before the disconnect: %d, want 1", f)
	}
	ss.Disconnect()
	join(t, dl, group)
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 0 {
		t.Fatalf("the pump's cancelled finish kept the counter: %d", f)
	}

	sc := owner.Of(w.user)
	begun := agentMust(w, agentstore.Runs{}.Begin(sc, "th-refs"))
	seedCounter(t, second.RefCounters(), w.clk, w.user, "th-refs", 4)
	got, err := second.Cancel(dl, w.user, "th-refs", begun.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != string(agent.RunCancelled) {
		t.Fatalf("cancel answered %q", got.Status)
	}
	if f := probeFloor(second.RefCounters(), w.clk, w.user, "th-refs"); f != 0 {
		t.Fatalf("the cancel's finish kept the counter: %d", f)
	}
}

// TestAgentChatDropsRefusedPinMention drives Service.Chat for a pin mention
// whose snapshot was the user's at the chat's reads and whose member is
// trashed before its transaction: the create is refused, the run is begun,
// and the answer's dropped_mentions has the mention as not_found at its
// place among the others (amendment 554 §1; legacy: inject.go:104-110,
// :277-288). The chat's reads go through the generation's Reader, here a
// standalone copy of the catalog taken before the trash, so the reads and
// the transaction see the two states with nothing between them but
// Service.Chat's own steps.
func TestAgentChatDropsRefusedPinMention(t *testing.T) {
	w := newAgentWorld(t)
	sc := owner.Of(w.user)
	agentMust(w, agentstore.Threads{}.Ensure(sc, "th-pin", "free", nil, nil))
	made := agentMust(w, agentstore.Refs{}.Create(sc, "th-pin", 0, agent.Plan{Op: "search_text"}, "s", "s", []id.ID{w.photos[0]}, false))
	pin := agentMust(w, agentstore.Pins{}.Create(sc, agentstore.NewPin{Thread: "th-pin", Ref: made.Ref.ID, Title: "Trip", Mode: "frozen", Now: w.clk.Now()}))
	dir := filepath.Join(t.TempDir(), "before-trash")
	if err := os.Mkdir(dir, 0o700); err != nil { // Open refuses a parent others can reach
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "catalog.sqlite3")
	if err := catalog.Snapshot(wait.WriteBackground.Start(w.clk), w.cat.Reader, copied); err != nil {
		t.Fatal(err)
	}
	before, err := catalog.Open(wait.WriteBackground.Start(w.clk), catalog.Config{Path: copied, Schemas: orderedSchemas(), Clock: w.clk, IDs: &id.Sequence{}})
	if err != nil {
		t.Fatalf("open the copy: %v", err)
	}
	t.Cleanup(func() { _ = before.Close(wait.Shutdown.Start(w.clk)) })
	agentMust(w, bind(assetstoretest.Trash, w.inserted[0]))

	srv := fakeLLM(t, "")
	group := run.NewGroup(w.clk)
	cfg := llm.Config{AgentEnabled: true, Provider: "OpenAI", APIKey: "k", ModelName: "m", BaseURL: srv.URL}
	svc := ops.New(ops.Config{
		Foreground: w.cat.Writer, Background: w.cat.Writer.Background(), Reader: before.Reader, Clock: w.clk,
		Group: group, Log: slog.New(slog.DiscardHandler),
		LLM:    func(*catalog.Reader, wait.Deadline) (llm.Config, error) { return cfg, nil },
		Models: llmops.NewChatModel,
	})
	dl := wait.Cleanup.Start(w.clk)
	ss, err := svc.Chat(dl, w.user, ops.ChatRequest{Thread: "th-pin", Mode: "free", Query: "q", Mentions: []ops.MentionItem{
		{Type: "bogus", ID: "x", Label: "X"},
		{Type: "pin", ID: pin.ID.String(), Label: "My pin"},
		{Type: "bogus", ID: "y", Label: "Y"},
	}})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	got, _ := ss.Info()["dropped_mentions"].([]ops.DroppedMention)
	want := []ops.DroppedMention{
		{Type: "bogus", ID: "x", Label: "X", Reason: "unsupported_type"},
		{Type: "pin", ID: pin.ID.String(), Label: "My pin", Reason: "not_found"},
		{Type: "bogus", ID: "y", Label: "Y", Reason: "unsupported_type"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("dropped_mentions %+v, want %+v", ss.Info()["dropped_mentions"], want)
	}
	if st := drain(t, dl, ss); st != agent.RunCompleted {
		t.Fatalf("the run ended %q", st)
	}
	join(t, dl, group)
	refs, err := catalog.View(w.cat.Reader, wait.ReadSnapshot.Start(w.clk), agentstore.Refs{}.List(sc, "th-pin", w.clk.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != made.Ref.ID {
		t.Fatalf("the refused create stored a ref: %+v", refs)
	}
	if f := probeFloor(svc.RefCounters(), w.clk, w.user, "th-pin"); f != 1 {
		t.Fatalf("the counter after the chat: %d, want 1 (the ledger's read)", f)
	}
}

// TestAgentChatNumbersInsideTheBracket drives Service.Chat on a thread whose
// counter a get seeded at 5 with no row stored: the chat's two attachments
// are numbered from the floor its reservation took, one number per new
// ref, so they are r6_selected and r7_viewing, and the counter settles at 7
// (DESIGN 6.4 "Agent ref counters", the numbering bracket, amendments 557,
// 558). A chat that wrote outside the bracket, at floor 0, would number
// them from the store's largest + 1, r1 and r2, and leave the counter at 5.
func TestAgentChatNumbersInsideTheBracket(t *testing.T) {
	w := newAgentWorld(t)
	svc := w.generation()
	seedCounter(t, svc.RefCounters(), w.clk, w.user, "th-refs", 5)
	item := func(kind string, ids ...id.ID) ops.ContextItem {
		it := ops.ContextItem{Type: kind, Label: "Attached"}
		for _, a := range ids {
			it.AssetIDs = append(it.AssetIDs, a.String())
		}
		return it
	}
	_, err := svc.Chat(wait.Cleanup.Start(w.clk), w.user, ops.ChatRequest{Thread: "th-refs", Mode: "free", Query: "q",
		Context: []ops.ContextItem{item("selection", w.photos[0], w.photos[1]), item("viewing", w.photos[2])}})
	if !errors.Is(err, errNoLLM) {
		t.Fatalf("chat: %v", err)
	}
	refs, err := catalog.View(w.cat.Reader, wait.ReadSnapshot.Start(w.clk), agentstore.Refs{}.List(owner.Of(w.user), "th-refs", w.clk.Now()))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"r6_selected", "r7_viewing"}) {
		t.Fatalf("refs %v, want r6_selected and r7_viewing", ids)
	}
	if f := probeFloor(svc.RefCounters(), w.clk, w.user, "th-refs"); f != 7 {
		t.Fatalf("the counter after the chat: %d, want 7", f)
	}
}
