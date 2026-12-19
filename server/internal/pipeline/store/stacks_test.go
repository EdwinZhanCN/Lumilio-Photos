package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline/store"
)

func TestStackRequests(t *testing.T) {
	w := newWorld(t)
	list := func() []id.ID {
		return view(w, db.Read[[]id.ID](store.StackRequests))
	}
	req := func(r id.ID) { w.run(func(tx db.Tx) error { return store.RequestStackDetection(tx, r) }) }
	clearReq := func(r id.ID) { w.run(func(tx db.Tx) error { return store.ClearStackRequest(tx, r) }) }

	if got := list(); len(got) != 0 {
		t.Fatalf("empty catalog: %v", got)
	}
	req(w.r2)
	first := w.count(`SELECT requested_at FROM pipeline_stack_requests WHERE repository_id = ?1`, w.r2.String())
	w.tick(time.Minute)
	req(w.r2)
	if n := w.count(`SELECT COUNT(*) FROM pipeline_stack_requests`); n != 1 {
		t.Fatalf("two requests of one Repository left %d rows", n)
	}
	if again := w.count(`SELECT requested_at FROM pipeline_stack_requests WHERE repository_id = ?1`, w.r2.String()); again != first {
		t.Errorf("the second request moved requested_at: %d, was %d", again, first)
	}
	req(w.r1)
	got := list()
	if len(got) != 2 || got[0] != w.r1 || got[1] != w.r2 {
		t.Fatalf("list not ordered by id: %v (r1 %v, r2 %v)", got, w.r1, w.r2)
	}
	clearReq(w.r1)
	if got := list(); len(got) != 1 || got[0] != w.r2 {
		t.Fatalf("after clearing r1: %v", got)
	}
	clearReq(w.r1)
	clearReq(w.r2)
	if got := list(); len(got) != 0 {
		t.Fatalf("after clearing all: %v", got)
	}
}
