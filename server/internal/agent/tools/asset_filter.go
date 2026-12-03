package tools

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"server/internal/agent/core"
	"server/internal/agent/ref"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
)

// AssetFilterInput defines how the LLM calls filter_assets.
type AssetFilterInput struct {
	DateFrom             string   `json:"date_from,omitempty" jsonschema:"description=Start date in YYYY-MM-DD format"`
	DateTo               string   `json:"date_to,omitempty" jsonschema:"description=End date in YYYY-MM-DD format"`
	Type                 string   `json:"type,omitempty" jsonschema:"enum=PHOTO,enum=VIDEO,enum=AUDIO,description=Asset type"`
	Filename             string   `json:"filename,omitempty" jsonschema:"description=Filename substring to search for"`
	Composition          string   `json:"composition,omitempty" jsonschema:"enum=contains_raw,enum=jpeg_raw,enum=raw_unpaired,enum=no_raw,enum=live_photo,description=Filter media items by component composition (e.g. jpeg_raw for JPEG+RAW pairs)"`
	StackMembership      string   `json:"stack_membership,omitempty" jsonschema:"enum=stacked,enum=unstacked,description=Filter media items by presentation-stack membership"`
	StackKinds           []string `json:"stack_kinds,omitempty" jsonschema:"description=Stack kinds to filter by (burst, manual); implies stacked membership"`
	Rating               *int     `json:"rating,omitempty" jsonschema:"description=Filter by exact rating (0-5)"`
	Liked                *bool    `json:"liked,omitempty" jsonschema:"description=Filter for liked/favorited assets"`
	Place                string   `json:"place,omitempty" jsonschema:"description=Place name to match against the library's location clusters (e.g. Kyoto, Tokyo Tower)"`
	Camera               string   `json:"camera,omitempty" jsonschema:"description=Camera model substring (e.g. Nikon Z8)"`
	Lens                 string   `json:"lens,omitempty" jsonschema:"description=Lens model substring"`
	AlbumID              *int     `json:"album_id,omitempty" jsonschema:"description=Filter to assets in this album id"`
	EventID              string   `json:"event_id,omitempty" jsonschema:"description=Stable Event UUID returned by lookup_events"`
	TagNames             []string `json:"tag_names,omitempty" jsonschema:"description=Tag names to filter by (AND semantics — assets must have all listed tags)"`
	MinQualityPercentile *float64 `json:"min_quality_percentile,omitempty" jsonschema:"description=Keep only assets whose SigLIP aesthetic score is at/above this percentile (1-99) of the matched set's scored assets — e.g. 75 keeps the top quartile. Unscored assets are dropped."`
}

// RegisterFilterAssets registers the filter_assets producer: metadata
// conditions in, ref out. The matching media items are materialized eagerly as
// an ordered snapshot of primary asset ids (capture time desc); only the
// receipt reaches the LLM.
func RegisterFilterAssets() {
	info := &schema.ToolInfo{
		Name: "filter_assets",
		Desc: "Find media items by metadata conditions (date range, type, filename, composition, stack membership/kinds, rating, liked, place, camera, lens, album, tags) " +
			"and optionally min_quality_percentile (keep scores at/above that percentile of the matched set; unscored dropped). " +
			"Each logical media item (e.g. a JPEG+RAW pair) counts once. " +
			"Returns a ref: a handle for the matching set. Pass the ref to other tools " +
			"(combine, describe, show, bulk_like_assets, tag_assets, create_album) to work with the set.",
	}

	core.GetRegistry().Register(info, func(ctx context.Context, deps *core.ToolDependencies) (tool.BaseTool, error) {
		return utils.InferTool(info.Name, info.Desc, func(ctx context.Context, input *AssetFilterInput) (*RefToolOutput, error) {
			start := time.Now()
			execID := newExecutionID()
			sendRunning(deps, info.Name, execID, "Filtering assets...", input)

			params, refErr := buildFilterParams(input)
			if refErr != nil {
				sendError(deps, info.Name, execID, start, refErr)
				return errorOutput(refErr), nil
			}

			var rows []uuid.UUID
			var err error
			if strings.TrimSpace(input.EventID) != "" {
				if _, parseErr := uuid.Parse(input.EventID); parseErr != nil {
					refErr := ref.InvalidArgument("event_id is not a UUID")
					sendError(deps, info.Name, execID, start, refErr)
					return errorOutput(refErr), nil
				}
				rows, err = deps.Library.EventAssetIDs(ctx, input.EventID, ref.MaxSnapshotSize+1)
			} else {
				rows, err = deps.Library.FilterAssetIDs(ctx, *params)
			}
			if err != nil {
				refErr := ref.Internal("asset filter query")
				sendError(deps, info.Name, execID, start, refErr)
				return errorOutput(refErr), nil
			}

			truncated := len(rows) > ref.MaxSnapshotSize
			if truncated && strings.TrimSpace(input.EventID) != "" {
				refErr := &ref.Error{
					Code:    ref.CodeEventRefTooLarge,
					Message: fmt.Sprintf("Event contains more than %d displayable assets", ref.MaxSnapshotSize),
					Hint:    "open the Event in the library or narrow it with ordinary filters",
				}
				sendError(deps, info.Name, execID, start, refErr)
				return errorOutput(refErr), nil
			}
			if truncated {
				rows = rows[:ref.MaxSnapshotSize]
			}

			snapshot := copyUUIDs(rows)
			qualityNote := ""
			if input.MinQualityPercentile != nil {
				filtered, note, qErr := applyMinQualityPercentile(ctx, deps, snapshot, *input.MinQualityPercentile)
				if qErr != nil {
					sendError(deps, info.Name, execID, start, qErr)
					return errorOutput(qErr), nil
				}
				snapshot = filtered
				qualityNote = note
			}

			summary := filterSummary(input, len(snapshot), truncated)
			if qualityNote != "" {
				summary += qualityNote
			}
			r, createErr := deps.CreateRef(
				ctx,
				ref.Plan{Op: info.Name, Payload: ref.TypedPayload(input)},
				filterHint(input),
				summary,
				snapshot,
				truncated,
			)
			if createErr != nil {
				sendError(deps, info.Name, execID, start, createErr)
				return errorOutput(createErr), nil
			}
			sendSuccess(deps, info.Name, execID, start, summary, &core.DataPayload{RefID: r.ID, Count: r.Count()})
			return receiptOutput(r, summary), nil
		})
	})
}

func applyMinQualityPercentile(
	ctx context.Context,
	deps *core.ToolDependencies,
	snapshot []uuid.UUID,
	percentile float64,
) ([]uuid.UUID, string, *ref.Error) {
	if percentile < 1 || percentile > 99 {
		return nil, "", ref.InvalidArgument(
			fmt.Sprintf("min_quality_percentile %v is out of range 1-99", percentile))
	}
	if len(snapshot) == 0 {
		return snapshot, "", nil
	}

	rows, err := deps.Library.AestheticScores(ctx, snapshot)
	if err != nil {
		return nil, "", ref.Internal("quality score query")
	}
	scoreOf := make(map[uuid.UUID]float32, len(rows))
	for _, row := range rows {
		scoreOf[row.AssetID] = float32(row.Score)
	}

	kept, cut, scored := keepAtOrAboveQualityPercentile(snapshot, scoreOf, percentile)
	if scored == 0 {
		return kept, " (no aesthetic scores in matched set — quality filter dropped all)", nil
	}
	note := fmt.Sprintf(" (min_quality_percentile=%.0f → cut≥%.2f over %d scored, kept %d)",
		percentile, cut, scored, len(kept))
	return kept, note, nil
}

func buildFilterParams(input *AssetFilterInput) (*repo.GetMediaItemRefsUnifiedParams, *ref.Error) {
	// Fetch one row past the cap so truncation is detectable.
	params := repo.GetMediaItemRefsUnifiedParams{Limit: ref.MaxSnapshotSize + 1}

	if input.DateFrom != "" {
		t, err := time.Parse("2006-01-02", input.DateFrom)
		if err != nil {
			return nil, ref.InvalidArgument(fmt.Sprintf("date_from %q is not YYYY-MM-DD", input.DateFrom))
		}
		params.DateFrom = dbtypes.NewTimestamp(t)
	}
	if input.DateTo != "" {
		t, err := time.Parse("2006-01-02", input.DateTo)
		if err != nil {
			return nil, ref.InvalidArgument(fmt.Sprintf("date_to %q is not YYYY-MM-DD", input.DateTo))
		}
		// Inclusive end of day.
		t = t.Add(24*time.Hour - time.Nanosecond)
		params.DateTo = dbtypes.NewTimestamp(t)
	}
	if input.Type != "" {
		assetType := strings.ToUpper(strings.TrimSpace(input.Type))
		switch assetType {
		case "PHOTO", "VIDEO", "AUDIO":
			params.AssetType = &assetType
		default:
			return nil, ref.InvalidArgument(fmt.Sprintf("type %q is not one of PHOTO, VIDEO, AUDIO", input.Type))
		}
	}
	if input.Filename != "" {
		operator := "contains"
		params.FilenameVal = &input.Filename
		params.FilenameOperator = &operator
	}
	if input.Composition != "" {
		composition := strings.ToLower(strings.TrimSpace(input.Composition))
		switch composition {
		case "contains_raw", "jpeg_raw", "raw_unpaired", "no_raw", "live_photo":
			params.Composition = composition
		default:
			return nil, ref.InvalidArgument(fmt.Sprintf("composition %q is not one of contains_raw, jpeg_raw, raw_unpaired, no_raw, live_photo", input.Composition))
		}
	}
	membership := strings.ToLower(strings.TrimSpace(input.StackMembership))
	if membership != "" {
		switch membership {
		case "stacked", "unstacked":
			params.StackMembership = membership
		default:
			return nil, ref.InvalidArgument(fmt.Sprintf("stack_membership %q is not one of stacked, unstacked", input.StackMembership))
		}
	}
	if len(input.StackKinds) > 0 {
		if membership == "unstacked" {
			return nil, ref.InvalidArgument("stack_membership=unstacked excludes stack_kinds")
		}
		kinds := make([]string, 0, len(input.StackKinds))
		for _, raw := range input.StackKinds {
			kind := strings.ToLower(strings.TrimSpace(raw))
			if kind == "" {
				continue
			}
			if !assetmeta.StackKind(kind).Valid() {
				return nil, ref.InvalidArgument(fmt.Sprintf("stack kind %q is not one of burst, manual", raw))
			}
			kinds = append(kinds, kind)
		}
		if len(kinds) > 0 {
			params.StackKinds = dbtypes.StringsJSONParam(kinds)
		}
	}
	if input.Rating != nil {
		if *input.Rating < 0 || *input.Rating > 5 {
			return nil, ref.InvalidArgument(fmt.Sprintf("rating %d is out of range 0-5", *input.Rating))
		}
		rating := int32(*input.Rating)
		params.Rating = &rating
	}
	if input.Liked != nil {
		params.Liked = input.Liked
	}
	if input.Place != "" {
		params.Place = &input.Place
	}
	if input.Camera != "" {
		params.CameraModel = &input.Camera
	}
	if input.Lens != "" {
		params.LensModel = &input.Lens
	}
	if input.AlbumID != nil {
		if *input.AlbumID <= 0 {
			return nil, ref.InvalidArgument(fmt.Sprintf("album_id %d is not positive", *input.AlbumID))
		}
		albumID := int32(*input.AlbumID)
		params.AlbumID = &albumID
	}
	if len(input.TagNames) > 0 {
		params.TagNames = dbtypes.StringsJSONParam(input.TagNames)
	}
	return &params, nil
}

// filterHint derives the ref id mnemonic from the most distinctive condition.
func filterHint(input *AssetFilterInput) string {
	switch {
	case input.Place != "":
		return input.Place
	case input.Camera != "":
		return input.Camera
	case input.Lens != "":
		return input.Lens
	case input.AlbumID != nil:
		return fmt.Sprintf("album%d", *input.AlbumID)
	case input.Filename != "":
		return input.Filename
	case input.Composition != "":
		return input.Composition
	case len(input.StackKinds) > 0:
		return input.StackKinds[0]
	case input.DateFrom != "" && len(input.DateFrom) >= 4:
		return input.DateFrom[:4]
	case input.Type != "":
		return strings.ToLower(input.Type)
	case input.Liked != nil && *input.Liked:
		return "liked"
	case len(input.TagNames) > 0:
		return input.TagNames[0]
	case input.MinQualityPercentile != nil:
		return "quality"
	default:
		return "filter"
	}
}

func filterPlanParams(input *AssetFilterInput) map[string]string {
	params := map[string]string{}
	if input.DateFrom != "" {
		params["date_from"] = input.DateFrom
	}
	if input.DateTo != "" {
		params["date_to"] = input.DateTo
	}
	if input.Type != "" {
		params["type"] = input.Type
	}
	if input.Filename != "" {
		params["filename"] = input.Filename
	}
	if input.Composition != "" {
		params["composition"] = input.Composition
	}
	if input.StackMembership != "" {
		params["stack_membership"] = input.StackMembership
	}
	if len(input.StackKinds) > 0 {
		params["stack_kinds"] = strings.Join(input.StackKinds, ",")
	}
	if input.Rating != nil {
		params["rating"] = fmt.Sprintf("%d", *input.Rating)
	}
	if input.Liked != nil {
		params["liked"] = fmt.Sprintf("%t", *input.Liked)
	}
	if input.Place != "" {
		params["place"] = input.Place
	}
	if input.Camera != "" {
		params["camera"] = input.Camera
	}
	if input.Lens != "" {
		params["lens"] = input.Lens
	}
	if input.AlbumID != nil {
		params["album_id"] = fmt.Sprintf("%d", *input.AlbumID)
	}
	if len(input.TagNames) > 0 {
		params["tag_names"] = strings.Join(input.TagNames, ",")
	}
	if input.MinQualityPercentile != nil {
		params["min_quality_percentile"] = strconv.FormatFloat(*input.MinQualityPercentile, 'f', -1, 64)
	}
	return params
}

func filterSummary(input *AssetFilterInput, count int, truncated bool) string {
	params := filterPlanParams(input)
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	conditions := make([]string, 0, len(keys))
	for _, key := range keys {
		conditions = append(conditions, key+"="+params[key])
	}
	clause := strings.Join(conditions, ", ")
	if clause == "" {
		clause = "no conditions"
	}
	summary := fmt.Sprintf("filter(%s) → %d media items", clause, count)
	if count == 0 {
		summary += " (empty set)"
	}
	if truncated {
		summary += fmt.Sprintf(" (truncated at %d)", ref.MaxSnapshotSize)
	}
	return summary
}
