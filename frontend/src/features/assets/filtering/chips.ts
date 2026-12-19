// The removable chips of everything narrowing the wall (web/'s
// useBrowseChips): the search query, then each applied filter. PHOTO and
// VIDEO live in the header's switch, so only AUDIO is a type chip.
import { t } from "nsh/i18n";
import type { FilterChip } from "lumilio-ui";
import { ASSET_USER_FILTER_KEYS, isAssetUserFilterFieldActive, normalizeAssetUserFilter, type AssetUserFilter, type AssetUserFilterKey } from "../model/filter";

const compositionLabel = (value: string | undefined) => {
  switch (value) {
    case "contains_raw":
      return t("assets.filterTool.compositionSection.contains_raw");
    case "jpeg_raw":
      return t("assets.filterTool.compositionSection.jpeg_raw");
    case "raw_unpaired":
      return t("assets.filterTool.compositionSection.raw_unpaired");
    case "no_raw":
      return t("assets.filterTool.compositionSection.no_raw");
    default:
      return t("assets.filterTool.compositionSection.live_photo");
  }
};

function stackLabel(filter: AssetUserFilter): string {
  const stack = filter.stack;
  if (stack?.membership === "unstacked") return t("assets.filterTool.stackSection.unstacked");
  if (stack?.kinds?.length === 1) return stack.kinds[0] === "burst" ? t("assets.filterTool.stackSection.burst") : t("assets.filterTool.stackSection.manual");
  return t("assets.filterTool.stackSection.stacked");
}

function dateLabel(filter: AssetUserFilter): string {
  const from = filter.date?.from;
  const to = filter.date?.to;
  if (from && to) return t("assets.assetsPageHeader.activeFilters.dateBetween", { from, to });
  if (from) return t("assets.assetsPageHeader.activeFilters.dateFrom", { from });
  return t("assets.assetsPageHeader.activeFilters.dateTo", { to: to ?? "" });
}

export function chipLabel(filter: AssetUserFilter, key: AssetUserFilterKey): string {
  switch (key) {
    case "type":
      return filter.type === "VIDEO" ? t("assets.filterTool.typeSection.video") : filter.type === "AUDIO" ? t("assets.typeSwitch.audio") : t("assets.filterTool.typeSection.photo");
    case "media_item":
      return compositionLabel(filter.media_item?.composition);
    case "stack":
      return stackLabel(filter);
    case "rating":
      return filter.rating === 0 ? t("assets.filterTool.ratingSection.unrated_title") : t("assets.filterTool.ratingSection.rating_n", { n: filter.rating ?? 0 });
    case "liked":
      return filter.liked ? t("assets.filterTool.likeSection.liked") : t("assets.filterTool.likeSection.unliked");
    case "filename":
      return filter.filename?.value ?? "";
    case "date":
      return dateLabel(filter);
    case "camera_model":
      return filter.camera_model ?? "";
    case "lens":
      return filter.lens ?? "";
    case "tag_names":
      return (filter.tag_names ?? []).join(", ");
    case "location":
      return t("assets.filterTool.locationSection.title");
  }
}

export function browseChips(options: {
  query: string;
  filter: AssetUserFilter;
  onClearQuery: () => void;
  onRemoveFilter: (key: AssetUserFilterKey) => void;
}): FilterChip[] {
  const chips: FilterChip[] = [];
  const query = options.query.trim();
  if (query) {
    chips.push({ key: "query", label: query, onRemove: options.onClearQuery, removeLabel: t("assets.assetsPageHeader.activeFilters.removeQuery", { query }) });
  }
  const normalized = normalizeAssetUserFilter(options.filter);
  for (const key of ASSET_USER_FILTER_KEYS) {
    if ((key === "type" && normalized.type !== "AUDIO") || !isAssetUserFilterFieldActive(normalized, key)) continue;
    const label = chipLabel(normalized, key);
    chips.push({ key, label, onRemove: () => options.onRemoveFilter(key), removeLabel: t("assets.assetsPageHeader.activeFilters.removeNamed", { label }) });
  }
  return chips;
}
