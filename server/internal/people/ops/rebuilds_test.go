package ops

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
)

// rebuildIn is a rebuild of fence f driven to state s through the cells of
// the table.
func rebuildIn(t *testing.T, s people.RebuildState, f people.Fence) *Rebuilds {
	t.Helper()
	r := NewRebuilds()
	type ev struct {
		e    people.RebuildEvent
		want people.RebuildState
	}
	path := map[people.RebuildState][]ev{
		people.RebuildIdle:        nil,
		people.RebuildLoading:     nil,
		people.RebuildResetting:   {{people.RebLoadOk, people.RebuildResetting}},
		people.RebuildRecognizing: {{people.RebLoadOk, people.RebuildResetting}, {people.RebResetOk, people.RebuildRecognizing}},
		people.RebuildRefreshing:  {{people.RebLoadOk, people.RebuildResetting}, {people.RebResetOk, people.RebuildRecognizing}, {people.RebScopeRecognized, people.RebuildRefreshing}},
		people.RebuildDone:        {{people.RebLoadOk, people.RebuildResetting}, {people.RebResetOk, people.RebuildRecognizing}, {people.RebRefreshOk, people.RebuildDone}},
		people.RebuildFailed:      {{people.RebError, people.RebuildFailed}},
	}
	if s == people.RebuildIdle {
		return r
	}
	if err := r.start(f); err != nil {
		t.Fatalf("start: %v", err)
	}
	for _, e := range path[s] {
		if err := r.step(f, e.e, e.want); err != nil {
			t.Fatalf("%s -> %s: %v", e.e, e.want, err)
		}
	}
	if got := r.State(); got != s {
		t.Fatalf("drove to %s, want %s", got, s)
	}
	return r
}

// TestRebuildsStart is column start of people-rebuild, cell by cell: idle,
// done and failed enter loading with the new fence; every active state
// refuses with people.ErrConflict and keeps its fence (amendment 563).
func TestRebuildsStart(t *testing.T) {
	first := people.Fence{Rebuild: id.Nth(1)}
	second := people.Fence{Rebuild: id.Nth(2)}
	cells := []struct {
		from    people.RebuildState
		refused bool
	}{
		{people.RebuildIdle, false},
		{people.RebuildLoading, true},
		{people.RebuildResetting, true},
		{people.RebuildRecognizing, true},
		{people.RebuildRefreshing, true},
		{people.RebuildDone, false},
		{people.RebuildFailed, false},
	}
	for _, c := range cells {
		t.Run(string(c.from), func(t *testing.T) {
			r := rebuildIn(t, c.from, first)
			err := r.start(second)
			if c.refused {
				if !errors.Is(err, people.ErrConflict) {
					t.Fatalf("start from %s: %v, want ErrConflict", c.from, err)
				}
				if r.State() != c.from {
					t.Fatalf("state %s after a refused start, want %s", r.State(), c.from)
				}
				// The running rebuild is still first's: it steps on.
				if err := r.step(second, people.RebError, people.RebuildFailed); err == nil {
					t.Fatalf("a refused start took over the running rebuild")
				}
				return
			}
			if err != nil {
				t.Fatalf("start from %s: %v", c.from, err)
			}
			if r.State() != people.RebuildLoading {
				t.Fatalf("state %s, want loading", r.State())
			}
			if err := r.step(second, people.RebLoadOk, people.RebuildResetting); err != nil {
				t.Fatalf("the new rebuild does not run: %v", err)
			}
		})
	}
}

// TestRebuildsEnded: no rebuild ended before one reaches done or failed; then
// every one that ended, in order, each once (DESIGN 6.6, 8.2).
func TestRebuildsEnded(t *testing.T) {
	f := people.Fence{Rebuild: id.Nth(7)}
	for _, s := range []people.RebuildState{people.RebuildIdle, people.RebuildLoading, people.RebuildResetting, people.RebuildRecognizing, people.RebuildRefreshing} {
		if got := rebuildIn(t, s, f).Ended(); got != nil {
			t.Fatalf("%s: ended %v, want none", s, got)
		}
	}
	for _, s := range []people.RebuildState{people.RebuildDone, people.RebuildFailed} {
		got := rebuildIn(t, s, f).Ended()
		if len(got) != 1 || got[0] != f {
			t.Fatalf("%s: ended %v, want [%v]", s, got, f)
		}
	}
	r := rebuildIn(t, people.RebuildFailed, f)
	g := people.Fence{Rebuild: id.Nth(8)}
	if err := r.start(g); err != nil {
		t.Fatal(err)
	}
	if got := r.Ended(); len(got) != 1 || got[0] != f {
		t.Fatalf("a started rebuild changed the ended one: %v", got)
	}
	if err := r.step(g, people.RebError, people.RebuildFailed); err != nil {
		t.Fatal(err)
	}
	if got := r.Ended(); !slices.Equal(got, []people.Fence{f, g}) {
		t.Fatalf("ended %v, want every ended rebuild [%v %v]", got, f, g)
	}
	// Ended is a copy: changing it changes nothing of the rebuild.
	r.Ended()[0] = people.Fence{Rebuild: id.Nth(99)}
	if got := r.Ended(); !slices.Equal(got, []people.Fence{f, g}) {
		t.Fatalf("ended %v after its copy changed, want [%v %v]", got, f, g)
	}
	// done x error: a done rebuild that fails is kept once.
	d := rebuildIn(t, people.RebuildDone, f)
	if err := d.step(f, people.RebError, people.RebuildFailed); err != nil {
		t.Fatal(err)
	}
	if got := d.Ended(); !slices.Equal(got, []people.Fence{f}) {
		t.Fatalf("ended %v, want [%v] once", got, f)
	}
}

// The scopes are the candidates' owners and trimmed spaces, without repeats,
// in the order of their keys as text: owner 10 before owner 2, as the old sort
// of the key strings had it (clustering.go:38-56).
func TestScopesOfAreInTheOrderOfTheirKeys(t *testing.T) {
	got := scopesOf([]peoplestore.Candidate{
		{Face: 1, Owner: 2, Space: "b"}, {Face: 2, Owner: 10, Space: " "}, {Face: 3, Owner: 2, Space: "a"},
		{Face: 4, Owner: 2, Space: "b"}, {Face: 5, Owner: 10, Space: ""},
	})
	var keys []string
	for _, s := range got {
		keys = append(keys, s.key)
	}
	want := []string{"owner:10:model:nil", "owner:2:model:a", "owner:2:model:b"}
	if len(keys) != len(want) {
		t.Fatalf("scopes %v, want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("scopes %v, want %v", keys, want)
		}
	}
	if got[0].user != owner.UserID(10) || got[0].space != " " {
		t.Errorf("a scope keeps its first candidate's space: %+v", got[0])
	}
}

// TestRebuildsError is column error of people-rebuild, cell by cell, through
// step: every active state and done go to failed (done x error: the result's
// reads failed after the fence was cleared); idle and failed refuse.
func TestRebuildsError(t *testing.T) {
	f := people.Fence{Rebuild: id.Nth(3)}
	cells := []struct {
		from    people.RebuildState
		refused bool
	}{
		{people.RebuildIdle, true},
		{people.RebuildLoading, false},
		{people.RebuildResetting, false},
		{people.RebuildRecognizing, false},
		{people.RebuildRefreshing, false},
		{people.RebuildDone, false},
		{people.RebuildFailed, true},
	}
	for _, c := range cells {
		t.Run(string(c.from), func(t *testing.T) {
			r := rebuildIn(t, c.from, f)
			err := r.step(f, people.RebError, people.RebuildFailed)
			if c.refused {
				if err == nil {
					t.Fatalf("error from %s was taken", c.from)
				}
				if r.State() != c.from {
					t.Fatalf("state %s after a refused error, want %s", r.State(), c.from)
				}
				return
			}
			if err != nil {
				t.Fatalf("error from %s: %v", c.from, err)
			}
			if r.State() != people.RebuildFailed {
				t.Fatalf("state %s, want failed", r.State())
			}
			if e := r.Ended(); len(e) != 1 || e[0] != f {
				t.Fatalf("ended %v, want [%v]", e, f)
			}
		})
	}
}
