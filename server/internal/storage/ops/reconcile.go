package ops

import (
	"errors"
	"fmt"
	"os"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// Reconcile is one pass of the `storage-reconciler` loop and of startup step 7
// (DESIGN 8.2): every Storage Location, then every Repository, is re-checked
// against what is on disk and the catalog is brought in line with it. One
// unreadable or busy target does not stop the others, and no target waits: its
// lease is taken `TryOnly`, so a lease that is free means no command is at work
// on a journal row of the target, which the pass then settles by the decision
// table of its kind (amendment 046). The error is every target's, joined.
func (s *Service) Reconcile(dl wait.Deadline) error {
	locations, err := s.cfg.Catalog.Locations(nil, dl)
	if err != nil {
		return fmt.Errorf("list storage locations: %w", err)
	}
	var errs []error
	for _, l := range locations {
		if err := s.reconcileLocation(dl, l.ID); err != nil {
			s.log.Warn("storage location reconcile failed", "location", l.ID.String(), "error", err)
			errs = append(errs, err)
		}
	}
	repos, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("list repositories: %w", err))...)
	}
	for _, r := range repos {
		if err := s.reconcileRepository(dl, r.ID); err != nil {
			s.log.Warn("repository reconcile failed", "repository", r.ID.String(), "error", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// incompleteOf lists the journal rows that name a target, oldest first.
func (s *Service) incompleteOf(dl wait.Deadline, targetType string, target id.ID) ([]storage.OperationRow, error) {
	rows, err := s.cfg.Catalog.IncompleteOperations(nil, dl)
	if err != nil {
		return nil, err
	}
	var out []storage.OperationRow
	for _, r := range rows {
		if r.TargetType == targetType && r.TargetID == target.String() {
			out = append(out, r)
		}
	}
	return out, nil
}

// settle recovers every incomplete journal row of a target under the lease the
// caller holds (a row whose command is gone: a deadline that passed after the
// catalog effect, a withdrawn write, a failed failure write). A row recovery
// cannot decide stays, and the target is then withheld (recovery_required).
func (s *Service) settle(dl wait.Deadline, lane Lane, lease *access.Lease, targetType string, target id.ID) error {
	rows, err := s.incompleteOf(dl, targetType, target)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		rec, ok := s.recovererOf(row.Kind)
		if !ok {
			errs = append(errs, fmt.Errorf("%w: unsupported operation kind %q", ErrLifecycleRecoveryRequired, row.Kind))
			continue
		}
		if err := rec(dl, lane, row, lease); err != nil {
			errs = append(errs, fmt.Errorf("operation %s (%s): %w", row.OperationID, row.Kind, err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) tryLease(spec access.Spec) (*access.Lease, bool) {
	l, err := s.cfg.Coordinator.AcquireLifecycle(wait.TryOnly.Start(s.cfg.Clock), spec)
	return l, err == nil
}

// reconcileRepository is one Repository's step of the pass. The reconciler
// takes only the lease, never a barrier: it writes reachability and the config
// cache and moves no path, so open handles stay valid and nothing waits for it.
func (s *Service) reconcileRepository(dl wait.Deadline, rid id.ID) error {
	cat := s.cfg.Catalog
	first, err := cat.Repository(nil, dl, rid)
	if err != nil || !first.Found {
		return err
	}
	lease, ok := s.tryLease(access.Spec{Location: first.Repo.Location, Repositories: []id.ID{rid}})
	if !ok {
		return nil // busy: the next pass retries
	}
	defer lease.Release()
	if err := s.settle(dl, Background, lease, "repository", rid); err != nil {
		s.log.Warn("repository journal recovery", "repository", rid.String(), "error", err)
	}
	// Re-read under the lease: a reconnect may have committed while the pass waited.
	cur, err := cat.Repository(nil, dl, rid)
	if err != nil || !cur.Found {
		return err
	}
	pending, err := s.incompleteOf(dl, "repository", rid)
	if err != nil {
		return err
	}
	// A maintenance flag no running journal owns has no owner: this pass, which
	// holds the lease, clears it (amendment 086).
	released := cur.Repo.Reachability == storage.ReachMaintenance && len(pending) == 0
	if cur.Repo.Reachability == storage.ReachMaintenance && !released {
		return nil
	}
	return s.reconcileRepo(dl, lease, cur.Repo, released)
}

func (s *Service) reconcileRepo(dl wait.Deadline, lease *access.Lease, r store.Repo, released bool) error {
	cat := s.cfg.Catalog
	sn := s.observe(r)
	if !sn.Known {
		s.log.Warn("repository path could not be read; reachability left unchanged", "repository", r.ID.String())
		return nil
	}
	if sn.Observed == store.SeenPresentValid {
		if _, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, r.Path); err != nil {
			if !errors.Is(err, access.ErrContended) {
				return fmt.Errorf("claim runtime ownership of %s: %w", r.ID, err)
			}
			sn.Observed = store.SeenOwnershipLost
		}
	}
	reached, err := cat.ReconcileRepository(Background, dl, r.ID, sn.Observed, released)
	if err != nil {
		return err
	}
	if released && reached.Changed {
		// The flag was cleared to active without looking at the disk: reconcile
		// again from the disk in the same pass, still under the lease, so the
		// row never reads `active` for a tree that is gone (amendment 086;
		// repository-reachability, `maintenance x reconcile-*`).
		cur, err := cat.Repository(nil, dl, r.ID)
		if err != nil || !cur.Found {
			return err
		}
		again := s.observe(cur.Repo)
		if !again.Known {
			return nil
		}
		if reached, err = cat.ReconcileRepository(Background, dl, r.ID, again.Observed, false); err != nil {
			return err
		}
		sn = again
	}
	if reached.Skipped || sn.Observed != store.SeenPresentValid || reached.Repo.Reachability != storage.ReachActive {
		return nil
	}
	// The marker on disk is authoritative for the cached config: a rename made
	// while the Repository was detached is not silently reverted.
	want := configJSON(sn.Marker)
	if reached.Repo.Name == sn.Marker.Name() && jsonEqual(reached.Repo.Config, want) {
		return nil
	}
	_, err = cat.UpdateRepository(Background, dl, r.ID, store.Update{
		Name: sn.Marker.Name(), Config: want, Owner: reached.Repo.DefaultOwner,
	})
	return err
}

// reconcileLocation is one Storage Location's step of the pass: its root marker
// against its row, with the same lease discipline as a Repository's.
func (s *Service) reconcileLocation(dl wait.Deadline, lid id.ID) error {
	cat := s.cfg.Catalog
	first, err := cat.Location(nil, dl, lid)
	if err != nil || !first.Found {
		return err
	}
	// The Location and its children: a relocation it settles holds them (amendment 480).
	spec, err := s.locationSpec(dl, lid)
	if err != nil {
		return err
	}
	lease, ok := s.tryLease(spec)
	if !ok {
		return nil
	}
	defer lease.Release()
	if err := s.settle(dl, Background, lease, "storage_location", lid); err != nil {
		s.log.Warn("storage location journal recovery", "location", lid.String(), "error", err)
	}
	cur, err := cat.Location(nil, dl, lid)
	if err != nil || !cur.Found {
		return err
	}
	pending, err := s.incompleteOf(dl, "storage_location", lid)
	if err != nil {
		return err
	}
	released := cur.Location.Status == storage.LocationStatusMaintenance && len(pending) == 0
	if cur.Location.Status == storage.LocationStatusMaintenance && !released {
		return nil
	}
	obs, name, known := s.observeLocation(cur.Location)
	if !known {
		return nil
	}
	res, err := cat.ReconcileLocation(Background, dl, lid, obs, name, released)
	if err != nil {
		return err
	}
	if released && !res.Skipped {
		again, name, known := s.observeLocation(res.Location)
		if !known {
			return nil
		}
		_, err = cat.ReconcileLocation(Background, dl, lid, again, name, false)
	}
	return err
}

// observeLocation is the read of a registered Location root: absent when the
// path is missing, a bad marker when it is not this Location's, healthy
// otherwise; a path that cannot be read decides nothing.
func (s *Service) observeLocation(l storage.Location) (store.Observation, string, bool) {
	info, err := os.Stat(l.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return store.ObservedAbsent, "", true
	case err != nil:
		return 0, "", false
	case !info.IsDir():
		return store.ObservedAbsent, "", true
	}
	rd := s.cfg.Lifecycle.ReadRootMarker(l.Path)
	switch rd.State {
	case repofs.MarkerValid:
		if rd.Marker.ID() != l.ID {
			return store.ObservedBadMarker, "", true
		}
		return store.ObservedHealthy, rd.Marker.Name(), true
	case repofs.MarkerPermissionDenied, repofs.MarkerUnknown:
		return 0, "", false
	case repofs.MarkerAbsent, repofs.MarkerCorrupt, repofs.MarkerUnsupportedVersion:
		return store.ObservedBadMarker, "", true
	}
	return 0, "", false
}
