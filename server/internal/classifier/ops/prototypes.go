package ops

import (
	"fmt"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
)

// RunPrototypes is the loop classifier-prototypes (DESIGN 8.2 "The prototype
// build", amendment 565; legacy: buildClassifierPrototypes, app.go:1527-1566).
// With the integration off it returns at once. Otherwise, within one window of
// ClassifierPrototypes from its start, it looks for the semantic text-embed
// task at once and then every PrototypeRetry; when the task is there it runs a
// pass, and the first pass that succeeds ends the loop. A failed pass is
// logged and retried at the next tick. When the window ends the loop logs the
// old timeout and returns; when the stop ends it, it returns.
func (s *Service) RunPrototypes(stop wait.Deadline) {
	if !s.cfg.Enabled {
		return
	}
	window := stop.Within(wait.ClassifierPrototypes)
	var never wait.Signal
	w := never.Waiter()
	for {
		start := s.cfg.Clock.Now()
		if s.cfg.Lumen.Available(lumen.TaskSemanticTextEmbed) {
			err := s.pass(window)
			if err == nil {
				return
			}
			s.log.Warn("failed to build classifier prototypes; retrying", "error", err)
		}
		// Nothing notifies the signal: the wait ends at the next tick, or
		// at once when the pass ran past it (the old ticker's buffered
		// tick), or when the window or the stop ends.
		_ = w.Wait(window.Until(start.Add(PrototypeRetry)))
		if stop.Err() != nil {
			return
		}
		if err := window.Err(); err != nil {
			s.log.Warn("timed out building classifier prototypes", "error", err)
			return
		}
	}
}

// pass is the old EnsurePrototypes without its own availability check, which
// the loop's is (CS:145-194): the background prototype, kept in the cell at
// once; then each enabled definition that is not current for its model gets
// its prototypes built and saved, each failure logged and the definition
// skipped (a negative failure saves it without one); then the scored
// definitions are dropped. A background build or a definitions read that
// fails is the pass's error. Every wait is a child of window.
func (s *Service) pass(window wait.Deadline) error {
	background, model, err := s.prototype(window, classifier.BackgroundPrompts)
	if err != nil {
		return fmt.Errorf("build background prototype: %w", err)
	}
	cell.Do(s.memo, func(m *memo) struct{} {
		m.background = background
		return struct{}{}
	})
	defs, err := s.cfg.Catalog.Enabled(window)
	if err != nil {
		return fmt.Errorf("load classifier definitions: %w", err)
	}
	for _, d := range defs {
		if d.Current(model) {
			continue
		}
		pos, posModel, err := s.prototype(window, d.PositivePrompts)
		if err != nil {
			s.log.Warn("zero-shot classifier: build positive prototype failed", "slug", d.Slug, "error", err)
			continue
		}
		var neg []float32
		if len(d.NegativePrompts) > 0 {
			neg, _, err = s.prototype(window, d.NegativePrompts)
			if err != nil {
				s.log.Warn("zero-shot classifier: build negative prototype failed", "slug", d.Slug, "error", err)
				neg = nil
			}
		}
		if err := s.cfg.Catalog.SavePrototypes(window, d.ID, pos, neg, posModel); err != nil {
			s.log.Warn("zero-shot classifier: persist prototype failed", "slug", d.Slug, "error", err)
			continue
		}
		s.log.Info("zero-shot classifier: built prototype", "slug", d.Slug, "model", posModel, "dim", len(pos))
	}
	cell.Do(s.memo, func(m *memo) struct{} {
		m.defs, m.loaded = nil, false
		return struct{}{}
	})
	return nil
}
