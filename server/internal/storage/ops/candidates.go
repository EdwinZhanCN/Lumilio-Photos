package ops

import (
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/policy"
)

// ErrResolution is a candidate resolution the commands do not accept.
var ErrResolution = fmt.Errorf("unsupported repository candidate resolution")

// candidateTarget is the part of an open or resolve both make: the direct child
// of the Default Storage Location, assessed and re-observed in this request and
// admitted by the consent gate before any journal or file (legacy:
// admitCandidateTarget; DESIGN 11, "Where DecideRisk runs").
func (s *Service) candidateTarget(dl wait.Deadline, req Request, directory, action string, c Consent) (Assessed, storage.Location, bool, error) {
	if err := ValidateDirectory(directory); err != nil {
		return Assessed{}, storage.Location{}, false, err
	}
	loc, err := s.locationFor(dl, id.ID{})
	if err != nil {
		return Assessed{}, storage.Location{}, false, err
	}
	target, err := s.assess(dl, policy.IntentOpenRepository, loc, directory)
	if err != nil {
		return Assessed{}, storage.Location{}, false, err
	}
	c.TargetID, c.TargetName = directory, directory
	risks, err := s.AdmitTarget(dl, req, action, c, target)
	if err != nil {
		return Assessed{}, storage.Location{}, false, err
	}
	return target, loc, len(risks) > 0, nil
}

// hostOwnerID is the Host Owner an opened or resolved candidate belongs to;
// without one the command is refused (legacy: candidateOwner). Both refusals
// are a HostOwnerError.
func (s *Service) hostOwnerID(dl wait.Deadline) (*int64, error) {
	hu, err := s.cfg.Catalog.HostOwner(nil, dl)
	if err != nil {
		return nil, &HostOwnerError{Err: err}
	}
	if hu == 0 {
		return nil, &HostOwnerError{Err: ErrNoHostOwner}
	}
	v := int64(hu)
	return &v, nil
}

func (s *Service) markerAt(path string) (repofs.RepoMarker, error) {
	rd := s.cfg.Lifecycle.ReadRepoMarker(path)
	if rd.State != repofs.MarkerValid {
		return repofs.RepoMarker{}, fmt.Errorf("%w: load repository candidate marker: it reads %s", ErrRepositoryMarkerInvalid, rd.State)
	}
	return rd.Marker, nil
}

// probeOwnership takes the runtime lock of a candidate's path and gives it back:
// the command's own claim comes later, under its lease. A path whose lock cannot
// be taken is ErrOwnershipUnavailable.
func (s *Service) probeOwnership(dl wait.Deadline, loc id.ID, path string) error {
	lease, err := s.acquire(dl, access.Spec{Location: loc})
	if err != nil {
		return err
	}
	defer lease.Release()
	c, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrOwnershipUnavailable, err)
	}
	if c.Took() {
		if _, err := s.cfg.Coordinator.Release(lease, access.KindRepository, path); err != nil {
			return err
		}
	}
	return nil
}

// OpenCandidate opens a valid `.lumiliorepo` of the Default Storage Location by
// its portable directory name (legacy: OpenDefaultRepositoryCandidate,
// OpenRepository). The repository-private state of its prior registration is
// preserved by class under a recovery receipt and the Repository is registered
// with a fresh private tree; original media and the marker are never moved.
func (s *Service) OpenCandidate(dl wait.Deadline, req Request, directory string, c Consent) (Registered, error) {
	// The directory name is checked, then the Host Owner is resolved, before
	// any assessment or audit (legacy: api/storage/candidates.go:79-82).
	if err := ValidateDirectory(directory); err != nil {
		return Registered{}, err
	}
	ownerID, err := s.hostOwnerID(dl)
	if err != nil {
		return Registered{}, err
	}
	target, loc, risky, err := s.candidateTarget(dl, req, directory, storage.KindOpenRepository, c)
	if err != nil {
		return Registered{}, err
	}
	// The old open claimed the path's runtime ownership first, which a folder
	// that is not there cannot give, and which leaves its lock file in a folder
	// the open then refuses (legacy: OpenRepository, claimRuntimeStoragePath).
	if err := s.probeOwnership(dl, loc.ID, target.Path); err != nil {
		return Registered{}, err
	}
	m, err := s.markerAt(target.Path)
	if err != nil {
		return Registered{}, err
	}
	// The old open validated the tree before it looked at the identity: a marker
	// with no private tree beside it is no repository to open (legacy:
	// OpenRepository, validateRepository).
	if !s.treeUsable(target.Path) {
		return Registered{}, fmt.Errorf("invalid repository at %s: its private tree or inbox is missing or unusable", target.Path)
	}
	return s.register(dl, req, &registration{
		kind: storage.KindOpenRepository, rid: m.ID(), prev: m.ID(), event: repofs.EventOpen,
		p: registerPayload{
			Path: target.Path, StorageLocationID: loc.ID.String(), OwnerID: ownerID,
			Role: string(storage.RoleRegular), RiskConfirmation: risky,
		},
	})
}

// ResolveCandidate applies a moved-original (`update_location`) or
// independent-copy (`add_separate`) decision to a same-identity direct child
// (legacy: ResolveDefaultRepositoryCandidate). The first is a reconnect, admitted
// by policy.DecideReconnect; the second registers the tree under a fresh identity.
func (s *Service) ResolveCandidate(dl wait.Deadline, req Request, directory, resolution string, c Consent) (Registered, error) {
	resolution = strings.TrimSpace(resolution)
	ownerID, err := s.hostOwnerID(dl)
	if err != nil {
		return Registered{}, err
	}
	action := "update_repository_location"
	if resolution == "add_separate" {
		action = storage.KindRegisterRepositoryCopy
	}
	target, loc, risky, err := s.candidateTarget(dl, req, directory, action, c)
	if err != nil {
		return Registered{}, err
	}
	m, err := s.markerAt(target.Path)
	if err != nil {
		return Registered{}, err
	}
	reg, err := s.cfg.Catalog.Repository(nil, dl, m.ID())
	if err != nil {
		return Registered{}, err
	}
	if !reg.Found {
		return Registered{}, fmt.Errorf("load registered repository identity: %w", storage.ErrRepositoryNotFound)
	}
	switch resolution {
	case "update_location":
		got, err := s.ReconnectRepository(dl, req, reg.Repo.ID, ReconnectDest{
			Location: loc.ID, Path: target.Path, Confirmation: "update_location", RiskConfirmation: risky,
		})
		return Registered(got), err
	case "add_separate":
		return s.register(dl, req, &registration{
			kind: storage.KindRegisterRepositoryCopy, copy: true, rid: s.cfg.IDs.New(), prev: m.ID(), event: repofs.EventRegisterCopy,
			p: registerPayload{
				Path: target.Path, StorageLocationID: loc.ID.String(), OwnerID: ownerID,
				Role: string(storage.RoleRegular), RiskConfirmation: risky,
			},
		})
	}
	return Registered{}, fmt.Errorf("%w %q", ErrResolution, resolution)
}
