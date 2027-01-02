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

// errNoNode is an enrichment that no connected Lumi node can do: it waits for
// one and is no failure of the Asset.
var errNoNode = errors.New("pipeline: no connected node offers what the enrichment needs")

// served is ml with only the capabilities a connected node offers now.
func (s *Service) served(ml settings.ML) settings.ML {
	ml.SemanticEnabled = ml.SemanticEnabled && s.cfg.Lumen.Available(lumen.TaskSemanticImageEmbed)
	ml.OCREnabled = ml.OCREnabled && s.cfg.Lumen.Available(lumen.TaskOCR)
	ml.BioCLIPEnabled = ml.BioCLIPEnabled && s.cfg.Lumen.Available(lumen.TaskSpeciesClassify)
	ml.FaceEnabled = ml.FaceEnabled && s.cfg.Lumen.Available(lumen.TaskFaceRecognition)
	return ml
}

// holdOf is which Assets wait: those with something turned on for them of which
// nothing is served. While a node serves a part, the enrichment does that part,
// and Reindex reads the rest once there is a node for it. Species are of bio
// albums only, so they hold no Asset.
func holdOf(ml, served settings.ML) pipeline.Hold {
	photos := func(m settings.ML) bool { return m.SemanticEnabled || m.OCREnabled || m.FaceEnabled }
	videos := func(m settings.ML) bool { return m.SemanticEnabled && m.VideoSemanticEnabled }
	return pipeline.Hold{Photos: photos(ml) && !photos(served), Videos: videos(ml) && !videos(served)}
}

func (s *Service) hold(q db.Query) (pipeline.Hold, error) {
	v, err := mlSettings.Get()(q)
	if err != nil {
		return pipeline.Hold{}, fmt.Errorf("load ML settings: %w", err)
	}
	return holdOf(v.Settings.ML, s.served(v.Settings.ML)), nil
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
