// The viewer (web/'s AssetViewer on nsh, S2): a solid black surround over the
// whole window, one 48 px bar (close, then the date with the position beneath
// it), and the loaded photos as a horizontal paging List of zoomable pages.
// ←/→ page, Esc closes; at fit, a swipe down dismisses and a sideways swipe
// pages (a zoomable page keeps touch pans from the List, S2). The open photo
// comes from the settled scroll offset, and its neighbours are prefetched
// after it settles, never during render (S2).
import { cleanup, computed, Image, keymap, List, Scroll, signal, Text, untracked, Video, View, type ListRef, type VideoRef } from "nsh";
import { Menu } from "lumilio-ui/overlays";
import { toast } from "../../../lib/toast";
import { download } from "../../../platform/download";
import { setLike } from "./assetEdits";
import { InfoPanel } from "./InfoPanel";
import { SimilarRail } from "./SimilarRail";
import { AlbumPickDialog, RetryProcessingDialog, TrashDialog } from "./ViewerMoreDialogs";
import { ShareDialog } from "../../share";
import { openExternal } from "../../../platform/download";
import { t } from "nsh/i18n";
import { AgentPanel, askAbout, viewerHostsPanel } from "../../agent";
import { IconButton, Icon } from "lumilio-ui";
import { FullScreen } from "lumilio-ui/overlays";
import { assetUrls, refreshMediaToken } from "../../../lib/assets";
import { effectiveLanguage } from "../../../lib/preferences";
import type { Browse } from "../browse";
import { getBrowseItemAsset } from "../model/browseItems";
import { isVideo } from "../model/mediaTypes";
import { formatCaptureStamp } from "./formatCapture";

const BAR = 48;
const numbers = new Intl.NumberFormat();

/** Viewer keys, bound while the viewer is mounted (removed with it). */
function Keys(props: { bindings: Record<string, () => void> }) {
  keymap.bind(Object.fromEntries(Object.entries(props.bindings).map(([key, run]) => [key, () => run()])));
  return null;
}

function Page(props: { browse: Browse; tile: number; width: number; height: number; active: boolean; onZoom: (zoom: number) => void; startMs?: number }) {
  let video: VideoRef | null = null;
  const asset = () => {
    const item = props.browse.item(props.tile);
    return item ? getBrowseItemAsset(item) : undefined;
  };
  // Fit the picture to the stage, keeping its shape (3:2 when unknown).
  const fit = () => {
    const ratio = (asset()?.width || 3) / (asset()?.height || 2);
    const width = Math.min(props.width, props.height * ratio);
    return { width, height: width / ratio };
  };
  return (
    <View style={{ width: props.width, height: props.height }}>
      {asset() && isVideo(asset()!) ? (
        <View class="flex-1 items-center justify-center">
          {props.active ? (
            // The player is a region named as web/'s player names it; a
            // semantic match starts it at the matched moment.
            <View role="region" accessibilityLabel={t("assets.mediaViewer.videoPlayer", { name: asset()!.original_filename ?? "" })}>
              <Video
                ref={(node: VideoRef | null) => (video = node)}
                src={assetUrls.webVideo(asset()!.asset_id)}
                poster={assetUrls.thumbnail(asset()!.asset_id, "large")}
                controls
                accessibilityLabel={asset()!.original_filename}
                style={fit()}
                onLoad={() => {
                  const start = untracked(() => props.startMs);
                  if (start && start > 0) video?.seek(start / 1000);
                }}
              />
            </View>
          ) : (
            <Image src={assetUrls.thumbnail(asset()!.asset_id, "large")} accessibilityLabel={asset()!.original_filename} style={{ ...fit(), objectFit: "contain" }} />
          )}
        </View>
      ) : asset() ? (
        <Scroll
          testID={`viewer-page-${props.tile}`}
          centerContent
          minimumZoomScale={1}
          maximumZoomScale={8}
          onScroll={(e) => props.active && props.onZoom(e.zoomScale)}
          style={{ width: props.width, height: props.height }}
        >
          <Image
            src={assetUrls.thumbnail(asset()!.asset_id, "large")}
            accessibilityLabel={asset()!.original_filename}
            style={{ ...fit(), objectFit: "contain" }}
          />
        </Scroll>
      ) : null}
    </View>
  );
}

/**
 * Opens on `tile` of the loaded wall. `onShow` reports the photo shown (the
 * page keeps it in the URL); `onClose` closes the viewer.
 */
export function AssetViewer(props: {
  browse: Browse;
  tile: number;
  onShow: (tile: number) => void;
  onClose: () => void;
  onEdit?: (assetId: string) => void;
  /** A semantic match's time in the video (web/'s t_ms): the player starts there. */
  startMs?: number;
  /** One stack's members (web/'s `stack`): a filmstrip of them under the photo. */
  stack?: boolean;
  /** web/'s Similar: opens a hit (with the similar query kept), or the similar wall. */
  onSimilar?: (queryId: string, hitId?: string) => void;
}) {
  const index = signal(props.tile);
  // While open, this modal shows the Agent panel (outside it would be inert).
  viewerHostsPanel.set(true);
  cleanup(() => viewerHostsPanel.set(false));
  const zoom = signal(1);
  const stage = signal({ width: 0, height: 0 });
  const prefetched = new Set<number>();
  let list: ListRef | undefined;
  const count = () => props.browse.rows() && props.browse.loadedCount;
  const tiles = computed(() => Array.from({ length: count() }, (_, i) => i));

  function prefetch(i: number) {
    for (const n of [i - 1, i + 1]) {
      const item = props.browse.item(n);
      if (!item || prefetched.has(n)) continue;
      prefetched.add(n);
      void Image.prefetch(assetUrls.thumbnail(getBrowseItemAsset(item).asset_id, "large")).catch(() => prefetched.delete(n));
    }
    // Near the end of what is loaded, load the next page of the wall.
    if (i >= props.browse.loadedCount - 3) void props.browse.loadMore();
  }
  function settle(i: number) {
    if (i === index()) return;
    index.set(i);
    zoom.set(1);
    props.onShow(i);
    prefetch(i);
  }
  function go(i: number) {
    const next = Math.max(0, Math.min(props.browse.loadedCount - 1, i));
    list?.scrollToIndex({ index: next, animated: true });
    settle(next);
  }
  setTimeout(() => prefetch(index()), 0);

  const asset = () => {
    const item = props.browse.item(index());
    return item ? getBrowseItemAsset(item) : undefined;
  };
  const title = () =>
    asset() ? formatCaptureStamp(asset()!.taken_time ?? asset()!.upload_time, asset()!.capture_offset_minutes, effectiveLanguage(), "short") : "";
  const total = () => props.browse.state().total;
  const showInfo = signal(false);
  const showSimilar = signal(false);
  const moreDialog = signal<"share" | "album" | "retry" | null>(null);
  const confirmDelete = signal(false);
  // Liked, shown at once and reverted when the Server refuses (web/'s optimistic like).
  const likedOverride = signal<{ tile: number; liked: boolean } | null>(null);
  const liked = () => (likedOverride()?.tile === index() ? likedOverride()!.liked : Boolean(asset()?.liked));
  async function toggleLike() {
    const current = asset();
    if (!current) return;
    const tile = index();
    const next = !liked();
    likedOverride.set({ tile, liked: next });
    try {
      await setLike(current.asset_id, next);
      props.browse.patch(tile, { ...current, liked: next });
    } catch {
      likedOverride.set(null);
      toast(t("bulk.updateError"), { tone: "danger" });
    }
  }

  return (
    <FullScreen label={asset()?.original_filename ?? t("assets.mediaThumbnail.asset_alt_text")} onClose={props.onClose}>
      <View role="region" accessibilityLabel={t("assets.viewer.label")} class="flex-1">
      <Keys bindings={{ left: () => go(index() - 1), right: () => go(index() + 1) }} />
      <View class="h-12 flex-row items-center gap-1 px-3">
        <View class="text-on-media">
          <IconButton label={t("common.close")} icon={<Icon name="lucide/x" />} onPress={props.onClose} />
        </View>
        <View class="ml-1 min-w-0 flex-1">
          <Text class="line-clamp-1 text-sm font-medium text-on-media">{title()}</Text>
          {typeof total() === "number" ? (
            <Text class="text-xs text-on-media-muted">
              {t("assets.viewer.position", { index: numbers.format(index() + 1), total: numbers.format(total()!) })}
            </Text>
          ) : null}
        </View>
        <View class="flex-row items-center gap-1 text-on-media">
          <IconButton
            label={t("assets.mediaViewer.toggleLike")}
            icon={<Icon name="lucide/heart" />}
            pressed={liked()}
            disabled={!asset()}
            onPress={() => void toggleLike()}
          />
          <Menu
            trigger={<IconButton label={t("assets.viewer.download")} icon={<Icon name="lucide/download" />} disabled={!asset()} onPress={() => undefined} />}
            items={[{ id: "original", label: t("exportModal.downloadOriginal") }]}
            onSelect={() => {
              const current = asset();
              if (current) void download(assetUrls.original(current.asset_id), current.original_filename);
            }}
          />
          <Menu
            trigger={<IconButton label={t("assets.assetsPageHeader.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!asset()} onPress={() => undefined} />}
            items={[
              { id: "share", label: t("exportModal.share") },
              { id: "album", label: t("exportModal.addToAlbum") },
              { id: "original", label: t("exportModal.viewOriginal") },
              { id: "retry", label: t("exportModal.retryProcessing") },
              { id: "trash", label: t("delete.confirm"), destructive: true },
            ]}
            onSelect={(id) => {
              const current = asset();
              if (!current) return;
              if (id === "trash") confirmDelete.set(true);
              else if (id === "original") void refreshMediaToken().then(() => openExternal(assetUrls.original(current.asset_id)));
              else moreDialog.set(id as "share" | "album" | "retry");
            }}
          />
          {props.onEdit ? (
            <IconButton label={t("common.edit")} icon={<Icon name="lucide/pencil" />} disabled={!asset()} onPress={() => props.onEdit!(asset()!.asset_id)} />
          ) : null}
          <IconButton
            label={t("lumilio.viewer.ask")}
            icon={<Icon name="lucide/sparkles" />}
            disabled={!asset()}
            onPress={() => askAbout({ type: "viewing", label: t("lumilio.context.viewing"), asset_ids: [asset()!.asset_id] })}
          />
          {props.onSimilar ? (
            <IconButton label={t("assets.mediaViewer.similar")} icon={<Icon name="lucide/images" />} pressed={showSimilar()} disabled={!asset()} onPress={() => showSimilar.set(!showSimilar())} />
          ) : null}
          <IconButton
            label={t("assets.mediaViewer.toggleInfo")}
            icon={<Icon name="lucide/info" />}
            pressed={showInfo()}
            onPress={() => showInfo.set(!showInfo())}
          />
        </View>
      </View>
      <View class="flex-1 flex-row">
      <View
        testID="viewer"
        class="flex-1"
        onLayout={(e) => stage.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
        onPanEnd={(e) => {
          if (zoom() > 1.01) return;
          const { x, y } = e.translation;
          if (y > 120 && Math.abs(x) < 80) props.onClose();
          else if (Math.abs(x) > 80 && Math.abs(y) < 60) go(index() + (x < 0 ? 1 : -1));
        }}
      >
        {stage().width > 0 ? (
          <List
            ref={(node) => {
              list = node;
            }}
            horizontal
            pagingEnabled
            each={tiles()}
            initialScrollIndex={index()}
            estimatedItemSize={stage().width}
            keyExtractor={(i) => String(i)}
            style={{ width: stage().width, height: stage().height }}
            onScrollEnd={({ offset }) => settle(Math.round(offset.x / stage().width))}
          >
            {(tile) => (
              <Page
                browse={props.browse}
                tile={tile()}
                width={stage().width}
                height={stage().height}
                active={tile() === index()}
                onZoom={(value) => zoom.set(value)}
                startMs={tile() === props.tile ? props.startMs : undefined}
              />
            )}
          </List>
        ) : null}
        {/* web/'s previous and next at the edges (shown on hover there). */}
        {index() > 0 ? (
          <View class="absolute left-3 top-1/2 text-on-media">
            <IconButton label={t("common.previous")} icon={<Icon name="lucide/chevron-left" />} onPress={() => go(index() - 1)} />
          </View>
        ) : null}
        {index() < props.browse.loadedCount - 1 ? (
          <View class="absolute right-3 top-1/2 text-on-media">
            <IconButton label={t("common.next")} icon={<Icon name="lucide/chevron-right" />} onPress={() => go(index() + 1)} />
          </View>
        ) : null}
        {/* Keyed by the asset: another photo asks again. */}
        {showSimilar() && asset() && props.onSimilar
          ? [asset()!.asset_id].map((id) => (
              <View class="absolute bottom-0 left-0 right-0">
                <SimilarRail assetId={id} onOpen={(hit) => props.onSimilar!(id, hit)} onSeeAll={() => props.onSimilar!(id)} onClose={() => showSimilar.set(false)} />
              </View>
            ))
          : null}
      </View>
      {showInfo() && asset() ? (
        // web/'s 360 px SidePanel: it pushes the picture, which refits.
        <Scroll class="w-90 border-l border-on-media-border bg-media-panel">
          <InfoPanel asset={asset()!} onChange={(next) => props.browse.patch(index(), next)} />
        </Scroll>
      ) : null}
      {/* The Agent panel docks beside the photo, inside this modal. */}
      <AgentPanel inViewer />
      </View>
      {/* web/'s ViewerFilmstrip: the stack's members, the shown one current;
          under the photo, outside its pan gestures. */}
        {props.stack ? (
          <View web={{ element: "nav" }} accessibilityLabel={t("assets.viewer.filmstrip")} class="flex-row justify-center gap-1.5 border-t border-on-media-border bg-media-panel px-4 py-2">
            {Array.from({ length: props.browse.loadedCount }, (_, i) => getBrowseItemAsset(props.browse.item(i)!)).map((member, i) => (
              <View
                role="button"
                accessibilityLabel={member.original_filename ?? member.asset_id}
                accessibilityState={{ selected: i === index() }}
                onPress={() => go(i)}
                class={`size-12 overflow-hidden rounded-sm ${i === index() ? "border-2 border-accent" : "opacity-70"}`}
              >
                <Image src={assetUrls.thumbnail(member.asset_id, "small")} accessibilityElementsHidden class="size-12" style={{ objectFit: "cover" }} />
              </View>
            ))}
          </View>
        ) : null}

      {moreDialog() === "share" && asset() ? <ShareDialog source={{ kind: "asset_snapshot", assetIds: [asset()!.asset_id] }} onClose={() => moreDialog.set(null)} /> : null}
      {moreDialog() === "album" && asset() ? <AlbumPickDialog assetId={asset()!.asset_id} onClose={() => moreDialog.set(null)} /> : null}
      {moreDialog() === "retry" && asset() ? <RetryProcessingDialog assetId={asset()!.asset_id} type={asset()!.type ?? ""} onClose={() => moreDialog.set(null)} /> : null}
      {confirmDelete() && asset() ? (
        <TrashDialog
          assetId={asset()!.asset_id}
          filename={asset()!.original_filename || t("delete.thisAsset")}
          onClose={() => confirmDelete.set(false)}
          onTrashed={() => {
            confirmDelete.set(false);
            props.onClose();
            void props.browse.reload();
          }}
        />
      ) : null}
      </View>
    </FullScreen>
  );
}
