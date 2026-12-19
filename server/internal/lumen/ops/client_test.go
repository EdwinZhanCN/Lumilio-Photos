package ops

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
)

func TestDisabledClient(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var c Client = Disabled{Clock: clock.NewFake(now)}
	var dl wait.Deadline
	img, _ := lumen.NewEncodedImage([]byte{1}, "image/jpeg")
	checks := map[string]error{}
	_, checks["EmbedText"] = c.EmbedText(dl, "x", "")
	_, checks["EmbedImage"] = c.EmbedImage(dl, img, "")
	_, checks["ClassifySpecies"] = c.ClassifySpecies(dl, img, 3)
	_, checks["RecognizeFaces"] = c.RecognizeFaces(dl, img)
	_, checks["OCR"] = c.OCR(dl, img)
	for name, err := range checks {
		if !errors.Is(err, lumen.ErrDisabled) {
			t.Errorf("%s = %v, want lumen.ErrDisabled", name, err)
		}
	}
	for _, task := range lumen.Tasks {
		if c.Available(task) {
			t.Errorf("task %s available on the disabled client", task)
		}
	}
	s := c.Snapshot()
	if s.State != lumen.StateDisabled || !s.CapturedAt.Equal(now) || len(s.Backends) != 1 || s.Backends[0].Source != "lumen" ||
		s.Backends[0].State != lumen.StateDisabled || s.Nodes == nil || len(s.Nodes) != 0 {
		t.Fatalf("snapshot = %+v", s)
	}
}
