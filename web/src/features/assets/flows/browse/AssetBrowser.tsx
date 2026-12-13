import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ArrowLeft, CornerUpLeft } from "lucide-react";
import { Link, useLocation, useParams } from "react-router-dom";
import { Alert, Button, Spinner, type IconName } from "@lumilio/ui";
import {
  EmptyState,
  CollectionState,
  FilterChips,
  type CollectionStatus,
} from "@/components/collection";
import { PageHeader, TablePage } from "@/components/page";
import { usePreference } from "@/lib/preferences/preferences";
import type { AssetsBulkActionId, AssetsBulkActionInput } from "@/lib/assets/bulkActions";
import { useI18n } from "@/lib/i18n";
import AssetViewer from "../viewer/AssetViewer";
import JustifiedGallery from "./gallery/JustifiedGallery/JustifiedGallery";
import SquareGallery from "./gallery/SquareGallery/SquareGallery";
import PhotosLoadingSkeleton from "./gallery/LoadingSkeleton";
import { BrowseHeaderControls } from "./header/BrowseHeaderControls";
import { AssetsSelectionBar } from "./header/AssetsSelectionBar";
import { useBrowseChips } from "./header/useBrowseChips";
import { ScrollDateHint, TimeJumpControl, useWallMonthTracker } from "./ruler/TimeJumpControl";
import { useAssetBrowserNavigation } from "./selection/AssetBrowserScope";
import { useAssetSelection } from "./selection/useAssetSelection";
import { useAssetBrowser } from "./useAssetBrowser";
import { useBrowseSelectionContext } from "./useBrowseSelectionContext";
import { usePinAssetsView } from "../../api/usePinAssetsView";
import { useTimelineHistogram, type TimelineBucket } from "../../api/useTimelineHistogram";
import { ALL_ASSET_TYPES, DEFAULT_ASSET_TYPES } from "../../api/assetViewModel";
import { findBrowseItemIndexByAssetId } from "../../model/browseItems";
import { parseMonthKey } from "../../model/timelineRuler";
import {
  countActiveAssetUserFilters,
  mergeAssetFilters,
  type AssetBrowseConstraint,
  type AssetUserFilterKey,
} from "../../model/filter";
import { classifySearchError } from "../../model/visualSearch";
import { useAssetBrowseRouteState } from "./useAssetBrowseRouteState";
import { useBrowseScope } from "@/features/repositories";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";

type PinNavigationOrigin = {
  from?: string;
  fromLabel?: string;
};

export type AssetBrowserProps = {
  title?: string;
  /** Retired: no icon sits beside a page title. Accepted so existing callers keep compiling. */
  icon?: ReactNode;
  constraint?: AssetBrowseConstraint;
  bulkActions?: AssetsBulkActionInput;
  hiddenBulkActions?: readonly AssetsBulkActionId[];
  viewKey?: string;
  /** When set, the gallery switches to pin-driven mode and hydrates assets
   * from the saved agent result (pin) instead of the normal browse view. */
  pinId?: string;
  /** Content above the wall inside its scroll area (a hold notice, an Event's route strip). */
  hero?: ReactNode;
  /** Whether search (the query chip and the search view) is available. Off for views
   * whose data source can't be searched. */
  searchEnabled?: boolean;
  /** Main-library-only bridge from the retired persisted browse store to URL state. */
  migrateLegacyState?: boolean;
  /** One line of facts under the title (Trash states its retention here). */
  facts?: ReactNode;
  /** Extra quiet controls in the header row, after the browse controls. */
  headerActions?: ReactNode;
  /** Replaces the sentence of the empty state. */
  emptyState?: { title: string; sentence: string; icon?: IconName };
  /** Include audio assets in the default unfiltered view (e.g. Trash, Missing, Folders). */
  includeAudio?: boolean;
  /**
   * The page already has a `TablePage` header (an Album, a Tag, a Folder): the
   * browser then renders only its controls row and the wall, filling the page's
   * content area, and its own title and count are not drawn.
   */
  embedded?: boolean;
};

export function AssetBrowser({
  title,
  constraint,
  bulkActions,
  hiddenBulkActions,
  viewKey,
  pinId,
  hero,
  searchEnabled = true,
  migrateLegacyState = false,
  facts,
  headerActions,
  emptyState: emptyStateOverride,
  includeAudio = false,
  embedded = false,
}: AssetBrowserProps = {}) {
  const { assetId } = useParams<{ assetId: string }>();
  const location = useLocation();
  const pinOrigin = (location.state ?? null) as PinNavigationOrigin | null;
  const { openViewer, replaceViewerAsset, closeViewer } = useAssetBrowserNavigation();
  const { t, i18n } = useI18n();
  const locale = i18n.resolvedLanguage || i18n.language;
  const [assetPage] = usePreference("assetPage");
  const isPinMode = Boolean(pinId);
  const selection = useAssetSelection();
  const { scopedRepositoryId } = useBrowseScope();
  const { capabilities } = useCapabilities();
  const semanticConfigured = Boolean(capabilities?.ml.tasks.semanticTextEmbed.enabled);
  const imageEmbed = capabilities?.ml.tasks.clipImageEmbed;
  // A picture can be a query only while Image Semantic Analysis is on and reachable.
  const imageSearchAvailable = Boolean(imageEmbed?.enabled && imageEmbed.available);
  // The picture chosen for "Search by image": it cannot live in the URL, so it is the page's own state.
  const [fileQuery, setFileQuery] = useState<File | null>(null);
  const [jumpState, setJumpState] = useState<{ offset: number; month: string } | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);

  const {
    query: searchQuery,
    similarAssetId: similarFromRoute,
    sort: sortBy,
    filter: userFilter,
    setQuery,
    setSimilarAssetId,
    setSort,
    applyFilter,
    clearNarrowing,
  } = useAssetBrowseRouteState({ migrateLegacyState });
  const similarAssetId = similarFromRoute ?? "";
  const isCarouselOpen = Boolean(assetId);
  const activeFileQuery = searchEnabled && !pinId && imageSearchAvailable ? fileQuery : null;
  const isSearchActive =
    searchEnabled &&
    (searchQuery.trim().length > 0 || similarAssetId.length > 0 || activeFileQuery !== null);
  const hasActiveFilters = countActiveAssetUserFilters(userFilter) > 0;
  const handleViewerNavigate = useCallback(
    (nextAssetId: string) => {
      // Swiper can emit a slide change while synchronizing its initial slide
      // to the asset already represented by the route. Avoid rewriting that
      // same URL because it may carry semantic playback state such as t_ms.
      if (nextAssetId === assetId) return;
      replaceViewerAsset(nextAssetId);
    },
    [assetId, replaceViewerAsset],
  );

  const currentLayout = assetPage.layout;
  const compactColumns = assetPage.columns;
  const GalleryComponent = currentLayout === "compact" ? SquareGallery : JustifiedGallery;

  const timelineFilter = useMemo(
    () =>
      mergeAssetFilters(userFilter, {
        ...constraint,
        repository_id: constraint?.repository_id ?? scopedRepositoryId,
      }),
    [constraint, scopedRepositoryId, userFilter],
  );
  const timelineResetKey = useMemo(
    () => JSON.stringify([timelineFilter, sortBy, isSearchActive, pinId ?? ""]),
    [isSearchActive, pinId, sortBy, timelineFilter],
  );
  useEffect(() => {
    setJumpState(null);
  }, [timelineResetKey]);

  const pinView = usePinAssetsView(pinId, {
    sortBy,
    constraint,
    userFilter,
    viewKey,
    searchQuery,
    searchEnabled,
  });
  const defaultTypes = includeAudio ? ALL_ASSET_TYPES : DEFAULT_ASSET_TYPES;
  const standardView = useAssetBrowser({
    withGroups: true,
    types: defaultTypes,
    sortBy,
    startOffset: jumpState?.offset ?? 0,
    constraint,
    userFilter,
    searchQuery: searchEnabled ? searchQuery : "",
    similarAssetId: searchEnabled ? similarAssetId : "",
    fileQuery: activeFileQuery,
    viewKey,
    disabled: isPinMode,
  });

  // Pin mode hydrates from a saved agent result; otherwise the standard browse
  // view scoped by the page constraint.
  const activeView = isPinMode ? pinView : standardView;
  const {
    assets: allAssets,
    browseGroups,
    browseItems: activeBrowseItems,
    browseAssets: activeBrowseAssets,
    isLoading: isFetching,
    isLoadingMore: isFetchingNextPage,
    fetchMore: fetchNextPage,
    refetch: refetchView,
    hasMore: hasNextPage,
    isFetched: hasFetchedOnce,
    error,
    pageInfo,
  } = activeView;
  const searchErrorKind = error ? classifySearchError(error) : null;

  // The picture, a typed query, and a similar-to asset are one search each: a new one replaces the last.
  useEffect(() => {
    if (searchQuery.trim() || similarAssetId) setFileQuery(null);
  }, [searchQuery, similarAssetId]);
  const searchByImage = useCallback(
    (file: File) => {
      if (searchQuery.trim()) setQuery("");
      else if (similarAssetId) setSimilarAssetId(null);
      setFileQuery(file);
    },
    [searchQuery, setQuery, setSimilarAssetId, similarAssetId],
  );
  const clearAllNarrowing = useCallback(() => {
    setFileQuery(null);
    clearNarrowing();
  }, [clearNarrowing]);

  const handleLoadMore = useCallback(() => {
    if (hasNextPage && !isFetchingNextPage) {
      void fetchNextPage();
    }
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);

  // Gallery selection becomes agent context. Selection state stores browse item
  // ids; resolve them to asset UUIDs before the chat request snapshots context.
  useBrowseSelectionContext(activeBrowseItems);

  const searchView = activeView;
  const topResultsMeta = searchView.topResultsMeta;
  const topGroups = isSearchActive ? searchView.topResultsBrowseGroups : [];
  // The best matches become a taller first row only when the Server marks the cut
  // (semantic search is enabled and answered); otherwise the wall is plain.
  const bestMatchesMarked =
    isSearchActive &&
    topResultsMeta.enabled &&
    !topResultsMeta.degraded &&
    currentLayout !== "compact" &&
    topGroups.length > 0;
  const wallGroups = useMemo(
    () => (isSearchActive ? [...topGroups, ...searchView.resultBrowseGroups] : browseGroups),
    [browseGroups, isSearchActive, searchView.resultBrowseGroups, topGroups],
  );
  const hasItems = isSearchActive ? activeBrowseItems.length > 0 : allAssets.length > 0;

  // The viewer's slide is derived while rendering. Set from an effect, it
  // mounted Swiper on slide 0 and then slid it across the wall to the asset.
  const slideIndex = useMemo(
    () => (assetId ? findBrowseItemIndexByAssetId(activeBrowseItems, assetId) : -1),
    [activeBrowseItems, assetId],
  );
  const isLocatingAsset = isCarouselOpen && hasFetchedOnce && slideIndex < 0;

  // An asset that is not loaded yet is looked for page by page; one that is
  // not in the collection at all closes the viewer.
  useEffect(() => {
    if (!isLocatingAsset || isFetching || isFetchingNextPage) return;
    if (hasNextPage) {
      void fetchNextPage();
      return;
    }
    const timer = setTimeout(() => closeViewer(), 500);
    return () => clearTimeout(timer);
  }, [isLocatingAsset, hasNextPage, isFetching, isFetchingNextPage, fetchNextPage, closeViewer]);

  const pinHeader = useMemo(() => {
    if (!isPinMode) return { title: undefined, facts: undefined };
    const pin = pinView.pin;
    const sentences: string[] = [];
    if (pin?.mode) {
      sentences.push(
        pin.mode === "live"
          ? t("assets.pin.factsLive", {
              count: pin.count ?? 0,
              defaultValue: "A live result of {{count}} assets.",
            })
          : t("assets.pin.factsFrozen", {
              count: pin.count ?? 0,
              defaultValue: "A frozen result of {{count}} assets.",
            }),
      );
    }
    const summary = pin?.summary?.trim();
    if (summary) sentences.push(summary);
    return {
      title: pin?.title || t("assets.pin.defaultTitle", { defaultValue: "Agent result" }),
      facts: sentences.length > 0 ? sentences.join(" ") : undefined,
    };
  }, [isPinMode, pinView.pin, t]);

  const removeFilter = useCallback(
    (key: AssetUserFilterKey) => {
      const { [key]: _removed, ...rest } = userFilter;
      applyFilter(rest);
    },
    [applyFilter, userFilter],
  );
  const { chips, clearAll } = useBrowseChips({
    query: searchEnabled ? searchQuery : "",
    similarAssetId: searchEnabled ? similarAssetId : "",
    fileName: activeFileQuery?.name ?? "",
    filter: userFilter,
    onRemoveFilter: removeFilter,
    onClearQuery: () => setQuery(""),
    onClearSimilar: () => setSimilarAssetId(null),
    onClearFile: () => setFileQuery(null),
    onClearAll: clearAllNarrowing,
  });

  const histogram = useTimelineHistogram({
    filter: timelineFilter,
    sortBy,
    types: defaultTypes,
    disabled: isPinMode || isSearchActive,
  });
  const wallMonth = useWallMonthTracker(scrollRef, wallGroups, sortBy, activeBrowseItems.length);
  const activeMonth = wallMonth.activeMonth ?? jumpState?.month ?? null;

  const handleJumpToMonth = useCallback(
    (bucket: TimelineBucket) => {
      const currentStart = jumpState?.offset ?? 0;
      if (bucket.offset >= currentStart) {
        const loadedSection = wallMonth.sections.find(
          (entry) => entry.month && entry.month <= bucket.month,
        );
        if (loadedSection && scrollRef.current) {
          scrollRef.current.scrollTo({
            top: Math.max(0, loadedSection.top),
            behavior: "smooth",
          });
          return;
        }
      }
      setJumpState(bucket.offset > 0 ? { offset: bucket.offset, month: bucket.month } : null);
      scrollRef.current?.scrollTo({ top: 0 });
    },
    [jumpState?.offset, wallMonth.sections],
  );

  const handleJumpToLatest = useCallback(() => {
    setJumpState(null);
    scrollRef.current?.scrollTo({ top: 0, behavior: "smooth" });
  }, []);

  const jumpedMonthLabel = useMemo(() => {
    if (!jumpState) return null;
    const parsed = parseMonthKey(jumpState.month);
    if (!parsed) return jumpState.month;
    return new Intl.DateTimeFormat(locale || undefined, {
      month: "long",
      year: "numeric",
      timeZone: "UTC",
    }).format(new Date(Date.UTC(parsed.year, parsed.monthNumber - 1, 1)));
  }, [jumpState, locale]);

  const emptyCopy = useMemo<{ title: string; sentence: string; icon?: IconName }>(() => {
    if (emptyStateOverride) return emptyStateOverride;
    return {
      title: t("assets.all.emptyTitle"),
      sentence: t("assets.all.emptyDescription"),
    };
  }, [emptyStateOverride, t]);
  const filteredEmptyCopy = useMemo(() => {
    const visual = similarAssetId.length > 0 || activeFileQuery !== null;
    if (visual && searchErrorKind === "embedding_missing") {
      return {
        title: t("assets.all.emptySimilarMissingTitle", "Not analyzed yet"),
        sentence: t(
          "assets.all.emptySimilarMissingDescription",
          "This asset has no Image Semantic Analysis embedding yet.",
        ),
      };
    }
    if (visual && searchErrorKind === "unavailable") {
      return {
        title: t("assets.all.emptySimilarUnavailableTitle", "Image Semantic Analysis unavailable"),
        sentence: t(
          "assets.all.emptySimilarUnavailableDescription",
          "Visual search is temporarily unavailable.",
        ),
      };
    }
    if (visual && searchErrorKind === "invalid_image") {
      return {
        title: t("assets.all.emptySimilarInvalidTitle", "Unsupported image"),
        sentence: t(
          "assets.all.emptySimilarInvalidDescription",
          "That file could not be used as a search image.",
        ),
      };
    }
    if (visual) {
      return {
        title: t("assets.all.emptySimilarTitle", "No similar media"),
        sentence: t("assets.all.emptySimilarDescription", "Nothing similar enough was found."),
      };
    }
    if (isSearchActive) {
      return {
        title: t("assets.all.emptySearchTitle"),
        sentence: t("assets.all.emptySearchDescription"),
      };
    }
    return {
      title: t("assets.all.emptyFilteredTitle"),
      sentence: t("assets.all.emptyFilteredDescription"),
    };
  }, [activeFileQuery, isSearchActive, searchErrorKind, similarAssetId.length, t]);

  // Pin expired/deleted: the metadata lookup failed (typically 404). Retry
  // can't recover a missing pin, so offer a way back to Pinboard instead.
  if (isPinMode && pinView.isExpired) {
    return (
      <EmptyState
        className="px-6"
        icon="pinboard"
        title={t("assets.pin.expired")}
        action={
          <Button
            variant="outline"
            leadingIcon={<ArrowLeft />}
            render={<Link to={pinOrigin?.from ?? "/collections/pinboard"} />}
          >
            {pinOrigin?.fromLabel ?? t("assets.pin.backToPinboard", "Back to Pinboard")}
          </Button>
        }
      />
    );
  }

  const status: CollectionStatus =
    error && !hasItems
      ? "error"
      : (isFetching || !hasFetchedOnce) && !hasItems
        ? "loading"
        : !hasItems
          ? isSearchActive || hasActiveFilters
            ? "filtered-empty"
            : "empty"
          : "ready";

  const errorMessage =
    searchErrorKind === "embedding_missing"
      ? t(
          "assets.all.emptySimilarMissingDescription",
          "This asset has no Image Semantic Analysis embedding yet.",
        )
      : searchErrorKind === "unavailable"
        ? t(
            "assets.all.emptySimilarUnavailableDescription",
            "Visual search is temporarily unavailable.",
          )
        : searchErrorKind === "invalid_image"
          ? t(
              "assets.all.emptySimilarInvalidDescription",
              "That file could not be used as a search image.",
            )
          : isSearchActive
            ? t("search.error", {
                defaultValue: "Search is temporarily unavailable. Try again in a moment.",
              })
            : t("assets.all.load_error", {
                defaultValue: "Failed to load photos. Check your connection and try again.",
              });

  const wall = (
    <CollectionState
      status={status}
      loading={<PhotosLoadingSkeleton />}
      empty={
        <EmptyState
          icon={emptyCopy.icon ?? "assets"}
          title={emptyCopy.title}
          sentence={emptyCopy.sentence}
        />
      }
      filteredEmpty={{
        onClear: clearAllNarrowing,
        title: filteredEmptyCopy.title,
        sentence: filteredEmptyCopy.sentence,
      }}
      error={{
        message: errorMessage,
        onRetry: () => void refetchView(),
      }}
    >
      {isSearchActive && semanticConfigured && topResultsMeta.degraded ? (
        <Alert tone="warning" className="mb-4">
          {t("search.semanticUnavailable", {
            defaultValue:
              "Semantic search is temporarily unavailable; results may be less complete.",
          })}
        </Alert>
      ) : null}
      {error && hasItems ? (
        <Alert tone="warning" className="mb-4">
          {errorMessage}
        </Alert>
      ) : null}
      {jumpState && jumpedMonthLabel && !isSearchActive && !isPinMode ? (
        <div
          className="mb-3 flex items-center justify-between gap-2 rounded-md border border-border bg-bg-sunken px-3 py-1.5"
          data-testid="time-jump-banner"
        >
          <span className="text-caption text-fg-muted tabular-nums">
            {t("assets.timeJump.viewingFrom", {
              month: jumpedMonthLabel,
              defaultValue: "Viewing from {{month}}",
            })}
          </span>
          <Button
            size="sm"
            variant="ghost"
            leadingIcon={<CornerUpLeft className="size-3.5" />}
            onClick={handleJumpToLatest}
          >
            {t("assets.timeJump.backToLatest", "Back to latest")}
          </Button>
        </div>
      ) : null}
      <GalleryComponent
        key={`${isSearchActive ? "search" : "browse"}:${currentLayout}`}
        browseGroups={wallGroups}
        openCarousel={openViewer}
        onLoadMore={handleLoadMore}
        hasMore={hasNextPage}
        isLoadingMore={isFetchingNextPage}
        isLoading={isFetching && !hasItems}
        columns={compactColumns}
        bestMatchGroupKey={bestMatchesMarked ? "search:top_results" : undefined}
      />
      {!hasNextPage && hasItems ? (
        <p className="pb-6 text-caption text-fg-subtle">{t("assets.all.end_of_results")}</p>
      ) : null}
    </CollectionState>
  );

  const controls = (
    <BrowseHeaderControls
      sortBy={sortBy}
      onSortByChange={setSort}
      filter={userFilter}
      constraint={constraint}
      onFiltersChange={applyFilter}
      scopeHidden={constraint?.repository_id !== undefined}
      onSearchByImage={
        searchEnabled && !isPinMode && imageSearchAvailable ? searchByImage : undefined
      }
      timeJump={
        histogram.status === "ready"
          ? (compact) => (
              <TimeJumpControl
                histogram={histogram}
                activeMonth={activeMonth}
                jumpedToLatest={jumpState === null}
                compact={compact}
                shortcutEnabled={!isCarouselOpen}
                onJumpToMonth={handleJumpToMonth}
                onJumpToLatest={handleJumpToLatest}
              />
            )
          : undefined
      }
    />
  );
  const selectionBar = selection.enabled ? (
    <AssetsSelectionBar
      browseItems={activeBrowseItems}
      bulkActions={bulkActions}
      hiddenBulkActions={hiddenBulkActions}
    />
  ) : undefined;
  const factsLine = isPinMode ? pinHeader.facts : facts;
  // One sentence of facts sits under the header row, across the page's full width.
  const chipRow =
    chips.length > 0 || factsLine ? (
      <div className="flex flex-col gap-2">
        {factsLine ? <p className="text-body text-fg-muted">{factsLine}</p> : null}
        {chips.length > 0 ? <FilterChips chips={chips} onClearAll={clearAll} /> : null}
      </div>
    ) : undefined;

  const body = (
    <div className="relative min-h-0 flex-1">
      <div
        ref={scrollRef}
        className="h-full overflow-x-hidden overflow-y-auto px-4 sm:px-6"
        data-testid="asset-wall"
      >
        {hero}
        {wall}
      </div>
      <ScrollDateHint
        month={activeMonth}
        visible={wallMonth.scrolling}
        fraction={wallMonth.scrollFraction}
      />
    </div>
  );

  // "n of m" is shown only when the whole collection's size is known. A search's total
  // leaves out its best matches, so it cannot place an asset there.
  const total = pageInfo.total;
  const viewerPosition =
    !isSearchActive && typeof total === "number" && slideIndex >= 0 && slideIndex < total
      ? { index: slideIndex, total }
      : undefined;

  // The viewer mounts only once it knows its slide, so it opens on it.
  // The viewer mounts only once it knows its slide, so it opens on it.
  const viewer = isCarouselOpen ? (
    activeBrowseAssets.length > 0 && slideIndex >= 0 ? (
      <AssetViewer
        photos={activeBrowseAssets}
        initialSlide={slideIndex}
        slideIndex={slideIndex}
        onClose={closeViewer}
        onNavigate={handleViewerNavigate}
        position={viewerPosition}
      />
    ) : (
      <div className="fixed inset-0 z-lightbox flex items-center justify-center bg-media-black">
        <div className="flex flex-col items-start gap-2 text-on-media">
          <p className="flex items-center gap-2 text-body">
            <Spinner label={null} />
            {isLocatingAsset ? t("assets.all.locating_asset") : t("assets.all.loading_assets")}
          </p>
          {isLocatingAsset ? (
            <p className="text-caption text-on-media-muted">
              {hasNextPage
                ? t("assets.all.loading_more_data")
                : t("assets.all.asset_not_available")}
            </p>
          ) : null}
        </div>
      </div>
    )
  ) : null;

  if (embedded) {
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <div className="shrink-0 px-4 pb-3 sm:px-6">
          {selectionBar ?? (
            <div className="flex flex-wrap items-center justify-start gap-1.5 sm:justify-end">
              {controls}
              {headerActions}
            </div>
          )}
        </div>
        {chipRow ? <div className="shrink-0 px-4 pb-3 sm:px-6">{chipRow}</div> : null}
        {body}
        {viewer}
      </div>
    );
  }

  return (
    <>
      <TablePage
        scroll="content"
        header={
          <PageHeader
            title={isPinMode ? pinHeader.title : (title ?? t("assets.all.title", "Assets"))}
            count={pageInfo.total}
            actions={
              // On a phone the controls collapse to icons and a View menu, so the
              // header stays one row (BrowseHeaderControls).
              <div className="flex items-center gap-1 sm:flex-wrap sm:gap-1.5">
                {controls}
                {headerActions}
              </div>
            }
          />
        }
        selection={selectionBar}
        toolbar={chipRow}
      >
        {body}
      </TablePage>
      {viewer}
    </>
  );
}
