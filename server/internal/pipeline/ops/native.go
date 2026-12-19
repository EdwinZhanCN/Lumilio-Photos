package ops

import (
	"fmt"
	"math"

	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/people"
)

// MetadataTools is one exiftool extractor per kind: the old server read a photo
// in full mode and a video or audio in fast mode, with the limits of each
// (legacy: processors/photo_helpers.go, video_helpers.go, audio_helpers.go).
// The extractor of a kind is chosen before the pinned original is opened, and
// exiftool.ExtractFile streams the file to it (DESIGN 12, amendment 462).
type MetadataTools struct {
	Photo, Video, Audio *exiftool.Extractor
}

// For is the extractor of kind.
func (m MetadataTools) For(kind exiftool.Kind) (*exiftool.Extractor, error) {
	var e *exiftool.Extractor
	switch kind {
	case exiftool.KindPhoto:
		e = m.Photo
	case exiftool.KindVideo:
		e = m.Video
	case exiftool.KindAudio:
		e = m.Audio
	}
	if e == nil {
		return nil, fmt.Errorf("%w: no extractor for %s", errUnconfigured, kind)
	}
	return e, nil
}

// Imaging makes the thumbnails of an encoded image and the crops of its faces
// (native/vips).
type Imaging interface {
	// Thumbnail fits src inside w x h, never enlarged, as WebP.
	Thumbnail(src []byte, w, h int) ([]byte, error)
	// Crop cuts the face in box out of the upright image, padded as the old
	// server cut it (FaceRegion), as WebP at vips.FaceCropQuality.
	Crop(src []byte, box people.Box) ([]byte, error)
}

// Vips is the Imaging of libvips.
type Vips struct{}

// Thumbnail is vips.Thumbnail.
func (Vips) Thumbnail(src []byte, w, h int) ([]byte, error) { return vips.Thumbnail(src, w, h) }

// Crop is vips.CropRegion over FaceRegion (legacy: people/service.go
// encodeFaceCrop).
func (Vips) Crop(src []byte, box people.Box) ([]byte, error) {
	if !box.Valid() {
		return nil, fmt.Errorf("face crop bounds must be finite with positive area: %+v", box)
	}
	return vips.CropRegion(src, func(w, h int) (vips.Region, error) {
		r := FaceRegion(box, w, h)
		if r.Width <= 0 || r.Height <= 0 {
			return vips.Region{}, fmt.Errorf("invalid face crop bounds")
		}
		return r, nil
	}, vips.FaceCropQuality)
}

// FacePadding is the share of the face's size added on each side of its crop
// (legacy: people/service.go faceCropPaddingMultiplier).
const FacePadding = float32(0.12)

// FaceRegion is the region of a w x h upright image a face's crop is cut from:
// the box padded by FacePadding of its size on each side, clamped to the
// image, the floor of the near corner and the ceiling of the far one (legacy:
// people/service.go clampFaceCropBounds).
func FaceRegion(box people.Box, w, h int) vips.Region {
	padX := box.Width() * FacePadding // float32 arithmetic, as the old code did
	padY := box.Height() * FacePadding
	x1 := math.Max(0, float64(box.X1-padX))
	y1 := math.Max(0, float64(box.Y1-padY))
	x2 := math.Min(float64(w), float64(box.X2+padX))
	y2 := math.Min(float64(h), float64(box.Y2+padY))
	left, top := int(math.Floor(x1)), int(math.Floor(y1))
	return vips.Region{Left: left, Top: top, Width: int(math.Ceil(x2)) - left, Height: int(math.Ceil(y2)) - top}
}
