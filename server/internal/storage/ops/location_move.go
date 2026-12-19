package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// The relocation of a Storage Location and every Repository it holds, written
// once for the default switch and the external Location reconnect (legacy:
// storage_locations.go:644-907 reconnectStorageLocation, whose only difference
// between the two callers is allowDefault, :653-655; amendments 479, 480).
// Its transactions are compose/location_move.go; this file is the command body
// around them and the recovery of both kinds.

var (
	// ErrStorageLocationOriginalOnline: the Location is still online at its
	// registered path, so the new path is a second copy, not its move (legacy
	// ErrStorageLocationOriginalOnline).
	ErrStorageLocationOriginalOnline = errors.New("the Storage Location is still online at its registered path")
	// ErrStorageLocationOverlap is the store's sentinel under its old name
	// here: one error value, so errors.Is matches either name (amendment 505;
	// storage-host-actions' tests name this one).
	ErrStorageLocationOverlap = storage.ErrStorageLocationOverlap
)

// Relocation names one relocation of a Storage Location.
type Relocation struct {
	Location id.ID
	// NewPath is canonical (filepath.Abs of filepath.Clean).
	NewPath string
	// Default is the default switch; false refuses the default.
	Default bool
}

// locationSpec is the one lease of a command or recovery that may move a
// Location: the Location exclusive and every Repository whose Location it is,
// read before the lease, in Catalog.Repositories' order. A Repository reconnect
// leases its destination's Location shared, so the Location's exclusive lease
// alone would not hold a child that a reconnect moves out, and no call adds to
// a lease (DESIGN 6.6, amendment 480). The lease answers what it holds
// (access.Lease.HoldsRepository, amendment 481), so no list of ids travels
// beside it.
func (s *Service) locationSpec(dl wait.Deadline, lid id.ID) (access.Spec, error) {
	repos, err := s.locationRepos(dl, lid)
	if err != nil {
		return access.Spec{}, err
	}
	ids := make([]id.ID, 0, len(repos))
	for _, r := range repos {
		ids = append(ids, r.ID)
	}
	return access.Spec{Location: lid, LocationExclusive: true, Repositories: ids}, nil
}

// locationRepos is the old ListRepositories filtered by Location (the same
// order as store.Repositories.ByLocation), read through Catalog.Repositories so
// a catalog that implements only that read serves it.
func (s *Service) locationRepos(dl wait.Deadline, lid id.ID) ([]store.Repo, error) {
	all, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return nil, fmt.Errorf("list repositories for storage location relocate: %w", err)
	}
	var out []store.Repo
	for _, r := range all {
		if r.Location == lid {
			out = append(out, r)
		}
	}
	return out, nil
}

// overlapping is the old rejectOverlappingStorageLocationExcept (legacy
// storage_locations.go:1243-1257): a registered Location other than except
// whose path equals path or holds it, or that path holds, refuses with
// storage.ErrStorageLocationOverlap, the store's one sentinel (amendment 505).
// A zero except checks every Location (the add).
func overlapping(locs []storage.Location, path string, except id.ID) error {
	for _, l := range locs {
		if !except.IsZero() && l.ID == except {
			continue
		}
		if l.Path == path || strictlyInside(l.Path, path) || strictlyInside(path, l.Path) {
			return fmt.Errorf("%w: %s and %s", storage.ErrStorageLocationOverlap, path, l.Path)
		}
	}
	return nil
}

// strictlyInside is legacy pathIsStrictlyInside (storage_locations.go:1259).
func strictlyInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// relocatedChildPath is legacy relocatedRepositoryPath (storage_locations.go
// :1277-1283): the child's name under the new root; a Repository that is not a
// direct child of its Location's root is invalid.
func relocatedChildPath(oldRoot, newRoot, repoPath string) (string, error) {
	rel, err := filepath.Rel(oldRoot, repoPath)
	if err != nil || !strictlyInside(oldRoot, repoPath) || filepath.Dir(rel) != "." {
		return "", fmt.Errorf("%w: repository %s is not a direct child of its registered Storage Location", ErrStorageLocationInvalid, repoPath)
	}
	return filepath.Join(newRoot, rel), nil
}

// relocateLocation is the old reconnectStorageLocation (legacy
// storage_locations.go:644-907), under the caller's lease from locationSpec
// and after the caller's step claimed the new root. In this order, every refusal before step 6 changing nothing:
//
//  1. the row (ErrStorageLocationNotFound); a row already at NewPath and
//     `active` is answered as it is (an earlier try committed); a row in
//     `maintenance` is busy; not Default and the row the default:
//     storage.ErrStorageLocationNotRemovable.
//  2. NewPath a present directory, no Repository marker at it, the root marker
//     valid and carrying the Location.
//  3. when NewPath differs from the row's path, the original at the row's path:
//     online ErrStorageLocationOriginalOnline; inaccessible the reconnect
//     refusal; anything else goes on.
//  4. no overlapping Location but itself.
//  5. per child (every Repository of the Location, read under the lease):
//     held by the lease (lease.HoldsRepository, amendment 481; the old
//     relocation leased the children it listed, storage_locations.go:709-759,
//     and a child it could not hold was "child repository is busy"), checked
//     for every child before any other check of this step; the relocated direct-child path, its marker valid and carrying its id, no
//     other Repository at it, equal volume rules, its runtime claim.
//  6. the barrier over the Location and its children, the maintenance, the
//     drain, the cutover.
//
// A failure after the maintenance committed gives it back before returning
// (legacy :795-812), and every failure gives back the child claims this call
// took; an error of the give-back is joined to the cause.
//
// TODO(port): the Photos-library and nested-Repository refusals of
// validateStorageLocationPath (legacy :924-934) have no reader in this build;
// the volume rekey of a child on a volume with other name rules is refused
// storage/volume-unqualified (as ReconnectRepository's TODO(port)).
func (s *Service) relocateLocation(dl wait.Deadline, lane Lane, lease *access.Lease, m Relocation) (storage.Location, error) {
	cat := s.cfg.Catalog
	// 1
	cur, err := cat.Location(nil, dl, m.Location)
	if err != nil {
		return storage.Location{}, err
	}
	if !cur.Found {
		return storage.Location{}, storage.ErrStorageLocationNotFound
	}
	row := cur.Location
	if row.Path == m.NewPath && row.Status == storage.LocationStatusActive {
		return row, nil
	}
	if row.Status == storage.LocationStatusMaintenance {
		return storage.Location{}, fmt.Errorf("%w: the Storage Location is in maintenance", storage.ErrRepositoryBusy)
	}
	if row.Kind != storage.LocationKindExternal && !m.Default {
		return storage.Location{}, storage.ErrStorageLocationNotRemovable
	}
	// 2
	root, err := s.checkNewRoot(m.Location, m.NewPath)
	if err != nil {
		return storage.Location{}, err
	}
	// 3
	if row.Path != m.NewPath {
		switch s.locationOriginal(row) {
		case policy.OriginalOnline:
			return storage.Location{}, fmt.Errorf("%w: %s", ErrStorageLocationOriginalOnline, row.Path)
		case policy.OriginalInaccessible:
			return storage.Location{}, &policy.Unavailable{
				Subject: "storage_location", Action: policy.ActionReconnect,
				Blockers:     []policy.Blocker{policy.BlockerOriginalInaccessible},
				Alternatives: []policy.Alternative{policy.AlternativeCheckAccess},
			}
		case policy.OriginalOffline, policy.OriginalUnknown:
		}
	}
	// 4
	locs, err := cat.Locations(nil, dl)
	if err != nil {
		return storage.Location{}, fmt.Errorf("list storage locations for overlap check: %w", err)
	}
	if err := overlapping(locs, m.NewPath, m.Location); err != nil {
		return storage.Location{}, err
	}
	// 5
	kids, err := s.locationRepos(dl, m.Location)
	if err != nil {
		return storage.Location{}, err
	}
	var (
		moves   = make([]compose.LocationChild, 0, len(kids))
		ids     = make([]id.ID, 0, len(kids))
		claimed []string
	)
	giveBackClaims := func() error {
		var errs []error
		for _, p := range claimed {
			if _, err := s.cfg.Coordinator.Release(lease, access.KindRepository, p); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	fail := func(cause error) (storage.Location, error) {
		return storage.Location{}, errors.Join(cause, giveBackClaims())
	}
	for _, k := range kids {
		if !lease.HoldsRepository(k.ID) {
			return fail(fmt.Errorf("%w: repository %s is not held by the lease", storage.ErrRepositoryBusy, k.ID))
		}
	}
	for _, k := range kids {
		path, err := relocatedChildPath(row.Path, m.NewPath, k.Path)
		if err != nil {
			return fail(err)
		}
		rd := s.cfg.Lifecycle.ReadRepoMarker(path)
		if rd.State != repofs.MarkerValid {
			return fail(fmt.Errorf("%w: %w: %s does not hold repository %s: its marker is %s", ErrStorageLocationInvalid, ErrRepositoryIDMismatch, path, k.ID, rd.State))
		}
		if rd.Marker.ID() != k.ID {
			return fail(fmt.Errorf("%w: %w: repository identity differs at %s", ErrStorageLocationInvalid, ErrRepositoryIDMismatch, path))
		}
		occ, err := cat.RepositoryByPath(nil, dl, path)
		if err != nil {
			return fail(fmt.Errorf("check repository destination: %w", err))
		}
		if occ.Found && occ.Repo.ID != k.ID {
			return fail(fmt.Errorf("%w: %s", storage.ErrRepositoryExistsAtPath, path))
		}
		rules, err := s.cfg.Lifecycle.QualifyVolume(path)
		if err != nil {
			return fail(fmt.Errorf("%w: %w", storage.ErrVolumeUnqualified, err))
		}
		if string(rules.Case) != k.Rules.Case || string(rules.Norm) != k.Rules.Norm {
			return fail(fmt.Errorf("%w: the destination volume of %s follows other name rules (the rekey is not built)", storage.ErrVolumeUnqualified, path))
		}
		took, err := s.cfg.Coordinator.Claim(lease, access.KindRepository, path)
		switch {
		case err == nil:
			if took.Took() {
				claimed = append(claimed, path)
			}
		case errors.Is(err, os.ErrNotExist):
		default:
			return fail(fmt.Errorf("%w: %w", ErrOwnershipUnavailable, err))
		}
		moves = append(moves, compose.LocationChild{Repository: k.ID, Path: path, Name: rd.Marker.Name(), Config: configJSON(rd.Marker)})
		ids = append(ids, k.ID)
	}
	// 6
	barrier := s.cfg.Coordinator.EnterLocation(m.Location, ids...)
	defer barrier.Leave()
	entered, err := cat.EnterLocationMaintenance(lane, dl, m.Location, ids)
	if err != nil {
		return fail(err)
	}
	giveBackMaintenance := func(cause error) (storage.Location, error) {
		restore := make([]compose.ChildRestore, 0, len(entered.Children))
		for _, c := range entered.Children {
			restore = append(restore, compose.ChildRestore{Repository: c.ID, To: c.Reachability})
		}
		aerr := cat.AbortLocationMaintenance(lane, wait.Cleanup.Start(s.cfg.Clock), m.Location, row.Path, entered.Previous, restore, store.EndByCommand)
		return storage.Location{}, errors.Join(cause, aerr, giveBackClaims())
	}
	if err := barrier.Drain(dl.Within(wait.BarrierDrain)); err != nil {
		return giveBackMaintenance(fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err))
	}
	moved, err := cat.CommitLocationMove(lane, dl, compose.LocationMove{
		Location: m.Location, Name: root.Marker.Name(), Path: m.NewPath,
		MountFingerprint: hostfs.InspectPath(m.NewPath).MountFingerprint, Children: moves, Default: m.Default,
	})
	if err != nil {
		return giveBackMaintenance(err)
	}
	if err := barrier.Commit(); err != nil {
		s.log.Warn("location relocation barrier commit", "location", m.Location.String(), "error", err)
	}
	return moved, nil
}

// checkNewRoot is step 2 of relocateLocation: the new path is a present
// directory, carries no Repository marker (a Repository is opened, not
// registered as a Location) and its root marker is valid and the Location's
// (legacy validateStorageLocationPath, :909-935, and LoadLocation).
func (s *Service) checkNewRoot(lid id.ID, path string) (repofs.RootReading, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return repofs.RootReading{}, fmt.Errorf("%w: offline: %s", ErrStorageLocationInvalid, path)
	case err != nil:
		return repofs.RootReading{}, fmt.Errorf("stat storage location: %w", err)
	case !info.IsDir():
		return repofs.RootReading{}, fmt.Errorf("%w: path is not a directory", ErrStorageLocationInvalid)
	}
	if rd := s.cfg.Lifecycle.ReadRepoMarker(path); rd.State != repofs.MarkerAbsent {
		return repofs.RootReading{}, fmt.Errorf("%w: choose attach repository for a Repository directory", ErrStorageLocationInvalid)
	}
	root := s.cfg.Lifecycle.ReadRootMarker(path)
	if root.State != repofs.MarkerValid {
		return repofs.RootReading{}, fmt.Errorf("%w: %w: the root marker at %s is %s", ErrStorageLocationInvalid, ErrRepositoryIDMismatch, path, root.State)
	}
	if root.Marker.ID() != lid {
		return repofs.RootReading{}, fmt.Errorf("%w: %w: selected directory has a different .lumilioroot identity", ErrStorageLocationInvalid, ErrRepositoryIDMismatch)
	}
	return root, nil
}

// locationMoveFacts is the evidence of a relocation's row at recovery.
type locationMoveFacts struct {
	// UndoPending: the row is failed / rollback_required (journal.UndoPending).
	UndoPending bool
	// MarkerOf: the root marker at the new path carries the Location.
	MarkerOf bool
	// RowFound: the Location is registered.
	RowFound bool
	// AtNew, AtOld: the row's path is the new, the old one.
	AtNew, AtOld bool
}

// decideLocationMove is the recovery of a relocation's row, both kinds (legacy
// lifecycle_operation.go:825-881; machine lifecycle-operation, "Startup
// recovery by kind"; amendment 481). The first row that matches:
//
//  1. undo pending, the Location registered at the old path: RollBack (U12,
//     amendment 045: the relocation that failed without an undo is given back
//     its claim and the row is rolled back);
//  2. undo pending otherwise: CannotDecide, the row stays (U12;
//     TODO(port): the old server never listed a failed row, so nothing
//     decides it further);
//  3. the root marker at the new path is not the Location's: CannotDecide,
//     nothing is released (:840-843);
//  4. no row: CannotDecide;
//  5. the row at the new path: Finished (:873-880);
//  6. at the old path: RollForward (:845-869);
//  7. anywhere else: CannotDecide (:870-871).
func decideLocationMove(f locationMoveFacts) journal.Evidence {
	switch {
	case f.UndoPending && f.RowFound && f.AtOld:
		return journal.Evidence{Verdict: journal.RollBack, Reason: "the relocation failed without an undo and the Location is at the old path: the claim is given back"}
	case f.UndoPending:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "an undo of the relocation failed and the Location is not at the old path"}
	case !f.MarkerOf:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the root marker at the new path is missing or another identity"}
	case !f.RowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the Storage Location is not registered"}
	case f.AtNew:
		return journal.Evidence{Verdict: journal.Finished, Reason: "the row is at the new path"}
	case f.AtOld:
		return journal.Evidence{Verdict: journal.RollForward, Reason: "the row is at the old path: the maintenance is released and the relocation replayed"}
	}
	return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the Storage Location is at neither path"}
}

// recoverLocationMove settles one row of switch_default_storage_location (not
// fresh) or reconnect_storage_location with the caller's journal store and
// steps, under a lease from locationSpec. The facts are read; when they say
// RollForward or RollBack and the Location is in maintenance, the maintenance
// is released first (releaseLocationMove, EndByRecovery; legacy :849-865, and
// before both verdicts, amendment 481: a rolled-back row must not leave the
// barrier), a failure of the release being CannotDecide. Then journal.Recover
// runs the steps from the recorded phase: a RollForward replays the
// relocation with every check (any failure is ErrLifecycleRecoveryRequired
// and the release stays, legacy :867-869); a RollBack of an undo-pending row
// unwinds from the step it kept (the claim, the recovery's own included, is
// given back) and writes Fail(ByRecover), `rolled_back / failed`.
func recoverLocationMove[S any](s *Service, dl wait.Deadline, lane Lane, ost journal.Store[S], steps []journal.Step[S], lid id.ID, oldPath, newPath string) error {
	err := journal.Recover(dl, ost, steps, func(row journal.Row[S]) journal.Evidence {
		f := locationMoveFacts{UndoPending: row.Status == journal.UndoPending}
		rd := s.cfg.Lifecycle.ReadRootMarker(newPath)
		f.MarkerOf = rd.State == repofs.MarkerValid && rd.Marker.ID() == lid
		cur, err := s.cfg.Catalog.Location(nil, dl, lid)
		if err != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: err.Error()}
		}
		f.RowFound = cur.Found
		if cur.Found {
			f.AtNew, f.AtOld = cur.Location.Path == newPath, cur.Location.Path == oldPath
		}
		ev := decideLocationMove(f)
		if ev.Verdict == journal.RollForward || ev.Verdict == journal.RollBack {
			if err := s.releaseLocationMove(dl, lane, cur.Location, oldPath); err != nil {
				return journal.Evidence{Verdict: journal.CannotDecide, Reason: "release the maintenance: " + err.Error()}
			}
		}
		return ev
	})
	if err != nil && !errors.Is(err, ErrLifecycleRecoveryRequired) {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	return err
}

// releaseLocationMove gives back the maintenance a relocation that died left,
// as the old recovery did: only when the Location itself is in maintenance
// (legacy lifecycle_operation.go:849-865). Then the Location goes to `active`
// and every child of it in maintenance to `active`/`idle`. A Location that is
// active with a child in maintenance is not this relocation's barrier (the
// barrier enters the Location first), so the child is left to its own journal
// and the reconciler (legacy :849 tests the Location's status only).
func (s *Service) releaseLocationMove(dl wait.Deadline, lane Lane, l storage.Location, oldPath string) error {
	if l.Status != storage.LocationStatusMaintenance {
		return nil
	}
	kids, err := s.locationRepos(dl, l.ID)
	if err != nil {
		return err
	}
	var restore []compose.ChildRestore
	for _, k := range kids {
		if k.Reachability == storage.ReachMaintenance {
			restore = append(restore, compose.ChildRestore{Repository: k.ID, To: storage.ReachActive})
		}
	}
	return s.cfg.Catalog.AbortLocationMaintenance(lane, dl, l.ID, oldPath, storage.LocationStatusActive, restore, store.EndByRecovery)
}
