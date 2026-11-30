package indexing

import (
	"context"
	"fmt"
	"strings"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// AssetTagSourceZeroshot is the asset_tags.source value for tags written
// by the zero-shot classifier.
const AssetTagSourceZeroshot = "zeroshot"

// AssetTagSourceUser is the asset_tags.source value for tags a user adds by
// hand. It must match the asset_tags_source_check constraint ('user').
const AssetTagSourceUser = "user"

type AIGeneratedTag struct {
	Name       string
	Confidence float32
	Source     string
	Category   string
}

type AIGeneratedTagService interface {
	ReplaceAssetAIGeneratedTags(ctx context.Context, assetID uuid.UUID, tags []AIGeneratedTag, sources []string) error
}

// ApplyAIGeneratedTagsTx replaces generated tags inside a caller-owned catalog
// transaction. User tags remain untouched because only the supplied generated
// sources are removed.
func ApplyAIGeneratedTagsTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, tags []AIGeneratedTag, sources []string) error {
	if queries == nil || assetID == uuid.Nil {
		return fmt.Errorf("generated tag commit is incomplete")
	}
	normalizedSources := normalizeAssetTagSources(sources)
	if len(normalizedSources) > 0 {
		if err := queries.RemoveAssetTagsBySources(ctx, repo.RemoveAssetTagsBySourcesParams{AssetID: assetID, Sources: dbtypes.StringsJSONParam(normalizedSources)}); err != nil {
			return fmt.Errorf("remove existing ai tags: %w", err)
		}
	}
	for _, tag := range dedupeAIGeneratedTags(tags) {
		dbTag, err := getOrCreateTagByNameTx(ctx, queries, tag.Name, tag.Category)
		if err != nil {
			return err
		}
		if err := queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: assetID, TagID: dbTag.TagID, Confidence: float64(tag.Confidence), Source: normalizeAssetTagSource(tag.Source)}); err != nil {
			return fmt.Errorf("attach tag %q to asset: %w", tag.Name, err)
		}
	}
	return nil
}

type aiGeneratedTagService struct {
	queries *repo.Queries
}

func NewAIGeneratedTagService(queries *repo.Queries) AIGeneratedTagService {
	return &aiGeneratedTagService{queries: queries}
}

func (s *aiGeneratedTagService) ReplaceAssetAIGeneratedTags(ctx context.Context, assetID uuid.UUID, tags []AIGeneratedTag, sources []string) error {
	return ApplyAIGeneratedTagsTx(ctx, s.queries, assetID, tags, sources)
}

func getOrCreateTagByNameTx(ctx context.Context, queries *repo.Queries, name, category string) (*repo.Tag, error) {
	tag, err := queries.GetTagByName(ctx, name)
	if err == nil {
		return &tag, nil
	}

	params := repo.CreateTagParams{
		TagName:       name,
		IsAiGenerated: true,
	}
	if category != "" {
		params.Category = &category
	}

	dbTag, err := queries.CreateTag(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("create tag %q: %w", name, err)
	}

	return &dbTag, nil
}

func dedupeAIGeneratedTags(tags []AIGeneratedTag) []AIGeneratedTag {
	deduped := make([]AIGeneratedTag, 0, len(tags))
	indexByName := make(map[string]int, len(tags))

	for _, tag := range tags {
		tag.Name = strings.TrimSpace(tag.Name)
		tag.Source = strings.TrimSpace(tag.Source)
		tag.Category = strings.TrimSpace(tag.Category)
		if tag.Name == "" || tag.Source == "" {
			continue
		}

		key := strings.ToLower(tag.Name)
		if idx, ok := indexByName[key]; ok {
			if tag.Confidence > deduped[idx].Confidence {
				deduped[idx] = tag
			}
			continue
		}

		indexByName[key] = len(deduped)
		deduped = append(deduped, tag)
	}

	return deduped
}

func normalizeAssetTagSources(sources []string) []string {
	normalized := make([]string, 0, len(sources))
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		value := normalizeAssetTagSource(source)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized
}

func normalizeAssetTagSource(source string) string {
	switch strings.TrimSpace(source) {
	case "":
		return ""
	case "system", "user", "ai", "bioclip_classify", "zeroshot":
		return strings.TrimSpace(source)
	default:
		return "ai"
	}
}
