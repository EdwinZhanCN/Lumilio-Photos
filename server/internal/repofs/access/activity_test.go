package access

import (
	"errors"
	"testing"
)

func TestActivityIsLiveInsideFnAndGoneAfter(t *testing.T) {
	co, _ := fixture()
	if co.ActivityRunning() || co.ActivityLive("sidecar-studio:1") {
		t.Fatal("live before registration")
	}
	ran := false
	err := co.WithActivity("sidecar-studio:1", func() error {
		ran = true
		if !co.ActivityRunning() {
			t.Error("no activity runs")
		}
		if !co.ActivityLive("sidecar-studio:1") {
			t.Error("not live inside fn")
		}
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("err = %v, ran = %v", err, ran)
	}
	if co.ActivityLive("sidecar-studio:1") {
		t.Error("still live after fn returned")
	}
}

func TestActivityIsGoneAfterAnError(t *testing.T) {
	co, _ := fixture()
	boom := errors.New("boom")
	if err := co.WithActivity("h", func() error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if co.ActivityLive("h") {
		t.Error("live after fn failed")
	}
	if err := co.WithActivity("h", func() error { return nil }); err != nil {
		t.Errorf("the holder could not register again: %v", err)
	}
}

func TestActivityIsGoneAfterAPanic(t *testing.T) {
	co, _ := fixture()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not propagate")
			}
		}()
		_ = co.WithActivity("h", func() error {
			var xs = make([]int, 1)
			i := len(xs)
			_ = xs[i] // a runtime panic
			return nil
		})
	}()
	if co.ActivityLive("h") {
		t.Error("live after fn panicked")
	}
}

func TestActivityRefusesEmptyAndDuplicateHoldersBeforeFn(t *testing.T) {
	co, _ := fixture()
	ran := false
	if err := co.WithActivity("", func() error { ran = true; return nil }); !errors.Is(err, ErrHolder) || ran {
		t.Errorf("empty holder: err = %v, ran = %v", err, ran)
	}
	err := co.WithActivity("h", func() error {
		inner := co.WithActivity("h", func() error { ran = true; return nil })
		if !errors.Is(inner, ErrHolder) || ran {
			t.Errorf("duplicate holder: err = %v, ran = %v", inner, ran)
		}
		if !co.ActivityLive("h") {
			t.Error("a refused duplicate unregistered the first holder")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if co.ActivityLive("h") {
		t.Error("live after the outer fn returned")
	}
}

func TestActivityHoldersAreIndependent(t *testing.T) {
	co, _ := fixture()
	err := co.WithActivity("a", func() error {
		if err := co.WithActivity("b", func() error {
			if !co.ActivityLive("a") || !co.ActivityLive("b") {
				t.Error("both holders should be live")
			}
			return nil
		}); err != nil {
			return err
		}
		if !co.ActivityLive("a") || co.ActivityLive("b") {
			t.Error("b's return changed a")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if co.ActivityLive("a") || co.ActivityLive("b") {
		t.Error("a holder outlived its fn")
	}
}
