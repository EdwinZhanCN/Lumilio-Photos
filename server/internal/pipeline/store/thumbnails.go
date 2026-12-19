package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
)

// Thumbnails is the only Go writer of thumbnails: the derivative an Asset
// shows at each size. Put is the derivatives stage's publication of an
// artifact (legacy: CreateThumbnail); the row of an Asset and size is moved to
// the new artifact, never added to.
type Thumbnails struct{}

// Thumbnail is one row of thumbnails.
type Thumbnail struct {
	Asset id.ID
	Size  pipeline.ThumbnailSize
	// Fence, Version and Name are the identity of the artifact under
	// cache/artifacts: the source content, the pipeline version and the file.
	Fence   id.ID
	Version string
	Name    string
	// MimeType is the media type of the file.
	MimeType string
	// Repository is the Repository the artifact is in, the zero id for none.
	Repository id.ID
}

// Put stores the artifact of an Asset at a size, replacing the one it had.
func (Thumbnails) Put(tx db.Tx, t Thumbnail) error {
	if t.Asset.IsZero() || !t.Size.Valid() || t.Fence.IsZero() || t.Version == "" || t.Name == "" || t.MimeType == "" {
		return fmt.Errorf("%w: a thumbnail names its Asset, size, source, version, file and media type", pipeline.ErrInvalid)
	}
	var repository *string
	if !t.Repository.IsZero() {
		s := t.Repository.String()
		repository = &s
	}
	if err := putThumbnail(tx, putThumbnailParams{AssetID: t.Asset.String(), Size: string(t.Size), ArtifactFence: t.Fence.String(),
		ArtifactVersion: t.Version, ArtifactName: t.Name, MimeType: t.MimeType, RepositoryID: repository, CreatedAt: micros(tx.Now())}); err != nil {
		return fmt.Errorf("store thumbnail %s of %s: %w", t.Size, t.Asset, err)
	}
	return nil
}

// Write is Put as one write.
func (s Thumbnails) Write(t Thumbnail) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, s.Put(tx, t) }
}

// thumbnailOf maps a row of Thumbnail or AssetThumbnails.
func thumbnailOf(r thumbnailRow) (Thumbnail, error) {
	t := Thumbnail{Size: pipeline.ThumbnailSize(r.Size), Version: r.ArtifactVersion, Name: r.ArtifactName, MimeType: r.MimeType}
	var err error
	if t.Asset, err = parseID(r.AssetID); err != nil {
		return Thumbnail{}, err
	}
	if t.Fence, err = parseID(r.ArtifactFence); err != nil {
		return Thumbnail{}, err
	}
	if r.RepositoryID != nil {
		if t.Repository, err = parseID(*r.RepositoryID); err != nil {
			return Thumbnail{}, err
		}
	}
	return t, nil
}

// Get reads the artifact of an Asset at a size; found is false for none.
func (Thumbnails) Get(asset id.ID, size pipeline.ThumbnailSize) db.Read[ThumbnailFound] {
	return func(q db.Query) (ThumbnailFound, error) {
		r, err := thumbnail(q, thumbnailParams{AssetID: asset.String(), Size: string(size)})
		if noRows(err) {
			return ThumbnailFound{}, nil
		}
		if err != nil {
			return ThumbnailFound{}, fmt.Errorf("read thumbnail %s of %s: %w", size, asset, err)
		}
		t, err := thumbnailOf(r)
		if err != nil {
			return ThumbnailFound{}, fmt.Errorf("read thumbnail %s of %s: %w", size, asset, err)
		}
		return ThumbnailFound{Thumbnail: t, Found: true}, nil
	}
}

// ThumbnailFound is a thumbnail that may not exist.
type ThumbnailFound struct {
	Thumbnail
	Found bool
}

// ForAsset lists the artifacts of an Asset, in size order.
func (Thumbnails) ForAsset(asset id.ID) db.Read[[]Thumbnail] {
	return func(q db.Query) ([]Thumbnail, error) {
		rows, err := assetThumbnails(q, assetThumbnailsParams{AssetID: asset.String()})
		if err != nil {
			return nil, fmt.Errorf("read thumbnails of %s: %w", asset, err)
		}
		var out []Thumbnail
		for _, r := range rows {
			t, err := thumbnailOf(thumbnailRow(r))
			if err != nil {
				return nil, fmt.Errorf("read thumbnails of %s: %w", asset, err)
			}
			out = append(out, t)
		}
		return out, nil
	}
}
