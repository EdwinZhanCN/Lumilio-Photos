package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
)

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("store: stored id %q: %w", s, err)
	}
	return v, nil
}

// locationRow is the storage_locations row every Location read of
// queries.sql returns: the generated row types of LocationByID,
// LocationByPath, DefaultLocation and ListLocations have its fields, in its
// order, and convert to it.
type locationRow = locationByIDRow

func toLocation(r locationRow) (storage.Location, error) {
	v, err := parseID(r.StorageLocationID)
	if err != nil {
		return storage.Location{}, err
	}
	return storage.Location{
		ID: v, Name: r.Name, Path: r.Path, Kind: storage.LocationKind(r.Kind), Status: storage.LocationStatus(r.Status),
		MountFingerprint: r.MountFingerprint, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}, nil
}

// oneLocation reads a Location row of a :one query: no row is not found, not
// an error.
func oneLocation(r locationRow, err error) (storage.Location, bool, error) {
	if errors.Is(err, db.ErrNoRows) {
		return storage.Location{}, false, nil
	}
	if err != nil {
		return storage.Location{}, false, err
	}
	l, err := toLocation(r)
	return l, err == nil, err
}

// Repo is a Repository row with the holder token of its held activity.
type Repo struct {
	storage.Repository
	// Holder is the token of the holder of a held activity, "" otherwise.
	Holder string
}

// repoRow is the repositories row every Repository read of queries.sql
// returns: the generated row types of RepositoryByID, RepositoryByPath,
// PrimaryRepository, ListRepositories and RepositoriesByLocation have its
// fields, in its order, and convert to it.
type repoRow = repositoryByIDRow

func toRepo(row repoRow) (Repo, error) {
	var r Repo
	var err error
	if r.ID, err = parseID(row.RepoID); err != nil {
		return Repo{}, err
	}
	if r.Location, err = parseID(row.StorageLocationID); err != nil {
		return Repo{}, err
	}
	if r.Activity, err = storage.ActivityOf(row.Activity, row.PauseReason); err != nil {
		return Repo{}, err
	}
	r.Name, r.Path, r.Holder = row.Name, row.Path, row.ActivityHolder
	r.Rules.Case, r.Rules.Norm = row.PathCase, row.PathNormalization
	r.Config, r.Reachability, r.Role = row.Config, storage.ReachState(row.Reachability), storage.RoleState(row.Role)
	if row.DefaultOwnerID != nil {
		u := owner.UserID(*row.DefaultOwnerID)
		r.DefaultOwner = &u
	}
	r.CreatedAt, r.UpdatedAt = row.CreatedAt.Time, row.UpdatedAt.Time
	return r, nil
}

// oneRepo reads a Repository row of a :one query: no row is not found, not
// an error.
func oneRepo(r repoRow, err error) (Repo, bool, error) {
	if errors.Is(err, db.ErrNoRows) {
		return Repo{}, false, nil
	}
	if err != nil {
		return Repo{}, false, err
	}
	repo, err := toRepo(r)
	return repo, err == nil, err
}

func repoByID(q db.Query, rid id.ID) (Repo, bool, error) {
	return oneRepo(repositoryByID(q, repositoryByIDParams{RepoID: rid.String()}))
}

func locByID(q db.Query, lid id.ID) (storage.Location, bool, error) {
	return oneLocation(locationByID(q, locationByIDParams{StorageLocationID: lid.String()}))
}

func now(tx db.Tx) db.Time { return db.TimeOf(tx.Now()) }
