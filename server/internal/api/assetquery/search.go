package assetquery

import (
	"errors"
	"strings"

	"server/internal/assets"
)

// ValidateEnhancementMode accepts an empty, auto, off, or only top-results
// enhancement mode, in any case.
func ValidateEnhancementMode(mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "auto", "off", "only":
		return nil
	default:
		return errors.New("invalid enhancement mode")
	}
}

// RejectSearchStackMode refuses a search that names a stack mode: search
// results are always flat by media item, since a stack collapse would
// reorder relevance.
func RejectSearchStackMode(mode string) error {
	if strings.TrimSpace(mode) != "" {
		return errors.New("stack_mode is not supported for search")
	}
	return nil
}

// SearchResponse is the page of a sectioned search: the top results with
// how they were found, then the results.
func SearchResponse(result assets.SearchBrowseResult, limit, offset int) SearchAssetsResponseDTO {
	resultsTotalVisible := int(result.ResultsTotalVisible)
	resultsTotalMediaItems := int(result.ResultsTotalMediaItems)
	sources := make([]SearchSourceMetaDTO, 0, len(result.TopResultsMeta.Sources))
	for _, source := range result.TopResultsMeta.Sources {
		sources = append(sources, SearchSourceMetaDTO{
			Type:           source.Type,
			Weight:         source.Weight,
			CandidateCount: source.CandidateCount,
			DurationMs:     source.DurationMs,
			Error:          source.Error,
		})
	}
	debug := make([]SearchDebugItemDTO, 0, len(result.TopResultsMeta.Debug))
	for _, item := range result.TopResultsMeta.Debug {
		contributions := make(map[string]SearchDebugContributionDTO, len(item.Contributions))
		for source, contribution := range item.Contributions {
			contributions[source] = SearchDebugContributionDTO{
				Rank:     contribution.Rank,
				Weight:   contribution.Weight,
				RRFScore: contribution.RRFScore,
				RawScore: contribution.RawScore,
			}
		}
		debug = append(debug, SearchDebugItemDTO{AssetID: item.AssetID, Score: item.Score, Contributions: contributions})
	}
	return SearchAssetsResponseDTO{
		TopItems: BrowseItems(result.TopResults),
		TopResultsMeta: SearchTopResultsMetaDTO{
			Enabled:           result.TopResultsMeta.Enabled,
			Degraded:          result.TopResultsMeta.Degraded,
			Reason:            result.TopResultsMeta.Reason,
			SourceTypes:       append([]string{}, result.TopResultsMeta.SourceTypes...),
			CandidateCount:    result.TopResultsMeta.CandidateCount,
			CandidatePoolSize: result.TopResultsMeta.CandidatePoolSize,
			Sources:           sources,
			Debug:             debug,
		},
		ResultItems:            BrowseItems(result.Results),
		ResultsTotalVisible:    &resultsTotalVisible,
		ResultsTotalMediaItems: &resultsTotalMediaItems,
		Limit:                  limit,
		Offset:                 offset,
	}
}
