import { useMemo } from "react";
import type { FilterChip } from "@/components/collection";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import {
  ASSET_USER_FILTER_KEYS,
  isAssetUserFilterFieldActive,
  normalizeAssetUserFilter,
  type AssetUserFilter,
  type AssetUserFilterKey,
  type MediaComposition,
} from "../../../model/filter";

type TFunction = ReturnType<typeof useI18n>["t"];

const COMPOSITION_LABEL_KEYS: Record<MediaComposition, [string, string]> = {
  contains_raw: ["assets.filterTool.compositionSection.contains_raw", "Contains RAW"],
  jpeg_raw: ["assets.filterTool.compositionSection.jpeg_raw", "JPEG + RAW"],
  raw_unpaired: ["assets.filterTool.compositionSection.raw_unpaired", "Unpaired RAW"],
  no_raw: ["assets.filterTool.compositionSection.no_raw", "No RAW"],
  live_photo: ["assets.filterTool.compositionSection.live_photo", "Live Photo"],
};

function stackLabel(filter: AssetUserFilter, t: TFunction): string {
  const stack = filter.stack;
  if (stack?.membership === "unstacked") {
    return t("assets.filterTool.stackSection.unstacked", "Ungrouped");
  }
  if (stack?.kinds?.length === 1) {
    return stack.kinds[0] === "burst"
      ? t("assets.filterTool.stackSection.burst", "Burst")
      : t("assets.filterTool.stackSection.manual", "Manual stack");
  }
  return t("assets.filterTool.stackSection.stacked", "All stacks");
}

function dateLabel(filter: AssetUserFilter, t: TFunction): string {
  const from = filter.date?.from;
  const to = filter.date?.to;
  if (from && to)
    return t("assets.assetsPageHeader.activeFilters.dateBetween", {
      from,
      to,
      defaultValue: "{{from}} to {{to}}",
    });
  if (from)
    return t("assets.assetsPageHeader.activeFilters.dateFrom", {
      from,
      defaultValue: "From {{from}}",
    });
  return t("assets.assetsPageHeader.activeFilters.dateTo", { to, defaultValue: "Until {{to}}" });
}

function chipLabel(filter: AssetUserFilter, key: AssetUserFilterKey, t: TFunction): string {
  switch (key) {
    case "type":
      return filter.type === "VIDEO"
        ? t("assets.filterTool.typeSection.video")
        : filter.type === "AUDIO"
          ? t("assets.typeSwitch.audio", "Audio")
          : t("assets.filterTool.typeSection.photo");
    case "media_item": {
      const composition = filter.media_item?.composition;
      const [labelKey, fallback] = COMPOSITION_LABEL_KEYS[composition!];
      return t(labelKey, fallback);
    }
    case "stack":
      return stackLabel(filter, t);
    case "rating":
      return filter.rating === 0
        ? t("assets.filterTool.ratingSection.unrated_title")
        : t("assets.filterTool.ratingSection.rating_n", { n: filter.rating });
    case "liked":
      return filter.liked
        ? t("assets.filterTool.likeSection.liked")
        : t("assets.filterTool.likeSection.unliked");
    case "filename":
      return filter.filename!.value;
    case "date":
      return dateLabel(filter, t);
    case "camera_model":
      return filter.camera_model!;
    case "lens":
      return filter.lens!;
    case "tag_names":
      return filter.tag_names!.join(", ");
    case "location":
      return t("assets.filterTool.locationSection.title");
  }
}

interface UseBrowseChipsOptions {
  query: string;
  similarAssetId: string;
  /** The name of the picture chosen for "Search by image", or empty. */
  fileName?: string;
  filter: AssetUserFilter;
  /** PHOTO and VIDEO live in the header's type switch; AUDIO is surfaced as a chip. */
  onRemoveFilter: (key: AssetUserFilterKey) => void;
  onClearQuery: () => void;
  onClearSimilar: () => void;
  onClearFile?: () => void;
  /** Clears every chip in one route update. */
  onClearAll: () => void;
}

/**
 * The removable chips of everything narrowing the wall: the query itself, a
 * similar-to asset, and each applied filter.
 */
export function useBrowseChips({
  query,
  similarAssetId,
  fileName = "",
  filter,
  onRemoveFilter,
  onClearQuery,
  onClearSimilar,
  onClearFile,
  onClearAll,
}: UseBrowseChipsOptions): { chips: FilterChip[]; clearAll: () => void } {
  const { t } = useI18n();
  const similarQuery = $api.useQuery(
    "get",
    "/api/v1/assets/{id}",
    { params: { path: { id: similarAssetId } } },
    { enabled: Boolean(similarAssetId) },
  );
  const similarName =
    similarQuery.data?.original_filename ?? t("assets.searchByImageChipFallback", "Selected photo");
  const normalized = useMemo(() => normalizeAssetUserFilter(filter), [filter]);

  const chips = useMemo<FilterChip[]>(() => {
    const result: FilterChip[] = [];
    const trimmedQuery = query.trim();
    if (trimmedQuery) {
      result.push({
        key: "query",
        label: trimmedQuery,
        onRemove: onClearQuery,
        removeLabel: t("assets.assetsPageHeader.activeFilters.removeQuery", {
          query: trimmedQuery,
          defaultValue: "Remove search: {{query}}",
        }),
      });
    }
    if (similarAssetId) {
      result.push({
        key: "similar",
        label: t("assets.assetsPageHeader.activeFilters.similarTo", {
          name: similarName,
          defaultValue: "Similar to {{name}}",
        }),
        onRemove: onClearSimilar,
        removeLabel: t("assets.assetsPageHeader.activeFilters.removeSimilar", {
          name: similarName,
          defaultValue: "Remove similar to {{name}}",
        }),
      });
    }
    if (fileName) {
      result.push({
        key: "file",
        label: t("assets.assetsPageHeader.activeFilters.similarTo", {
          name: fileName,
          defaultValue: "Similar to {{name}}",
        }),
        onRemove: () => onClearFile?.(),
        removeLabel: t("assets.assetsPageHeader.activeFilters.removeSimilar", {
          name: fileName,
          defaultValue: "Remove similar to {{name}}",
        }),
      });
    }
    for (const key of ASSET_USER_FILTER_KEYS) {
      if (
        (key === "type" && normalized.type !== "AUDIO") ||
        !isAssetUserFilterFieldActive(normalized, key)
      ) {
        continue;
      }
      const label = chipLabel(normalized, key, t);
      result.push({
        key,
        label,
        onRemove: () => onRemoveFilter(key),
        removeLabel: t("assets.assetsPageHeader.activeFilters.removeNamed", {
          label,
          defaultValue: "Remove filter: {{label}}",
        }),
      });
    }
    return result;
  }, [
    fileName,
    normalized,
    onClearFile,
    onClearQuery,
    onClearSimilar,
    onRemoveFilter,
    query,
    similarAssetId,
    similarName,
    t,
  ]);

  const clearAll = onClearAll;

  return { chips, clearAll };
}
