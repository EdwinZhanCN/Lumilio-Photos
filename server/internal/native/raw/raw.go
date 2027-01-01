// Package raw makes display previews of camera RAW files with libraw (cgo)
// and normalises them through native/vips (DESIGN 12, layout: "RAW previews").
package raw

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"lumilio.dev/server/internal/native/vips"
)

// Format is a RAW container family, named by its extension.
type Format string

const FormatUnknown Format = "UNKNOWN"

var extensions = map[string]Format{
	".cr2": "CR2", ".cr3": "CR3", ".nef": "NEF", ".arw": "ARW", ".dng": "DNG",
	".orf": "ORF", ".rw2": "RW2", ".pef": "PEF", ".raf": "RAF", ".mrw": "MRW",
	".srw": "SRW", ".rwl": "RWL", ".x3f": "X3F",
}

// FormatOf is the RAW format a file name's extension names, case-insensitively
// (legacy: media/raw/raw_detector.go:78-84, media/file/validator.go:36-49). A
// file is RAW by its extension alone: header signatures were advisory in the
// old server and never rejected a file (raw_detector.go:121-133).
func FormatOf(filename string) Format {
	if f, ok := extensions[strings.ToLower(filepath.Ext(filename))]; ok {
		return f
	}
	return FormatUnknown
}

// IsRAW reports whether filename names a RAW file.
func IsRAW(filename string) bool { return FormatOf(filename) != FormatUnknown }

// AngleOf maps libraw's dcraw-style flip code (0, 3, 5, 6) to the clockwise
// rotation, in degrees, that brings a sensor-orientation preview to display
// orientation. Other codes (mirrors included) rotate nothing, as before
// (legacy: raw_processor.go:343-355).
func AngleOf(flip int) int {
	switch flip {
	case 3:
		return 180
	case 5:
		return 270
	case 6:
		return 90
	}
	return 0
}

// Options bounds what counts as an acceptable embedded preview and how the
// result is encoded.
type Options struct {
	MinWidth, MinHeight int
	// Quality is the JPEG quality of the result.
	Quality int
}

// DefaultOptions are the old server's defaults (raw_processor.go:36-47).
func DefaultOptions() Options { return Options{MinWidth: 800, MinHeight: 600, Quality: 90} }

// Preview is a display-orientation JPEG made from a RAW file.
type Preview struct {
	JPEG          []byte
	Width, Height int
	// Embedded is true when the camera's embedded preview was used, false for
	// a full render.
	Embedded bool
}

// ErrNotRAW: the file name does not name a RAW format.
var ErrNotRAW = errors.New("raw: not a RAW file")

// Reader is what the preview strategy needs of libraw. It exists so the
// strategy is tested without a RAW file; Libraw is the real one.
type Reader interface {
	EmbeddedPreview(path string) ([]byte, error)
	Flip(path string) (int, error)
	RenderTIFF(path string) ([]byte, error)
}

// Embedded is the camera's own preview of the RAW file at path as it is
// stored, with the clockwise rotation that brings it upright: the cheap part
// of MakePreview, with no render and nothing asked of the preview.
func Embedded(r Reader, path string) (preview []byte, rotate int, err error) {
	if preview, err = r.EmbeddedPreview(path); err != nil {
		return nil, 0, err
	}
	flip, err := r.Flip(path)
	if err != nil {
		flip = 0 // as MakePreview: a failed read leaves it unrotated
	}
	return preview, AngleOf(flip), nil
}

// MakePreview is the old server's ProcessRAWFromPath: the embedded preview of
// libraw when it decodes completely and is at least MinWidth x MinHeight, else
// a full libraw render; either is rotated to display orientation (from the
// RAW container's flip, best effort) and re-encoded as JPEG with metadata and
// profile stripped (legacy: raw_processor.go:85-170).
//
// When libraw gives no acceptable preview (or cannot open the file), the old
// server's own scan comes next: a JPEG whose SOI lies in the first 1 KiB of
// the file, read on to its EOI, accepted and normalised the same way
// (raw_processor.go:135-150, raw_detector.go:142-233). With the old defaults
// (auto strategy, PreferEmbedded; the 5 MiB cap only bites a header JPEG
// whose size was known, which fits in 1 KiB) that is tried before the full
// render, and any error in it falls back to the render.
func MakePreview(r Reader, path, filename string, o Options) (Preview, error) {
	if !IsRAW(filename) {
		return Preview{}, ErrNotRAW
	}
	// Rotation is best effort: a failed read leaves the preview unrotated.
	flip, err := r.Flip(path)
	if err != nil {
		flip = 0
	}
	rot := AngleOf(flip)

	if emb, err := r.EmbeddedPreview(path); err == nil && acceptable(emb, o) {
		if jpg, err := normalise(emb, rot, o); err == nil {
			return finish(jpg, true)
		}
	}
	if hdr, err := headerJPEGOf(path); err == nil && acceptable(hdr, o) {
		if jpg, err := normalise(hdr, rot, o); err == nil {
			return finish(jpg, true)
		}
	}
	tiff, err := r.RenderTIFF(path)
	if err != nil {
		return Preview{}, fmt.Errorf("raw: full render: %w", err)
	}
	// The render is already upright: libraw applied the flip.
	jpg, err := normalise(tiff, 0, o)
	if err != nil {
		return Preview{}, fmt.Errorf("raw: encode full render: %w", err)
	}
	return finish(jpg, false)
}

// acceptable: a JPEG that decodes completely at the minimum size. libvips is
// lazy, so the pixels are forced (raw_detector.go:340-373).
func acceptable(b []byte, o Options) bool {
	if len(b) < 10 || b[0] != 0xFF || b[1] != 0xD8 {
		return false
	}
	w, h, err := vips.Decode(b)
	return err == nil && w >= o.MinWidth && h >= o.MinHeight
}

func normalise(b []byte, rotate int, o Options) ([]byte, error) {
	out, err := vips.Process(b, vips.Options{
		Format: vips.JPEG, Quality: o.Quality,
		StripMetadata: true, NoProfile: true, Rotate: rotate,
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("raw: empty encode")
	}
	return out, nil
}

func finish(jpg []byte, embedded bool) (Preview, error) {
	p := Preview{JPEG: jpg, Embedded: embedded}
	// Dimensions are informational (legacy populatePreviewDimensions).
	if w, h, err := vips.Dimensions(jpg); err == nil {
		p.Width, p.Height = w, h
	}
	return p, nil
}
