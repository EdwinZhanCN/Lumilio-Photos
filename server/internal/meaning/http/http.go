// Package http is the HTTP edge of the meaning unit: the map of meaning that
// Lumi Intelligence draws. Every route is about the signed-in user's own
// pictures, an administrator's too.
package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/meaning"
	"lumilio.dev/server/internal/meaning/ops"
	"lumilio.dev/server/internal/meaning/store"
	"lumilio.dev/server/internal/meaning/words"
)

// Reads is what the read routes ask of the unit.
type Reads interface {
	Map(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (ops.Map, error)
	Arrivals(r *catalog.Reader, dl wait.Deadline, user owner.UserID, revision, after int64) (store.Shown, error)
	Unread(r *catalog.Reader, dl wait.Deadline, user owner.UserID, limit int) (store.Unread, error)
	Detail(r *catalog.Reader, dl wait.Deadline, user owner.UserID, asset id.ID) (ops.Detail, error)
	Around(r *catalog.Reader, dl wait.Deadline, user owner.UserID, asset id.ID) ([]meaning.Area, error)
}

// Writes is what the write route asks of the unit.
type Writes interface {
	Correct(dl wait.Deadline, user owner.UserID, region id.ID, c store.Correction) (meaning.Area, error)
}

var (
	_ Reads  = ops.Reads{}
	_ Writes = (*ops.Service)(nil)
)

// Register adds the map's routes to api.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	operation := func(method, path, summary, description string, access httpapi.Access) httpapi.Operation {
		return httpapi.Operation{Method: method, Path: path, Summary: summary, Description: description, Tags: []string{"lumen"}, Access: access}
	}
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/lumen/map", "Get the map of meaning",
		"The signed-in user's assets that Image Semantic Analysis has read, placed so that assets with similar meaning sit together, and the regions they form. The places hold still: a new revision is computed only when the collection has changed enough, and assets read in between join the current one (see arrivals).", httpapi.Read),
		func(c *httpapi.Call, _ *struct{}) (*MapOutput, error) { return getMap(reads, c) })
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/lumen/map/arrivals", "Get the assets that joined the map",
		"The assets that joined the given revision after the given cursor, in the order they were read. An asset that came back, as from the trash, or was read again is told again, with the place it has; one that left the gallery is not told, and is gone from the whole map. When the revision in the answer is another one, the map was computed again: read it anew.", httpapi.Read),
		func(c *httpapi.Call, in *ArrivalsInput) (*ArrivalsOutput, error) { return arrivals(reads, c, in) })
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/lumen/map/waiting", "Get the assets not read yet",
		"The signed-in user's photos and videos that Image Semantic Analysis has not read, in the order they came in, and how many there are.", httpapi.Read),
		func(c *httpapi.Call, in *WaitingInput) (*WaitingOutput, error) { return waiting(reads, c, in) })
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/lumen/map/assets/{id}", "Get what was found in an asset",
		"What Lumi found in one of the signed-in user's assets, and the assets it sits beside in meaning.", httpapi.Read),
		func(c *httpapi.Call, in *AssetInput) (*AssetOutput, error) { return asset(reads, c, in) })
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/lumen/map/assets/{id}/regions", "Get the regions an asset is in",
		"The regions of the map that hold one of the signed-in user's assets, the outermost first; none while it is not on the map, or when it is like none of them.", httpapi.Read),
		func(c *httpapi.Call, in *AssetInput) (*AssetRegionsOutput, error) { return assetRegions(reads, c, in) })
	httpapi.Register(api, operation(nethttp.MethodPatch, "/api/v1/lumen/map/regions/{id}", "Correct a region's name",
		"Give a region of the map a name, or hide its name. The correction stays with the region when the map is computed again, for as long as a region much like it is there.", httpapi.Write),
		func(c *httpapi.Call, in *RegionInput) (*RegionOutput, error) { return correct(writes, c, in) })
}

// LumenMapAssetsDTO is the assets of a map, one column to an array: the same
// index is the same asset in each.
type LumenMapAssetsDTO struct {
	IDs httpapi.List[string] `json:"ids"`
	X   httpapi.List[int64]  `json:"x" doc:"Millionths of the map's width, from the left"`
	Y   httpapi.List[int64]  `json:"y" doc:"Millionths of the map's height, from the top"`
	// Colors are average colours as integers.
	Colors  httpapi.List[int64] `json:"colors" doc:"The average colour as 0xRRGGBB, -1 while it is not known"`
	Regions httpapi.List[int]   `json:"regions" doc:"The index in regions of the deepest region the asset is in, -1 for none"`
}

// LumenRegionTitleDTO is a region's name in the languages of the client.
type LumenRegionTitleDTO struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// LumenRegionDTO is one region of a map.
type LumenRegionDTO struct {
	ID       string `json:"id" format:"uuid"`
	ParentID string `json:"parent_id,omitempty" format:"uuid" doc:"The region around it; absent for a top-level one"`
	Level    int    `json:"level" minimum:"0" maximum:"2"`
	// Name is the Server's, and CustomName the person's.
	Name       *LumenRegionTitleDTO `json:"name,omitempty" doc:"What its assets have in common and the others do not; absent when nothing says it well enough"`
	CustomName string               `json:"custom_name,omitempty" doc:"The name the user gave it"`
	Hidden     bool                 `json:"hidden" doc:"The user hid its name"`
	X          int64                `json:"x" doc:"Where its name goes, in millionths"`
	Y          int64                `json:"y"`
	MinX       int64                `json:"min_x" doc:"The box around it, its outliers left out, in millionths"`
	MinY       int64                `json:"min_y"`
	MaxX       int64                `json:"max_x"`
	MaxY       int64                `json:"max_y"`
	Count      int                  `json:"count" doc:"Its assets, those of its children included"`
}

// LumenMapDTO is a whole map.
type LumenMapDTO struct {
	Revision   int64                        `json:"revision" doc:"0 while there is no map"`
	Cursor     int64                        `json:"cursor" doc:"Where arrivals continue"`
	ComputedAt *time.Time                   `json:"computed_at,omitempty"`
	Assets     LumenMapAssetsDTO            `json:"assets"`
	Regions    httpapi.List[LumenRegionDTO] `json:"regions" doc:"Parents before their children"`
}

// MapOutput is the answer of GET /lumen/map.
type MapOutput struct{ Body LumenMapDTO }

// ArrivalsInput names what the client holds.
type ArrivalsInput struct {
	Revision int64 `query:"revision" required:"true" minimum:"0"`
	After    int64 `query:"after" required:"true" minimum:"0" doc:"The cursor of the map or of the last arrivals"`
}

// LumenArrivalDTO is an asset that joined a map.
type LumenArrivalDTO struct {
	AssetID  string `json:"asset_id" format:"uuid"`
	X        int64  `json:"x"`
	Y        int64  `json:"y"`
	Color    int64  `json:"color" doc:"The average colour as 0xRRGGBB, -1 while it is not known"`
	RegionID string `json:"region_id,omitempty" format:"uuid"`
}

// LumenArrivalsDTO is what joined.
type LumenArrivalsDTO struct {
	Revision int64                         `json:"revision"`
	Cursor   int64                         `json:"cursor"`
	Assets   httpapi.List[LumenArrivalDTO] `json:"assets"`
}

// ArrivalsOutput is the answer of GET /lumen/map/arrivals.
type ArrivalsOutput struct{ Body LumenArrivalsDTO }

// WaitingInput bounds the list.
type WaitingInput struct {
	Limit int `query:"limit" minimum:"1" maximum:"2000" default:"1200"`
}

// LumenWaitingAssetDTO is an asset that is not read yet.
type LumenWaitingAssetDTO struct {
	AssetID string `json:"asset_id" format:"uuid"`
	Color   int64  `json:"color" doc:"The average colour as 0xRRGGBB, -1 while it is not known"`
}

// LumenWaitingDTO is the assets that are not read yet.
type LumenWaitingDTO struct {
	Total  int64                              `json:"total"`
	Assets httpapi.List[LumenWaitingAssetDTO] `json:"assets"`
}

// WaitingOutput is the answer of GET /lumen/map/waiting.
type WaitingOutput struct{ Body LumenWaitingDTO }

// AssetInput names an asset.
type AssetInput struct {
	ID string `path:"id" format:"uuid"`
}

// LumenNeighbourDTO is an asset beside another.
type LumenNeighbourDTO struct {
	AssetID string `json:"asset_id" format:"uuid"`
	Name    string `json:"name"`
}

// LumenAssetDetailDTO is what Lumi found in an asset.
type LumenAssetDetailDTO struct {
	AssetID    string                          `json:"asset_id" format:"uuid"`
	Name       string                          `json:"name"`
	RegionID   string                          `json:"region_id,omitempty" format:"uuid" doc:"The deepest region it is in"`
	Faces      int                             `json:"faces"`
	Text       string                          `json:"text,omitempty" doc:"The start of the text read in it"`
	Species    httpapi.List[string]            `json:"species"`
	Neighbours httpapi.List[LumenNeighbourDTO] `json:"neighbours" doc:"Up to five assets of the map, the nearest in meaning first"`
}

// AssetOutput is the answer of GET /lumen/map/assets/{id}.
type AssetOutput struct{ Body LumenAssetDetailDTO }

// LumenAssetRegionDTO is a region around an asset.
type LumenAssetRegionDTO struct {
	ID         string               `json:"id" format:"uuid"`
	Name       *LumenRegionTitleDTO `json:"name,omitempty"`
	CustomName string               `json:"custom_name,omitempty" doc:"The name the user gave it"`
	Hidden     bool                 `json:"hidden" doc:"The user hid its name"`
}

// LumenAssetRegionsDTO is the regions around an asset.
type LumenAssetRegionsDTO struct {
	Regions httpapi.List[LumenAssetRegionDTO] `json:"regions"`
}

// AssetRegionsOutput is the answer of GET /lumen/map/assets/{id}/regions.
type AssetRegionsOutput struct{ Body LumenAssetRegionsDTO }

// UpdateLumenRegionRequestDTO is a correction: what is absent stays as it is.
type UpdateLumenRegionRequestDTO struct {
	Name   *string `json:"name,omitempty" maxLength:"60" doc:"The user's name for the region; empty takes it away again"`
	Hidden *bool   `json:"hidden,omitempty"`
}

// RegionInput names a region and its correction.
type RegionInput struct {
	ID   string `path:"id" format:"uuid"`
	Body UpdateLumenRegionRequestDTO
}

// LumenRegionNameDTO is a region's corrections as they stand.
type LumenRegionNameDTO struct {
	ID         string `json:"id" format:"uuid"`
	CustomName string `json:"custom_name,omitempty"`
	Hidden     bool   `json:"hidden"`
}

// RegionOutput is the answer of PATCH /lumen/map/regions/{id}.
type RegionOutput struct{ Body LumenRegionNameDTO }

var errNoPrincipal = errors.New("lumen map: no signed-in user")

func userOf(c *httpapi.Call) (owner.UserID, error) {
	if c.Principal == nil {
		return 0, problem.Refuse(problem.AboutUnauthorized, errNoPrincipal)
	}
	return c.Principal.User, nil
}

func fail(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return err
}

func textOf(v id.ID) string {
	if v.IsZero() {
		return ""
	}
	return v.String()
}

// rgb is a "#rrggbb" as an integer, -1 for none.
func rgb(color string) int64 {
	var v int64
	if _, err := fmt.Sscanf(color, "#%06x", &v); err != nil {
		return -1
	}
	return v
}

func getMap(reads Reads, c *httpapi.Call) (*MapOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	m, err := reads.Map(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user)
	if err != nil {
		return nil, err
	}
	return &MapOutput{Body: mapDTO(m)}, nil
}

// title is a name as it is read: the person's words and a species read the same
// in every language. A concept the vocabulary no longer has is no name.
func title(t meaning.Title) *LumenRegionTitleDTO {
	out := LumenRegionTitleDTO{En: t.Key, Zh: t.Key}
	if t.Kind == meaning.KindConcept {
		c, ok := words.Find(t.Key)
		if !ok {
			return nil
		}
		out = LumenRegionTitleDTO{En: c.En, Zh: c.Zh}
	}
	if t.Kind == meaning.KindNone {
		return nil
	}
	if c, ok := words.Find(t.Second); ok {
		out.En, out.Zh = out.En+" · "+c.En, out.Zh+" · "+c.Zh
	}
	return &out
}

func mapDTO(m ops.Map) LumenMapDTO {
	out := LumenMapDTO{}
	if m.Head != nil {
		at := m.Head.ComputedAt.UTC()
		out.Revision, out.Cursor, out.ComputedAt = m.Head.Revision, m.Head.LastSeq, &at
	}
	index := make(map[id.ID]int, len(m.Areas))
	for i, a := range m.Areas {
		index[a.ID] = i
		out.Regions = append(out.Regions, LumenRegionDTO{
			ID: a.ID.String(), ParentID: textOf(a.Parent), Level: a.Level, Name: title(a.Title), CustomName: a.Custom, Hidden: a.Hidden,
			X: meaning.Units(a.Centre.X), Y: meaning.Units(a.Centre.Y),
			MinX: meaning.Units(a.Min.X), MinY: meaning.Units(a.Min.Y), MaxX: meaning.Units(a.Max.X), MaxY: meaning.Units(a.Max.Y),
		})
	}
	n := len(m.Points)
	assets := LumenMapAssetsDTO{
		IDs: make([]string, n), X: make([]int64, n), Y: make([]int64, n), Colors: make([]int64, n), Regions: make([]int, n),
	}
	for i, p := range m.Points {
		assets.IDs[i], assets.Colors[i], assets.Regions[i] = p.Asset.String(), rgb(p.Color), -1
		assets.X[i], assets.Y[i] = meaning.Units(p.At.X), meaning.Units(p.At.Y)
		if r, ok := index[p.Region]; ok {
			assets.Regions[i] = r
			out.Regions[r].Count++
		}
	}
	// A child comes after its parent, so counts add up from the end.
	for i := len(m.Areas) - 1; i >= 0; i-- {
		if parent, ok := index[m.Areas[i].Parent]; ok {
			out.Regions[parent].Count += out.Regions[i].Count
		}
	}
	out.Assets = assets
	return out
}

func arrivals(reads Reads, c *httpapi.Call, in *ArrivalsInput) (*ArrivalsOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	s, err := reads.Arrivals(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user, in.Revision, in.After)
	if err != nil {
		return nil, err
	}
	out := &ArrivalsOutput{}
	if s.Head != nil {
		out.Body.Revision, out.Body.Cursor = s.Head.Revision, s.Head.LastSeq
	}
	for _, p := range s.Points {
		out.Body.Assets = append(out.Body.Assets, LumenArrivalDTO{
			AssetID: p.Asset.String(), X: meaning.Units(p.At.X), Y: meaning.Units(p.At.Y), Color: rgb(p.Color), RegionID: textOf(p.Region),
		})
	}
	return out, nil
}

func waiting(reads Reads, c *httpapi.Call, in *WaitingInput) (*WaitingOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	u, err := reads.Unread(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user, in.Limit)
	if err != nil {
		return nil, err
	}
	out := &WaitingOutput{Body: LumenWaitingDTO{Total: u.Total}}
	for _, a := range u.Assets {
		out.Body.Assets = append(out.Body.Assets, LumenWaitingAssetDTO{AssetID: a.Asset.String(), Color: rgb(a.Color)})
	}
	return out, nil
}

func asset(reads Reads, c *httpapi.Call, in *AssetInput) (*AssetOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	a, err := id.Parse(in.ID)
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	d, err := reads.Detail(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user, a)
	if err != nil {
		return nil, fail(err)
	}
	out := &AssetOutput{Body: LumenAssetDetailDTO{
		AssetID: a.String(), Name: d.Name, RegionID: textOf(d.Region), Faces: d.Faces, Text: d.Text, Species: d.Species,
	}}
	for _, n := range d.Beside {
		out.Body.Neighbours = append(out.Body.Neighbours, LumenNeighbourDTO{AssetID: n.Asset.String(), Name: n.Name})
	}
	return out, nil
}

func assetRegions(reads Reads, c *httpapi.Call, in *AssetInput) (*AssetRegionsOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	a, err := id.Parse(in.ID)
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	areas, err := reads.Around(c.Read.Reader, c.Deadline(wait.ReadSnapshot), user, a)
	if err != nil {
		return nil, fail(err)
	}
	out := &AssetRegionsOutput{}
	for _, a := range areas {
		out.Body.Regions = append(out.Body.Regions, LumenAssetRegionDTO{ID: a.ID.String(), Name: title(a.Title), CustomName: a.Custom, Hidden: a.Hidden})
	}
	return out, nil
}

func correct(writes Writes, c *httpapi.Call, in *RegionInput) (*RegionOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	region, err := id.Parse(in.ID)
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	change := store.Correction{Hidden: in.Body.Hidden}
	if in.Body.Name != nil {
		name := strings.TrimSpace(*in.Body.Name)
		if utf8.RuneCountInString(name) > meaning.MaxName || strings.ContainsFunc(name, unicode.IsControl) {
			return nil, httpapi.BadRequest(fmt.Errorf("a region's name is at most %d characters and holds no control character", meaning.MaxName))
		}
		change.Name = &name
	}
	if change.Name == nil && change.Hidden == nil {
		return nil, httpapi.BadRequest(errors.New("nothing to change"))
	}
	a, err := writes.Correct(c.Deadline(wait.WriteForeground), user, region, change)
	if err != nil {
		return nil, fail(err)
	}
	return &RegionOutput{Body: LumenRegionNameDTO{ID: a.ID.String(), CustomName: a.Custom, Hidden: a.Hidden}}, nil
}
