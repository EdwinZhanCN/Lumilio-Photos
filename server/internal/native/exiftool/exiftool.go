// Package exiftool builds exiftool's argument list and parses its JSON into
// the metadata of an asset (DESIGN 12). It is an argument builder and an
// output parser over native/proc: the process, its deadline and its input
// are proc's. exiftool reads the source from standard input, as the old
// server ran it, and may stop reading early (amendment 421).
package exiftool

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/proc"
)

// Kind is the asset type a metadata read is for.
type Kind string

const (
	KindPhoto Kind = "PHOTO"
	KindVideo Kind = "VIDEO"
	KindAudio Kind = "AUDIO"
)

// Valid reports whether k is one of the three kinds.
func (k Kind) Valid() bool { return k == KindPhoto || k == KindVideo || k == KindAudio }

// Photo is the type-specific metadata of a photo (the JSON of
// assets.specific_metadata; legacy assetmeta.PhotoSpecificMetadata).
type Photo struct {
	CameraMake           string   `json:"camera_make,omitempty"`
	CameraModel          string   `json:"camera_model,omitempty"`
	LensModel            string   `json:"lens_model,omitempty"`
	ExposureTime         string   `json:"exposure_time,omitempty"`
	FNumber              float32  `json:"f_number,omitempty"`
	FocalLength          float32  `json:"focal_length,omitempty"`
	IsoSpeed             int      `json:"iso_speed,omitempty"`
	ExposureCompensation *float32 `json:"exposure_compensation,omitempty"`
	Description          string   `json:"description,omitempty"`
	IsRAW                bool     `json:"is_raw,omitempty"`
	ContentIdentifier    string   `json:"content_identifier,omitempty"`
}

// Video is the type-specific metadata of a video.
type Video struct {
	Codec             string  `json:"codec,omitempty"`
	Bitrate           int     `json:"bitrate,omitempty"`
	FrameRate         float64 `json:"frame_rate,omitempty"`
	CameraMake        string  `json:"camera_make,omitempty"`
	CameraModel       string  `json:"camera_model,omitempty"`
	Description       string  `json:"description,omitempty"`
	ContentIdentifier string  `json:"content_identifier,omitempty"`
}

// Audio is the type-specific metadata of an audio file. The ordered credits
// and identifiers are evidence as extracted: never inferred by splitting a
// display name.
type Audio struct {
	Codec       string `json:"codec,omitempty"`
	Bitrate     int    `json:"bitrate,omitempty"`
	SampleRate  int    `json:"sample_rate,omitempty"`
	Channels    int    `json:"channels,omitempty"`
	Artist      string `json:"artist,omitempty"`
	AlbumArtist string `json:"album_artist,omitempty"`
	Album       string `json:"album,omitempty"`
	Title       string `json:"title,omitempty"`
	Genre       string `json:"genre,omitempty"`
	Year        int    `json:"year,omitempty"`
	Description string `json:"description,omitempty"`

	Artists          []string `json:"artists,omitempty"`
	AlbumArtists     []string `json:"album_artists,omitempty"`
	ArtistIDs        []string `json:"artist_ids,omitempty"`
	AlbumArtistIDs   []string `json:"album_artist_ids,omitempty"`
	ReleaseID        string   `json:"release_id,omitempty"`
	ReleaseDate      string   `json:"release_date,omitempty"`
	ReleasePrecision string   `json:"release_precision,omitempty"`
	Edition          string   `json:"edition,omitempty"`
	DiscNumber       *int     `json:"disc_number,omitempty"`
	DiscTotal        *int     `json:"disc_total,omitempty"`
	TrackNumber      *int     `json:"track_number,omitempty"`
	TrackTotal       *int     `json:"track_total,omitempty"`
	Compilation      *bool    `json:"compilation,omitempty"`
}

// Common is the normalised projection that belongs to indexed asset columns
// and relations rather than to the specific metadata. A nil field was not
// found; the caller, not this package, decides what a missing capture time
// means (DESIGN 12: the instant of the read, from the delivery's clock).
type Common struct {
	TakenTime            *time.Time
	CaptureOffsetMinutes *int16
	GPSLatitude          *float64
	GPSLongitude         *float64
	Width                *int32
	Height               *int32
	Duration             *float64
	Rating               *int32
	Keywords             []string
}

// Result is one metadata read. Exactly one of Photo, Video and Audio is set,
// the one of Kind.
type Result struct {
	Kind   Kind
	Photo  *Photo
	Video  *Video
	Audio  *Audio
	Common Common
	// Raw is exiftool's whole JSON object, kept only under Options.IncludeRaw.
	Raw json.RawMessage
}

// Options are the knobs of the old extractor that changed what it asked.
type Options struct {
	// FastMode passes -fast (skip scanning to the end of the file).
	FastMode bool
	// IncludeRaw asks for every tag and keeps the whole JSON object.
	IncludeRaw bool
	// MaxFileSize refuses a source larger than this many bytes; zero means
	// DefaultMaxFileSize.
	MaxFileSize int64
}

// DefaultMaxFileSize is the old extractor's limit (2 GiB).
const DefaultMaxFileSize int64 = 2 << 30

// hardMaxFileSize is the old CanHandleFileSize limit (20 GiB) applied to
// whatever MaxFileSize says.
const hardMaxFileSize int64 = 20 << 30

var (
	// ErrBadRequest: the request cannot be run (nil source, bad kind, too large).
	ErrBadRequest = errors.New("exiftool: bad request")
	// ErrReported: exiftool wrote an error to its standard error.
	ErrReported = errors.New("exiftool: reported an error")
	// ErrNotExiftool: the program is not the exiftool program.
	ErrNotExiftool = errors.New("exiftool: program is not exiftool")
	// ErrSourceChanged: the file is not the size the caller read (or is not a
	// regular file); refused before exiftool starts.
	ErrSourceChanged = errors.New("exiftool: the file is not the size the caller read")
)

// Extractor runs exiftool.
type Extractor struct {
	prog proc.Program
	opts Options
}

// New makes an Extractor over the exiftool program of proc.Programs.
func New(p proc.Program, o Options) (*Extractor, error) {
	if p.Name() != "exiftool" {
		return nil, fmt.Errorf("%w: %q", ErrNotExiftool, p.Name())
	}
	return &Extractor{prog: p, opts: o}, nil
}

// Args is the argument list of one read: JSON output, UTF-8, minor errors
// ignored, the tags of the kind (none under IncludeRaw: all), and "-" for the
// source on standard input (legacy: exif/extract.go:195-211).
func (e *Extractor) Args(kind Kind) ([]string, error) {
	var tags []string
	switch kind {
	case KindPhoto:
		tags = photoTags
	case KindVideo:
		tags = videoTags
	case KindAudio:
		tags = audioTags
	default:
		return nil, fmt.Errorf("%w: kind %q", ErrBadRequest, kind)
	}
	if e.opts.IncludeRaw {
		tags = nil
	}
	args := []string{"-j", "-charset", "utf8", "-ignoreMinorErrors"}
	if e.opts.FastMode {
		args = append(args, "-fast")
	}
	for _, t := range tags {
		args = append(args, "-"+t)
	}
	return append(args, "-"), nil
}

// Extract reads the metadata of src, whose length is size (zero when
// unknown). now is the instant of the read: it bounds the audio years
// accepted. The run fails when exiftool exits non-zero, writes an error to
// standard error, prints something that is not its JSON, or the source fails
// to read (proc.Run, INV-72).
func (e *Extractor) Extract(dl wait.Deadline, src io.Reader, kind Kind, size int64, now time.Time) (Result, error) {
	if src == nil {
		return Result{}, fmt.Errorf("%w: no source", ErrBadRequest)
	}
	if !kind.Valid() {
		return Result{}, fmt.Errorf("%w: kind %q", ErrBadRequest, kind)
	}
	limit := e.opts.MaxFileSize
	if limit <= 0 {
		limit = DefaultMaxFileSize
	}
	if size > limit || size > hardMaxFileSize {
		return Result{}, fmt.Errorf("%w: size %d exceeds the limit %d", ErrBadRequest, size, min(limit, hardMaxFileSize))
	}
	args, err := e.Args(kind)
	if err != nil {
		return Result{}, err
	}
	// TODO(port): the old extractor ran under a 30 s timeout (120 s above
	// 100 MiB); the deadline is now the caller's (wait.Deadline), and no class
	// is chosen here.
	res, err := proc.Run(dl, proc.Cmd{Program: e.prog, Args: args, Stdin: src}, func(out []byte) error {
		_, _, err := parseJSON(out)
		return err
	})
	if err != nil {
		return Result{}, fmt.Errorf("exiftool: %w", err)
	}
	if criticalError(string(res.Stderr)) {
		return Result{}, fmt.Errorf("%w: %s", ErrReported, strings.TrimSpace(string(res.Stderr)))
	}
	return Parse(res.Stdout, kind, e.opts, now)
}

// ExtractFile reads the metadata of the file at abs, which the caller pinned
// and measured at size bytes (amendment 462). It opens abs read only and
// refuses with ErrSourceChanged, before exiftool starts, anything that is not
// a regular file of exactly size bytes; the limits of Extract apply; the open
// file is exiftool's standard input, so the original is streamed and never
// read whole (legacy: exif/extract.go:217-241). A file that is absent or
// cannot be opened returns the open error.
func ExtractFile(dl wait.Deadline, e *Extractor, abs string, size int64, kind Kind, now time.Time) (Result, error) {
	if e == nil {
		return Result{}, fmt.Errorf("%w: no extractor", ErrBadRequest)
	}
	// A FIFO or device opens only when its peer arrives, so the kind is
	// checked on the path first and the open cannot block on the rest.
	pre, err := os.Stat(abs)
	if err != nil {
		return Result{}, fmt.Errorf("exiftool: %w", err)
	}
	if !pre.Mode().IsRegular() {
		return Result{}, fmt.Errorf("%w: not a regular file", ErrSourceChanged)
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Result{}, fmt.Errorf("exiftool: %w", err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return Result{}, fmt.Errorf("exiftool: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return Result{}, fmt.Errorf("%w: not a regular file", ErrSourceChanged)
	}
	if fi.Size() != size {
		return Result{}, fmt.Errorf("%w: %d bytes, read as %d", ErrSourceChanged, fi.Size(), size)
	}
	return e.Extract(dl, f, kind, size, now)
}

// Parse turns exiftool's JSON output into a Result.
func Parse(output []byte, kind Kind, o Options, now time.Time) (Result, error) {
	if !kind.Valid() {
		return Result{}, fmt.Errorf("%w: kind %q", ErrBadRequest, kind)
	}
	raw, rawJSON, err := parseJSON(output)
	if err != nil {
		return Result{}, err
	}
	r := Result{Kind: kind, Common: parseCommonMetadata(raw, rawJSON, kind)}
	switch kind {
	case KindPhoto:
		r.Photo = parsePhotoMetadata(raw)
	case KindVideo:
		r.Video = parseVideoMetadata(raw)
	case KindAudio:
		// Without IncludeRaw the old server parsed audio with no raw JSON
		// (extract.go:197-212): credits come from the single-field text only.
		audioRaw := rawJSON
		if !o.IncludeRaw {
			audioRaw = nil
		}
		r.Audio = parseAudioMetadataWithRaw(raw, audioRaw, now)
	}
	if o.IncludeRaw {
		r.Raw = rawJSON
	}
	return r, nil
}

// parseJSON reads exiftool's output: a JSON array whose first object is the
// file's tags. Empty output and an empty array are a read with no tags. Every
// non-null value becomes its fmt "%v" text, as before (extract.go:262-293).
func parseJSON(output []byte) (map[string]string, json.RawMessage, error) {
	if len(output) == 0 {
		return map[string]string{}, nil, nil
	}
	var objs []map[string]any
	if err := json.Unmarshal(output, &objs); err != nil {
		return nil, nil, fmt.Errorf("parse exiftool JSON output: %w", err)
	}
	if len(objs) == 0 {
		return map[string]string{}, nil, nil
	}
	rawJSON, err := json.Marshal(objs[0])
	if err != nil {
		return nil, nil, fmt.Errorf("marshal exiftool JSON object: %w", err)
	}
	m := make(map[string]string, len(objs[0]))
	for k, v := range objs[0] {
		if v != nil {
			m[k] = fmt.Sprintf("%v", v)
		}
	}
	return m, rawJSON, nil
}

// criticalError: standard error carries an error and not one of the ignorable
// notices. The old test was exactly this: any of these words anywhere means
// fine, otherwise any text at all is an error (extract.go:296-325).
func criticalError(stderr string) bool {
	for _, ok := range []string{"Warning", "Unknown file type", "End of directory", "Minor errors"} {
		if strings.Contains(stderr, ok) {
			return false
		}
	}
	return len(stderr) > 0
}
