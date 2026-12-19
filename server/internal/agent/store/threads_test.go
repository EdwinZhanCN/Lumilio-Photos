package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/owner"
)

func TestEnsureCreatesAndRewritesAnIdleThread(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	th := must(w, threads.Ensure(sc, "t1", "review", nil, nil))
	if th.Mode != agent.ModeReview || th.Status != agent.ThreadActiveIdle || string(th.Context) != "[]" || string(th.Mentions) != "[]" {
		t.Fatalf("created: %+v", th)
	}
	if want := agent.CheckpointKey(int64(w.alice), "t1"); th.CheckpointKey != want {
		t.Fatalf("checkpoint key %q, want %q", th.CheckpointKey, want)
	}
	if th.PolicyVersion != agent.PolicyVersion {
		t.Fatalf("policy %d", th.PolicyVersion)
	}
	w.tick(time.Second)
	th = must(w, threads.Ensure(sc, "t1", "curate", raw([]string{"a"}), []byte("null")))
	if th.Mode != agent.ModeCurate || string(th.Context) != `["a"]` || string(th.Mentions) != "[]" {
		t.Fatalf("rewritten: %+v", th)
	}
	if !th.UpdatedAt.After(th.CreatedAt) {
		t.Fatalf("updated_at did not move: %v %v", th.CreatedAt, th.UpdatedAt)
	}
}

func TestEnsureRefusesBadModeAndBoundThread(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	if _, err := do(w, threads.Ensure(sc, "t1", "dance", nil, nil)); !errors.Is(err, agent.ErrInvalid) {
		t.Fatalf("bad mode: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_threads`); n != 0 {
		t.Fatalf("a refused mode wrote %d threads", n)
	}
	run := w.chat(w.alice, "t1")
	before := w.thread(w.alice, "t1")
	if _, err := do(w, threads.Ensure(sc, "t1", "review", nil, nil)); !errors.Is(err, agent.ErrThreadBusy) {
		t.Fatalf("bound thread: %v", err)
	}
	after := w.thread(w.alice, "t1")
	if after.Mode != before.Mode || after.ActiveRun != run.ID || after.Status != agent.ThreadActiveRunning {
		t.Fatalf("a refused ensure changed the thread: %+v -> %+v", before, after)
	}
}

func TestThreadsAreTheirOwners(t *testing.T) {
	w := newWorld(t)
	w.chat(w.alice, "t1")
	if _, err := look(w, threads.Get(owner.Of(w.bob), "t1")); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob read alice's thread: %v", err)
	}
	// The same thread id is another thread for another user.
	if th := must(w, threads.Ensure(owner.Of(w.bob), "t1", "free", nil, nil)); th.Status != agent.ThreadActiveIdle {
		t.Fatalf("bob's thread: %+v", th)
	}
	if _, err := look(w, threads.Get(owner.System(), "t1")); !errors.Is(err, store_ErrScope) {
		t.Fatalf("system scope: %v", err)
	}
}
