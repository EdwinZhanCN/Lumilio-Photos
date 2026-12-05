package testfixture

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/repocfg"
	"server/internal/storage/rootcfg"
	"server/internal/storage/storagestate"
)

// CatalogRepository is a fresh, migrated catalog with one owner and one
// active regular Repository it owns, registered on an external Storage
// Location; both markers are on disk.
type CatalogRepository struct {
	DB         *catalog.DB
	Repository storage.Repository
	OwnerID    int32
}

// NewCatalogRepository builds a [CatalogRepository] whose catalog, Storage
// Location, and Repository live in t's temporary directories.
func NewCatalogRepository(t testing.TB, name string) CatalogRepository {
	t.Helper()
	ctx := t.Context()
	catalogDirectory := t.TempDir()
	if err := os.Chmod(catalogDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(catalogDirectory, "catalog.sqlite3")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = database.Close(closeCtx)
	})
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner, err := database.Queries.CreateUser(ctx, repo.CreateUserParams{
		Username: name + "-owner", Password: "unused", DisplayName: name + " owner", Role: "admin",
		WebauthnUserHandle: []byte(name + "-owner"),
	})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	locationID := uuid.New()
	rootConfig := rootcfg.New(name + " root")
	rootConfig.ID = locationID.String()
	if err := rootConfig.Save(root); err != nil {
		t.Fatal(err)
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	if _, err := database.Queries.UpsertStorageLocation(ctx, repo.UpsertStorageLocationParams{
		StorageLocationID: locationID, Name: name + " root", Path: root,
		Kind: storagestate.StorageLocationKindExternal, Status: storagestate.StorageLocationStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	repositoryPath := filepath.Join(root, name)
	if err := os.Mkdir(repositoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	repositoryID := uuid.New()
	repositoryConfig := repocfg.NewRepositoryConfig(name)
	repositoryConfig.ID = repositoryID.String()
	if err := repositoryConfig.SaveConfigToFile(repositoryPath); err != nil {
		t.Fatal(err)
	}
	rule, err := pathsemantics.Probe(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	created, err := database.Queries.CreateRepository(ctx, repo.CreateRepositoryParams{
		RepoID: repositoryID, Name: name, Path: repositoryPath, Config: *repositoryConfig,
		Role: storagestate.RepoRoleRegular, Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityIdle,
		CreatedAt: now, UpdatedAt: now, StorageLocationID: locationID, DefaultOwnerID: &owner.UserID,
		PathCase: rule.Case, PathNormalization: rule.Normalization,
	})
	if err != nil {
		t.Fatal(err)
	}
	repository, err := storage.ReadRepository(ctx, database.Queries, created.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	return CatalogRepository{DB: database, Repository: repository, OwnerID: owner.UserID}
}
