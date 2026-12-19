package ops

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"sort"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/scan"
)

// walkAll drives a position the way a walk does: every directory visited is
// listed from a tree and its subdirectories are descended into.
func walkAll(tree map[string][]string, p *Position) []string {
	var seen []string
	for {
		d, ok := p.Next()
		if !ok {
			return seen
		}
		seen = append(seen, d)
		p.Descend(d, tree[d])
	}
}

func fixtureTree() map[string][]string {
	return map[string][]string{
		"":         {"a", "b", "c"},
		"a":        {"x", "y"},
		"a/x":      {"deep"},
		"a/x/deep": nil,
		"a/y":      nil,
		"b":        nil,
		"c":        {"z"},
		"c/z":      nil,
	}
}

func TestWalkIsDepthFirstPreOrder(t *testing.T) {
	got := walkAll(fixtureTree(), StartAt(""))
	want := []string{"", "a", "a/x", "a/x/deep", "a/y", "b", "c", "c/z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("walk = %v, want %v", got, want)
	}
}

func TestWalkOfASubtreeStaysInIt(t *testing.T) {
	got := walkAll(fixtureTree(), StartAt("a"))
	want := []string{"a", "a/x", "a/x/deep", "a/y"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("walk = %v, want %v", got, want)
	}
}

// Resuming after any committed directory visits exactly the directories that
// come after it in the full walk: the property that makes a turn's end
// harmless (legacy: walk.go rebuild).
func TestResumeVisitsTheRestInOrder(t *testing.T) {
	tree := fixtureTree()
	full := walkAll(tree, StartAt(""))
	for i, cursor := range full {
		c := cursor
		// The cursor's own diff is committed, so its subdirectories come next.
		p := Resume("", &c, func(d string) []string { return tree[d] })
		var got []string
		for {
			d, ok := p.Next()
			if !ok {
				break
			}
			got = append(got, d)
			p.Descend(d, tree[d])
		}
		want := full[i+1:]
		if !reflect.DeepEqual(got, want) && (len(got) != 0 || len(want) != 0) {
			t.Fatalf("resume after %q = %v, want %v", cursor, got, want)
		}
	}
}

func TestResumeOutsideTheScopeStartsOver(t *testing.T) {
	tree := fixtureTree()
	cursor := "b"
	got := walkAll(tree, Resume("a", &cursor, func(d string) []string { return tree[d] }))
	want := []string{"a", "a/x", "a/x/deep", "a/y"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("walk = %v, want %v", got, want)
	}
	if got := walkAll(tree, Resume("", nil, func(d string) []string { return tree[d] })); got[0] != "" {
		t.Fatalf("no cursor begins at the scope, got %v", got)
	}
}

func TestResumeWithAnUnreadableAncestorSkipsIt(t *testing.T) {
	cursor := "a/x"
	p := Resume("", &cursor, func(d string) []string {
		if d == "" {
			return nil // the root cannot be listed
		}
		return fixtureTree()[d]
	})
	d, ok := p.Next()
	if !ok || d != "a/x/deep" {
		t.Fatalf("next = %q %v, want the cursor's own child", d, ok)
	}
}

func TestSizerHalvesAndDoubles(t *testing.T) {
	var s Sizer
	if s.Size() != 64 {
		t.Fatalf("start = %d", s.Size())
	}
	s.Observe(64, 20*time.Millisecond, 256)
	if s.Size() != 32 {
		t.Fatalf("after a slow batch = %d", s.Size())
	}
	s.Observe(32, time.Millisecond, 256)
	if s.Size() != 64 {
		t.Fatalf("after a fast full batch = %d", s.Size())
	}
	s.Observe(3, time.Millisecond, 256)
	if s.Size() != 64 {
		t.Fatalf("a fast short batch changes nothing, got %d", s.Size())
	}
	for i := 0; i < 10; i++ {
		s.Observe(s.Size(), time.Second, 256)
	}
	if s.Size() != minBatchRows {
		t.Fatalf("floor = %d", s.Size())
	}
	for i := 0; i < 10; i++ {
		s.Observe(s.Size(), 0, 256)
	}
	if s.Size() != 256 {
		t.Fatalf("ceiling = %d", s.Size())
	}
}

func TestSizerStaysInBounds(t *testing.T) {
	prop := func(took []uint16) bool {
		var s Sizer
		for _, ms := range took {
			s.Observe(s.Size(), time.Duration(ms%40)*time.Millisecond, 256)
			if s.Size() < minBatchRows || s.Size() > 256 {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPeriodicDelayStaysInTheJitterBand(t *testing.T) {
	interval := 100 * time.Second
	draw := drawer(7)
	for i := 0; i < 1000; i++ {
		d := PeriodicDelay(interval, draw)
		if d < interval*3/4 || d > interval*5/4 {
			t.Fatalf("delay %v is outside 3/4 to 5/4 of %v", d, interval)
		}
	}
	if got := PeriodicDelay(0, draw); got != 0 {
		t.Fatalf("no interval, no delay: %v", got)
	}
	if got := PeriodicDelay(interval, func(n int64) int64 { return 0 }); got != interval*3/4 {
		t.Fatalf("lowest draw = %v", got)
	}
	if got := PeriodicDelay(interval, func(n int64) int64 { return n }); got != interval*5/4 {
		t.Fatalf("highest draw = %v", got)
	}
}

func TestBatchScopeIsTheCommonAncestor(t *testing.T) {
	cases := []struct {
		events []string
		scope  string
	}{
		{[]string{"a/b/one.jpg"}, "a/b"},
		{[]string{"a/b/one.jpg", "a/b/two.jpg"}, "a/b"},
		{[]string{"a/b/one.jpg", "a/c/two.jpg"}, "a"},
		{[]string{"a/b/one.jpg", "top.jpg"}, ""},
		{[]string{"x/y/z/f.jpg", "x/y/g.jpg"}, "x/y"},
	}
	for _, c := range cases {
		var b Batch
		for _, e := range c.events {
			b.Add(e)
		}
		if got := b.Scope(); got != c.scope {
			t.Errorf("scope of %v = %q, want %q", c.events, got, c.scope)
		}
	}
}

func TestBatchPastTheLimitIsAFullScan(t *testing.T) {
	var b Batch
	for i := 0; i < WatchFullScanEvents; i++ {
		b.Add(fmt.Sprintf("a/d%d/f.jpg", i%3))
	}
	if b.Scope() == "" {
		t.Fatal("a batch at the limit is not yet a full scan")
	}
	b.Add("a/d0/g.jpg")
	if b.Scope() != "" {
		t.Fatalf("a batch past the limit scans %q, want the whole Repository", b.Scope())
	}
	var o Batch
	o.Add("a/f.jpg")
	o.Overflow()
	if o.Scope() != "" || o.Empty() {
		t.Fatal("an overflow is a full scan")
	}
	var e Batch
	if !e.Empty() {
		t.Fatal("a fresh batch is empty")
	}
}

// The scope of a batch contains every event it saw, whatever the order they
// arrived in: the batch never narrows a scan below an event.
func TestBatchScopeCoversEveryEvent(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	names := []string{"a", "b", "c"}
	for i := 0; i < 200; i++ {
		var events []string
		for n := r.IntN(6) + 1; n > 0; n-- {
			depth := r.IntN(3)
			p := ""
			for d := 0; d < depth; d++ {
				p = scan.Join(p, names[r.IntN(len(names))])
			}
			events = append(events, scan.Join(p, "f.jpg"))
		}
		var b Batch
		for _, e := range events {
			b.Add(e)
		}
		sorted := append([]string(nil), events...)
		sort.Strings(sorted)
		var rev Batch
		for j := len(sorted) - 1; j >= 0; j-- {
			rev.Add(sorted[j])
		}
		if b.Scope() != rev.Scope() {
			t.Fatalf("order changed the scope of %v: %q vs %q", events, b.Scope(), rev.Scope())
		}
		for _, e := range events {
			if !scan.Within(b.Scope(), e) {
				t.Fatalf("scope %q of %v does not cover %q", b.Scope(), events, e)
			}
		}
	}
}

func TestWatchedRelativeDropsWhatLumilioOwns(t *testing.T) {
	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"/repo/inbox/a.jpg", "inbox/a.jpg", true},
		{"/repo", "", false},
		{"/repo/.lumilio/cache/x", "", false},
		{"/repo/.lumiliorepo", "", false},
		{"/repo/.lumilio-tmp-123", "", false},
		{"/elsewhere/a.jpg", "", false},
		{"/repo/.lumilioroot-old/a.jpg", ".lumilioroot-old/a.jpg", true},
	}
	for _, c := range cases {
		got, ok := WatchedRelative("/repo", c.path)
		if got != c.want || ok != c.ok {
			t.Errorf("WatchedRelative(%q) = %q, %v; want %q, %v", c.path, got, ok, c.want, c.ok)
		}
	}
}
