// Package http is the HTTP edge of the stack unit: the five operations on
// stacks and logical media items, registered through huma as the old server
// registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/stacks/stacks.go, types.go). huma has already checked
// the path's uuid, the body against CreateManualStackRequestDTO (at least two
// ids, no other member) and the gates of gates.tsv (Initialized with
// OptionalUser for the two reads, User for the two changes of an Asset, and
// User, Admin and Initialized for the detection); a handler maps its input to
// the operations of internal/stack/ops and the answers to the contract's DTOs.
package http

import (
	"errors"
	nethttp "net/http"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/stack/ops"
	"lumilio.dev/server/internal/stack/store"
)

// Reads is what the Read operations ask: the two reads, each on the reader of
// the request's own read scope, so a read holds no writer (DESIGN 9.3). Its
// production value is *ops.Service, a counted site of 9.3 (U21).
type Reads interface {
	Stack(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (store.Info, error)
	MediaItem(r *catalog.Reader, dl wait.Deadline, who asset.Caller, aid id.ID) (store.MediaItemInfo, error)
}

// Writes is what the Write operations ask: the create, the removal and the
// detection.
type Writes interface {
	Create(dl wait.Deadline, who asset.Caller, assets []id.ID) (store.Info, error)
	Remove(dl wait.Deadline, who asset.Caller, aid id.ID) error
	Detect(dl wait.Deadline, repository id.ID) (int, error)
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

// Register adds the five operations to api (legacy:
// server/internal/api/stacks/stacks.go:68-207). Their gates are gates.tsv's.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	notFound := httpapi.Problem{Status: nethttp.StatusNotFound, Description: nethttp.StatusText(nethttp.StatusNotFound)}
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/stack",
		Summary:     "Get asset stack",
		Description: "Returns the stack (group) that contains the specified asset",
		Tags:        []string{"assets"},
		Access:      httpapi.Read,
		Problems:    []httpapi.Problem{notFound},
	}, read(reads, getStack))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/media-item",
		Summary:     "Get logical media item",
		Description: "Returns the logical media item and its RAW/JPEG, Live Photo, or edited components",
		Tags:        []string{"assets"},
		Access:      httpapi.Read,
		Problems:    []httpapi.Problem{notFound},
	}, read(reads, getMediaItem))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/stacks",
		Summary:     "Create manual stack",
		Description: "Manually groups the specified assets into a new stack",
		Tags:        []string{"assets"},
		Access:      httpapi.Write,
		Status:      nethttp.StatusCreated,
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: nethttp.StatusText(nethttp.StatusBadRequest)},
			{Status: nethttp.StatusConflict, Description: nethttp.StatusText(nethttp.StatusConflict)},
		},
	}, write(writes, create))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/assets/{id}/stack",
		Summary:     "Remove asset from stack",
		Description: "Removes an asset from its stack, making it standalone",
		Tags:        []string{"assets"},
		Access:      httpapi.Write,
	}, write(writes, remove))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/repositories/{id}/stacks/detect",
		Summary:     "Auto-detect stacks",
		Description: "Merges RAW/JPEG and Live Photo components into logical media items, then detects burst presentation stacks",
		Tags:        []string{"repositories"},
		Access:      httpapi.Write,
	}, write(writes, detect))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// AssetInput names an Asset (legacy: server/internal/api/stacks/stacks.go:27-30).
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID"`
}

// StackOutput is the stack an Asset belongs to (legacy:
// server/internal/api/stacks/stacks.go:32-35).
type StackOutput struct {
	Body StackByAssetResponseDTO
}

// MediaItemOutput is the logical media item an Asset belongs to (legacy:
// server/internal/api/stacks/stacks.go:37-40).
type MediaItemOutput struct {
	Body MediaItemByAssetResponseDTO
}

// CreateManualStackInput is the Assets to stack (legacy:
// server/internal/api/stacks/stacks.go:42-45).
type CreateManualStackInput struct {
	Body CreateManualStackRequestDTO
}

// CreateManualStackOutput is the new stack (legacy:
// server/internal/api/stacks/stacks.go:47-50).
type CreateManualStackOutput struct {
	Body StackDTO
}

// SuccessOutput reports that an operation succeeded (legacy:
// server/internal/api/stacks/stacks.go:52-55).
type SuccessOutput struct {
	Body dto.SuccessResponse
}

// RepositoryInput names a repository (legacy:
// server/internal/api/stacks/stacks.go:57-60).
type RepositoryInput struct {
	ID string `path:"id" format:"uuid" doc:"Repository ID"`
}

// AutoDetectStacksOutput is the number of stacks detection created (legacy:
// server/internal/api/stacks/stacks.go:62-65).
type AutoDetectStacksOutput struct {
	Body AutoDetectStacksResponseDTO
}

// StackDTO represents a stack of related assets (legacy:
// server/internal/api/stacks/types.go:6-12).
type StackDTO struct {
	StackID     string                       `json:"stack_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	StackKind   string                       `json:"stack_kind,omitempty" example:"burst" enum:"burst,manual"`
	MemberCount int64                        `json:"member_count" example:"3"`
	Members     httpapi.List[StackMemberDTO] `json:"members"`
}

// StackMemberDTO represents one logical media item within a presentation
// stack (legacy: server/internal/api/stacks/types.go:14-19).
type StackMemberDTO struct {
	MediaItemID    string `json:"media_item_id" example:"550e8400-e29b-41d4-a716-446655440001"`
	PrimaryAssetID string `json:"primary_asset_id" example:"550e8400-e29b-41d4-a716-446655440002"`
	Position       int32  `json:"position" example:"0"`
}

// StackByAssetResponseDTO maps an asset ID to its stack info (legacy:
// server/internal/api/stacks/types.go:21-25).
type StackByAssetResponseDTO struct {
	AssetID string   `json:"asset_id"`
	Stack   StackDTO `json:"stack"`
}

// MediaItemComponentDTO is one Asset of a media item (legacy:
// server/internal/api/stacks/types.go:27-31).
type MediaItemComponentDTO struct {
	AssetID  string `json:"asset_id"`
	Relation string `json:"relation" enum:"raw_original,jpeg_original,edited_version,alternative,live_photo_still,live_photo_video"`
	Position int32  `json:"position"`
}

// MediaItemDTO is a logical media item (legacy:
// server/internal/api/stacks/types.go:33-38).
type MediaItemDTO struct {
	MediaItemID    string                              `json:"media_item_id"`
	MediaKind      string                              `json:"media_kind" enum:"photo,video,audio,live_photo"`
	PrimaryAssetID string                              `json:"primary_asset_id"`
	Components     httpapi.List[MediaItemComponentDTO] `json:"components"`
}

// MediaItemByAssetResponseDTO maps an Asset to its media item (legacy:
// server/internal/api/stacks/types.go:40-43).
type MediaItemByAssetResponseDTO struct {
	AssetID   string       `json:"asset_id"`
	MediaItem MediaItemDTO `json:"media_item"`
}

// AutoDetectStacksResponseDTO is the response for auto-detect stacks (legacy:
// server/internal/api/stacks/types.go:45-49).
type AutoDetectStacksResponseDTO struct {
	RepositoryID  string `json:"repository_id"`
	StacksCreated int    `json:"stacks_created"`
}

// CreateManualStackRequestDTO is the request to manually stack assets
// (legacy: server/internal/api/stacks/types.go:51-54).
type CreateManualStackRequestDTO struct {
	AssetIDs []string `json:"asset_ids" minItems:"2" example:"550e8400-e29b-41d4-a716-446655440000,550e8400-e29b-41d4-a716-446655440001"`
}

func callerOf(c *httpapi.Call) asset.Caller {
	if c.Principal == nil {
		return asset.Caller{}
	}
	return asset.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// parseID is a path id; huma has checked its format, and a value that still
// does not parse is a bad request (legacy: stacks.go:197-200, 232-236).
func parseID(raw string) (id.ID, error) {
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

func stackDTO(in store.Info) StackDTO {
	members := make(httpapi.List[StackMemberDTO], len(in.Members))
	for i, m := range in.Members {
		members[i] = StackMemberDTO{MediaItemID: m.Item.String(), PrimaryAssetID: m.Asset.String(), Position: int32(m.Position)}
	}
	return StackDTO{StackID: in.ID.String(), StackKind: string(in.Kind), MemberCount: int64(len(members)), Members: members}
}

func getStack(reads Reads, c *httpapi.Call, in *AssetInput) (*StackOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	info, err := reads.Stack(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), aid)
	if err != nil {
		return nil, err
	}
	return &StackOutput{Body: StackByAssetResponseDTO{AssetID: aid.String(), Stack: stackDTO(info)}}, nil
}

func getMediaItem(reads Reads, c *httpapi.Call, in *AssetInput) (*MediaItemOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	item, err := reads.MediaItem(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), aid)
	if err != nil {
		return nil, err
	}
	comps := make(httpapi.List[MediaItemComponentDTO], len(item.Components))
	for i, k := range item.Components {
		comps[i] = MediaItemComponentDTO{AssetID: k.Asset.String(), Relation: string(k.Relation), Position: int32(k.Position)}
	}
	return &MediaItemOutput{Body: MediaItemByAssetResponseDTO{AssetID: aid.String(), MediaItem: MediaItemDTO{
		MediaItemID: item.ID.String(), MediaKind: string(item.Kind), PrimaryAssetID: item.Primary.String(), Components: comps,
	}}}, nil
}

// create is the old handler (legacy: stacks.go:143-169): huma refuses fewer
// than two ids by the schema (minItems); the check below is the old
// handler's own, kept for a body that reaches it unchecked.
func create(writes Writes, c *httpapi.Call, in *CreateManualStackInput) (*CreateManualStackOutput, error) {
	if len(in.Body.AssetIDs) < 2 {
		return nil, httpapi.BadRequest(errors.New("at least 2 asset IDs are required"))
	}
	assets := make([]id.ID, len(in.Body.AssetIDs))
	for i, raw := range in.Body.AssetIDs {
		v, err := id.Parse(raw)
		if err != nil {
			return nil, httpapi.BadRequest(err)
		}
		assets[i] = v
	}
	info, err := writes.Create(c.Deadline(wait.WriteForeground), callerOf(c), assets)
	if err != nil {
		return nil, err
	}
	return &CreateManualStackOutput{Body: stackDTO(info)}, nil
}

func remove(writes Writes, c *httpapi.Call, in *AssetInput) (*SuccessOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	if err := writes.Remove(c.Deadline(wait.WriteForeground), callerOf(c), aid); err != nil {
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Asset removed from stack"}}, nil
}

func detect(writes Writes, c *httpapi.Call, in *RepositoryInput) (*AutoDetectStacksOutput, error) {
	repository, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	n, err := writes.Detect(c.Deadline(wait.WriteForeground), repository)
	if err != nil {
		return nil, err
	}
	return &AutoDetectStacksOutput{Body: AutoDetectStacksResponseDTO{RepositoryID: repository.String(), StacksCreated: n}}, nil
}
