package storage

import (
	"context"
	"path/filepath"

	"server/internal/storage/hostfs"
)

func acquireRepositoryPathLock(ctx context.Context, repositoryPath string, exclusive bool) (func(), error) {
	return acquirePathLock(ctx, filepath.Join(repositoryPath, ".lumiliorepo.lock"), exclusive)
}

func acquireStorageLocationPathLock(ctx context.Context, storageLocationPath string, exclusive bool) (func(), error) {
	return acquirePathLock(ctx, filepath.Join(storageLocationPath, ".lumilioroot.lock"), exclusive)
}

func acquirePathLock(ctx context.Context, lockPath string, exclusive bool) (func(), error) {
	return OSRepositoryLockProvider{}.Acquire(ctx, lockPath, exclusive)
}

func InspectRepositoryLock(path, targetType string) (hostfs.LockInfo, error) {
	return OSRepositoryLockProvider{}.Inspect(path, targetType)
}

func inspectLocalRepositoryLock(path, targetType string) (hostfs.LockInfo, error) {
	name := ".lumiliorepo.lock"
	if targetType == "storage_location" {
		name = ".lumilioroot.lock"
	}
	return hostfs.InspectLock(filepath.Join(path, name))
}
