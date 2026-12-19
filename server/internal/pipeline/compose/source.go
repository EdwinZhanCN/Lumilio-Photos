package compose

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// Place is one present file entry of an Asset and the Repository it is in.
type Place struct {
	Entry      id.ID
	Path       string
	Repository storagestore.Repo
}

// Located is the source a delivery works on: an active Asset whose content is
// the one the stage was requested for, with the places its original is in, in
// the order media I/O prefers (Repository, then path; legacy:
// GetPreferredActiveAssetOccurrence, processors/asset_source.go).
type Located struct {
	Asset            id.ID
	Owner            owner.UserID
	Type             asset.Type
	OriginalFilename string
	MimeType         string
	Content          id.ID
	// Size is the byte length of the content, the check that the file the
	// delivery opens is still the one the scan bound to it.
	Size     int64
	Duration *float64
	Places   []Place
}

// Locate reads the source of the delivery for i. ErrStale when the Asset is
// gone, not active, of other content than the stage's source, or has no
// present file (the old ErrAssetSourceStale). The scope is the delivery's own
// (owner.System): a delivery works for no request.
func Locate(sc owner.Scope, i Identity) db.Read[Located] {
	return func(q db.Query) (Located, error) {
		if !sc.IsSystem() {
			return Located{}, fmt.Errorf("%w: a delivery reads its source in the system scope", ErrInvalid)
		}
		a, err := (assetstore.Assets{}).ByID(q, i.Asset)
		if errors.Is(err, assetstore.ErrNotFound) {
			return Located{}, ErrStale
		}
		if err != nil {
			return Located{}, fmt.Errorf("read the Asset of a delivery: %w", err)
		}
		if a.Lifecycle != asset.LifecycleActive || a.ContentID != i.Fence {
			return Located{}, ErrStale
		}
		l := Located{Asset: a.ID, Owner: a.Owner, Type: a.Type, OriginalFilename: a.OriginalFilename,
			MimeType: a.MimeType, Content: a.ContentID, Duration: a.Duration}
		c, err := contentSize(q, contentSizeParams{ContentID: a.ContentID.String()})
		if err != nil {
			return Located{}, fmt.Errorf("read the content of an Asset: %w", err)
		}
		l.Size = c.FileSize
		entries, err := (assetstore.Entries{}).PresentForAsset(q, a.ID)
		if err != nil {
			return Located{}, fmt.Errorf("read the places of an Asset: %w", err)
		}
		for _, e := range entries {
			r, err := (storagestore.Repositories{}).ByID(e.Repository)(q)
			if err != nil {
				return Located{}, err
			}
			if !r.Found {
				return Located{}, fmt.Errorf("read the place of an Asset: repository %s is gone", e.Repository)
			}
			l.Places = append(l.Places, Place{Entry: e.ID, Path: e.Path, Repository: r.Repo})
		}
		if len(l.Places) == 0 {
			return Located{}, ErrStale
		}
		return l, nil
	}
}

// Derived is the artifact a derivatives stage published for an Asset at a size,
// with the Repository that holds it.
type Derived struct {
	Thumbnail  pipelinestore.Thumbnail
	Repository storagestore.Repo
}

// ErrNotReady is a derivative the stage has not published yet: a dependency of
// the delivery, not a failure of it (the old ErrDerivedAssetNotReady; the
// delivery snoozes without spending an attempt).
var ErrNotReady = errors.New("pipeline compose: the derivative is not ready")

// Thumbnail reads the artifact row of an Asset at a size and its Repository.
// ErrNotReady when there is none; ErrStale when the row is another content's
// or another pipeline version's than the stage's, which the old loader
// reported as a stale derived asset (legacy: queue/ml_image_loader.go
// thumbnailPath).
func Thumbnail(i Identity, size pipeline.ThumbnailSize) db.Read[Derived] {
	return func(q db.Query) (Derived, error) {
		f, err := (pipelinestore.Thumbnails{}).Get(i.Asset, size)(q)
		if err != nil {
			return Derived{}, err
		}
		if !f.Found {
			return Derived{}, ErrNotReady
		}
		if f.Fence != i.Fence || f.Version != pipeline.Version || f.Name != size.FileName() || f.Repository.IsZero() {
			return Derived{}, ErrStale
		}
		r, err := (storagestore.Repositories{}).ByID(f.Repository)(q)
		if err != nil {
			return Derived{}, err
		}
		if !r.Found {
			return Derived{}, ErrStale
		}
		return Derived{Thumbnail: f.Thumbnail, Repository: r.Repo}, nil
	}
}

// Gated is what the gate in front of a delivery's work answers: the checks of
// pipeline/store.Stages.Execution and the class the stage was requested at
// (the governor schedules the delivery's steps at it).
type Gated struct {
	pipelinestore.Execution
	Class pipeline.Class
}

// Gate runs the pre-checks of a delivery of i at now in one snapshot (legacy:
// app/pipeline_failure.go guardAssetExecution).
func Gate(i Identity, now time.Time) db.Read[Gated] {
	return func(q db.Query) (Gated, error) {
		ex, err := stages.Execution(i, now)(q)
		if err != nil {
			return Gated{}, err
		}
		f, err := stages.Facts(i.Asset, i.Stage, now)(q)
		if err != nil {
			return Gated{}, err
		}
		g := Gated{Execution: ex, Class: pipeline.Background}
		if f.Row != nil {
			g.Class = f.Row.Priority
		}
		return g, nil
	}
}

// Map is a read followed by a pure function of its answer, in the one snapshot.
func Map[T, U any](r db.Read[T], f func(T) U) db.Read[U] {
	return func(q db.Query) (U, error) {
		v, err := r(q)
		if err != nil {
			var zero U
			return zero, err
		}
		return f(v), nil
	}
}
