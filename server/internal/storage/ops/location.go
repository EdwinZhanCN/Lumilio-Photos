package ops

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
)

// DetachLocation removes the registration of an empty, idle, external Storage
// Location; its files are kept (legacy: storage/storage_locations.go
// DeleteStorageLocation). The command is a barrier operation on the Location
// under its exclusive lease and is not journaled: the barrier is in memory, and
// a catalog `maintenance` status would outlive a crash with nothing to settle
// it. The refusal while a running journal names the Location is the ops
// layer's (compose.DetachLocation), and the old order of refusals is kept: the
// default is not removable, a Location with a Repository is in use, one with a
// running journal is busy.
func (s *Service) DetachLocation(dl wait.Deadline, req Request, lid id.ID) error {
	found, err := s.cfg.Catalog.Location(nil, dl, lid)
	if err != nil {
		return err
	}
	if !found.Found {
		return storage.ErrStorageLocationNotFound
	}
	if found.Location.Kind != storage.LocationKindExternal {
		return storage.ErrStorageLocationNotRemovable
	}
	lease, err := s.acquire(dl, access.Spec{Location: lid, LocationExclusive: true})
	if err != nil {
		return err
	}
	defer lease.Release()
	barrier := s.cfg.Coordinator.EnterLocation(lid)
	defer barrier.Leave()
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		return fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
	}
	// The row is read again under the lease: it may have changed while the
	// command waited for it.
	cur, err := s.cfg.Catalog.Location(nil, dl, lid)
	if err != nil {
		return err
	}
	if !cur.Found {
		return storage.ErrStorageLocationNotFound
	}
	imp, err := s.locationImpact(dl, nil, cur.Location)
	if err != nil {
		return err
	}
	if imp.RepositoryCount != 0 {
		return storage.ErrStorageLocationInUse
	}
	if imp.ActiveOps != 0 {
		return fmt.Errorf("%w: Storage Location has an active lifecycle operation", storage.ErrRepositoryBusy)
	}
	err = s.cfg.Catalog.DetachLocation(Foreground, dl, compose.LocationDetach{
		Location: lid, Name: cur.Location.Name, Path: cur.Location.Path,
		Audit: storage.AuditInput{Actor: req.Actor, ActorUserID: req.ActorUserID, HostInstanceID: s.host(req), RequestID: req.RequestID},
	})
	if err != nil {
		return err
	}
	if err := barrier.Commit(); err != nil {
		s.log.Warn("location detach barrier commit", "location", lid.String(), "error", err)
	}
	if _, err := s.cfg.Coordinator.Release(lease, access.KindStorageLocation, cur.Location.Path); err != nil {
		s.log.Warn("location detach ownership release", "location", lid.String(), "error", err)
	}
	s.log.Info("storage location detached", "storage_location_id", lid.String(), "storage_location_name", cur.Location.Name)
	return nil
}
