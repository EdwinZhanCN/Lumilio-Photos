package ops

import (
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/work"
)

// Location is the handler of the group location (machine location-projection;
// legacy: pipelineRuntime.prepareProjection kind location,
// macro_boundary_workers.go:96-115): it plans one bounded turn of the scope
// named by the delivery from one snapshot, commits it in one transaction and,
// when the plan was cut, asks to run again after the shortest delay. A scope
// that is gone, published or moved on is stale and nothing is done.
func (s *Service) Location(dl wait.Deadline, d work.Delivery) work.Outcome {
	key, err := place.ParseLocationKey(d.Key)
	if err != nil {
		return work.Cancel(err)
	}
	prepared, err := s.cfg.Catalog.Prepare(dl, key, s.cfg.IDs.New)
	if err != nil {
		return outcomeOf(err)
	}
	if prepared.Noop {
		return work.Stale()
	}
	res, err := s.cfg.Catalog.CommitLocation(dl, prepared, uint64(key.Source))
	if err != nil {
		return outcomeOf(err)
	}
	if !prepared.Turn.Complete {
		return work.More(0)
	}
	if res.Outcome == place.CommitApplied {
		return work.Done()
	}
	return work.Stale()
}
