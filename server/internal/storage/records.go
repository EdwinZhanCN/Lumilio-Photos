package storage

import (
	"context"

	"server/internal/catalog/repo"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

// Repository is one registered Repository as the catalog records it: its
// identity and root, the marker config cached from disk, its state, and the
// name comparison rule its entries are keyed under ([RepositoryVolumeRule]).
type Repository struct {
	RepoID            uuid.UUID
	Name              string
	Path              string
	Config            repocfg.RepositoryConfig
	Reachability      storagestate.RepositoryReachability
	Activity          storagestate.RepositoryActivity
	PauseReason       string
	DefaultOwnerID    *int32
	Role              storagestate.RepoRole
	StorageLocationID uuid.UUID
	PathCase          pathsemantics.CaseMode
	PathNormalization pathsemantics.Normalization
}

// StorageLocation is one registered Storage Location as the catalog records
// it.
type StorageLocation struct {
	StorageLocationID uuid.UUID
	Name              string
	Path              string
	Kind              storagestate.StorageLocationKind
	Status            storagestate.StorageLocationStatus
	MountFingerprint  string
}

// repositoryReader is the catalog read [ReadRepository] maps; *repo.Queries
// satisfies it inside and outside a transaction, as do the narrower readers
// other packages hold.
type repositoryReader interface {
	GetRepository(ctx context.Context, repoID uuid.UUID) (repo.Repository, error)
}

// primaryRepositoryReader is the catalog read [ReadPrimaryRepository] maps.
type primaryRepositoryReader interface {
	GetPrimaryRepository(ctx context.Context) (repo.Repository, error)
}

// repositoryLister is the catalog read [ReadRepositories] maps.
type repositoryLister interface {
	ListRepositories(ctx context.Context) ([]repo.Repository, error)
}

// ReadRepository reads one registered Repository; a missing one is
// sql.ErrNoRows, as the catalog answers it.
func ReadRepository(ctx context.Context, reader repositoryReader, id uuid.UUID) (Repository, error) {
	row, err := reader.GetRepository(ctx, id)
	if err != nil {
		return Repository{}, err
	}
	return toRepository(row), nil
}

// ReadPrimaryRepository reads the Primary Repository; without one it is
// sql.ErrNoRows, as the catalog answers it.
func ReadPrimaryRepository(ctx context.Context, reader primaryRepositoryReader) (Repository, error) {
	row, err := reader.GetPrimaryRepository(ctx)
	if err != nil {
		return Repository{}, err
	}
	return toRepository(row), nil
}

// ReadRepositories lists every registered Repository in catalog order.
func ReadRepositories(ctx context.Context, lister repositoryLister) ([]Repository, error) {
	rows, err := lister.ListRepositories(ctx)
	if err != nil {
		return nil, err
	}
	return toRepositories(rows), nil
}

func toRepository(row repo.Repository) Repository {
	return Repository{
		RepoID: row.RepoID, Name: row.Name, Path: row.Path, Config: row.Config,
		Reachability: row.Reachability, Activity: row.Activity, PauseReason: row.PauseReason,
		DefaultOwnerID: row.DefaultOwnerID, Role: row.Role, StorageLocationID: row.StorageLocationID,
		PathCase: row.PathCase, PathNormalization: row.PathNormalization,
	}
}

// toRepositoryRef maps a row pointer, keeping nil.
func toRepositoryRef(row *repo.Repository) *Repository {
	if row == nil {
		return nil
	}
	repository := toRepository(*row)
	return &repository
}

// toRepositories keeps a nil list nil.
func toRepositories(rows []repo.Repository) []Repository {
	if rows == nil {
		return nil
	}
	repositories := make([]Repository, len(rows))
	for i, row := range rows {
		repositories[i] = toRepository(row)
	}
	return repositories
}

func toStorageLocation(row repo.StorageLocation) StorageLocation {
	return StorageLocation{
		StorageLocationID: row.StorageLocationID, Name: row.Name, Path: row.Path,
		Kind: row.Kind, Status: row.Status, MountFingerprint: row.MountFingerprint,
	}
}

// toStorageLocationRef maps a row pointer, keeping nil.
func toStorageLocationRef(row *repo.StorageLocation) *StorageLocation {
	if row == nil {
		return nil
	}
	storageLocation := toStorageLocation(*row)
	return &storageLocation
}
