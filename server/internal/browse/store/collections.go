package store

import (
	"fmt"
	"strings"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
)

// Rated lists the active Assets with one rating, newest upload first (legacy:
// GetAssetsByRating).
func (Browse) Rated(sc owner.Scope, rating int64, limit, offset int) db.Read[[]assetstore.Asset] {
	return func(q db.Query) ([]assetstore.Asset, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []assetstore.Asset{}, nil
		}
		rows, err := rated(q, ratedParams{Rating: rating, OwnerID: who, Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return nil, err
		}
		out := make([]assetstore.Asset, 0, len(rows))
		for _, r := range rows {
			a, err := assetOf(assetCols(r))
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		}
		return out, nil
	}
}

// Liked lists the active liked Assets, newest upload first (legacy:
// GetLikedAssets).
func (Browse) Liked(sc owner.Scope, limit, offset int) db.Read[[]assetstore.Asset] {
	return func(q db.Query) ([]assetstore.Asset, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []assetstore.Asset{}, nil
		}
		rows, err := liked(q, likedParams{OwnerID: who, Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return nil, err
		}
		out := make([]assetstore.Asset, 0, len(rows))
		for _, r := range rows {
			a, err := assetOf(assetCols(r))
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		}
		return out, nil
	}
}

// MapPoint is one located photo: only what the map clusters and renders.
type MapPoint struct {
	Asset            id.ID
	OriginalFilename string
	UploadTime       time.Time
	TakenTime        *time.Time
	Latitude         float64
	Longitude        float64
	// Place is the name of where it was taken, nil while it has none.
	Place *string
}

// MapQuery is a page of located photos, optionally inside a viewport (all four
// bounds, or none) and one Repository (the canonical id text, nil for none).
type MapQuery struct {
	Repository *string
	View       browse.Viewport
	Limit      int
	Offset     int
}

// MapPage is one page of points and how many there are in all.
type MapPage struct {
	Points []MapPoint
	Total  int64
}

// MapPoints reads the located active photos, newest first (legacy:
// GetPhotoMapPoints, CountPhotoMapPoints).
func (Browse) MapPoints(sc owner.Scope, qy MapQuery) db.Read[MapPage] {
	return func(q db.Query) (MapPage, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return MapPage{Points: []MapPoint{}}, nil
		}
		where := mapPointsCountParams{
			RepositoryID: qy.Repository, OwnerID: who,
			South: qy.View.South, North: qy.View.North, West: qy.View.West, East: qy.View.East,
		}
		total, err := mapPointsCount(q, where)
		if err != nil {
			return MapPage{}, fmt.Errorf("failed to count photo map points: %w", err)
		}
		rows, err := mapPoints(q, mapPointsParams{
			RepositoryID: where.RepositoryID, OwnerID: where.OwnerID,
			South: where.South, North: where.North, West: where.West, East: where.East,
			Limit: int64(qy.Limit), Offset: int64(qy.Offset),
		})
		if err != nil {
			return MapPage{}, fmt.Errorf("failed to query photo map points: %w", err)
		}
		page := MapPage{Total: total.Total, Points: make([]MapPoint, 0, len(rows))}
		for _, r := range rows {
			a, err := parseID(r.AssetID)
			if err != nil {
				return MapPage{}, fmt.Errorf("failed to query photo map points: %w", err)
			}
			// The statement keeps only rows whose coordinates are set.
			if r.GPSLatitude == nil || r.GPSLongitude == nil {
				return MapPage{}, fmt.Errorf("failed to query photo map points: %s has no coordinates", r.AssetID)
			}
			page.Points = append(page.Points, MapPoint{
				Asset: a, OriginalFilename: r.OriginalFilename, UploadTime: r.UploadTime.Time, TakenTime: optTime(r.TakenTime),
				Latitude: *r.GPSLatitude, Longitude: *r.GPSLongitude, Place: r.PlaceName,
			})
		}
		return page, nil
	}
}

// TagSummary is one (tag, source) pair's usage across the caller's Assets.
type TagSummary struct {
	TagID      int64
	TagName    string
	Source     string
	AssetCount int64
	Cover      *id.ID
	LastUsedAt *time.Time
}

// TagQuery is a page of tag summaries, optionally of one Repository, one source
// and the tag names that contain a text.
type TagQuery struct {
	Repository *string
	Source     *string
	Text       *string
	Limit      int
	Offset     int
}

// TagSummaries lists the tag vocabulary with usage counts and covers, most used
// first (legacy: GetTagSummaries). The same tag is a row for each source.
func (Browse) TagSummaries(sc owner.Scope, qy TagQuery) db.Read[[]TagSummary] {
	return func(q db.Query) ([]TagSummary, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []TagSummary{}, nil
		}
		rows, err := tagSummaries(q, tagSummariesParams{
			OwnerID: who, RepositoryID: qy.Repository, Source: qy.Source, Text: qy.Text,
			Limit: int64(qy.Limit), Offset: int64(qy.Offset),
		})
		if err != nil {
			return nil, fmt.Errorf("list tag summaries: %w", err)
		}
		out := make([]TagSummary, 0, len(rows))
		for _, r := range rows {
			s := TagSummary{TagID: r.TagID, TagName: r.TagName, Source: r.Source, AssetCount: r.AssetCount, LastUsedAt: optTime(r.LastUsedAt)}
			if s.Cover, err = optID(r.CoverAssetID); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
}

// Folder is the assets under one repository-relative folder: counts by type,
// the date range and the newest Asset as the cover.
type Folder struct {
	Repository     id.ID
	RepositoryName string
	Path           string
	Name           string
	Depth          int
	AssetCount     int64
	PhotoCount     int64
	VideoCount     int64
	AudioCount     int64
	DateStart      *time.Time
	DateEnd        *time.Time
	Cover          *id.ID
}

// nameOf is the name of a Repository, "" when there is none (an absolute host
// path is never read here).
func nameOf(q db.Query, repository id.ID) (string, error) {
	r, err := repositoryName(q, repositoryNameParams{RepoID: repository.String()})
	if noRows(err) {
		return "", nil
	}
	return r.Name, err
}

// Folders lists the immediate child folders of parent, with the counts of their
// descendants, from the present files of the active Assets (legacy:
// GetFolderChildSummaries). The Repository filters to one; nil lists every
// Repository the scope sees. The two directories the server keeps in a
// Repository, .lumilio and inbox, are not folders.
func (Browse) Folders(sc owner.Scope, repository *string, parent string) db.Read[[]Folder] {
	return func(q db.Query) ([]Folder, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []Folder{}, nil
		}
		rows, err := folders(q, foldersParams{Parent: parent, OwnerID: who, RepositoryID: repository})
		if err != nil {
			return nil, fmt.Errorf("list folder summaries: %w", err)
		}
		out := make([]Folder, 0, len(rows))
		names := map[id.ID]string{}
		for _, r := range rows {
			if r.RepositoryID == "" {
				continue
			}
			repo, err := parseID(r.RepositoryID)
			if err != nil {
				return nil, fmt.Errorf("list folder summaries: %w", err)
			}
			name, seen := names[repo]
			if !seen {
				if name, err = nameOf(q, repo); err != nil {
					return nil, fmt.Errorf("list repositories: %w", err)
				}
				names[repo] = name
			}
			f := Folder{
				Repository: repo, RepositoryName: name, Name: r.ChildName,
				AssetCount: r.AssetCount, PhotoCount: r.PhotoCount, VideoCount: r.VideoCount, AudioCount: r.AudioCount,
				DateStart: optTime(r.DateStart), DateEnd: optTime(r.DateEnd),
			}
			f.Path = browse.JoinFolder(parent, f.Name)
			f.Depth = browse.FolderDepth(f.Path)
			if f.Cover, err = optID(r.CoverAssetID); err != nil {
				return nil, err
			}
			out = append(out, f)
		}
		return out, nil
	}
}

// FolderSummary is the aggregate of one folder and all its descendants in one
// Repository, for the folder's header (legacy: GetFolderSummary). A folder with
// nothing in it has zero counts.
func (Browse) FolderSummary(sc owner.Scope, repository id.ID, folder string) db.Read[Folder] {
	return func(q db.Query) (Folder, error) {
		f := Folder{Repository: repository, Path: folder, Name: browse.FolderDisplayName(folder), Depth: browse.FolderDepth(folder)}
		who, ok := ownerParam(sc)
		if !ok {
			return f, nil
		}
		r, err := folderSummary(q, folderSummaryParams{RepositoryID: repository.String(), OwnerID: who, Folder: folder})
		if err != nil {
			return Folder{}, fmt.Errorf("get folder summary: %w", err)
		}
		f.AssetCount, f.PhotoCount, f.VideoCount, f.AudioCount = r.AssetCount, r.PhotoCount, r.VideoCount, r.AudioCount
		if f.RepositoryName, err = nameOf(q, repository); err != nil {
			return Folder{}, fmt.Errorf("list repositories: %w", err)
		}
		f.DateStart, f.DateEnd = optTime(r.DateStart), optTime(r.DateEnd)
		if f.Cover, err = optID(r.CoverAssetID); err != nil {
			return Folder{}, err
		}
		return f, nil
	}
}

// FilterOptions are the camera models and lenses of the active Assets, for the
// filter dropdowns.
type FilterOptions struct {
	CameraModels []string
	Lenses       []string
}

// FilterOptions lists the distinct camera models and lens models that SQLite
// gives as TEXT, sorted (legacy: GetDistinctCameraModels, GetDistinctLenses,
// whose service dropped a value its driver did not hand back as a Go string: a
// number or boolean; a JSON array or object is kept as its text).
func (Browse) FilterOptions(sc owner.Scope) db.Read[FilterOptions] {
	return func(q db.Query) (FilterOptions, error) {
		out := FilterOptions{CameraModels: []string{}, Lenses: []string{}}
		who, ok := ownerParam(sc)
		if !ok {
			return out, nil
		}
		cameras, err := cameraModels(q, cameraModelsParams{OwnerID: who})
		if err != nil {
			return FilterOptions{}, fmt.Errorf("failed to get distinct camera_model: %w", err)
		}
		for _, r := range cameras {
			out.CameraModels = append(out.CameraModels, r.CameraModel)
		}
		lenses, err := lensModels(q, lensModelsParams{OwnerID: who})
		if err != nil {
			return FilterOptions{}, fmt.Errorf("failed to get distinct lens_model: %w", err)
		}
		for _, r := range lenses {
			out.Lenses = append(out.Lenses, r.LensModel)
		}
		return out, nil
	}
}

// PlaceAssets are the active Assets of the location clusters that a resolved
// place names, in the scope and Repository given (legacy:
// ListAssetIDsByPlaceKey): the place's name is the first non-blank of city,
// region, country and label, compared with its region and country in lower
// case.
func (Browse) PlaceAssets(sc owner.Scope, repository *string, key place.Key) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		who, ok := ownerParam(sc)
		if !ok {
			return []id.ID{}, nil
		}
		rows, err := placeAssets(q, placeAssetsParams{
			RepositoryID: repository, OwnerID: who,
			Name: strings.ToLower(key.Name), Region: strings.ToLower(key.Region), Country: strings.ToLower(key.Country),
		})
		if err != nil {
			return nil, fmt.Errorf("resolve place scope: %w", err)
		}
		out := make([]id.ID, 0, len(rows))
		for _, r := range rows {
			v, err := parseID(r.AssetID)
			if err != nil {
				return nil, fmt.Errorf("resolve place scope: %w", err)
			}
			out = append(out, v)
		}
		return out, nil
	}
}

// EventAssets are the Assets the Event of the request names, one for each media
// item of an eligible kind: the primary Asset when it is active, else the first
// active component. The id is bound as sent, not trimmed and not parsed, and the
// Event is read in the scope's user's partition: an unknown, foreign or empty
// Event, and the invalid scope, are the empty set, never an error (legacy:
// event/resolver.go orderedAssetsWith, scanOrderedAssets). A redirected Event is
// followed one hop, with no check of its target.
func (Browse) EventAssets(sc owner.Scope, event string) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		who, ok := ownerParam(sc)
		if !ok || who == nil {
			return []id.ID{}, nil
		}
		rows, err := eventAssets(q, eventAssetsParams{EventID: event, OwnerID: *who})
		if err != nil {
			return nil, fmt.Errorf("resolve event scope: %w", err)
		}
		out := make([]id.ID, 0, len(rows))
		for _, r := range rows {
			if r.AssetID == nil {
				continue
			}
			v, err := parseID(*r.AssetID)
			if err != nil {
				return nil, fmt.Errorf("resolve event scope: %w", err)
			}
			out = append(out, v)
		}
		return out, nil
	}
}
