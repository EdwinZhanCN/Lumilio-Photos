package indexing

import (
	"testing"

	"server/internal/catalog/repo"
	"server/internal/search"
)

func TestToEmbeddingSpaceKeepsTheSearchFields(t *testing.T) {
	got := toEmbeddingSpace(repo.EmbeddingSpace{
		ID:              7,
		EmbeddingType:   "semantic",
		ModelID:         "siglip2-base-patch16-224/v1",
		Dimensions:      768,
		DistanceMetric:  "l2",
		SearchEnabled:   true,
		IsDefaultSearch: true,
	})
	want := search.EmbeddingSpace{ID: 7, ModelID: "siglip2-base-patch16-224/v1", Dimensions: 768}
	if got != want {
		t.Fatalf("toEmbeddingSpace = %+v, want %+v", got, want)
	}
}
