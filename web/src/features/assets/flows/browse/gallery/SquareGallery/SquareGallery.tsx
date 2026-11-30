import React, { memo, useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import MediaThumbnail from "../media/MediaThumbnail";
import StackedThumbnail from "../media/StackedThumbnail";
import { useSelectionKeyboard } from "../../selection/useSelectionKeyboard";
import { rememberViewerOrigin } from "../../../viewer/viewerTransition";
import { assetUrls } from "@/lib/assets/assetUrls";
import { Asset } from "@/lib/assets/types";
import { useI18n } from "@/lib/i18n";
import { AssetGalleryProps, groupHasHeader } from "../gallery.types";
import { formatAssetGroupLabel } from "../../../../model/assetGroups";
import { Spinner } from "@lumilio/ui";
import { EmptyState, LoadMore } from "@/components/collection";
import { getBrowseItemAsset } from "../../../../model/browseItems";
import type { BrowseItem } from "../../../../types";
import { useGalleryInfiniteScroll } from "../useGalleryInfiniteScroll";
import { intersectsGalleryWindow, useGalleryViewportWindow } from "../useGalleryViewportWindow";

interface SquareGalleryProps extends AssetGalleryProps {
  /** Text drawn under a tile's picture, never over it. */
  renderTileCaption?: (asset: Asset, index: number, groupKey: string) => React.ReactNode;
  /** Retired: the tile no longer tilts. Accepted so existing callers keep compiling. */
  render3DCard?: boolean;
}

// ---------------------------------------------------------------------------
// SquareGalleryItem
// ---------------------------------------------------------------------------

interface SquareGalleryItemProps {
  item: BrowseItem;
  asset: Asset;
  thumbnailUrl?: string;
  caption?: React.ReactNode;
  isSelected: boolean;
  isSelectionMode: boolean;
  onItemClick: (
    item: BrowseItem,
    asset: Asset,
    event: React.MouseEvent | React.KeyboardEvent,
  ) => void;
}

/**
 * Individual cell in the square grid.
 * Only viewport-windowed rows reach this component, so leaving the overscan
 * region releases thumbnail DOM and browser media resources.
 */
const SquareGalleryItem = memo(
  ({
    item,
    asset,
    thumbnailUrl,
    caption,
    isSelected,
    isSelectionMode,
    onItemClick,
  }: SquareGalleryItemProps) => {
    const assetId = asset.asset_id;
    const stackInfo = asset.stack;
    const composition = item.type === "media_item" ? item.composition : undefined;

    return (
      <div className="relative h-full w-full" role="listitem" data-asset-id={assetId}>
        {stackInfo && stackInfo.stack_size && stackInfo.stack_size > 1 ? (
          <StackedThumbnail
            asset={asset}
            thumbnailUrl={thumbnailUrl}
            stackInfo={stackInfo}
            browseStack={item.type === "stack" ? item : undefined}
            composition={composition}
            onClick={(event) => onItemClick(item, asset, event)}
            isSelected={isSelected}
            isSelectionMode={isSelectionMode}
          />
        ) : (
          <MediaThumbnail
            asset={asset}
            thumbnailUrl={thumbnailUrl}
            composition={composition}
            onClick={(event) => onItemClick(item, asset, event)}
            isSelected={isSelected}
            isSelectionMode={isSelectionMode}
          />
        )}
        {caption ? (
          <div className="pointer-events-none absolute inset-x-0 top-full pt-1 text-caption text-fg-muted">
            {caption}
          </div>
        ) : null}
      </div>
    );
  },
);
SquareGalleryItem.displayName = "SquareGalleryItem";

const GRID_GAP_PX = 2;

type VirtualSquareGridProps = {
  groupKey: string;
  items: BrowseItem[];
  columns: number;
  renderTileCaption?: (asset: Asset, index: number, groupKey: string) => React.ReactNode;
  selection: ReturnType<typeof useSelectionKeyboard>;
  onItemClick: SquareGalleryItemProps["onItemClick"];
};

function VirtualSquareGrid({
  groupKey,
  items,
  columns,
  renderTileCaption,
  selection,
  onItemClick,
}: VirtualSquareGridProps) {
  const gridRef = useRef<HTMLDivElement>(null);
  const [containerWidth, setContainerWidth] = useState(0);
  const [isDesktop, setIsDesktop] = useState(() =>
    typeof window === "undefined" ? true : window.matchMedia("(min-width: 768px)").matches,
  );
  const columnCount = isDesktop ? Math.max(1, columns) : 2;
  const cellSize =
    containerWidth > 0
      ? Math.max(1, (containerWidth - GRID_GAP_PX * (columnCount - 1)) / columnCount)
      : 0;
  const rowCount = Math.ceil(items.length / columnCount);
  const contentHeight =
    cellSize > 0 ? Math.max(0, rowCount * cellSize + Math.max(0, rowCount - 1) * GRID_GAP_PX) : 0;
  const viewportWindow = useGalleryViewportWindow(gridRef, contentHeight);

  useLayoutEffect(() => {
    const element = gridRef.current;
    if (!element) return;
    const media = window.matchMedia("(min-width: 768px)");
    const update = (measuredWidth = element.clientWidth) => {
      const nextWidth = Math.max(0, measuredWidth);
      setContainerWidth((currentWidth) =>
        Math.abs(currentWidth - nextWidth) < 0.5 ? currentWidth : nextWidth,
      );
      setIsDesktop(media.matches);
    };
    update();
    const observer =
      typeof ResizeObserver === "undefined"
        ? null
        : new ResizeObserver((entries) => {
            update(entries[0]?.contentRect.width ?? element.clientWidth);
          });
    observer?.observe(element);
    const measureLayoutWidth = () => update(element.clientWidth);
    media.addEventListener("change", measureLayoutWidth);
    window.addEventListener("resize", measureLayoutWidth, { passive: true });
    return () => {
      observer?.disconnect();
      media.removeEventListener("change", measureLayoutWidth);
      window.removeEventListener("resize", measureLayoutWidth);
    };
  }, []);

  return (
    <div
      ref={gridRef}
      className="relative w-full"
      role="list"
      style={{ height: contentHeight }}
      data-gallery-total={items.length}
    >
      {cellSize > 0 &&
        items.map((item, index) => {
          const row = Math.floor(index / columnCount);
          const column = index % columnCount;
          const top = row * (cellSize + GRID_GAP_PX);
          if (!intersectsGalleryWindow(top, cellSize, viewportWindow)) return null;
          const asset = getBrowseItemAsset(item);
          const assetId = asset.asset_id;
          const thumbnailUrl = assetId ? assetUrls.getThumbnailUrl(assetId, "medium") : undefined;

          return (
            <div
              key={`${groupKey}-${item.id}`}
              className="absolute"
              style={{
                top,
                left: column * (cellSize + GRID_GAP_PX),
                width: cellSize,
                height: cellSize,
              }}
            >
              <SquareGalleryItem
                item={item}
                asset={asset}
                thumbnailUrl={thumbnailUrl}
                caption={renderTileCaption?.(asset, index, groupKey)}
                isSelected={selection.isSelected(item.id)}
                isSelectionMode={selection.enabled}
                onItemClick={onItemClick}
              />
            </div>
          );
        })}
    </div>
  );
}

// ---------------------------------------------------------------------------

const SquareGallery: React.FC<SquareGalleryProps> = ({
  browseGroups,
  openCarousel,
  onLoadMore,
  hasMore,
  isLoadingMore,
  isLoading = false,
  columns = 4,
  className = "",
  emptyStateTitle,
  emptyStateDescription,
  renderTileCaption,
}) => {
  const { t, i18n } = useI18n();
  const sentinelRef = useRef<HTMLDivElement>(null);

  const groupEntries = useMemo(
    () => browseGroups.filter((group) => group.items.length > 0),
    [browseGroups],
  );

  const totalAssetCount = useMemo(
    () => groupEntries.reduce((count, group) => count + group.items.length, 0),
    [groupEntries],
  );

  const flatAssetIds = useMemo(
    () => groupEntries.flatMap((group) => group.items.map((item) => item.id)),
    [groupEntries],
  );

  const selection = useSelectionKeyboard(flatAssetIds);

  const handleAssetClick = useCallback(
    (item: BrowseItem, asset: Asset, event: React.MouseEvent | React.KeyboardEvent) => {
      if (!asset.asset_id) return;
      if (selection.enabled) {
        selection.handleClick(item.id, event as React.MouseEvent);
        return;
      }
      // The picture flies from, and returns to, this tile even when the same
      // asset is shown elsewhere on the wall (Best Matches and All Results).
      rememberViewerOrigin(asset.asset_id, event.currentTarget as Element);
      openCarousel(asset.asset_id, {
        bestTsMs: item.bestTsMs,
      });
    },
    [openCarousel, selection],
  );

  const { supportsIntersectionObserver } = useGalleryInfiniteScroll({
    sentinelRef,
    hasMore: Boolean(hasMore),
    isLoadingMore: Boolean(isLoadingMore),
    isLoading: Boolean(isLoading),
    onLoadMore,
    totalAssetCount,
  });

  if (!isLoading && totalAssetCount === 0) {
    return emptyStateTitle ? (
      <EmptyState className={className} title={emptyStateTitle} sentence={emptyStateDescription} />
    ) : null;
  }

  return (
    <div
      className={`w-full pb-8 ${className}`}
      aria-busy={isLoading || isLoadingMore}
      tabIndex={selection.enabled ? 0 : -1}
      onKeyDown={selection.enabled ? selection.handleKeyDown : undefined}
    >
      {groupEntries.map((group) => {
        const groupKey = group.key;
        const items = group.items;
        const showHeader = groupHasHeader(groupKey);
        const groupLabel = formatAssetGroupLabel(
          groupKey,
          t,
          i18n.resolvedLanguage || i18n.language,
        );

        return (
          <section key={groupKey} data-group-key={groupKey} className="mb-2 last:mb-0">
            {showHeader && (
              <div className="flex items-baseline gap-2 pt-4 pb-1.5 first:pt-0">
                <span className="text-label text-fg-subtle">{groupLabel}</span>
                <span className="text-label text-fg-faint tabular-nums">{items.length}</span>
              </div>
            )}

            <VirtualSquareGrid
              groupKey={groupKey}
              items={items}
              columns={columns}
              renderTileCaption={renderTileCaption}
              selection={selection}
              onItemClick={handleAssetClick}
            />
          </section>
        );
      })}

      {hasMore && supportsIntersectionObserver && <div ref={sentinelRef} className="h-10 w-full" />}

      {hasMore && supportsIntersectionObserver && isLoadingMore ? (
        <p className="flex items-center gap-2 py-4 text-caption text-fg-muted" aria-live="polite">
          <Spinner label={null} />
          {t("assets.justifiedGallery.loading_more")}
        </p>
      ) : null}
      {hasMore && !supportsIntersectionObserver ? (
        <LoadMore status={isLoadingMore ? "pending" : "idle"} onLoadMore={onLoadMore} />
      ) : null}
    </div>
  );
};

export default SquareGallery;
