// Package http is the HTTP edge of the share unit: the six operations of the
// owner's share links and the eight public operations a share token opens,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/sharing). huma has already checked
// the gates of gates.tsv (User and Initialized for the links, Initialized
// alone for the public share), the parameters (the thumbnail's size and the
// web variant against their enums) and the JSON bodies against the contract;
// the token is read here, not by a guard, as the old server read it (DESIGN
// 9.2). A handler maps what it is given to the operations of internal/share/ops
// and the answers to the contract's DTOs, or writes a file, a redirect or an
// archive itself.
//
// The reads are Read operations. The one GET that changes the catalog is the
// metadata of a public share, which counts a view (read-writes.tsv).
package http

import (
	"io"
	nethttp "net/http"
	"net/netip"
	"time"

	"github.com/danielgtaylor/huma/v2"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/media"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/ops"
)

// Reads is what the Read operations ask of the unit: every read is on the
// request's own reader and, for a file, its repofs.Reads. It holds no writer
// (DESIGN 9.3).
type Reads interface {
	Links(r *catalog.Reader, dl wait.Deadline, user owner.UserID) ([]share.Link, error)
	Link(r *catalog.Reader, dl wait.Deadline, user owner.UserID, raw string) (share.Link, error)
	Page(r *catalog.Reader, dl wait.Deadline, token string, limit, offset int) (ops.Page, error)
	Thumbnail(r *catalog.Reader, dl wait.Deadline, token, raw string, size pipeline.ThumbnailSize) (ops.Stream, error)
	Web(r *catalog.Reader, streams ops.Streams, dl wait.Deadline, token, raw string, kind ops.WebKind, variant media.Variant) (ops.Web, error)
	Original(r *catalog.Reader, dl wait.Deadline, token, raw string) (ops.Stream, error)
	WebVersion(r *catalog.Reader, dl wait.Deadline, token, raw string) (ops.Stream, error)
	ArchiveTargets(r *catalog.Reader, dl wait.Deadline, token string, subset []string, version string) (ops.Download, error)
	ArchiveEntry(r *catalog.Reader, streams ops.Streams, dl wait.Deadline, d ops.Download, aid id.ID) (ops.Entry, bool)
	WriteArchive(streams ops.Streams, w io.Writer, entries []ops.Entry)
	Now() time.Time
}

// Writes is what the Write operations ask of the unit. Each is handed the
// request, whose ReadScope a Write operation leaves zero (DESIGN 9.3).
type Writes interface {
	Create(rq ops.Request, user owner.UserID, sc owner.Scope, in ops.NewShare) (share.Link, string, error)
	Patch(rq ops.Request, user owner.UserID, raw string, e ops.Edit) (share.Link, error)
	Revoke(rq ops.Request, user owner.UserID, raw string) (share.Link, error)
	Delete(rq ops.Request, user owner.UserID, raw string) error
	Metadata(rq ops.Request, token string) (ops.Shared, error)
	Unlock(rq ops.Request, client netip.Addr, token, password string) (string, time.Time, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var (
	linksTags  = []string{"share-links"}
	publicTags = []string{"public-shares"}
)

// The documented responses the operations share (legacy: sharing.go:83-85,
// public.go:86-88).
var (
	unauthorized  = httpapi.Problem{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"}
	linkNotFound  = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Share link not found"}
	shareNotFound = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Share not found"}
	shareLocked   = httpapi.Problem{Status: nethttp.StatusUnauthorized, Description: "The share asks for its password"}
	shareClosed   = httpapi.Problem{Status: nethttp.StatusGone, Description: "The share has expired or was revoked"}
	notFound      = httpapi.Problem{Status: nethttp.StatusNotFound, Description: "Not found"}
)

// Register adds the fifteen operations to api: the owner's links, then the
// public share (legacy: sharing.go:77-80, :82-261, public.go:85-410); the
// web-version download and the unlock are new.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	registerLinks(api, reads, writes)
	registerPublic(api, reads, writes)
}

func registerLinks(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/share-links",
		Summary:     "Create a share link",
		Description: "Resolve a source into an asset snapshot and create a revocable, time-limited public share link, optionally behind a password.",
		Tags:        linksTags,
		Access:      httpapi.Write,
		Success:     "Share link created successfully",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid request or source"},
			unauthorized,
			{Status: nethttp.StatusNotFound, Description: "Source pin not found"},
			{Status: nethttp.StatusInternalServerError, Description: "Failed to create share link"},
		},
	}, write(writes, createLink))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/share-links",
		Summary:     "List share links",
		Description: "List all share links owned by the current user, newest first. An active link carries its token, so its address can be given again.",
		Tags:        linksTags,
		Access:      httpapi.Read,
		Problems:    []httpapi.Problem{unauthorized},
	}, read(reads, listLinks))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/share-links/{id}",
		Summary:     "Get a share link",
		Description: "Get one share link's metadata, with its token while it is active.",
		Tags:        linksTags,
		Access:      httpapi.Read,
		Problems:    []httpapi.Problem{unauthorized, linkNotFound},
	}, read(reads, getLink))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPatch,
		Path:        "/api/v1/share-links/{id}",
		Summary:     "Update a share link",
		Description: "Patch a share link's title/description/download settings, and/or extend its expiry by extend_days.",
		Tags:        linksTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid request"},
			unauthorized,
			linkNotFound,
		},
	}, write(writes, patchLink))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/share-links/{id}/revoke",
		Summary:     "Revoke a share link",
		Description: "Immediately disable public access for a share link.",
		Tags:        linksTags,
		Access:      httpapi.Write,
		Problems:    []httpapi.Problem{unauthorized, linkNotFound},
	}, write(writes, revokeLink))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/share-links/{id}",
		Summary:     "Delete a share link",
		Description: "Permanently remove a share link record. Only expired or revoked links may be deleted.",
		Tags:        linksTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Share link must be expired or revoked first"},
			unauthorized,
			linkNotFound,
		},
	}, write(writes, deleteLink))
}

func registerPublic(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/public/shares/{token}",
		Summary:     "Get public share metadata",
		Description: "Get a public share's de-sensitized metadata (title, who shared it, asset count, expiry, download policy). Records one view. A share with a password answers only the token its unlock operation gave, here and in every other public operation.",
		Tags:        publicTags,
		Access:      httpapi.Write,
		Problems:    []httpapi.Problem{shareLocked, shareNotFound, shareClosed},
	}, write(writes, metadata))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/public/shares/{token}/unlock",
		Summary:     "Unlock a public share",
		Description: "Exchange a share's password for a token that opens it in place of its own, for at most a day.",
		Tags:        publicTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusUnauthorized, Description: "Incorrect password"},
			shareNotFound,
			shareClosed,
			{Status: nethttp.StatusTooManyRequests, Description: "Too many attempts"},
		},
	}, write(writes, unlock))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/public/shares/{token}/assets/list",
		Summary:     "List public share assets",
		Description: "Browse a public share's assets in date order. v1 is browse-only: no filter/search/sort.",
		Tags:        publicTags,
		Access:      httpapi.Read,
		Problems: []httpapi.Problem{
			shareLocked,
			shareNotFound,
			shareClosed,
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, read(reads, listAssets))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/public/shares/{token}/assets/{assetId}/thumbnail",
		Summary:     "Get public share asset thumbnail",
		Description: "Serve a thumbnail for an asset that belongs to this share.",
		Tags:        publicTags,
		Access:      httpapi.Read,
		Success:     "Thumbnail image file",
		Stream:      []string{"image/jpeg"},
		Problems:    []httpapi.Problem{shareLocked, notFound, shareClosed},
	}, stream(reads, thumbnail))
	registerWeb(api, reads, webVideo, "video", "Get public share asset web video",
		"Serve the web-optimized video for an asset that belongs to this share.", "Web-optimized video file", media.WebVideoType)
	registerWeb(api, reads, webAudio, "audio", "Get public share asset web audio",
		"Serve the web-optimized audio for an asset that belongs to this share.", "Web-optimized audio file", media.WebAudioType)
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/public/shares/{token}/assets/{assetId}/original",
		Summary:     "Get public share original file",
		Description: "Serve the original file for an asset that belongs to this share. Requires allow_download and include_originals to both be enabled.",
		Tags:        publicTags,
		Access:      httpapi.Read,
		Success:     "Original file content",
		Stream:      []string{"application/octet-stream"},
		Problems: []httpapi.Problem{
			shareLocked,
			{Status: nethttp.StatusForbidden, Description: "Original downloads are not enabled for this share"},
			notFound,
			shareClosed,
		},
	}, stream(reads, original))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/public/shares/{token}/assets/{assetId}/web-version",
		Summary: "Download public share asset web version",
		Description: "Serve the web version of an asset that belongs to this share as a download: a photo's large WebP, a video's web MP4, an audio's web MP3. " +
			"Requires allow_download; include_originals is not needed. An asset whose web version has not been produced answers 404: the original is never served in its place.",
		Tags:    publicTags,
		Access:  httpapi.Read,
		Success: "Web version file",
		Stream:  []string{"image/webp", media.WebVideoType, media.WebAudioType},
		Problems: []httpapi.Problem{
			shareLocked,
			{Status: nethttp.StatusForbidden, Description: "Downloads are not enabled for this share"},
			{Status: nethttp.StatusNotFound, Description: "Not found, or the asset has no web version yet"},
			shareClosed,
		},
	}, stream(reads, webVersion))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodPost,
		Path:    "/api/v1/public/shares/{token}/download",
		Summary: "Download public share",
		Description: "Serve the share's files (optionally scoped to a subset via asset_ids) as a zip archive. version picks what it holds: original (requires allow_download and include_originals) " +
			"or web (requires allow_download): each asset's web version, as the web-version operation serves it. An asset whose web version has not been produced is left out of the archive, " +
			"never replaced by its original. Without version the archive holds the originals when the share includes them and the web versions otherwise. No file to hold answers 404.",
		Tags:    publicTags,
		Access:  httpapi.Read,
		Success: "Zip archive",
		Stream:  []string{"application/zip"},
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Unknown version"},
			shareLocked,
			{Status: nethttp.StatusForbidden, Description: "Downloads, or original downloads, are not enabled for this share"},
			notFound,
			shareClosed,
		},
	}, stream(reads, download))
}

// registerWeb registers one web-media operation (legacy: public.go:223-295):
// h is its handler, kind is "video" or "audio".
func registerWeb(api *httpapi.API, reads Reads, h func(Reads, *httpapi.Call, *PublicShareWebMediaInput) error, kind, summary, description, success, mediaType string) {
	httpapi.Register[PublicShareWebMediaInput, huma.StreamResponse](api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/public/shares/{token}/assets/{assetId}/web-" + kind,
		Summary:     summary,
		Description: description,
		Tags:        publicTags,
		Access:      httpapi.Read,
		Success:     success,
		Stream:      []string{mediaType},
		Responses:   []httpapi.Response{{Status: nethttp.StatusTemporaryRedirect, Description: nethttp.StatusText(nethttp.StatusTemporaryRedirect)}},
		Problems:    []httpapi.Problem{shareLocked, notFound, shareClosed},
	}, stream(reads, h))
}

// read is a handler over the request's own read scope.
func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

// write is a handler of a Write operation.
func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// stream is a Read handler that writes its answer itself: a file, a redirect
// or an archive, whose headers and status no DTO carries.
func stream[I any](reads Reads, h func(Reads, *httpapi.Call, *I) error) func(*httpapi.Call, *I) (*huma.StreamResponse, error) {
	return func(c *httpapi.Call, in *I) (*huma.StreamResponse, error) {
		if err := h(reads, c, in); err != nil {
			return nil, err
		}
		// The handler wrote the answer; the stream adds nothing to it.
		return httpapi.Stream(func(nethttp.ResponseWriter, *nethttp.Request) {}), nil
	}
}

// ---- inputs and outputs (legacy: sharing.go:36-70, public.go:35-84) ----

// CreateShareLinkInput is a new share link.
type CreateShareLinkInput struct {
	Body CreateShareLinkRequestDTO
}

// CreateShareLinkOutput is the new link and its token. Its schema is shared with event-svc's Event share
// (migration/design/shared-schemas.tsv).
type CreateShareLinkOutput struct {
	Body dto.CreateShareLinkResponseDTO
}

// ListShareLinksOutput is the signed-in user's share links.
type ListShareLinksOutput struct {
	Body ListShareLinksResponseDTO
}

// ShareLinkInput names a share link. An ID that is not a UUID is not found.
type ShareLinkInput struct {
	ID string `path:"id" doc:"Share ID"`
}

// UpdateShareLinkInput is a change to a share link.
type UpdateShareLinkInput struct {
	ID   string `path:"id" doc:"Share ID"`
	Body UpdateShareLinkRequestDTO
}

// ShareLinkOutput is one share link.
type ShareLinkOutput struct {
	Body ShareLinkDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body dto.SuccessResponse
}

// PublicShareInput names a public share by its token.
type PublicShareInput struct {
	Token string `path:"token" doc:"Share token"`
}

// PublicShareOutput is a public share's metadata.
type PublicShareOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         PublicShareMetadataDTO
}

// UnlockPublicShareInput is a public share and the password given for it.
type UnlockPublicShareInput struct {
	Token string `path:"token" doc:"Share token"`
	Body  UnlockPublicShareRequestDTO
}

// UnlockPublicShareOutput is the token that opens the share.
type UnlockPublicShareOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         UnlockPublicShareResponseDTO
}

// ListPublicShareAssetsInput pages a public share. A missing body is the
// first page.
type ListPublicShareAssetsInput struct {
	Token string `path:"token" doc:"Share token"`
	Body  *PublicShareAssetListRequestDTO
}

// ListPublicShareAssetsOutput is one page of a public share.
type ListPublicShareAssetsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         PublicShareAssetListResponseDTO
}

// PublicShareThumbnailInput names a share asset's thumbnail.
type PublicShareThumbnailInput struct {
	Token   string `path:"token" doc:"Share token"`
	AssetID string `path:"assetId" doc:"Asset ID"`
	Size    string `query:"size" default:"medium" enum:"small,medium,large" doc:"Thumbnail size"`
}

// PublicShareWebMediaInput names a share asset's web media and the
// representation it is pinned to.
type PublicShareWebMediaInput struct {
	Token   string `path:"token" doc:"Share token"`
	AssetID string `path:"assetId" doc:"Asset ID"`
	Variant string `query:"variant" enum:"web,original" doc:"Pinned representation; omitted, the request redirects to the currently available one"`
}

// PublicShareAssetInput names a share asset.
type PublicShareAssetInput struct {
	Token   string `path:"token" doc:"Share token"`
	AssetID string `path:"assetId" doc:"Asset ID"`
}

// DownloadPublicShareInput optionally scopes a share's download.
type DownloadPublicShareInput struct {
	Token string `path:"token" doc:"Share token"`
	Body  *PublicShareDownloadRequestDTO
}

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/sharing/types.go) ----

// CreateShareLinkRequestDTO is the body of a create. asset_ids is required
// only when source_kind is "asset_snapshot"; for the other kinds source_ref
// names the source and the snapshot is resolved by the server.
type CreateShareLinkRequestDTO struct {
	Title            string   `json:"title" minLength:"1"`
	Description      *string  `json:"description,omitempty"`
	SourceKind       string   `json:"source_kind" enum:"asset_snapshot,album,person,utility_query,pin"`
	SourceRef        *string  `json:"source_ref,omitempty"`
	AssetIDs         []string `json:"asset_ids,omitempty"`
	ExpiresInDays    int      `json:"expires_in_days,omitempty" example:"30" minimum:"1" maximum:"365"`
	AllowDownload    bool     `json:"allow_download,omitempty"`
	IncludeOriginals bool     `json:"include_originals,omitempty"`
	Password         string   `json:"password,omitempty" minLength:"4" maxLength:"72" doc:"Asked of whoever opens the link; omitted for none. At most 72 bytes."`
}

// UpdateShareLinkRequestDTO is a patch of a link's settings. ExtendDays, when
// set, moves expires_at to max(now, expires_at) + N days.
type UpdateShareLinkRequestDTO struct {
	Title            *string `json:"title,omitempty"`
	Description      *string `json:"description,omitempty"`
	AllowDownload    *bool   `json:"allow_download,omitempty"`
	IncludeOriginals *bool   `json:"include_originals,omitempty"`
	ExtendDays       *int    `json:"extend_days,omitempty" example:"30" minimum:"1" maximum:"365"`
}

// ListShareLinksResponseDTO is the caller's links.
type ListShareLinksResponseDTO struct {
	Items httpapi.List[ShareLinkDTO] `json:"items"`
}

// UnlockPublicShareRequestDTO is the password a public share asks for.
type UnlockPublicShareRequestDTO struct {
	Password string `json:"password" maxLength:"72"`
}

// UnlockPublicShareResponseDTO is the token that stands for the share's own in
// every public operation until it expires.
type UnlockPublicShareResponseDTO struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PublicShareMetadataDTO is what a public share's viewer sees of it: never the
// owner's account, the source or an internal identifier.
type PublicShareMetadataDTO struct {
	Title            string    `json:"title"`
	OwnerName        string    `json:"owner_name,omitempty" doc:"The display name of whoever shared it; omitted when they set none"`
	Description      *string   `json:"description,omitempty"`
	AssetCount       int       `json:"asset_count"`
	AllowDownload    bool      `json:"allow_download"`
	IncludeOriginals bool      `json:"include_originals" doc:"Whether original downloads are available; the original operation and a download of originals require both this and allow_download. With allow_download alone, downloads hold web versions. A policy flag, not sensitive."`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
}

// PublicAssetDTO is the minimal Asset a public share's viewer sees: no owner,
// path, file name, hash or EXIF.
type PublicAssetDTO struct {
	AssetID   string     `json:"asset_id"`
	Type      string     `json:"type" enum:"PHOTO,VIDEO,AUDIO"`
	Width     *int32     `json:"width,omitempty"`
	Height    *int32     `json:"height,omitempty"`
	Duration  *float64   `json:"duration,omitempty"`
	TakenTime *time.Time `json:"taken_time,omitempty"`
}

// PublicShareAssetListRequestDTO is the pagination-only body of a public list.
type PublicShareAssetListRequestDTO struct {
	Limit  int `json:"limit,omitempty" example:"50" minimum:"1" maximum:"200"`
	Offset int `json:"offset,omitempty" example:"0" minimum:"0"`
}

// PublicShareAssetListResponseDTO is one page of a public share.
type PublicShareAssetListResponseDTO struct {
	Items  httpapi.List[PublicAssetDTO] `json:"items"`
	Total  int                          `json:"total"`
	Limit  int                          `json:"limit"`
	Offset int                          `json:"offset"`
}

// PublicShareDownloadRequestDTO scopes a download to a subset of the share; an
// empty or absent asset_ids downloads the whole share.
type PublicShareDownloadRequestDTO struct {
	AssetIDs []string `json:"asset_ids,omitempty"`
	Version  string   `json:"version,omitempty" enum:"original,web" doc:"What the archive holds: the originals or the web versions. Omitted: the originals when the share includes them, else the web versions."`
}

// ShareLinkDTO is a share link as its owner sees it. It never carries the hash
// of its token or its password.
type ShareLinkDTO struct {
	ShareID          string     `json:"share_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Token            string     `json:"token,omitempty" example:"7yQhF3z9k2mN8pXeR5tVwL1sJ4bC6dA0" doc:"The token of the link's address, while the link is active"`
	Title            string     `json:"title"`
	Description      *string    `json:"description,omitempty"`
	SourceKind       string     `json:"source_kind" enum:"asset_snapshot,album,person,utility_query,pin"`
	SourceRef        *string    `json:"source_ref,omitempty"`
	AssetCount       int        `json:"asset_count"`
	AllowDownload    bool       `json:"allow_download"`
	IncludeOriginals bool       `json:"include_originals"`
	Status           string     `json:"status" enum:"active,revoked"`
	ExpiresAt        time.Time  `json:"expires_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	LastViewedAt     *time.Time `json:"last_viewed_at,omitempty"`
	ViewCount        int64      `json:"view_count"`
	PasswordSet      bool       `json:"password_set" doc:"Whether the link asks for a password"`
}

func linkDTO(l share.Link) ShareLinkDTO {
	d := ShareLinkDTO{
		ShareID: l.ID.String(), Title: l.Title, Description: l.Description, SourceKind: l.SourceKind, SourceRef: l.SourceRef,
		AssetCount: int(l.AssetCount), AllowDownload: l.AllowDownload, IncludeOriginals: l.IncludeOriginals, Status: l.Status,
		ExpiresAt: l.ExpiresAt, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt, ViewCount: l.ViewCount,
		Token: l.Token, PasswordSet: l.PasswordHash != "",
	}
	if !l.RevokedAt.IsZero() {
		t := l.RevokedAt
		d.RevokedAt = &t
	}
	if !l.LastViewedAt.IsZero() {
		t := l.LastViewedAt
		d.LastViewedAt = &t
	}
	return d
}

// createdDTO is a new link as its owner sees it, with its token.
func createdDTO(l share.Link, token string) dto.CreateShareLinkResponseDTO {
	d := linkDTO(l)
	return dto.CreateShareLinkResponseDTO{
		Token: token, ShareID: d.ShareID, Title: d.Title, Description: d.Description, SourceKind: d.SourceKind,
		SourceRef: d.SourceRef, AssetCount: d.AssetCount, AllowDownload: d.AllowDownload, IncludeOriginals: d.IncludeOriginals,
		Status: d.Status, ExpiresAt: d.ExpiresAt, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt, RevokedAt: d.RevokedAt,
		LastViewedAt: d.LastViewedAt, ViewCount: d.ViewCount, PasswordSet: d.PasswordSet,
	}
}

func publicAsset(a assetstore.Asset) PublicAssetDTO {
	d := PublicAssetDTO{AssetID: a.ID.String(), Type: string(a.Type), Duration: a.Duration, TakenTime: a.TakenTime}
	if a.Width != nil {
		w := int32(*a.Width)
		d.Width = &w
	}
	if a.Height != nil {
		h := int32(*a.Height)
		d.Height = &h
	}
	return d
}

// ---------------------------------------------------------------------------
// The owner's routes. A link is always its owner's: the old server scoped every
// one of them to the concrete user, an administrator included.

func userOf(c *httpapi.Call) owner.UserID { return c.Principal.User }

func listLinks(reads Reads, c *httpapi.Call, _ *struct{}) (*ListShareLinksOutput, error) {
	links, err := reads.Links(c.Read.Reader, c.Deadline(wait.ReadSnapshot), userOf(c))
	if err != nil {
		return nil, err
	}
	out := ListShareLinksResponseDTO{Items: make(httpapi.List[ShareLinkDTO], 0, len(links))}
	for _, l := range links {
		out.Items = append(out.Items, linkDTO(l))
	}
	return &ListShareLinksOutput{Body: out}, nil
}

func getLink(reads Reads, c *httpapi.Call, in *ShareLinkInput) (*ShareLinkOutput, error) {
	l, err := reads.Link(c.Read.Reader, c.Deadline(wait.ReadSnapshot), userOf(c), in.ID)
	if err != nil {
		return nil, err
	}
	return &ShareLinkOutput{Body: linkDTO(l)}, nil
}

func createLink(svc Writes, c *httpapi.Call, in *CreateShareLinkInput) (*CreateShareLinkOutput, error) {
	body := in.Body
	// The sources resolve in the caller's scope: an administrator's reaches every
	// owner's Assets (legacy: httpx.OwnerScope), and the link is the caller's.
	l, token, err := svc.Create(c, userOf(c), c.Principal.Scope(), ops.NewShare{
		Title: body.Title, Description: body.Description, SourceKind: body.SourceKind, SourceRef: body.SourceRef,
		AssetIDs: body.AssetIDs, ExpiresInDays: body.ExpiresInDays, AllowDownload: body.AllowDownload,
		IncludeOriginals: body.IncludeOriginals, Password: body.Password,
	})
	if err != nil {
		return nil, err
	}
	return &CreateShareLinkOutput{Body: createdDTO(l, token)}, nil
}

func patchLink(svc Writes, c *httpapi.Call, in *UpdateShareLinkInput) (*ShareLinkOutput, error) {
	l, err := svc.Patch(c, userOf(c), in.ID, ops.Edit(in.Body))
	if err != nil {
		return nil, err
	}
	return &ShareLinkOutput{Body: linkDTO(l)}, nil
}

func revokeLink(svc Writes, c *httpapi.Call, in *ShareLinkInput) (*ShareLinkOutput, error) {
	l, err := svc.Revoke(c, userOf(c), in.ID)
	if err != nil {
		return nil, err
	}
	return &ShareLinkOutput{Body: linkDTO(l)}, nil
}

func deleteLink(svc Writes, c *httpapi.Call, in *ShareLinkInput) (*SuccessOutput, error) {
	if err := svc.Delete(c, userOf(c), in.ID); err != nil {
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Share link deleted"}}, nil
}

// ---------------------------------------------------------------------------
// The public routes.

// noStore keeps a token-gated response out of every cache.
const noStore = "private, max-age=0, no-store"

func metadata(svc Writes, c *httpapi.Call, in *PublicShareInput) (*PublicShareOutput, error) {
	l, err := svc.Metadata(c, in.Token)
	if err != nil {
		return nil, err
	}
	return &PublicShareOutput{CacheControl: noStore, Body: PublicShareMetadataDTO{
		Title: l.Title, OwnerName: l.Sharer, Description: l.Description, AssetCount: int(l.AssetCount), AllowDownload: l.AllowDownload,
		IncludeOriginals: l.IncludeOriginals, ExpiresAt: l.ExpiresAt, CreatedAt: l.CreatedAt,
	}}, nil
}

func unlock(svc Writes, c *httpapi.Call, in *UnlockPublicShareInput) (*UnlockPublicShareOutput, error) {
	token, until, err := svc.Unlock(c, c.Origin.ClientIP, in.Token, in.Body.Password)
	if err != nil {
		return nil, err
	}
	return &UnlockPublicShareOutput{CacheControl: noStore, Body: UnlockPublicShareResponseDTO{Token: token, ExpiresAt: until}}, nil
}

func listAssets(reads Reads, c *httpapi.Call, in *ListPublicShareAssetsInput) (*ListPublicShareAssetsOutput, error) {
	var req PublicShareAssetListRequestDTO
	if in.Body != nil {
		req = *in.Body
	}
	page, err := reads.Page(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.Token, req.Limit, req.Offset)
	if err != nil {
		return nil, err
	}
	out := PublicShareAssetListResponseDTO{Items: make(httpapi.List[PublicAssetDTO], 0, len(page.Assets)),
		Total: int(page.Total), Limit: page.Limit, Offset: page.Offset}
	for _, a := range page.Assets {
		out.Items = append(out.Items, publicAsset(a))
	}
	return &ListPublicShareAssetsOutput{CacheControl: noStore, Body: out}, nil
}

func thumbnail(reads Reads, c *httpapi.Call, in *PublicShareThumbnailInput) error {
	st, err := reads.Thumbnail(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.Token, in.AssetID, pipeline.ThumbnailSize(in.Size))
	if err != nil {
		return err
	}
	return ops.Serve(c.Read.Reads, c.W, c.R, st)
}

// webVideo and webAudio are the handlers of the two web-media operations: web
// with the kind of the route.
func webVideo(reads Reads, c *httpapi.Call, in *PublicShareWebMediaInput) error {
	return web(reads, c, in, ops.WebVideo)
}

func webAudio(reads Reads, c *httpapi.Call, in *PublicShareWebMediaInput) error {
	return web(reads, c, in, ops.WebAudio)
}

// web is the one function of the two web-media operations: without a variant a
// 307 to the pinned URL, with one the file.
func web(reads Reads, c *httpapi.Call, in *PublicShareWebMediaInput, kind ops.WebKind) error {
	variant, ok := media.ParseVariant(in.Variant)
	if !ok {
		return httpapi.BadRequest(errVariant)
	}
	w, err := reads.Web(c.Read.Reader, c.Read.Reads, c.Deadline(wait.ReadSnapshot), in.Token, in.AssetID, kind, variant)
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

func original(reads Reads, c *httpapi.Call, in *PublicShareAssetInput) error {
	st, err := reads.Original(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.Token, in.AssetID)
	if err != nil {
		return err
	}
	return ops.Serve(c.Read.Reads, c.W, c.R, st)
}

func webVersion(reads Reads, c *httpapi.Call, in *PublicShareAssetInput) error {
	st, err := reads.WebVersion(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.Token, in.AssetID)
	if err != nil {
		return err
	}
	return ops.Serve(c.Read.Reads, c.W, c.R, st)
}

// download checks every target before the first byte of the archive (legacy:
// public.go:341-386): the grant under one ReadSnapshot, then one ArchiveEntry
// per target, each with a ReadSnapshot of its own made when its step starts,
// and no deadline over the loop but the request's end (DESIGN 6.5, 9.5,
// amendment 531). A target that cannot be read or opened is left out; none
// left is 404. The archive is then written as it is built, and a failure ends
// it where it is.
func download(reads Reads, c *httpapi.Call, in *DownloadPublicShareInput) error {
	var subset []string
	var version string
	if in.Body != nil {
		subset, version = in.Body.AssetIDs, in.Body.Version
	}
	d, err := reads.ArchiveTargets(c.Read.Reader, c.Deadline(wait.ReadSnapshot), in.Token, subset, version)
	if err != nil {
		return err
	}
	entries := make([]ops.Entry, 0, len(d.Targets))
	for _, aid := range d.Targets {
		if e, ok := reads.ArchiveEntry(c.Read.Reader, c.Read.Reads, c.Deadline(wait.ReadSnapshot), d, aid); ok {
			entries = append(entries, e)
		}
	}
	if err := ops.ArchiveReady(entries); err != nil {
		return err
	}
	h := c.W.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+ops.ArchiveName(reads.Now())+`"`)
	c.W.WriteHeader(nethttp.StatusOK)
	// The response has begun: a failure ends the archive where it is and is
	// logged, so the handler has nothing to return.
	reads.WriteArchive(c.Read.Reads, c.W, entries)
	return nil
}
