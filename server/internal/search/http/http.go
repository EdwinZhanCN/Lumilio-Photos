// Package http is the HTTP edge of the search unit: the three operations of
// asset indexing (the statistics, the rebuild request and a rebuild receipt's
// state) and the two searches (by text or similarity, and by an uploaded
// image), registered through huma as the old server registered them (DESIGN
// 9.1, amendment 483; legacy: server/internal/api/search/search.go,
// server/internal/api/assetbrowse/search.go). huma has already checked the
// parameters, the gates of gates.tsv and the bodies it checks (the search's
// is skip-validate-body.tsv's: decoded, not checked); a handler maps what it
// is given to the operations of internal/search/ops and the answers to the
// contract's DTOs. The statistics and the receipt are Read; the rebuild
// writes, and the searches are Write because they embed a query on the
// inference node (DESIGN 9.3).
package http

import (
	"encoding/json"
	"errors"
	"io"
	nethttp "net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
	"lumilio.dev/server/internal/search/ops"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Reads is what the Read operations ask; its production value is *ops.Reads.
type Reads interface {
	Stats(r *catalog.Reader, dl wait.Deadline, repository id.ID) (compose.Stats, error)
	Receipt(r *catalog.Reader, dl wait.Deadline, receipt id.ID) (searchstore.Status, error)
}

// Writes is what the Write operations ask; its production value is
// *ops.Service.
type Writes interface {
	Rebuild(dl wait.Deadline, in ops.RebuildRequest) (ops.Rebuilt, error)
	Search(dl wait.Deadline, req ops.SearchRequest) (ops.SearchResult, error)
	SearchByImage(dl wait.Deadline, req ops.ImageRequest) (ops.SearchResult, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// The upload limits of the image search (legacy: assetbrowse/search.go:28-32):
// the image up to 256 MiB, 8 MiB more for the rest of the form, which spills
// past 32 MiB to temporary files.
const (
	maxImageBytes     = 256 << 20
	formMemoryBytes   = 32 << 20
	formOverheadBytes = 8 << 20
)

var (
	assetsTags  = []string{"assets"}
	internal    = documented(nethttp.StatusInternalServerError, "Internal server error")
	unavailable = documented(nethttp.StatusServiceUnavailable, "Image Semantic Analysis unavailable")

	// imageSearchBody is the form the image search reads itself (legacy:
	// assetbrowse/search.go:43-58).
	imageSearchBody = &huma.RequestBody{
		Required: true,
		Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{
			Type:     huma.TypeObject,
			Required: []string{"file"},
			Properties: map[string]*huma.Schema{
				"file":              {Type: huma.TypeString, Format: "binary", Description: "Query image"},
				"filter":            {Type: huma.TypeString, Description: "JSON AssetFilterDTO"},
				"limit":             {Type: huma.TypeInteger, Description: "Page size"},
				"offset":            {Type: huma.TypeInteger, Description: "Page offset"},
				"top_results_limit": {Type: huma.TypeInteger, Description: "KNN cap, maximum 200"},
				"viewer_timezone":   {Type: huma.TypeString, Description: "Viewer timezone"},
			},
		}}},
	}
)

// Register adds the five operations to api in the old registration order
// (legacy: api/search/search.go:76-224, then assetbrowse/search.go:62-206).
// Their gates are gates.tsv's: the indexing operations Initialized,
// OptionalAuth, Auth and Admin; the searches Initialized and OptionalAuth.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/indexing/stats",
		Summary:     "Get asset indexing stats",
		Description: "Return indexing coverage and queued job counts for photo AI tasks.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Indexing stats retrieved successfully",
		Problems:    []httpapi.Problem{documented(nethttp.StatusBadRequest, "Invalid repository ID"), internal},
	}, read(reads, stats))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/indexing/rebuild",
		Summary:     "Queue asset index rebuild",
		Description: "Queue a background batch that backfills AI indexing for existing photos.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Reindex job queued successfully",
		Problems:    []httpapi.Problem{documented(nethttp.StatusBadRequest, "Invalid request parameters"), internal},
	}, write(writes, rebuild))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/indexing/rebuild/{receipt_id}",
		Summary:     "Get asset index rebuild status",
		Description: "Report whether a rebuild receipt is pending, completed, or failed. A receipt completes only after every page was requested and every enrichment stage it requested was applied.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid receipt ID"),
			documented(nethttp.StatusNotFound, "Rebuild receipt not found"),
			internal,
		},
	}, read(reads, receipt))

	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/search",
		Summary:     "Search assets",
		Description: "Search assets with optional top results enhancement, filename fallback, or visual similarity to a catalog asset. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Assets searched successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request parameters"),
			documented(nethttp.StatusNotFound, "Query asset not found"),
			documented(nethttp.StatusConflict, "Query asset has no Image Semantic Analysis embedding"),
			unavailable,
			internal,
		},
	}, write(writes, searchAssets))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/search/by-image",
		Summary:     "Search assets by image",
		Description: "Embed an uploaded image with Image Semantic Analysis and return visually similar catalog media. The original is reduced to an in-memory medium thumbnail, then discarded; it is not stored. RAW uses the same OpenPhoto path as ingest. Maximum upload size is 256 MiB.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Assets searched successfully",
		Request:     imageSearchBody,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request parameters, or an image over 256 MiB"),
			unavailable,
			internal,
		},
		// The body is read by the handler, under bodyEdge's stall rule alone
		// (DESIGN 9.1, amendments 569 and 570): BodyReadTimeout stays 0.
		MaxBodyBytes: maxImageBytes + formOverheadBytes,
	}, write(writes, searchByImage))
}

// ---- inputs and outputs (legacy: api/search/types.go; assetbrowse/search.go:34-41)

// AssetIndexingTaskStatsDTO is one task's coverage.
type AssetIndexingTaskStatsDTO struct {
	IndexedCount int `json:"indexed_count" example:"1200"`
	QueuedJobs   int `json:"queued_jobs" example:"12"`
	TotalCount   int `json:"total_count" example:"2400"`
}

// AssetIndexingTaskSetStatsDTO is every task's coverage.
type AssetIndexingTaskSetStatsDTO struct {
	Semantic      AssetIndexingTaskStatsDTO `json:"semantic"`
	BioCLIP       AssetIndexingTaskStatsDTO `json:"bioclip"`
	OCR           AssetIndexingTaskStatsDTO `json:"ocr"`
	Face          AssetIndexingTaskStatsDTO `json:"face"`
	VideoSemantic AssetIndexingTaskStatsDTO `json:"video_semantic"`
}

// AssetIndexingStatsResponseDTO is the indexing statistics.
type AssetIndexingStatsResponseDTO struct {
	PhotoTotal  int                          `json:"photo_total" example:"2400"`
	VideoTotal  int                          `json:"video_total" example:"120"`
	ReindexJobs int                          `json:"reindex_jobs" example:"1"`
	Tasks       AssetIndexingTaskSetStatsDTO `json:"tasks"`
}

// RebuildAssetIndexesRequestDTO is a rebuild request.
type RebuildAssetIndexesRequestDTO struct {
	RepositoryID  string   `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Tasks         []string `json:"tasks,omitempty" example:"semantic,ocr"`
	Limit         int      `json:"limit,omitempty" minimum:"1" maximum:"500" example:"200"`
	MissingOnly   *bool    `json:"missing_only,omitempty" example:"true"`
	ResetSemantic *bool    `json:"reset_semantic,omitempty" example:"false"`
}

// RebuildAssetIndexesResponseDTO is what a rebuild request came to.
type RebuildAssetIndexesResponseDTO struct {
	Status         string               `json:"status" example:"queued"`
	Message        string               `json:"message" example:"Index rebuild job queued successfully"`
	ReceiptID      string               `json:"receipt_id,omitempty" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	RequestedTasks httpapi.List[string] `json:"requested_tasks"`
	DisabledTasks  httpapi.List[string] `json:"disabled_tasks,omitempty"`
	Limit          int                  `json:"limit" example:"200"`
	MissingOnly    bool                 `json:"missing_only" example:"true"`
	RepositoryID   *string              `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// AssetIndexingRebuildStatusDTO is a rebuild receipt's state.
type AssetIndexingRebuildStatusDTO struct {
	ReceiptID     string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	State         string `json:"state" enum:"pending,completed,failed" example:"pending"`
	TerminalError string `json:"terminal_error,omitempty" example:"attempts_exhausted"`
}

type statsInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

type statsOutput struct {
	Body AssetIndexingStatsResponseDTO
}

type rebuildInput struct {
	Body *RebuildAssetIndexesRequestDTO
}

type rebuildOutput struct {
	Body RebuildAssetIndexesResponseDTO
}

type receiptInput struct {
	ReceiptID string `path:"receipt_id" format:"uuid" doc:"Rebuild receipt ID"`
}

type receiptOutput struct {
	Body AssetIndexingRebuildStatusDTO
}

type searchInput struct {
	Body dto.SearchAssetsRequestDTO
}

// ImageSearchInput is the image search's input: the form is read by the
// handler.
type ImageSearchInput struct{}

type searchOutput struct {
	Body dto.SearchAssetsResponseDTO
}

// ---- refusals

func badRequest(err error) error { return problem.Refuse(problem.AboutBadRequest, err) }

// searchFailure answers a search that could not run (legacy:
// assetbrowse/search.go:208-221).
func searchFailure(err error) error {
	switch {
	case errors.Is(err, search.ErrEmbeddingMissing):
		return problem.Refuse(problem.MediaImageEmbeddingMissing, err)
	case errors.Is(err, search.ErrSemanticUnavailable):
		return problem.Refuse(problem.LumenSemanticUnavailable, err)
	case errors.Is(err, ops.ErrInvalidImage):
		return badRequest(err)
	}
	return err
}

// ---- scopes

// scopeOf is the scope of a search (legacy: assetbrowse scope,
// assetquery.ScopeToOwner) for the signed-in caller the handler holds
// (amendment 567, DESIGN 6.3): an Event-filtered search reads the caller's own
// Assets, an administrator's included; any other is the caller's scope. It
// takes the Principal, never the Call, so it cannot be reached with nobody.
func scopeOf(p httpapi.Principal, event string) owner.Scope {
	if strings.TrimSpace(event) != "" {
		return owner.Of(p.User)
	}
	return p.Scope()
}

func eventOf(f dto.AssetFilterDTO) string {
	if f.EventID == nil {
		return ""
	}
	return *f.EventID
}

func callerOf(p httpapi.Principal) ops.Caller {
	return ops.Caller{Signed: true, User: p.User, Admin: p.IsAdmin()}
}

// ---- handlers

// stats is GET /api/v1/assets/indexing/stats (legacy: api/search/search.go:82-104).
func stats(reads Reads, c *httpapi.Call, in *statsInput) (*statsOutput, error) {
	var repository id.ID
	if in.RepositoryID != "" {
		v, err := id.Parse(in.RepositoryID)
		if err != nil {
			return nil, badRequest(err)
		}
		repository = v
	}
	st, err := reads.Stats(c.Read.Reader, c.Deadline(wait.ReadSnapshot), repository)
	if err != nil {
		return nil, err
	}
	task := func(t compose.TaskStats) AssetIndexingTaskStatsDTO {
		return AssetIndexingTaskStatsDTO{IndexedCount: int(t.Indexed), QueuedJobs: int(t.Queued), TotalCount: int(t.Total)}
	}
	return &statsOutput{Body: AssetIndexingStatsResponseDTO{
		PhotoTotal: int(st.PhotoTotal), VideoTotal: int(st.VideoTotal), ReindexJobs: int(st.ReindexJobs),
		Tasks: AssetIndexingTaskSetStatsDTO{
			Semantic: task(st.Semantic), BioCLIP: task(st.BioCLIP), OCR: task(st.OCR), Face: task(st.Face), VideoSemantic: task(st.VideoSemantic),
		},
	}}, nil
}

// rebuild is POST /api/v1/assets/indexing/rebuild (legacy:
// api/search/search.go:106-185): the Repository id checked as sent, the tasks
// parsed, then the service's refusals; the Repository the answer names is the
// trimmed text.
func rebuild(writes Writes, c *httpapi.Call, in *rebuildInput) (*rebuildOutput, error) {
	var body RebuildAssetIndexesRequestDTO
	if in.Body != nil {
		body = *in.Body
	}
	if body.RepositoryID != "" {
		if _, err := id.Parse(body.RepositoryID); err != nil {
			return nil, badRequest(err)
		}
	}
	tasks, err := search.ParseTasks(body.Tasks)
	if err != nil {
		return nil, badRequest(err)
	}
	missingOnly := true
	if body.MissingOnly != nil {
		missingOnly = *body.MissingOnly
	}
	reset := false
	if body.ResetSemantic != nil {
		reset = *body.ResetSemantic
	}
	repository := strings.TrimSpace(body.RepositoryID)
	got, err := writes.Rebuild(c.Deadline(wait.WriteForeground), ops.RebuildRequest{
		Repository: repository, Tasks: tasks, Limit: body.Limit, MissingOnly: missingOnly, ResetSemantic: reset,
	})
	if err != nil {
		if errors.Is(err, search.ErrInvalid) {
			return nil, badRequest(err)
		}
		return nil, err
	}
	out := RebuildAssetIndexesResponseDTO{
		Status: "queued", Message: "Index rebuild job queued successfully",
		RequestedTasks: taskNames(got.Plan.Requested), DisabledTasks: taskNames(got.Plan.Disabled),
		Limit: got.Plan.Limit, MissingOnly: got.Plan.MissingOnly,
	}
	if got.Receipt.IsZero() && len(got.Plan.Requested) == 0 {
		out.Status, out.Message = "skipped", "All requested indexing tasks are disabled in ML settings"
	}
	if !got.Receipt.IsZero() {
		out.ReceiptID = got.Receipt.String()
	}
	if repository != "" {
		out.RepositoryID = &repository
	}
	return &rebuildOutput{Body: out}, nil
}

func taskNames(ts []search.Task) httpapi.List[string] {
	out := make(httpapi.List[string], 0, len(ts))
	for _, t := range ts {
		out = append(out, string(t))
	}
	return out
}

// receipt is GET /api/v1/assets/indexing/rebuild/{receipt_id} (legacy:
// api/search/search.go:187-223).
func receipt(reads Reads, c *httpapi.Call, in *receiptInput) (*receiptOutput, error) {
	rid, err := id.Parse(in.ReceiptID)
	if err != nil {
		return nil, badRequest(err)
	}
	st, err := reads.Receipt(c.Read.Reader, c.Deadline(wait.ReadSnapshot), rid)
	if errors.Is(err, search.ErrNotFound) {
		return nil, problem.Refuse(problem.AboutNotFound, err)
	}
	if err != nil {
		return nil, err
	}
	return &receiptOutput{Body: AssetIndexingRebuildStatusDTO{ReceiptID: st.Receipt.String(), State: st.State, TerminalError: st.TerminalError}}, nil
}

// searchAssets is POST /api/v1/assets/search (legacy: assetbrowse/search.go:80-121):
// the page clamped, then the service's refusals in the old order.
//
// Its deadline is wait.SearchRequest (amendment 543): the inference call, and
// each read within ReadSnapshot of it.
//
// Its first statement refuses an anonymous caller (amendment 567, B2 fixed):
// 401 auth/authentication-required after huma's decoding, before the page,
// the query's embedding or a similar search's lookup of its Asset (so another
// owner's Asset answers 401, not 404).
func searchAssets(writes Writes, c *httpapi.Call, in *searchInput) (*searchOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	body := in.Body
	limit, offset := browse.NormalizePagination(body.Pagination.Limit, body.Pagination.Offset)
	res, err := writes.Search(c.Deadline(wait.SearchRequest), ops.SearchRequest{
		Scope: scopeOf(p, eventOf(body.Filter)), Caller: callerOf(p), Query: body.Query, SimilarTo: body.SimilarToAssetID,
		Filter: filterOf(body.Filter), SortBy: body.SortBy, ViewerTimezone: body.ViewerTimezone,
		EnhancementMode: body.EnhancementMode, StackMode: body.StackMode, TopResultsLimit: body.TopResultsLimit,
		Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, searchFailure(err)
	}
	return &searchOutput{Body: responseOf(res, limit, offset)}, nil
}

// searchByImage is POST /api/v1/assets/search/by-image (legacy:
// assetbrowse/search.go:147-205): the form read (an image over 256 MiB or
// none is a bad request), the filter and the page read from it, then the
// visual search.
//
// Its first statement refuses an anonymous caller (amendment 567, B2 fixed):
// 401 auth/authentication-required before a byte of the body is read, so
// nothing is parsed, thumbnailed or embedded.
//
// A body read that fails is answered by bodyFailure (DESIGN 9.1, amendments
// 569 and 570): a stalled body 408 before an image over 256 MiB. Nothing is
// staged before ParseMultipartForm returns, ReadForm removes its own
// temporary files on an error, and the deferred RemoveAll waits on nothing,
// so no step after a failed read waits under c.Deadline (the HTTP/1 request
// context is already cancelled then).
func searchByImage(writes Writes, c *httpapi.Call, _ *ImageSearchInput) (*searchOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	r := c.R
	if err := r.ParseMultipartForm(formMemoryBytes); err != nil {
		return nil, bodyFailure(c, err)
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, badRequest(err)
	}
	defer func() { _ = file.Close() }()
	if header.Size > maxImageBytes {
		return nil, badRequest(errFileTooLarge)
	}
	filename := filepath.Base(filepath.ToSlash(header.Filename))
	if filename == "." || filename == string(filepath.Separator) {
		filename = ""
	}
	image, err := io.ReadAll(io.LimitReader(file, maxImageBytes+1))
	if err != nil {
		return nil, badRequest(err)
	}
	if len(image) > maxImageBytes {
		return nil, badRequest(errFileTooLarge)
	}
	if len(image) == 0 {
		return nil, badRequest(errors.New("empty image file"))
	}
	filter, err := imageFilter(r.PostFormValue("filter"))
	if err != nil {
		return nil, badRequest(err)
	}
	limit, offset := browse.NormalizePagination(formInt(r.PostFormValue("limit"), 20), formInt(r.PostFormValue("offset"), 0))
	res, err := writes.SearchByImage(c.Deadline(wait.SearchRequest), ops.ImageRequest{
		Scope: scopeOf(p, eventOf(filter)), Image: image, Filename: filename, Filter: filterOf(filter),
		ViewerTimezone: r.PostFormValue("viewer_timezone"), TopResultsLimit: formInt(r.PostFormValue("top_results_limit"), 0),
		Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, searchFailure(err)
	}
	return &searchOutput{Body: responseOf(res, limit, offset)}, nil
}

// errFileTooLarge is an image over 256 MiB (legacy: assets.ErrAssetFileTooLarge).
var errFileTooLarge = errors.New("file too large")

// bodyFailure answers a failed read of the request's body (DESIGN 9.1,
// amendments 569 and 570): a body that stalled under bodyEdge's deadline is
// 408 about/request-timeout, checked first; past the operation's
// MaxBodyBytes an image over 256 MiB; any other failure a bad request.
func bodyFailure(c *httpapi.Call, err error) error {
	if c.BodyStalled() {
		return problem.Refuse(problem.AboutRequestTimeout, err)
	}
	var mb *nethttp.MaxBytesError
	if errors.As(err, &mb) {
		return badRequest(errFileTooLarge)
	}
	return badRequest(err)
}

// imageFilter reads the form's filter: blank is none (legacy:
// imageSearchFilter).
func imageFilter(raw string) (dto.AssetFilterDTO, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return dto.AssetFilterDTO{}, nil
	}
	var f dto.AssetFilterDTO
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return dto.AssetFilterDTO{}, err
	}
	return f, nil
}

// formInt reads an integer form field; absent or not an integer is fallback.
func formInt(raw string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return v
}

// ---- answers

// responseOf is the old SearchResponse (legacy: assetquery/search.go:33-74).
func responseOf(res ops.SearchResult, limit, offset int) dto.SearchAssetsResponseDTO {
	visible, media := int(res.TotalVisible), int(res.TotalMediaItems)
	return dto.SearchAssetsResponseDTO{
		TopItems: itemDTOs(res.Top),
		TopResultsMeta: dto.SearchTopResultsMetaDTO{
			Enabled: res.Meta.Enabled, Degraded: res.Meta.Degraded, Reason: res.Meta.Reason,
			SourceTypes: append(httpapi.List[string]{}, res.Meta.SourceTypes...),
		},
		ResultItems: itemDTOs(res.Results), ResultsTotalVisible: &visible, ResultsTotalMediaItems: &media,
		Limit: limit, Offset: offset,
	}
}

func itemDTOs(refs []compose.Ref) httpapi.List[dto.BrowseItemDTO] {
	out := make(httpapi.List[dto.BrowseItemDTO], 0, len(refs))
	for _, r := range refs {
		m := mediaItemDTO(r.Item)
		out = append(out, dto.BrowseItemDTO{Type: "media_item", ID: "media:" + r.Item.ID.String(), MediaItem: &m, BestTsMs: r.BestTs})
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

// statusState reads the catalog's status column as the gallery does: any value
// that is not one of the three states counts as processing.
func statusState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return "processing"
	}
	switch stored.State {
	case "completed", "failed", "processing":
		return stored.State
	}
	return "processing"
}

// assetDTO is the gallery's form of an Asset (legacy: assetquery ToAssetDTO,
// api/assetquery/types.go:106-154).
func assetDTO(a assetstore.Asset) dto.AssetDTO {
	ownerID := int32(a.Owner)
	d := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.ContentID.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, Width: narrow32(a.Width), Height: narrow32(a.Height), Duration: a.Duration,
		UploadTime: a.UploadTime.UTC(), GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude, Rating: narrow32(a.Rating),
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: statusState(a.Status)},
		Colors: dto.ColorsOf(a.Colors),
	}
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		d.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		d.CaptureOffsetMinutes = &v
	}
	liked := a.Liked
	d.Liked = &liked
	if a.SpecificMetadata != "" {
		d.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	return d
}

func mediaItemDTO(m browsestore.MediaItem) dto.BrowseMediaItemDTO {
	d := dto.BrowseMediaItemDTO{
		MediaItemID: m.ID.String(), MediaKind: m.Kind, PrimaryAsset: assetDTO(m.Primary),
		Composition: dto.MediaCompositionDTO{ComponentCount: int(m.ComponentCount), HasRAW: m.HasRAW, HasJPEG: m.HasJPEG, HasEdited: m.HasEdited, HasLiveMotion: m.HasLiveMotion},
	}
	if !m.Stack.IsZero() {
		d.Stack = &dto.StackPreviewDTO{StackID: m.Stack.String(), StackKind: m.StackKind}
	}
	return d
}

func int64p[T ~int | ~int32](v *T) *int64 {
	if v == nil {
		return nil
	}
	n := int64(*v)
	return &n
}

// filterOf is the model's form of the decoded filter, as the gallery's.
func filterOf(f dto.AssetFilterDTO) browse.Filter {
	out := browse.Filter{
		RepositoryID: f.RepositoryID, EventID: f.EventID, AlbumID: int64p(f.AlbumID), Type: f.Type, Types: f.Types,
		OwnerID: int64p(f.OwnerID), Rating: int64p(f.Rating), Liked: f.Liked, LifecycleState: f.LifecycleState,
		CameraModel: f.CameraModel, Lens: f.Lens, PlaceKey: f.PlaceKey, RegionID: f.RegionID, TagName: f.TagName, TagSource: f.TagSource,
		TagNames: f.TagNames, PersonID: int64p(f.PersonID), FolderPath: f.FolderPath, FolderRecursive: f.FolderRecursive,
	}
	if f.MediaItem != nil {
		out.Composition = f.MediaItem.Composition
	}
	if f.Stack != nil {
		out.StackMembership, out.StackKinds = f.Stack.Membership, f.Stack.Kinds
	}
	if f.Filename != nil {
		out.Filename = &browse.Filename{Value: f.Filename.Value, Operator: f.Filename.Operator}
	}
	if f.Date != nil {
		out.Date = &browse.DateRange{From: f.Date.From, To: f.Date.To, FromDateOnly: f.Date.FromDateOnly, ToDateOnly: f.Date.ToDateOnly}
	}
	if f.Location != nil {
		out.Location = &browse.BBox{North: f.Location.North, South: f.Location.South, East: f.Location.East, West: f.Location.West}
	}
	return out
}
