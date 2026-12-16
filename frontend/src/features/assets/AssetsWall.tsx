// The Assets wall (web/'s JustifiedGallery on nsh, D12): a List over the Rust
// timeline's rows, group headers with their counts, justified tiles at a
// 220 px target with 2 px gaps and square corners. A tile is a neutral field
// until its thumbnail is ready; a thumbnail that fails stays a neutral tile
// with a warning mark. Selecting insets the tile and gives it an accent ring.
import { effect, Image, List, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Empty, Icon, Spinner } from "lumilio-ui";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import type { BrowseItem } from "./types";
import { effectiveLanguage } from "../../lib/preferences";
import { createBrowse, type Browse, type BrowseQuery, type Row } from "./browse";
import { libraryVersion } from "../upload/process";
import { formatAssetGroupLabel } from "./model/assetGroups";
import { getBrowseItemAsset } from "./model/browseItems";
import { formatDuration, getAssetAriaLabel, isVideo } from "./model/mediaTypes";
import { formatMonth } from "./TimeJumpControl";

function Tile(props: { browse: Browse; tile: number; width: number; height: number; onOpen: (tile: number) => void; onOpenStack?: (tile: number) => void }) {
  const failed = signal(false);
  const item = () => props.browse.item(props.tile);
  const asset = () => (item() ? getBrowseItemAsset(item()!) : undefined);
  // Re-read on every selection change; the count signal is the version.
  const selected = () => props.browse.selection() >= 0 && props.browse.timeline.selected(props.tile);
  return (
    <View
      role="button"
      accessibilityLabel={asset() ? getAssetAriaLabel(asset()!) : t("assets.mediaThumbnail.asset_alt_text")}
      accessibilityState={{ selected: selected() }}
      testID={asset() ? `asset-${asset()!.asset_id}` : undefined}
      onPress={(e) =>
        e.modifiers.shift || e.modifiers.platform || e.modifiers.control || props.browse.selecting() || props.browse.selection() > 0
          ? props.browse.toggle(props.tile, e.modifiers.shift)
          : props.onOpen(props.tile)
      }
      class="overflow-hidden bg-bg-sunken"
      style={{ width: props.width, height: props.height }}
    >
      {asset() && !failed() ? (
        <Image
          src={assetUrls.thumbnail(asset()!.asset_id, "small")}
          accessibilityElementsHidden
          onError={() => failed.set(true)}
          class={selected() ? "m-1.5 flex-1" : "flex-1"}
          style={{ objectFit: "cover" }}
        />
      ) : null}
      {failed() ? (
        <View class="absolute inset-0 items-center justify-center text-warning">
          <Icon name="lucide/triangle-alert" />
        </View>
      ) : null}
      {asset() && isVideo(asset()!) && asset()!.duration ? (
        <View class="absolute bottom-1 right-1 rounded-sm bg-black/60 px-1">
          <Text class="text-xs text-white">{formatDuration(asset()!.duration)}</Text>
        </View>
      ) : null}
      {item()?.type === "stack" && !props.browse.selecting() ? (
        // web/'s StackedThumbnail count: its kind's icon and the members.
        (() => {
          const stack = item() as Extract<BrowseItem, { type: "stack" }>;
          const count = stack.members.length || stack.assets.length;
          const matched = stack.matchedMembers.length;
          const partial = matched > 0 && matched < count;
          const kind = stack.stackKind === "burst" ? t("assets.stackDetail.burstKind") : t("assets.stackDetail.manualKind");
          return (
            <View
              role={props.onOpenStack ? "button" : undefined}
              onPress={props.onOpenStack ? () => props.onOpenStack!(props.tile) : undefined}
              accessibilityLabel={
                partial ? t("assets.stackDetail.partialMatch", { kind, matched, total: count }) : tn("assets.stackDetail.openButton", count)
              }
              class="absolute bottom-1.5 right-1.5 h-6 flex-row items-center gap-1 rounded-sm bg-scrim px-1.5 text-on-media"
            >
              <Icon name={stack.stackKind === "burst" ? "lucide/gallery-horizontal-end" : "lucide/layers"} size={14} />
              <Text class="text-xs text-on-media">{partial ? t("assets.stackDetail.matchedOfTotal", { matched, total: count }) : String(count)}</Text>
            </View>
          );
        })()
      ) : null}
      {selected() ? <View class="absolute inset-0 rounded-sm border-2 border-accent" /> : null}
    </View>
  );
}

function GroupHeader(props: { browse: Browse; group: number; first: boolean }) {
  const group = () => props.browse.group(props.group);
  return (
    <View class={`flex-row items-baseline gap-2 pb-1.5 ${props.first ? "" : "pt-6"}`}>
      <Text role="header" accessibilityLevel={2} class="text-xs font-medium text-fg-subtle">
        {group() ? formatAssetGroupLabel(group()!.key, effectiveLanguage()) : ""}
      </Text>
      <Text class="text-xs text-fg-faint">{String(group()?.count ?? "")}</Text>
    </View>
  );
}

function WallRow(props: { browse: Browse; row: () => Row; index: () => number; onOpen: (tile: number) => void; onOpenStack?: (tile: number) => void }) {
  return (
    <View style={{ height: props.row()[0] }}>
      {props.row()[1] === 0 ? (
        <GroupHeader browse={props.browse} group={props.row()[2]} first={props.index() === 0} />
      ) : (
        <View class="flex-row gap-0.5">
          {props.row()
            .slice(3)
            .map((width, i) => (
              <Tile browse={props.browse} tile={props.row()[2] + i} width={width} height={props.row()[0] - 2} onOpen={props.onOpen} onOpenStack={props.onOpenStack} />
            ))}
        </View>
      )}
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
  /** The empty state; web/'s "No assets yet" by default. */
  empty?: { title: string; description: string };
}) {
  const browse = signal<Browse | null>(null);
  // web/'s ScrollDateHint: the month at the wall's right edge, only while
  // scrolling (gone 700 ms after the last move), placed by how far down.
  const wallHeight = signal(0);
  const scrolling = signal(false);
  const fraction = signal(0);
  let settleTimer: ReturnType<typeof setTimeout> | undefined;
  // Props are read where used: the body runs once (ARCHITECTURE).
  effect(() => {
    const query = props.query;
    browse()?.setQuery(query);
  });
  // New uploads materialized: the wall starts over to show them.
  let seenVersion = libraryVersion();
  effect(() => {
    const version = libraryVersion();
    if (version !== seenVersion) {
      seenVersion = version;
      // Untracked: the effect follows the version only, not the wall.
      void untracked(browse)?.reload();
    }
  });
  const open = (tile: number) => props.onOpen?.(browse()!, tile);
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
      {browse() ? (
        browse()!.state().error ? (
          <Alert tone="danger">{t("assets.all.load_error")}</Alert>
        ) : !browse()!.state().loading && browse()!.rows().length === 0 ? (
          <Empty title={props.empty?.title ?? t("assets.all.emptyTitle")} description={props.empty?.description ?? t("assets.all.emptyDescription")} />
        ) : (
          <List
            each={browse()!.rows()}
            testID="assets-wall"
            accessibilityLabel={t("assets.all.title")}
            class="flex-1"
            estimatedItemSize={222}
            keyExtractor={(_, index) => String(index)}
            onLoadMore={() => void browse()!.loadMore()}
            onScroll={(e) => {
              fraction.set(Math.min(1, Math.max(0, e.offset.y / Math.max(1, e.contentSize.height - wallHeight()))));
              scrolling.set(true);
              if (settleTimer !== undefined) clearTimeout(settleTimer);
              settleTimer = setTimeout(() => scrolling.set(false), 700);
            }}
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
            footer={() =>
              browse()!.state().loading || browse()!.state().loadingMore ? (
                <View class="flex-row items-center gap-2 py-4">
                  <Spinner label={t("assets.justifiedGallery.loading_more")} />
                  <Text accessibilityElementsHidden class="text-xs text-fg-muted">{t("assets.justifiedGallery.loading_more")}</Text>
                </View>
              ) : null
            }
          >
            {(row, index) => <WallRow browse={browse()!} row={row} index={index} onOpen={open} onOpenStack={props.onOpenStack ? (tile) => props.onOpenStack!(browse()!, tile) : undefined} />}
          </List>
        )
      ) : null}
      {scrolling() && browse()?.activeMonth() ? (
        <View
          testID="scroll-date-hint"
          accessibilityElementsHidden
          class="absolute right-3 rounded-full border border-border bg-bg-raised px-2.5 py-0.5"
          style={{ top: Math.min(Math.max(24, fraction() * wallHeight()), Math.max(24, wallHeight() - 24)) - 11 }}
        >
          <Text class="text-xs font-medium text-fg">{formatMonth(browse()!.activeMonth()!, true)}</Text>
        </View>
      ) : null}
    </View>
  );
}
