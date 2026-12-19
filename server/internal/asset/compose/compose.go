// Package compose is asset-svc's own statements: the reads and transactions of
// the per-Asset routes that the -core stores do not export, over the tables of
// several units (DESIGN 6.3 rule B, amendment 233). It writes no statement of
// a table it does not own: every change goes through the exported writers of
// asset/store, pipeline/store and receipt/store. Every function that names an
// Asset takes the scope asset.Authorize returned for the Asset's owner
// (amendment 445), so a request reads and writes only the Asset's own
// partition; a read that races a purge finds nothing and is ErrNoAsset.
package compose

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// ErrNoAsset is an Asset that is not there, is not in the state the operation
// needs (active for a change), or is not the scope's.
var ErrNoAsset = errors.New("asset compose: asset not found")

// Active is the facts of an Asset a change needs.
type Active struct {
	Asset   id.ID
	Owner   owner.UserID
	Content id.ID
	Type    asset.Type
}

// Facts is asset-svc's reads and writes of the facts of one Asset: the user's
// own (rating, like, description), the type-specific document and the raw
// metadata.
type Facts struct{}

// ownerArg is the owner filter a statement binds from the scope (DESIGN 6.3,
// INV-07): NULL for Everyone and System, the user's id for an Of scope. The
// invalid scope sees nothing.
func ownerArg(sc owner.Scope) (arg *int64, ok bool) {
	if u, one := sc.User(); one {
		v := int64(u)
		return &v, true
	}
	if sc.IsEveryone() || sc.IsSystem() {
		return nil, true
	}
	return nil, false
}

// locate reads the Asset the scope sees, active only or in any state.
func locate(q db.Query, sc owner.Scope, aid id.ID, anyState bool) (Active, error) {
	arg, ok := ownerArg(sc)
	if !ok {
		return Active{}, ErrNoAsset
	}
	r, err := scopedAsset(q, scopedAssetParams{AssetID: aid.String(), OwnerID: arg, AnyState: boolInt(anyState)})
	if errors.Is(err, db.ErrNoRows) {
		return Active{}, ErrNoAsset
	}
	if err != nil {
		return Active{}, fmt.Errorf("read an Asset: %w", err)
	}
	content, err := id.Parse(r.ContentID)
	if err != nil {
		return Active{}, fmt.Errorf("asset compose: bad content identifier %q: %w", r.ContentID, err)
	}
	return Active{Asset: aid, Owner: owner.UserID(r.OwnerID), Content: content, Type: asset.Type(r.Type)}, nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Active reads an active Asset of the scope (legacy: activeAsset's GetAsset).
func (Facts) Active(sc owner.Scope, aid id.ID) db.Read[Active] {
	return func(q db.Query) (Active, error) { return locate(q, sc, aid, false) }
}

// change runs one asset/store writer on an active Asset of the scope. A row the
// writer finds gone is ErrNoAsset as well.
func change(sc owner.Scope, aid id.ID, write func(tx db.Tx) error) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, err := locate(tx, sc, aid, false); err != nil {
			return struct{}{}, err
		}
		err := write(tx)
		if errors.Is(err, assetstore.ErrNotFound) {
			return struct{}{}, ErrNoAsset
		}
		return struct{}{}, err
	}
}

// Rate writes the rating of an active Asset (legacy: UpdateAssetRating).
func (Facts) Rate(sc owner.Scope, aid id.ID, rating int64) db.Write[struct{}] {
	return change(sc, aid, func(tx db.Tx) error { return assetstore.Assets{}.SetRating(tx, aid, &rating) })
}

// Like writes the like of an active Asset (legacy: UpdateAssetLike).
func (Facts) Like(sc owner.Scope, aid id.ID, liked bool) db.Write[struct{}] {
	return change(sc, aid, func(tx db.Tx) error { return assetstore.Assets{}.SetLiked(tx, aid, liked) })
}

// RateAndLike writes both in one statement (legacy: UpdateAssetRatingAndLike).
func (Facts) RateAndLike(sc owner.Scope, aid id.ID, rating int64, liked bool) db.Write[struct{}] {
	return change(sc, aid, func(tx db.Tx) error {
		return assetstore.Assets{}.SetRatingAndLiked(tx, aid, &rating, liked)
	})
}

// Describe writes the user's description and marks it edited (legacy:
// UpdateAssetDescription).
func (Facts) Describe(sc owner.Scope, aid id.ID, description string) db.Write[struct{}] {
	return change(sc, aid, func(tx db.Tx) error { return assetstore.Assets{}.SetDescription(tx, aid, description) })
}

// SetSpecific replaces the type-specific document of an active Asset (legacy:
// UpdateAssetMetadata). The document is the already normalized one.
func (Facts) SetSpecific(sc owner.Scope, aid id.ID, doc json.RawMessage) db.Write[struct{}] {
	return change(sc, aid, func(tx db.Tx) error { return assetstore.Assets{}.SetSpecificMetadata(tx, aid, doc) })
}

// Exif reads the raw metadata document of an Asset in any lifecycle state, ""
// when none was stored (legacy: GetAssetExifRaw).
func (Facts) Exif(sc owner.Scope, aid id.ID) db.Read[string] {
	return func(q db.Query) (string, error) {
		if _, err := locate(q, sc, aid, true); err != nil {
			return "", err
		}
		return assetstore.Assets{}.ExifRaw(q, aid)
	}
}

// Reprocessed is what a reprocess requested: the receipt that reports the
// stages' progress.
type Reprocessed struct {
	Receipt id.ID
	Stages  []pipeline.Stage
}

// Reprocess is the old Reprocessor's transaction (legacy: assets/reprocess.go:
// 99-110; followers.tsv): a pending receipt of kind reprocess for the Asset,
// and the stages requested at the interactive class under the receipt's
// correlation, in one transaction. The Asset must be active and the scope's;
// the content is the row's now.
func Reprocess(sc owner.Scope, aid id.ID, stages []pipeline.Stage) db.Write[Reprocessed] {
	return func(tx db.Tx) (Reprocessed, error) {
		a, err := locate(tx, sc, aid, false)
		if err != nil {
			return Reprocessed{}, err
		}
		rid := tx.NewID()
		if err := receiptstore.Create(tx, rid, receipt.KindReprocess, aid.String()); err != nil {
			return Reprocessed{}, fmt.Errorf("create reprocess receipt: %w", err)
		}
		if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
			Asset: aid, Content: a.Content, Stages: stages,
			Version: pipeline.Version, Class: pipeline.Interactive, Correlation: rid,
		}); err != nil {
			return Reprocessed{}, err
		}
		return Reprocessed{Receipt: rid, Stages: stages}, nil
	}
}

// Tags is asset-svc's reads and writes of tags.
type Tags struct{}

// Of lists the tags of an Asset in any lifecycle state, by name and id
// (legacy: GetAssetTags).
func (Tags) Of(sc owner.Scope, aid id.ID) db.Read[[]assetstore.TagOn] {
	return func(q db.Query) ([]assetstore.TagOn, error) {
		if _, err := locate(q, sc, aid, true); err != nil {
			return nil, err
		}
		return assetstore.Tags{}.ForAsset(q, aid)
	}
}

// Vocabulary lists the tag definitions whose name contains query, by name, at
// most limit (legacy: SearchTags; 20 when out of 1..100), in the scope
// (amendment 567, B3 fixed): in owner.Of(u) the tags on at least one of u's
// Assets, whatever its lifecycle state; in owner.Everyone() and owner.System()
// every definition, an unused one included (assetstore.Tags.Search); in the
// invalid scope nothing. A tag's id is the global one in every scope.
func (Tags) Vocabulary(sc owner.Scope, query string, limit int) db.Read[[]assetstore.Tag] {
	return func(q db.Query) ([]assetstore.Tag, error) {
		u, one := sc.User()
		if !one {
			if sc.IsEveryone() || sc.IsSystem() {
				return assetstore.Tags{}.Search(q, query, limit)
			}
			return nil, nil
		}
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		var pattern *string
		if s := strings.TrimSpace(query); s != "" {
			pattern = &s
		}
		rows, err := ownerTagVocabulary(q, ownerTagVocabularyParams{Pattern: pattern, OwnerID: int64(u), Limit: int64(limit)})
		if err != nil {
			return nil, fmt.Errorf("read the tag vocabulary of an owner: %w", err)
		}
		var out []assetstore.Tag
		for _, r := range rows {
			t := assetstore.Tag{ID: r.TagID, Name: r.TagName, IsAIMade: r.IsAiGenerated != 0}
			if r.Category != nil {
				t.Category = *r.Category
			}
			out = append(out, t)
		}
		return out, nil
	}
}

// Add puts a manual tag on an active Asset, creating the tag when absent
// (legacy: AddManualTagToAsset).
func (Tags) Add(sc owner.Scope, aid id.ID, name string) db.Write[assetstore.Tag] {
	return func(tx db.Tx) (assetstore.Tag, error) {
		if _, err := locate(tx, sc, aid, false); err != nil {
			return assetstore.Tag{}, err
		}
		return assetstore.Tags{}.AddManual(tx, aid, name)
	}
}

// Remove takes a tag off an active Asset; a tag it does not have is no change
// (legacy: RemoveTagFromAsset).
func (Tags) Remove(sc owner.Scope, aid id.ID, tagID int64) db.Write[struct{}] {
	return change(sc, aid, func(tx db.Tx) error { return assetstore.Tags{}.Remove(tx, aid, tagID) })
}

// Place is one present file entry of an Asset and the Repository it is in.
// Repository is the zero value, and Missing true, when the entry names a
// Repository that has no row.
type Place struct {
	Entry      id.ID
	Path       string
	Repository storagestore.Repo
	Missing    bool
}

// Places lists the present file entries of an active Asset of the scope with
// their Repositories, in the order media I/O prefers: repository, then path
// (legacy: ListPresentRepositoryEntriesForAsset).
func (Facts) Places(sc owner.Scope, aid id.ID) db.Read[[]Place] {
	return func(q db.Query) ([]Place, error) {
		if _, err := locate(q, sc, aid, false); err != nil {
			return nil, err
		}
		found, err := presentFiles(q, presentFilesParams{AssetID: aid.String()})
		if err != nil {
			return nil, fmt.Errorf("read the entries of an Asset: %w", err)
		}
		var out []Place
		for _, x := range found {
			eid, err := id.Parse(x.EntryID)
			if err != nil {
				return nil, fmt.Errorf("asset compose: bad identifier %q: %w", x.EntryID, err)
			}
			rid, err := id.Parse(x.RepositoryID)
			if err != nil {
				return nil, fmt.Errorf("asset compose: bad identifier %q: %w", x.RepositoryID, err)
			}
			r, err := (storagestore.Repositories{}).ByID(rid)(q)
			if err != nil {
				return nil, err
			}
			out = append(out, Place{Entry: eid, Path: x.Path, Repository: r.Repo, Missing: !r.Found})
		}
		return out, nil
	}
}
