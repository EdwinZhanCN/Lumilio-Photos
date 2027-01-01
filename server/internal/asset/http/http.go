// Package http is the HTTP edge of the asset service unit: the twelve
// per-Asset operations of the detail, the raw metadata, the user's facts
// (rating, like, description), the type-specific document, the tags and the
// reprocess request, registered through huma as the old server registered them
// (DESIGN 9.1, amendment 483; legacy: server/internal/api/assets/assets.go,
// types.go). huma has already checked the gates of gates.tsv (Initialized with
// OptionalUser) and the parameters and the JSON bodies against the contract,
// but for the two bodies skip-validate-body.tsv lists (the metadata PUT and the
// reprocess), which are read as the old server read them; a handler maps what
// it is given to the operations of internal/asset/ops and the answers to the
// contract's DTOs.
package http

import (
	"encoding/json"
	nethttp "net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	"lumilio.dev/server/internal/asset/ops"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
)

// Reads is what the Read operations ask of the unit: every read is on the
// reader of the request's own read scope. It holds no writer (DESIGN 9.3).
type Reads interface {
	Detail(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (compose.Read, error)
	Exif(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (map[string]any, error)
	Tags(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) ([]assetstore.TagOn, error)
	Vocabulary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, limit int) ([]assetstore.Tag, error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	UpdateSpecific(dl wait.Deadline, who asset.Caller, aid id.ID, raw json.RawMessage) error
	Rate(dl wait.Deadline, who asset.Caller, aid id.ID, rating int64) error
	Like(dl wait.Deadline, who asset.Caller, aid id.ID, liked bool) error
	RateAndLike(dl wait.Deadline, who asset.Caller, aid id.ID, rating int64, liked bool) error
	Describe(dl wait.Deadline, who asset.Caller, aid id.ID, description string) error
	AddTag(dl wait.Deadline, who asset.Caller, aid id.ID, name string) (assetstore.Tag, error)
	RemoveTag(dl wait.Deadline, who asset.Caller, aid id.ID, tagID int64) error
	Reprocess(dl wait.Deadline, who asset.Caller, aid id.ID, tasks []string, full bool) (ops.Reprocessed, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var assetsTags = []string{"assets"}

// documented is one documented error response (legacy: assets.go:200-202).
func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register adds the twelve operations to api, in the old registration order:
// the tag operations, then the Asset's detail, raw metadata and document, its
// facts, and the reprocess (legacy: assets.go:186-197, 204-438, 556-622,
// 624-735). The gates are gates.tsv's (Initialized with OptionalUser, the old
// assetGuards); the four GETs are Read operations, the rest change the catalog.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	registerTags(api, reads, writes)
	registerAsset(api, reads, writes)
	registerFacts(api, writes)
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/{id}/reprocess",
		Summary:     "Reprocess asset",
		Description: "Request catalog-owned analysis, derivative, transcode, and enrichment stages for an asset. Progress is reported from the receipt and desired/applied catalog state.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, nethttp.StatusText(nethttp.StatusBadRequest)),
			documented(nethttp.StatusNotFound, nethttp.StatusText(nethttp.StatusNotFound)),
			documented(nethttp.StatusInternalServerError, nethttp.StatusText(nethttp.StatusInternalServerError)),
		},
	}, write(writes, reprocess))
}

func registerTags(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/tags",
		Summary:     "List/search tags",
		Description: "List all tags or search by name for autocomplete suggestions",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Tags retrieved successfully",
		Problems:    []httpapi.Problem{documented(nethttp.StatusInternalServerError, "Internal server error")},
	}, read(reads, vocabulary))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/tags",
		Summary:     "Get asset tags",
		Description: "Get all tags (manual and AI-generated) attached to an asset",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Tags retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad request"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, assetTags))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/{id}/tags",
		Summary:     "Add a manual tag to an asset",
		Description: "Resolve (creating if needed) a tag by name and link it to the asset with the manual source",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Tag added successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad request"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, addTag))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/assets/{id}/tags/{tagId}",
		Summary:     "Remove a tag from an asset",
		Description: "Unlink a tag from an asset by tag ID",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Tag removed successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad request"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, removeTag))
}

func registerAsset(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Get asset by ID",
		Description: "Retrieve detailed information about a specific asset. Optionally include thumbnails, tags, albums, BioCLIP Species Recognition predictions, OCR Text Recognition results, Person Recognition results, and captions.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Asset details with optional relationships",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID"),
			documented(nethttp.StatusNotFound, "Asset not found"),
		},
	}, read(reads, detail))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/exif",
		Summary:     "Get raw asset EXIF",
		Description: "Retrieve the full exiftool JSON object stored for an asset during metadata processing.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Raw EXIF JSON",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID"),
			documented(nethttp.StatusNotFound, "Asset or EXIF not found"),
		},
	}, read(reads, exif))
	// specific_metadata is stored as sent, whichever media type's shape it
	// has; its oneOf documents the shapes rather than checking them
	// (skip-validate-body.tsv).
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Update asset metadata",
		Description: "Update the specific metadata of an asset (e.g., photo EXIF data, video metadata).",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Asset updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid asset ID or request body"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, updateSpecific))
}

func registerFacts(api *httpapi.API, writes Writes) {
	factProblems := []httpapi.Problem{
		documented(nethttp.StatusBadRequest, "Bad request"),
		documented(nethttp.StatusNotFound, "Asset not found"),
		documented(nethttp.StatusInternalServerError, "Internal server error"),
	}
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/assets/{id}/rating",
		Summary:     "Update asset rating",
		Description: "Update the rating (0-5) of a specific asset",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Rating updated successfully",
		Problems:    factProblems,
	}, write(writes, rate))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/assets/{id}/like",
		Summary:     "Update asset like status",
		Description: "Update the like/favorite status of a specific asset",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Like status updated successfully",
		Problems:    factProblems,
	}, write(writes, like))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/assets/{id}/rating-and-like",
		Summary:     "Update asset rating and like status",
		Description: "Update both the rating (0-5) and like/favorite status of a specific asset",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Rating and like status updated successfully",
		Problems:    factProblems,
	}, write(writes, rateAndLike))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/assets/{id}/description",
		Summary:     "Update asset description",
		Description: "Update the description metadata of an asset",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Description updated successfully",
		Problems:    factProblems,
	}, write(writes, describe))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- inputs and outputs (legacy: api/assets/assets.go:59-184) ----

// AssetInput names an Asset.
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// GetAssetInput names an Asset and the relations to include with it.
type GetAssetInput struct {
	AssetInput
	IncludeThumbnails bool `query:"include_thumbnails" default:"true" doc:"Include thumbnails"`
	IncludeTags       bool `query:"include_tags" default:"true" doc:"Include tags"`
	IncludeAlbums     bool `query:"include_albums" default:"true" doc:"Include albums"`
	IncludeSpecies    bool `query:"include_species" default:"true" doc:"Include species predictions"`
	IncludeOCR        bool `query:"include_ocr" default:"false" doc:"Include OCR Text Recognition results"`
	IncludeFaces      bool `query:"include_faces" default:"false" doc:"Include Person Recognition results"`
}

// AssetDetailOutput is an Asset with its relations.
type AssetDetailOutput struct {
	Body AssetDetailDTO
}

// AssetExifOutput is an Asset's raw EXIF.
type AssetExifOutput struct {
	Body AssetExifResponseDTO
}

// UpdateAssetInput replaces an Asset's specific metadata.
type UpdateAssetInput struct {
	AssetInput
	Body UpdateAssetRequestDTO
}

// MessageOutput reports what an operation did.
type MessageOutput struct {
	Body dto.MessageResponseDTO
}

// UpdateRatingInput sets an Asset's rating.
type UpdateRatingInput struct {
	AssetInput
	Body UpdateRatingRequestDTO
}

// UpdateLikeInput sets whether an Asset is liked.
type UpdateLikeInput struct {
	AssetInput
	Body UpdateLikeRequestDTO
}

// UpdateRatingAndLikeInput sets an Asset's rating and like together.
type UpdateRatingAndLikeInput struct {
	AssetInput
	Body UpdateRatingAndLikeRequestDTO
}

// UpdateDescriptionInput sets an Asset's description.
type UpdateDescriptionInput struct {
	AssetInput
	Body UpdateDescriptionRequestDTO
}

// AssetTagsOutput is the tags on an Asset.
type AssetTagsOutput struct {
	Body AssetTagsResponseDTO
}

// AddAssetTagInput adds a manual tag to an Asset.
type AddAssetTagInput struct {
	AssetInput
	Body AddAssetTagRequestDTO
}

// AssetTagOutput is the tag an Asset now has.
type AssetTagOutput struct {
	Body AssetTagDTO
}

// AssetTagInput names an Asset and one of its tags.
type AssetTagInput struct {
	AssetInput
	TagID int `path:"tagId" doc:"Tag ID"`
}

// ListTagsInput searches the tag vocabulary. A limit below 1 is the default
// 20 (ops.Reads.Vocabulary).
type ListTagsInput struct {
	Query string `query:"q" doc:"Search query (substring match)"`
	Limit int    `query:"limit" default:"20" doc:"Max results"`
}

// TagListOutput is a list of tags.
type TagListOutput struct {
	Body TagListResponseDTO
}

// ReprocessAssetInput names the stages to request for an Asset; an absent
// body requests every stage.
type ReprocessAssetInput struct {
	AssetInput
	Body *ReprocessAssetRequestDTO
}

// ReprocessAssetOutput is the receipt of a reprocess request.
type ReprocessAssetOutput struct {
	Body ReprocessAssetResponseDTO
}

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/assets/types.go:13-190) ----

// AssetDetailDTO is the response of GET /assets/{id}: the Asset and the
// relations its include_* flags asked for.
type AssetDetailDTO struct {
	dto.AssetDTO
	Placement  *AssetPlacementDTO              `json:"placement,omitempty"`
	Thumbnails httpapi.List[AssetThumbnailDTO] `json:"thumbnails,omitempty"`
	Tags       httpapi.List[AssetTagDTO]       `json:"tags,omitempty"`
	Albums     httpapi.List[AssetAlbumRefDTO]  `json:"albums,omitempty"`
	OcrResult  *AssetOCRResultDTO              `json:"ocr_result,omitempty"`
	FaceResult *AssetFaceResultDTO             `json:"face_result,omitempty"`
}

// TransformSchema documents specific_metadata as the photo, video, or audio
// metadata object it holds; the transform of the embedded AssetDTO does not
// reach an embedding type (legacy: types.go:178-184).
func (AssetDetailDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = specificMetadataSchema(r)
	return s
}

// specificMetadataSchema is the schema of a specific_metadata field: one of
// the photo, video, or audio metadata objects. Its Go type is raw JSON, which
// huma would otherwise render as a base64 string (legacy:
// api/assetquery/types.go:55-67).
func specificMetadataSchema(r huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject,
		OneOf: []*huma.Schema{
			r.Schema(reflect.TypeFor[dto.PhotoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[dto.VideoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[dto.AudioSpecificMetadata](), true, ""),
		},
	}
}

// AssetPlacementDTO is the Repository an Asset's file is in and its path there,
// from the Repository's root and never from the host's.
type AssetPlacementDTO struct {
	RepositoryID   string `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryName string `json:"repository_name" example:"Family"`
	IsPrimary      bool   `json:"is_primary"`
	Path           string `json:"path" example:"2025/03/IMG_0001.jpg"`
}

// AssetThumbnailDTO is one stored thumbnail of an Asset.
type AssetThumbnailDTO struct {
	ThumbnailID int64  `json:"thumbnail_id"`
	Size        string `json:"size"`
	MimeType    string `json:"mime_type"`
}

// AssetTagDTO is one tag on an Asset.
type AssetTagDTO struct {
	TagID      int32    `json:"tag_id"`
	TagName    string   `json:"tag_name"`
	Confidence *float64 `json:"confidence,omitempty"`
	// Source identifies who created the tag link, e.g. "manual" for
	// user-added tags or "zeroshot" for AI-generated ones. Manual tags are
	// the only ones the UI lets the user remove.
	Source *string `json:"source,omitempty"`
}

// AssetAlbumRefDTO is one album an Asset belongs to.
type AssetAlbumRefDTO struct {
	AlbumID   int32      `json:"album_id"`
	AlbumName string     `json:"album_name"`
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// AssetOCRTextItemDTO is one recognized text item. BoundingBox is freeform
// JSON geometry.
type AssetOCRTextItemDTO struct {
	ID          int64           `json:"id"`
	TextContent string          `json:"text_content"`
	Confidence  *float64        `json:"confidence,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty"`
	TextLength  *int32          `json:"text_length,omitempty"`
	AreaPixels  *float64        `json:"area_pixels,omitempty"`
}

// TransformSchema documents bounding_box as an object, as before; its Go
// type is raw JSON, which huma would render as a base64 string.
func (AssetOCRTextItemDTO) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["bounding_box"] = &huma.Schema{Type: huma.TypeObject}
	return s
}

// AssetOCRResultDTO is the recognized text of an Asset, when include_ocr is
// requested.
type AssetOCRResultDTO struct {
	ModelID          string                            `json:"model_id"`
	TotalCount       *int32                            `json:"total_count,omitempty"`
	ProcessingTimeMs *int32                            `json:"processing_time_ms,omitempty"`
	CreatedAt        *time.Time                        `json:"created_at,omitempty"`
	UpdatedAt        *time.Time                        `json:"updated_at,omitempty"`
	TextItems        httpapi.List[AssetOCRTextItemDTO] `json:"text_items"`
}

// AssetFaceItemDTO is one detected face. BoundingBox is freeform JSON.
type AssetFaceItemDTO struct {
	ID          int64           `json:"id"`
	FaceID      *string         `json:"face_id,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty"`
	Confidence  *float64        `json:"confidence,omitempty"`
	AgeGroup    *string         `json:"age_group,omitempty"`
	Gender      *string         `json:"gender,omitempty"`
	Ethnicity   *string         `json:"ethnicity,omitempty"`
	Expression  *string         `json:"expression,omitempty"`
	IsPrimary   *bool           `json:"is_primary,omitempty"`
	ClusterID   *int32          `json:"cluster_id,omitempty"`
	ClusterName *string         `json:"cluster_name,omitempty"`
}

// TransformSchema documents bounding_box as an object, as before.
func (AssetFaceItemDTO) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["bounding_box"] = &huma.Schema{Type: huma.TypeObject}
	return s
}

// AssetFaceResultDTO is the detected faces of an Asset, when include_faces
// is requested.
type AssetFaceResultDTO struct {
	ModelID          string                         `json:"model_id"`
	TotalFaces       *int32                         `json:"total_faces,omitempty"`
	ProcessingTimeMs *int32                         `json:"processing_time_ms,omitempty"`
	CreatedAt        *time.Time                     `json:"created_at,omitempty"`
	UpdatedAt        *time.Time                     `json:"updated_at,omitempty"`
	Faces            httpapi.List[AssetFaceItemDTO] `json:"faces"`
}

// AssetExifResponseDTO is the full exiftool object stored for an Asset.
type AssetExifResponseDTO struct {
	AssetID string         `json:"asset_id"`
	ExifRaw map[string]any `json:"exif_raw"`
}

// UpdateAssetRequestDTO replaces an Asset's specific metadata. The document is
// read as sent, whichever type's shape it has.
type UpdateAssetRequestDTO struct {
	Metadata json.RawMessage `json:"specific_metadata" required:"false"`
}

// TransformSchema documents specific_metadata as the photo, video, or audio
// metadata object it holds.
func (UpdateAssetRequestDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = specificMetadataSchema(r)
	return s
}

// UpdateRatingRequestDTO sets an Asset's rating; an absent rating is 0.
type UpdateRatingRequestDTO struct {
	Rating int `json:"rating" required:"false" minimum:"0" maximum:"5" example:"5"`
}

// UpdateLikeRequestDTO sets whether an Asset is liked; absent is false.
type UpdateLikeRequestDTO struct {
	Liked bool `json:"liked" required:"false" example:"true"`
}

// UpdateRatingAndLikeRequestDTO sets an Asset's rating and like together.
type UpdateRatingAndLikeRequestDTO struct {
	Rating int  `json:"rating" required:"false" minimum:"0" maximum:"5" example:"5"`
	Liked  bool `json:"liked" required:"false" example:"true"`
}

// UpdateDescriptionRequestDTO sets an Asset's description; absent is empty.
type UpdateDescriptionRequestDTO struct {
	Description string `json:"description" required:"false" example:"A beautiful sunset photo"`
}

// AddAssetTagRequestDTO is the body for adding a manual tag to an asset.
type AddAssetTagRequestDTO struct {
	TagName string `json:"tag_name" minLength:"1" example:"vacation"`
}

// AssetTagsResponseDTO is the list of tags attached to an asset.
type AssetTagsResponseDTO struct {
	Tags httpapi.List[AssetTagDTO] `json:"tags"`
}

// TagDTO is a tag definition used for autocomplete/suggestions.
type TagDTO struct {
	TagID    int32  `json:"tag_id"`
	TagName  string `json:"tag_name"`
	Category string `json:"category,omitempty"`
}

// TagListResponseDTO is a flat list of tag definitions.
type TagListResponseDTO struct {
	Tags httpapi.List[TagDTO] `json:"tags"`
}

// ReprocessAssetRequestDTO names the pipeline stages to request; none, or
// force_full_retry, requests every stage of the Asset's type.
type ReprocessAssetRequestDTO struct {
	Tasks          []string `json:"tasks" required:"false" example:"analyze,derivatives,enrich"`
	ForceFullRetry bool     `json:"force_full_retry,omitempty" example:"false"`
}

// ReprocessAssetResponseDTO is the receipt of a reprocess request.
type ReprocessAssetResponseDTO struct {
	AssetID   string `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	ReceiptID string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	Status    string `json:"status" example:"queued"`
	Message   string `json:"message" example:"Reprocessing request accepted"`
}

// ---- the handlers ----

func callerOf(c *httpapi.Call) asset.Caller {
	if c.Principal == nil {
		return asset.Caller{}
	}
	return asset.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// parseAsset is the path's id; huma has checked its format, and a value that
// still does not parse is a bad request (legacy: parseAsset, assets.go:836-843).
func parseAsset(raw string) (id.ID, error) {
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

// vocabulary answers GET /api/v1/assets/tags. The old route read every
// owner's tag definitions for every caller (questions B3; legacy:
// server/internal/api/assets/assets.go:675); the owner fixed it (amendment
// 567, DESIGN 6.3): an anonymous caller, or one whose token the verifier
// refuses, is refused 401 auth/authentication-required as the handler's first
// statement, and a signed-in one reads in its ReadScope, a user the tags on
// their own Assets, an administrator every definition.
func vocabulary(svc Reads, c *httpapi.Call, in *ListTagsInput) (*TagListOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	tags, err := svc.Vocabulary(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, in.Query, in.Limit)
	if err != nil {
		return nil, err
	}
	out := TagListResponseDTO{Tags: make(httpapi.List[TagDTO], 0, len(tags))}
	for _, t := range tags {
		out.Tags = append(out.Tags, TagDTO{TagID: int32(t.ID), TagName: t.Name, Category: t.Category})
	}
	return &TagListOutput{Body: out}, nil
}

// include is the relations a detail request asked for.
type include struct{ thumbnails, tags, albums, species, ocr, faces bool }

// statusState reads the catalog's status column: any value it cannot read as
// one of the three states counts as processing, so a tile keeps waiting rather
// than showing a failure the catalog never recorded (legacy:
// assetquery.ToAssetStatusDTO).
func statusState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return string(asset.StatusProcessing)
	}
	if asset.Status(stored.State).Valid() {
		return stored.State
	}
	return string(asset.StatusProcessing)
}

func narrow(v *int64) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

// detailDTO is the old toAssetDetailDTO (legacy: assets.go:738-806 over
// assetquery.ToAssetDTO).
func detailDTO(d compose.Read, in include) AssetDetailDTO {
	a := d.Row
	ownerID := int32(a.Owner)
	liked := a.Liked
	size, hash := d.FileSize, d.Hash
	base := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.Content.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, FileSize: &size, Hash: &hash,
		Width: narrow(a.Width), Height: narrow(a.Height), Duration: a.Duration, UploadTime: a.UploadTime.UTC(),
		GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude, Rating: narrow(a.Rating), Liked: &liked,
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: statusState(a.Status)},
		Colors: dto.ColorsOf(a.Colors),
	}
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		base.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		base.CaptureOffsetMinutes = &v
	}
	if a.SpecificMetadata != "" {
		base.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	if in.species {
		for _, p := range d.Predictions {
			base.SpeciesPredictions = append(base.SpeciesPredictions, dto.SpeciesPredictionMeta{Label: p.Label, Score: float32(p.Score)})
		}
	}
	out := AssetDetailDTO{AssetDTO: base}
	if p := d.Placement; p != nil {
		out.Placement = &AssetPlacementDTO{RepositoryID: p.Repository.String(), RepositoryName: p.Name, IsPrimary: p.Role == storage.RolePrimary, Path: p.Path}
	}
	if in.thumbnails {
		for _, t := range d.Thumbnails {
			out.Thumbnails = append(out.Thumbnails, AssetThumbnailDTO{ThumbnailID: t.ID, Size: t.Size, MimeType: t.MimeType})
		}
	}
	if in.tags {
		for _, t := range d.Tags {
			conf, source := t.Confidence, t.Source
			out.Tags = append(out.Tags, AssetTagDTO{TagID: int32(t.ID), TagName: t.Name, Confidence: &conf, Source: &source})
		}
	}
	if in.albums {
		for _, m := range d.Albums {
			pos := int32(m.Position)
			ref := AssetAlbumRefDTO{AlbumID: int32(m.ID), AlbumName: m.Name, Position: &pos}
			if !m.AddedTime.IsZero() {
				t := m.AddedTime.UTC()
				ref.AddedTime = &t
			}
			out.Albums = append(out.Albums, ref)
		}
	}
	if in.ocr && d.OCR != nil {
		o := d.OCR
		total, created, updated := int32(o.Total), o.CreatedAt.UTC(), o.UpdatedAt.UTC()
		res := &AssetOCRResultDTO{ModelID: o.Model, TotalCount: &total, ProcessingTimeMs: narrow(o.ProcessingTimeMs),
			CreatedAt: &created, UpdatedAt: &updated, TextItems: make(httpapi.List[AssetOCRTextItemDTO], 0, len(o.Items))}
		for _, t := range o.Items {
			conf, length := t.Confidence, int32(t.TextLength)
			res.TextItems = append(res.TextItems, AssetOCRTextItemDTO{ID: t.ID, TextContent: t.Text, Confidence: &conf,
				BoundingBox: t.BoundingBox, TextLength: &length, AreaPixels: t.AreaPixels})
		}
		out.OcrResult = res
	}
	if in.faces && d.Faces != nil {
		f := d.Faces
		total, created, updated := int32(f.Total), f.CreatedAt.UTC(), f.UpdatedAt.UTC()
		res := &AssetFaceResultDTO{ModelID: f.Model, TotalFaces: &total, ProcessingTimeMs: narrow(f.ProcessingTimeMs),
			CreatedAt: &created, UpdatedAt: &updated, Faces: make(httpapi.List[AssetFaceItemDTO], 0, len(f.Items))}
		for _, x := range f.Items {
			conf, primary := x.Confidence, x.IsPrimary
			res.Faces = append(res.Faces, AssetFaceItemDTO{ID: x.ID, FaceID: x.FaceID, BoundingBox: x.BoundingBox, Confidence: &conf,
				AgeGroup: x.AgeGroup, Gender: x.Gender, Ethnicity: x.Ethnicity, Expression: x.Expression,
				IsPrimary: &primary, ClusterID: narrow(x.ClusterID), ClusterName: x.ClusterName})
		}
		out.FaceResult = res
	}
	return out
}

func detail(svc Reads, c *httpapi.Call, in *GetAssetInput) (*AssetDetailOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	d, err := svc.Detail(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), aid)
	if err != nil {
		return nil, err
	}
	return &AssetDetailOutput{Body: detailDTO(d, include{
		thumbnails: in.IncludeThumbnails, tags: in.IncludeTags, albums: in.IncludeAlbums,
		species: in.IncludeSpecies, ocr: in.IncludeOCR, faces: in.IncludeFaces,
	})}, nil
}

func exif(svc Reads, c *httpapi.Call, in *AssetInput) (*AssetExifOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	raw, err := svc.Exif(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), aid)
	if err != nil {
		return nil, err
	}
	return &AssetExifOutput{Body: AssetExifResponseDTO{AssetID: aid.String(), ExifRaw: raw}}, nil
}

func assetTags(svc Reads, c *httpapi.Call, in *AssetInput) (*AssetTagsOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	tags, err := svc.Tags(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), aid)
	if err != nil {
		return nil, err
	}
	out := AssetTagsResponseDTO{Tags: make(httpapi.List[AssetTagDTO], 0, len(tags))}
	for _, t := range tags {
		conf, source := t.Confidence, t.Source
		out.Tags = append(out.Tags, AssetTagDTO{TagID: int32(t.Tag.ID), TagName: t.Tag.Name, Confidence: &conf, Source: &source})
	}
	return &AssetTagsOutput{Body: out}, nil
}

func message(text string) *MessageOutput {
	return &MessageOutput{Body: dto.MessageResponseDTO{Message: text}}
}

func updateSpecific(svc Writes, c *httpapi.Call, in *UpdateAssetInput) (*MessageOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.UpdateSpecific(c.Deadline(wait.WriteForeground), callerOf(c), aid, in.Body.Metadata); err != nil {
		return nil, err
	}
	return message("Asset updated successfully"), nil
}

func rate(svc Writes, c *httpapi.Call, in *UpdateRatingInput) (*MessageOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.Rate(c.Deadline(wait.WriteForeground), callerOf(c), aid, int64(in.Body.Rating)); err != nil {
		return nil, err
	}
	return message("Rating updated successfully"), nil
}

func like(svc Writes, c *httpapi.Call, in *UpdateLikeInput) (*MessageOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.Like(c.Deadline(wait.WriteForeground), callerOf(c), aid, in.Body.Liked); err != nil {
		return nil, err
	}
	return message("Like status updated successfully"), nil
}

func rateAndLike(svc Writes, c *httpapi.Call, in *UpdateRatingAndLikeInput) (*MessageOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.RateAndLike(c.Deadline(wait.WriteForeground), callerOf(c), aid, int64(in.Body.Rating), in.Body.Liked); err != nil {
		return nil, err
	}
	return message("Rating and like status updated successfully"), nil
}

func describe(svc Writes, c *httpapi.Call, in *UpdateDescriptionInput) (*MessageOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.Describe(c.Deadline(wait.WriteForeground), callerOf(c), aid, in.Body.Description); err != nil {
		return nil, err
	}
	return message("Description updated successfully"), nil
}

func addTag(svc Writes, c *httpapi.Call, in *AddAssetTagInput) (*AssetTagOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	t, err := svc.AddTag(c.Deadline(wait.WriteForeground), callerOf(c), aid, in.Body.TagName)
	if err != nil {
		return nil, err
	}
	source := assetstore.SourceUser
	return &AssetTagOutput{Body: AssetTagDTO{TagID: int32(t.ID), TagName: t.Name, Source: &source}}, nil
}

func removeTag(svc Writes, c *httpapi.Call, in *AssetTagInput) (*MessageOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	if err := svc.RemoveTag(c.Deadline(wait.WriteForeground), callerOf(c), aid, int64(in.TagID)); err != nil {
		return nil, err
	}
	return message("Tag removed successfully"), nil
}

func reprocess(svc Writes, c *httpapi.Call, in *ReprocessAssetInput) (*ReprocessAssetOutput, error) {
	aid, err := parseAsset(in.ID)
	if err != nil {
		return nil, err
	}
	var body ReprocessAssetRequestDTO
	if in.Body != nil {
		body = *in.Body
	}
	r, err := svc.Reprocess(c.Deadline(wait.WriteForeground), callerOf(c), aid, body.Tasks, body.ForceFullRetry)
	if err != nil {
		return nil, err
	}
	return &ReprocessAssetOutput{Body: ReprocessAssetResponseDTO{
		AssetID: aid.String(), ReceiptID: r.Receipt.String(), Status: "queued", Message: "Reprocessing request accepted",
	}}, nil
}
