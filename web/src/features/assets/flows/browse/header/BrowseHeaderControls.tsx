import { ArrowUpDown, Ellipsis, ImageUp, SquareMousePointer } from "lucide-react";
import { useMemo, useRef, type ReactNode } from "react";
import {
  Button,
  IconButton,
  mediaQueries,
  Menu,
  MenuItem,
  MenuLabel,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  SegmentedControl,
  useMediaQuery,
} from "@lumilio/ui";
import { BrowseScopeSelect, useBrowseScope } from "@/features/repositories";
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
  /** Toolbar time-jump date pill + Year x Month heatmap popover. */
  timeJump?: (compact: boolean) => ReactNode;
}

const TYPE_VALUES = ["all", "photo", "video", "audio"] as const;
type TypeValue = (typeof TYPE_VALUES)[number];

const toTypeValue = (type: AssetUserFilter["type"]): TypeValue =>
  type === "PHOTO" ? "photo" : type === "VIDEO" ? "video" : type === "AUDIO" ? "audio" : "all";

/**
 * The header's quiet controls, right-aligned: the type switch, then Sort,
 * Repository scope, Filter, and Select. Scanning a Repository is not here; it
 * lives in Storage.
 *
 * On a phone the header keeps one row: Filter and Select become icons, and
 * the type, the sort, the scope, and search by image move into a View menu,
 * in that order. Wrapping the full set filled three rows above the first
 * photograph.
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
  timeJump,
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

  const setType = (next: string) => {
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
  };
  const typeOptions: { value: TypeValue; label: string }[] = [
    { value: "all", label: t("assets.filterTool.common.all", "All") },
    { value: "photo", label: t("assets.typeSwitch.photos", "Photos") },
    { value: "video", label: t("assets.typeSwitch.videos", "Videos") },
    { value: "audio", label: t("assets.typeSwitch.audio", "Audio") },
  ];
  const compact = useMediaQuery(mediaQueries.phone);
  const scope = useBrowseScope();
  const searchByImageInput = onSearchByImage ? (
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
  ) : null;
  const selectLabel = t("assets.assetsPageHeader.selectionMode.label", { defaultValue: "Select" });

  if (compact) {
    return (
      <>
        {timeJump ? timeJump(true) : null}
        <FilterTool
          compact
          initial={inbound}
          onChange={commit}
          autoApply={false}
          lockedFields={lockedFields}
        />
        {!selectHidden ? (
          <IconButton
            label={selectLabel}
            icon={<SquareMousePointer />}
            tooltip={false}
            pressed={selection.enabled}
            onClick={() => selection.setEnabled(!selection.enabled)}
          />
        ) : null}
        <Menu
          align="end"
          trigger={
            <IconButton
              label={t("assets.assetsPageHeader.view", "View")}
              icon={<Ellipsis />}
              tooltip={false}
            />
          }
        >
          {!typeLocked ? (
            <>
              <MenuLabel>{t("assets.filterTool.typeSection.title", "Type")}</MenuLabel>
              <MenuRadioGroup<TypeValue> value={toTypeValue(inbound.type)} onValueChange={setType}>
                {typeOptions.map((option) => (
                  <MenuRadioItem key={option.value} value={option.value}>
                    {option.label}
                  </MenuRadioItem>
                ))}
              </MenuRadioGroup>
              <MenuSeparator />
            </>
          ) : null}
          <MenuLabel>{t("assets.assetsPageHeader.sortLabel", "Sort")}</MenuLabel>
          <MenuRadioGroup<SortByType> value={sortBy} onValueChange={onSortByChange}>
            <MenuRadioItem value="date_captured">
              {t("assets.assetsPageHeader.sortByOptions.dateCaptured", "Date Captured")}
            </MenuRadioItem>
            <MenuRadioItem value="recently_added">
              {t("assets.assetsPageHeader.sortByOptions.recentlyAdded", "Recently Added")}
            </MenuRadioItem>
          </MenuRadioGroup>
          {!scopeHidden && scope.repositories.length > 0 ? (
            <>
              <MenuSeparator />
              <MenuLabel>{t("assets.assetsPageHeader.scope.title", "Gallery scope")}</MenuLabel>
              <MenuRadioGroup<string>
                value={scope.browseRepositoryId || "all"}
                onValueChange={(next) => scope.setBrowseRepositoryId(next === "all" ? null : next)}
              >
                <MenuRadioItem value="all">
                  {t("navbar.repository.all", "All Repositories")}
                </MenuRadioItem>
                {scope.repositories.map((repository) => (
                  <MenuRadioItem key={repository.id} value={repository.id}>
                    {scope.getRepositoryLabel(repository)}
                  </MenuRadioItem>
                ))}
              </MenuRadioGroup>
            </>
          ) : null}
          {onSearchByImage ? (
            <>
              <MenuSeparator />
              <MenuItem icon={<ImageUp />} onSelect={() => fileInputRef.current?.click()}>
                {t("assets.searchByImage.entry", "Search by image…")}
              </MenuItem>
            </>
          ) : null}
        </Menu>
        {searchByImageInput}
      </>
    );
  }

  const sortLabel =
    sortBy === "recently_added"
      ? t("assets.assetsPageHeader.sortByOptions.recentlyAdded", "Recently Added")
      : t("assets.assetsPageHeader.sortByOptions.dateCaptured", "Date Captured");

  return (
    <>
      {timeJump ? timeJump(false) : null}

      {!typeLocked ? (
        <SegmentedControl
          size="sm"
          aria-label={t("assets.filterTool.typeSection.title", "Type")}
          value={toTypeValue(inbound.type)}
          onValueChange={setType}
          options={typeOptions}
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
      {searchByImageInput}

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
          {selectLabel}
        </Button>
      ) : null}
    </>
  );
}
