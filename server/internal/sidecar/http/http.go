// Package http is the HTTP edge of the sidecar service unit: the two
// operations of the Studio edit record, GET and PUT /api/v1/assets/{id}/sidecar,
// and the list of the Assets with an edit, GET /api/v1/assets/edited,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/assets/assets.go:441-533,
// sidecar_types.go). huma has already checked the path parameter; the body of
// the PUT is decoded and not checked (skip-validate-body.tsv), as the old
// server read it. A handler maps its input to the operations of
// internal/sidecar/ops and the answers to the contract's DTOs.
package http

import (
	"encoding/json"
	nethttp "net/http"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/sidecar/ops"
	"lumilio.dev/server/internal/sidecar/store"
)

// Reads is what the Read operation asks: the located read on the request's
// own reader and Repository reads, so a read holds no writer (DESIGN 9.3). Its
// production value is *ops.Service, a counted site of 9.3 (U21).
type Reads interface {
	Locate(r *catalog.Reader, reads ops.Originals, dl wait.Deadline, who asset.Caller, aid id.ID) (ops.Located, error)
	ReadStudio(reads ops.StudioReads, dl wait.Deadline, l ops.Located) ([]byte, error)
	EditedAssets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.EditedQuery) (store.EditedPage, error)
	Now() time.Time
}

// Writes is what the Write operation asks: the located read on the
// generation's reader and the write of the record.
type Writes interface {
	LocateForWrite(dl wait.Deadline, who asset.Caller, aid id.ID) (ops.Located, error)
	WriteStudio(dl wait.Deadline, l ops.Located, data []byte) error
	Now() time.Time
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

// Register adds the three operations to api (legacy:
// server/internal/api/assets/assets.go:441-533, registerSidecar). Their gates
// are gates.tsv's; the PUT's body is not checked
// (skip-validate-body.tsv). The busy 503 of the record's two is documented by Finish.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/{id}/sidecar",
		Summary:     "Get asset edit sidecar",
		Description: "Retrieve the non-destructive Studio edit sidecar stored under the asset repository .lumilio directory.",
		Tags:        []string{"assets"},
		Access:      httpapi.Read,
		Success:     "Asset sidecar",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid asset ID"},
			{Status: nethttp.StatusNotFound, Description: "Asset not found"},
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, read(reads, get))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPut,
		Path:        "/api/v1/assets/{id}/sidecar",
		Summary:     "Update asset edit sidecar",
		Description: "Store non-destructive Studio edit data under the asset repository .lumilio directory.",
		Tags:        []string{"assets"},
		Access:      httpapi.Write,
		Success:     "Asset sidecar saved",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid asset ID or request body"},
			{Status: nethttp.StatusNotFound, Description: "Asset not found"},
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, write(writes, put))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/edited",
		Summary:     "List assets edited in Studio",
		Description: "Page of the caller's active assets whose Studio record holds an edit, the last edited first. An edit made by another server on the same repository is listed once a scan of the repository has completed.",
		Tags:        []string{"assets"},
		Access:      httpapi.Read,
		Success:     "Edited assets",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid repository ID"},
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, read(reads, edited))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// AssetInput names an Asset (legacy: server/internal/api/assets/assets.go:59-62).
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// EditedInput is the filter and page of the edited Assets. A limit outside 1-100
// is the default 20, and a negative offset 0.
type EditedInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Only assets with a present file in this repository"`
	Limit        int    `query:"limit" default:"20" doc:"Page size (1-100)"`
	Offset       int    `query:"offset" default:"0" doc:"Page offset"`
}

// EditedOutput is one page of the edited Assets.
type EditedOutput struct {
	Body EditedAssetsResponseDTO
}

// EditedAssetDTO is an Asset edited in Studio.
type EditedAssetDTO struct {
	AssetID          string    `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OriginalFilename string    `json:"original_filename" example:"IMG_0001.jpg"`
	EditedAt         time.Time `json:"edited_at" example:"2026-05-26T10:00:00Z"`
}

// EditedAssetsResponseDTO is one page of the edited Assets and how many there are.
type EditedAssetsResponseDTO struct {
	Assets httpapi.List[EditedAssetDTO] `json:"assets"`
	Total  int64                        `json:"total" example:"7"`
	Limit  int                          `json:"limit" example:"20"`
	Offset int                          `json:"offset" example:"0"`
}

// UpdateAssetSidecarInput stores an Asset's edit sidecar (legacy:
// server/internal/api/assets/assets.go:106-110).
type UpdateAssetSidecarInput struct {
	AssetInput
	Body LumilioSidecarV1DTO
}

// AssetSidecarOutput is an Asset's edit sidecar (legacy:
// server/internal/api/assets/assets.go:101-104).
type AssetSidecarOutput struct {
	Body AssetSidecarResponseDTO
}

// LumilioSidecarSourceDTO describes the original the edit applies to; the server fills it in.
type LumilioSidecarSourceDTO struct {
	OriginalFilename string  `json:"original_filename" example:"IMG_0001.jpg"`
	StoragePath      string  `json:"storage_path" example:"inbox/2026/05/IMG_0001.jpg"`
	MimeType         string  `json:"mime_type" example:"image/jpeg"`
	FileSize         int64   `json:"file_size" example:"1048576"`
	Hash             *string `json:"hash,omitempty" example:"abcd1234567890"`
	Width            *int32  `json:"width,omitempty" example:"6000"`
	Height           *int32  `json:"height,omitempty" example:"4000"`
}

// StudioEditCropDTO is the crop of an edit.
type StudioEditCropDTO struct {
	X      float64 `json:"x" example:"0"`
	Y      float64 `json:"y" example:"0"`
	Width  float64 `json:"width" example:"1000"`
	Height float64 `json:"height" example:"800"`
}

// StudioEditAdjustmentsDTO are the adjustments of an edit.
type StudioEditAdjustmentsDTO struct {
	Exposure       float64            `json:"exposure" example:"0"`
	Contrast       float64            `json:"contrast" example:"0"`
	Highlights     float64            `json:"highlights" example:"0"`
	Shadows        float64            `json:"shadows" example:"0"`
	Whites         float64            `json:"whites" example:"0"`
	Blacks         float64            `json:"blacks" example:"0"`
	Temperature    float64            `json:"temperature" example:"0"`
	Tint           float64            `json:"tint" example:"0"`
	Vibrance       float64            `json:"vibrance" example:"0"`
	Saturation     float64            `json:"saturation" example:"0"`
	Clarity        float64            `json:"clarity" example:"0"`
	Sharpness      float64            `json:"sharpness" example:"0"`
	NoiseReduction float64            `json:"noiseReduction" example:"0"`
	Rotation       float64            `json:"rotation" example:"0"`
	FlipHorizontal bool               `json:"flipHorizontal" example:"false"`
	FlipVertical   bool               `json:"flipVertical" example:"false"`
	Crop           *StudioEditCropDTO `json:"crop,omitempty"`
}

// StudioCanvasPadDTO is padding around the photo.
type StudioCanvasPadDTO struct {
	Top    float64 `json:"top" example:"0"`
	Right  float64 `json:"right" example:"0"`
	Bottom float64 `json:"bottom" example:"0.18"`
	Left   float64 `json:"left" example:"0"`
}

// StudioCanvasBackgroundDTO fills the padded area.
type StudioCanvasBackgroundDTO struct {
	Kind       string  `json:"kind" example:"solid"`
	Color      string  `json:"color,omitempty" example:"#ffffff"`
	From       string  `json:"from,omitempty" example:"#ffffff"`
	To         string  `json:"to,omitempty" example:"#d4d4d4"`
	Angle      float64 `json:"angle,omitempty" example:"180"`
	Blur       float64 `json:"blur,omitempty" example:"0.06"`
	Brightness float64 `json:"brightness,omitempty" example:"-0.16"`
	Overscan   float64 `json:"overscan,omitempty" example:"1.12"`
}

// StudioCanvasScrimDTO is a one-sided gradient wash.
type StudioCanvasScrimDTO struct {
	Edge   string  `json:"edge" example:"bottom"`
	From   string  `json:"from" example:"rgba(0,0,0,0)"`
	To     string  `json:"to" example:"rgba(0,0,0,0.5)"`
	Height float64 `json:"height" example:"0.32"`
}

// StudioCanvasDTO is the border layer.
type StudioCanvasDTO struct {
	Pad         StudioCanvasPadDTO        `json:"pad"`
	Background  StudioCanvasBackgroundDTO `json:"background"`
	OuterRadius float64                   `json:"outerRadius" example:"0"`
	InnerRadius float64                   `json:"innerRadius" example:"0"`
	Scrim       *StudioCanvasScrimDTO     `json:"scrim,omitempty"`
	Vignette    float64                   `json:"vignette" example:"0"`
}

// StudioLayerShadowDTO is a layer's shadow.
type StudioLayerShadowDTO struct {
	Color   string  `json:"color" example:"#000000"`
	Opacity float64 `json:"opacity" example:"0.6"`
	Blur    float64 `json:"blur" example:"0.006"`
	OffsetX float64 `json:"offsetX" example:"0"`
	OffsetY float64 `json:"offsetY" example:"0.003"`
}

// StudioLayerFillDTO is a solid or gradient paint.
type StudioLayerFillDTO struct {
	Kind        string  `json:"kind" example:"solid"`
	Color       string  `json:"color,omitempty" example:"#ffffff"`
	Opacity     float64 `json:"opacity,omitempty" example:"1"`
	From        string  `json:"from,omitempty" example:"#ffffff"`
	To          string  `json:"to,omitempty" example:"#d2a05a"`
	Angle       float64 `json:"angle,omitempty" example:"90"`
	FromOpacity float64 `json:"fromOpacity,omitempty" example:"1"`
	ToOpacity   float64 `json:"toOpacity,omitempty" example:"1"`
}

// StudioTextFontDTO is a text layer's font.
type StudioTextFontDTO struct {
	Family     string  `json:"family" example:"Plus Jakarta Sans"`
	Weight     int     `json:"weight" example:"400"`
	Italic     bool    `json:"italic" example:"false"`
	Size       float64 `json:"size" example:"0.06"`
	Tracking   float64 `json:"tracking" example:"0"`
	LineHeight float64 `json:"lineHeight" example:"1.2"`
}

// StudioTextStrokeDTO is a text layer's stroke.
type StudioTextStrokeDTO struct {
	Color string  `json:"color" example:"#000000"`
	Width float64 `json:"width" example:"0.002"`
}

// StudioTextBackgroundPaddingDTO is padding around a text block.
type StudioTextBackgroundPaddingDTO struct {
	Top    float64 `json:"top" example:"0.15"`
	Right  float64 `json:"right" example:"0.25"`
	Bottom float64 `json:"bottom" example:"0.15"`
	Left   float64 `json:"left" example:"0.25"`
}

// StudioTextBackgroundDTO is the block drawn behind a text layer.
type StudioTextBackgroundDTO struct {
	Fill    StudioLayerFillDTO             `json:"fill"`
	Padding StudioTextBackgroundPaddingDTO `json:"padding"`
}

// StudioLayerDTO is one composition layer: text and logo layers share
// geometry, opacity and shadow; type selects which of the other groups applies.
type StudioLayerDTO struct {
	ID           string                `json:"id" example:"text-lz4k2p-1"`
	Type         string                `json:"type" example:"text"`
	X            float64               `json:"x" example:"0.5"`
	Y            float64               `json:"y" example:"0.9"`
	Rotation     float64               `json:"rotation" example:"0"`
	Opacity      float64               `json:"opacity" example:"1"`
	Shadow       *StudioLayerShadowDTO `json:"shadow,omitempty"`
	FromTemplate bool                  `json:"fromTemplate" example:"true"`

	Text          *string                  `json:"text,omitempty" example:"X-T5"`
	Font          *StudioTextFontDTO       `json:"font,omitempty"`
	TextCase      *string                  `json:"textCase,omitempty" example:"none"`
	Align         *string                  `json:"align,omitempty" example:"center"`
	Fill          *StudioLayerFillDTO      `json:"fill,omitempty"`
	Stroke        *StudioTextStrokeDTO     `json:"stroke,omitempty"`
	Background    *StudioTextBackgroundDTO `json:"background,omitempty"`
	Underline     *bool                    `json:"underline,omitempty" example:"false"`
	Strikethrough *bool                    `json:"strikethrough,omitempty" example:"false"`

	Brand   *string  `json:"brand,omitempty" example:"fujifilm"`
	Variant *string  `json:"variant,omitempty" example:"wordmark"`
	Color   *string  `json:"color,omitempty" example:"#1a1a1a"`
	Size    *float64 `json:"size,omitempty" example:"0.12"`
}

// LumilioSidecarV1DTO is the durable record of a Studio edit.
type LumilioSidecarV1DTO struct {
	Version     int                      `json:"version" example:"1"`
	AssetID     string                   `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Source      LumilioSidecarSourceDTO  `json:"source"`
	Adjustments StudioEditAdjustmentsDTO `json:"adjustments"`
	Canvas      *StudioCanvasDTO         `json:"canvas,omitempty"`
	Layers      []StudioLayerDTO         `json:"layers,omitempty"`
	UpdatedAt   time.Time                `json:"updated_at" example:"2026-05-26T10:00:00Z"`
}

// AssetSidecarResponseDTO is an Asset's edit sidecar.
type AssetSidecarResponseDTO struct {
	AssetID string              `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Exists  bool                `json:"exists" example:"true"`
	Sidecar LumilioSidecarV1DTO `json:"sidecar"`
}

func callerOf(c *httpapi.Call) asset.Caller {
	if c.Principal == nil {
		return asset.Caller{}
	}
	return asset.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// assetOf is the path's Asset; huma has checked its format, and a value that
// still does not parse is a bad request (legacy: parseAsset, assets.go:837-843).
func assetOf(raw string) (id.ID, error) {
	a, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return a, nil
}

func sourceDTO(s ops.Source) LumilioSidecarSourceDTO {
	hash := s.Hash
	return LumilioSidecarSourceDTO{
		OriginalFilename: s.OriginalFilename, StoragePath: s.StoragePath, MimeType: s.MimeType,
		FileSize: s.FileSize, Hash: &hash, Width: s.Width, Height: s.Height,
	}
}

func get(reads Reads, c *httpapi.Call, in *AssetInput) (*AssetSidecarOutput, error) {
	asset, err := assetOf(in.ID)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.ReadSnapshot)
	l, err := reads.Locate(c.Read.Reader, c.Read.Reads, dl, callerOf(c), asset)
	if err != nil {
		return nil, err
	}
	sc := LumilioSidecarV1DTO{Version: 1, AssetID: asset.String(), Source: sourceDTO(l.Source), UpdatedAt: reads.Now()}
	content, err := reads.ReadStudio(c.Read.Reads, dl, l)
	if err != nil {
		return nil, err
	}
	exists := false
	if content != nil {
		if err := json.Unmarshal(content, &sc); err != nil {
			return nil, err
		}
		exists = true
	}
	if sc.Version == 0 {
		sc.Version = 1
	}
	if sc.AssetID == "" {
		sc.AssetID = asset.String()
	}
	return &AssetSidecarOutput{Body: AssetSidecarResponseDTO{AssetID: asset.String(), Exists: exists, Sidecar: sc}}, nil
}

func put(writes Writes, c *httpapi.Call, in *UpdateAssetSidecarInput) (*AssetSidecarOutput, error) {
	asset, err := assetOf(in.ID)
	if err != nil {
		return nil, err
	}
	dl := c.Deadline(wait.WriteForeground)
	l, err := writes.LocateForWrite(dl, callerOf(c), asset)
	if err != nil {
		return nil, err
	}
	sc := in.Body
	sc.Version = 1
	sc.AssetID = asset.String()
	sc.Source = sourceDTO(l.Source)
	sc.UpdatedAt = writes.Now()
	data, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writes.WriteStudio(dl, l, data); err != nil {
		return nil, err
	}
	return &AssetSidecarOutput{Body: AssetSidecarResponseDTO{AssetID: asset.String(), Exists: true, Sidecar: sc}}, nil
}

// edited answers the page in the request's scope: a user's own Assets, every
// owner's for an administrator.
func edited(reads Reads, c *httpapi.Call, in *EditedInput) (*EditedOutput, error) {
	q := store.EditedQuery{Limit: int64(in.Limit), Offset: int64(max(in.Offset, 0))}
	if q.Limit < 1 || q.Limit > 100 {
		q.Limit = 20
	}
	if in.RepositoryID != "" {
		r, err := id.Parse(in.RepositoryID)
		if err != nil {
			return nil, httpapi.BadRequest(err)
		}
		q.Repository = r
	}
	page, err := reads.EditedAssets(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, q)
	if err != nil {
		return nil, err
	}
	out := EditedAssetsResponseDTO{Total: page.Total, Limit: int(q.Limit), Offset: int(q.Offset)}
	for _, a := range page.Assets {
		out.Assets = append(out.Assets, EditedAssetDTO{AssetID: a.Asset.String(), OriginalFilename: a.OriginalFilename, EditedAt: a.EditedAt})
	}
	return &EditedOutput{Body: out}, nil
}
