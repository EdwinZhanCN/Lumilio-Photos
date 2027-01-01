package ops

import (
	"strings"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"

	"github.com/edwinzhancn/lumen-sdk/pkg/homenative"
	pb "github.com/edwinzhancn/lumen-sdk/proto/home_native/v2"
)

func spaceSelector(space string) homenative.Selector {
	if space == "" {
		return homenative.Selector{}
	}
	return homenative.Selector{Attributes: map[string]string{homenative.AttrEmbeddingSpace: space}}
}

func modelRef(m *pb.ModelRef) lumen.ModelRef {
	return lumen.ModelRef{ID: m.GetId(), Revision: m.GetRevision()}
}

// EmbedText embeds text; the call ends with dl. The text is embedded in lower
// case: the SigLIP 2 models were trained on lower-cased captions, and neither the
// node nor its tokenizer lower-cases what it is given.
func (d *Discovery) EmbedText(dl wait.Deadline, text, space string) (lumen.Embedding, error) {
	if d.client == nil {
		return lumen.Embedding{}, lumen.ErrDisabled
	}
	ctx, cancel := dl.Context()
	defer cancel()
	e, err := d.client.EmbedText(ctx, strings.ToLower(text), spaceSelector(space))
	if err != nil {
		return lumen.Embedding{}, err
	}
	return embedding(e), nil
}

// EmbedImage embeds an image.
func (d *Discovery) EmbedImage(dl wait.Deadline, img lumen.EncodedImage, space string) (lumen.Embedding, error) {
	if d.client == nil {
		return lumen.Embedding{}, lumen.ErrDisabled
	}
	if err := checkImage(img); err != nil {
		return lumen.Embedding{}, err
	}
	ctx, cancel := dl.Context()
	defer cancel()
	e, err := d.client.EmbedImage(ctx, img.Bytes(), img.ContentType(), spaceSelector(space))
	if err != nil {
		return lumen.Embedding{}, err
	}
	d.finished(lumen.TaskSemanticImageEmbed, modelRef(e.Model))
	return embedding(e), nil
}

// ClassifySpecies runs the species classification and returns at most topK labels.
func (d *Discovery) ClassifySpecies(dl wait.Deadline, img lumen.EncodedImage, topK int) (lumen.Classification, error) {
	if d.client == nil {
		return lumen.Classification{}, lumen.ErrDisabled
	}
	if err := checkImage(img); err != nil {
		return lumen.Classification{}, err
	}
	sel, _ := lumen.TaskSelector(lumen.TaskSpeciesClassify)
	ctx, cancel := dl.Context()
	defer cancel()
	c, err := d.client.ClassifyImage(ctx, img.Bytes(), img.ContentType(), topK, homenative.Selector{Attributes: sel.Attributes})
	if err != nil {
		return lumen.Classification{}, err
	}
	out := lumen.Classification{LabelSet: c.LabelSet, Model: modelRef(c.Model)}
	d.finished(lumen.TaskSpeciesClassify, out.Model)
	for _, l := range c.Labels {
		out.Labels = append(out.Labels, lumen.Label{Label: l.Label, Score: l.Score})
	}
	return out, nil
}

// RecognizeFaces detects faces and their embeddings.
func (d *Discovery) RecognizeFaces(dl wait.Deadline, img lumen.EncodedImage) (lumen.Faces, error) {
	if d.client == nil {
		return lumen.Faces{}, lumen.ErrDisabled
	}
	if err := checkImage(img); err != nil {
		return lumen.Faces{}, err
	}
	ctx, cancel := dl.Context()
	defer cancel()
	f, err := d.client.RecognizeFaces(ctx, img.Bytes(), img.ContentType(), homenative.Selector{})
	if err != nil {
		return lumen.Faces{}, err
	}
	out := lumen.Faces{Space: f.Space, Model: modelRef(f.Model)}
	d.finished(lumen.TaskFaceRecognition, out.Model)
	for _, x := range f.Faces {
		out.Faces = append(out.Faces, lumen.Face{
			Box:        lumen.Box{X: x.Box.X, Y: x.Box.Y, Width: x.Box.Width, Height: x.Box.Height},
			Confidence: x.Confidence, Landmarks: x.Landmarks, Embedding: x.Embedding,
		})
	}
	return out, nil
}

// OCR recognises text.
func (d *Discovery) OCR(dl wait.Deadline, img lumen.EncodedImage) (lumen.TextRegions, error) {
	if d.client == nil {
		return lumen.TextRegions{}, lumen.ErrDisabled
	}
	if err := checkImage(img); err != nil {
		return lumen.TextRegions{}, err
	}
	ctx, cancel := dl.Context()
	defer cancel()
	r, err := d.client.OCR(ctx, img.Bytes(), img.ContentType(), homenative.Selector{})
	if err != nil {
		return lumen.TextRegions{}, err
	}
	out := lumen.TextRegions{Model: modelRef(r.Model)}
	d.finished(lumen.TaskOCR, out.Model)
	for _, x := range r.Regions {
		out.Regions = append(out.Regions, lumen.TextRegion{Text: x.Text, Confidence: x.Confidence, Polygon: x.Polygon})
	}
	return out, nil
}

func embedding(e *homenative.Embedding) lumen.Embedding {
	return lumen.Embedding{Vector: e.Vector, Space: e.Space, Scores: e.Scores, Model: modelRef(e.Model)}
}

// checkImage refuses the zero EncodedImage, which only a caller that skipped
// NewEncodedImage can hold.
func checkImage(img lumen.EncodedImage) error {
	if len(img.Bytes()) == 0 || img.ContentType() == "" {
		return lumen.ErrNoImage
	}
	return nil
}
