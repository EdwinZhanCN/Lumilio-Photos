package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// The three startup commands of the Default Storage Location are journaled
// (DESIGN 8.2 step 4; amendments 081, 082): ensure-default (`create_storage_
// location`), switch-default and replace-unused-default (`switch_default_
// storage_location`). Each runs under a request id that names the attempt, a
// new id per call and never a function of the path, so nothing replays a start:
// the bootstrap is load, decide, apply on the rows as they are. A journal a
// crash left running is settled by the recovery of step 4 before the bootstrap
// runs; one it cannot decide refuses the bootstrap.

const defaultStorageName = "Default storage"

// startupPayload is the payload of the three commands.
type startupPayload struct {
	LocationID string `json:"storage_location_id"`
	Name       string `json:"name"`
	// Path is the Default Storage Location's path after the command.
	Path string `json:"path"`
	// OldPath is the registered path a switch moves away from.
	OldPath string `json:"old_path,omitempty"`
	// OldLocationID is the unused default a replacement deletes; set only by
	// replace-unused-default, which is how recovery tells it from a switch.
	OldLocationID string `json:"old_storage_location_id,omitempty"`
}

// startupState is the rollback data of the three commands.
type startupState struct {
	LocationID string `json:"storage_location_id"`
	Planned    bool   `json:"planned,omitempty"`
	// Adopted is a root marker already on disk that the registration takes with
	// its identity: its removal is never this journal's.
	Adopted bool `json:"adopted,omitempty"`
	Claimed bool `json:"claimed,omitempty"`
}

// Result is the `result` of the completed row.
func (s *startupState) Result() json.RawMessage {
	b, _ := json.Marshal(map[string]any{"storage_location_id": s.LocationID})
	return b
}

// startupRun is one command's context: its lease (the claim of the path is
// taken and given back under it; a switch's lease holds the children it moves,
// amendment 480, and relocateLocation asks the lease, amendment 481) and
// whether the steps run in a recovery that took the claim itself.
type startupRun struct {
	lane       Lane
	lease      *access.Lease
	recClaimed bool
}

// startupStore is the one constructor of a startup command's journal store. The
// switch that relocates (switch_default_storage_location, OldLocationID empty)
// fails as the old one did, without an undo: `failed / rollback_required` with
// `filesystem_applied` kept, settled by the next start's recovery (legacy
// storage_locations.go:240 failLifecycleOperation(..., false, ...); U12;
// amendment 481). Ensure-default and the fresh default get the ordinary store.
func (s *Service) startupStore(kind string, p startupPayload, lane Lane, opID string) *opStore[startupState] {
	if kind == storage.KindSwitchDefaultStorage && p.OldLocationID == "" {
		return newUnsettledOpStore[startupState](s.cfg.Catalog, lane, s.cfg.Clock, opID, storage.PhaseFilesystemApplied)
	}
	return newOpStore[startupState](s.cfg.Catalog, lane, s.cfg.Clock, opID)
}

func (s *Service) startupBegin(dl wait.Deadline, kind string, p startupPayload, st startupState) (storage.OperationRow, error) {
	// The request id names the attempt: a new id per call.
	// Legacy actors: ensure-default is `server:bootstrap`, a switch or a
	// replacement the startup config drives is `server:config`
	// (storage_locations.go ensureDefaultStorageLocation).
	actor, prefix := "server:config", "startup-"+kind+"-"
	if kind == storage.KindCreateStorageLocation {
		actor, prefix = "server:bootstrap", "ensure-default:"
	}
	began, err := s.begin(dl, Request{RequestID: prefix + s.cfg.IDs.New().String(), Actor: actor, NoHost: true},
		kind, p, &st, "storage_location", p.LocationID)
	if err != nil {
		return storage.OperationRow{}, err
	}
	return began.Row, nil
}

// runStartup journals one command under the lease of its Location, and of its
// children when it relocates them (locationSpec), and runs it.
func (s *Service) runStartup(dl wait.Deadline, kind string, p startupPayload, st startupState) error {
	lid, err := id.Parse(p.LocationID)
	if err != nil {
		return err
	}
	spec, err := s.locationSpec(dl, lid)
	if err != nil {
		return err
	}
	lease, ok := s.tryLease(spec)
	if !ok {
		return fmt.Errorf("%w: the Default Storage Location %s is busy at start", ErrDefaultUnavailable, p.Path)
	}
	defer lease.Release()
	row, err := s.startupBegin(dl, kind, p, st)
	if err != nil {
		return err
	}
	ost := s.startupStore(kind, p, Background, row.OperationID)
	return journal.Run(dl, ost, s.startupSteps(kind, p, startupRun{lane: Background, lease: lease}))
}

func (s *Service) startupSteps(kind string, p startupPayload, run startupRun) []journal.Step[startupState] {
	switch {
	case kind == storage.KindCreateStorageLocation:
		return s.ensureDefaultSteps(p, run)
	case p.OldLocationID != "":
		return s.replaceDefaultSteps(p, run)
	}
	return s.switchDefaultSteps(p, run)
}

// claim is the claim of the Location's path under the command's lease; the
// undo of the first step gives back what this command took (amendment 144).
func (s *Service) claim(run startupRun, p startupPayload, st *startupState) error {
	claimed, err := s.cfg.Coordinator.Claim(run.lease, access.KindStorageLocation, p.Path)
	switch {
	case err == nil:
		st.Claimed = claimed.Took()
		return nil
	case errors.Is(err, os.ErrNotExist):
		return nil
	}
	return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
}

func (s *Service) unclaim(run startupRun, p startupPayload, st *startupState) error {
	if (st.Claimed || run.recClaimed) && run.lease != nil {
		_, err := s.cfg.Coordinator.Release(run.lease, access.KindStorageLocation, p.Path)
		return err
	}
	return nil
}

// ensureDefaultSteps: the root marker (undone by removing the one this journal
// wrote) and the row (the roll-forward point).
func (s *Service) ensureDefaultSteps(p startupPayload, run startupRun) []journal.Step[startupState] {
	cat := s.cfg.Catalog
	lid, _ := id.Parse(p.LocationID)
	return []journal.Step[startupState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(_ wait.Deadline, st *startupState) error {
				if st.Planned {
					return nil
				}
				rd := s.cfg.Lifecycle.ReadRootMarker(p.Path)
				st.Adopted = rd.State == repofs.MarkerValid && rd.Marker.ID() == lid
				st.Planned = true
				return nil
			},
			Do: func(_ wait.Deadline, st *startupState) error {
				if err := s.claim(run, p, st); err != nil {
					return err
				}
				if st.Adopted {
					return nil
				}
				rd := s.cfg.Lifecycle.ReadRootMarker(p.Path)
				if rd.State == repofs.MarkerValid && rd.Marker.ID() == lid {
					return nil // written by an earlier try of this journal
				}
				if _, err := s.cfg.Lifecycle.PrepareTarget(p.Path); err != nil && !errors.Is(err, repofs.ErrNotEmpty) {
					return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
				}
				m, err := repofs.NewRootMarker(lid, p.Name, s.cfg.Clock.Now())
				if err != nil {
					return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
				}
				if err := s.cfg.Lifecycle.WriteRootMarker(p.Path, m); err != nil {
					return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
				}
				return nil
			},
			Undo: func(dl wait.Deadline, st *startupState) error {
				if !st.Planned {
					return nil
				}
				if cur, err := cat.Location(nil, dl, lid); err != nil {
					return err
				} else if cur.Found {
					return nil // registered: the marker is not ours to remove
				}
				var errs []error
				if !st.Adopted {
					// Only the marker this journal wrote, by its identity.
					if rd := s.cfg.Lifecycle.ReadRootMarker(p.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == lid {
						errs = append(errs, s.cfg.Lifecycle.RemoveRootMarker(p.Path))
					}
				}
				return errors.Join(append(errs, s.unclaim(run, p, st))...)
			},
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, _ *startupState) error {
				_, err := cat.EnsureDefault(run.lane, dl, store.NewLocation{ID: lid, Name: p.Name, Path: p.Path, MountFingerprint: hostfs.InspectPath(p.Path).MountFingerprint})
				return err
			},
		},
	}
}

// switchDefaultSteps are the two steps of the old switch (legacy
// storage_locations.go:233-245) and of the external Location reconnect: the
// claim of the new root (undone by giving back what this command took) and the
// relocation of the Location and every child (relocateLocation, the
// roll-forward point; amendment 480). The relocation gives its maintenance back
// itself, and is idempotent, so a recovery that finds the row still at the old
// path replays it.
func (s *Service) switchDefaultSteps(p startupPayload, run startupRun) []journal.Step[startupState] {
	lid, _ := id.Parse(p.LocationID)
	return []journal.Step[startupState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Do:   func(_ wait.Deadline, st *startupState) error { return s.claim(run, p, st) },
			Undo: func(_ wait.Deadline, st *startupState) error { return s.unclaim(run, p, st) },
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, _ *startupState) error {
				if _, err := s.relocateLocation(dl, run.lane, run.lease, Relocation{Location: lid, NewPath: p.Path, Default: true}); err != nil {
					return fmt.Errorf("%w: %w", ErrDefaultMigrationRejected, err)
				}
				return nil
			},
		},
	}
}

// replaceDefaultSteps: the target folder (nothing of it is undone but the
// claim) and the replacement of the unused default by a fresh one, then its
// root marker. The row is written first, as the old server did; a crash before
// the marker leaves a row whose marker the recovery writes (roll forward).
func (s *Service) replaceDefaultSteps(p startupPayload, run startupRun) []journal.Step[startupState] {
	cat := s.cfg.Catalog
	lid, _ := id.Parse(p.LocationID)
	old, _ := id.Parse(p.OldLocationID)
	return []journal.Step[startupState]{
		{
			Name: storage.PhaseFilesystemApplied,
			Plan: func(_ wait.Deadline, st *startupState) error { st.Planned = true; return nil },
			Do: func(_ wait.Deadline, st *startupState) error {
				if err := s.claim(run, p, st); err != nil {
					return err
				}
				if _, err := s.cfg.Lifecycle.PrepareTarget(p.Path); err != nil && !errors.Is(err, repofs.ErrNotEmpty) {
					return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
				}
				return nil
			},
			Undo: func(_ wait.Deadline, st *startupState) error { return s.unclaim(run, p, st) },
		},
		{
			Name: storage.PhaseCatalogCommitted,
			Do: func(dl wait.Deadline, _ *startupState) error {
				cur, err := cat.Location(nil, dl, lid)
				if err != nil {
					return err
				}
				if !cur.Found {
					if _, err := cat.ReplaceUnusedDefault(run.lane, dl, old, store.NewLocation{ID: lid, Name: p.Name, Path: p.Path, MountFingerprint: hostfs.InspectPath(p.Path).MountFingerprint}); err != nil {
						return fmt.Errorf("%w: %w", ErrDefaultMigrationRejected, err)
					}
				}
				if rd := s.cfg.Lifecycle.ReadRootMarker(p.Path); rd.State == repofs.MarkerValid && rd.Marker.ID() == lid {
					return nil
				}
				m, err := repofs.NewRootMarker(lid, p.Name, s.cfg.Clock.Now())
				if err != nil {
					return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
				}
				if err := s.cfg.Lifecycle.WriteRootMarker(p.Path, m); err != nil {
					return fmt.Errorf("%w: %w", ErrDefaultUnavailable, err)
				}
				return nil
			},
		},
	}
}

// startupFacts is the evidence of a startup command's row at recovery.
type startupFacts struct {
	KindEnsure  bool // create_storage_location
	Fresh       bool // replace-unused-default
	RowFound    bool // the Location named by the payload is registered
	RowAtPath   bool // at the payload's path
	MarkerOf    bool // the root marker at the payload's path names it
	OldRowFound bool // the unused default is still registered
}

// decideStartup is the ensure-default and fresh-default rows of the decision
// table (lifecycle-operation, "Startup recovery by kind"): ensure-default
// finishes when the row and the marker match and rolls back (the marker it wrote
// is removed) when the row is absent; a fresh default finishes when row and
// marker are there, writes the marker when only the row is, and rolls back when
// the row is absent. The switch of the default relocates the Location and its
// children and is settled by recoverLocationMove (amendment 480).
func decideStartup(f startupFacts) journal.Evidence {
	switch {
	case f.KindEnsure && f.RowFound && f.RowAtPath && f.MarkerOf:
		return journal.Evidence{Verdict: journal.Finished, Reason: "the row and the marker match"}
	case f.KindEnsure && f.RowFound:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "the row is there but the marker is not its own"}
	case f.KindEnsure:
		return journal.Evidence{Verdict: journal.RollBack, Reason: "no row: the marker this journal wrote is removed"}
	case f.Fresh && f.RowFound && f.RowAtPath && f.MarkerOf:
		return journal.Evidence{Verdict: journal.Finished, Reason: "the fresh default and its marker are there"}
	case f.Fresh && f.RowFound && f.RowAtPath:
		return journal.Evidence{Verdict: journal.RollForward, Reason: "the fresh default is registered: its marker is written"}
	case f.Fresh && !f.RowFound && f.OldRowFound:
		return journal.Evidence{Verdict: journal.RollBack, Reason: "the unused default was not replaced"}
	case f.Fresh:
		return journal.Evidence{Verdict: journal.CannotDecide, Reason: "neither the unused default nor the fresh one is registered"}
	}
	return journal.Evidence{Verdict: journal.CannotDecide, Reason: "not a row of ensure-default or of a fresh default"}
}

// recoverStartup settles a row of ensure-default, switch-default or
// replace-unused-default. The caller holds the lease of the Location.
func (s *Service) recoverStartup(dl wait.Deadline, lane Lane, row storage.OperationRow, lease *access.Lease) error {
	var p startupPayload
	if err := json.Unmarshal(row.Payload, &p); err != nil {
		return fmt.Errorf("%w: decode %s payload: %w", ErrLifecycleRecoveryRequired, row.Kind, err)
	}
	lid, err := id.Parse(p.LocationID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	kindEnsure := row.Kind == storage.KindCreateStorageLocation
	took, err := s.claimTarget(lease, access.KindStorageLocation, p.Path)
	if err != nil {
		return err
	}
	run := startupRun{lane: lane, lease: lease, recClaimed: took}
	ost := s.startupStore(row.Kind, p, lane, row.OperationID)
	if !kindEnsure && p.OldLocationID == "" {
		// The switch of the default is a relocation: the marker, the row and
		// the facts of an undo-pending row decide (recoverLocationMove, legacy
		// lifecycle_operation.go:825-881; U12). The lease is the caller's.
		return recoverLocationMove(s, dl, lane, ost, s.startupSteps(row.Kind, p, run), lid, p.OldPath, p.Path)
	}
	err = journal.Recover(dl, ost, s.startupSteps(row.Kind, p, run), func(journal.Row[startupState]) journal.Evidence {
		f := startupFacts{KindEnsure: kindEnsure, Fresh: !kindEnsure && p.OldLocationID != ""}
		cur, verr := s.cfg.Catalog.Location(nil, dl, lid)
		if verr != nil {
			return journal.Evidence{Verdict: journal.CannotDecide, Reason: verr.Error()}
		}
		f.RowFound = cur.Found
		if cur.Found {
			f.RowAtPath = cur.Location.Path == p.Path
		}
		if f.Fresh {
			if oid, perr := id.Parse(p.OldLocationID); perr == nil {
				old, oerr := s.cfg.Catalog.Location(nil, dl, oid)
				if oerr != nil {
					return journal.Evidence{Verdict: journal.CannotDecide, Reason: oerr.Error()}
				}
				f.OldRowFound = old.Found
			}
		}
		rd := s.cfg.Lifecycle.ReadRootMarker(p.Path)
		f.MarkerOf = rd.State == repofs.MarkerValid && rd.Marker.ID() == lid
		return decideStartup(f)
	})
	if errors.Is(err, journal.ErrCannotDecide) {
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	if err != nil && !errors.Is(err, ErrLifecycleRecoveryRequired) {
		// A relocation that cannot be replayed is refused, not guessed.
		return fmt.Errorf("%w: %w", ErrLifecycleRecoveryRequired, err)
	}
	return err
}
