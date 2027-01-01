// Package http is the HTTP edge of the media unit: the ten operations that
// serve an Asset's bytes, GET and HEAD of the original, the thumbnail, the web
// video and the web audio, the export, and the archive of originals,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/assetmedia/assetmedia.go). huma
// has already checked the gates of gates.tsv (Initialized with OptionalUser)
// and the parameters against the contract (the thumbnail's size and the web
// variant against their enums, the export's numbers, the archive's body); a
// media token is read here, not by a guard, as the old server read it (DESIGN
// 9.2). A handler maps what it is given to the operations of
// internal/media/ops and writes the answer itself: a file, a redirect, an
// encoded image or an archive, whose headers and status no DTO carries.
//
// Every operation is a Read operation: the unit changes neither the catalog
// nor a Repository (INV-35, INV-77), and POST /assets/download only reads
// originals.
package http

import (
	"io"
	nethttp "net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/media/ops"
	"lumilio.dev/server/internal/pipeline"
)

// Reads is what the Read operations ask of the unit: every read is on the
// reader and through the repofs.Reads of the request's own read scope. It
// holds no writer (DESIGN 9.3).
type Reads interface {
	Original(r *catalog.Reader, dl wait.Deadline, req ops.Request, aid id.ID) (ops.Stream, error)
	Thumbnail(r *catalog.Reader, dl wait.Deadline, req ops.Request, aid id.ID, size pipeline.ThumbnailSize, ifNoneMatch string) (ops.Stream, error)
	Sheet(r *catalog.Reader, streams ops.Streams, deadline func() wait.Deadline, req ops.Request, assets []id.ID) (sheet []byte, whole bool, err error)
	Web(r *catalog.Reader, streams ops.Streams, dl wait.Deadline, req ops.Request, aid id.ID, kind ops.WebKind, variant media.Variant) (ops.Web, error)
	Export(r *catalog.Reader, streams ops.Streams, dl wait.Deadline, req ops.Request, aid id.ID, x media.ExportRequest) (ops.Exported, error)
	ArchiveEntry(r *catalog.Reader, dl wait.Deadline, req ops.Request, raw string) (ops.Entry, error)
	WriteArchive(streams ops.Streams, w io.Writer, entries []ops.Entry)
	Now() time.Time
}

var _ Reads = (*ops.Reads)(nil)

var assetsTags = []string{"assets"}

// documented is one documented error response (legacy: assetmedia.go:79-81).
func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// The responses every media operation documents (legacy: assetmedia.go:83-89).
var (
	invalidID    = documented(nethttp.StatusBadRequest, "Invalid asset ID")
	unauthorized = documented(nethttp.StatusUnauthorized, "Authentication required")
	unavailable  = documented(nethttp.StatusConflict, "asset_missing, asset_offline, or asset_trashed")
	internal     = documented(nethttp.StatusInternalServerError, "Internal server error")
)

// Register adds the operations to api, in the old registration order: the
// archive, the sheet of thumbnails, then GET and then HEAD of the thumbnail, the original, the web video
// and the web audio, then the export (legacy: assetmedia.go:60-70).
func Register(api *httpapi.API, reads Reads) {
	registerDownload(api, reads)
	registerSheet(api, reads)
	for _, method := range []string{nethttp.MethodGet, nethttp.MethodHead} {
		registerThumbnail(api, reads, method)
		registerOriginal(api, reads, method)
		registerWeb(api, reads, method, webVideo, "video", "video/mp4")
		registerWeb(api, reads, method, webAudio, "audio", "audio/mpeg")
	}
	registerExport(api, reads)
}

// read is a handler over the request's own read scope.
func read[I any](reads Reads, h func(Reads, *httpapi.Call, *I) error) func(*httpapi.Call, *I) (*huma.StreamResponse, error) {
	return func(c *httpapi.Call, in *I) (*huma.StreamResponse, error) {
		if err := h(reads, c, in); err != nil {
			return nil, err
		}
		// The handler wrote the answer; the stream adds nothing to it.
		return httpapi.Stream(func(nethttp.ResponseWriter, *nethttp.Request) {}), nil
	}
}

// MediaToken admits a media request without a session, such as an <img> or
// <video> that cannot send the Authorization header (legacy:
// assetmedia.go:91-95).
type MediaToken struct {
	MediaToken string `query:"mt" doc:"Media token, for a request without a session"`
}

// AssetMediaInput names an Asset whose media is served (legacy:
// assetmedia.go:97-101).
type AssetMediaInput struct {
	ID string `path:"id" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
	MediaToken
}

// ThumbnailInput names an Asset's thumbnail (legacy: assetmedia.go:196-201).
type ThumbnailInput struct {
	AssetMediaInput
	Size        string `query:"size" default:"medium" enum:"small,medium,large,waveform" doc:"Thumbnail size"`
	IfNoneMatch string `header:"If-None-Match" doc:"ETag of a cached thumbnail"`
}

// WebMediaInput names an Asset's web representation (legacy:
// assetmedia.go:330-334).
type WebMediaInput struct {
	AssetMediaInput
	Variant string `query:"variant" enum:"web,original" doc:"Pinned representation; omitted, the request redirects to the currently available one"`
}

// ExportInput names an Asset to re-encode and how (legacy:
// assetmedia.go:410-420).
type ExportInput struct {
	AssetMediaInput
	Format    string `query:"format" required:"true" doc:"Output format (jpeg, png, webp, avif)"`
	Quality   int64  `query:"quality" doc:"Quality 1-100 for lossy formats"`
	MaxWidth  int64  `query:"max_width" doc:"Maximum output width in pixels"`
	MaxHeight int64  `query:"max_height" doc:"Maximum output height in pixels"`
	Filename  string `query:"filename" doc:"Base download filename (without extension)"`
}

// DownloadAssetsRequestDTO names the Assets whose originals to download
// (legacy: assetmedia.go:525-528).
type DownloadAssetsRequestDTO struct {
	AssetIDs httpapi.List[string] `json:"asset_ids"`
}

// DownloadInput is the archive's request (legacy: assetmedia.go:530-533).
type DownloadInput struct {
	MediaToken
	Body DownloadAssetsRequestDTO
}

// callerOf is who asks, nobody for an anonymous caller.
func callerOf(c *httpapi.Call) asset.Caller {
	if c.Principal == nil {
		return asset.Caller{}
	}
	return asset.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// requestOf is the caller and the media token the request carries.
func requestOf(c *httpapi.Call, t MediaToken) ops.Request {
	return ops.Request{Caller: callerOf(c), Token: t.MediaToken}
}

// assetID is the path's Asset, 400 when it is no uuid (legacy:
// assetmedia.go:106-110).
func assetID(raw string) (id.ID, error) {
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

func registerThumbnail(api *httpapi.API, reads Reads, method string) {
	httpapi.Register(api, httpapi.Operation{
		Method:      method,
		Path:        "/api/v1/assets/{id}/thumbnail",
		Summary:     "Get asset thumbnail",
		Description: "Retrieve a specific thumbnail image for an asset by asset ID and size parameter. Returns the image file directly.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Thumbnail image file",
		Stream:      []string{"image/jpeg"},
		Responses:   []httpapi.Response{{Status: nethttp.StatusNotModified, Description: "Cached thumbnail is current"}},
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID or size parameter"),
			unauthorized,
			documented(nethttp.StatusNotFound, "Asset or thumbnail not found"),
			documented(nethttp.StatusConflict, "Repository offline"),
			internal,
		},
	}, read(reads, thumbnail))
}

func thumbnail(reads Reads, c *httpapi.Call, in *ThumbnailInput) error {
	aid, err := assetID(in.ID)
	if err != nil {
		return err
	}
	st, err := reads.Thumbnail(c.Read.Reader, c.Deadline(wait.ReadSnapshot), requestOf(c, in.MediaToken), aid, pipeline.ThumbnailSize(in.Size), in.IfNoneMatch)
	if err != nil {
		return err
	}
	return ops.Serve(c.Read.Reads, c.W, c.R, st)
}

// SheetInput names the Assets of a sheet.
type SheetInput struct {
	Assets string `query:"assets" required:"true" maxLength:"1366" doc:"The ids of 1 to 64 assets, each as its 16 bytes, after one another in unpadded base64url"`
	MediaToken
}

func registerSheet(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/thumbnail-sheet",
		Summary:     "Get many small thumbnails as one image",
		Description: "The thumbnails of up to 64 of the signed-in user's assets on one image, for a view that draws thousands of them: squares of 64 pixels, cropped to the middle, eight in a row in the order asked. The square of an asset that is not the user's, is not there or has no thumbnail is transparent.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "The image",
		Stream:      []string{"image/webp"},
		Problems:    []httpapi.Problem{documented(nethttp.StatusBadRequest, "Invalid asset IDs"), unauthorized, internal},
	}, read(reads, sheet))
}

func sheet(reads Reads, c *httpapi.Call, in *SheetInput) error {
	assets, err := media.SheetIDs(in.Assets)
	if err != nil {
		return httpapi.BadRequest(err)
	}
	data, whole, err := reads.Sheet(c.Read.Reader, c.Read.Reads, func() wait.Deadline { return c.Deadline(wait.ReadSnapshot) }, requestOf(c, in.MediaToken), assets)
	if err != nil {
		return err
	}
	h := c.W.Header()
	h.Set("Content-Type", "image/webp")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", media.PartialSheetCache)
	if whole {
		h.Set("Cache-Control", media.MediaCache)
	}
	_, _ = c.W.Write(data)
	return nil
}

func registerOriginal(api *httpapi.API, reads Reads, method string) {
	httpapi.Register(api, httpapi.Operation{
		Method:      method,
		Path:        "/api/v1/assets/{id}/original",
		Summary:     "Get original file",
		Description: "Serve the original file content for an asset by asset ID. Returns the file as an octet-stream.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Original file content",
		Stream:      []string{"application/octet-stream"},
		Problems: []httpapi.Problem{
			invalidID, unauthorized,
			documented(nethttp.StatusNotFound, "Asset not found"),
			unavailable, internal,
		},
	}, read(reads, original))
}

func original(reads Reads, c *httpapi.Call, in *AssetMediaInput) error {
	aid, err := assetID(in.ID)
	if err != nil {
		return err
	}
	st, err := reads.Original(c.Read.Reader, c.Deadline(wait.ReadSnapshot), requestOf(c, in.MediaToken), aid)
	if err != nil {
		return err
	}
	return ops.Serve(c.Read.Reads, c.W, c.R, st)
}

// registerWeb registers one web-media operation (legacy:
// assetmedia.go:336-361): h is its handler, kind is "video" or "audio",
// mediaType the published derivative's.
func registerWeb(api *httpapi.API, reads Reads, method string, h func(Reads, *httpapi.Call, *WebMediaInput) error, kind, mediaType string) {
	article := "a "
	if kind == "audio" {
		article = ""
	}
	format := map[string]string{"video": "MP4 video", "audio": "MP3 audio"}[kind]
	httpapi.Register[WebMediaInput, huma.StreamResponse](api, httpapi.Operation{
		Method:      method,
		Path:        "/api/v1/assets/{id}/" + kind + "/web",
		Summary:     "Get web-optimized " + kind,
		Description: "Serve the web-optimized " + format + " version for an asset by asset ID.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Web-optimized " + kind + " file",
		Stream:      []string{mediaType},
		Responses:   []httpapi.Response{{Status: nethttp.StatusTemporaryRedirect, Description: "Redirect to the pinned representation"}},
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID, variant, or not "+article+kind),
			unauthorized,
			documented(nethttp.StatusNotFound, "Asset or representation not found"),
			unavailable, internal,
		},
	}, read(reads, h))
}

// webVideo and webAudio are the handlers of the two web-media operations: web
// with the kind of the route.
func webVideo(reads Reads, c *httpapi.Call, in *WebMediaInput) error {
	return web(reads, c, in, ops.WebVideo)
}

func webAudio(reads Reads, c *httpapi.Call, in *WebMediaInput) error {
	return web(reads, c, in, ops.WebAudio)
}

// web is the one function of the web-media operations (DESIGN 9.5): without a
// variant a 307 to the pinned URL, with one the file.
func web(reads Reads, c *httpapi.Call, in *WebMediaInput, kind ops.WebKind) error {
	aid, err := assetID(in.ID)
	if err != nil {
		return err
	}
	variant, ok := media.ParseVariant(in.Variant)
	if !ok {
		return httpapi.BadRequest(errVariant)
	}
	w, err := reads.Web(c.Read.Reader, c.Read.Reads, c.Deadline(wait.ReadSnapshot), requestOf(c, in.MediaToken), aid, kind, variant)
	if err != nil {
		return err
	}
	if w.Redirect != media.Unpinned {
		h := c.W.Header()
		h.Set("Cache-Control", media.NoStore)
		h.Set("Location", media.PinnedLocation(c.R.URL.Path, c.R.URL.RawQuery, w.Redirect))
		c.W.WriteHeader(nethttp.StatusTemporaryRedirect)
		return nil
	}
	return ops.Serve(c.Read.Reads, c.W, c.R, w.Stream)
}

func registerExport(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/export",
		Summary:     "Export asset",
		Description: "Re-encode an asset's original file to JPEG, PNG, WebP, or AVIF with optional max dimensions and quality, and stream it back as a download.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Encoded image",
		Stream:      []string{"image/jpeg", "image/png", "image/webp", "image/avif"},
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request"),
			unauthorized,
			documented(nethttp.StatusNotFound, "Asset or original file not found"),
			documented(nethttp.StatusConflict, "Repository offline"),
			documented(nethttp.StatusUnprocessableEntity, "Source image could not be encoded"),
			internal,
		},
	}, read(reads, export))
}

// export checks the id and then the format before the Asset is read (legacy:
// assetmedia.go:444-450).
func export(reads Reads, c *httpapi.Call, in *ExportInput) error {
	aid, err := assetID(in.ID)
	if err != nil {
		return err
	}
	x, err := media.ParseExport(in.Format, in.Quality, in.MaxWidth, in.MaxHeight, in.Filename)
	if err != nil {
		return httpapi.BadRequest(err)
	}
	out, err := reads.Export(c.Read.Reader, c.Read.Reads, c.Deadline(wait.ReadSnapshot), requestOf(c, in.MediaToken), aid, x)
	if err != nil {
		return err
	}
	h := c.W.Header()
	h.Set("Cache-Control", media.ExportCache)
	h.Set("Content-Disposition", media.ExportDisposition(out.Name))
	h.Set("Content-Type", out.MIME)
	h.Set("Content-Length", strconv.Itoa(len(out.Data)))
	c.W.WriteHeader(nethttp.StatusOK)
	_, _ = c.W.Write(out.Data)
	return nil
}

func registerDownload(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/download",
		Summary:     "Download assets",
		Description: "Serve original files for the requested asset IDs as a zip archive.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Zip archive",
		Stream:      []string{"application/zip"},
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request"),
			unauthorized,
			documented(nethttp.StatusNotFound, "Asset or original file not found"),
			unavailable, internal,
		},
	}, read(reads, download))
}

// download checks every Asset, in the order asked, before the first byte of
// the archive (legacy: assetmedia.go:538-551): one ArchiveEntry per id, each
// with a ReadSnapshot of its own made when its step starts, and no deadline
// over the loop but the request's end (DESIGN 6.5, 9.5, amendment 531). The
// first refusal is the answer. The archive is then written as it is built,
// and a failure ends it where it is.
func download(reads Reads, c *httpapi.Call, in *DownloadInput) error {
	if len(in.Body.AssetIDs) == 0 {
		return httpapi.BadRequest(errNoIDs)
	}
	req := requestOf(c, in.MediaToken)
	entries := make([]ops.Entry, 0, len(in.Body.AssetIDs))
	for _, raw := range in.Body.AssetIDs {
		e, err := reads.ArchiveEntry(c.Read.Reader, c.Deadline(wait.ReadSnapshot), req, raw)
		if err != nil {
			return err
		}
		entries = append(entries, e)
	}
	h := c.W.Header()
	h.Set("Cache-Control", media.NoStore)
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", media.ArchiveDisposition(reads.Now()))
	c.W.WriteHeader(nethttp.StatusOK)
	reads.WriteArchive(c.Read.Reads, c.W, entries)
	return nil
}
