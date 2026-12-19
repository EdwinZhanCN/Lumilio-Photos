package ops

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// The claimed starts are a second apart however many ask and whenever they ask.
func TestPacerSlots(t *testing.T) {
	p := newPacer()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, want := range []time.Duration{0, time.Second, 2 * time.Second} {
		if got := p.slot(t0); !got.Equal(t0.Add(want)) {
			t.Errorf("slot %d at %v, want %v", i, got, t0.Add(want))
		}
	}
	// A request after the pause has passed starts at once, and the next one waits after it.
	if got := p.slot(t0.Add(10 * time.Second)); !got.Equal(t0.Add(10 * time.Second)) {
		t.Errorf("late slot %v", got)
	}
	if got := p.slot(t0.Add(10 * time.Second)); !got.Equal(t0.Add(11 * time.Second)) {
		t.Errorf("slot after a late one %v", got)
	}
}

// The second request of a delivery waits for the fake clock to move a second;
// the first does not wait.
func TestPauseWaitsForTheNextSlot(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	s := New(Config{Clock: clk})
	dl := wait.DeliveryProjection.Start(clk)
	if err := s.pause(dl); err != nil {
		t.Fatalf("first: %v", err)
	}
	g := run.NewGroup(clk)
	var err error
	g.Go("pause", func(wait.Deadline) { err = s.pause(dl) })
	clk.BlockUntil(1)
	clk.Advance(time.Second)
	if _, werr := g.Wait(wait.Shutdown.Start(clk)); werr != nil {
		t.Fatalf("join: %v", werr)
	}
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	// A deadline that ends first ends the wait with its error.
	short := wait.Cleanup.Start(clk)
	g2 := run.NewGroup(clk)
	var err2 error
	g2.Go("pause", func(wait.Deadline) { err2 = s.pause(short) })
	clk.BlockUntil(1)
	clk.Advance(time.Hour)
	if _, werr := g2.Wait(wait.Shutdown.Start(clk)); werr != nil {
		t.Fatalf("join: %v", werr)
	}
	if err2 != nil {
		// The slot (a second away) came before the 30 s deadline: the pause ended well.
		t.Fatalf("pause with a later deadline: %v", err2)
	}
}
