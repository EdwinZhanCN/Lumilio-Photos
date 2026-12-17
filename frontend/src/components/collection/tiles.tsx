// Cover and person tiles and the list they sit in (mirrors
// web/src/components/collection/tiles.tsx). A tile is one link named by its
// title: the picture, then title and count as text below it, never over it.
// No scrim, no stack, no hover zoom. web/'s CSS grid (`auto-fill` tracks) of
// every loaded tile becomes `TileList`: nsh's virtualized `List` with as many
// columns as web/'s tracks would fit, which loads the next page by itself.
import { computed, Image, List, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { Link } from "lumilio-ui";
import { LoadMoreFooter, type LoadMoreProps } from "./states";

export interface CoverTileProps {
  /** Opens the collection (the tile is its link). */
  onPress: () => void;
  /** The person's own photograph or artwork: a URL, or a node (a contact sheet). */
  cover?: string | JSX.Element | null;
  title: string;
  /** The line beneath the title (a place, an artist). */
  caption?: string;
  /**
   * How many the collection holds, with its unit ("216 assets", "12 tracks"):
   * a number never stands alone. At the right end of the caption line.
   */
  countLabel?: string;
  /** An `on-media` control shown over the picture (Play). */
  action?: JSX.Element;
  aspect?: "square" | "4/3";
  testID?: string;
}

export function CoverTile(props: CoverTileProps) {
  const aspect = () => (props.aspect === "4/3" ? 4 / 3 : 1);
  return (
    <View class="group relative min-w-0 gap-2">
      {/* web/'s tile: no hover effect on the picture (DESIGN.md: no hover zoom); pressed, the cover shrinks 3%. */}
      <Link label={props.title} testID={props.testID} onPress={props.onPress} feedback="none" class="group min-w-0 gap-2 rounded-sm">
        <View
          class="relative w-full overflow-hidden rounded-sm bg-bg-sunken transition-transform duration-150 group-active:scale-[0.97]"
          style={{ aspectRatio: aspect() }}
        >
          <If when={typeof props.cover === "string" && props.cover}>
            <Image src={props.cover as string} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "cover" }} />
          </If>
          <If when={props.cover && typeof props.cover !== "string"}>{props.cover as JSX.Element}</If>
        </View>
        <View class="min-w-0">
          <Text class="truncate text-sm font-medium text-fg">{props.title}</Text>
          <If when={props.caption !== undefined || props.countLabel !== undefined}>
            <View class="flex-row items-baseline justify-between gap-2">
              <If when={props.caption !== undefined}>
                <Text class="min-w-0 flex-1 truncate text-xs text-fg-muted">{props.caption ?? ""}</Text>
              </If>
              <If when={props.countLabel !== undefined}>
                <Text class="shrink-0 tabular-nums text-xs text-fg-muted">{props.countLabel ?? ""}</Text>
              </If>
            </View>
          </If>
        </View>
      </Link>
      <If when={props.action}>
        {/* web/'s on-media action: the cover's bottom right, shown on hover or focus within the tile. */}
        <View class="absolute left-0 right-0 top-0" style={{ aspectRatio: aspect(), pointerEvents: "box-none" }}>
          <View class="absolute bottom-2 right-2 opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-within:opacity-100">
            {props.action}
          </View>
        </View>
      </If>
    </View>
  );
}

export interface PersonTileProps {
  onPress: () => void;
  src?: string | null;
  name: string;
  count?: number;
  /** The count with its unit ("3 assets"); shown in place of the bare count. */
  countLabel?: string;
  /** A state shown beside the name only when it is not normal (Hidden). */
  state?: string;
  testID?: string;
}

/** A person: a circle, with the name and count below. */
export function PersonTile(props: PersonTileProps) {
  return (
    <View class="min-w-0">
      <Link label={props.name} testID={props.testID} onPress={props.onPress} feedback="none" class="group min-w-0 items-center gap-2 rounded-sm">
        <View class="w-full overflow-hidden rounded-full bg-bg-sunken transition-transform duration-150 group-active:scale-[0.97]" style={{ aspectRatio: 1 }}>
          <If when={props.src}>
            <Image src={props.src!} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "cover" }} />
          </If>
        </View>
        <View class="max-w-full min-w-0 items-center">
          <Text class="max-w-full truncate text-sm font-medium text-fg">{props.name}</Text>
          <If when={props.countLabel !== undefined || props.count !== undefined}>
            <Text class="tabular-nums text-xs text-fg-muted">{props.countLabel ?? (props.count ?? 0).toLocaleString()}</Text>
          </If>
          <If when={props.state}>
            <Text class="text-xs text-fg-subtle">{props.state!}</Text>
          </If>
        </View>
      </Link>
    </View>
  );
}

/** web/'s tile grid gaps: 16 px between columns, 24 px between rows. */
const COLUMN_GAP = 16;
const ROW_GAP = 24;
/** Under a cover: 8 px, then the title (20) and the caption line (16). */
const TILE_TEXT = 44;

export interface TileListProps<T> {
  /** The items loaded so far. */
  each: readonly T[];
  /** An item's stable id: a row keeps its cell and its measured size across pages and reloads. */
  keyOf: (item: T, index: number) => string;
  /**
   * One item. Its cell is recycled for other items: read `item()` where it is
   * shown, and keep no per-item state in a signal made here (keep it in the
   * page's data, keyed by id).
   */
  children: (item: () => T, index: () => number) => JSX.Element;
  /** The smallest tile width in px: as many columns as web/'s `repeat(auto-fill, minmax(minTile, 1fr))` fits. Default 180; people 120. */
  minTile?: 120 | 180 | 240;
  /** One item to a row, across the whole width (Duplicates' sets, a share's justified rows), instead of tiles. */
  rows?: boolean;
  /** An item's height for its width: the estimate for rows not measured yet. Default a square cover over two lines. */
  itemHeight?: (width: number) => number;
  /** The space between rows. Default 24, web/'s tile grid. */
  rowGap?: number;
  /** The collection's name for assistive technology. */
  label?: string;
  testID?: string;
  /** Paging (all four omitted: the collection is loaded whole). The Server holds more than is loaded. */
  hasMore?: boolean;
  /** `LoadMore`'s status of the next page. */
  moreStatus?: LoadMoreProps["status"];
  /** Loads the next page: called as the end nears while `hasMore` and `idle`, and by Retry after a failure. */
  onLoadMore?: () => void;
  moreErrorMessage?: string;
}

/**
 * The list a collection's tiles (or rows) sit in: nsh's virtualized `List`,
 * so only the rows near the viewport exist, in recycled cells.
 *
 * `viewport="parent"`: the list lies at its full length inside the page's own
 * `Scroll` (`TablePage`'s, Duplicates' `WorkbenchPage` body) and renders the
 * rows near that scroll view's viewport. Every page keeps its one scroll
 * owner, its bar at the page's edge, and what shares the scroll with the grid:
 * `CollectionState`'s loading, empty and error states, Duplicates' summary
 * above the sets, Music's other tabs and pagination, a public share's footer.
 * A list with a viewport of its own would need each of those moved into its
 * `header` / `footer` slots and the page's gutter into its content padding.
 *
 * Paging: `onLoadMore` fires as the end comes within a viewport of the page's
 * (owner decision 2026-12-17: the next page loads by itself, no button). The
 * footer is one fixed band (`LoadMoreFooter`), so the grid never moves as
 * loading starts and stops; a failed page waits there for Retry rather than
 * being asked again on every scroll.
 */
export function TileList<T>(props: TileListProps<T>) {
  const width = signal(0);
  // 0 until the width is known: the list is made once, with its real columns.
  const columns = computed(() => {
    if (width() <= 0) return 0;
    if (props.rows) return 1;
    const min = props.minTile ?? 180;
    return Math.max(1, Math.floor((width() + COLUMN_GAP) / (min + COLUMN_GAP)));
  });
  const estimate = () => {
    const n = Math.max(1, columns());
    const tile = (width() - (n - 1) * COLUMN_GAP) / n;
    return Math.max(1, Math.round(props.itemHeight ? props.itemHeight(tile) : tile + TILE_TEXT));
  };
  const loadMore = () => {
    if (props.hasMore && (props.moreStatus ?? "idle") === "idle") props.onLoadMore?.();
  };
  const footer = () => (
    <If when={props.onLoadMore !== undefined}>
      <LoadMoreFooter status={props.moreStatus ?? "idle"} onRetry={() => props.onLoadMore?.()} errorMessage={props.moreErrorMessage} />
    </If>
  );
  return (
    <View
      onLayout={(e) => {
        const next = Math.floor(e.bounds.size.width);
        if (next > 0 && next !== width()) width.set(next);
      }}
    >
      {(() => {
        // Rebuilt when the number of columns changes, as the gallery's
        // Photos demo does; the estimate follows the width in place.
        const n = columns();
        if (n === 0) return null;
        return (
          <List
            viewport="parent"
            each={props.each}
            keyExtractor={props.keyOf}
            numColumns={n}
            estimatedItemSize={estimate()}
            contentStyle={{ columnGap: COLUMN_GAP, rowGap: props.rowGap ?? ROW_GAP }}
            accessibilityLabel={props.label}
            testID={props.testID}
            onLoadMore={loadMore}
            // A viewport ahead: the next page is usually in before the end shows.
            loadMoreThreshold={1}
            footer={footer}
          >
            {(item, index) => props.children(item, index)}
          </List>
        );
      })()}
    </View>
  );
}
