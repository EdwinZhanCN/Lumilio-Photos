package compose

import (
	"fmt"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/species"
	speciesstore "lumilio.dev/server/internal/species/store"
)

// Embedding is a vector the enrichment computed.
type Embedding struct {
	Type    search.EmbeddingType
	Model   string
	Vector  []float32
	Primary bool
}

// Aesthetic is the aesthetic score an image embedding carried.
type Aesthetic struct {
	Score float32
	Model string
}

// OCR is a text recognition result.
type OCR struct {
	Model        string
	ProcessingMS int64
	Regions      []search.Region
}

// Frames are the semantic vectors of the sampled frames of a video.
type Frames struct {
	Model  string
	Frames []search.Frame
}

// Enrichment is the result of an enrich delivery: every part is optional, and
// a part that is nil is not touched. Species with no predictions clears the
// Asset's (the old runner's empty result for a photo outside every bio album);
// Tags with no tags replaces the generated ones with none.
type Enrichment struct {
	Identity
	PHash     *Embedding
	Semantic  *Embedding
	Aesthetic *Aesthetic
	Species   *[]species.Prediction
	OCR       *OCR
	Tags      *[]search.AITag
	Faces     *peoplestore.FaceResult
	Frames    *Frames
}

// TagSources are the sources of generated tags an enrichment replaces
// (legacy: indexing.AssetTagSourceZeroshot).
var TagSources = []string{search.TagSourceZeroshot}

// ApplyEnrichment is the old commit.applyEnrichment together with the video
// frames apply, in the old order and the caller's transaction: the vectors, the
// aesthetic score, the species predictions, the OCR result, the generated tags,
// the faces, then the frames of a video. The species part reads the Asset's
// bio-album membership in this same transaction (albumstore.InBioAlbum, only
// when the part has at least one prediction, as the old function returned
// before the read) and hands it to speciesstore.ApplyPredictions, whose only
// caller this is: an Asset that left its last bio album after the enrichment
// read its membership keeps no predictions (DESIGN 6.3, amendment 459;
// legacy: species/apply_predictions.go:26-32). The faces part is the old
// face.ApplyFaceResultsTx whole (followers.tsv): Faces.Replace (redetect,
// detect, carry-over), then the recognition of the new faces and the refresh
// of every person the apply touched (recognize; service.go:326-335). The old
// handler refused a face part when no face service was configured
// (catalog_handlers.go:297-299); the people store is part of every build here,
// so that refusal has no case. It does not acknowledge: Enrich does.
func ApplyEnrichment(tx db.Tx, in Enrichment) (pipeline.Outcome, error) {
	out, err := fence(tx, in.Identity, pipeline.Enrich)
	if err != nil || out != pipeline.Applied {
		return out, err
	}
	embeddings := searchstore.Embeddings{}
	for _, e := range []*Embedding{in.PHash, in.Semantic} {
		if e == nil {
			continue
		}
		if err := embeddings.Put(tx, in.Asset, e.Type, e.Model, e.Vector, e.Primary); err != nil {
			return 0, fmt.Errorf("store %s embedding: %w", e.Type, err)
		}
	}
	if a := in.Aesthetic; a != nil {
		if err := embeddings.PutScore(tx, in.Asset, a.Score, a.Model); err != nil {
			return 0, fmt.Errorf("store aesthetic score: %w", err)
		}
	}
	if in.Species != nil {
		inBio := false
		if len(*in.Species) > 0 {
			if inBio, err = albumstore.InBioAlbum(in.Asset)(tx); err != nil {
				return 0, fmt.Errorf("check asset bio album membership: %w", err)
			}
		}
		if err := speciesstore.ApplyPredictions(tx, in.Asset, inBio, *in.Species); err != nil {
			return 0, fmt.Errorf("store species predictions: %w", err)
		}
	}
	if o := in.OCR; o != nil {
		items, err := search.ItemsOf(o.Regions)
		if err != nil {
			return 0, fmt.Errorf("convert OCR regions: %w", err)
		}
		if err := (searchstore.OCRResults{}).Apply(tx, in.Asset, o.Model, o.ProcessingMS, items); err != nil {
			return 0, fmt.Errorf("store OCR result: %w", err)
		}
	}
	if in.Tags != nil {
		if err := applyTags(tx, in.Asset, *in.Tags); err != nil {
			return 0, err
		}
	}
	if in.Faces != nil {
		a, err := (assetstore.Assets{}).ByID(tx, in.Asset)
		if err != nil {
			return 0, fmt.Errorf("read the Asset of a face result: %w", err)
		}
		rep, err := (peoplestore.Faces{}).Replace(owner.Of(a.Owner), in.Asset, *in.Faces)(tx)
		if err != nil {
			return 0, fmt.Errorf("store face result: %w", err)
		}
		if err := recognize(tx, a.Owner, in.Asset, *in.Faces, rep); err != nil {
			return 0, fmt.Errorf("recognize faces: %w", err)
		}
	}
	if f := in.Frames; f != nil {
		if err := embeddings.PutFrames(tx, in.Asset, f.Model, f.Frames); err != nil {
			return 0, fmt.Errorf("store video frame embeddings: %w", err)
		}
	}
	return pipeline.Applied, nil
}

// applyTags replaces the Asset's generated tags: those of the enrichment's
// sources go, then each tag of the result is attached, created as a generated
// tag when it is new (legacy: indexing.ApplyAIGeneratedTagsTx). User tags are
// untouched.
func applyTags(tx db.Tx, aid id.ID, tags []search.AITag) error {
	t := assetstore.Tags{}
	if err := t.RemoveBySources(tx, aid, search.NormalizeTagSources(TagSources)); err != nil {
		return fmt.Errorf("remove existing ai tags: %w", err)
	}
	for _, tag := range search.DedupeAITags(tags) {
		row, err := t.GetOrCreate(tx, tag.Name, tag.Category, true)
		if err != nil {
			return fmt.Errorf("create tag %q: %w", tag.Name, err)
		}
		if err := t.Add(tx, aid, row.ID, float64(tag.Confidence), search.NormalizeTagSource(tag.Source)); err != nil {
			return fmt.Errorf("attach tag %q to asset: %w", tag.Name, err)
		}
	}
	return nil
}

// Enrich is the commit of an enrich delivery: the apply and the stage's
// acknowledgement in one transaction. A stale result writes nothing; a
// duplicate acknowledges again.
func Enrich(in Enrichment) db.Write[pipeline.Outcome] {
	return func(tx db.Tx) (pipeline.Outcome, error) {
		out, err := ApplyEnrichment(tx, in)
		if err != nil || out == pipeline.Stale {
			return out, err
		}
		return out, settle(tx, in.Identity, out)
	}
}
