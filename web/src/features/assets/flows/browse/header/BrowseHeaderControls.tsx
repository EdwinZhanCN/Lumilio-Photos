import { ArrowUpDown, ImageUp, SquareMousePointer } from "lucide-react";
import { useMemo, useRef } from "react";
import {
  Button,
  Menu,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  SegmentedControl,
} from "@lumilio/ui";
import { BrowseScopeSelect } from "@/features/repositories";
import { useI18n } from "@/lib/i18n";
import FilterTool from "../filtering/FilterTool";
import { useAssetSelection } from "../selection/useAssetSelection";
import {
  getConstrainedFilterKeys,
  getConstraintUserFilter,
  normalizeAssetUserFilter,
  stripConstrainedAssetUserFilter,
  type AssetBrowseConstraint,
  type AssetUserFilter,
} from "../../../model/filter";
import { isSearchByImageFile, searchByImageAccept } from "../../../model/visualSearch";
import type { SortByType } from "../../../types";

interface BrowseHeaderControlsProps {
  sortBy: SortByType;
  onSortByChange: (sortBy: SortByType) => void;
  /** The person's applied filters (the constraint is added on top). */
  filter: AssetUserFilter;
  constraint?: AssetBrowseConstraint;
  onFiltersChange: (filter: AssetUserFilter) => void;
  /** The Repository scope select is absent where the view already names a Repository. */
  scopeHidden?: boolean;
  /** Hide Select where the page offers no bulk action. */
  selectHidden?: boolean;
  /**
   * Runs a search with the chosen picture. Given only where Image Semantic Analysis can
   * read a picture; without it the menu entry does not exist.
   */
  onSearchByImage?: (file: File) => void;
}

const TYPE_VALUES = ["all", "photo", "video", "audio"] as const;
type TypeValue = (typeof TYPE_VALUES)[number];

const toTypeValue = (type: AssetUserFilter["type"]): TypeValue =>
  type === "PHOTO" ? "photo" : type === "VIDEO" ? "video" : type === "AUDIO" ? "audio" : "all";

/**
 * The header's quiet controls, right-aligned: the type switch, then Sort,
 * Repository scope, Filter, and Select. Scanning a Repository is not here; it
 * lives in Storage.
 */
export function BrowseHeaderControls({
  sortBy,
  onSortByChange,
  filter,
  constraint,
  onFiltersChange,
  scopeHidden = false,
  selectHidden = false,
  onSearchByImage,
}: BrowseHeaderControlsProps) {
  const { t } = useI18n();
  const fileInputRef = useRef<HTMLInputElement>(null);
  const selection = useAssetSelection();
  const lockedFields = useMemo(
    () => Array.from(getConstrainedFilterKeys(constraint)),
    [constraint],
  );
  const typeLocked = lockedFields.includes("type");
  const inbound = useMemo(
    () => normalizeAssetUserFilter({ ...filter, ...getConstraintUserFilter(constraint) }),
    [constraint, filter],
  );
  const commit = (next: AssetUserFilter) =>
    onFiltersChange(stripConstrainedAssetUserFilter(next, constraint));

  const sortLabel =
    sortBy === "recently_added"
      ? t("assets.assetsPageHeader.sortByOptions.recentlyAdded", "Recently Added")
      : t("assets.assetsPageHeader.sortByOptions.dateCaptured", "Date Captured");

  return (
    <>
      {!typeLocked ? (
        <SegmentedControl
          size="sm"
          aria-label={t("assets.filterTool.typeSection.title", "Type")}
          value={toTypeValue(inbound.type)}
          onValueChange={(next) => {
            const type =
              next === "photo"
                ? "PHOTO"
                : next === "video"
                  ? "VIDEO"
                  : next === "audio"
                    ? "AUDIO"
                    : undefined;
            const { type: _previous, ...rest } = inbound;
            commit(type ? { ...rest, type } : rest);
          }}
          options={[
            { value: "all", label: t("assets.filterTool.common.all", "All") },
            { value: "photo", label: t("assets.typeSwitch.photos", "Photos") },
            { value: "video", label: t("assets.typeSwitch.videos", "Videos") },
            { value: "audio", label: t("assets.typeSwitch.audio", "Audio") },
          ]}
        />
      ) : null}

      <Menu
        align="end"
        trigger={
          <Button variant="ghost" size="sm" leadingIcon={<ArrowUpDown />}>
            {sortLabel}
          </Button>
        }
      >
        <MenuLabel>{t("assets.assetsPageHeader.sortLabel", "Sort")}</MenuLabel>
        <MenuRadioGroup<SortByType> value={sortBy} onValueChange={onSortByChange}>
          <MenuRadioItem value="date_captured">
            {t("assets.assetsPageHeader.sortByOptions.dateCaptured", "Date Captured")}
          </MenuRadioItem>
          <MenuRadioItem value="recently_added">
            {t("assets.assetsPageHeader.sortByOptions.recentlyAdded", "Recently Added")}
          </MenuRadioItem>
        </MenuRadioGroup>
        {onSearchByImage ? (
          <>
            <MenuSeparator />
            <MenuItem icon={<ImageUp />} onSelect={() => fileInputRef.current?.click()}>
              {t("assets.searchByImage.entry", "Search by image…")}
            </MenuItem>
          </>
        ) : null}
      </Menu>
      {onSearchByImage ? (
        <input
          ref={fileInputRef}
          type="file"
          accept={searchByImageAccept}
          hidden
          tabIndex={-1}
          aria-hidden="true"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = "";
            if (file && isSearchByImageFile(file)) onSearchByImage(file);
          }}
        />
      ) : null}

      {!scopeHidden ? <BrowseScopeSelect className="w-44" /> : null}

      <FilterTool
        initial={inbound}
        onChange={commit}
        autoApply={false}
        lockedFields={lockedFields}
      />

      {!selectHidden ? (
        <Button
          variant="ghost"
          size="sm"
          aria-pressed={selection.enabled}
          leadingIcon={<SquareMousePointer />}
          onClick={() => selection.setEnabled(!selection.enabled)}
        >
          {t("assets.assetsPageHeader.selectionMode.label", { defaultValue: "Select" })}
        </Button>
      ) : null}
    </>
  );
}
