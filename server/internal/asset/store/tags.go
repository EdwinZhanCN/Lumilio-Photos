package store

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// Tags is the only writer of tags and asset_tags (amendment 236): the tag
// routes, a duplicate merge, an agent effect and the AI-tag apply call it,
// and the sidecar outbox follows every change by the followers of its own
// schema, whichever statement here made it.
type Tags struct{}

// Tag is a tag definition.
type Tag struct {
	ID       int64
	Name     string
	Category string // "" when none
	IsAIMade bool
}

// Sources of a tag on an Asset, the CHECK of asset_tags.
const (
	SourceSystem   = "system"
	SourceUser     = "user"
	SourceAI       = "ai"
	SourceBioclip  = "bioclip_classify"
	SourceZeroShot = "zeroshot"
)

func validSource(s string) bool {
	switch s {
	case SourceSystem, SourceUser, SourceAI, SourceBioclip, SourceZeroShot:
		return true
	}
	return false
}

// tagRow is the row of every query that reads a tag's columns.
type tagRow = tagByNameRow

func toTag(r tagRow) Tag {
	t := Tag{ID: r.TagID, Name: r.TagName, IsAIMade: r.IsAiGenerated != 0}
	if r.Category != nil {
		t.Category = *r.Category
	}
	return t
}

// ByName reads a tag definition by exact name; ok is false when there is none.
func (Tags) ByName(q db.Query, name string) (Tag, bool, error) {
	r, err := tagByName(q, tagByNameParams{TagName: name})
	if errors.Is(err, db.ErrNoRows) {
		return Tag{}, false, nil
	}
	if err != nil {
		return Tag{}, false, err
	}
	return toTag(r), true, nil
}

// GetOrCreate resolves a tag by name, creating it when absent.
func (Tags) GetOrCreate(tx db.Tx, name, category string, aiMade bool) (Tag, error) {
	name = clean(name)
	if name == "" {
		return Tag{}, fmt.Errorf("%w: tag name must not be empty", ErrInvalid)
	}
	if t, ok, err := (Tags{}).ByName(tx, name); err != nil || ok {
		return t, err
	}
	var cat *string
	if category != "" {
		cat = &category
	}
	tid, err := insertTag(tx, insertTagParams{TagName: name, Category: cat, IsAiGenerated: boolInt(aiMade)})
	if err != nil {
		return Tag{}, fmt.Errorf("create tag: %w", err)
	}
	return Tag{ID: tid, Name: name, Category: category, IsAIMade: aiMade}, nil
}

// GetOrCreateTagExact resolves a tag by its name taken byte for byte and
// creates it when absent, with category NULL and is_ai_generated 0; an
// existing tag is returned as it is. It applies no trim and no folding and
// refuses only "", the one name a sidecar cannot carry (amendment 447; legacy
// storage/scan/sidecar.go:133-135). Its one caller is the sidecar restore;
// the tag routes use Tags.GetOrCreate.
func GetOrCreateTagExact(tx db.Tx, name string) (Tag, error) {
	if name == "" {
		return Tag{}, fmt.Errorf("%w: tag name must not be empty", ErrInvalid)
	}
	if t, ok, err := (Tags{}).ByName(tx, name); err != nil || ok {
		return t, err
	}
	tid, err := insertExactTag(tx, insertExactTagParams{TagName: name})
	if err != nil {
		return Tag{}, fmt.Errorf("create tag: %w", err)
	}
	return Tag{ID: tid, Name: name}, nil
}

// Search lists tag definitions whose name contains query (empty lists all),
// by name, at most limit (legacy: SearchTagsByName; 20 when out of 1..100).
func (Tags) Search(q db.Query, query string, limit int) ([]Tag, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var pattern *string
	if s := clean(query); s != "" {
		pattern = &s
	}
	rows, err := searchTags(q, searchTagsParams{Pattern: pattern, Limit: int64(limit)})
	if err != nil {
		return nil, err
	}
	var out []Tag
	for _, r := range rows {
		out = append(out, toTag(tagRow(r)))
	}
	return out, nil
}

// TagOn is a tag on an Asset.
type TagOn struct {
	Tag        Tag
	Confidence float64
	Source     string
}

// ForAsset lists the tags of an Asset by name, then id.
func (Tags) ForAsset(q db.Query, aid id.ID) ([]TagOn, error) {
	rows, err := tagsForAsset(q, tagsForAssetParams{AssetID: aid.String()})
	if err != nil {
		return nil, err
	}
	var out []TagOn
	for _, r := range rows {
		out = append(out, TagOn{
			Tag:        toTag(tagRow{TagID: r.TagID, TagName: r.TagName, Category: r.Category, IsAiGenerated: r.IsAiGenerated}),
			Confidence: r.Confidence, Source: r.Source,
		})
	}
	return out, nil
}

func checkApply(confidence float64, source string) error {
	if confidence < 0 || confidence > 1 || !validSource(source) {
		return fmt.Errorf("%w: tag confidence %v, source %q", ErrInvalid, confidence, source)
	}
	return nil
}

// Add puts a tag on an Asset; an existing link takes the new confidence and
// source (legacy: AddTagToAsset).
func (Tags) Add(tx db.Tx, aid id.ID, tagID int64, confidence float64, source string) error {
	if err := checkApply(confidence, source); err != nil {
		return err
	}
	err := addAssetTag(tx, addAssetTagParams{AssetID: aid.String(), TagID: tagID, Confidence: confidence, Source: source})
	if err != nil {
		return fmt.Errorf("add tag: %w", err)
	}
	return nil
}

// AddIfMissing puts a tag on an Asset unless it has the tag already.
func (Tags) AddIfMissing(tx db.Tx, aid id.ID, tagID int64, confidence float64, source string) error {
	if err := checkApply(confidence, source); err != nil {
		return err
	}
	err := addAssetTagIfMissing(tx, addAssetTagIfMissingParams{AssetID: aid.String(), TagID: tagID, Confidence: confidence, Source: source})
	if err != nil {
		return fmt.Errorf("add tag if missing: %w", err)
	}
	return nil
}

// AddManual resolves a tag by name (creating it) and puts it on the Asset as
// the user's, with full confidence (legacy: AddManualTagToAsset).
func (t Tags) AddManual(tx db.Tx, aid id.ID, name string) (Tag, error) {
	tag, err := t.GetOrCreate(tx, name, "", false)
	if err != nil {
		return Tag{}, err
	}
	return tag, t.Add(tx, aid, tag.ID, 1, SourceUser)
}

// Remove takes a tag off an Asset.
func (Tags) Remove(tx db.Tx, aid id.ID, tagID int64) error {
	if err := removeAssetTag(tx, removeAssetTagParams{AssetID: aid.String(), TagID: tagID}); err != nil {
		return fmt.Errorf("remove tag: %w", err)
	}
	return nil
}

// RemoveBySources takes off an Asset every tag whose source is listed
// (legacy: RemoveAssetTagsBySources).
func (Tags) RemoveBySources(tx db.Tx, aid id.ID, sources []string) error {
	for _, s := range sources {
		if !validSource(s) {
			return fmt.Errorf("%w: tag source %q", ErrInvalid, s)
		}
	}
	if len(sources) == 0 {
		return nil
	}
	// sqlc:unsupported json_each the source list is a json_each table
	if _, err := tx.Exec(`DELETE FROM asset_tags WHERE asset_id = ?1
		AND source IN (SELECT value FROM json_each(?2))`, aid.String(), db.StringsParam(sources)); err != nil {
		return fmt.Errorf("remove tags by source: %w", err)
	}
	return nil
}

// CopyUser gives target the user-sourced tags of source (legacy:
// CopyAssetUserTags), leaving those it has.
func (Tags) CopyUser(tx db.Tx, source, target id.ID) error {
	err := copyUserTags(tx, copyUserTagsParams{SourceID: source.String(), TargetID: target.String()})
	if err != nil {
		return fmt.Errorf("copy user tags: %w", err)
	}
	return nil
}

// Merge copies the tags of a duplicate onto the keeper, keeping the higher
// confidence and preferring the user's source (legacy: MergeAssetTagsForDuplicate).
func (Tags) Merge(tx db.Tx, duplicate, keeper id.ID) error {
	err := mergeAssetTags(tx, mergeAssetTagsParams{DuplicateID: duplicate.String(), KeeperID: keeper.String()})
	if err != nil {
		return fmt.Errorf("merge tags: %w", err)
	}
	return nil
}

// ImportKeywords attaches the keywords an extraction found as system tags,
// the ones the Asset has already left alone (legacy: importEmbeddedKeywords).
func (t Tags) ImportKeywords(tx db.Tx, aid id.ID, keywords []string) error {
	for _, k := range keywords {
		name := strings.TrimSpace(k)
		if name == "" {
			continue
		}
		tag, err := t.GetOrCreate(tx, name, "", false)
		if err != nil {
			return fmt.Errorf("resolve embedded keyword %q: %w", name, err)
		}
		if err := t.AddIfMissing(tx, aid, tag.ID, 1, SourceSystem); err != nil {
			return err
		}
	}
	return nil
}
