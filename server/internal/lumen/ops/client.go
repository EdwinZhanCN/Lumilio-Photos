package ops

import (
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
)

// Client runs Photos ML tasks on nodes (DESIGN 12, amendment 460). It is here,
// not in internal/lumen, because that package is pure and a call takes a
// wait.Deadline. It keeps no cache and adds no retry beyond a move to another node: when no node offers a task the call fails at
// once, and the delivery's backoff retries.
type Client interface {
	// EmbedText embeds text. A non-empty space pins the result to that
	// embedding space; an empty one takes a default text embedder.
	EmbedText(dl wait.Deadline, text, space string) (lumen.Embedding, error)
	// EmbedImage embeds an image, pinned to space like EmbedText.
	EmbedImage(dl wait.Deadline, img lumen.EncodedImage, space string) (lumen.Embedding, error)
	ClassifySpecies(dl wait.Deadline, img lumen.EncodedImage, topK int) (lumen.Classification, error)
	RecognizeFaces(dl wait.Deadline, img lumen.EncodedImage) (lumen.Faces, error)
	OCR(dl wait.Deadline, img lumen.EncodedImage) (lumen.TextRegions, error)

	// Snapshot is the diagnostic view of discovery now.
	Snapshot() lumen.Snapshot
	// Available reports whether a usable node offers a task named by one of
	// the Task constants.
	Available(task string) bool
}

// Disabled is the Client of a server whose integration is off (or has no
// source): inference answers lumen.ErrDisabled, no task is ever available, and the
// snapshot is the fixed disabled one (INV-74; legacy: disabledLumenService).
type Disabled struct{ Clock clock.Clock }

var _ Client = Disabled{}

// EmbedText answers ErrDisabled.
func (Disabled) EmbedText(wait.Deadline, string, string) (lumen.Embedding, error) {
	return lumen.Embedding{}, lumen.ErrDisabled
}

// EmbedImage answers ErrDisabled.
func (Disabled) EmbedImage(wait.Deadline, lumen.EncodedImage, string) (lumen.Embedding, error) {
	return lumen.Embedding{}, lumen.ErrDisabled
}

// ClassifySpecies answers ErrDisabled.
func (Disabled) ClassifySpecies(wait.Deadline, lumen.EncodedImage, int) (lumen.Classification, error) {
	return lumen.Classification{}, lumen.ErrDisabled
}

// RecognizeFaces answers ErrDisabled.
func (Disabled) RecognizeFaces(wait.Deadline, lumen.EncodedImage) (lumen.Faces, error) {
	return lumen.Faces{}, lumen.ErrDisabled
}

// OCR answers ErrDisabled.
func (Disabled) OCR(wait.Deadline, lumen.EncodedImage) (lumen.TextRegions, error) {
	return lumen.TextRegions{}, lumen.ErrDisabled
}

// Available is false for every task.
func (Disabled) Available(string) bool { return false }

// Snapshot is discovery disabled, one backend named "lumen", no node.
func (d Disabled) Snapshot() lumen.Snapshot {
	return lumen.Snapshot{
		CapturedAt: d.Clock.Now().UTC(),
		State:      lumen.StateDisabled,
		Backends:   []lumen.Backend{{Source: "lumen", State: lumen.StateDisabled}},
		Nodes:      []lumen.Node{},
	}
}
