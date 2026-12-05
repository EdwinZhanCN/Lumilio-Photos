import React, { useCallback, useEffect, memo, useMemo, useRef, useState } from "react";
import MediaThumbnail from "../media/MediaThumbnail";
import StackedThumbnail from "../media/StackedThumbnail";
import { useSelectionKeyboard } from "../../selection/useSelectionKeyboard";
import { rememberViewerOrigin } from "../../../viewer/viewerTransition";
import { assetUrls } from "@/lib/assets/assetUrls";
import { useJustifiedLayoutService } from "./useJustifiedLayoutService";
import type { LayoutBox, LayoutConfig, LayoutResult } from "@/lib/layout/justifiedLayout";
import { assetToLayoutBox, createResponsiveConfig } from "@/lib/layout/justifiedLayout";
import { Skeleton, Spinner } from "@lumilio/ui";
import { EmptyState, LoadMore } from "@/components/collection";
import { Asset } from "@/lib/assets/types";
import { useI18n } from "@/lib/i18n";
import { AssetGalleryProps, groupHasHeader } from "../gallery.types";
import { formatAssetGroupLabel } from "../../../../model/assetGroups";
import {
  BEST_MATCH_ROW_SCALE,
  bestMatchRowCount,
  splitBestMatches,
} from "../../../../model/bestMatches";
import type { BrowseGroup, BrowseItem } from "../../../../types";
import { getBrowseItemAsset } from "../../../../model/browseItems";
import { isAudio } from "../../../../model/mediaTypes";

import { useGalleryInfiniteScroll } from "../useGalleryInfiniteScroll";
import { intersectsGalleryWindow, useGalleryViewportWindow } from "../useGalleryViewportWindow";

interface AbsoluteGalleryItemProps {
  top: number;
  left: number;
  width: number;
  height: number;
  dataAssetId?: string;
  allowOverflow?: boolean;
  children: React.ReactNode;
}

/**
 * Shell element for each justified-layout tile.
 * Only viewport-windowed items reach this component. The parent layout keeps
 * the complete scroll height while offscreen tiles leave the DOM entirely.
 */
const AbsoluteGalleryItem = memo(
  ({
    top,
    left,
    width,
    height,
    dataAssetId,
    allowOverflow = false,
    children,
  }: AbsoluteGalleryItemProps) => {
    const visibilityStyle = allowOverflow
      ? {}
      : {
          contentVisibility: "auto",
          containIntrinsicSize: `${width}px ${height}px`,
        };

    return (
      <div
        className="absolute"
        role="listitem"
        style={
          {
            top,
            left,
            width,
            height,
            ...visibilityStyle,
          } as React.CSSProperties
        }
        data-asset-id={dataAssetId}
      >
        {children}
      </div>
    );
  },
);
AbsoluteGalleryItem.displayName = "AbsoluteGalleryItem";

type VirtualizedJustifiedGroupProps = {
  groupKey: string;
  items: BrowseItem[];
  layout: LayoutResult;
  selection: ReturnType<typeof useSelectionKeyboard>;
  onItemClick: (
    item: BrowseItem,
    asset: Asset,
    event: React.MouseEvent | React.KeyboardEvent,
  ) => void;
};

function VirtualizedJustifiedGroup({
  groupKey,
  items,
  layout,
  selection,
  onItemClick,
}: VirtualizedJustifiedGroupProps) {
  const layoutRef = useRef<HTMLDivElement>(null);
  const viewportWindow = useGalleryViewportWindow(layoutRef, layout.containerHeight);

  return (
    <div
      ref={layoutRef}
      className="relative w-full"
      role="list"
      style={{ height: layout.containerHeight }}
      data-gallery-total={items.length}
    >
      {items.map((item, index) => {
        const position = layout.positions[index];
        if (!position || !intersectsGalleryWindow(position.top, position.height, viewportWindow)) {
          return null;
        }
        const width = Math.max(1, position.width);
        const height = Math.max(1, position.height);
        const asset = getBrowseItemAsset(item);
        const assetId = asset.asset_id;
        const stackInfo = asset.stack;
        const hasStackOverlay = Boolean(stackInfo?.stack_size) && (stackInfo?.stack_size ?? 0) > 1;
        const composition = item.type === "media_item" ? item.composition : undefined;
        const thumbnailUrl = assetId
          ? assetUrls.getThumbnailUrl(assetId, getThumbnailSize(width))
          : undefined;

        return (
          <AbsoluteGalleryItem
            key={`${groupKey}-${item.id}`}
            top={position.top}
            left={position.left}
            width={width}
            height={height}
            dataAssetId={assetId}
            allowOverflow={hasStackOverlay}
          >
            {stackInfo && stackInfo.stack_size && stackInfo.stack_size > 1 ? (
              <StackedThumbnail
                asset={asset}
                thumbnailUrl={thumbnailUrl}
                stackInfo={stackInfo}
                browseStack={item.type === "stack" ? item : undefined}
                composition={composition}
                onClick={(event) => onItemClick(item, asset, event)}
                isSelected={selection.isSelected(item.id)}
                isSelectionMode={selection.enabled}
              />
            ) : (
              <MediaThumbnail
                asset={asset}
                thumbnailUrl={thumbnailUrl}
                composition={composition}
                onClick={(event) => onItemClick(item, asset, event)}
                isSelected={selection.isSelected(item.id)}
                isSelectionMode={selection.enabled}
              />
            )}
          </AbsoluteGalleryItem>
        );
      })}
    </div>
  );
}

/** The target row height of the wall, in px. */
const TARGET_ROW_HEIGHT = 220;

/** An audio asset is a square tile; everything else keeps its own proportions. */
const layoutBoxFor = (asset: Asset): LayoutBox =>
  isAudio(asset) ? { width: 1, height: 1 } : assetToLayoutBox(asset);

type LayoutState = {
  signature: string;
  layouts: Record<string, LayoutResult>;
  groups: BrowseGroup[];
};

const getThumbnailSize = (width: number) => {
  if (width >= 520) return "large";
  if (width >= 260) return "medium";
  return "small";
};

const readContainerWidth = (element: HTMLElement | null): number => {
  if (!element) return 0;
  const computedStyle = window.getComputedStyle(element);
  const paddingLeft = Number.parseFloat(computedStyle.paddingLeft) || 0;
  const paddingRight = Number.parseFloat(computedStyle.paddingRight) || 0;
  const rectWidth = element.getBoundingClientRect().width;
  const width = rectWidth || element.clientWidth;
  const contentWidth = width - paddingLeft - paddingRight;
  return Math.max(0, Math.round(contentWidth));
};

const JustifiedGallery: React.FC<AssetGalleryProps> = ({
  browseGroups,
  openCarousel,
  onLoadMore,
  hasMore,
  isLoadingMore,
  isLoading = false,
  className = "",
  emptyStateTitle,
  emptyStateDescription,
  bestMatchGroupKey,
}) => {
  const { t, i18n } = useI18n();
  const containerRef = useRef<HTMLDivElement>(null);
  const sentinelRef = useRef<HTMLDivElement>(null);
  const layoutRequestRef = useRef(0);
  const [containerWidth, setContainerWidth] = useState(0);
  const [layoutState, setLayoutState] = useState<LayoutState>({
    signature: "",
    layouts: {},
    groups: [],
  });
  const [layoutError, setLayoutError] = useState<string | null>(null);

  const { calculateMultipleLayouts, error: layoutServiceError } = useJustifiedLayoutService();

  // The design's target is 220 px from the small breakpoint up; only a phone-width
  // wall gets shorter rows.
  const layoutConfig = useMemo<LayoutConfig | null>(
    () =>
      containerWidth > 0
        ? {
            ...createResponsiveConfig(containerWidth),
            rowHeight: containerWidth < 520 ? 140 : TARGET_ROW_HEIGHT,
          }
        : null,
    [containerWidth],
  );
  const featuredConfig = useMemo<LayoutConfig | null>(
    () =>
      layoutConfig
        ? { ...layoutConfig, rowHeight: layoutConfig.rowHeight * BEST_MATCH_ROW_SCALE }
        : null,
    [layoutConfig],
  );

  // The best matches are one taller row: only as many as fit it stay under the
  // featured key and the rest continue the wall at the normal height.
  const groupEntries = useMemo(() => {
    const nonEmpty = browseGroups.filter((group) => group.items.length > 0);
    if (!bestMatchGroupKey || !featuredConfig) return nonEmpty;
    const featured = nonEmpty.find((group) => group.key === bestMatchGroupKey);
    if (!featured) return nonEmpty;
    const count = bestMatchRowCount(
      featured.items.map((item) => {
        const box = layoutBoxFor(getBrowseItemAsset(item));
        return box.width / box.height;
      }),
      featuredConfig.rowWidth,
      featuredConfig.rowHeight,
      featuredConfig.spacing,
    );
    return splitBestMatches(nonEmpty, bestMatchGroupKey, count);
  }, [bestMatchGroupKey, browseGroups, featuredConfig]);

  const totalAssetCount = useMemo(
    () => groupEntries.reduce((count, group) => count + group.items.length, 0),
    [groupEntries],
  );

  const flatAssetIds = useMemo(
    () => groupEntries.flatMap((group) => group.items.map((item) => item.id)),
    [groupEntries],
  );

  const selection = useSelectionKeyboard(flatAssetIds);

  const layoutInputs = useMemo(() => {
    const inputs: Record<string, LayoutBox[]> = {};
    groupEntries.forEach((group) => {
      inputs[group.key] = group.items.map((item) => layoutBoxFor(getBrowseItemAsset(item)));
    });
    return inputs;
  }, [groupEntries]);

  const layoutSignature = useMemo(() => {
    if (!layoutConfig) return "";

    return JSON.stringify({
      config: layoutConfig,
      featured: bestMatchGroupKey ?? null,
      groups: groupEntries.map((group) => ({
        key: group.key,
        items: group.items.map((item, index) => ({
          id: item.id,
          box: layoutInputs[group.key]?.[index],
        })),
      })),
    });
  }, [bestMatchGroupKey, groupEntries, layoutConfig, layoutInputs]);

  const hasCurrentLayouts = layoutState.signature === layoutSignature;
  const hasCompleteCurrentLayout =
    hasCurrentLayouts && groupEntries.every((group) => Boolean(layoutState.layouts[group.key]));
  const displayGroupEntries =
    hasCurrentLayouts || layoutState.groups.length === 0 ? groupEntries : layoutState.groups;
  const layouts = layoutState.layouts;

  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;

    let rafId = 0;
    const updateWidth = (width: number) => {
      const nextWidth = Math.round(width);
      if (nextWidth <= 0) return;
      if (rafId) cancelAnimationFrame(rafId);
      rafId = requestAnimationFrame(() => {
        setContainerWidth(nextWidth);
      });
    };

    updateWidth(readContainerWidth(element));

    if (typeof ResizeObserver === "undefined") {
      const handleResize = () => updateWidth(element.clientWidth);
      window.addEventListener("resize", handleResize);
      return () => {
        window.removeEventListener("resize", handleResize);
        if (rafId) cancelAnimationFrame(rafId);
      };
    }

    const observer = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (entry) updateWidth(entry.contentRect.width);
    });

    observer.observe(element);
    return () => {
      observer.disconnect();
      if (rafId) cancelAnimationFrame(rafId);
    };
  }, []);

  useEffect(() => {
    const measuredWidth = readContainerWidth(containerRef.current);
    if (measuredWidth > 0 && measuredWidth !== containerWidth) {
      setContainerWidth(measuredWidth);
      return;
    }

    if (!layoutConfig || groupEntries.length === 0) {
      setLayoutState((current) => {
        if (isLoading && current.groups.length > 0) return current;
        if (current.signature === "" && current.groups.length === 0) {
          return current;
        }
        return { signature: "", layouts: {}, groups: [] };
      });
      return;
    }

    if (hasCompleteCurrentLayout) {
      return;
    }

    layoutRequestRef.current += 1;
    const requestId = layoutRequestRef.current;
    let isCancelled = false;
    setLayoutError(null);

    const featuredInputs: Record<string, LayoutBox[]> = {};
    const regularInputs: Record<string, LayoutBox[]> = {};
    for (const [key, boxes] of Object.entries(layoutInputs)) {
      if (bestMatchGroupKey && key === bestMatchGroupKey) featuredInputs[key] = boxes;
      else regularInputs[key] = boxes;
    }

    Promise.all([
      calculateMultipleLayouts(regularInputs, layoutConfig),
      Object.keys(featuredInputs).length > 0 && featuredConfig
        ? calculateMultipleLayouts(featuredInputs, featuredConfig)
        : Promise.resolve({} as Record<string, LayoutResult>),
    ])
      .then(([regular, featured]) => {
        if (isCancelled || requestId !== layoutRequestRef.current) return;
        setLayoutState({
          signature: layoutSignature,
          layouts: { ...regular, ...featured },
          groups: groupEntries,
        });
      })
      .catch((err) => {
        if (isCancelled || requestId !== layoutRequestRef.current) return;
        const message = err instanceof Error ? err.message : "Layout failed";
        setLayoutError(message);
      });

    return () => {
      isCancelled = true;
    };
  }, [
    bestMatchGroupKey,
    calculateMultipleLayouts,
    containerWidth,
    featuredConfig,
    groupEntries.length,
    groupEntries,
    hasCompleteCurrentLayout,
    isLoading,
    layoutConfig,
    layoutInputs,
    layoutSignature,
  ]);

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
      ref={containerRef}
      className={`w-full pb-8 ${className}`}
      aria-busy={isLoading || isLoadingMore}
      tabIndex={selection.enabled ? 0 : -1}
      onKeyDown={selection.enabled ? selection.handleKeyDown : undefined}
    >
      {(layoutError || layoutServiceError) && (
        <p role="alert" className="mb-4 text-body text-danger">
          {layoutError || layoutServiceError}
        </p>
      )}

      {displayGroupEntries.map((group) => {
        const groupKey = group.key;
        const items = group.items;
        const layout = layouts[groupKey];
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

            {layout ? (
              <VirtualizedJustifiedGroup
                groupKey={groupKey}
                items={items}
                layout={layout}
                selection={selection}
                onItemClick={handleAssetClick}
              />
            ) : (
              <Skeleton className="h-40 w-full" />
            )}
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

export default JustifiedGallery;
