package compose

import (
	"fmt"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
)

// Artifact is one published derivative of an Asset: the artifact of its size
// under cache/artifacts (the identity is the stage's source, version and the
// file name) and the Repository that holds it.
type Artifact struct {
	Size       pipeline.ThumbnailSize
	Name       string
	MimeType   string
	Repository id.ID
}

// Derivatives is the result of a derivatives delivery.
type Derivatives struct {
	Identity
	Artifacts []Artifact
	// Colors are the colours of the picture the thumbnails show, nil when
	// there is none.
	Colors *asset.Colors
}

// ApplyDerivatives records the artifacts a derivatives delivery published, one
// thumbnail row per size, when the stage row still wants this generation (the
// old applyAssetDerivatives: a row that already points at the same artifact is
// left alone; any other is replaced, so an Asset re-pointed at new content
// never keeps a stale thumbnail), and acknowledges the stage. A stale result
// writes nothing and does not acknowledge: marking the stage applied would let
// the enrichment run without its small thumbnail (legacy:
// pipeline_runtime.go:340-346).
func ApplyDerivatives(in Derivatives) db.Write[pipeline.Outcome] {
	return func(tx db.Tx) (pipeline.Outcome, error) {
		out, err := fence(tx, in.Identity, pipeline.Derivatives)
		if err != nil || out == pipeline.Stale {
			return out, err
		}
		if out == pipeline.Applied {
			for _, a := range in.Artifacts {
				if a.Repository.IsZero() || !a.Size.Valid() || a.Name == "" || a.MimeType == "" {
					return 0, fmt.Errorf("%w: a thumbnail artifact names its size, file, media type and Repository", ErrInvalid)
				}
				row := pipelinestore.Thumbnail{
					Asset: in.Asset, Size: a.Size, Fence: in.Fence, Version: in.Version,
					Name: a.Name, MimeType: a.MimeType, Repository: a.Repository,
				}
				have, err := (pipelinestore.Thumbnails{}).Get(in.Asset, a.Size)(tx)
				if err != nil {
					return 0, err
				}
				if have.Found && have.Thumbnail == row {
					continue
				}
				if err := (pipelinestore.Thumbnails{}).Put(tx, row); err != nil {
					return 0, err
				}
			}
		}
		if out == pipeline.Applied && in.Colors != nil {
			if err := (assetstore.Assets{}).SetColors(tx, in.Asset, *in.Colors); err != nil {
				return 0, err
			}
		}
		return out, settle(tx, in.Identity, out)
	}
}

// Transcoded acknowledges a transcode delivery: the web version was published
// before the call and has no catalog row, so the apply is the stage's fence
// and its acknowledgement (legacy: pipeline_runtime.go:402-408,
// submitAssetStage).
func Transcoded(i Identity) db.Write[pipeline.Outcome] {
	return func(tx db.Tx) (pipeline.Outcome, error) {
		out, err := fence(tx, i, pipeline.Transcode)
		if err != nil || out == pipeline.Stale {
			return out, err
		}
		return out, settle(tx, i, out)
	}
}
