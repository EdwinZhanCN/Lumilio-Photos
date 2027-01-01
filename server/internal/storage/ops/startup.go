package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// Startup is what internal/app drives at start (DESIGN 8.2). It is an interface
// without a Repository create: a start on an empty state leaves no Repository
// row (INV-01), and `*Service` is the one implementation.
type Startup interface {
	// Claim is step 2: runtime ownership of every registered path.
	Claim(dl wait.Deadline) error
	// Recover is step 4: storage commands recovered, orphaned maintenance
	// released; then the bootstrap of the Default Storage Location.
	Recover(dl wait.Deadline) error
	// RecoverWork is slot 5.2: layout repair and the `work/` recovery.
	RecoverWork(dl wait.Deadline) error
	// Reconcile is step 7: reachability once.
	Reconcile(dl wait.Deadline) error
}

var _ Startup = (*Service)(nil)

// Errors of the bootstrap of the Default Storage Location; internal/app wraps
// them into its startup failures (the code names the way out).
var (
	// ErrDefaultMigrationRejected: storage.path differs from the registered
	// Default Storage Location and does not prove its identity.
	ErrDefaultMigrationRejected = errors.New("default Storage Location migration rejected")
	// ErrDefaultUnavailable: a fresh install could not create or claim its
	// Default Storage Location.
	ErrDefaultUnavailable = errors.New("default Storage Location unavailable")
)

// Claim claims runtime ownership of every registered Storage Location and
// Repository path (`runtime-storage-ownership`, startup step 2). A path another
// process owns is not claimed: its Repository is written `offline` and startup
// goes on.
func (s *Service) Claim(dl wait.Deadline) error {
	locs, err := s.cfg.Catalog.Locations(nil, dl)
	if err != nil {
		return err
	}
	for _, l := range locs {
		if _, err := s.cfg.Coordinator.ClaimBoot(access.KindStorageLocation, l.Path); err != nil {
			// A Location root that is absent or owned elsewhere is reconciled in step 7.
			s.log.Warn("storage location claim", "location", l.ID.String(), "error", err)
		}
	}
	repos, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return err
	}
	for _, r := range repos {
		if _, err := s.cfg.Coordinator.ClaimBoot(access.KindRepository, r.Path); err != nil {
			if errors.Is(err, access.ErrContended) {
				if _, werr := s.cfg.Catalog.ReconcileRepository(Background, dl, r.ID, store.SeenOwnershipLost, false); werr != nil {
					s.log.Warn("repository ownership lost", "repository", r.ID.String(), "error", werr)
				}
				continue
			}
			s.log.Warn("repository claim", "repository", r.ID.String(), "error", err)
		}
	}
	return nil
}

// Recover recovers storage commands, oldest first (DESIGN 8.2 step 4): every
// `running` row and every `failed / rollback_required` row, each under the
// lease of its target. A journal recovery cannot decide stays as it is and
// startup goes on in degraded mode: every action on that target is refused
// `recovery_required` until it is settled. Then every maintenance flag no
// running journal owns is released, and the Default Storage Location is
// bootstrapped (no Repository is created, INV-01).
func (s *Service) Recover(dl wait.Deadline) error {
	rows, err := s.cfg.Catalog.IncompleteOperations(nil, dl)
	if err != nil {
		return fmt.Errorf("list incomplete storage operations: %w", err)
	}
	for _, row := range rows {
		s.recoverAtStart(dl, row)
	}
	if err := s.releaseOrphans(dl); err != nil {
		return err
	}
	return s.bootstrapDefault(dl)
}

func (s *Service) recoverAtStart(dl wait.Deadline, row storage.OperationRow) {
	rec, ok := s.recovererOf(row.Kind)
	if !ok {
		s.log.Warn("storage operation of an unsupported kind stays running", "operation", row.OperationID, "kind", row.Kind)
		return
	}
	spec, ok := s.specOf(dl, row)
	if !ok {
		s.log.Warn("storage operation names no known target", "operation", row.OperationID, "kind", row.Kind)
		return
	}
	lease, ok := s.tryLease(spec)
	if !ok {
		s.log.Warn("storage operation target is busy at start", "operation", row.OperationID)
		return
	}
	defer lease.Release()
	if err := rec(dl, Background, row, lease); err != nil {
		s.log.Warn("storage operation recovery left the row as it is", "operation", row.OperationID, "kind", row.Kind, "error", err)
	}
}

// specOf is the lease spec of the target a row names: a Repository with its
// Location shared, a Storage Location exclusive with its children.
func (s *Service) specOf(dl wait.Deadline, row storage.OperationRow) (access.Spec, bool) {
	target, err := id.Parse(row.TargetID)
	if err != nil {
		return access.Spec{}, false
	}
	switch row.TargetType {
	case "storage_location":
		// The Location and its children: the row may be a relocation (amendment 480).
		spec, err := s.locationSpec(dl, target)
		return spec, err == nil
	case "repository":
		found, err := s.cfg.Catalog.Repository(nil, dl, target)
		if err != nil || !found.Found {
			// A row whose Repository is gone (a detach that committed): the
			// lease of the id alone is enough for the decision table.
			return access.Spec{Repositories: []id.ID{target}}, true
		}
		return access.Spec{Location: found.Repo.Location, Repositories: []id.ID{target}}, true
	}
	return access.Spec{}, false
}

// releaseOrphans ends every maintenance no running journal owns (legacy:
// storage/lifecycle_operation.go:594-618). The reachability the disk shows is
// written by step 7.
func (s *Service) releaseOrphans(dl wait.Deadline) error {
	cat := s.cfg.Catalog
	incomplete, err := cat.IncompleteOperations(nil, dl)
	if err != nil {
		return err
	}
	named := map[string]bool{}
	for _, r := range incomplete {
		named[r.TargetType+"/"+r.TargetID] = true
	}
	repos, err := cat.Repositories(nil, dl)
	if err != nil {
		return err
	}
	for _, r := range repos {
		// A child of a Location whose relocation journal is still open is that
		// journal's too: it entered maintenance with the Location (amendment 480).
		if r.Reachability != storage.ReachMaintenance || named["repository/"+r.ID.String()] || named["storage_location/"+r.Location.String()] {
			continue
		}
		if _, err := cat.EndMaintenance(Background, dl, r.ID, storage.ReachActive, store.EndByRecovery); err != nil {
			return fmt.Errorf("release orphaned maintenance of repository %s: %w", r.ID, err)
		}
	}
	locs, err := cat.Locations(nil, dl)
	if err != nil {
		return err
	}
	for _, l := range locs {
		if l.Status != storage.LocationStatusMaintenance || named["storage_location/"+l.ID.String()] {
			continue
		}
		if _, err := cat.ReleaseLocationMaintenance(Background, dl, l.ID); err != nil {
			return fmt.Errorf("release orphaned maintenance of storage location %s: %w", l.ID, err)
		}
	}
	return nil
}

// bootstrapDefault registers `storage.path` as the Default Storage Location
// when none is registered, and decides what a changed path is by the pure
// default-storage-state assessment. It creates no Repository. Each change it
// makes is a journaled startup command under a request id that names the
// attempt (startup_commands.go); a journal recovery could not decide on a
// Storage Location refuses the bootstrap (DESIGN 8.2 step 4).
func (s *Service) bootstrapDefault(dl wait.Deadline) error {
	cat := s.cfg.Catalog
	cfgPath := strings.TrimSpace(s.cfg.DefaultPath)
	if cfgPath == "" {
		return nil
	}
	canon, err := filepath.Abs(filepath.Clean(cfgPath))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
	}
	def, err := cat.DefaultLocation(nil, dl)
	if err != nil {
		return err
	}
	facts := storage.DefaultFacts{Registered: def.Found, ConfiguredPath: canon}
	if def.Found {
		facts.RegisteredPath, facts.RegisteredID = def.Location.Path, def.Location.ID.String()
	}
	switch info, err := os.Stat(canon); {
	case err == nil && info.IsDir():
		facts.Access = storage.AccessPresent
	case errors.Is(err, os.ErrNotExist):
		facts.Access = storage.AccessAbsent
	default:
		facts.Access = storage.AccessDenied
	}
	var rootReading repofs.RootReading
	if facts.Access == storage.AccessPresent {
		rootReading = s.cfg.Lifecycle.ReadRootMarker(canon)
		facts.RootMarker, facts.RootID = storage.MarkerState(rootReading.State), rootReading.ID
		facts.RepoMarker = storage.MarkerState(s.cfg.Lifecycle.ReadRepoMarker(canon).State)
	}
	state := storage.AssessDefaultLocation(facts)
	switch state {
	case storage.DefaultStorageReady, storage.DefaultStorageOffline, storage.DefaultStorageMarkerMissing:
		return nil // registered at this path: step 7 reconciles what the disk shows
	case storage.DefaultStorageUnregistered:
		if err := s.undecidedStartupJournal(dl); err != nil {
			return err
		}
		return s.registerDefault(dl, canon, rootReading)
	case storage.DefaultStoragePathChanged:
		if err := s.undecidedStartupJournal(dl); err != nil {
			return err
		}
		return s.moveDefault(dl, def.Location, canon, rootReading)
	case storage.DefaultStorageMarkerInvalid, storage.DefaultStorageMarkerUnsupported, storage.DefaultStorageIdentityMismatch,
		storage.DefaultStorageRepositoryMarker, storage.DefaultStorageUnavailable:
		return fmt.Errorf("%w: the default storage location at %s is %s", ErrDefaultUnavailable, canon, state)
	}
	return fmt.Errorf("%w: the default storage location at %s has an unknown state", ErrDefaultUnavailable, canon)
}

// undecidedStartupJournal refuses the bootstrap while a journal of a startup
// command of the default is still incomplete after recovery: a Default Storage
// Location with a row recovery could not settle is not changed again.
func (s *Service) undecidedStartupJournal(dl wait.Deadline) error {
	rows, err := s.cfg.Catalog.IncompleteOperations(nil, dl)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.TargetType == "storage_location" && (r.Kind == storage.KindCreateStorageLocation || r.Kind == storage.KindSwitchDefaultStorage) {
			return fmt.Errorf("%w: %w: operation %s (%s) is %s", ErrDefaultUnavailable, ErrLifecycleRecoveryRequired, r.OperationID, r.Kind, r.Status)
		}
	}
	return nil
}

func (s *Service) registerDefault(dl wait.Deadline, canon string, rd repofs.RootReading) error {
	lid, name := s.cfg.IDs.New(), defaultStorageName
	if rd.State == repofs.MarkerValid {
		lid, name = rd.Marker.ID(), rd.Marker.Name()
	}
	return s.runStartup(dl, storage.KindCreateStorageLocation, startupPayload{LocationID: lid.String(), Name: name, Path: canon}, startupState{LocationID: lid.String()})
}

func (s *Service) moveDefault(dl wait.Deadline, registered storage.Location, canon string, rd repofs.RootReading) error {
	if rd.State == repofs.MarkerValid && rd.Marker.ID() == registered.ID {
		// The same portable root at a new path: the registration follows it.
		return s.runStartup(dl, storage.KindSwitchDefaultStorage, startupPayload{
			LocationID: registered.ID.String(), Name: rd.Marker.Name(), Path: canon, OldPath: registered.Path,
		}, startupState{LocationID: registered.ID.String()})
	}
	if s.cfg.Lifecycle.ReadRepoMarker(canon).State == repofs.MarkerValid {
		return fmt.Errorf("%w: %s is a Repository itself", ErrDefaultUnavailable, canon)
	}
	if rd.State == repofs.MarkerAbsent || rd.State == repofs.MarkerValid {
		// Another folder replaces a default nothing uses; the root of a library
		// from before keeps its identity. DecideFreshDefault
		// (INV-03, amendment 455) refuses before the journal begins, so a refusal
		// leaves no row, no claim and no directory; the write's own evaluation in
		// ReplaceUnusedDefault is the authority.
		facts, err := s.cfg.Catalog.FreshFacts(nil, dl, registered.ID)
		if err != nil {
			return err
		}
		if err := storage.DecideFreshDefault(facts); err != nil {
			return fmt.Errorf("%w: %w", ErrDefaultMigrationRejected, err)
		}
		lid, name := s.cfg.IDs.New(), defaultStorageName
		if rd.State == repofs.MarkerValid {
			lid, name = rd.Marker.ID(), rd.Marker.Name()
			other, err := s.cfg.Catalog.Location(nil, dl, lid)
			if err != nil {
				return err
			}
			if other.Found {
				return fmt.Errorf("%w: %w", ErrDefaultMigrationRejected, storage.ErrStorageLocationExists)
			}
		}
		return s.runStartup(dl, storage.KindSwitchDefaultStorage, startupPayload{
			LocationID: lid.String(), Name: name, Path: canon, OldPath: registered.Path, OldLocationID: registered.ID.String(),
		}, startupState{LocationID: lid.String()})
	}
	return fmt.Errorf("%w: the root marker in %s is not readable", ErrDefaultMigrationRejected, canon)
}

// RecoverWork repairs each Repository's layout and moves every `work/` file
// nothing can finish to the recovery area (DESIGN 8.2 step 5, slot 5.2,
// amendment 453; the old PrepareRepositories, legacy:
// storage/recovery/startup.go:30-142). It takes no lease and enters no barrier:
// each call is admitted as a handle of the generation's LifecycleFS, which
// never waits (DESIGN 8.2 slot 5.2; the old OpenContext, a counted handle and
// no lock), and a refused admission is one more failed Repository. It takes
// each Repository whose stored reachability is `active` (step 7 has not run) and
// whose target has no journal left running by step 4. A Repository whose call
// fails is logged and left for the next start.
func (s *Service) RecoverWork(dl wait.Deadline) error {
	cat := s.cfg.Catalog
	repos, err := cat.StampedRepositories(nil, s.cfg.Coordinator.Stamper(), dl)
	if err != nil {
		return err
	}
	for _, r := range repos.Value {
		if r.Reachability != storage.ReachActive {
			continue
		}
		pending, err := s.incompleteOf(dl, "repository", r.ID)
		if err != nil {
			return err
		}
		if len(pending) > 0 {
			continue
		}
		if err := s.recoverWorkOf(dl, r, repos.Cutover); err != nil {
			s.log.Warn("repository work recovery failed; left for the next start", "repository", r.ID.String(), "error", err)
		}
	}
	return nil
}

// recoverWorkOf is the work recovery of one Repository; cutover is that of the
// access.View that read r.
func (s *Service) recoverWorkOf(dl wait.Deadline, r store.Repo, cutover repofs.Cutover) error {
	paths, err := s.cfg.Catalog.PendingStaging(nil, dl, r.ID)
	if err != nil {
		return err
	}
	sessions := map[id.ID]bool{}
	for _, p := range paths {
		staged, err := repofs.ParseStaged(p)
		if err != nil {
			continue
		}
		if sess, ok := repofs.StagedSession(staged); ok {
			sessions[sess] = true
		}
	}
	rep, err := s.cfg.Lifecycle.RecoverWork(lifecycleRepo(r, cutover), repofs.WorkRecovery{
		Now: s.cfg.Clock.Now(), Pending: func(sess id.ID) bool { return sessions[sess] },
	})
	if err != nil {
		return err
	}
	if len(rep.Repaired) > 0 || rep.ReceiptID != "" || rep.Finished > 0 {
		s.log.Info("repository work recovered", "repository", r.ID.String(), "repaired", rep.Repaired, "receipt", rep.ReceiptID, "listed", rep.Listed, "finished", rep.Finished)
	}
	return nil
}
