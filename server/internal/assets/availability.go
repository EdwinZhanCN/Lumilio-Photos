package assets

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// Availability says whether an Asset's original can be opened now. It is
// read from the catalog alone, without filesystem I/O; the Asset's metadata
// stays readable whatever its availability.
type Availability string

const (
	// Available: a copy is present in a reachable repository.
	Available Availability = ""
	// Offline: every repository holding a copy is unreachable.
	Offline Availability = "offline"
	// Trashed: every copy is in its repository's trash.
	Trashed Availability = "trashed"
	// Missing: a copy went missing from its repository.
	Missing Availability = "missing"
)

// DeleteImpact is what deleting a selection of Assets would move into the
// repository trash: the present files, their bytes, and the repositories
// they are in, in the order first seen.
type DeleteImpact struct {
	Files        int
	Bytes        int64
	Repositories []RepositoryRef
}

// RepositoryRef names a repository.
type RepositoryRef struct {
	ID   uuid.UUID
	Name string
}

// Availability reports whether an Asset in lifecycleState can be opened,
// over every copy the catalog knows: it is offline only when all its
// repositories are.
func (s *assetService) Availability(ctx context.Context, assetID uuid.UUID, lifecycleState string) (Availability, error) {
	entries, err := s.readQueries.ListRepositoryEntriesForAssets(ctx, []uuid.NullUUID{{UUID: assetID, Valid: true}})
	if err != nil {
		return Available, fmt.Errorf("list entries of asset %s: %w", assetID, err)
	}
	allOffline := len(entries) > 0
	for _, entry := range entries {
		repository, err := s.readQueries.GetRepository(ctx, entry.RepositoryID)
		if err != nil {
			return Available, fmt.Errorf("read repository %s: %w", entry.RepositoryID, err)
		}
		if repository.Reachability == "active" {
			allOffline = false
		}
	}
	switch {
	case allOffline:
		return Offline, nil
	case lifecycleState == "trashed":
		return Trashed, nil
	case lifecycleState == "missing":
		return Missing, nil
	default:
		return Available, nil
	}
}

// DeleteImpact reads, from the catalog, what deleting assetIDs would move.
func (s *assetService) DeleteImpact(ctx context.Context, assetIDs []uuid.UUID) (DeleteImpact, error) {
	nullable := make([]uuid.NullUUID, 0, len(assetIDs))
	for _, id := range assetIDs {
		nullable = append(nullable, uuid.NullUUID{UUID: id, Valid: true})
	}
	entries, err := s.readQueries.ListRepositoryEntriesForAssets(ctx, nullable)
	if err != nil {
		return DeleteImpact{}, fmt.Errorf("list entries of the selection: %w", err)
	}
	impact := DeleteImpact{Repositories: []RepositoryRef{}}
	seen := map[uuid.UUID]bool{}
	for _, entry := range entries {
		if entry.State != "present" {
			continue
		}
		impact.Files++
		impact.Bytes += entry.Size
		if seen[entry.RepositoryID] {
			continue
		}
		repository, err := s.readQueries.GetRepository(ctx, entry.RepositoryID)
		if err != nil {
			return DeleteImpact{}, fmt.Errorf("read repository %s: %w", entry.RepositoryID, err)
		}
		impact.Repositories = append(impact.Repositories, RepositoryRef{ID: entry.RepositoryID, Name: repository.Name})
		seen[entry.RepositoryID] = true
	}
	return impact, nil
}

// CheckRepository reports whether the catalog knows the repository a
// lifecycle action names.
func (s *assetService) CheckRepository(ctx context.Context, id uuid.UUID) error {
	_, err := s.readQueries.GetRepository(ctx, id)
	return err
}

// Content is what the catalog knows of an Asset's bytes.
type Content struct {
	FileSize int64
	FullHash string
}

// GetContent reads the content an Asset's bytes are.
func (s *assetService) GetContent(ctx context.Context, contentID uuid.UUID) (Content, error) {
	content, err := s.readQueries.GetContentObjectByID(ctx, contentID)
	if err != nil {
		return Content{}, err
	}
	return Content{FileSize: content.FileSize, FullHash: content.FullHash}, nil
}
