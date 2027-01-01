// Package media is the model of the unit that serves an Asset's bytes: the
// original, the thumbnails, the web representation of a video or an audio, the
// re-encoded export and the archive of originals (legacy:
// server/internal/api/assetmedia, api/assetfiles). Every decision is a pure
// function here: who may read an Asset's media (access.go), whether its
// original can be opened now (availability.go), which representation a
// web-media URL names, the headers each answer carries and the names of an
// export and of an archive entry. Reading the catalog and the Repository is
// internal/media/ops; the routes are internal/media/http.
package media

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
)

// Variant is one representation of a web-media URL (legacy: assetfiles.Variant).
// The empty variant is the unpinned URL.
type Variant string

// The two pinned representations, and the unpinned URL.
const (
	Unpinned Variant = ""
	Web      Variant = "web"
	Original Variant = "original"
)

// VariantQuery is the query parameter that pins a web-media URL's
// representation.
const VariantQuery = "variant"

// ParseVariant reads the variant parameter. The router has already refused a
// value outside the contract's enum, so another value is not a variant.
func ParseVariant(s string) (Variant, bool) {
	switch v := Variant(s); v {
	case Unpinned, Web, Original:
		return v, true
	}
	return Unpinned, false
}

// Choose is the representation an unpinned URL redirects to (I-3): the
// published web derivative when there is one, else the original. Which is
// served is a function of the facts at the request, never of the URL alone
// (legacy: assetfiles.OpenVariant).
func Choose(webPublished bool) Variant {
	if webPublished {
		return Web
	}
	return Original
}

// PinnedLocation is the Location of the 307 an unpinned web-media URL answers:
// the last element of the path with the request's query, `variant` set (legacy:
// path-relative, so an API mounted under a proxy prefix still resolves; the
// rest of the query, such as the media token, is kept; Encode sorts the keys).
func PinnedLocation(urlPath, rawQuery string, v Variant) string {
	q, _ := url.ParseQuery(rawQuery)
	q.Set(VariantQuery, string(v))
	return path.Base(urlPath) + "?" + q.Encode()
}

// Cache-Control of the answers. Every answer served under MediaCache or
// ThumbnailCache is behind an owner check (a session or a media token), so it
// is private to caches: a shared cache may not keep it and serve it to anyone
// (DESIGN 9.5, amendment 571 (c), RFC 9111 §3.5; legacy
// assetmedia.go:77, :266 answered public, the owner's fix).
const (
	// MediaCache is the Cache-Control of an original or a web representation
	// (200, 206 and 304 alike).
	MediaCache = "private, max-age=86400"
	// ThumbnailCache is the Cache-Control of a thumbnail (200, 206 and 304
	// alike); DESIGN 9.5 gives it to a person's cover and face crop too.
	ThumbnailCache = "private, max-age=86400, must-revalidate"
	// PartialSheetCache is the Cache-Control of a sheet with an empty square,
	// whose thumbnail may be made soon.
	PartialSheetCache = "private, max-age=300"
	// NoStore is the Cache-Control of the redirect to a pinned URL, and of an archive.
	NoStore = "no-store"
	// ExportCache is the Cache-Control of an export.
	ExportCache = "private, max-age=0"
)

// A sheet of thumbnails (GET /api/v1/assets/thumbnail-sheet): up to SheetAssets
// squares of SheetEdge pixels, SheetAcross in a row, for a view that draws
// thousands of small ones.
const (
	SheetAssets = 64
	SheetAcross = 8
	SheetEdge   = 64
)

// SheetIDs reads the Assets of a sheet from its address: the 16 bytes of each
// id after one another, as unpadded base64url, so that they fit in one.
func SheetIDs(text string) ([]id.ID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("media: the assets of a sheet: %w", err)
	}
	if len(raw) == 0 || len(raw)%16 != 0 || len(raw) > SheetAssets*16 {
		return nil, fmt.Errorf("media: a sheet has 1 to %d assets of 16 bytes", SheetAssets)
	}
	out := make([]id.ID, 0, len(raw)/16)
	for ; len(raw) > 0; raw = raw[16:] {
		v, err := id.Parse(fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]))
		if err != nil {
			return nil, fmt.Errorf("media: the assets of a sheet: %w", err)
		}
		out = append(out, v)
	}
	return out, nil
}

// Field is one response header.
type Field struct{ Name, Value string }

// Observed is what the open file says of itself: set by Observe inside the
// held scope of repofs.Reads.WithStream (or WithPinned), read by the headers
// that depend on it. The zero value is "not opened yet": an open that failed
// before the file was observed is one a response may still answer with a
// Problem, or try the next copy for.
type Observed struct {
	Seen    bool
	Size    int64
	MtimeNs int64
	// NotModified is the old thumbnail's own 304: the request's If-None-Match
	// is exactly the validator of the file as opened (legacy:
	// assetmedia.go:262-271), decided before the body is served.
	NotModified bool
}

// Validator is the exact ETag comparison a thumbnail answers before
// http.ServeContent runs: On for a thumbnail, with the Asset, the size and the
// request's If-None-Match as sent.
type Validator struct {
	On          bool
	Asset       id.ID
	Size        pipeline.ThumbnailSize
	IfNoneMatch string
}

// Observe records the file a stream was opened on. It is a function of this
// package so that the literal passed to WithStream calls nothing but a pure
// package and net/http (rule no-wait-holding-handle).
func Observe(o *Observed, size, mtimeNs int64) {
	*o = Observed{Seen: true, Size: size, MtimeNs: mtimeNs}
}

// ObserveFor is Observe, and whether the file's validator is the request's.
func ObserveFor(o *Observed, size, mtimeNs int64, v Validator) {
	Observe(o, size, mtimeNs)
	o.NotModified = v.On && v.IfNoneMatch == ThumbnailETag(v.Asset, v.Size, mtimeNs)
}

// ModTime is the modification time of the served file, the validator of
// http.ServeContent (`Last-Modified`, honoured for `If-Range`: DESIGN 9.5).
func ModTime(mtimeNs int64) time.Time { return time.Unix(0, mtimeNs) }

// OriginalHeaders are the headers of an original (legacy: registerOriginal):
// its recorded media type and its file name, inline.
func OriginalHeaders(mimeType, filename string) []Field {
	return []Field{
		{"Cache-Control", MediaCache},
		{"Content-Type", mimeType},
		{"Content-Disposition", fmt.Sprintf("inline; filename=\"%s\"", filename)},
	}
}

// WebHeaders are the headers of a web-media representation (legacy:
// registerWebMedia).
func WebHeaders(contentType string) []Field {
	return []Field{
		{"Cache-Control", MediaCache},
		{"Content-Type", contentType},
		{"Accept-Ranges", "bytes"},
	}
}

// The media types of the web representations.
const (
	WebVideoType = "video/mp4"
	WebAudioType = "audio/mpeg"
)

// AudioContentType is the Content-Type of an audio's original: its recorded
// media type, else the type its file name's extension names (byExtension is the
// lookup of the platform: mime.TypeByExtension), else application/octet-stream
// (legacy: assetfiles.AudioContentType).
func AudioContentType(recorded, filename string, byExtension func(ext string) string) string {
	if strings.TrimSpace(recorded) != "" {
		return recorded
	}
	if byExtension != nil {
		if t := byExtension(path.Ext(filename)); t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

// ThumbnailETag is the validator of a thumbnail: the first eight characters of
// the Asset's identifier, the size, and the modification time of the file in
// whole seconds (legacy: registerThumbnail).
func ThumbnailETag(asset id.ID, size pipeline.ThumbnailSize, mtimeNs int64) string {
	return fmt.Sprintf(`"%s-%s-%d"`, asset.String()[:8], size, time.Unix(0, mtimeNs).Unix())
}

// ThumbnailHeaders are the headers of a thumbnail, from the file as opened.
func ThumbnailHeaders(asset id.ID, size pipeline.ThumbnailSize, mimeType string, o Observed) []Field {
	out := []Field{{"ETag", ThumbnailETag(asset, size, o.MtimeNs)}}
	if mimeType != "" {
		out = append(out, Field{"Content-Type", mimeType})
	}
	return append(out, Field{"Cache-Control", ThumbnailCache}, Field{"Vary", "Accept-Encoding"})
}
