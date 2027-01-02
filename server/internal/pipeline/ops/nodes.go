package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/settings"
)

// errNoNode is an enrichment that something turned on for it has no connected
// Lumi node for: it waits for one and is no failure of the Asset.
var errNoNode = errors.New("pipeline: no connected node offers something the enrichment needs")

// holdOf is which Assets wait under ml. An enrichment is acknowledged once, so a
// part left out would never be read: it waits until every capability turned on
// for the Asset is offered, also while a node is still loading its models.
// Turning the capability off lets it go on. Species are of bio albums only, so
// they hold no Asset: a node that lacks them is a failure of the stage.
func (s *Service) holdOf(ml settings.ML) pipeline.Hold {
	missing := func(on bool, task string) bool { return on && !s.cfg.Lumen.Available(task) }
	semantic := missing(ml.SemanticEnabled, lumen.TaskSemanticImageEmbed)
	return pipeline.Hold{
		Photos: semantic || missing(ml.OCREnabled, lumen.TaskOCR) || missing(ml.FaceEnabled, lumen.TaskFaceRecognition),
		Videos: semantic && ml.VideoSemanticEnabled,
	}
}

func (s *Service) hold(q db.Query) (pipeline.Hold, error) {
	v, err := mlSettings.Get()(q)
	if err != nil {
		return pipeline.Hold{}, fmt.Errorf("load ML settings: %w", err)
	}
	return s.holdOf(v.Settings.ML), nil
}

// Hold is which Assets wait for a Lumi node now, for the processing monitor.
func (s *Service) Hold(r *catalog.Reader, dl wait.Deadline) (pipeline.Hold, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), s.hold)
}

// unserved is err, the failure of an inference call, or errNoNode when the last
// node that offered the task has gone.
func (s *Service) unserved(task string, err error) error {
	if s.cfg.Lumen.Available(task) {
		return err
	}
	return fmt.Errorf("%w: %w", errNoNode, err)
}
