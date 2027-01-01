// Package vips makes derivatives with libvips (DESIGN 12). The medium
// thumbnail is the one derivative that promises bytes (A6): libvips
// thumbnail_buffer inside 800x800, never enlarged, WebP quality 80, metadata
// and colour profile stripped. Every other derivative promises a decodable
// image of the asked shape and nothing more.
package vips

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"
)

// Format names an output encoding.
type Format string

const (
	WebP Format = "webp"
	JPEG Format = "jpeg"
	PNG  Format = "png"
	AVIF Format = "avif"
)

// Level is the severity of a libvips log line.
type Level int

const (
	LevelDebug Level = iota
	LevelWarning
	LevelError
)

// Logger receives libvips log lines. It may be nil.
type Logger func(level Level, domain, msg string)

// Medium is the box of the medium thumbnail and its encoder settings.
const (
	MediumBox     = 800
	MediumQuality = 80
)

// Start initialises libvips for the process. It is called once, before the
// first generation; its failure ends startup (INV-73). A second call returns
// nil. ConcurrencyLevel is 1 and the operation cache is off, as the old
// server ran it: outer parallelism comes from the work units, thumbnails use
// fresh buffers each time, and the cache only adds lock contention
// (legacy: server/internal/media/imaging/vips_runtime.go:11-49).
//
// Start is called by the wiring alone, once, before any generation: it is not
// safe to call while another goroutine uses this package. A later call after a
// success returns nil without touching the library, because govips's logging
// settings race with the finalizers of images in flight.
func Start(log Logger) error {
	if started {
		return nil
	}
	vips.LoggingSettings(func(domain string, level vips.LogLevel, msg string) {
		if log == nil {
			return
		}
		switch level {
		case vips.LogLevelError, vips.LogLevelCritical:
			log(LevelError, domain, msg)
		case vips.LogLevelWarning:
			log(LevelWarning, domain, msg)
		case vips.LogLevelMessage, vips.LogLevelInfo, vips.LogLevelDebug:
			log(LevelDebug, domain, msg)
		default:
			log(LevelDebug, domain, msg)
		}
	}, vips.LogLevelWarning)
	if err := vips.Startup(&vips.Config{
		ConcurrencyLevel: 1,
		MaxCacheFiles:    0,
		MaxCacheMem:      0,
		MaxCacheSize:     0,
		CollectStats:     false,
	}); err != nil {
		return err
	}
	started = true
	return nil
}

// started is set by the one successful Start.
var started bool

// Options describes one processing pass (legacy imaging.ProcessOptions).
type Options struct {
	// Width and Height bound the output. When both are zero the image is only
	// decoded (and rotated when AutoRotate is set). One zero takes the other.
	Width, Height int
	// Crop fills the box instead of fitting inside it; Smart picks the focus
	// point by attention, otherwise the centre.
	Crop, Smart bool
	// Enlarge allows upscaling; the default never enlarges.
	Enlarge bool
	// PadWidth and PadHeight embed the result centred in a canvas of
	// PadColor; both or neither.
	PadWidth, PadHeight int
	PadColor            [3]uint8
	// Format is the encoder; empty means WebP.
	Format Format
	// Quality is the lossy quality 1-100; 0 lets the encoder choose.
	Quality int
	// StripMetadata drops EXIF/XMP/IPTC, NoProfile the ICC profile.
	StripMetadata, NoProfile bool
	// AutoRotate applies the orientation on the full-size path (the thumbnail
	// path applies it for every loader).
	AutoRotate bool
	// Rotate bakes a clockwise rotation of 0, 90, 180 or 270 degrees after
	// load, for sources whose orientation lives outside the pixel data
	// (RAW previews).
	Rotate int
}

var (
	// ErrEmpty: the source is empty.
	ErrEmpty = errors.New("vips: empty image")
	// ErrBadOptions: the options cannot be carried out.
	ErrBadOptions = errors.New("vips: bad options")
)

// Process decodes src, applies o and returns the encoded bytes. libvips
// thumbnail_buffer does shrink-on-load, so a resize is far cheaper than a
// full decode (legacy: imaging/process.go:55-146).
func Process(src []byte, o Options) ([]byte, error) {
	img, err := load(src, o)
	if err != nil {
		return nil, err
	}
	defer img.Close()
	return encode(img, o)
}

func angle(deg int) (vips.Angle, error) {
	switch deg {
	case 0:
		return vips.Angle0, nil
	case 90:
		return vips.Angle90, nil
	case 180:
		return vips.Angle180, nil
	case 270:
		return vips.Angle270, nil
	}
	return vips.Angle0, fmt.Errorf("%w: rotation %d", ErrBadOptions, deg)
}

func load(src []byte, o Options) (*vips.ImageRef, error) {
	if o.Width < 0 || o.Height < 0 || o.PadWidth < 0 || o.PadHeight < 0 {
		return nil, fmt.Errorf("%w: negative dimension", ErrBadOptions)
	}
	if (o.PadWidth == 0) != (o.PadHeight == 0) {
		return nil, fmt.Errorf("%w: both pad dimensions are needed", ErrBadOptions)
	}
	rot, err := angle(o.Rotate)
	if err != nil {
		return nil, err
	}
	if len(src) == 0 {
		return nil, ErrEmpty
	}
	w, h := o.Width, o.Height
	if w == 0 {
		w = h
	}
	if h == 0 {
		h = w
	}
	var img *vips.ImageRef
	if w > 0 && h > 0 {
		interest := vips.InterestingNone
		if o.Crop {
			interest = vips.InterestingCentre
			if o.Smart {
				interest = vips.InterestingAttention
			}
		}
		size := vips.SizeDown
		if o.Enlarge {
			size = vips.SizeBoth
		}
		img, err = vips.LoadThumbnailFromBuffer(readable(src), w, h, interest, size, vips.NewImportParams())
		if err != nil {
			return nil, fmt.Errorf("vips: thumbnail load: %w", err)
		}
	} else {
		img, err = vips.NewImageFromBuffer(readable(src))
		if err != nil {
			return nil, fmt.Errorf("vips: decode: %w", err)
		}
		if o.AutoRotate {
			if err := img.AutoRotate(); err != nil {
				img.Close()
				return nil, fmt.Errorf("vips: autorotate: %w", err)
			}
		}
	}
	if rot != vips.Angle0 {
		if err := img.Rotate(rot); err != nil {
			img.Close()
			return nil, fmt.Errorf("vips: rotate: %w", err)
		}
	}
	if o.PadWidth > 0 {
		left := (o.PadWidth - img.Width()) / 2
		top := (o.PadHeight - img.Height()) / 2
		if left < 0 || top < 0 {
			err := fmt.Errorf("%w: image %dx%d exceeds pad canvas %dx%d", ErrBadOptions, img.Width(), img.Height(), o.PadWidth, o.PadHeight)
			img.Close()
			return nil, err
		}
		c := &vips.Color{R: o.PadColor[0], G: o.PadColor[1], B: o.PadColor[2]}
		if err := img.EmbedBackground(left, top, o.PadWidth, o.PadHeight, c); err != nil {
			img.Close()
			return nil, fmt.Errorf("vips: pad: %w", err)
		}
	}
	return img, nil
}

func encode(img *vips.ImageRef, o Options) ([]byte, error) {
	if o.NoProfile {
		if err := img.RemoveICCProfile(); err != nil {
			return nil, fmt.Errorf("vips: remove ICC profile: %w", err)
		}
	}
	f := o.Format
	if f == "" {
		f = WebP
	}
	var (
		out []byte
		err error
	)
	switch f {
	case WebP:
		p := vips.NewWebpExportParams()
		if o.Quality > 0 {
			p.Quality = o.Quality
		}
		p.StripMetadata = o.StripMetadata
		out, _, err = img.ExportWebp(p)
	case JPEG:
		p := vips.NewJpegExportParams()
		if o.Quality > 0 {
			p.Quality = o.Quality
		}
		p.StripMetadata = o.StripMetadata
		out, _, err = img.ExportJpeg(p)
	case PNG:
		p := vips.NewPngExportParams()
		p.StripMetadata = o.StripMetadata
		out, _, err = img.ExportPng(p)
	case AVIF:
		p := vips.NewAvifExportParams()
		if o.Quality > 0 {
			p.Quality = o.Quality
		}
		p.StripMetadata = o.StripMetadata
		out, _, err = img.ExportAvif(p)
	default:
		return nil, fmt.Errorf("%w: output format %q", ErrBadOptions, f)
	}
	if err != nil {
		return nil, fmt.Errorf("vips: export %s: %w", f, err)
	}
	return out, nil
}

// Thumbnail fits src inside w x h, never enlarged, as WebP quality 80 with
// metadata and profile stripped: the shape of every thumbnail the old server
// stored (legacy: imaging/process.go:152-213).
func Thumbnail(src []byte, w, h int) ([]byte, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: thumbnail dimensions must be positive", ErrBadOptions)
	}
	return Process(src, Options{
		Width: w, Height: h, Format: WebP, Quality: MediumQuality,
		StripMetadata: true, NoProfile: true,
	})
}

// Sheet lays pictures out on one WebP in rows of across squares of edge pixels,
// each cropped to its middle. A nil picture, and one that cannot be read,
// leaves its square transparent: drawn tells which are there.
func Sheet(pictures [][]byte, across, edge int) (sheet []byte, drawn []bool, err error) {
	if len(pictures) == 0 || across <= 0 || edge <= 0 {
		return nil, nil, fmt.Errorf("%w: a sheet has pictures, columns and an edge", ErrBadOptions)
	}
	rows := (len(pictures) + across - 1) / across
	canvas := image.NewNRGBA(image.Rect(0, 0, min(len(pictures), across)*edge, rows*edge))
	drawn = make([]bool, len(pictures))
	for i, src := range pictures {
		img, err := load(src, Options{Width: edge, Height: edge, Crop: true, Enlarge: true})
		if err != nil {
			continue
		}
		picture, err := img.ToGoImage()
		img.Close()
		if err != nil {
			continue
		}
		at := image.Pt(i%across*edge, i/across*edge)
		draw.Draw(canvas, image.Rectangle{Min: at, Max: at.Add(image.Pt(edge, edge))}, picture, picture.Bounds().Min, draw.Src)
		drawn[i] = true
	}
	img, err := vips.NewImageFromGoImage(canvas)
	if err != nil {
		return nil, nil, fmt.Errorf("vips: sheet: %w", err)
	}
	defer img.Close()
	sheet, err = encode(img, Options{Format: WebP, Quality: MediumQuality, StripMetadata: true, NoProfile: true})
	return sheet, drawn, err
}

// Medium is the medium thumbnail: Thumbnail inside 800x800. It is the body
// sent to the inference node, and the recorded faces depend on its bytes (A6).
func Medium(src []byte) ([]byte, error) { return Thumbnail(src, MediumBox, MediumBox) }

// Exported is the result of Export.
type Exported struct {
	Data []byte
	MIME string
	Ext  string
}

var exportFormats = map[string]struct {
	f    Format
	mime string
	ext  string
}{
	"jpeg": {JPEG, "image/jpeg", "jpg"},
	"jpg":  {JPEG, "image/jpeg", "jpg"},
	"png":  {PNG, "image/png", "png"},
	"webp": {WebP, "image/webp", "webp"},
	"avif": {AVIF, "image/avif", "avif"},
}

// IsExportFormat reports whether name is an exportable format.
func IsExportFormat(name string) bool {
	_, ok := exportFormats[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

// Export re-encodes src for a user download: orientation baked in, metadata
// and profile kept, size bounded (aspect kept, never enlarged) when maxW or
// maxH is set (legacy: imaging/process.go:307-347).
func Export(src []byte, format string, quality, maxW, maxH int) (Exported, error) {
	f, ok := exportFormats[strings.ToLower(strings.TrimSpace(format))]
	if !ok {
		return Exported{}, fmt.Errorf("%w: export format %q", ErrBadOptions, format)
	}
	out, err := Process(src, Options{Width: maxW, Height: maxH, Format: f.f, Quality: quality, AutoRotate: true})
	if err != nil {
		return Exported{}, err
	}
	return Exported{Data: out, MIME: f.mime, Ext: f.ext}, nil
}

// Decode fully decodes src (libvips is lazy: the pixels are forced) and
// returns its dimensions. A truncated stream whose header reads fails here.
func Decode(src []byte) (width, height int, err error) {
	if len(src) == 0 {
		return 0, 0, ErrEmpty
	}
	img, err := vips.NewImageFromBuffer(readable(src))
	if err != nil {
		return 0, 0, fmt.Errorf("vips: decode: %w", err)
	}
	defer img.Close()
	width, height = img.Width(), img.Height()
	if _, err := img.ToGoImage(); err != nil {
		return 0, 0, fmt.Errorf("vips: decode pixels: %w", err)
	}
	return width, height, nil
}

// Dimensions reads the header dimensions without forcing the pixels.
func Dimensions(src []byte) (width, height int, err error) {
	if len(src) == 0 {
		return 0, 0, ErrEmpty
	}
	img, err := vips.NewImageFromBuffer(readable(src))
	if err != nil {
		return 0, 0, fmt.Errorf("vips: decode: %w", err)
	}
	defer img.Close()
	return img.Width(), img.Height(), nil
}

// Region is a rectangle in pixels of the upright (orientation applied) image.
type Region struct{ Left, Top, Width, Height int }

// FaceCropQuality is the WebP quality of a face crop (legacy:
// people/service.go:31-32).
const FaceCropQuality = 85

// CropRegion decodes src, orients it upright (AutoRotate), asks bounds for the
// region of the upright width and height, cuts it (ExtractArea) and encodes it
// as WebP at quality with metadata stripped (legacy: people/service.go:549-598,
// the old encodeFaceCrop). The region is the caller's rule. ErrEmpty for no
// bytes; bounds' error as it is; a region of non-positive size or not inside
// the image, or a quality outside 1-100, is ErrBadOptions before the cut.
func CropRegion(src []byte, bounds func(width, height int) (Region, error), quality int) ([]byte, error) {
	if quality < 1 || quality > 100 {
		return nil, fmt.Errorf("%w: quality %d", ErrBadOptions, quality)
	}
	if bounds == nil {
		return nil, fmt.Errorf("%w: no bounds", ErrBadOptions)
	}
	if len(src) == 0 {
		return nil, ErrEmpty
	}
	img, err := vips.NewImageFromBuffer(readable(src))
	if err != nil {
		return nil, fmt.Errorf("vips: decode: %w", err)
	}
	defer img.Close()
	if err := img.AutoRotate(); err != nil {
		return nil, fmt.Errorf("vips: autorotate: %w", err)
	}
	w, h := img.Width(), img.Height()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: image %dx%d", ErrBadOptions, w, h)
	}
	r, err := bounds(w, h)
	if err != nil {
		return nil, err
	}
	if r.Width <= 0 || r.Height <= 0 || r.Left < 0 || r.Top < 0 || r.Left > w-r.Width || r.Top > h-r.Height {
		return nil, fmt.Errorf("%w: region %+v outside %dx%d", ErrBadOptions, r, w, h)
	}
	if err := img.ExtractArea(r.Left, r.Top, r.Width, r.Height); err != nil {
		return nil, fmt.Errorf("vips: extract: %w", err)
	}
	return encode(img, Options{Format: WebP, Quality: quality, StripMetadata: true})
}

// Colors is the average colour of the image file at path, and of its top and
// bottom thirds once upright, as sRGB. It reads a tiny thumbnail: a baseline
// JPEG or a HEIC costs a fraction of its decode, any other format all of it.
func Colors(path string) (average, top, bottom [3]uint8, err error) {
	if f, err := os.Stat(path); err != nil {
		return average, top, bottom, err
	} else if f.Size() == 0 {
		return average, top, bottom, ErrEmpty
	}
	img, err := vips.LoadThumbnailFromFile(path, colorsBox, colorsBox, vips.InterestingNone, vips.SizeDown, vips.NewImportParams())
	if err != nil {
		return average, top, bottom, fmt.Errorf("vips: thumbnail load: %w", err)
	}
	return colorsOf(img, vips.Angle0)
}

// ColorsOf is Colors of an encoded image in memory that rotate, clockwise,
// brings upright. An orientation in its data is not read: the caller knows
// it, and it may be the same turn once more (libraw writes one into the
// preview of a RAW file).
func ColorsOf(src []byte, rotate int) (average, top, bottom [3]uint8, err error) {
	rot, err := angle(rotate)
	if err != nil {
		return average, top, bottom, err
	}
	if len(src) == 0 {
		return average, top, bottom, ErrEmpty
	}
	params := vips.NewImportParams()
	if vips.DetermineImageType(src) == vips.ImageTypeJPEG {
		params.JpegShrinkFactor.Set(8)
	}
	img, err := vips.LoadImageFromBuffer(src, params)
	if err != nil {
		return average, top, bottom, fmt.Errorf("vips: load: %w", err)
	}
	if err := img.RemoveOrientation(); err != nil {
		img.Close()
		return average, top, bottom, fmt.Errorf("vips: orientation: %w", err)
	}
	if err := img.ThumbnailWithSize(colorsBox, colorsBox, vips.InterestingNone, vips.SizeDown); err != nil {
		img.Close()
		return average, top, bottom, fmt.Errorf("vips: thumbnail: %w", err)
	}
	return colorsOf(img, rot)
}

// colorsBox bounds the image the colours are averaged over.
const colorsBox = 32

// ErrTransparent: an image with no visible pixel has no colours.
var ErrTransparent = errors.New("vips: nothing to see in the image")

func colorsOf(img *vips.ImageRef, rot vips.Angle) (average, top, bottom [3]uint8, err error) {
	defer img.Close()
	if rot != vips.Angle0 {
		if err := img.Rotate(rot); err != nil {
			return average, top, bottom, fmt.Errorf("vips: rotate: %w", err)
		}
	}
	if err := img.ToColorSpace(vips.InterpretationSRGB); err != nil {
		return average, top, bottom, fmt.Errorf("vips: to sRGB: %w", err)
	}
	pixels, err := img.ToGoImage()
	if err != nil {
		return average, top, bottom, fmt.Errorf("vips: decode pixels: %w", err)
	}
	b := pixels.Bounds()
	average, visible := mean(pixels, b)
	if !visible {
		return average, top, bottom, ErrTransparent
	}
	// A third with nothing in it takes the colour of the whole.
	third := max(1, b.Dy()/3)
	if top, visible = mean(pixels, image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+third)); !visible {
		top = average
	}
	if bottom, visible = mean(pixels, image.Rect(b.Min.X, b.Max.Y-third, b.Max.X, b.Max.Y)); !visible {
		bottom = average
	}
	return average, top, bottom, nil
}

// mean is the average colour of a part of an image, each pixel weighted by its
// alpha; visible is false for a part with nothing in it.
func mean(pixels image.Image, part image.Rectangle) (out [3]uint8, visible bool) {
	var sum [3]uint64
	var alpha uint64
	for y := part.Min.Y; y < part.Max.Y; y++ {
		for x := part.Min.X; x < part.Max.X; x++ {
			r, g, b, a := pixels.At(x, y).RGBA()
			sum[0], sum[1], sum[2], alpha = sum[0]+uint64(r), sum[1]+uint64(g), sum[2]+uint64(b), alpha+uint64(a)
		}
	}
	if alpha == 0 {
		return out, false
	}
	for i := range out {
		out[i] = uint8((sum[i]*255 + alpha/2) / alpha)
	}
	return out, true
}
