// Package http is the HTTP edge of the album unit: the ten operations of albums,
// the two of an Asset's albums, and the administrator's user list that counts
// albums (amendment 456), registered through huma as the old server registered
// them (DESIGN 9.1, amendment 483; legacy: server/internal/api/assets/albums.go,
// assets.go, types.go, server/internal/api/auth/users.go). huma has already
// checked the parameters, the body and the gates of gates.tsv; a handler maps
// what it is given to the operations of internal/album/ops and the answers to
// the contract's DTOs.
package http

import (
	"encoding/json"
	nethttp "net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/album/ops"
	"lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// Reads is what the Read operations ask. Its production value is
// *ops.Service, one of the counted sites of DESIGN 9.3 (U21): it holds the
// foreground writer and the settings and inference interfaces, but its reads
// are on the request's own reader, until the check `read-handlers` converts
// the nine together.
type Reads interface {
	List(r *catalog.Reader, dl wait.Deadline, who asset.Caller, repository id.ID, limit, offset int64) (store.Page, error)
	Get(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid album.ID, repositoryID string) (album.Summary, error)
	Assets(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid album.ID, repository id.ID) ([]store.Member, error)
	AssetAlbums(r *catalog.Reader, dl wait.Deadline, who asset.Caller, sc owner.Scope, a id.ID) ([]album.Membership, error)
	ListUsers(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) (store.UserListing, error)
}

// Writes is what the Write operations ask: the commands of albums and their
// members, and the BioCLIP rebuild.
type Writes interface {
	Create(dl wait.Deadline, who asset.Caller, n ops.NewAlbum) (album.Summary, error)
	Update(dl wait.Deadline, who asset.Caller, aid album.ID, e ops.Edit) (album.Summary, error)
	Delete(dl wait.Deadline, who asset.Caller, aid album.ID) error
	AddAsset(dl wait.Deadline, who asset.Caller, aid album.ID, a id.ID, position *int64) error
	AddToAlbum(dl wait.Deadline, who asset.Caller, a id.ID, aid album.ID) error
	RemoveAsset(dl wait.Deadline, who asset.Caller, aid album.ID, a id.ID) error
	MoveAsset(dl wait.Deadline, who asset.Caller, aid album.ID, a id.ID, position int64) error
	Rebuild(dl wait.Deadline, who asset.Caller, aid album.ID) (int, error)
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

var (
	albumsTags = []string{"albums"}
	assetsTags = []string{"assets"}
	usersTags  = []string{"users"}
)

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register adds the thirteen operations to api, in the old registration order
// (legacy: api/assets/albums.go:88-443, assets.go:307-389, api/auth/users.go:136-160).
// The gates are gates.tsv's.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/albums",
		Summary:     "Create a new album",
		Description: "Create a new album for the authenticated user",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "Album created successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Failed to create album"),
		},
	}, write(writes, createAlbum))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/albums",
		Summary:     "List albums",
		Description: "Retrieve a paginated list of albums for the authenticated user",
		Tags:        albumsTags,
		Access:      httpapi.Read,
		Success:     "Albums retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid parameters"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Failed to retrieve albums"),
		},
	}, read(reads, listAlbums))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Get album by ID",
		Description: "Retrieve a specific album by its ID",
		Tags:        albumsTags,
		Access:      httpapi.Read,
		Success:     "Album retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID"),
			documented(nethttp.StatusNotFound, "Album not found"),
		},
	}, read(reads, getAlbum))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Update album",
		Description: "Update an existing album's information",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "Album updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID or request data"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusNotFound, "Album not found"),
			documented(nethttp.StatusInternalServerError, "Failed to update album"),
		},
	}, write(writes, updateAlbum))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Delete album",
		Description: "Delete an album by its ID",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "Album deleted successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusNotFound, "Album not found"),
			documented(nethttp.StatusInternalServerError, "Failed to delete album"),
		},
	}, write(writes, deleteAlbum))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/albums/{id}/assets",
		Summary:     "Get assets in album",
		Description: "Retrieve all assets in a specific album",
		Tags:        albumsTags,
		Access:      httpapi.Read,
		Success:     "Assets retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID"),
			documented(nethttp.StatusNotFound, "Album not found"),
			documented(nethttp.StatusInternalServerError, "Failed to retrieve album assets"),
		},
	}, read(reads, albumAssets))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/albums/{id}/bioclip/rebuild",
		Summary:     "Queue BioCLIP for a bio album",
		Description: "Queue BioCLIP processing for photo assets in a bio album that do not yet have species predictions.",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "BioCLIP jobs queued successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album or album type"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusNotFound, "Album not found"),
			documented(nethttp.StatusServiceUnavailable, "BioCLIP unavailable"),
		},
	}, write(writes, rebuild))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/albums/{id}/assets/{assetId}",
		Summary:     "Add asset to album",
		Description: "Add an asset to a specific album",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "Asset added to album successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID or asset ID"),
			documented(nethttp.StatusNotFound, "Album not found"),
			documented(nethttp.StatusInternalServerError, "Failed to add asset to album"),
		},
	}, write(writes, addAsset))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/albums/{id}/assets/{assetId}",
		Summary:     "Remove asset from album",
		Description: "Remove an asset from a specific album",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "Asset removed from album successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID or asset ID"),
			documented(nethttp.StatusInternalServerError, "Failed to remove asset from album"),
		},
	}, write(writes, removeAsset))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/albums/{id}/assets/{assetId}/position",
		Summary:     "Update asset position in album",
		Description: "Update the position of an asset within a specific album",
		Tags:        albumsTags,
		Access:      httpapi.Write,
		Success:     "Asset position updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid album ID or asset ID"),
			documented(nethttp.StatusInternalServerError, "Failed to update asset position"),
		},
	}, write(writes, moveAsset))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/{id}/albums/{albumId}",
		Summary:     "Add asset to album",
		Description: "Associate an asset with a specific album by asset ID and album ID.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Asset added to album successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID or album ID"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, addToAlbum))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/albums",
		Summary:     "Get albums containing asset",
		Description: "Retrieve all albums that contain a specific asset",
		Tags:        albumsTags,
		Access:      httpapi.Read,
		Success:     "Albums retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID"),
			documented(nethttp.StatusInternalServerError, "Failed to retrieve asset albums"),
		},
	}, read(reads, assetAlbums))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/users",
		Summary:     "List users",
		Description: "List users with ownership statistics for administrator management views.",
		Tags:        usersTags,
		Access:      httpapi.Read,
		Success:     "Users retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, listUsers))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- inputs and outputs (legacy: api/assets/albums.go:20-86, assets.go:60-120,
// 948-951, api/auth/users.go:37-47) ----

// AlbumInput names an album.
type AlbumInput struct {
	ID int32 `path:"id" doc:"Album ID"`
}

// RepositoryScope optionally scopes a read to one repository.
type RepositoryScope struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

// ScopedAlbumInput names an album and optionally scopes its Assets to one
// repository.
type ScopedAlbumInput struct {
	AlbumInput
	RepositoryScope
}

// ListAlbumsInput pages the caller's albums. A limit below 1 is the default
// 20 and one above 100 is 100; a negative offset is 0.
type ListAlbumsInput struct {
	Limit  int `query:"limit" default:"20" doc:"Maximum number of results (max 100)"`
	Offset int `query:"offset" default:"0" doc:"Number of results to skip for pagination"`
	RepositoryScope
}

// CreateAlbumInput describes a new album.
type CreateAlbumInput struct {
	Body CreateAlbumRequestDTO
}

// UpdateAlbumInput changes an album.
type UpdateAlbumInput struct {
	AlbumInput
	Body UpdateAlbumRequestDTO
}

// AlbumAssetInput names an album and an Asset.
type AlbumAssetInput struct {
	AlbumInput
	AssetID string `path:"assetId" format:"uuid" doc:"Asset ID (UUID format)"`
}

// AddAssetToAlbumInput places an Asset in an album; an absent body places
// it at 0.
type AddAssetToAlbumInput struct {
	AlbumAssetInput
	Body *AddAssetToAlbumRequestDTO
}

// UpdateAssetPositionInput moves an Asset within an album.
type UpdateAssetPositionInput struct {
	AlbumAssetInput
	Body UpdateAssetPositionRequestDTO
}

// AssetInput names an Asset.
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// AssetAlbumInput names an Asset and an album.
type AssetAlbumInput struct {
	AssetInput
	AlbumID int32 `path:"albumId" doc:"Album ID" example:"123"`
}

// ListUsersInput is one page of users. Values out of range are clamped, as
// the page always was.
type ListUsersInput struct {
	Limit  int `query:"limit" default:"20" doc:"Maximum number of results"`
	Offset int `query:"offset" default:"0" doc:"Number of results to skip"`
}

// AlbumOutput is an album with its count and cover.
type AlbumOutput struct {
	Body GetAlbumResponseDTO
}

// ListAlbumsOutput is one page of albums.
type ListAlbumsOutput struct {
	Body ListAlbumsResponseDTO
}

// AlbumAssetsOutput is the Assets of an album.
type AlbumAssetsOutput struct {
	Body AlbumAssetsResponseDTO
}

// RebuildAlbumBioClipOutput reports the queued BioCLIP jobs.
type RebuildAlbumBioClipOutput struct {
	Body RebuildAlbumBioClipResponseDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body dto.SuccessResponse
}

// MessageOutput is a plain message.
type MessageOutput struct {
	Body dto.MessageResponseDTO
}

// AssetAlbumsOutput is the albums an Asset belongs to.
type AssetAlbumsOutput struct {
	Body AssetAlbumsResponseDTO
}

// ListUsersOutput is one page of users.
type ListUsersOutput struct {
	Body ListUsersResponseDTO
}

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/assets/types.go:255-351, api/auth/types.go:48-59, users_types.go:33-44) ----

// CreateAlbumRequestDTO describes a new album. An empty cover_asset_id is no
// cover; album_type is default or bio.
type CreateAlbumRequestDTO struct {
	AlbumName    string  `json:"album_name" minLength:"1"`
	Description  *string `json:"description" required:"false"`
	CoverAssetID *string `json:"cover_asset_id" required:"false"`
	AlbumType    *string `json:"album_type,omitempty" doc:"default or bio"`
}

// UpdateAlbumRequestDTO changes an album; an absent field keeps its value.
type UpdateAlbumRequestDTO struct {
	AlbumName    *string `json:"album_name" required:"false"`
	Description  *string `json:"description" required:"false"`
	CoverAssetID *string `json:"cover_asset_id" required:"false"`
	AlbumType    *string `json:"album_type,omitempty" doc:"default or bio"`
}

// AlbumDTO is an album.
type AlbumDTO struct {
	AlbumID      int32     `json:"album_id"`
	UserID       int32     `json:"user_id"`
	AlbumName    string    `json:"album_name"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Description  *string   `json:"description"`
	CoverAssetID *string   `json:"cover_asset_id"`
	AlbumType    string    `json:"album_type"`
}

// GetAlbumResponseDTO is an album with its asset count and the Asset its
// cover shows.
type GetAlbumResponseDTO struct {
	AlbumDTO
	AssetCount          int64   `json:"asset_count"`
	DisplayCoverAssetID *string `json:"display_cover_asset_id,omitempty"`
}

// ListAlbumsResponseDTO is one page of the caller's albums.
type ListAlbumsResponseDTO struct {
	Albums httpapi.List[GetAlbumResponseDTO] `json:"albums"`
	Total  int                               `json:"total"`
	Limit  int                               `json:"limit"`
	Offset int                               `json:"offset"`
}

// AlbumAssetDTO is an Asset of an album, with its place in it.
type AlbumAssetDTO struct {
	dto.AssetDTO
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// TransformSchema documents specific_metadata as AssetDTO does (legacy:
// api/assets/types.go:307-311).
func (a AlbumAssetDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	return a.AssetDTO.TransformSchema(r, s)
}

// AlbumAssetsResponseDTO is the Assets of an album.
type AlbumAssetsResponseDTO struct {
	AlbumID int64                       `json:"album_id"`
	Assets  httpapi.List[AlbumAssetDTO] `json:"assets"`
	Count   int                         `json:"count"`
}

// AssetAlbumDTO is an album an Asset belongs to, with the Asset's place in
// it.
type AssetAlbumDTO struct {
	GetAlbumResponseDTO
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// AssetAlbumsResponseDTO is the albums an Asset belongs to.
type AssetAlbumsResponseDTO struct {
	AssetID string                      `json:"asset_id"`
	Albums  httpapi.List[AssetAlbumDTO] `json:"albums"`
	Count   int                         `json:"count"`
}

// AddAssetToAlbumRequestDTO places an Asset in an album; no position is 0.
type AddAssetToAlbumRequestDTO struct {
	Position *int32 `json:"position" required:"false"`
}

// UpdateAssetPositionRequestDTO moves an Asset within an album.
type UpdateAssetPositionRequestDTO struct {
	Position int32 `json:"position"`
}

// RebuildAlbumBioClipResponseDTO reports the BioCLIP jobs a rebuild queued.
type RebuildAlbumBioClipResponseDTO struct {
	Status       string `json:"status" example:"queued"`
	Message      string `json:"message" example:"BioCLIP processing queued successfully"`
	QueuedAssets int    `json:"queued_assets" example:"12"`
}

// UserDTO is the user part of a ManagedUserDTO, the old UserDTO embedded as
// the old ManagedUserDTO embedded it, so huma flattens it after the counts as
// it did. It is never a schema of its own here: the contract's UserDTO is
// auth-svc's.
type UserDTO struct {
	UserID        int                  `json:"user_id"`
	Username      string               `json:"username"`
	DisplayName   string               `json:"display_name"`
	AvatarAssetID *string              `json:"avatar_asset_id,omitempty"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	IsActive      bool                 `json:"is_active"`
	LastLogin     *time.Time           `json:"last_login,omitempty"`
	Role          string               `json:"role"`
	Permissions   httpapi.List[string] `json:"permissions"`
}

// ManagedUserDTO is a user as the administrator's list shows it.
type ManagedUserDTO struct {
	UserDTO
	AssetCount int64 `json:"asset_count"`
	AlbumCount int64 `json:"album_count"`
}

// ListUsersResponseDTO is one page of the administrator's user list.
type ListUsersResponseDTO struct {
	Users  httpapi.List[ManagedUserDTO] `json:"users"`
	Total  int                          `json:"total"`
	Limit  int                          `json:"limit"`
	Offset int                          `json:"offset"`
}

// ---- the handlers ----

func callerOf(c *httpapi.Call) asset.Caller {
	if c.Principal == nil {
		return asset.Caller{}
	}
	return asset.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// albumID is a path's album id. huma has read it as an integer; an id no album
// has is the operations' 404, as the old server's (scenario
// albums-validation-refusals).
func albumID(v int32) album.ID { return album.ID(v) }

// assetParam is a path's Asset id; huma has checked its format, and a value
// that still does not parse is a bad request (legacy: parseAsset,
// api/assets/assets.go:837-843).
func assetParam(raw string) (id.ID, error) {
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

// repository is the optional repository_id of a list or a read: absent or
// blank is none, a value that is not a UUID a bad request (legacy:
// RepositoryScope.repository, api/assets/assets.go:953-963).
func (s RepositoryScope) repository() (id.ID, error) {
	v, err := album.ParseRepository(s.RepositoryID)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

func optID(v id.ID) *string {
	if v.IsZero() {
		return nil
	}
	s := v.String()
	return &s
}

func albumDTO(a album.Album) AlbumDTO {
	return AlbumDTO{
		AlbumID: int32(a.ID), UserID: int32(a.Owner), AlbumName: a.Name, CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(),
		Description: a.Description, CoverAssetID: optID(a.Cover), AlbumType: string(a.Type),
	}
}

func summaryDTO(s album.Summary) GetAlbumResponseDTO {
	return GetAlbumResponseDTO{AlbumDTO: albumDTO(s.Album), AssetCount: s.AssetCount, DisplayCoverAssetID: optID(s.DisplayCover)}
}

// listAlbums is GET /api/v1/albums (legacy: albums.go:113-151): the page is
// clamped, then the Repository parsed.
func listAlbums(reads Reads, c *httpapi.Call, in *ListAlbumsInput) (*ListAlbumsOutput, error) {
	limit, offset := album.ClampPage(int64(in.Limit), int64(in.Offset))
	repository, err := in.repository()
	if err != nil {
		return nil, err
	}
	page, err := reads.List(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), repository, limit, offset)
	if err != nil {
		return nil, err
	}
	out := ListAlbumsResponseDTO{Albums: make(httpapi.List[GetAlbumResponseDTO], 0, len(page.Albums)), Total: int(page.Total), Limit: int(limit), Offset: int(offset)}
	for _, a := range page.Albums {
		out.Albums = append(out.Albums, summaryDTO(a))
	}
	return &ListAlbumsOutput{Body: out}, nil
}

// createAlbum is POST /api/v1/albums (legacy: albums.go:90-111).
func createAlbum(writes Writes, c *httpapi.Call, in *CreateAlbumInput) (*AlbumOutput, error) {
	body := in.Body
	s, err := writes.Create(c.Deadline(wait.WriteForeground), callerOf(c), ops.NewAlbum{
		Name: body.AlbumName, Description: body.Description, Type: body.AlbumType, Cover: body.CoverAssetID,
	})
	if err != nil {
		return nil, err
	}
	return &AlbumOutput{Body: summaryDTO(s)}, nil
}

// getAlbum is GET /api/v1/albums/{id} (legacy: albums.go:153-201): the
// Repository is parsed after the album is read, so the operations take its
// text.
func getAlbum(reads Reads, c *httpapi.Call, in *ScopedAlbumInput) (*AlbumOutput, error) {
	s, err := reads.Get(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), albumID(in.ID), in.RepositoryID)
	if err != nil {
		return nil, err
	}
	return &AlbumOutput{Body: summaryDTO(s)}, nil
}

// updateAlbum is PUT /api/v1/albums/{id} (legacy: albums.go:203-245).
func updateAlbum(writes Writes, c *httpapi.Call, in *UpdateAlbumInput) (*AlbumOutput, error) {
	body := in.Body
	s, err := writes.Update(c.Deadline(wait.WriteForeground), callerOf(c), albumID(in.ID), ops.Edit{
		Name: body.AlbumName, Description: body.Description, Type: body.AlbumType, Cover: body.CoverAssetID,
	})
	if err != nil {
		return nil, err
	}
	return &AlbumOutput{Body: summaryDTO(s)}, nil
}

// deleteAlbum is DELETE /api/v1/albums/{id} (legacy: albums.go:247-272).
func deleteAlbum(writes Writes, c *httpapi.Call, in *AlbumInput) (*SuccessOutput, error) {
	if err := writes.Delete(c.Deadline(wait.WriteForeground), callerOf(c), albumID(in.ID)); err != nil {
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Album deleted successfully"}}, nil
}

// albumAssets is GET /api/v1/albums/{id}/assets (legacy: albums.go:274-304):
// the Repository is parsed before the album is read.
func albumAssets(reads Reads, c *httpapi.Call, in *ScopedAlbumInput) (*AlbumAssetsOutput, error) {
	repository, err := in.repository()
	if err != nil {
		return nil, err
	}
	aid := albumID(in.ID)
	members, err := reads.Assets(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), aid, repository)
	if err != nil {
		return nil, err
	}
	out := AlbumAssetsResponseDTO{AlbumID: int64(aid), Assets: make(httpapi.List[AlbumAssetDTO], 0, len(members)), Count: len(members)}
	for _, m := range members {
		out.Assets = append(out.Assets, albumAssetDTO(m))
	}
	return &AlbumAssetsOutput{Body: out}, nil
}

// rebuild is POST /api/v1/albums/{id}/bioclip/rebuild (legacy: albums.go:306-341).
func rebuild(writes Writes, c *httpapi.Call, in *AlbumInput) (*RebuildAlbumBioClipOutput, error) {
	n, err := writes.Rebuild(c.Deadline(wait.WriteForeground), callerOf(c), albumID(in.ID))
	if err != nil {
		return nil, err
	}
	return &RebuildAlbumBioClipOutput{Body: RebuildAlbumBioClipResponseDTO{
		Status: "queued", Message: "BioCLIP processing queued successfully", QueuedAssets: n,
	}}, nil
}

// addAsset is POST /api/v1/albums/{id}/assets/{assetId} (legacy:
// albums.go:343-389); no body or no position is 0.
func addAsset(writes Writes, c *httpapi.Call, in *AddAssetToAlbumInput) (*SuccessOutput, error) {
	a, err := assetParam(in.AssetID)
	if err != nil {
		return nil, err
	}
	var position *int64
	if in.Body != nil && in.Body.Position != nil {
		p := int64(*in.Body.Position)
		position = &p
	}
	if err := writes.AddAsset(c.Deadline(wait.WriteForeground), callerOf(c), albumID(in.ID), a, position); err != nil {
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Asset added to album successfully"}}, nil
}

// removeAsset is DELETE /api/v1/albums/{id}/assets/{assetId} (legacy:
// albums.go:391-416).
func removeAsset(writes Writes, c *httpapi.Call, in *AlbumAssetInput) (*SuccessOutput, error) {
	a, err := assetParam(in.AssetID)
	if err != nil {
		return nil, err
	}
	if err := writes.RemoveAsset(c.Deadline(wait.WriteForeground), callerOf(c), albumID(in.ID), a); err != nil {
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Asset removed from album successfully"}}, nil
}

// moveAsset is PUT /api/v1/albums/{id}/assets/{assetId}/position (legacy:
// albums.go:418-442).
func moveAsset(writes Writes, c *httpapi.Call, in *UpdateAssetPositionInput) (*SuccessOutput, error) {
	a, err := assetParam(in.AssetID)
	if err != nil {
		return nil, err
	}
	if err := writes.MoveAsset(c.Deadline(wait.WriteForeground), callerOf(c), albumID(in.ID), a, int64(in.Body.Position)); err != nil {
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Asset position updated successfully"}}, nil
}

// addToAlbum is POST /api/v1/assets/{id}/albums/{albumId} (legacy:
// assets.go:307-342).
func addToAlbum(writes Writes, c *httpapi.Call, in *AssetAlbumInput) (*MessageOutput, error) {
	a, err := assetParam(in.ID)
	if err != nil {
		return nil, err
	}
	if err := writes.AddToAlbum(c.Deadline(wait.WriteForeground), callerOf(c), a, albumID(in.AlbumID)); err != nil {
		return nil, err
	}
	return &MessageOutput{Body: dto.MessageResponseDTO{Message: "Asset added to album successfully"}}, nil
}

// assetAlbums is GET /api/v1/assets/{id}/albums (legacy: assets.go:344-388):
// each album with asset_count 0 and no display cover, as the old route
// answered.
func assetAlbums(reads Reads, c *httpapi.Call, in *AssetInput) (*AssetAlbumsOutput, error) {
	a, err := assetParam(in.ID)
	if err != nil {
		return nil, err
	}
	ms, err := reads.AssetAlbums(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), c.Read.Scope, a)
	if err != nil {
		return nil, err
	}
	out := AssetAlbumsResponseDTO{AssetID: a.String(), Albums: make(httpapi.List[AssetAlbumDTO], 0, len(ms)), Count: len(ms)}
	for _, m := range ms {
		pos := int32(m.Position)
		d := AssetAlbumDTO{GetAlbumResponseDTO: GetAlbumResponseDTO{AlbumDTO: albumDTO(m.Album)}, Position: &pos}
		if !m.AddedTime.IsZero() {
			t := m.AddedTime.UTC()
			d.AddedTime = &t
		}
		out.Albums = append(out.Albums, d)
	}
	return &AssetAlbumsOutput{Body: out}, nil
}

// listUsers is GET /api/v1/users, the administrator's: the page is clamped as
// the old route clamped it (a limit below 1 is 20, one above 100 is 100, a
// negative offset is 0; legacy: api/auth/users.go:148-159) and read in the
// caller's scope, which for an administrator is everyone's.
func listUsers(reads Reads, c *httpapi.Call, in *ListUsersInput) (*ListUsersOutput, error) {
	limit, offset := album.ClampPage(int64(in.Limit), int64(in.Offset))
	l, err := reads.ListUsers(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, int(limit), int(offset))
	if err != nil {
		return nil, err
	}
	out := ListUsersResponseDTO{Users: make(httpapi.List[ManagedUserDTO], 0, len(l.Users)), Total: int(l.Total), Limit: int(limit), Offset: int(offset)}
	for _, u := range l.Users {
		out.Users = append(out.Users, managedUserDTO(u))
	}
	return &ListUsersOutput{Body: out}, nil
}

// managedUserDTO is the old ToUserDTO with the counts (legacy:
// api/auth/users_types.go:46-80): a blank display name shows the username.
func managedUserDTO(s store.UserStats) ManagedUserDTO {
	u := s.View.User
	role := auth.NormalizeRole(string(u.Role))
	d := ManagedUserDTO{
		UserDTO: UserDTO{
			UserID: int(u.ID), Username: u.Username, DisplayName: u.ShownName(),
			CreatedAt: u.CreatedAt.UTC(), UpdatedAt: u.UpdatedAt.UTC(), IsActive: u.IsActive,
			Role: string(role), Permissions: auth.PermissionsForRole(role),
		},
		AssetCount: s.AssetCount, AlbumCount: s.AlbumCount,
	}
	if !u.LastLogin.IsZero() {
		t := u.LastLogin.UTC()
		d.LastLogin = &t
	}
	if s.View.Avatar != "" {
		a := s.View.Avatar
		d.AvatarAssetID = &a
	}
	return d
}

// albumAssetDTO is the old ToAssetDTO of the Asset (legacy:
// api/assetquery/types.go:106-154) with its place in the album: the file size,
// the hash, the predictions and the stack are left out, as the old ToAssetDTO
// left them (only the detail view of unit browse sets them).
func albumAssetDTO(m store.Member) AlbumAssetDTO {
	a := m.Asset
	ownerID := int32(a.Owner)
	d := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.ContentID.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, Duration: a.Duration,
		UploadTime: a.UploadTime.UTC(), GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude,
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: statusState(a.Status)},
	}
	d.Width, d.Height = narrow32(a.Width), narrow32(a.Height)
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		d.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		d.CaptureOffsetMinutes = &v
	}
	if a.Rating != nil {
		v := int32(*a.Rating)
		d.Rating = &v
	}
	liked := a.Liked
	d.Liked = &liked
	if a.SpecificMetadata != "" {
		d.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	pos := int32(m.Position)
	out := AlbumAssetDTO{AssetDTO: d, Position: &pos}
	if !m.AddedTime.IsZero() {
		t := m.AddedTime.UTC()
		out.AddedTime = &t
	}
	return out
}

func narrow32(v *int64) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

// The three states of an Asset's processing as the product shows it (legacy:
// assetquery.ToAssetStatusDTO).
const (
	stateProcessing = "processing"
	stateCompleted  = "completed"
	stateFailed     = "failed"
)

// statusState reads the catalog's status column: any value it cannot read as
// one of the three states counts as processing, so a tile keeps waiting rather
// than showing a failure the catalog never recorded.
func statusState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return stateProcessing
	}
	switch stored.State {
	case stateCompleted, stateFailed, stateProcessing:
		return stored.State
	}
	return stateProcessing
}
