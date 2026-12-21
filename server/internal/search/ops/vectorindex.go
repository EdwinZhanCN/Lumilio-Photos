package ops

import (
	"errors"
	"runtime"
	"time"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
)

// VectorIndexInterval is how often the vector-index loop looks for a due
// step of the semantic vector index's size policy.
const VectorIndexInterval = 30 * time.Second

// RunVectorIndex is the vector-index loop of step 8: at its start and every
// VectorIndexInterval, the semantic vector index's due step (MaintainVectors).
// An error is logged and the loop goes on; it ends with the generation.
func (s *Service) RunVectorIndex(stop wait.Deadline) {
	var never wait.Signal
	w := never.Waiter()
	for {
		if err := s.MaintainVectors(stop); err != nil {
			if stop.Err() != nil {
				return
			}
			s.log.Warn("semantic vector index maintenance failed", "err", err)
		}
		if err := w.Wait(stop.Until(s.cfg.Clock.Now().Add(VectorIndexInterval))); err != nil && !errors.Is(err, wait.ErrTimeout) {
			return
		}
		if stop.Err() != nil {
			return
		}
	}
}

// MaintainVectors takes the semantic vector index's due step once: nothing
// when the row is not pending; a training on the reader first when the step
// trains (search.NeedsTraining), whose failure is the flat rebuild (E8); then
// the step in one write transaction, which installs the model only if the
// population is still the one it was trained on (E9 otherwise).
func (s *Service) MaintainVectors(dl wait.Deadline) error {
	row, err := s.cfg.Catalog.VectorRow(dl)
	if err != nil {
		return err
	}
	if !row.Pending {
		return nil
	}
	t := search.Training{Outcome: search.TrainDeferred}
	if search.NeedsTraining(row) {
		started := s.cfg.Clock.Now()
		t, err = s.cfg.Catalog.TrainVectors(dl, runtime.GOMAXPROCS(0))
		switch {
		case err != nil && dl.Err() != nil:
			return err
		case err != nil:
			s.log.Warn("semantic vector index training failed; rebuilding it flat", "rows", row.RowCount, "err", err)
			t = search.Training{Outcome: search.TrainFailed}
		default:
			s.log.Info("semantic vector index trained", "rows", t.Rows, "config", t.Config, "duration", s.cfg.Clock.Now().Sub(started))
		}
	}
	m, err := s.cfg.Catalog.MaintainVectors(dl, t)
	if err != nil {
		return err
	}
	if m.Write {
		s.log.Info("semantic vector index step", "event", string(m.Event), "mode", m.Mode, "rows", row.RowCount)
	}
	return nil
}
