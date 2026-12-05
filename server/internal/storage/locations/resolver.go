package locations

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/google/uuid"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
)

var ErrAssetUnavailable = errors.New("asset has no available present file")

// reader is the catalog reads a resolve needs; the catalog's reader-side
// queries satisfy it.
type reader interface {
	ListPresentRepositoryEntriesForAsset(context.Context, uuid.NullUUID) ([]repo.RepositoryEntry, error)
	GetRepository(context.Context, uuid.UUID) (repo.Repository, error)
}

type Resolver struct {
	reader reader
	files  *storage.RepositoryFSFactory
}

func NewResolver(reader reader, files *storage.RepositoryFSFactory) *Resolver {
	return &Resolver{reader: reader, files: files}
}

// OpenedMedia is one opened original in the Repository Catalog. entry is the
// scan index row the file was resolved from; its stat tuple is what the
// catalog last proved.
type OpenedMedia struct {
	File       *os.File
	Repository *storage.RepositoryFS
	Catalog    storage.Repository
	Path       layout.Path
	entry      repo.RepositoryEntry
}

func (opened *OpenedMedia) Close() error {
	if opened == nil {
		return nil
	}
	var fileErr, repositoryErr error
	if opened.File != nil {
		fileErr = opened.File.Close()
		opened.File = nil
	}
	if opened.Repository != nil {
		repositoryErr = opened.Repository.Close()
		opened.Repository = nil
	}
	return errors.Join(fileErr, repositoryErr)
}

// MatchesCatalog reports whether a fresh observation of the opened file still
// has the stat tuple the scan index recorded for it.
func (opened *OpenedMedia) MatchesCatalog(observation storage.FileObservation) bool {
	entry := opened.entry
	return entry.Size == observation.Size && entry.MtimeNs == observation.ModTimeNS &&
		equalInt64(entry.CtimeNs, observation.ChangeTimeNS) && equalString(entry.FileID, observation.FileIdentity)
}

func equalInt64(left, right *int64) bool {
	return (left == nil && right == nil) || (left != nil && right != nil && *left == *right)
}

func equalString(left, right *string) bool {
	return (left == nil && right == nil) || (left != nil && right != nil && *left == *right)
}

func (r *Resolver) OpenAsset(ctx context.Context, assetID uuid.UUID) (*OpenedMedia, error) {
	if r == nil || r.reader == nil || r.files == nil {
		return nil, ErrAssetUnavailable
	}
	entries, err := r.reader.ListPresentRepositoryEntriesForAsset(ctx, uuid.NullUUID{UUID: assetID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list present asset entries: %w", err)
	}
	var unavailable error
	for _, entry := range entries {
		repositoryPath, err := layout.ParseMedia(entry.Path)
		if err != nil {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		repository, err := storage.ReadRepository(ctx, r.reader, entry.RepositoryID)
		if err != nil {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		repositoryFS, err := r.files.OpenContext(ctx, repository)
		if err != nil {
			unavailable = errors.Join(unavailable, err)
			continue
		}
		file, err := repositoryFS.OpenMedia(repositoryPath)
		if err != nil {
			_ = repositoryFS.Close()
			unavailable = errors.Join(unavailable, err)
			continue
		}
		return &OpenedMedia{File: file, Repository: repositoryFS, Catalog: repository, Path: repositoryPath, entry: entry}, nil
	}
	if unavailable != nil {
		return nil, fmt.Errorf("%w: %w", ErrAssetUnavailable, unavailable)
	}
	return nil, ErrAssetUnavailable
}

// ErrRepositoryUnresolved wraps the failure to look up the Repository a
// private file is stored in, as distinct from failing to open the file.
var ErrRepositoryUnresolved = errors.New("repository cannot be resolved")

// OpenPrivate opens the private file at repositoryPath (a thumbnail or another
// derived artifact) in the Repository repositoryID names. The caller closes
// both the file and the RepositoryFS.
func (r *Resolver) OpenPrivate(ctx context.Context, repositoryID uuid.UUID, repositoryPath layout.Path) (*storage.RepositoryFS, *os.File, error) {
	if r == nil || r.reader == nil || r.files == nil {
		return nil, nil, ErrRepositoryUnresolved
	}
	repository, err := storage.ReadRepository(ctx, r.reader, repositoryID)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrRepositoryUnresolved, err)
	}
	repositoryFS, err := r.files.OpenContext(ctx, repository)
	if err != nil {
		return nil, nil, err
	}
	file, err := repositoryFS.OpenPrivate(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, nil, err
	}
	return repositoryFS, file, nil
}

func (r *Resolver) LocalAssetPath(ctx context.Context, assetID uuid.UUID) (*OpenedMedia, string, error) {
	opened, err := r.OpenAsset(ctx, assetID)
	if err != nil {
		return nil, "", err
	}
	localPath, err := opened.Repository.LocalMediaPath(opened.Path)
	if err != nil {
		_ = opened.Close()
		return nil, "", err
	}
	return opened, localPath, nil
}
