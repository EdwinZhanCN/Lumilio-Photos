package cell

import (
	"sync"
	"testing"
)

func TestDoRunsAloneOnTheValue(t *testing.T) {
	c := New(0)
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				Do(c, func(n *int) struct{} { *n++; return struct{}{} })
			}
		}()
	}
	wg.Wait()
	if got := Do(c, func(n *int) int { return *n }); got != 6400 {
		t.Fatalf("count = %d, want 6400 (lost update)", got)
	}
}

func TestDoReleasesOnPanic(t *testing.T) {
	c := New("a")
	func() {
		defer func() { _ = recover() }()
		Do(c, func(s *string) int { *s = "b"; panic("x") })
	}()
	if got := Do(c, func(s *string) string { return *s }); got != "b" {
		t.Fatalf("got %q", got)
	}
}
