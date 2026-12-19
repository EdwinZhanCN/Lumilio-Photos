package clock

import (
	"testing"
	"time"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestFakeTimersFireInInstantOrderAndNowFollows(t *testing.T) {
	f := NewFake(epoch)
	var got []time.Duration
	for _, secs := range []int{30, 10, 20, 10} {
		d := time.Duration(secs) * time.Second
		f.AfterFunc(d, func() {
			if want := epoch.Add(d); !f.Now().Equal(want) {
				t.Errorf("Now() inside the %v timer = %v", d, f.Now())
			}
			got = append(got, d)
		})
	}
	if f.Armed() != 4 {
		t.Fatalf("Armed = %d, want 4", f.Armed())
	}
	f.Advance(25 * time.Second)
	want := []time.Duration{10 * time.Second, 10 * time.Second, 20 * time.Second}
	if len(got) != len(want) {
		t.Fatalf("fired %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("fired %v, want %v", got, want)
		}
	}
	if !f.Now().Equal(epoch.Add(25*time.Second)) || f.Armed() != 1 {
		t.Fatalf("now %v armed %d", f.Now(), f.Armed())
	}
}

func TestFakeChannelTimerAndStop(t *testing.T) {
	f := NewFake(epoch)
	a, b := f.NewTimer(time.Second), f.NewTimer(2*time.Second)
	if !b.Stop() || b.Stop() {
		t.Fatal("Stop must report true once")
	}
	f.Advance(3 * time.Second)
	select {
	case at := <-a.C():
		if !at.Equal(epoch.Add(time.Second)) {
			t.Fatalf("fired at %v", at)
		}
	default:
		t.Fatal("timer a did not fire")
	}
	select {
	case <-b.C():
		t.Fatal("stopped timer fired")
	default:
	}
	if a.Stop() {
		t.Fatal("Stop of a fired timer reported true")
	}
}

func TestFakeNonPositiveTimerHasFiredAndIsNotArmed(t *testing.T) {
	f := NewFake(epoch)
	tm := f.NewTimer(0)
	ran := false
	f.AfterFunc(-time.Second, func() { ran = true })
	if f.Armed() != 0 || !ran {
		t.Fatalf("armed %d ran %v", f.Armed(), ran)
	}
	select {
	case <-tm.C():
	default:
		t.Fatal("zero timer did not fire")
	}
}

func TestFakeBlockUntilReturnsWhenArmed(t *testing.T) {
	f := NewFake(epoch)
	done := make(chan struct{})
	go func() { f.BlockUntil(2); close(done) }()
	f.NewTimer(time.Second)
	f.AfterFunc(time.Second, func() {})
	<-done
}
