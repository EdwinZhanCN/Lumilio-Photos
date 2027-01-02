// The Assets wall (web/'s JustifiedGallery on nsh, D12): a List over the Rust
// timeline's rows, group headers with their counts, justified tiles at a
// 220 px target with 2 px gaps and square corners. A tile is a soft field of
// the picture's own colours until its thumbnail is ready (a neutral one while
// the Server has not read them): it says Processing while the Server is still
// making the thumbnail, and comes up into the picture by itself. An asset whose
// thumbnail failed stays a neutral tile with a warning mark. Selecting insets
// the tile and gives it an accent ring.
import { cleanup, computed, createAnimatedValue, effect, Image, List, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Empty, Icon, isLumi, LabelText, Pressable, Spinner, type TilePart } from "lumilio-ui";
import { tileFadeDuration } from "lumilio-ui/motion";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import type { BrowseItem } from "./types";
import { effectiveLanguage } from "../../lib/preferences";
import { EmptyState } from "../../components/collection";
import { createBrowse, type Browse, type BrowseQuery, type Row } from "./browse";
import { libraryVersion } from "../upload/process";
import { formatAssetGroupLabel } from "./model/assetGroups";
import { getBrowseItemAsset } from "./model/browseItems";
import { formatDuration, getAssetAriaLabel, isVideo } from "./model/mediaTypes";
import { formatMonth } from "./TimeJumpControl";
import { PageActive } from "../../lib/pageActive";
import { api } from "../../lib/session";

/** How long a tile waits before it asks again for a thumbnail being made: 2 s, then twice as long each time, up to 15 s. */
const retryDelay = (misses: number) => Math.min(2000 * 2 ** (misses - 1), 15_000);

/** The asset's processing state now, or undefined when the Server does not say. */
async function processingState(id: string) {
  const query = { include_thumbnails: false, include_tags: false, include_albums: false, include_species: false, include_ocr: false, include_faces: false };
  const { data } = await api.GET("/api/v1/assets/{id}", { params: { path: { id }, query } }).catch(() => ({ data: undefined }));
  return data?.status.state;
}

/** An asset whose thumbnail did not load: how often, and what its tile does about it. */
interface Missed {
  id: string;
  misses: number;
  /** `waiting` until it is time to ask again, `asking` while the image loads again, then `ready`, or `failed` for good. */
  phase: "waiting" | "asking" | "ready" | "failed";
}

function Tile(props: { browse: Browse; tile: number; width: number; height: number; onOpen: (tile: number) => void; onOpenStack?: (tile: number) => void }) {
  const shown = PageActive();
  const item = () => props.browse.item(props.tile);
  const asset = () => (item() ? getBrowseItemAsset(item()!) : undefined);
  // Starting the wall over (`reload`) empties the items while the tiles are
  // still there, and what follows something else as well (whether the page is
  // shown) runs again before the tiles go: nothing here may take the asset for
  // granted, not even inside an `If` that asked for it.
  const assetId = computed(() => asset()?.asset_id);
  // The tile view is kept for other photos as its row is recycled (WallRow's
  // Each), so a missed thumbnail is the asset's, not the tile's.
  const lastMissed = signal<Missed | null>(null);
  const missed = computed(() => (lastMissed()?.id === assetId() ? lastMissed() : null));
  const phase = () => missed()?.phase;
  const processing = () => phase() === "waiting" || phase() === "asking";
  // A missing thumbnail is a failure only when the Server has finished with the
  // asset; while it is processing, the thumbnail is still to come.
  const miss = () => {
    const current = asset();
    if (current) lastMissed.set({ id: current.asset_id, misses: (missed()?.misses ?? 0) + 1, phase: current.status.state === "processing" ? "waiting" : "failed" });
  };
  // The colours lie under the picture until it has faded in, and no longer:
  // a picture with holes in it stands on the neutral field.
  const arrived = signal<string | undefined>(undefined);
  let arrival: ReturnType<typeof setTimeout> | undefined;
  cleanup(() => clearTimeout(arrival));
  const loaded = () => {
    const current = missed();
    if (current) lastMissed.set({ ...current, phase: "ready" });
    const id = assetId();
    clearTimeout(arrival);
    arrival = setTimeout(() => assetId() === id && arrived.set(id), tileFadeDuration());
  };
  const colors = () => (phase() === "failed" || arrived() === assetId() ? undefined : asset()?.colors);
  effect(() => {
    const current = missed();
    if (current?.phase !== "waiting" || !shown()) return;
    const timer = setTimeout(async () => {
      // The state is read before the image: finished in between, the image is there.
      const state = await processingState(current.id);
      if (lastMissed() !== current || assetId() !== current.id) return;
      const now = asset();
      if (now && state && state !== now.status.state) props.browse.patch(props.tile, { ...now, status: { state } });
      lastMissed.set({ ...current, phase: "asking" });
    }, retryDelay(current.misses));
    cleanup(() => clearTimeout(timer));
  });
  // Re-read on every selection change; the count signal is the version.
  const selected = () => props.browse.selection() >= 0 && props.browse.timeline.selected(props.tile);
  return (
    <View
      role="button"
      accessibilityLabel={asset() ? getAssetAriaLabel(asset()!) : t("assets.mediaThumbnail.asset_alt_text")}
      accessibilityState={{ selected: selected(), busy: processing() }}
      testID={asset() ? `asset-${asset()!.asset_id}` : undefined}
      onPress={(e) =>
        e.modifiers.shift || e.modifiers.platform || e.modifiers.control || props.browse.selecting() || props.browse.selection() > 0
          ? props.browse.toggle(props.tile, e.modifiers.shift)
          : props.onOpen(props.tile)
      }
      class="overflow-hidden bg-bg-sunken hover:opacity-90 active:opacity-80 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      style={{ width: props.width, height: props.height, backgroundColor: colors()?.average, backgroundImage: colors() ? `linear-gradient(180deg, ${colors()!.top}, ${colors()!.bottom})` : undefined }}
    >
      <If when={processing()}>
        <View class="absolute inset-0 items-center justify-center">
          <View class={colors() ? "rounded-sm bg-scrim px-1.5 py-0.5" : ""}>
            <Text class={`text-xs ${colors() ? "text-on-media" : "text-fg-muted"}`}>{t("assets.mediaThumbnail.processing")}</Text>
          </View>
        </View>
      </If>
      <If when={Boolean(asset() && phase() !== "waiting" && phase() !== "failed")}>
        <Image
          src={assetId() ? assetUrls.thumbnail(assetId()!, "small", missed()?.misses) : undefined}
          fadeDuration={tileFadeDuration()}
          sharedElement={shown() && assetId() ? `asset:${assetId()}` : undefined}
          accessibilityElementsHidden
          onLoad={loaded}
          onError={miss}
          class={selected() ? "m-1.5 flex-1" : "flex-1"}
          style={{ objectFit: "cover" }}
        />
      </If>
      <If when={phase() === "failed"}>
        <View class="absolute inset-0 items-center justify-center text-warning">
          <Icon name="lucide/triangle-alert" />
        </View>
      </If>
      <If when={Boolean(asset() && isVideo(asset()!) && asset()!.duration)}>
        <View class="absolute bottom-1 right-1 rounded-sm bg-scrim px-1">
          <Text class="text-xs text-on-media">{formatDuration(asset()?.duration)}</Text>
        </View>
      </If>
      <If when={item()?.type === "stack" && !props.browse.selecting()}>
        {() => {
          const stack = () => item() as Extract<BrowseItem, { type: "stack" }>;
          const count = () => stack().members.length || stack().assets.length;
          const matched = () => stack().matchedMembers.length;
          const partial = () => matched() > 0 && matched() < count();
          const kind = () => (stack().stackKind === "burst" ? t("assets.stackDetail.burstKind") : t("assets.stackDetail.manualKind"));
          const label = () => (partial() ? t("assets.stackDetail.partialMatch", { kind: kind(), matched: matched(), total: count() }) : tn("assets.stackDetail.openButton", count()));
          return (
            <If
              when={props.onOpenStack}
              else={
                <View accessibilityLabel={label()} class="absolute bottom-1.5 right-1.5 h-6 flex-row items-center gap-1 rounded-sm bg-scrim px-1.5 text-on-media">
                  <Icon name={stack().stackKind === "burst" ? "lucide/gallery-horizontal-end" : "lucide/layers"} size={14} />
                  <Text class="text-xs text-on-media">{partial() ? t("assets.stackDetail.matchedOfTotal", { matched: matched(), total: count() }) : String(count())}</Text>
                </View>
              }
            >
              <Pressable label={label()} onPress={() => props.onOpenStack!(props.tile)} class="absolute bottom-1.5 right-1.5 h-6 flex-row items-center gap-1 rounded-sm bg-scrim px-1.5 text-on-media">
                <Icon name={stack().stackKind === "burst" ? "lucide/gallery-horizontal-end" : "lucide/layers"} size={14} />
                <Text class="text-xs text-on-media">{partial() ? t("assets.stackDetail.matchedOfTotal", { matched: matched(), total: count() }) : String(count())}</Text>
              </Pressable>
            </If>
          );
        }}
      </If>
      <If when={selected()}>
        <View class="absolute inset-0 rounded-sm border-2 border-accent" />
      </If>
    </View>
  );
}

function GroupHeader(props: { browse: Browse; group: number; first: boolean }) {
  const group = () => props.browse.group(props.group);
  return (
    <View class={`flex-row items-center gap-2 pb-1.5 ${props.first ? "" : "pt-6"}`}>
      <LabelText role="header" accessibilityLevel={2}>
        {group() ? formatAssetGroupLabel(group()!.key, effectiveLanguage()) : ""}
      </LabelText>
      <LabelText tone="faint" numeric>
        {String(group()?.count ?? "")}
      </LabelText>
    </View>
  );
}

function WallRow(props: { browse: Browse; row: () => Row; index: () => number; onOpen: (tile: number) => void; onOpenStack?: (tile: number) => void }) {
  // The row's tile widths. Kept by position: as the recycled cell shows
  // another row, each tile view stays and follows its new tile and width
  // instead of being made again (the scroll's work).
  const widths = () => (props.row()[1] === 0 ? [] : props.row().slice(3));
  return (
    <View style={{ height: props.row()[0] }}>
      <If
        when={props.row()[1] === 0}
        else={
          <View class="flex-row gap-0.5">
            <Each of={widths()} key="index">
              {(width, i) => <Tile browse={props.browse} tile={props.row()[2] + i()} width={width()} height={props.row()[0] - 2} onOpen={props.onOpen} onOpenStack={props.onOpenStack} />}
            </Each>
          </View>
        }
      >
        <GroupHeader browse={props.browse} group={props.row()[2]} first={props.index() === 0} />
      </If>
    </View>
  );
}

/**
 * The wall for a query; a new query starts it over. `onBrowse` hands the
 * browse model to the page (counts, selection); `onOpen` receives the opened
 * tile.
 */
export function AssetsWall(props: {
  query: BrowseQuery;
  onBrowse?: (browse: Browse) => void;
  onOpen?: (browse: Browse, tile: number) => void;
  /** web/'s stack badge: opens the stack's members in the viewer. */
  onOpenStack?: (browse: Browse, tile: number) => void;
  /** The empty state; web/'s "No assets yet" by default. With a `part`, Lumi draws it as that part's tile. */
  empty?: { title: string; description: string; part?: TilePart };
}) {
  const browse = signal<Browse | null>(null);
  // web/'s ScrollDateHint: the month at the wall's right edge, only while
  // scrolling (gone 700 ms after the last move), placed by how far down.
  // The place follows the scroll natively (scrollValue): no JS per frame.
  const wallHeight = signal(0);
  const contentHeight = signal(0);
  const scrollY = createAnimatedValue(0);
  const scrolling = signal(false);
  let settleTimer: ReturnType<typeof setTimeout> | undefined;
  const moved = () => {
    if (!scrolling()) scrolling.set(true);
    if (settleTimer !== undefined) clearTimeout(settleTimer);
    settleTimer = setTimeout(() => scrolling.set(false), 700);
  };
  cleanup(() => clearTimeout(settleTimer));
  /** How far down the hint sits: down the wall as the scroll goes down the
   * content, 24 pt from either end. A translation, as nsh animates only a
   * sticky view's `top`. */
  const hintY = () => {
    const height = wallHeight();
    const range = Math.max(1, contentHeight() - height);
    if (height <= 48) return 13;
    return scrollY.interpolate({ inputRange: [(24 * range) / height, ((height - 24) * range) / height], outputRange: [13, height - 35], extrapolate: "clamp" });
  };
  /** Warms the thumbnails of rows about to come in (nsh 0.10 `List.onPrefetch`). */
  const prefetchRows = (first: number, last: number) => {
    const current = browse();
    if (!current) return;
    for (let index = first; index <= last; index++) {
      const row = current.timeline.at(index);
      if (row[1] !== 1) continue;
      for (let i = 0; i < row.length - 3; i++) {
        const item = current.item(row[2] + i);
        if (item) void Image.prefetch(assetUrls.thumbnail(getBrowseItemAsset(item).asset_id, "small")).catch(() => undefined);
      }
    }
  };
  // Props are read where used: the body runs once (ARCHITECTURE).
  effect(() => {
    const query = props.query;
    const wall = browse();
    untracked(() => wall?.setQuery(query));
  });
  // New uploads materialized: the wall starts over to show them.
  let seenVersion = libraryVersion();
  effect(() => {
    const version = libraryVersion();
    if (version !== seenVersion) {
      seenVersion = version;
      // Untracked: the effect follows the version only, not the wall.
      void untracked(() => browse()?.reload());
    }
  });
  const open = (tile: number) => props.onOpen?.(browse()!, tile);

  // Coarse booleans keep <List> mounted across loadMore() state & row updates,
  // preserving scroll position instead of remounting back to y=0.
  const hasError = computed(() => Boolean(browse()?.state().error));
  const isEmpty = computed(() => {
    const current = browse();
    return Boolean(current && !current.state().error && !current.state().loading && current.rows().length === 0);
  });
  const showList = computed(() => browse() !== null && !hasError() && !isEmpty());

  const rowKey = (row: Row) => {
    const current = browse();
    if (row[1] === 0) return `g:${current?.group(row[2])?.key ?? row[2]}`;
    const first = current?.item(row[2]);
    return `r:${first?.id ?? row[2]}`;
  };

  return (
    <View
      class="flex-1"
      onLayout={(e) => {
        wallHeight.set(e.bounds.size.height);
        const width = e.bounds.size.width;
        if (width <= 0) return;
        if (!browse()) {
          const next = createBrowse({ ...props.query, width });
          browse.set(next);
          props.onBrowse?.(next);
          void next.loadMore();
        } else browse()!.resize(width);
      }}
    >
      <If when={hasError()}>
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => browse()?.reload()} />}>
          {t("assets.all.load_error")}
        </Alert>
      </If>
      <If when={isEmpty()}>
        <If when={isLumi() && props.empty?.part} else={<Empty title={props.empty?.title ?? t("assets.all.emptyTitle")} description={props.empty?.description ?? t("assets.all.emptyDescription")} />}>
          <EmptyState part={props.empty!.part} title={props.empty!.title} sentence={props.empty!.description} />
        </If>
      </If>
      <If when={showList()}>
        <List
          each={browse()!.rows()}
          testID="assets-wall"
          accessibilityLabel={t("assets.all.title")}
          class="flex-1"
          estimatedItemSize={browse()!.timeline.targetHeight() + 2}
          keyExtractor={rowKey}
          // Two viewports ahead: the next page is there before the end shows.
          loadMoreThreshold={2}
          onLoadMore={() => void browse()!.loadMore()}
          onPrefetch={({ first, last }) => prefetchRows(first, last)}
          scrollValue={scrollY}
          scrollEventThrottle={200}
          onScroll={moved}
          onScrollEnd={moved}
          onContentSizeChange={({ size }) => contentHeight.set(size.height)}
          ref={(node) => browse()!.setScroller((index) => node.scrollToIndex({ index, animated: true }))}
          onViewableItemsChange={({ viewableItems }) => {
            // The month the wall shows: the first viewable item's group.
            const first = viewableItems.reduce<number>((least, token) => Math.min(least, token.index), Number.POSITIVE_INFINITY);
            if (!Number.isFinite(first)) return;
            const current = browse()!;
            const row = current.timeline.at(first);
            const group = row[1] === 0 ? row[2] : current.groupOfTile(row[2]);
            const month = current.group(group)?.month ?? null;
            if (month !== current.activeMonth()) current.activeMonth.set(month);
          }}
          // One height whether or not a page is loading: the content never
          // grows and shrinks under the scroll as pages come in.
          footer={() => (
            <View class="h-14 flex-row items-center gap-2">
              <If when={Boolean(browse()?.state().loading || browse()?.state().loadingMore)}>
                <Spinner label={t("assets.justifiedGallery.loading_more")} />
                <Text accessibilityElementsHidden class="text-xs text-fg-muted">
                  {t("assets.justifiedGallery.loading_more")}
                </Text>
              </If>
            </View>
          )}
        >
          {(row, index) => <WallRow browse={browse()!} row={row} index={index} onOpen={open} onOpenStack={props.onOpenStack ? (tile) => props.onOpenStack!(browse()!, tile) : undefined} />}
        </List>
      </If>
      <If when={Boolean(scrolling() && browse()?.activeMonth())}>
        <View testID="scroll-date-hint" accessibilityElementsHidden class="absolute right-3 rounded-full border border-border bg-bg-raised px-2.5 py-0.5" style={{ top: 0, translate: [0, hintY()] }}>
          <Text class="text-xs font-medium text-fg">{formatMonth(browse()!.activeMonth()!, true)}</Text>
        </View>
      </If>
    </View>
  );
}
