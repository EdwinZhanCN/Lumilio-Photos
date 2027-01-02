// The Assets wall's data (web/'s useAssetsList + useGalleryInfiniteScroll):
// pages of /api/v1/assets/list, 50 at a time, become date groups of browse
// items, and their aspect ratios go to the Rust timeline (D12), which packs
// the justified rows the List reads lazily. JS keeps the loaded browse items,
// one per tile, in load order.
import { batch, signal, type ReadonlyListSource } from "nsh";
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
export const MAX_PAGE_SIZE = 100;
/** How many new assets above those on screen a refresh looks through to find them again. */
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
  /** The month at `startOffset` (`YYYY-MM`): the offset follows it when the library changes. */
  startMonth?: string;
}

/** Whether a tile shows an asset: a stack by any loaded member. */
const shows = (item: BrowseItem, assetId: string) => getBrowseItemAsset(item).asset_id === assetId || (item.type === "stack" && item.assets.some((asset) => asset.asset_id === assetId));

const withAsset = (item: BrowseItem, asset: Asset): BrowseItem => (item.type === "stack" ? { ...item, representative: asset } : { ...item, asset });

/** web/'s TOP_RESULTS_LIMIT: how many best matches the first search page asks for. */
export const TOP_RESULTS_LIMIT = 9;
const TOP_KEY = "search:top_results";

export function createBrowse(options: BrowseQuery & { width: number }) {
  let query: BrowseQuery = {
    filter: options.filter,
    sortBy: options.sortBy,
    search: options.search,
    similar: options.similar,
    image: options.image,
    startOffset: options.startOffset,
    startMonth: options.startMonth,
  };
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
  let refreshing = false;
  /** The List asks once per length: a next page asked for while refreshing is read after it. */
  let wanted = false;
  /** The library changed again while refreshing: once more after it, so a long import cannot starve the wall. */
  let stale = false;
  /** The photographs on screen, in order; none at the wall's top, which shows what is new. */
  let onScreen: string[] = [];
  /** The photograph open over the wall. */
  let opened: string | undefined;
  /** Assets edited while refreshing: the pages may have been read before the edit. */
  const edited = new Map<string, Asset>();
  /** A search ranks its results anew each time it is read. */
  const ranked = () => Boolean(query.search?.trim() || query.similar?.trim() || query.image);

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
  async function fetchPage(settle: () => void, limit: number) {
    const mine = generation;
    let page: Page;
    try {
      page = await readPage(offset, limit);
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

  /** The next page, once at a time (the List's onLoadMore); a longer one on the way to one asset. */
  function loadMore(limit = PAGE_SIZE): Promise<void> {
    if (refreshing) wanted = true;
    if (inflight || !state().hasMore || state().error) return inflight ?? Promise.resolve();
    if (!state().loading) state.set({ ...state(), loadingMore: true });
    // The page frees the way itself just before its state lands, so a
    // reaction to that state (the viewer looking for an asset) can ask for
    // the next; `finally` frees it when the page threw.
    let run: Promise<void> | null = null;
    const settle = () => {
      if (inflight === run) inflight = null;
    };
    run = fetchPage(settle, limit).finally(settle);
    inflight = run;
    return run;
  }

  /** Starts over (a new filter, or after a mutation). */
  function reload(): Promise<void> {
    generation++;
    inflight = null;
    refreshing = wanted = stale = false;
    onScreen = [];
    timeline.clear();
    items.length = 0;
    groups.length = 0;
    offset = query.startOffset ?? 0;
    state.set({ loading: true, loadingMore: false, hasMore: true, error: null });
    rows.set(snapshot());
    return loadMore();
  }

  /** The tiles of a row; none for a header. */
  function tilesOf(index: number): number[] {
    const row = index < timeline.length ? timeline.at(index) : [0, 0];
    return row[1] === 1 ? row.slice(3).map((_, i) => row[2]! + i) : [];
  }

  /**
   * Each row's height and kind. The List reads what the rows on screen show
   * anew by itself; it measures again those named as changed, which moves what
   * is below them.
   */
  const rowShapes = () => Array.from({ length: timeline.length }, (_, index) => timeline.at(index).slice(0, 2).join(" "));

  /** The row showing an item, or -1. */
  const rowOfItem = (id: string) => {
    const tile = items.findIndex((item) => item.id === id);
    return tile < 0 ? -1 : timeline.rowOf(tile);
  };

  /** The last loaded tile that has to be there after a refresh: on screen, selected or open. */
  function lastHeld(): number {
    const held = new Set(onScreen);
    let last = timeline.selection().reduce((most, tile) => Math.max(most, tile), -1);
    items.forEach((item, tile) => {
      if (held.has(item.id) || (opened && shows(item, opened))) last = Math.max(last, tile);
    });
    return last;
  }

  /**
   * How many assets to read to have tile `last` again, going by those already
   * read: as far past the nearest one before it that is still there, and a
   * page more. Each keeps its place after the ones before it; one that moved
   * up (its date was changed) tells nothing.
   */
  function needed(last: number, read: string[]): number {
    if (last < 0) return PAGE_SIZE;
    if (ranked()) return last + 1;
    const now = new Map(read.map((id, index) => [id, index]));
    let still = 0;
    let found = -1;
    items.forEach((item, tile) => {
      const index = now.get(item.id);
      if (index === undefined) return;
      if (index >= still++ && (tile <= last || found < 0)) found = index + Math.max(0, last - tile);
    });
    return (found < 0 ? last + MAX_ADDED : found) + 1 + PAGE_SIZE;
  }

  /**
   * Reads the wall again after the library changed, as far as what is on
   * screen, selected or open, and then puts that in place of the pages shown:
   * the scroll, the selection and the open photo stay. A failure leaves the
   * wall as it was.
   */
  function refresh(moved = false): Promise<void> {
    if (refreshing && inflight && !moved) {
      stale = true;
      return inflight;
    }
    // Nothing to keep: no page is there yet, or the wall shows its error.
    if (state().loading || state().error) return reload();
    const mine = ++generation;
    // A next page on its way was asked for at an offset that may have moved.
    if (inflight && !refreshing) wanted = true;
    refreshing = true;
    edited.clear();
    const run = readAgain(mine)
      .then(
        (pages) => {
          if (mine === generation) replace(pages);
        },
        // The wall stays as it was.
        () => undefined,
      )
      .finally(() => {
        if (mine !== generation) return;
        const more = wanted;
        const again = stale;
        refreshing = wanted = stale = false;
        inflight = null;
        if (again) {
          wanted = more;
          return refresh();
        }
        if (more) return loadMore();
        if (state().loadingMore) state.set({ ...state(), loadingMore: false });
      });
    inflight = run;
    return run;
  }

  /** The pages that take the place of the loaded ones. */
  async function readAgain(mine: number): Promise<Page[]> {
    const start = query.startOffset ?? 0;
    const pages: Page[] = [];
    const ids: string[] = [];
    // No further than loaded at first: what is held is most often still there.
    let end = Math.max(
      PAGE_SIZE,
      Math.min(
        offset - start,
        needed(
          lastHeld(),
          items.map((item) => item.id),
        ),
      ),
    );
    while (ids.length < end) {
      const page = await readPage(start + pages.reduce((sum, { loaded }) => sum + loaded, 0), Math.min(MAX_PAGE_SIZE, end - ids.length));
      if (mine !== generation) return [];
      pages.push(page);
      for (const group of page.groups) ids.push(...group.items.map((item) => item.id));
      if (!page.hasMore) break;
      end = Math.max(end, needed(lastHeld(), ids));
    }
    return pages;
  }
  /** Puts pages read again in place of the ones shown, all at once for the views. */
  function replace(pages: Page[]) {
    const before = rowShapes();
    const previous = rows();
    const chosen = new Set(timeline.selection().map((tile) => items[tile]?.id));
    const held = onScreen.map((id) => [id, rowOfItem(id)] as const);
    timeline.clear();
    items.length = 0;
    groups.length = 0;
    offset = query.startOffset ?? 0;
    pages.forEach(add);
    items.forEach((item, tile) => {
      const asset = edited.get(getBrowseItemAsset(item).asset_id);
      if (asset) items[tile] = withAsset(item, asset);
      if (chosen.has(item.id)) timeline.toggle(tile, false);
    });
    const after = rowShapes();
    const last = pages[pages.length - 1]!;
    // The List asks for the next page once per length.
    if (last.hasMore && after.length === before.length) wanted = true;
    const done = () => {
      selection.set(timeline.selection().length);
      version.set(version() + 1);
      state.set({ loading: false, loadingMore: false, hasMore: last.hasMore, error: null, total: last.total });
    };
    // The first photograph on screen that is still there stays where it is:
    // the rows above it change first and those after it then, as the List
    // keeps its place only past a change, not within one.
    const [from, to] = held.map(([id, row]) => [row, rowOfItem(id)] as const).find(([row, now]) => row >= 0 && now >= 0) ?? [0, 0];
    // Each change names as few rows as it can: the List measures those anew.
    const change = (was: string[], now: string[], at: number): [at: number, removed: number, inserted: number] => {
      let same = 0;
      while (same < was.length && same < now.length && was[same] === now[same]) same++;
      let tail = 0;
      while (tail < was.length - same && tail < now.length - same && was[was.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
      return [at + same, was.length - same - tail, now.length - same - tail];
    };
    const halfway: ReadonlyListSource<Row> = {
      length: to + before.length - from,
      at: (index) => timeline.at(Math.min(index, timeline.length - 1)),
      spliceFrom: (prior) => (prior === previous ? change(before.slice(0, from), after.slice(0, to), 0) : undefined),
    };
    batch(() => {
      done();
      rows.set(timeline.length > 0 ? halfway : snapshot());
    });
    if (timeline.length > 0) rows.set(snapshot(change(before.slice(from), after.slice(to), to), halfway));
  }

  /**
   * A new filter or sort starts the wall over; the same one does nothing. The
   * month the wall opens at found at another offset only reads it again.
   */
  function setQuery(next: BrowseQuery) {
    if (JSON.stringify(next) === JSON.stringify(query)) return;
    const moved = (next.startOffset ?? 0) - (query.startOffset ?? 0);
    const sameMonth = next.startMonth !== undefined && JSON.stringify({ ...next, startOffset: 0 }) === JSON.stringify({ ...query, startOffset: 0 });
    query = next;
    if (!sameMonth) return void reload();
    offset += moved;
    void refresh(true);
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
    /** The rows on screen, which a refresh keeps in place. */
    setOnScreen(shown: number[]) {
      const first = Math.min(...shown);
      onScreen = first <= 0 ? [] : shown.sort((a, b) => a - b).flatMap((index) => tilesOf(index).map((tile) => items[tile]!.id));
    },
    /** The photograph open over the wall, which a refresh keeps loaded. */
    setOpened(assetId: string | undefined) {
      opened = assetId;
    },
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
      if (refreshing) edited.set(asset.asset_id, asset);
      // The wall may have been read again while the edit was saved.
      const at = items[tile] && getBrowseItemAsset(items[tile]!).asset_id === asset.asset_id ? tile : items.findIndex((item) => getBrowseItemAsset(item).asset_id === asset.asset_id);
      if (at < 0) return;
      items[at] = withAsset(items[at]!, asset);
      version.set(version() + 1);
    },
    /** The loaded tile showing an asset (a stack by any loaded member), or -1. */
    findTile: (assetId: string) => {
      rows();
      return items.findIndex((item) => shows(item, assetId));
    },
    group: (index: number) => (version(), groups[index]),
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
