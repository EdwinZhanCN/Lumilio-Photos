// The Assets wall's data (web/'s useAssetsList + useGalleryInfiniteScroll):
// pages of /api/v1/assets/list, 50 at a time, become date groups of browse
// items, and their aspect ratios go to the Rust timeline (D12), which packs
// the justified rows the List reads lazily. JS keeps the loaded browse items,
// one per tile, in load order.
import { signal, type ReadonlyListSource } from "nsh";
import { Timeline } from "lumilio-timeline";
import type { components } from "lumilio-api";
import { refreshMediaToken, type Asset } from "../../lib/assets";
import { api, session } from "../../lib/session";
import type { PickedFile } from "../../platform/files";
import { uploadForm } from "../../platform/upload";
import { browseGroupsFromQueryLikePage, browseGroupsFromSearchResultsPage, browseGroupsFromSearchTop, getBrowseItemAsset } from "./model/browseItems";
import { BEST_MATCH_ROW_SCALE, bestMatchRowCount, splitBestMatches } from "./model/bestMatches";
import { groupMonthKey } from "./model/timelineRuler";
import { getViewerTimeZone } from "./model/assetGroups";
import type { BrowseItem, SortByType } from "./types";

type AssetQueryRequest = components["schemas"]["AssetQueryRequestDTO"];
export type Row = number[];

export const PAGE_SIZE = 50;
/** The most one request may ask for. */
const MAX_PAGE_SIZE = 100;
/** How many assets more than before a refresh reads: a long import does not load them all. */
const MAX_ADDED = 1000;

/** web/'s groupHasHeader: search and flat groups draw no header. */
export const groupHasHeader = (key: string) => !key.startsWith("search:") && !key.startsWith("flat:");

/** Layout ratio: orientation-corrected width / height, 3:2 when unknown (web/'s assetToLayoutBox). */
export const layoutRatio = (item: BrowseItem) => {
  const asset = getBrowseItemAsset(item);
  return (asset.width || 3) / (asset.height || 2);
};

export interface BrowseState {
  loading: boolean;
  loadingMore: boolean;
  hasMore: boolean;
  error: unknown;
  total?: number;
}

export interface BrowseQuery {
  filter?: AssetQueryRequest["filter"];
  sortBy?: SortByType;
  /** Text search (`?q=`): /api/v1/assets/search instead of the list. */
  search?: string;
  /** A catalog image query (`?similar=`): the search by that asset, which wins over text. */
  similar?: string;
  /** web/'s search by image: a picked picture, posted to /assets/search/by-image; wins over the rest. */
  image?: PickedFile;
  /** The list offset the wall opens at (web/'s time jump to an unloaded month). */
  startOffset?: number;
}

/** web/'s TOP_RESULTS_LIMIT: how many best matches the first search page asks for. */
export const TOP_RESULTS_LIMIT = 9;
const TOP_KEY = "search:top_results";

export function createBrowse(options: BrowseQuery & { width: number }) {
  let query: BrowseQuery = { filter: options.filter, sortBy: options.sortBy, search: options.search, similar: options.similar, image: options.image, startOffset: options.startOffset };
  const sortBy = () => query.sortBy ?? "date_captured";
  const timeline = new Timeline(options.width);
  const items: BrowseItem[] = [];
  // Each group's month (`YYYY-MM`, from its first item: web/'s groupMonthKey)
  // and first tile, for the month the wall shows and the time jump.
  const groups: { key: string; count: number; month: string | null; firstTile: number }[] = [];
  const state = signal<BrowseState>({ loading: true, loadingMore: false, hasMore: true, error: null });
  const selection = signal(0);
  // Bumped when a loaded item changes in place, so views reading it refresh.
  const version = signal(0);
  let offset = query.startOffset ?? 0;
  let inflight: Promise<void> | null = null;
  let generation = 0;

  // A new snapshot per change; spliceFrom names the rows that changed so the
  // List keeps the others (nsh's ReadonlyListSource contract).
  const snapshot = (splice?: [at: number, removed: number, inserted: number], previous?: ReadonlyListSource<Row>): ReadonlyListSource<Row> => ({
    length: timeline.length,
    at: (index) => timeline.at(index),
    spliceFrom: (prior) => (prior === previous ? splice : undefined),
  });
  const rows = signal<ReadonlyListSource<Row>>(snapshot());

  /** Adds a page after the loaded ones; returns the first row it changed. */
  function add(page: Page): number | null {
    let changedFrom: number | null = null;
    page.groups.forEach(({ key, items: group }, index) => {
      const same = groups.length > 0 && groups[groups.length - 1].key === key;
      const first = timeline.append(same, groupHasHeader(key), group.map(layoutRatio), page.scales[index] ?? 1);
      changedFrom = changedFrom === null ? first : Math.min(changedFrom, first);
      if (same) groups[groups.length - 1].count += group.length;
      else groups.push({ key, count: group.length, month: groupMonthKey({ key, items: group }, sortBy()), firstTile: items.length });
      items.push(...group);
    });
    offset += page.loaded;
    return changedFrom;
  }

  /** Reads one page of the query; throws the Server's refusal. */
  async function readPage(at: number, limit: number) {
    await refreshMediaToken();
    const search = query.search?.trim();
    const similar = query.similar?.trim();
    const image = query.image;
    const common = { filter: query.filter, pagination: { limit, offset: at }, sort_by: sortBy(), viewer_timezone: getViewerTimeZone() };
    // web/'s useAssetsSearch: a picture is posted as a form (the host sends
    // the picked file); a similar query replaces the text and its enhancement.
    const response = image
      ? await uploadForm(`${session.origin}/api/v1/assets/search/by-image`, {
          headers: session.authHeaders(),
          fields: {
            filter: JSON.stringify(query.filter ?? {}),
            limit: String(limit),
            offset: String(at),
            top_results_limit: String(TOP_RESULTS_LIMIT),
            viewer_timezone: getViewerTimeZone(),
          },
          parts: [{ name: "file", file: image }],
        }).then(({ status, body }) => (status >= 200 && status < 300 ? { data: body as never, error: undefined } : { data: undefined, error: body }))
      : similar
        ? await api.POST("/api/v1/assets/search", { body: { ...common, top_results_limit: TOP_RESULTS_LIMIT, similar_to_asset_id: similar } as never })
        : search
          ? await api.POST("/api/v1/assets/search", { body: { ...common, top_results_limit: TOP_RESULTS_LIMIT, query: search, enhancement_mode: "auto" } })
          : await api.POST("/api/v1/assets/list", { body: { ...common, stack_mode: "collapsed" } });
    const data = response.data as
      | { items?: unknown; total_visible?: number; top_items?: unknown; result_items?: unknown; results_total_visible?: number; top_results_meta?: { enabled?: boolean; degraded?: boolean } }
      | undefined;
    if (!data) throw response.error ?? new Error("list failed");
    let groups;
    let scales: number[] = [];
    let loaded: number;
    let total: number | undefined;
    if (search || similar || image) {
      // web/'s search wall: the best matches, then the results. The best
      // matches become one taller row only when the Server marks the cut.
      const top = at === 0 ? browseGroupsFromSearchTop({ topItems: data.top_items as never }) : [];
      const results = browseGroupsFromSearchResultsPage({ resultItems: data.result_items as never });
      loaded = results.reduce((sum, group) => sum + group.items.length, 0);
      total = data.results_total_visible;
      const marked = Boolean(data.top_results_meta?.enabled) && !data.top_results_meta?.degraded && top.length > 0;
      if (marked) {
        const width = timeline.width;
        const count = bestMatchRowCount(top[0].items.map(layoutRatio), width, timeline.targetHeight() * BEST_MATCH_ROW_SCALE, 2);
        groups = [...splitBestMatches(top, TOP_KEY, count), ...results];
        scales = groups.map((group) => (group.key === TOP_KEY ? BEST_MATCH_ROW_SCALE : 1));
      } else groups = [...top, ...results];
    } else {
      groups = browseGroupsFromQueryLikePage({ items: data.items as never, sortBy: sortBy() });
      loaded = groups.reduce((sum, group) => sum + group.items.length, 0);
      total = data.total_visible;
    }
    const hasMore = loaded > 0 && (typeof total === "number" ? at + loaded < total : loaded >= limit);
    return { groups, scales, loaded, total, hasMore };
  }
  type Page = Awaited<ReturnType<typeof readPage>>;

  /** One page; `settle` lets the next go just before this one's state lands. */
  async function fetchPage(settle: () => void) {
    const mine = generation;
    let page: Page;
    try {
      page = await readPage(offset, PAGE_SIZE);
    } catch (error) {
      // A transport failure is the wall's error state too, not a page that
      // stays loading.
      settle();
      if (mine === generation) state.set({ ...state(), loading: false, loadingMore: false, error });
      return;
    }
    if (mine !== generation) return settle();
    const changedFrom = add(page);
    if (changedFrom !== null) rows.set(snapshot([changedFrom, rows().length - changedFrom, timeline.length - changedFrom], rows()));
    // Free before the state lands: what reacts to it may ask for the next page.
    settle();
    state.set({ loading: false, loadingMore: false, hasMore: page.hasMore, error: null, total: page.total });
  }

  /** The next page, once at a time (the List's onLoadMore). */
  function loadMore(): Promise<void> {
    if (inflight || !state().hasMore || state().error) return inflight ?? Promise.resolve();
    if (!state().loading) state.set({ ...state(), loadingMore: true });
    // The page frees the way itself just before its state lands, so a
    // reaction to that state (the viewer looking for an asset) can ask for
    // the next; `finally` frees it when the page threw.
    let run: Promise<void> | null = null;
    const settle = () => {
      if (inflight === run) inflight = null;
    };
    run = fetchPage(settle).finally(settle);
    inflight = run;
    return run;
  }

  /** Starts over (a new filter, or after a mutation). */
  function reload(): Promise<void> {
    generation++;
    inflight = null;
    timeline.clear();
    items.length = 0;
    groups.length = 0;
    offset = query.startOffset ?? 0;
    state.set({ loading: true, loadingMore: false, hasMore: true, error: null });
    rows.set(snapshot());
    return loadMore();
  }

  /** What each row shows, to tell the rows that stay from the others. */
  const rowsShown = () =>
    Array.from({ length: timeline.length }, (_, index) => {
      const row = timeline.at(index);
      const shown = row[1] === 0 ? [groups[row[2]!]!.key, groups[row[2]!]!.count] : items.slice(row[2], row[2]! + row.length - 3).map((item) => item.id);
      return [row[0], row[1], ...row.slice(3), ...shown].join(" ");
    });

  /** At most the first `count` assets of a page. */
  function cut(page: Page, count: number): Page {
    if (page.loaded <= count) return page;
    let left = count;
    const groups = page.groups.flatMap((group) => {
      const kept = group.items.slice(0, left);
      left -= kept.length;
      return kept.length > 0 ? [{ ...group, items: kept }] : [];
    });
    return { ...page, groups, loaded: count, hasMore: true };
  }

  /**
   * Reads the loaded pages again after the library changed, and then puts them
   * in place of the ones shown: the scroll, the selection and the open photo
   * stay. A failure leaves the wall as it was.
   */
  function refresh(): Promise<void> {
    // Nothing to keep: no page is there yet, or the wall shows its error.
    if (state().loading || state().error) return reload();
    // A next page on its way was asked for at an offset that may have moved.
    const mine = ++generation;
    const start = query.startOffset ?? 0;
    const total = state().total;
    let end = offset > start ? offset : start + PAGE_SIZE;
    const read = async () => {
      const pages: Page[] = [];
      try {
        for (let at = start; at < end;) {
          const page = await readPage(at, Math.min(MAX_PAGE_SIZE, end - at));
          if (mine !== generation) return;
          // The pages end at the same asset as before, however many came or
          // went above it: the List keeps the rows on screen in their place
          // only when those after them are the same. A search ranks its
          // results anew, so there is no such asset.
          const ranked = Boolean(query.search?.trim() || query.similar?.trim() || query.image);
          if (!ranked && at === start && offset > start && total !== undefined && page.total !== undefined) end = Math.max(start + 1, offset + Math.min(page.total - total, MAX_ADDED));
          pages.push(ranked ? page : cut(page, end - at));
          at += page.loaded;
          if (!page.hasMore) break;
        }
      } catch {
        if (mine !== generation) return;
        inflight = null;
        state.set({ ...state(), loadingMore: false });
        return;
      }
      const before = rowsShown();
      const previous = rows();
      const chosen = new Set(timeline.selection().map((tile) => items[tile]?.id));
      timeline.clear();
      items.length = 0;
      groups.length = 0;
      offset = start;
      pages.forEach(add);
      items.forEach((item, tile) => chosen.has(item.id) && timeline.toggle(tile, false));
      const after = rowsShown();
      let same = 0;
      while (same < before.length && same < after.length && before[same] === after[same]) same++;
      let tail = 0;
      while (tail < before.length - same && tail < after.length - same && before[before.length - 1 - tail] === after[after.length - 1 - tail]) tail++;
      inflight = null;
      selection.set(timeline.selection().length);
      version.set(version() + 1);
      rows.set(snapshot([same, before.length - same - tail, after.length - same - tail], previous));
      const last = pages[pages.length - 1]!;
      state.set({ loading: false, loadingMore: false, hasMore: last.hasMore, error: null, total: last.total });
    };
    inflight = read();
    return inflight;
  }

  /** A new filter or sort starts the wall over; the same one does nothing. */
  function setQuery(next: BrowseQuery) {
    if (JSON.stringify(next) === JSON.stringify(query)) return;
    query = next;
    void reload();
  }

  function resize(width: number) {
    if (timeline.resize(width)) rows.set(snapshot());
  }

  /** The month of the first item on screen (`YYYY-MM`), which the wall reports. */
  const activeMonth = signal<string | null>(null);
  let scroller: ((item: number) => void) | null = null;
  /** Selection mode (web/'s Select button): a press toggles instead of opening. */
  const selecting = signal(false);
  return {
    activeMonth,
    /** The wall registers how to scroll its list to an item. */
    setScroller(next: (item: number) => void) {
      scroller = next;
    },
    /** Scrolls to a loaded tile's row (its group's header when it starts one). */
    scrollToTile(tile: number) {
      const row = timeline.rowOf(tile);
      if (row < 0 || !scroller) return;
      const header = row > 0 && timeline.at(row - 1)[1] === 0 ? row - 1 : row;
      scroller(header);
    },
    selecting,
    setSelecting(on: boolean) {
      selecting.set(on);
      if (!on) selection.set(timeline.clearSelection());
    },
    rows,
    state,
    timeline,
    selection,
    item: (tile: number): BrowseItem | undefined => {
      version();
      return items[tile];
    },
    /** Replaces a tile's asset after an edit (liked, rating, description) saved. */
    patch(tile: number, asset: Asset) {
      const item = items[tile];
      if (!item) return;
      items[tile] = item.type === "stack" ? { ...item, representative: asset } : { ...item, asset };
      version.set(version() + 1);
    },
    /** The loaded tile showing an asset (a stack by any loaded member), or -1. */
    findTile: (assetId: string) => {
      rows();
      return items.findIndex((item) => (item.type === "stack" ? item.assets.some((asset) => asset.asset_id === assetId) || item.representative.asset_id === assetId : item.asset.asset_id === assetId));
    },
    group: (index: number) => groups[index],
    /** Loaded groups in wall order (month and first tile). */
    groups: () => {
      rows();
      return groups;
    },
    /** The group a tile is in. */
    groupOfTile: (tile: number) => {
      let found = -1;
      for (let i = 0; i < groups.length && groups[i].firstTile <= tile; i++) found = i;
      return found;
    },
    /** Where the wall opened (0, or a time jump's offset). */
    startOffset: () => query.startOffset ?? 0,
    get loadedCount() {
      return items.length;
    },
    loadMore,
    reload,
    refresh,
    resize,
    setQuery,
    toggle(tile: number, extend = false) {
      selection.set(timeline.toggle(tile, extend));
    },
    clearSelection() {
      selection.set(timeline.clearSelection());
    },
    // Reads the selection signal first, so views of the selected items follow it.
    selectedItems: () => (
      selection(),
      timeline
        .selection()
        .map((tile) => items[tile])
        .filter(Boolean)
    ),
  };
}

export type Browse = ReturnType<typeof createBrowse>;
