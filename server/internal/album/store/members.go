package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	speciesstore "lumilio.dev/server/internal/species/store"
)

// Member is an Asset of an album with its place in it.
type Member struct {
	Asset     assetstore.Asset
	Position  int64
	AddedTime time.Time
}

// Members lists the active Assets of an album the scope sees, in position then
// added-time order, narrowed to the Assets present in repository when it is not
// zero (legacy: GetAlbumAssetsScoped; the asset id breaks a tie the old query
// left to chance). album.ErrNotFound when the album is not the scope's.
func (Albums) Members(sc owner.Scope, aid album.ID, repository id.ID) db.Read[[]Member] {
	return func(q db.Query) ([]Member, error) {
		if _, err := get(q, sc, aid); err != nil {
			return nil, err
		}
		rows, err := albumMembers(q, albumMembersParams{AlbumID: int64(aid), RepositoryID: repositoryArg(repository)})
		if err != nil {
			return nil, err
		}
		out := make([]Member, 0, len(rows))
		for _, r := range rows {
			m := Member{Position: r.Position, AddedTime: r.AddedTime.Time}
			a := &m.Asset
			if a.ID, err = parseID(r.AssetID); err != nil {
				return nil, err
			}
			if a.ContentID, err = parseID(r.ContentID); err != nil {
				return nil, err
			}
			a.Owner, a.Type, a.Lifecycle = owner.UserID(r.OwnerID), asset.Type(r.Type), asset.LifecycleState(r.LifecycleState)
			a.OriginalFilename, a.MimeType = r.OriginalFilename, r.MimeType
			a.Width, a.Height, a.Duration = r.Width, r.Height, r.Duration
			a.CaptureOffsetMinutes, a.Rating, a.Status = r.CaptureOffsetMinutes, r.Rating, r.Status
			a.GPSLatitude, a.GPSLongitude = r.GPSLatitude, r.GPSLongitude
			a.Colors = asset.ParseColors(r.Colors)
			if r.SpecificMetadata != nil {
				a.SpecificMetadata = *r.SpecificMetadata
			}
			a.Liked = r.Liked != 0
			a.UploadTime = r.UploadTime.Time
			if r.TakenTime.Valid {
				t := r.TakenTime.Time
				a.TakenTime = &t
			}
			out = append(out, m)
		}
		return out, nil
	}
}

// Add puts an Asset in an album at position (legacy AddAssetToAlbum): a member
// stays where it was (ON CONFLICT DO NOTHING). The album must be the scope's.
func (Albums) Add(sc owner.Scope, aid album.ID, asset id.ID, position int64) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, err := get(tx, sc, aid); err != nil {
			return struct{}{}, err
		}
		if err := addMember(tx, addMemberParams{AssetID: asset.String(), AlbumID: int64(aid), Position: position, AddedTime: db.TimeOf(tx.Now())}); err != nil {
			return struct{}{}, fmt.Errorf("add asset %s to album %d: %w", asset, aid, err)
		}
		return struct{}{}, nil
	}
}

// Remove is the old RemoveAssetFromAlbum: the membership goes (whether or not
// there was one), and an Asset that leaves a bio album and is in no other bio
// album loses its species predictions in the same transaction (DESIGN 6.3,
// amendment 459). cur is the album as the command read it: "bio" is its type
// then.
func (Albums) Remove(sc owner.Scope, cur album.Album, asset id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, err := get(tx, sc, cur.ID); err != nil {
			return struct{}{}, err
		}
		if err := removeMember(tx, removeMemberParams{AssetID: asset.String(), AlbumID: int64(cur.ID)}); err != nil {
			return struct{}{}, fmt.Errorf("remove asset %s from album %d: %w", asset, cur.ID, err)
		}
		if cur.Type != album.Bio {
			return struct{}{}, nil
		}
		in, err := inBio(tx, asset)
		if err != nil {
			return struct{}{}, err
		}
		if in {
			return struct{}{}, nil
		}
		return struct{}{}, speciesstore.ClearPredictions(tx, asset)
	}
}

// Move sets the position of an Asset in an album (legacy
// UpdateAssetPositionInAlbum); an Asset that is not a member changes nothing and
// is no error, as the old statement's.
func (Albums) Move(sc owner.Scope, aid album.ID, asset id.ID, position int64) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if _, err := get(tx, sc, aid); err != nil {
			return struct{}{}, err
		}
		if err := moveMember(tx, moveMemberParams{Position: position, AlbumID: int64(aid), AssetID: asset.String()}); err != nil {
			return struct{}{}, fmt.Errorf("move asset %s in album %d: %w", asset, aid, err)
		}
		return struct{}{}, nil
	}
}

// OfAsset lists the albums an Asset is in that the scope sees, by album name
// (legacy GetAssetAlbums; the album id breaks a tie the old query left to
// chance). An Of scope sees its user's albums only, an administrator's
// everyone's scope all of them (the old handler's filter).
func (Albums) OfAsset(sc owner.Scope, asset id.ID) db.Read[[]album.Membership] {
	return func(q db.Query) ([]album.Membership, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return []album.Membership{}, nil
		}
		rows, err := albumsOfAsset(q, albumsOfAssetParams{AssetID: asset.String(), OwnerID: arg})
		if err != nil {
			return nil, err
		}
		out := make([]album.Membership, 0, len(rows))
		for _, r := range rows {
			a, err := albumRow{AlbumID: r.AlbumID, UserID: r.UserID, AlbumName: r.AlbumName, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
				Description: r.Description, CoverAssetID: r.CoverAssetID, AlbumType: r.AlbumType}.album()
			if err != nil {
				return nil, err
			}
			out = append(out, album.Membership{Album: a, Position: r.Position, AddedTime: r.AddedTime.Time})
		}
		return out, nil
	}
}

func inBio(q db.Query, asset id.ID) (bool, error) {
	row, err := inBioAlbum(q, inBioAlbumParams{AssetID: asset.String()})
	if err != nil {
		return false, err
	}
	return row.InBio != 0, nil
}

// InBioAlbum is whether asset is a member of at least one album of type bio
// (the old IsAssetInBioAlbum, species.sql:14-22). pipeline/compose.ApplyEnrichment
// reads it in the transaction of its apply, and the enrich_asset executor
// before BioCLIP (DESIGN 6.3, amendment 459).
func InBioAlbum(asset id.ID) db.Read[bool] {
	return func(q db.Query) (bool, error) { return inBio(q, asset) }
}

// Candidate is an Asset a BioCLIP request names with the content it is asked
// for.
type Candidate struct {
	Asset   id.ID
	Content id.ID
	// Photo is whether the Asset is a photo, the only kind BioCLIP classifies.
	Photo bool
}

// BioCandidates lists the active photos of a bio album that have no species
// prediction, in album order (legacy ListBioAlbumAssetsMissingSpeciesPredictions).
// An album that is not the scope's is album.ErrNotFound; one that is not a bio
// album has none.
func (Albums) BioCandidates(sc owner.Scope, aid album.ID) db.Read[[]Candidate] {
	return func(q db.Query) ([]Candidate, error) {
		if _, err := get(q, sc, aid); err != nil {
			return nil, err
		}
		rows, err := bioCandidates(q, bioCandidatesParams{AlbumID: int64(aid)})
		if err != nil {
			return nil, err
		}
		out := make([]Candidate, 0, len(rows))
		for _, r := range rows {
			cand := Candidate{Photo: true}
			if cand.Asset, err = parseID(r.AssetID); err != nil {
				return nil, err
			}
			if cand.Content, err = parseID(r.ContentID); err != nil {
				return nil, err
			}
			out = append(out, cand)
		}
		return out, nil
	}
}

// EnrichCandidate reads an Asset (in any lifecycle state) the scope sees for a
// BioCLIP request (legacy GetAssetByIDAny); assetstore.ErrNotFound otherwise.
func (Albums) EnrichCandidate(sc owner.Scope, a id.ID) db.Read[Candidate] {
	return func(q db.Query) (Candidate, error) {
		row, err := enrichCandidate(q, enrichCandidateParams{AssetID: a.String()})
		if err != nil {
			if noRows(err) {
				return Candidate{}, assetstore.ErrNotFound
			}
			return Candidate{}, err
		}
		if !sc.Sees(owner.UserID(row.OwnerID)) {
			return Candidate{}, assetstore.ErrNotFound
		}
		c, err := parseID(row.ContentID)
		if err != nil {
			return Candidate{}, err
		}
		return Candidate{Asset: a, Content: c, Photo: asset.Type(row.Type) == asset.Photo}, nil
	}
}

// RequestEnrich requests the enrich stage of each Asset at the interactive
// class, in the caller's one transaction (legacy RequestEnrichForAssets, one
// batch; album.Batches sizes them). It returns how many it requested. Every
// stage request is pipeline/store.RequestStages.
func (Albums) RequestEnrich(sc owner.Scope, batch []Candidate) db.Write[int] {
	return func(tx db.Tx) (int, error) {
		if !sc.Valid() {
			return 0, ErrScope
		}
		for _, c := range batch {
			if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
				Asset: c.Asset, Content: c.Content, Stages: []pipeline.Stage{pipeline.Enrich},
				Version: pipeline.Version, Class: pipeline.Interactive,
			}); err != nil {
				return 0, err
			}
		}
		return len(batch), nil
	}
}

// CopyMemberships adds target to every album source is in, with source's
// position and added time, a membership target already has left as it is
// (legacy CopyAssetAlbumMemberships, repository_scan_index.sql:206-210, INSERT
// OR IGNORE). Its callers are uploadcompose.BindKnown and scancompose.CommitHash
// (DESIGN 6.3, amendments 305, 449).
func CopyMemberships(tx db.Tx, source, target id.ID) error {
	if tx == nil || source.IsZero() || target.IsZero() {
		return fmt.Errorf("album memberships copy is incomplete")
	}
	if err := copyMemberships(tx, copyMembershipsParams{TargetAssetID: target.String(), SourceAssetID: source.String()}); err != nil {
		return fmt.Errorf("copy album memberships %s to %s: %w", source, target, err)
	}
	return nil
}
