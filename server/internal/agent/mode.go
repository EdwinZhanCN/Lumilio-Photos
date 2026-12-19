package agent

import (
	"fmt"
	"slices"
)

// Widgets a pin may render through (core/tool_registry.go:96-100).
const (
	WidgetCoverCard  = "cover_card"
	WidgetNumberCard = "number_card"
	WidgetSparkCard  = "spark_card"
	WidgetMosaicCard = "mosaic_card"
)

// IsKnownWidget reports whether view is a registered widget identifier.
func IsKnownWidget(view string) bool {
	switch view {
	case WidgetCoverCard, WidgetNumberCard, WidgetSparkCard, WidgetMosaicCard:
		return true
	}
	return false
}

// modeTools is the tool names the agent sees in a quick-action mode
// (core/tool_registry.go modeToolSets). Free mode, and a mode this table does
// not know, sees every tool.
var modeTools = map[ModeState][]string{
	ModeReview: {"search_music", "show_music", "lookup_music_playlists", "filter_assets", "search_people", "lookup_people",
		"describe", "sample", "rank", "show"},
	ModeOrganize: {"search_music", "show_music", "lookup_music_playlists", "save_music_playlist", "filter_assets",
		"search_semantic", "search_people", "lookup_people", "lookup_albums", "describe", "peek", "combine", "tag_assets",
		"create_album", "add_to_album", "show"},
	ModeAnalyze: {"search_music", "show_music", "lookup_music_playlists", "filter_assets", "search_semantic", "search_text",
		"search_people", "lookup_people", "describe", "inspect", "read_ocr", "peek", "combine", "show"},
	ModeCurate: {"search_music", "show_music", "lookup_music_playlists", "save_music_playlist", "filter_assets",
		"search_semantic", "search_people", "lookup_people", "lookup_albums", "combine", "rank", "top", "sample", "dedupe",
		"describe", "create_album", "add_to_album", "show"},
}

// modeInstructions is the behaviour prompt a mode appends to the base
// instruction (core/tool_registry.go modeInstructionExtras).
var modeInstructions = map[ModeState]string{
	ModeReview: "You are in REVIEW MODE. Help the user review a period of their photography: " +
		"use filter to scope the time range, describe to understand the overall picture, " +
		"sample(spread_over_time) to pick representative photos, then show and give a narrative summary. " +
		"Focus on timeline and memory narrative. Do not organize or modify photos.",
	ModeOrganize: "You are in ORGANIZE MODE. Help the user group and archive photos: " +
		"use filter/describe to understand the full picture, reason about sensible groupings " +
		"(by place/time/people), then use tag_assets to label and create_album to organize. " +
		"Proactively suggest an organization plan and state your intent before each step.",
	ModeAnalyze: "You are in ANALYZE MODE. Help the user discover shooting habits and trends: " +
		"use filter to scope, describe for aggregate distributions (cameras, focal lengths, lenses, " +
		"places, time histogram), inspect for per-photo gear details. " +
		"Give data-driven insights (most-used focal length, peak shooting periods, how gear/lens and " +
		"location choices shift over time) and use show to present supporting photos.",
	ModeCurate: "You are in CURATE MODE. Help the user pick the best photos: " +
		"use filter to build a candidate pool (min_quality_percentile drops the lower aesthetic tier " +
		"of the matched set — e.g. 75 keeps scores at/above that set's p75), rank(quality) to sort " +
		"(quality is based on the SigLIP aesthetic model score 1-10; scores cluster in the 5-7 range " +
		"with median ~5.5-6, 7+ is already a good photo and 8+ is extremely rare), " +
		"dedupe to collapse bursts (keep_per_cluster>1 when the user wants a few frames per burst), " +
		"top to trim. Watch for diversity — avoid burst/duplicate picks. " +
		"Give brief selection rationale, show the result, and offer create_album or add_to_album " +
		"so the shortlist becomes a durable delivery (user must confirm).",
}

// ParseMode is the old IsValidMode: free, or a quick-action mode with a tool
// set (agent_service.go:86-92). Anything else, the empty string included, is
// ErrInvalid (event I invalid-mode, "invalid agent mode %q").
func ParseMode(s string) (ModeState, error) {
	m := ModeState(s)
	if m == ModeFree {
		return m, nil
	}
	if _, ok := modeTools[m]; ok {
		return m, nil
	}
	return "", fmt.Errorf("%w: invalid agent mode %q", ErrInvalid, s)
}

// ModeToolNames is the tool names visible in a mode, or nil when the mode sees
// every tool (free, empty or unknown).
func ModeToolNames(mode ModeState) []string {
	return slices.Clone(modeTools[mode])
}

// ModeHasTool reports whether a tool is visible in the mode; an empty or
// unknown mode sees every tool, so static guidance never names a tool the mode
// filtered out (tool_registry.go ModeHasTool).
func ModeHasTool(mode ModeState, tool string) bool {
	set, ok := modeTools[mode]
	if !ok {
		return true
	}
	return slices.Contains(set, tool)
}

// ModeInstruction is the prompt fragment of a mode, "" for free mode.
func ModeInstruction(mode ModeState) string {
	extra, ok := modeInstructions[mode]
	if !ok {
		return ""
	}
	return "\n" + extra
}
