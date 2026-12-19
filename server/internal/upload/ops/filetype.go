package ops

import (
	"fmt"
	"path"
	"strings"

	"lumilio.dev/server/internal/asset"
)

// Media is what a file name says of a supported file (legacy: media/file
// ResolveMedia; the content type the client sent is not read).
type Media struct {
	Type asset.Type
	Mime string
}

var (
	photoExts = set(".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".tiff", ".tif", ".heic", ".heif", ".avif", ".jxl")
	rawExts   = set(".cr2", ".cr3", ".nef", ".arw", ".dng", ".orf", ".rw2", ".pef", ".raf", ".mrw", ".srw", ".rwl", ".x3f")
	videoExts = set(".mp4", ".mov", ".avi", ".mkv", ".webm", ".flv", ".wmv", ".m4v", ".3gp", ".mpg", ".mpeg", ".m2ts", ".mts", ".ogv")
	audioExts = set(".mp3", ".aac", ".m4a", ".flac", ".wav", ".ogg", ".aiff", ".wma", ".opus", ".oga")

	canonicalMime = map[string]string{
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif",
		".bmp": "image/bmp", ".tiff": "image/tiff", ".tif": "image/tiff", ".heic": "image/heic", ".heif": "image/heif",
		".avif": "image/avif", ".jxl": "image/jxl", ".cr2": "image/x-canon-cr2", ".cr3": "image/x-canon-cr3",
		".nef": "image/x-nikon-nef", ".arw": "image/x-sony-arw", ".dng": "image/x-adobe-dng", ".orf": "image/x-olympus-orf",
		".rw2": "image/x-panasonic-rw2", ".pef": "image/x-pentax-pef", ".raf": "image/x-fuji-raf", ".mrw": "image/x-minolta-mrw",
		".srw": "image/x-samsung-srw", ".rwl": "image/x-leica-rwl", ".x3f": "image/x-sigma-x3f",
		".mp4": "video/mp4", ".mov": "video/quicktime", ".avi": "video/x-msvideo", ".mkv": "video/x-matroska",
		".webm": "video/webm", ".flv": "video/x-flv", ".wmv": "video/x-ms-wmv", ".m4v": "video/mp4", ".3gp": "video/3gpp",
		".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".m2ts": "video/mp2t", ".mts": "video/mp2t", ".ogv": "video/ogg",
		".mp3": "audio/mpeg", ".aac": "audio/aac", ".m4a": "audio/mp4", ".flac": "audio/flac", ".wav": "audio/wav",
		".ogg": "audio/ogg", ".aiff": "audio/x-aiff", ".wma": "audio/x-ms-wma", ".opus": "audio/opus", ".oga": "audio/ogg",
	}
)

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, i := range items {
		m[i] = true
	}
	return m
}

// ValidateFile is the validation of a file by its name alone (legacy:
// Validator.ValidateFile): a supported extension gives the asset type and the
// canonical MIME type; anything else is an error whose text is the old reason.
func ValidateFile(filename string) (Media, error) {
	ext := strings.ToLower(strings.TrimSpace(path.Ext(filename)))
	if ext == "" {
		return Media{}, fmt.Errorf("file has no extension")
	}
	var t asset.Type
	switch {
	case photoExts[ext] || rawExts[ext]:
		t = asset.Photo
	case videoExts[ext]:
		t = asset.Video
	case audioExts[ext]:
		t = asset.Audio
	default:
		return Media{}, fmt.Errorf("unsupported file extension: %s", ext)
	}
	mime, ok := canonicalMime[ext]
	if !ok {
		return Media{}, fmt.Errorf("no canonical MIME type configured for extension: %s", ext)
	}
	return Media{Type: t, Mime: mime}, nil
}
