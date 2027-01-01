package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// runToCrash runs a step list to a crash point (DESIGN 6.8): the steps before
// `at` complete (Plan, Save, Do, Advance); step `at` stops after its Save
// (afterDo false) or after its Do and before its Advance (afterDo true). A step
// with no Plan has no Save, so stopping before its Do is the point after the
// previous Advance. The row is left
// as a dead process leaves it: running, the phase of the last Advance, the
// state of the last Save. at == len(steps) stops after the last Advance and
// before the completion.
func runToCrash[S any](dl wait.Deadline, store journal.Store[S], steps []journal.Step[S], at int, afterDo bool) error {
	row, err := store.Load(dl)
	if err != nil {
		return err
	}
	st := row.State
	for i := 0; i < len(steps) && i <= at; i++ {
		step := steps[i]
		if step.Plan != nil {
			if err := step.Plan(dl, st); err != nil {
				return err
			}
			if err := store.Save(dl, st); err != nil {
				return err
			}
		}
		if i == at && !afterDo {
			return nil
		}
		if err := step.Do(dl, st); err != nil {
			return err
		}
		if i == at {
			return nil
		}
		if err := store.Advance(dl, step.Name, st); err != nil {
			return err
		}
	}
	return nil
}

// CrashCreate runs a create to a crash point of its step list and abandons it:
// the lease is released, the row stays running. The caller discards the process
// state (the coordinator and the service) and calls Recover. A server actor
// skips the consent gate, which is not what the crash points are about.
func (s *Service) CrashCreate(dl wait.Deadline, req Request, spec CreateSpec, at int, afterDo bool) error {
	if err := ValidateName(spec.Name); err != nil {
		return err
	}
	loc, err := s.locationFor(dl, spec.Location)
	if err != nil {
		return err
	}
	target, err := s.assess(dl, policy.IntentCreateRepository, loc, spec.Directory)
	if err != nil {
		return err
	}
	payload := createPayload{
		Name: spec.Name, Path: target.Path, StorageLocationID: loc.ID.String(), Role: string(storage.RoleRegular),
		StorageStrategy: defaultStrategy, DuplicateHandling: defaultDuplicate,
	}
	rid := s.cfg.IDs.New()
	lease, err := s.acquire(dl, access.Spec{Location: loc.ID, Paths: []string{target.Path}, Repositories: []id.ID{rid}})
	if err != nil {
		return err
	}
	defer lease.Release()
	began, err := s.begin(dl, req, storage.KindCreateRepository, payload, &createState{RepositoryID: rid.String(), Path: target.Path}, "repository", rid.String())
	if err != nil {
		return err
	}
	ost := newOpStore[createState](s.cfg.Catalog, Foreground, s.cfg.Clock, began.Row.OperationID)
	steps := s.createSteps(Foreground, lease, false, ost, payload, rid)
	if at < 0 || at > len(steps) {
		return fmt.Errorf("no crash point %d", at)
	}
	return runToCrash(dl, ost, steps, at, afterDo)
}

// CreateSteps is the number of steps of a create's list.
const CreateSteps = 2

// CrashFreshDefault runs a replace-unused-default to the crash this journal must
// survive: the unused default is replaced in the catalog and the process dies
// before the new root marker is written (and before the phase is advanced).
func (s *Service) CrashFreshDefault(dl wait.Deadline, canon string) (id.ID, error) {
	def, err := s.cfg.Catalog.DefaultLocation(nil, dl)
	if err != nil {
		return id.ID{}, err
	}
	if !def.Found {
		return id.ID{}, errors.New("no default to replace")
	}
	lid := s.cfg.IDs.New()
	p := startupPayload{
		LocationID: lid.String(), Name: defaultStorageName, Path: canon, OldPath: def.Location.Path, OldLocationID: def.Location.ID.String(),
	}
	lease, ok := s.tryLease(access.Spec{Location: lid, LocationExclusive: true})
	if !ok {
		return id.ID{}, fmt.Errorf("busy")
	}
	defer lease.Release()
	row, err := s.startupBegin(dl, storage.KindSwitchDefaultStorage, p, startupState{LocationID: lid.String()})
	if err != nil {
		return id.ID{}, err
	}
	ost := s.startupStore(storage.KindSwitchDefaultStorage, p, Background, row.OperationID)
	steps := s.startupSteps(storage.KindSwitchDefaultStorage, p, startupRun{lane: Background, lease: lease})
	if err := runToCrash(dl, ost, steps, 1, false); err != nil {
		return id.ID{}, err
	}
	if _, err := s.cfg.Catalog.ReplaceUnusedDefault(Background, dl, def.Location.ID, store.NewLocation{ID: lid, Name: p.Name, Path: p.Path}); err != nil {
		return id.ID{}, err
	}
	return lid, nil
}

// JournalStartup inserts the running row of a startup command that nothing
// applied, as a process that died right after its begin leaves it.
func (s *Service) JournalStartup(dl wait.Deadline, kind string, location id.ID, path, oldPath string) error {
	_, err := s.startupBegin(dl, kind, startupPayload{LocationID: location.String(), Name: defaultStorageName, Path: path, OldPath: oldPath}, startupState{LocationID: location.String()})
	return err
}

// LocationSpec is locationSpec: the lease spec a command that may move the
// Location takes, read now.
func (s *Service) LocationSpec(dl wait.Deadline, lid id.ID) (access.Spec, error) {
	return s.locationSpec(dl, lid)
}

// SwitchUnder runs the default switch of a Location under a lease of the
// given spec (runStartup, but the spec is the caller's: a spec read before a
// child was registered, amendment 481).
func (s *Service) SwitchUnder(dl wait.Deadline, spec access.Spec, lid id.ID, oldPath, newPath string) error {
	lease, ok := s.tryLease(spec)
	if !ok {
		return errors.New("busy")
	}
	defer lease.Release()
	p := startupPayload{LocationID: lid.String(), Name: defaultStorageName, Path: newPath, OldPath: oldPath}
	row, err := s.startupBegin(dl, storage.KindSwitchDefaultStorage, p, startupState{LocationID: lid.String()})
	if err != nil {
		return err
	}
	ost := s.startupStore(storage.KindSwitchDefaultStorage, p, Background, row.OperationID)
	return journal.Run(dl, ost, s.startupSteps(storage.KindSwitchDefaultStorage, p, startupRun{lane: Background, lease: lease}))
}

// RecoverUnder runs recoverStartup for a row under a lease of the given spec
// (recoverAtStart, but the spec is the caller's).
func (s *Service) RecoverUnder(dl wait.Deadline, spec access.Spec, row storage.OperationRow) error {
	lease, ok := s.tryLease(spec)
	if !ok {
		return errors.New("busy")
	}
	defer lease.Release()
	return s.recoverStartup(dl, Background, row, lease)
}

// ScannedAt is scannedAt.
var ScannedAt = scannedAt
