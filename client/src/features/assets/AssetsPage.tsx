// The Assets page (web/'s Assets route over AssetBrowser): one header row
// (title, count, the All / Photos / Videos switch, Sort, the Repository scope,
// Select) above the wall. Type, sort and the other filters are URL state
// (web/'s browseRouteState); the scope is a device preference. Selecting
// replaces the header row with the selection bar.
//
// `lifecycle: "trashed"` is web/'s LifecycleAssetsFlow for the Trash: the
// wall holds every kind of asset in the Trash (of one Repository when
// `repositoryId` is given), Restore and Delete permanently are the selection
// bar's buttons, and Empty trash is in the header. Moving to Trash and
// restoring are reversible, so they run at once and the toast carries Undo;
// the irreversible commands ask first, naming the count.
// `lifecycle: "missing"` is the same flow for a Repository's Missing view
// (`/storage/:repositoryId/missing`): Remove missing items for the selection
// or the whole view, confirmed, with web/'s copy (no files are deleted).
import { computed, effect, resource, Scroll, signal, Text, untracked, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { contribute } from "../../lib/agent/contextStore";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { api } from "../../lib/session";
import { t } from "nsh/i18n";
import { Button, FilterChips, SelectionBar, Spinner } from "lumilio-ui";
import { PageActive, PageHeader, TablePage } from "../../components/page";
import { WindowStrip } from "../../components/page/WindowStrip";
import { SegmentedControl, Select } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog, Lightbox, Menu, type MenuEntry } from "lumilio-ui/overlays";
import { libraryChanged, onLibraryChange } from "../../lib/libraryVersion";
import { browseRepositoryId, setBrowseRepositoryId } from "../../lib/preferences";
import { loadRepositoryOptions, repositoryDisplayName, type RepositoryOption } from "../repositories";
import { AssetsWall } from "./AssetsWall";
import { MAX_PAGE_SIZE, type Browse, type BrowseQuery } from "./browse";
import { mergeAssetFilters, type AssetUserFilter } from "./model/filter";
import { FilterTool } from "./filtering/FilterTool";
import { fixedBrowse, loadStackAssets } from "./stack";
import { isSearchByImageFile, SEARCH_BY_IMAGE_ACCEPT } from "./model/visualSearch";
import { pickFiles, type PickedFile } from "../../platform/files";
import { browseChips } from "./filtering/chips";
import { getBrowseItemAsset, resolveBrowseSelectedAssetIds } from "./model/browseItems";
import { toSelectedLogicalMedia, type SelectedLogicalMedia } from "./model/selectedLogicalMedia";
import { deleteAssetsPermanently, emptyTrash, removeMissing, restoreAssets, trashAssets } from "./lifecycle";
import { addTags, addToAlbum, downloadAssets, loadAlbums, setLiked, setRating, stackAssets, type AlbumOption } from "./actions";
import { TagPicker } from "./filtering/TagPicker";
import { TrashHoldNotice } from "./TrashHoldNotice";
import { ShareDialog } from "../share";
import { formatMonth, TimeJumpControl } from "./TimeJumpControl";
import { loadTimelineHistogram, type TimelineBucket } from "./timeline";
import { parseAssetBrowseParams, serializeAssetBrowseParams } from "./model/browseRouteState";
import { ViewerRoute } from "./ViewerStack";

/** web/'s DEFAULT_ASSET_TYPES: the wall lists photos and videos; audio stays in Music. */
const DEFAULT_TYPES = ["PHOTO", "VIDEO"];
/** How long the Undo toast of a move to Trash or a restore stays (web/'s UNDO_TOAST_MS). */
const UNDO_TOAST_MS = 8000;

// The viewer loads with import() when a photo is opened (P8).
type ViewerModule = typeof import("./viewer/AssetViewer");
const viewerModule = signal<ViewerModule | null>(null);
const loadViewer = () => import("./viewer/AssetViewer").then((m) => viewerModule.set(m));

/** Numbers each wall's Agent contribution. */
let walls = 0;

export function AssetsPage(props: {
  path: string;
  assetId?: string;
  navigate: (path: string, replace?: boolean) => void;
  lifecycle?: "trashed" | "missing";
  repositoryId?: string;
  /** An album's wall (/collections/:albumId), inside the album page. */
  albumId?: number;
  /** An Event's wall (/collections/events/:eventId), inside the Event page. */
  eventId?: string;
  /** A person's wall (/people/:personId), inside the person page. */
  personId?: number;
  /** A place's wall (/collections/places/:placeKey), inside the place page. */
  placeKey?: string;
  /**
   * Any other collection's wall: where it lives (the viewer opens under it)
   * and the filter that makes it (Liked, a utility classifier, a tag, a
   * folder).
   */
  constraint?: { base: string; filter: NonNullable<BrowseQuery["filter"]> };
  /** Where an open viewer closes to, for one opened from another page; the wall when absent. */
  closeTo?: string;
  /** Content between the header and the wall (an Event's route strip, a folder's subfolders). */
  lead?: JSX.Element;
  /** The album or Event page's header: its name and actions in place of the heading. */
  header?: JSX.Element | ((total: number | undefined) => JSX.Element);
  /**
   * More selection actions (the album page's Remove from album): the entries
   * after Share, and what to do with the selected asset ids. `done` ends the
   * selection and reloads the wall.
   */
  selectionActions?: {
    items: MenuEntry[] | ((logical: SelectedLogicalMedia[]) => MenuEntry[]);
    onSelect: (id: string, assetIds: string[], done: () => void, logical: SelectedLogicalMedia[]) => void;
  };
}) {
  const trash = props.lifecycle === "trashed";
  const missing = props.lifecycle === "missing";
  // Either lifecycle view: every kind of asset, no search, type or scope.
  const lifecycleView = trash || missing;
  const album = props.albumId !== undefined;
  const event = props.eventId !== undefined;
  const person = props.personId !== undefined;
  const place = props.placeKey !== undefined;
  const scoped = props.constraint !== undefined;
  /** Every asset, not an album's, an event's or another part of them. */
  const everything = !lifecycleView && !album && !event && !person && !place && !scoped;
  // Where the wall lives; the viewer opens at `${base}/:assetId`.
  const base = missing
    ? `/storage/${props.repositoryId}/missing`
    : trash
      ? props.repositoryId
        ? `/storage/${props.repositoryId}/trash`
        : "/collections/trash"
      : album
        ? `/collections/${props.albumId}`
        : event
          ? `/collections/events/${props.eventId}`
          : person
            ? `/people/${props.personId}`
            : place
              ? `/collections/places/${encodeURIComponent(props.placeKey!)}`
              : scoped
                ? props.constraint!.base
                : "/assets";
  const albumName = signal("");
  if (album && !props.header)
    void api.GET("/api/v1/albums/{id}", { params: { path: { id: props.albumId! } } }).then(({ data }) => albumName.set((data as { album_name?: string } | undefined)?.album_name ?? ""));
  const repositories = signal<RepositoryOption[]>([]);
  const loadScopes = () => {
    if (everything)
      void loadRepositoryOptions()
        .then((options) => repositories.set(options))
        .catch(() => null);
  };
  loadScopes();
  const confirming = signal<"delete" | "empty" | "remove" | "removeAll" | null>(null);
  // web/'s Add to Album and Add tags dialogs.
  const dialog = signal<"album" | "tags" | "share" | null>(null);
  const shareIds = signal<string[]>([]);
  const albums = signal<AlbumOption[] | null>(null);
  const pendingTags = signal<string[]>([]);
  // web/'s time jump: an unloaded month reopens the wall at its list offset.
  const jumped = signal<TimelineBucket | null>(null);
  const browse = signal<Browse | null>(null);
  // The viewer's code loads with the first photo the route names: at once,
  // or later on a page kept since (a photo opened from the map or a link).
  effect(() => {
    if (props.assetId && !untracked(viewerModule)) void loadViewer();
  });
  // web/'s stack carousel: a stack's members in the viewer, over the wall.
  const stackView = signal<{ browse: Browse; tile: number } | null>(null);
  async function openStack(wall: Browse, tile: number) {
    const item = wall.item(tile);
    if (!item || item.type !== "stack") return;
    try {
      const [members] = await Promise.all([loadStackAssets(item.representative), loadViewer()]);
      if (members.length === 0) throw new Error("empty stack");
      stackView.set({
        browse: fixedBrowse(members),
        tile: Math.max(
          0,
          members.findIndex((asset) => asset.asset_id === item.representative.asset_id),
        ),
      });
    } catch {
      toast(t("assets.stackCarousel.error"), { tone: "danger" });
    }
  }
  // web/'s search by image: the picked picture is page state, not in the URL.
  const imageQuery = signal<PickedFile | null>(null);

  const pathname = () => props.path.split(/[?#]/)[0];
  const params = () => new URLSearchParams(props.path.split("#")[0].split("?")[1] ?? "");
  const route = computed(() => parseAssetBrowseParams(params()));
  const query = computed<BrowseQuery>(() => {
    if (lifecycleView) {
      // includeAudio: every kind of asset, in the Trash or missing.
      const filter = mergeAssetFilters(route().filter, { lifecycle_state: missing ? "missing" : "trashed", repository_id: props.repositoryId });
      return { filter, sortBy: route().sort };
    }
    // An asset opened from another page may be anywhere: not only in the browse
    // scope, past a time jump or among the results of a picture.
    const visiting = Boolean(props.closeTo);
    const scope = album || event || person || place || scoped || visiting ? null : browseRepositoryId();
    const constraint = album
      ? { album_id: props.albumId }
      : event
        ? { event_id: props.eventId }
        : person
          ? { person_id: props.personId }
          : place
            ? { place_key: props.placeKey }
            : scoped
              ? props.constraint!.filter
              : scope
                ? { repository_id: scope }
                : undefined;
    const filter = mergeAssetFilters(route().filter, constraint);
    // web/'s buildAssetApiFilter: the default types only while no type is chosen.
    if (filter.type === undefined && filter.types === undefined) filter.types = DEFAULT_TYPES;
    const search = route().query.trim() || undefined;
    const similar = route().similarAssetId?.trim() || undefined;
    // A typed query or a similar search replaces the picture (web/'s rule).
    const image = search || similar || visiting ? undefined : (imageQuery() ?? undefined);
    return { filter, sortBy: route().sort, search, similar, image, ...(jumped() && !search && !similar && !image && !visiting ? { startOffset: jumped()!.offset, startMonth: jumped()!.month } : {}) };
  });
  // The histogram follows the wall's scope, filter and sort (not the jump).
  const histogramKey = computed(() => {
    const { startOffset: _jump, startMonth: _month, ...rest } = query();
    return rest.search || rest.similar || rest.image || lifecycleView ? null : JSON.stringify(rest);
  });
  const histogram = resource(histogramKey, async () => {
    const { startOffset: _jump, startMonth: _month, ...rest } = untracked(query);
    // A failed histogram hides the time jump, as in web/; the same one read
    // again leaves it.
    const key = untracked(histogramKey);
    const result = await loadTimelineHistogram(rest);
    if (!result) throw new Error("timeline failed");
    return { key, buckets: result.buckets };
  });
  onLibraryChange(() => {
    loadScopes();
    if (jumped()) void followJump();
    else histogram.refetch();
  });
  /** The month jumped to has another offset once photographs came or went above it: the wall moves with it. */
  let follows = 0;
  async function followJump() {
    const mine = ++follows;
    const key = histogramKey();
    // A search took the wall over, which the jump no longer says where to open.
    if (!key) return void jumped.set(null);
    const month = jumped()!.month;
    const { startOffset: _jump, startMonth: _month, ...rest } = query();
    const next = (await loadTimelineHistogram(rest).catch(() => null))?.buckets;
    if (mine !== follows || key !== untracked(histogramKey) || untracked(jumped)?.month !== month) return;
    // Where the month is now is not known: the wall waits for the next change.
    if (!next) return;
    histogram.mutate({ key, buckets: next });
    const found = next.find((bucket) => bucket.month === month);
    const moved = found?.offset !== jumped()!.offset;
    jumped.set(found && found.offset > 0 ? found : null);
    if (!moved) void browse()?.refresh();
  }
  const buckets = () => (histogramKey() && histogram()?.key === histogramKey() ? histogram()!.buckets : []);
  function jumpTo(bucket: TimelineBucket) {
    const current = browse();
    if (!current) return;
    if (bucket.offset >= current.startOffset()) {
      const loaded = current.groups().find((group) => group.month !== null && group.month <= bucket.month);
      if (loaded) {
        current.scrollToTile(loaded.firstTile);
        return;
      }
    }
    jumped.set(bucket.offset > 0 ? bucket : null);
  }
  // The page's query without a viewer's semantic match time (web/'s t_ms).
  const searchWithout = () => {
    const next = new URLSearchParams(params());
    next.delete("t_ms");
    const value = next.toString();
    return value ? `?${value}` : "";
  };
  const closedPath = () => props.closeTo ?? `${base}${searchWithout()}`;
  const assetPath = (tile: number) => {
    const item = browse()?.item(tile);
    if (!item) return null;
    // A search match of a video opens at its best moment (web/'s openViewer bestTsMs).
    const best = (item as { bestTsMs?: number }).bestTsMs;
    const query = new URLSearchParams(searchWithout().slice(1));
    if (best != null && Number.isFinite(best)) query.set("t_ms", String(Math.max(0, Math.round(best))));
    const value = query.toString();
    return `${base}/${getBrowseItemAsset(item).asset_id}${value ? `?${value}` : ""}`;
  };
  // The open photo is URL state (/assets/:assetId), found among the loaded tiles.
  const openTile = computed(() => (props.assetId && browse() ? browse()!.findTile(props.assetId) : -1));
  effect(() => browse()?.setOpened(props.assetId));
  // The branch follows only open / closed: paging within the viewer replaces
  // the URL and must not remount it.
  const viewerOpen = computed(() => openTile() >= 0 && viewerModule() !== null);
  // web/'s locating: a photo opened from elsewhere (the map, a link) that the
  // loaded pages lack is looked for page by page, over a black layer; one the
  // wall does not hold at all closes the viewer.
  const locating = computed(() => {
    const wall = browse();
    return Boolean(props.assetId) && wall !== null && !wall.state().loading && openTile() < 0;
  });
  effect(() => {
    if (!locating()) return;
    const wall = browse()!;
    const state = wall.state();
    if (state.loadingMore || state.error) return;
    if (state.hasMore) return void untracked(() => wall.loadMore(MAX_PAGE_SIZE));
    const timer = setTimeout(() => props.navigate(untracked(closedPath), true), 500);
    return () => clearTimeout(timer);
  });
  const commit = (next: ReturnType<typeof route>) => {
    const search = serializeAssetBrowseParams(next, params()).toString();
    props.navigate(pathname() + (search ? `?${search}` : ""), true);
  };
  const typeValue = () => (route().filter.type === "PHOTO" ? "photo" : route().filter.type === "VIDEO" ? "video" : "all");
  const setType = (value: string) => {
    const { type: _previous, ...rest } = route().filter;
    const type = value === "photo" ? "PHOTO" : value === "video" ? "VIDEO" : undefined;
    commit({ ...route(), filter: type ? { ...rest, type } : rest });
  };
  // The selected items' asset ids: a stack by its representative (web/'s
  // resolveBrowseSelectedAssetIds, "visible").
  const selectedAssetIds = () => {
    const current = browse();
    if (!current) return [];
    const items = current.selectedItems();
    return resolveBrowseSelectedAssetIds(
      items.map((item) => item.id),
      items,
    );
  };
  // Only the page shown offers its selection (the Shell keeps recent pages
  // mounted, hidden); each wall is its own contributor.
  const shown = PageActive();
  contribute(`gallery-selection:${++walls}`, () => {
    if (!shown()) return null;
    const assetIds = selectedAssetIds();
    return { type: "selection", assetIds, label: tn("lumilio.context.selected", assetIds.length) };
  });
  // The selection as media items (web/'s selectedLogicalMedia), for actions
  // that correct by media item (an Event's split, move, remove).
  const selectedLogical = () => (browse()?.selectedItems() ?? []).map(toSelectedLogicalMedia);
  const extraSelectionItems = (): MenuEntry[] => {
    const items = props.selectionActions?.items;
    return typeof items === "function" ? items(selectedLogical()) : (items ?? []);
  };
  const failed = (error: unknown, fallback: string) => toast(localizeAPIProblem(error, fallback), { tone: "danger" });
  async function moveToTrash() {
    const ids = selectedAssetIds();
    if (ids.length === 0) return;
    try {
      await trashAssets(ids);
      browse()?.setSelecting(false);
      toast(tn("assets.assetsPageHeader.messages.deleteSuccess", ids.length), {
        tone: "success",
        duration: UNDO_TOAST_MS,
        action: {
          label: t("assets.assetsPageHeader.undo"),
          onPress: () => void restoreAssets(ids).catch((error) => failed(error, t("assets.lifecycle.actionFailed"))),
        },
      });
    } catch (error) {
      failed(error, t("assets.assetsPageHeader.messages.deleteError"));
    }
  }
  /** Rating and liked: every selected asset, then a toast with the count (web/'s batchUpdateAssets). */
  async function update(run: (ids: string[]) => Promise<void>) {
    const ids = selectedAssetIds();
    if (ids.length === 0) return;
    try {
      await run(ids);
      browse()?.setSelecting(false);
      libraryChanged();
      toast(tn("bulk.updateSuccess", ids.length), { tone: "success" });
    } catch {
      toast(t("bulk.updateError"), { tone: "danger" });
    }
  }
  async function addSelectedToAlbum(albumId: number) {
    const ids = selectedAssetIds();
    try {
      await addToAlbum(albumId, ids);
      dialog.set(null);
      browse()?.setSelecting(false);
      toast(tn("assets.assetsPageHeader.messages.addToAlbumSuccess", ids.length), { tone: "success" });
    } catch (error) {
      failed(error, t("assets.assetsPageHeader.messages.addToAlbumError"));
    }
  }
  async function applyTags() {
    const ids = selectedAssetIds();
    try {
      await addTags(ids, pendingTags());
      dialog.set(null);
      browse()?.setSelecting(false);
      toast(tn("assets.assetsPageHeader.messages.addTagsSuccess", ids.length), { tone: "success" });
    } catch (error) {
      failed(error, t("assets.assetsPageHeader.messages.addTagsError"));
    }
  }
  async function stackSelected() {
    const ids = selectedAssetIds();
    if (ids.length < 2) return;
    try {
      await stackAssets(ids);
      browse()?.setSelecting(false);
      toast(tn("assets.assetsPageHeader.messages.stackSuccess", ids.length), { tone: "success" });
    } catch {
      toast(t("assets.assetsPageHeader.messages.stackError"), { tone: "danger" });
    }
  }
  async function downloadSelected() {
    const ids = selectedAssetIds();
    const assets = (browse()?.selectedItems() ?? []).map(getBrowseItemAsset);
    try {
      if ((await downloadAssets(ids, assets)) === "browser") toast(t("assets.assetsPageHeader.messages.downloadStart"), { tone: "success" });
    } catch (error) {
      failed(error, t("assets.assetsPageHeader.messages.downloadError"));
    }
  }
  async function restore() {
    const ids = selectedAssetIds();
    if (ids.length === 0) return;
    try {
      await restoreAssets(ids);
      browse()?.setSelecting(false);
      toast(tn("assets.trash.messages.restoreSuccess", ids.length), {
        tone: "success",
        duration: UNDO_TOAST_MS,
        action: {
          label: t("assets.assetsPageHeader.undo"),
          onPress: () => void trashAssets(ids).catch((error) => failed(error, t("assets.lifecycle.actionFailed"))),
        },
      });
    } catch (error) {
      failed(error, t("assets.lifecycle.actionFailed"));
    }
  }
  async function runConfirmed() {
    const what = confirming();
    try {
      if (what === "delete") await deleteAssetsPermanently(selectedAssetIds());
      else if (what === "empty") await emptyTrash(props.repositoryId);
      else if (what === "remove") await removeMissing({ assetIds: selectedAssetIds() });
      else if (what === "removeAll") await removeMissing({ repositoryId: props.repositoryId! });
      browse()?.setSelecting(false);
      toast(t("assets.lifecycle.actionComplete"), { tone: "success" });
    } catch (error) {
      failed(error, t("assets.lifecycle.actionFailed"));
    }
  }
  const selectedCount = () => browse()?.selection() ?? 0;
  const total = () => browse()?.state().total ?? 0;

  const sortLabel = () => (route().sort === "recently_added" ? t("assets.assetsPageHeader.sortByOptions.recentlyAdded") : t("assets.assetsPageHeader.sortByOptions.dateCaptured"));

  const defaultTitle = () => (missing ? t("assets.lifecycle.missing") : trash ? t("assets.trash.title") : album ? albumName() : t("assets.all.title"));
  const knownTotal = () => (typeof browse()?.state().total === "number" ? browse()!.state().total : undefined);
  const controls = () => (
    <>
      {buckets().length > 0 ? (
        <TimeJumpControl buckets={buckets()} activeMonth={browse()?.activeMonth() ?? null} onJump={jumpTo} onLatest={() => (jumped() ? jumped.set(null) : browse()?.scrollToTile(0))} />
      ) : null}
      {trash && total() > 0 ? <Button variant="secondary" size="sm" label={t("assets.lifecycle.emptyTrash")} onPress={() => confirming.set("empty")} /> : null}
      {missing && total() > 0 && props.repositoryId ? <Button variant="secondary" size="sm" label={t("assets.lifecycle.removeMissing")} onPress={() => confirming.set("removeAll")} /> : null}
      {lifecycleView ? null : (
        <SegmentedControl
          size="sm"
          label={t("assets.filterTool.typeSection.title")}
          value={typeValue()}
          onChange={setType}
          options={[
            { value: "all", title: t("assets.filterTool.common.all") },
            { value: "photo", title: t("assets.typeSwitch.photos") },
            { value: "video", title: t("assets.typeSwitch.videos") },
          ]}
        />
      )}
      <Menu
        trigger={<Button variant="ghost" size="sm" leadingIcon="lucide/arrow-up-down" label={sortLabel()} onPress={() => undefined} />}
        items={[
          { id: "date_captured", label: t("assets.assetsPageHeader.sortByOptions.dateCaptured"), checked: route().sort === "date_captured" },
          { id: "recently_added", label: t("assets.assetsPageHeader.sortByOptions.recentlyAdded"), checked: route().sort === "recently_added" },
        ]}
        onSelect={(id) => commit({ ...route(), sort: id === "recently_added" ? "recently_added" : "date_captured" })}
      />
      {everything && repositories().length > 0 ? (
        <Select
          size="sm"
          label={t("assets.assetsPageHeader.scope.title")}
          value={browseRepositoryId() ?? "all"}
          options={[{ value: "all", title: t("navbar.repository.all") }, ...repositories().map((r) => ({ value: r.id, title: repositoryDisplayName(r) }))]}
          onChange={(value) => void setBrowseRepositoryId(value === "all" ? null : value)}
        />
      ) : null}
      <FilterTool initial={route().filter} onChange={(filter: AssetUserFilter) => commit({ ...route(), filter })} />
      {/* Only the main wall searches (web/'s searchEnabled): a person's,
          album's, event's or place's header has no room or use for it. */}
      {everything ? (
        <Button
          variant="ghost"
          size="sm"
          leadingIcon="lucide/image-up"
          label={t("assets.searchByImage.entry")}
          onPress={() =>
            void pickFiles("files", SEARCH_BY_IMAGE_ACCEPT, t("upload.formats.photos")).then((files) => {
              const picture = files.find(isSearchByImageFile);
              if (!picture) return;
              imageQuery.set(picture);
              if (route().query || route().similarAssetId) commit({ ...route(), query: "", similarAssetId: undefined });
            })
          }
        />
      ) : null}
      <Button
        variant="ghost"
        size="sm"
        leadingIcon="lucide/square-mouse-pointer"
        label={t("assets.assetsPageHeader.selectionMode.label")}
        pressed={browse()?.selecting() ?? false}
        onPress={() => browse()?.setSelecting(!browse()!.selecting())}
      />
    </>
  );
  const header = () =>
    typeof props.header === "function" ? (
      <View class="gap-3">
        {props.header(browse()?.state().total)}
        <View class="min-w-0 max-w-full flex-row flex-wrap items-center gap-1.5">{controls()}</View>
      </View>
    ) : props.header ? (
      <View web={{ element: "header" }} class="min-w-0 flex-row flex-wrap items-end gap-x-3 gap-y-2">
        <View class="min-w-40 flex-1 flex-row items-baseline gap-2">
          {props.header}
          <If when={knownTotal() !== undefined}>
            <Text class="shrink-0 tabular-nums text-sm text-fg-muted">{(knownTotal() ?? 0).toLocaleString()}</Text>
          </If>
        </View>
        <View class="shrink-0 flex-row flex-wrap items-center gap-1.5">{controls()}</View>
      </View>
    ) : (
      <PageHeader title={defaultTitle()} named={album} count={knownTotal()} actions={controls()} />
    );
  const selectionBar = () => (
    <SelectionBar
      label={t("selection.toolbar")}
      clearLabel={t("selection.clear")}
      countLabel={tn("selection.count", selectedCount())}
      onClose={() => browse()?.setSelecting(false)}
      actions={
        missing ? (
          <Button size="sm" variant="danger" leadingIcon="lucide/trash-2" disabled={selectedCount() === 0} label={t("assets.lifecycle.removeMissing")} onPress={() => confirming.set("remove")} />
        ) : trash ? (
          <View class="flex-row gap-1.5">
            <Button
              size="sm"
              variant="primary"
              leadingIcon="lucide/rotate-ccw"
              disabled={selectedCount() === 0}
              label={tn("assets.trash.bulkActions.restore.label", selectedCount())}
              onPress={() => void restore()}
            />
            <Button size="sm" variant="danger" leadingIcon="lucide/trash-2" disabled={selectedCount() === 0} label={t("assets.lifecycle.deletePermanently")} onPress={() => confirming.set("delete")} />
          </View>
        ) : (
          <Menu
            trigger={<Button size="sm" disabled={selectedCount() === 0} label={t("assets.assetsPageHeader.actions.title")} onPress={() => undefined} />}
            items={[
              {
                id: "rating",
                label: t("assets.assetsPageHeader.actions.setRating"),
                children: [
                  ...[5, 4, 3, 2, 1].map((n) => ({ id: `rating:${n}`, label: t("assets.filterTool.ratingSection.rating_n", { n }) })),
                  { id: "rating:0", label: t("assets.assetsPageHeader.actions.unrated") },
                ],
              },
              {
                id: "liked",
                label: t("assets.assetsPageHeader.actions.likedMenu"),
                children: [
                  { id: "liked:true", label: t("assets.assetsPageHeader.actions.like") },
                  { id: "liked:false", label: t("assets.assetsPageHeader.actions.unlike") },
                ],
              },
              { id: "stack", label: t("assets.assetsPageHeader.actions.stackSelected"), disabled: selectedCount() < 2 },
              { id: "tags", label: t("assets.assetsPageHeader.actions.addTags"), separatorBefore: true },
              { id: "album", label: t("assets.assetsPageHeader.actions.addToAlbum") },
              { id: "download", label: t("assets.assetsPageHeader.actions.downloadAll") },
              { id: "share", label: t("assets.assetsPageHeader.bulkActions.share.label") },
              ...extraSelectionItems(),
              { id: "trash", label: t("assets.assetsPageHeader.actions.deleteSelected"), destructive: true, separatorBefore: true },
            ]}
            onSelect={(id) => {
              if (id === "trash") void moveToTrash();
              else if (id === "download") void downloadSelected();
              else if (id === "stack") void stackSelected();
              else if (extraSelectionItems().some((item) => item.id === id)) {
                props.selectionActions!.onSelect(
                  id,
                  selectedAssetIds(),
                  () => {
                    browse()?.setSelecting(false);
                    libraryChanged();
                  },
                  selectedLogical(),
                );
              } else if (id === "share") {
                shareIds.set(selectedAssetIds());
                dialog.set("share");
              } else if (id === "tags") {
                pendingTags.set([]);
                dialog.set("tags");
              } else if (id === "album") {
                albums.set(null);
                dialog.set("album");
                void loadAlbums().then(
                  (list) => albums.set(list),
                  () => albums.set([]),
                );
              } else if (id.startsWith("rating:")) void update((ids) => setRating(ids, Number(id.slice(7))));
              else if (id.startsWith("liked:")) void update((ids) => setLiked(ids, id === "liked:true"));
            }}
          />
        )
      }
    />
  );

  return (
    <TablePage
      scroll="content"
      inset
      header={header()}
      selection={browse()?.selecting() ? selectionBar() : null}
      toolbar={
        <View class="gap-2">
          {props.lead ?? null}
          {missing ? <Text class="text-sm text-fg-muted">{t("assets.lifecycle.missingHelp")}</Text> : null}
          {trash ? <TrashHoldNotice repositoryId={props.repositoryId} /> : null}
          {jumped() ? (
            <View testID="time-jump-banner" class="flex-row items-center justify-between gap-2 rounded-md border border-border bg-bg-sunken px-3 py-1.5">
              <Text class="text-xs text-fg-muted">{t("assets.timeJump.viewingFrom", { month: formatMonth(jumped()!.month) })}</Text>
              <Button size="sm" variant="ghost" leadingIcon="lucide/corner-up-left" label={t("assets.timeJump.backToLatest")} onPress={() => jumped.set(null)} />
            </View>
          ) : null}
          <FilterChips
            chips={[
              ...(query().image
                ? [
                    {
                      key: "image",
                      label: query().image!.name || t("assets.searchByImageChipFallback"),
                      onRemove: () => imageQuery.set(null),
                      removeLabel: t("assets.assetsPageHeader.activeFilters.removeQuery", { query: query().image!.name || t("assets.searchByImageChipFallback") }),
                    },
                  ]
                : []),
              ...browseChips({
                query: route().query,
                filter: route().filter,
                onClearQuery: () => commit({ ...route(), query: "" }),
                onRemoveFilter: (key) => {
                  const { [key]: _removed, ...rest } = route().filter;
                  commit({ ...route(), filter: rest });
                },
              }),
            ]}
            clearAllLabel={t("collectionState.filteredEmpty.clear")}
            onClearAll={() => {
              imageQuery.set(null);
              commit({ ...route(), query: "", filter: route().filter.type && route().filter.type !== "AUDIO" ? { type: route().filter.type } : {} });
            }}
          />
        </View>
      }
    >
      <AssetsWall
        empty={
          missing
            ? { title: t("assets.lifecycle.missingEmpty"), description: t("assets.lifecycle.missingEmptyHelp") }
            : trash
              ? { title: t("assets.trash.emptyTitle"), description: t("assets.trash.emptyDescription") }
              : query().similar || query().image
                ? { title: t("assets.all.emptySimilarTitle"), description: t("assets.all.emptySimilarDescription") }
                : query().search
                  ? { title: t("assets.all.emptySearchTitle"), description: t("assets.all.emptySearchDescription") }
                  : Object.values(route().filter).some((value) => value != null)
                    ? { title: t("assets.all.emptyFilteredTitle"), description: t("assets.all.emptyFilteredDescription") }
                    : { title: t("assets.all.emptyTitle"), description: t("assets.all.emptyDescription"), part: everything ? "assets" : undefined }
        }
        query={query()}
        onBrowse={(next) => browse.set(next)}
        onOpenStack={(wall, tile) => void openStack(wall, tile)}
        onOpen={(_, tile) => {
          const path = assetPath(tile);
          if (!path) return;
          void loadViewer().then(() => props.navigate(path));
        }}
      />
      {dialog() === "share" ? <ShareDialog source={{ kind: "asset_snapshot", assetIds: shareIds() }} onClose={() => dialog.set(null)} /> : null}
      <Dialog
        open={dialog() === "album"}
        size="md"
        title={t("assets.assetsPageHeader.addToAlbumModal.title")}
        description={tn("assets.assetsPageHeader.addToAlbumModal.message", selectedCount())}
        onClose={() => dialog.set(null)}
      >
        {albums() === null ? (
          <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
        ) : albums()!.length === 0 ? (
          <Text class="text-sm text-fg-muted">{t("assets.assetsPageHeader.addToAlbumModal.noAlbumsFound")}</Text>
        ) : (
          <Scroll style={{ maxHeight: 320 }}>
            <View class="gap-1">
              {albums()!.map((album) => (
                <View class="flex-row items-center justify-between gap-3 border-t border-border py-2">
                  <View class="min-w-0 flex-1">
                    <Text class="text-sm text-fg">{album.album_name}</Text>
                    <Text class="text-xs text-fg-muted">{tn("assets.assetsPageHeader.addToAlbumModal.itemCount", album.asset_count || 0)}</Text>
                  </View>
                  <Button size="sm" label={t("assets.assetsPageHeader.addToAlbumModal.add")} onPress={() => void addSelectedToAlbum(album.album_id)} />
                </View>
              ))}
            </View>
          </Scroll>
        )}
      </Dialog>
      <Dialog
        open={dialog() === "tags"}
        size="sm"
        title={t("assets.assetsPageHeader.addTagsModal.title")}
        description={tn("assets.assetsPageHeader.addTagsModal.message", selectedCount())}
        onClose={() => dialog.set(null)}
        footer={
          <View class="flex-row gap-2">
            <Button variant="secondary" label={t("common.cancel")} onPress={() => dialog.set(null)} />
            <Button variant="primary" label={tn("assets.assetsPageHeader.addTagsModal.apply", pendingTags().length)} disabled={pendingTags().length === 0} onPress={() => void applyTags()} />
          </View>
        }
      >
        <TagPicker
          label={t("assets.assetsPageHeader.addTagsModal.searchPlaceholder")}
          noResults={t("assets.assetsPageHeader.addTagsModal.noResults")}
          selected={pendingTags()}
          onChange={(value) => pendingTags.set(value)}
          createLabel={(name) => t("assets.assetsPageHeader.addTagsModal.create", { name })}
        />
      </Dialog>
      <ConfirmDialog
        open={confirming() !== null}
        destructive
        title={
          confirming() === "empty"
            ? tn("assets.lifecycle.emptyTitle", total())
            : confirming() === "removeAll"
              ? tn("assets.lifecycle.removeMissingTitle", total())
              : confirming() === "remove"
                ? tn("assets.lifecycle.removeMissingTitle", selectedAssetIds().length)
                : tn("assets.lifecycle.deleteTitle", selectedAssetIds().length)
        }
        description={confirming() === "empty" ? t("assets.lifecycle.emptyWarning") : missing ? t("assets.lifecycle.missingWarning") : t("assets.lifecycle.permanentWarning")}
        confirmLabel={
          confirming() === "empty"
            ? tn("assets.lifecycle.emptyConfirm", total())
            : confirming() === "removeAll"
              ? tn("assets.lifecycle.removeMissingConfirm", total())
              : confirming() === "remove"
                ? tn("assets.lifecycle.removeMissingConfirm", selectedAssetIds().length)
                : t("assets.lifecycle.deletePermanently")
        }
        cancelLabel={t("common.cancel")}
        onConfirm={runConfirmed}
        onClose={() => confirming.set(null)}
      />
      {stackView() && viewerModule()
        ? (() => {
            const { AssetViewer } = viewerModule()!;
            const current = stackView()!;
            const close = () => stackView.set(null);
            // It is this page's, not the address's: it would stay over the page a link in it leads to.
            const leave = (path: string, replace?: boolean) => {
              close();
              props.navigate(path, replace);
            };
            return <ViewerRoute dismiss={close} render={() => <AssetViewer browse={current.browse} tile={current.tile} stack navigate={leave} onShow={() => undefined} onClose={close} />} />;
          })()
        : null}
      {/* web/'s viewer before it knows its slide: black, with what it waits for. */}
      <If when={Boolean(props.assetId) && !viewerOpen()}>
        <Lightbox label={t("assets.viewer.label")} onClose={() => props.navigate(closedPath())}>
          <WindowStrip />
          <View testID="viewer-locating" class="flex-1 items-center justify-center p-6">
            <View class="items-start gap-2">
              <View class="flex-row items-center gap-2">
                <Spinner onMedia label={locating() ? t("assets.all.locating_asset") : t("assets.all.loading_assets")} />
                <Text class="text-sm text-on-media">{locating() ? t("assets.all.locating_asset") : t("assets.all.loading_assets")}</Text>
              </View>
              <If when={locating()}>
                <Text class="text-xs text-on-media-muted">{browse()?.state().hasMore ? t("assets.all.loading_more_data") : t("assets.all.asset_not_available")}</Text>
              </If>
            </View>
          </View>
        </Lightbox>
      </If>
      {viewerOpen()
        ? (() => {
            const { AssetViewer } = viewerModule()!;
            const current = browse()!;
            const close = () => props.navigate(closedPath(), true);
            return (
              <ViewerRoute
                dismiss={close}
                render={() => (
                  <AssetViewer
                    browse={current}
                    tile={openTile()}
                    onShow={(tile) => {
                      const path = assetPath(tile);
                      if (path) props.navigate(path, true);
                    }}
                    onClose={close}
                    startMs={Number(params().get("t_ms")) || undefined}
                    navigate={props.navigate}
                    onEdit={(assetId) => props.navigate(`/studio?assetId=${encodeURIComponent(assetId)}`)}
                    onSimilar={(queryId, hitId) => props.navigate(`/assets${hitId ? `/${hitId}` : ""}?similar=${encodeURIComponent(queryId)}`)}
                  />
                )}
              />
            );
          })()
        : null}
    </TablePage>
  );
}
