package service

import (
	"testing"

	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCollectFaceClusteringScopesDeduplicatesByScope(t *testing.T) {
	t.Parallel()

	repositoryID := uuid.UUID{9, 8, 7, 6}
	ownerID := int32(7)
	modelA := "model-a"
	modelB := "model-b"

	scopes := collectFaceClusteringScopes([]repo.GetFaceClusteringCandidatesRow{
		{RepositoryID: repositoryID, OwnerID: &ownerID, EmbeddingModel: &modelA},
		{RepositoryID: repositoryID, OwnerID: &ownerID, EmbeddingModel: &modelA},
		{RepositoryID: repositoryID, OwnerID: &ownerID, EmbeddingModel: &modelB},
	})

	require.Len(t, scopes, 2)
	require.Equal(t, normalizedName(&modelA), scopes[0].EmbeddingModel)
	require.Equal(t, normalizedName(&modelB), scopes[1].EmbeddingModel)
}
