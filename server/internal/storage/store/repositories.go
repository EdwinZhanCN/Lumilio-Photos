package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
)

// Repositories is the only writer of repositories: machines repository-role,
// repository-reachability and repository-activity (DESIGN 5.4). Each function
// that changes one of their columns asks the machine's table first, through
// storage.Take, so no statement writes a transition the table refuses.
type Repositories struct{}

// Found is a Repository lookup that says whether there was one.
type Found struct {
	Repo  Repo
	Found bool
}

func found(r Repo, ok bool, err error) (Found, error) { return Found{Repo: r, Found: ok}, err }

// ByID reads a Repository.
func (Repositories) ByID(rid id.ID) db.Read[Found] {
	return func(q db.Query) (Found, error) { r, ok, err := repoByID(q, rid); return found(r, ok, err) }
}

// ByPath reads the Repository registered at a canonical path.
func (Repositories) ByPath(path string) db.Read[Found] {
	return func(q db.Query) (Found, error) { r, ok, err := repoByPath(q, path); return found(r, ok, err) }
}

func repoByPath(q db.Query, path string) (Repo, bool, error) {
	r, err := repositoryByPath(q, repositoryByPathParams{Path: path})
	return oneRepo(repoRow(r), err)
}

// Primary reads the primary Repository, whatever its reachability.
func (Repositories) Primary() db.Read[Found] {
	return func(q db.Query) (Found, error) { r, ok, err := primaryRow(q); return found(r, ok, err) }
}

func primaryRow(q db.Query) (Repo, bool, error) {
	r, err := primaryRepository(q)
	return oneRepo(repoRow(r), err)
}

// List reads every Repository, newest first.
func (Repositories) List() db.Read[[]Repo] {
	return func(q db.Query) ([]Repo, error) {
		rows, err := listRepositories(q)
		if err != nil {
			return nil, err
		}
		return toRepos(rows, func(r listRepositoriesRow) repoRow { return repoRow(r) })
	}
}

// ByLocation reads the Repositories a Storage Location holds.
func (Repositories) ByLocation(lid id.ID) db.Read[[]Repo] {
	return func(q db.Query) ([]Repo, error) {
		rows, err := repositoriesByLocation(q, repositoriesByLocationParams{StorageLocationID: lid.String()})
		if err != nil {
			return nil, err
		}
		return toRepos(rows, func(r repositoriesByLocationRow) repoRow { return repoRow(r) })
	}
}

func toRepos[R any](rows []R, conv func(R) repoRow) ([]Repo, error) {
	var out []Repo
	for _, row := range rows {
		r, err := toRepo(conv(row))
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// HostOwner is the Host Owner: the primary Repository's owner when set, else
// the earliest user (by created_at, then user_id); false when there is no
// user at all (the old GetHostOwnerID).
func (Repositories) HostOwner() db.Read[owner.UserID] {
	return func(q db.Query) (owner.UserID, error) {
		r, err := hostOwner(q)
		if errors.Is(err, db.ErrNoRows) {
			return 0, nil
		}
		return owner.UserID(r.HostUser), err
	}
}

// RuntimeFacts reads the two anchors of storage-runtime-status in one snapshot.
func (Repositories) RuntimeFacts() db.Read[storage.RuntimeFacts] {
	return func(q db.Query) (storage.RuntimeFacts, error) {
		var f storage.RuntimeFacts
		n, err := countDefaultLocations(q)
		if err != nil {
			return f, err
		}
		f.HasDefaultLocation = n.Count > 0
		p, err := countPrimaries(q)
		if err != nil {
			return f, err
		}
		f.HasPrimary = p.Count > 0
		return f, nil
	}
}

// NewRepository is a Repository to register.
type NewRepository struct {
	ID       id.ID
	Name     string
	Path     string
	Config   db.JSON
	Location id.ID
	Rules    storage.VolumeRules
	// Owner is the Host Owner (Repositories.HostOwner); nil leaves the row
	// unowned until the first user registers (the follower of amendment 425).
	Owner *owner.UserID
	// Event is the column of repository-role the command is: create-primary,
	// adopt-primary, create-regular, open-existing-regular,
	// open-existing-primary or register-copy. Role is the role the row is
	// written with, which the table must allow.
	Event storage.RoleEvent
	Role  storage.RoleState
	// CreatedAt is the creation time of the marker a Repository is registered
	// from (legacy: addRepository, `config.CreatedAt`), so a registered copy
	// sorts with the Repository it was copied from; zero is the transaction's
	// instant.
	CreatedAt time.Time
}

// Create inserts a regular Repository: its reachability is `(none)` x create
// (`-> active`, or refused with ErrRepositoryExistsAtPath when another row
// holds the path; amendment 504) and its activity the machine's Initial
// `idle`. It refuses role `primary`: the only INSERT of a primary Repository
// is in CreatePrimary and AdoptPrimary, the two setup writes (INV-01).
func (Repositories) Create(p NewRepository) db.Write[Repo] {
	return func(tx db.Tx) (Repo, error) { return createRepository(tx, p, false) }
}

// CreatePrimary is the setup write `create-primary`: it inserts the primary
// Repository (INV-01). The event and role are its own.
func (Repositories) CreatePrimary(p NewRepository) db.Write[Repo] {
	p.Event, p.Role = storage.RoleOnCreatePrimary, storage.RolePrimary
	return func(tx db.Tx) (Repo, error) { return createRepository(tx, p, true) }
}

// AdoptPrimary is the setup write `adopt-primary`: it inserts the primary
// Repository from a leftover one on disk (INV-01, INV-03).
func (Repositories) AdoptPrimary(p NewRepository) db.Write[Repo] {
	p.Event, p.Role = storage.RoleOnAdoptPrimary, storage.RolePrimary
	return func(tx db.Tx) (Repo, error) { return createRepository(tx, p, true) }
}

func createRepository(tx db.Tx, p NewRepository, setup bool) (Repo, error) {
	switch {
	case p.ID.IsZero() || p.Location.IsZero() || p.Path == "":
		return Repo{}, fmt.Errorf("store: a Repository needs an id, a Location and a path")
	case p.Role != storage.RolePrimary && p.Role != storage.RoleRegular:
		return Repo{}, fmt.Errorf("store: role %q", p.Role)
	}
	from := storage.RoleNone
	if _, ok, err := primaryRow(tx); err != nil {
		return Repo{}, err
	} else if ok {
		from = storage.RolePrimary
	}
	if err := storage.Take(storage.RoleTable, from, p.Event, p.Role); err != nil {
		return Repo{}, roleRefusal(from, p.Event, err)
	}
	if p.Role == storage.RolePrimary && !setup {
		return Repo{}, fmt.Errorf("store: a primary Repository is inserted by CreatePrimary or AdoptPrimary only")
	}
	// (none) x create's refusals (amendments 504, 505), selected in the old
	// order: the Location is resolved first, then the volume is measured,
	// then the insert meets `UNIQUE(path)`. Nothing is written.
	refuse, err := createRefusal(tx, p)
	if err != nil {
		return Repo{}, err
	}
	reach, err := storage.StepCreate(storage.ReachabilityTable, storage.ReachNone, storage.ReachOnCreate, refuse)
	if err != nil {
		return Repo{}, err
	}
	activity, pauseReason := storage.ActivityIdle.Columns()
	var ownerID *int64
	if p.Owner != nil {
		v := int64(*p.Owner)
		ownerID = &v
	}
	at := now(tx)
	created := at
	if !p.CreatedAt.IsZero() {
		created = db.TimeOf(p.CreatedAt)
	}
	err = insertRepository(tx, insertRepositoryParams{
		RepoID: p.ID.String(), Name: p.Name, Path: p.Path, Config: p.Config,
		Reachability: string(reach), Activity: activity, PauseReason: pauseReason, Role: string(p.Role), DefaultOwnerID: ownerID,
		StorageLocationID: p.Location.String(), PathCase: p.Rules.Case, PathNormalization: p.Rules.Norm, CreatedAt: created, UpdatedAt: at,
	})
	if err != nil {
		return Repo{}, err
	}
	r, _, err := repoByID(tx, p.ID)
	return r, err
}

func roleRefusal(from storage.RoleState, ev storage.RoleEvent, err error) error {
	if !storage.Refused(err) {
		return err
	}
	switch {
	case from == storage.RolePrimary && (ev == storage.RoleOnCreatePrimary || ev == storage.RoleOnAdoptPrimary):
		return storage.ErrPrimaryRepositoryExists
	case from == storage.RoleNone && ev == storage.RoleOnCreateRegular:
		return storage.ErrPrimaryRepositoryRequired
	case ev == storage.RoleOnOpenExistingPrimary:
		return storage.ErrPathNotAllowed
	}
	// TODO(port): `(none) x open-existing-regular` and `(none) x register-copy`
	// are refused(UNKNOWN) in repository-role (the old open and copy carry no
	// primary-exists check): the most conservative reading refuses both until a
	// primary exists.
	return fmt.Errorf("%w: %w", storage.ErrPrimaryRepositoryRequired, err)
}

// Update is the settings of a Repository that no machine owns.
type Update struct {
	Name   string
	Config db.JSON
	Owner  *owner.UserID
}

// Update writes a Repository's name, marker config and default owner
// (rename_repository, and the config edits). Reachability and activity are
// absent on purpose: their machines own those columns.
func (Repositories) Update(rid id.ID, u Update) db.Write[Repo] {
	return func(tx db.Tx) (Repo, error) {
		var ownerID *int64
		if u.Owner != nil {
			v := int64(*u.Owner)
			ownerID = &v
		}
		res, err := updateRepository(tx, updateRepositoryParams{
			RepoID: rid.String(), Name: u.Name, Config: u.Config, DefaultOwnerID: ownerID, UpdatedAt: now(tx),
		})
		if err != nil {
			return Repo{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return Repo{}, storage.ErrRepositoryNotFound
		}
		r, _, err := repoByID(tx, rid)
		return r, err
	}
}

// Seen is what a reconcile pass saw of one Repository.
type Seen uint8

// The observations of repository-reachability.
const (
	SeenPresentValid  Seen = iota // directory present, marker valid with this id
	SeenAbsent                    // path positively absent
	SeenIdentity                  // marker missing, unparseable, or another id
	SeenUnreadable                // permission denied or unknown: the row is kept
	SeenOwnershipLost             // the runtime lock is held by another process
)

// Reached is the result of one reconcile write.
type Reached struct {
	Repo    Repo
	Changed bool
	// Skipped is a Repository in maintenance the pass did not own.
	Skipped bool
}

// Reconcile writes what a pass observed under the Repository's lease
// (reconcile-present-valid, -absent, -identity, -unreadable, ownership-lost).
// A Repository in maintenance is skipped unless `released`: the caller holds
// the lease and no running journal names it, so the flag has no owner and is
// cleared to `active` with its activity (the lease-holding caller reconciles again from disk in the same pass before releasing; repository-reachability.md, amendment 086).
func (Repositories) Reconcile(rid id.ID, seen Seen, released bool) db.Write[Reached] {
	return func(tx db.Tx) (Reached, error) {
		var ev storage.ReachEvent
		switch seen {
		case SeenPresentValid:
			ev = storage.ReachOnReconcilePresentValid
		case SeenAbsent:
			ev = storage.ReachOnReconcileAbsent
		case SeenIdentity:
			ev = storage.ReachOnReconcileIdentity
		case SeenUnreadable:
			ev = storage.ReachOnReconcileUnreadable
		case SeenOwnershipLost:
			ev = storage.ReachOnOwnershipLost
		default:
			return Reached{}, fmt.Errorf("store: observation %d", seen)
		}
		r, ok, err := repoByID(tx, rid)
		if err != nil {
			return Reached{}, err
		}
		if !ok {
			return Reached{}, noRepo(ev)
		}
		var to storage.ReachState
		switch seen {
		case SeenPresentValid:
			to = storage.ReachActive
		case SeenAbsent, SeenOwnershipLost:
			to = storage.ReachOffline
		case SeenIdentity:
			to = storage.ReachIdentityError
		case SeenUnreadable:
			to = r.Reachability
		}
		if r.Reachability == storage.ReachMaintenance {
			if !released || seen == SeenOwnershipLost {
				return Reached{Repo: r, Skipped: true}, nil
			}
			if err := storage.Take(storage.ReachabilityTable, r.Reachability, ev, storage.ReachActive); err != nil {
				return Reached{}, repoRefusal(err)
			}
			if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnMaintenanceEnd, storage.ActivityIdle); err != nil {
				if storage.Refused(err) {
					return Reached{Repo: r, Skipped: true}, nil // the activity is not this maintenance's: not ours to release
				}
				return Reached{}, err
			}
			if err := setReach(tx, rid, storage.ReachActive, true); err != nil {
				return Reached{}, err
			}
			r, _, err = repoByID(tx, rid)
			return Reached{Repo: r, Changed: true}, err
		}
		if err := storage.Take(storage.ReachabilityTable, r.Reachability, ev, to); err != nil {
			return Reached{}, repoRefusal(err)
		}
		if to == r.Reachability {
			return Reached{Repo: r}, nil
		}
		if err := setReach(tx, rid, to, false); err != nil {
			return Reached{}, err
		}
		r, _, err = repoByID(tx, rid)
		return Reached{Repo: r, Changed: true}, err
	}
}

// setReach writes the reachability column; idle also clears the pause of
// the maintenance the row leaves.
func setReach(tx db.Tx, rid id.ID, to storage.ReachState, idle bool) error {
	if idle {
		return writeReachIdle(tx, writeReachIdleParams{RepoID: rid.String(), Reachability: string(to), UpdatedAt: now(tx)})
	}
	return writeReach(tx, writeReachParams{RepoID: rid.String(), Reachability: string(to), UpdatedAt: now(tx)})
}

// BeginMaintenance enters persisted maintenance (maintenance-begin of both
// repository-reachability and repository-activity): reachability becomes
// `maintenance`, activity `paused / maintenance`. It needs the Repository
// idle and not already in maintenance, else it is busy. The row as it was is
// answered, so the command knows what its end restores.
func (Repositories) BeginMaintenance(rid id.ID) db.Write[Repo] {
	return func(tx db.Tx) (Repo, error) {
		r, ok, err := repoByID(tx, rid)
		if err != nil {
			return Repo{}, err
		}
		if !ok {
			return Repo{}, noRepo(storage.ReachOnMaintenanceBegin)
		}
		if err := storage.Take(storage.ReachabilityTable, r.Reachability, storage.ReachOnMaintenanceBegin, storage.ReachMaintenance); err != nil {
			return Repo{}, repoRefusal(err)
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnMaintenanceBegin, storage.ActivityPausedMaintenance); err != nil {
			return Repo{}, repoRefusal(err)
		}
		return r, beginMaintenance(tx, beginMaintenanceParams{RepoID: rid.String(), UpdatedAt: now(tx)})
	}
}

// EndEvent is the column of repository-reachability that ends a maintenance.
type EndEvent uint8

// The ways a maintenance ends.
const (
	EndByCommand  EndEvent = iota // maintenance-end: the caller's chosen reachability
	EndByRekey                    // rekey-finish: the index was rekeyed
	EndByRecovery                 // crash-restart: an orphaned flag released
)

// EndMaintenance ends maintenance with the reachability the caller chose
// (active, offline or identity_error); the activity goes back to `idle`.
func (Repositories) EndMaintenance(rid id.ID, to storage.ReachState, by EndEvent) db.Write[Repo] {
	return func(tx db.Tx) (Repo, error) {
		ev := storage.ReachOnMaintenanceEnd
		switch by {
		case EndByRekey:
			ev = storage.ReachOnRekeyFinish
		case EndByRecovery:
			ev = storage.ReachOnCrashRestart
		case EndByCommand:
		}
		r, ok, err := repoByID(tx, rid)
		if err != nil {
			return Repo{}, err
		}
		if !ok {
			// crash-restart's `(none)` cell is `-> (none)`: no row, nothing
			// written; maintenance-end and rekey-finish refuse.
			return Repo{}, noRepo(ev)
		}
		if err := storage.Take(storage.ReachabilityTable, r.Reachability, ev, to); err != nil {
			return Repo{}, repoRefusal(err)
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnMaintenanceEnd, storage.ActivityIdle); err != nil {
			return Repo{}, repoRefusal(err)
		}
		if err := setReach(tx, rid, to, true); err != nil {
			return Repo{}, err
		}
		r, _, err = repoByID(tx, rid)
		return r, err
	}
}

// Cutover is the relocate transaction of a Repository: path, Location and,
// when the volume's rules were re-measured, the rules.
type Cutover struct {
	Path     string
	Location id.ID
	// Rules, when set, replaces the Repository's volume rules; the caller
	// keeps the Repository in maintenance until every entry key agrees.
	Rules *storage.VolumeRules
}

// CutOver moves a Repository in maintenance to a new path (`path-cutover`):
// the row stays in maintenance. Any other reachability is refused; so are a
// destination Location with no row, re-measured rules that are not
// qualified and a path another Repository's row holds: the maintenance
// cell's refusals (amendments 504, 505), selected in its one step, with
// nothing written.
func (Repositories) CutOver(rid id.ID, c Cutover) db.Write[Repo] {
	return func(tx db.Tx) (Repo, error) {
		if c.Path == "" || c.Location.IsZero() {
			return Repo{}, fmt.Errorf("store: a cutover needs a path and a Location")
		}
		r, ok, err := repoByID(tx, rid)
		if err != nil {
			return Repo{}, err
		}
		if !ok {
			return Repo{}, noRepo(storage.ReachOnPathCutover)
		}
		refuse, err := cutoverRefusal(tx, rid, c)
		if err != nil {
			return Repo{}, err
		}
		if err := storage.StepTo(storage.ReachabilityTable, r.Reachability, storage.ReachOnPathCutover, storage.ReachMaintenance, refuse); err != nil {
			if refuse != nil && errors.Is(err, refuse) {
				return Repo{}, err
			}
			return Repo{}, repoRefusal(err)
		}
		rules := r.Rules
		if c.Rules != nil {
			rules = *c.Rules
		}
		err = cutOver(tx, cutOverParams{
			RepoID: rid.String(), Path: c.Path, StorageLocationID: c.Location.String(), PathCase: rules.Case, PathNormalization: rules.Norm, UpdatedAt: now(tx),
		})
		if err != nil {
			return Repo{}, err
		}
		r, _, err = repoByID(tx, rid)
		return r, err
	}
}

// createRefusal is the fact that selects a refusal of `(none)` x create
// (amendments 504, 505), or nil: the Location the row names has no row
// (ErrStorageLocationNotFound, the insert's `REFERENCES storage_locations`),
// the volume's rules are not qualified (ErrVolumeUnqualified), another row
// holds the path (ErrRepositoryExistsAtPath, `UNIQUE(path)`). The order is
// the old one: the Location is resolved (server/internal/storage/repo_manager.go:390-397), the
// volume measured (:401-405), then the insert (:407-424).
func createRefusal(tx db.Tx, p NewRepository) (refuse, err error) {
	if _, ok, err := locByID(tx, p.Location); err != nil {
		return nil, err
	} else if !ok {
		return storage.ErrStorageLocationNotFound, nil
	}
	if !p.Rules.Qualified() {
		return storage.ErrVolumeUnqualified, nil
	}
	if _, ok, err := repoByPath(tx, p.Path); err != nil {
		return nil, err
	} else if ok {
		return storage.ErrRepositoryExistsAtPath, nil
	}
	return nil, nil
}

// cutoverRefusal is the fact that selects a refusal of `maintenance` x
// path-cutover (amendments 504, 505), or nil: re-measured rules that are not qualified
// (ErrVolumeUnqualified; the old reconnect qualifies the destination first,
// server/internal/storage/repo_reconnect.go:209-214), a destination Location with no row
// (ErrStorageLocationNotFound, :216-225), another Repository's row at the
// path (ErrRepositoryExistsAtPath, `UNIQUE(path)`, :347-380).
func cutoverRefusal(tx db.Tx, rid id.ID, c Cutover) (refuse, err error) {
	if c.Rules != nil && !c.Rules.Qualified() {
		return storage.ErrVolumeUnqualified, nil
	}
	if _, ok, err := locByID(tx, c.Location); err != nil {
		return nil, err
	} else if !ok {
		return storage.ErrStorageLocationNotFound, nil
	}
	if other, ok, err := repoByPath(tx, c.Path); err != nil {
		return nil, err
	} else if ok && other.ID != rid {
		return storage.ErrRepositoryExistsAtPath, nil
	}
	return nil, nil
}

// BeginActivity takes the activity lease of an active, idle Repository for a
// holder (begin-activity): `importing` or `processing`. Anything else is busy:
// the reachability half of the guard is repository-reachability's
// begin-activity, stepped first in the same transaction (amendment 487), the
// activity half repository-activity's.
func (Repositories) BeginActivity(rid id.ID, to storage.ActivityState, holder string) db.Write[Repo] {
	return func(tx db.Tx) (Repo, error) {
		if (to != storage.ActivityImporting && to != storage.ActivityProcessing) || holder == "" {
			return Repo{}, fmt.Errorf("store: begin-activity needs importing or processing and a holder")
		}
		r, ok, err := repoByID(tx, rid)
		if err != nil {
			return Repo{}, err
		}
		if !ok {
			return Repo{}, noRepo(storage.ReachOnBeginActivity)
		}
		if err := storage.Take(storage.ReachabilityTable, r.Reachability, storage.ReachOnBeginActivity, storage.ReachActive); err != nil {
			return Repo{}, repoRefusal(err)
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnBeginActivity, to); err != nil {
			return Repo{}, repoRefusal(err)
		}
		a, _ := to.Columns()
		if err := beginActivity(tx, beginActivityParams{RepoID: rid.String(), Activity: a, ActivityHolder: holder, UpdatedAt: now(tx)}); err != nil {
			return Repo{}, err
		}
		r, _, err = repoByID(tx, rid)
		return r, err
	}
}

// FinishActivity releases the lease (finish-activity): it writes only while
// the row still carries this holder's token and the activity; else the
// outcome is the row's own state (`-> s`) and nothing is written (a stale
// clear and a later holder may have come between, amendment 091). An idle or
// paused row is the cell's refusal (no row matches `activity = X`), answered
// as the same no-op; a refusal of any other row is ErrRepositoryBusy.
func (Repositories) FinishActivity(rid id.ID, held storage.ActivityState, holder string) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		r, ok, err := repoByID(tx, rid)
		if err != nil || !ok {
			return false, err
		}
		to := storage.ActivityIdle
		if r.Activity != held || r.Holder != holder || holder == "" {
			to = r.Activity // not this holder's lease: `-> s`
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnFinishActivity, to); err != nil {
			if storage.Refused(err) && (r.Activity == storage.ActivityIdle || r.Activity.Paused()) {
				return false, nil // no row matches `activity = X`: a harmless no-op
			}
			return false, repoRefusal(err)
		}
		if to == r.Activity {
			return false, nil
		}
		return true, toIdle(tx, rid)
	}
}

// Clear says which row a stale clear may take.
type Clear struct {
	// Holder is the token of a held activity with no live holder.
	Holder string
	// Any clears whatever activity the row holds: a detach or reconnect of a
	// Repository whose original is positively unavailable.
	Any bool
}

// StaleClear returns a non-idle activity to idle (stale-clear): a held one
// whose token has no live holder, or any one of a Repository being detached
// or reconnected while unavailable. It writes nothing for an idle row (the
// cell's refusal) or a row that carries another token: the token the pass
// listed is no longer the row's, which `-> s` leaves as it became (a new
// holder, a pre-write pause, a maintenance; amendments 092 M12, 487). Both
// answer false.
func (Repositories) StaleClear(rid id.ID, c Clear) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		r, ok, err := repoByID(tx, rid)
		if err != nil || !ok {
			return false, err
		}
		to := storage.ActivityIdle
		if r.Activity != storage.ActivityIdle && !c.Any && (r.Holder == "" || r.Holder != c.Holder) {
			to = r.Activity // not the listed token's row any more: `-> s`
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnStaleClear, to); err != nil {
			if r.Activity == storage.ActivityIdle && storage.Refused(err) {
				return false, nil // idle x stale-clear refuses: nothing to clear
			}
			return false, repoRefusal(err)
		}
		if to == r.Activity {
			return false, nil
		}
		return true, toIdle(tx, rid)
	}
}

func toIdle(tx db.Tx, rid id.ID) error {
	return clearActivity(tx, clearActivityParams{RepoID: rid.String(), UpdatedAt: now(tx)})
}

// ResetHeld is the startup reset of every held activity (crash-restart): the
// holder registry is empty at every start, so scanning, importing and
// processing rows are all stale. It answers the number of rows reset.
func (Repositories) ResetHeld() db.Write[int64] {
	return func(tx db.Tx) (int64, error) {
		for _, a := range []storage.ActivityState{storage.ActivityScanning, storage.ActivityImporting, storage.ActivityProcessing} {
			if err := storage.Take(storage.ActivityTable, a, storage.ActivityOnCrashRestart, storage.ActivityIdle); err != nil {
				return 0, err
			}
		}
		res, err := resetHeld(tx, resetHeldParams{UpdatedAt: now(tx)})
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
}

// PauseLowSpace is the capacity monitor's capacity-short (the 30-second or
// boot pass, which pauses an unwritable directory too): PauseLowSpaceLook
// with the monitor's look.
func (Repositories) PauseLowSpace(rid id.ID) db.Write[bool] {
	return Repositories{}.PauseLowSpaceLook(rid, storage.CapacityLook{})
}

// PauseLowSpaceLook takes capacity-short for the look that found the volume
// short: an active, idle Repository goes `paused / low_space` and answers
// true, unless the look is the pre-write check and found the directory not
// writable (it returns ErrRepositoryReadOnly before any pause; amendment 487).
// Every other row takes the outcome storage.DecideCapacityShort reads from
// the cell and writes nothing, answering false: an idle row that is not
// active stays idle, a held activity and `paused / low_space` stay as they
// are, and a maintenance or manual pause is the cell's refusal.
//
// No intent is kept over a held row: it is left as it is, and the next
// capacity look (monitor pass or pre-write check) finds it idle and
// re-derives the pause from the volume.
func (Repositories) PauseLowSpaceLook(rid id.ID, look storage.CapacityLook) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		r, ok, err := repoByID(tx, rid)
		if err != nil || !ok {
			return false, err
		}
		to, err := storage.DecideCapacityShort(r.Activity, r.Reachability, look)
		if err != nil {
			if storage.Refused(err) {
				return false, nil // the cell refuses the event here: nothing to write
			}
			return false, err
		}
		if to == r.Activity {
			return false, nil
		}
		err = pauseLowSpace(tx, pauseLowSpaceParams{RepoID: rid.String(), UpdatedAt: now(tx)})
		return err == nil, err
	}
}

// ResumeLowSpace returns a `paused / low_space` active Repository to idle
// (capacity-recovered). The reachability column is stepped first in the same
// transaction (amendment 488): a row that is not active is refused there and
// keeps its pause. Any row the activity cell refuses answers false too; both
// write nothing.
func (Repositories) ResumeLowSpace(rid id.ID) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		r, ok, err := repoByID(tx, rid)
		if err != nil {
			return false, err
		}
		if !ok {
			// (none) x capacity-recovered: the guarded update matches no
			// row, answered as the other refusals here: nothing written.
			if err := noRepo(storage.ReachOnCapacityRecovered); err != nil && !storage.Refused(err) {
				return false, err
			}
			return false, nil
		}
		if err := storage.Take(storage.ReachabilityTable, r.Reachability, storage.ReachOnCapacityRecovered, storage.ReachActive); err != nil {
			if storage.Refused(err) {
				return false, nil // not active: the resume matches no row
			}
			return false, err
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnCapacityRecovered, storage.ActivityIdle); err != nil {
			if storage.Refused(err) {
				return false, nil // the table does not take the event here: nothing to write
			}
			return false, err
		}
		return true, toIdle(tx, rid)
	}
}

// ResumeManual ends a manual pause (manual-pause); any other state refuses.
func (Repositories) ResumeManual(rid id.ID) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		r, ok, err := repoByID(tx, rid)
		if err != nil || !ok {
			return false, err
		}
		if err := storage.Take(storage.ActivityTable, r.Activity, storage.ActivityOnManualPause, storage.ActivityIdle); err != nil {
			if storage.Refused(err) {
				return false, nil // the table does not take the event here: nothing to write
			}
			return false, err
		}
		return true, toIdle(tx, rid)
	}
}

// DeleteRepository is the one statement that deletes a Repository row
// (followers.tsv `confine`), called only by storage/compose.RemoveRepository
// after the rehomes and the purge (amendment 304). The Repository must be in
// maintenance (detach) and not primary.
func DeleteRepository(tx db.Tx, rid id.ID) error {
	r, ok, err := repoByID(tx, rid)
	if err != nil {
		return err
	}
	if !ok {
		return noRepo(storage.ReachOnDetach)
	}
	if err := storage.TakeDelete(storage.RoleTable, r.Role, storage.RoleOnDetach); err != nil {
		return fmt.Errorf("%w: the primary repository is protected", storage.ErrRepositoryBusy)
	}
	if err := storage.TakeDelete(storage.ReachabilityTable, r.Reachability, storage.ReachOnDetach); err != nil {
		return repoRefusal(err)
	}
	// sqlc:unsupported confine DeleteRepository
	_, err = tx.Exec("DELETE FROM repositories WHERE repo_id = ?1", rid.String())
	return err
}

// noRepo is the answer for a Repository id that names no row: the `(none)` x
// ev cell of repository-reachability. A refusal is the cell's sentinel joined
// with it; nil is a `-> (none)` cell, no row and nothing written (DESIGN 5.3,
// amendments 443, 504). The cell's sentinel is the old read's: a command's
// read that misses is ErrRepositoryNotFound; begin-activity's guarded update
// that matches no row (`BeginRepositoryActivity`, `:one`) is the same answer
// as a busy row, ErrRepositoryBusy (server/internal/storage/repo_manager.go:1236-1238,1267-1270).
func noRepo(ev storage.ReachEvent) error {
	sentinel := storage.ErrRepositoryNotFound
	if ev == storage.ReachOnBeginActivity {
		sentinel = storage.ErrRepositoryBusy
	}
	return storage.StepAbsent(storage.ReachabilityTable, storage.ReachNone, ev, sentinel)
}

// repoRefusal maps a table refusal of a Repository's machines to the busy
// refusal the old statements (`WHERE reachability <> 'maintenance' AND
// activity = 'idle'` matching no row) answered.
func repoRefusal(err error) error {
	if storage.Refused(err) {
		return fmt.Errorf("%w: %w", storage.ErrRepositoryBusy, err)
	}
	return err
}
