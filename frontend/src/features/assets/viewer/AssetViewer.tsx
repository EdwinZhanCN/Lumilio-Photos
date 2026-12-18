// The viewer (web/'s AssetViewer on nsh, S2): a solid black surround over the
// whole window, one 48 px bar (close, then the date with the position beneath
// it), and the loaded photos as a horizontal paging List of zoomable pages.
// The pager behaves as nsh's Carousel does, which cannot hold a library (every
// slide of a Carousel is a live view): a finger, the wheel and the touchpad
// page natively, one page per fling, with no scroll bar; ←/→ (Home/End: the
// first and last loaded), the edge buttons and the URL scroll there, animated
// unless motion is reduced; a rest of a scroll that a newer one replaced moves
// nothing; and a resize (the info panel, the window) makes the pager again at
// the page shown, every page at the new width.
// At fit, a swipe down dismisses. Esc closes. The open photo comes from the
// settled scroll offset, and its neighbours are prefetched after it settles,
// never during render (S2). A stack's members are few: they page in a
// lumilio-ui MediaCarousel, its thumbnails under the photo.
import { SidePanel, WorkbenchPage } from "../../../components/page";
import { cleanup, computed, createAnimatedValue, Easing, effect, Image, keymap, linkedSignal, List, reduceMotion, Scroll, signal, platform, Text, untracked, Video, View, windowSize, type ListRef, type VideoRef } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { MediaCarousel, MediaCarouselSlide, MediaCarouselThumbnail, MediaCarouselThumbnails, MediaCarouselTrack } from "lumilio-ui/carousel";
import { Menu, Sheet } from "lumilio-ui/overlays";
import { toast } from "../../../lib/toast";
import { download, downloadAuthenticated } from "../../../platform/download";
import { setLike } from "./assetEdits";
import { InfoPanel } from "./InfoPanel";
import { SimilarRail } from "./SimilarRail";
import { AlbumPickDialog, RetryProcessingDialog, TrashDialog } from "./ViewerMoreDialogs";
import { ShareDialog } from "../../share";
import { openExternal } from "../../../platform/download";
import { t } from "nsh/i18n";
import { contribute } from "../../../lib/agent/contextStore";
import { AgentPanel, askAbout, resizingPanel, viewerHostsPanel } from "../../agent";
import { IconButton, Icon } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Lightbox } from "lumilio-ui/overlays";
import { HERO_MOTION, hero, heroKey, moveHero } from "../hero";
import { assetUrls, refreshMediaToken, type Asset } from "../../../lib/assets";
import { effectiveLanguage, holdDarkScheme } from "../../../lib/preferences";
import type { Browse } from "../browse";
import { getBrowseItemAsset } from "../model/browseItems";
import { isPhoto, isVideo } from "../model/mediaTypes";
import { ExportDialog } from "../../../components/photoExport";
import { defaultPhotoExportSettings, exportBaseName, exportDimensions, photoExportFilename, PHOTO_EXPORT_FORMATS, type PhotoExportSettings } from "../../../lib/photoExport/model";
import { formatCaptureStamp } from "./formatCapture";

const numbers = new Intl.NumberFormat();

/** Viewer keys, bound while the viewer is mounted (removed with it). A held
 * arrow repeats, as a Carousel's does; a focused control's own binding of the
 * key (the stack's Carousel, an input's caret) wins over these. */
function Keys(props: { bindings: Record<string, () => void> }) {
  keymap.bind(Object.fromEntries(Object.entries(props.bindings).map(([key, run]) => [key, () => run()])), { repeat: true });
  return null;
}

function Page(props: { browse: Browse; tile: number; width: number; height: number; active: boolean; closing?: boolean; onZoom: (zoom: number) => void; startMs?: number }) {
  let video: VideoRef | null = null;
  const asset = () => {
    const item = props.browse.item(props.tile);
    return item ? getBrowseItemAsset(item) : undefined;
  };
  // Fit the picture to the stage, keeping its true aspect ratio via objectFit: "contain".
  // web/'s stage keeps a 24 px margin of black around the fitted photo.
  const INSET = 24;
  const fit = () => {
    const w = asset()?.width;
    const h = asset()?.height;
    const boxW = Math.max(1, props.width - INSET * 2);
    const boxH = Math.max(1, props.height - INSET * 2);
    if (!w || !h) return { width: boxW, height: boxH };
    const ratio = w / h;
    // Contained in the stage, never larger than the original (web/'s max size).
    const width = Math.min(boxW, boxH * ratio, w);
    return { width, height: width / ratio };
  };
  const isVid = computed(() => Boolean(asset() && isVideo(asset()!)));
  const isImg = computed(() => Boolean(asset() && !isVideo(asset()!)));
  // "Into an asset and back" (hero.ts): the picture carries the shared key
  // while the element is here; its unkeyed copy hides while the element is
  // this asset's anywhere, so the moving picture is the only one shown.
  const keyed = computed(() => isImg() && hero()?.id === asset()?.asset_id && hero()!.at === "viewer");
  const held = computed(() => hero()?.id === asset()?.asset_id);
  return (
    <View
      style={{ width: props.width, height: props.height }}
      onLayout={() => {
        // Laid out on the tile the element waits at: take it from the wall.
        const current = hero();
        if (props.active && !props.closing && isImg() && current?.at === "wall" && current.id === asset()?.asset_id) moveHero({ id: current.id, at: "viewer" });
      }}
    >
      <If when={isVid()}>
        <View class="flex-1 items-center justify-center">
          <If
            when={props.active}
            else={
              <Image src={assetUrls.thumbnail(asset()!.asset_id, "large")} accessibilityLabel={asset()!.original_filename} style={{ ...fit(), objectFit: "contain" }} />
            }
          >
            {/* The player is a region named as web/'s player names it; a
                semantic match starts it at the matched moment. */}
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
          </If>
        </View>
      </If>
      <If when={isImg()}>
        <Scroll
          testID={`viewer-page-${props.tile}`}
          centerContent
          minimumZoomScale={1}
          maximumZoomScale={8}
          scrollbar={false}
          onScroll={(e) => props.active && props.onZoom(e.zoomScale)}
          style={{ width: props.width, height: props.height }}
        >
          <View class="items-center justify-center" style={{ width: props.width, height: props.height }}>
            <If
              when={keyed()}
              else={
                <Image
                  src={assetUrls.thumbnail(asset()!.asset_id, "large")}
                  placeholder={assetUrls.thumbnail(asset()!.asset_id, "small")}
                  accessibilityLabel={asset()!.original_filename}
                  style={{ ...fit(), objectFit: "contain", opacity: held() ? 0 : 1 }}
                />
              }
            >
              <Image
                src={assetUrls.thumbnail(asset()!.asset_id, "large")}
                placeholder={assetUrls.thumbnail(asset()!.asset_id, "small")}
                testID="viewer-hero"
                sharedElement={heroKey(asset()!.asset_id)}
                sharedTransition={HERO_MOTION}
                accessibilityLabel={asset()!.original_filename}
                style={{ ...fit(), objectFit: "contain" }}
              />
            </If>
          </View>
        </Scroll>
      </If>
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
  /** On its way out: it fades, takes no input, and the wall under it is usable (Lightbox). */
  closing?: boolean;
  /** The exit fade ended: the page may unmount it. */
  onExited?: () => void;
  /** Goes to an app path (the info panel's Open Processing). */
  navigate?: (path: string) => void;
}) {
  // The photo shown: the one the URL names (browser back and forward move an
  // open viewer), or the one paged to since. A closing viewer's URL names
  // none: it keeps the last.
  let named = untracked(() => props.tile);
  const index = linkedSignal(() => {
    if (props.tile >= 0) named = props.tile;
    return named;
  });
  // While open, this modal shows the Agent panel (outside it would be inert).
  untracked(() => viewerHostsPanel.set(true));
  cleanup(() => {
    viewerHostsPanel.set(false);
    hero.set(null);
  });
  // The zoom the page shown reports (a page paged away from, or made again
  // on a resize, is back at fit).
  const zoomed = signal({ tile: -1, zoom: 1, build: 0 });
  const zoom = () => (zoomed().tile === index() && zoomed().build === build ? zoomed().zoom : 1);
  const stage = signal({ width: 0, height: 0 });
  const stageReady = computed(() => stage().width > 0 && stage().height > 0);
  /** The stage's width alone: the pager is made again when it changes, not its height. */
  const stageWidth = computed(() => stage().width);
  const prefetched = new Set<number>();
  let list: ListRef | undefined;
  const count = () => props.browse.rows() && props.browse.loadedCount;
  const tiles = computed(() => Array.from({ length: count() }, (_, i) => i));

  /** Warms a page's picture once (nsh 0.10 `List.onPrefetch` names the pages about to come in). */
  function prefetchTile(n: number) {
    const item = props.browse.item(n);
    if (!item || prefetched.has(n)) return;
    prefetched.add(n);
    void Image.prefetch(assetUrls.thumbnail(getBrowseItemAsset(item).asset_id, "large")).catch(() => prefetched.delete(n));
  }
  function prefetch(i: number) {
    for (const n of [i - 1, i + 1]) prefetchTile(n);
    // Near the end of what is loaded, load the next page of the wall.
    if (i >= props.browse.loadedCount - 3) void props.browse.loadMore();
  }
  function settle(i: number) {
    if (i === index()) return;
    index.set(i);
    // Paged away from the photo the wall opened: the element stays put.
    if (hero()) hero.set(null);
    props.onShow(i);
    prefetch(i);
  }
  /** Closes; on the photo the wall opened, the picture shrinks back into its tile. */
  function close() {
    const current = hero();
    if (current?.at === "viewer" && current.id === asset()?.asset_id) moveHero({ id: current.id, at: "wall" });
    props.onClose();
  }
  // nsh Carousel's rule for scrolls the viewer sends: the page it is on its
  // way to, and the offsets of those it replaced before they arrived (←
  // then → at once), whose rests change nothing. Any other rest (the
  // user's, or the one in flight arriving) ends the wait.
  let inFlight: number | null = null;
  const superseded: number[] = [];
  const near = (a: number, b: number) => Math.abs(a - b) <= 1;
  /** Which List the pager is (made again on a resize). */
  let build = 0;
  /** The page the pager rests on, or was last sent to. */
  let placed = untracked(index);
  // The pager follows the photo shown, as a Carousel follows its index: a
  // key, an edge button or the URL scrolls there (a stack's MediaCarousel
  // does it natively).
  effect(() => {
    const shown = index();
    untracked(() => {
      if (props.stack || !list || shown === placed) return;
      placed = shown;
      const offset = shown * stage().width;
      if (inFlight !== null && !near(inFlight, offset)) superseded.push(inFlight);
      inFlight = offset;
      list.scrollToOffset({ offset, animated: !reduceMotion() });
    });
  });
  function go(i: number) {
    settle(Math.max(0, Math.min(props.browse.loadedCount - 1, i)));
  }
  /** The pager came to rest at `offset`. */
  function rested(offset: number) {
    if (!(inFlight !== null && near(inFlight, offset)) && superseded.some((at) => near(at, offset))) return;
    inFlight = null;
    superseded.length = 0;
    const width = stage().width;
    const page = Math.max(0, Math.min(props.browse.loadedCount - 1, Math.round(offset / width)));
    // A rest between pages (a platform that did not snap it) lands on the nearest.
    if (!near(offset, page * width)) list?.scrollToOffset({ offset: page * width, animated: !reduceMotion() });
    placed = page;
    settle(page);
  }
  setTimeout(() => prefetch(index()), 0);

  const asset = () => {
    const item = props.browse.item(index());
    return item ? getBrowseItemAsset(item) : undefined;
  };
  contribute("carousel-viewing", () => {
    const id = !props.closing && asset()?.asset_id;
    return id ? { type: "viewing", assetIds: [id], label: t("lumilio.context.viewing") } : null;
  });
  const title = () =>
    asset() ? formatCaptureStamp(asset()!.taken_time ?? asset()!.upload_time, asset()!.capture_offset_minutes, effectiveLanguage(), "short") : "";
  const total = () => props.browse.state().total;
  /** web/'s NARROW_QUERY (max-width: 639px): the bar keeps fewer tools and the info is a drawer. */
  const narrow = () => windowSize().width < 640;
  /** web/'s pointer-coarse:hidden, as near as nsh tells: not on a phone. */
  const pointerEdges = () => !narrow() && platform.os !== "ios" && platform.os !== "android";
  const showInfo = signal(false);
  const showSimilar = signal(false);
  // web/'s AssetExportDialog: the Server encodes the original (no Studio edits).
  const exporting = signal<{ asset: Asset; settings: PhotoExportSettings } | null>(null);
  const openExport = (current: Asset) => exporting.set({ asset: current, settings: defaultPhotoExportSettings(current.original_filename) });
  async function exportOriginal() {
    const job = exporting();
    if (!job) return;
    const { asset: current, settings } = job;
    await refreshMediaToken();
    // Equal bounds give a long edge whatever the EXIF orientation (web/'s exportPhoto).
    const size = exportDimensions(current.width ?? 0, current.height ?? 0, settings.sizeMode);
    const maxSize =
      settings.sizeMode.kind === "original" ? undefined : size ? Math.max(size.width, size.height) : settings.sizeMode.kind === "longEdge" ? settings.sizeMode.longEdge : undefined;
    const url = assetUrls.export(current.asset_id, {
      format: settings.format,
      quality: Math.round(settings.quality * 100),
      maxWidth: maxSize,
      maxHeight: maxSize,
      filename: exportBaseName(settings.filename),
    });
    await downloadAuthenticated(url, {}, photoExportFilename(settings));
    toast(t("photoExport.completed"));
  }
  // web/'s ThemeScope "dark": the viewer and what it opens (menus, popovers,
  // dialogs, the info map) are dark whatever the theme. The app's appearance
  // is held dark from the end of the viewer's fade in, when it covers the
  // app, to the start of its fade out, so the page under it never changes
  // while it shows through.
  let releaseDark: (() => void) | null = null;
  const holdDark = () => {
    if (!releaseDark && !untracked(() => props.closing)) releaseDark = holdDarkScheme();
  };
  const letDarkGo = () => {
    releaseDark?.();
    releaseDark = null;
  };
  effect(() => {
    if (props.closing) untracked(letDarkGo);
  });
  cleanup(letDarkGo);
  const moreDialog = signal<"share" | "album" | "retry" | null>(null);
  const confirmDelete = signal(false);
  // Liked, shown at once and reverted when the Server refuses (web/'s optimistic like).
  const likedOverride = signal<{ tile: number; liked: boolean } | null>(null);
  const liked = () => (likedOverride()?.tile === index() ? likedOverride()!.liked : Boolean(asset()?.liked));
  // web/'s like: the heart fills and pops once; unliking only empties it.
  const heartScale = createAnimatedValue(1);
  async function toggleLike() {
    const current = asset();
    if (!current) return;
    const tile = index();
    const next = !liked();
    if (next && !reduceMotion()) void heartScale.keyframes([1, 1.3, 1], { duration: 240, easing: Easing.bezier(0.2, 0, 0, 1) });
    likedOverride.set({ tile, liked: next });
    try {
      await setLike(current.asset_id, next);
      props.browse.patch(tile, { ...current, liked: next });
    } catch {
      likedOverride.set(null);
      toast(t("bulk.updateError"), { tone: "danger" });
    }
  }

  const stackMembers = computed(() =>
    props.stack
      ? Array.from({ length: count() }, (_, i) => ({ index: i, asset: getBrowseItemAsset(props.browse.item(i)!) }))
      : [],
  );

  /** A stack's MediaCarousel around the page (its track and thumbnails are
   * parts of it); the library's pager needs none. */
  const Frame = (frame: { children?: JSX.Element }) =>
    props.stack ? (
      <MediaCarousel label={t("assets.viewer.label")} index={index()} onChange={settle}>
        {frame.children}
      </MediaCarousel>
    ) : (
      frame.children
    );

  return (
    <Lightbox label={asset()?.original_filename ?? t("assets.mediaThumbnail.asset_alt_text")} onClose={close} closing={props.closing} onEntered={holdDark} onExited={props.onExited}>
      {/* A stack's carousel is the viewer's region itself. */}
      <View role={props.stack ? undefined : "region"} accessibilityLabel={props.stack ? undefined : t("assets.viewer.label")} class="flex-1">
        <If when={!props.closing && !resizingPanel()}>
          <Keys bindings={{ left: () => go(index() - 1), right: () => go(index() + 1), home: () => go(0), end: () => go(props.browse.loadedCount - 1) }} />
        </If>
        <Frame>
        <WorkbenchPage
          surround="black"
          bare={props.closing}
          bar={
            <View class="h-12 flex-row items-center gap-1 px-3">
              <IconButton onMedia label={t("common.close")} icon={<Icon name="lucide/x" />} onPress={close} />
              <View class="ml-1 min-w-0 flex-1">
                <Text class="line-clamp-1 text-sm font-medium text-on-media">{title()}</Text>
                <If when={typeof total() === "number"}>
                  <Text class="text-xs text-on-media-muted">
                    {t("assets.viewer.position", { index: numbers.format(index() + 1), total: numbers.format(total()!) })}
                  </Text>
                </If>
              </View>
              {/* web/'s AssetViewerActions: Ask, favourite, share, edit, download,
                  info, more. Narrow (web/'s max-width 639) keeps favourite,
                  download, info and more; share and edit move into more. */}
              <View class="flex-row items-center gap-1">
                <If when={!narrow()}>
                  <IconButton onMedia label={t("lumilio.viewer.ask")} icon={<Icon name="ai" />} disabled={!asset()} onPress={askAbout} />
                </If>
                <IconButton
                  onMedia
                  label={t("assets.mediaViewer.toggleLike")}
                  icon={
                    <View style={{ scale: heartScale }}>
                      <Icon name="lucide/heart" filled={liked()} />
                    </View>
                  }
                  pressed={liked()}
                  disabled={!asset()}
                  onPress={() => void toggleLike()}
                />
                <If when={!narrow()}>
                  <IconButton onMedia label={t("exportModal.share")} icon={<Icon name="lucide/share-2" />} disabled={!asset()} onPress={() => moreDialog.set("share")} />
                  <If when={props.onEdit}>
                    <IconButton onMedia label={t("common.edit")} icon={<Icon name="lucide/pencil" />} disabled={!asset() || !isPhoto(asset()!)} onPress={() => props.onEdit!(asset()!.asset_id)} />
                  </If>
                </If>
                <Menu
                  align="end"
                  trigger={<IconButton onMedia label={t("assets.viewer.download")} icon={<Icon name="lucide/download" />} disabled={!asset()} onPress={() => undefined} />}
                  items={[
                    { id: "original", label: t("exportModal.downloadOriginal"), icon: "lucide/cloud-download" },
                    ...(asset() && isPhoto(asset()!) ? [{ id: "export", label: t("photoExport.title"), icon: "lucide/image-down" as const }] : []),
                  ]}
                  onSelect={(id) => {
                    const current = asset();
                    if (!current) return;
                    if (id === "export") openExport(current);
                    else void refreshMediaToken().then(() => download(assetUrls.original(current.asset_id), current.original_filename));
                  }}
                />
                <IconButton
                  onMedia
                  label={t("assets.mediaViewer.toggleInfo")}
                  icon={<Icon name="lucide/info" />}
                  pressed={showInfo()}
                  onPress={() => showInfo.set(!showInfo())}
                />
                <Menu
                  align="end"
                  trigger={<IconButton onMedia label={t("assets.assetsPageHeader.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!asset()} onPress={() => undefined} />}
                  items={[
                    ...(narrow()
                      ? [
                          { id: "share", label: t("exportModal.share"), icon: "lucide/share-2" as const },
                          ...(props.onEdit ? [{ id: "edit", label: t("common.edit"), icon: "lucide/pencil" as const, disabled: !asset() || !isPhoto(asset()!) }] : []),
                        ]
                      : []),
                    { id: "album", label: t("exportModal.addToAlbum"), icon: "lucide/book-plus" },
                    ...(props.onSimilar ? [{ id: "similar", label: t("assets.mediaViewer.similar"), icon: "lucide/images" as const }] : []),
                    { id: "original", label: t("exportModal.viewOriginal"), icon: "lucide/square-arrow-out-up-right" },
                    { id: "retry", label: t("exportModal.retryProcessing"), icon: "lucide/refresh-cw" },
                    { id: "trash", label: t("delete.confirm"), icon: "lucide/trash-2", destructive: true, separatorBefore: true },
                  ]}
                  onSelect={(id) => {
                    const current = asset();
                    if (!current) return;
                    if (id === "trash") confirmDelete.set(true);
                    else if (id === "similar") showSimilar.set(true);
                    else if (id === "edit") props.onEdit?.(current.asset_id);
                    else if (id === "original") void refreshMediaToken().then(() => openExternal(assetUrls.original(current.asset_id)));
                    else moreDialog.set(id as "share" | "album" | "retry");
                  }}
                />
              </View>
            </View>
          }
          panel={
            <>
              <If when={Boolean(showInfo() && asset() && !narrow())}>
                {/* web/'s 360 px SidePanel, titled Info with its close: it pushes the picture, which refits. */}
                <SidePanel onMedia width={360} title={t("assets.viewer.info")} onClose={() => showInfo.set(false)}>
                  <InfoPanel asset={asset()!} navigate={props.navigate} onChange={(next) => props.browse.patch(index(), next)} />
                </SidePanel>
              </If>
            </>
          }
          footer={
            <>
            {/* web/'s ViewerFilmstrip: the stack's members, the shown one framed
                by the carousel's indicator; under the photo, outside its pan gestures. */}
            <If when={props.stack}>
              <MediaCarouselThumbnails label={t("assets.viewer.filmstrip")} index={index()}>
                <Each of={stackMembers()} key={(entry) => entry.asset.asset_id}>
                  {(entry) => (
                    <MediaCarouselThumbnail
                      index={entry().index}
                      label={entry().asset.original_filename ?? entry().asset.asset_id}
                      src={assetUrls.thumbnail(entry().asset.asset_id, "small")}
                    />
                  )}
                </Each>
              </MediaCarouselThumbnails>
            </If>
            </>
          }
        >
            {/* On its way out the viewer shows a picture and nothing that takes
                touches (the pager and zoom would hold them over the wall); none
                when the picture already moved back into its tile (hero.ts). */}
            <If
              when={!props.closing}
              else={
                <View class="flex-1 items-center justify-center" style={{ pointerEvents: "none" }}>
                  <If when={asset() && hero()?.id !== asset()!.asset_id && !isVideo(asset()!)}>
                    <Image src={assetUrls.thumbnail(asset()!.asset_id, "large")} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "contain" }} />
                  </If>
                </View>
              }
            >
              <View
                testID="viewer"
                class="flex-1"
                onLayout={(e) => stage.set({ width: e.bounds.size.width, height: e.bounds.size.height })}
                onPanEnd={(e) => {
                  // A sideways swipe is the pager's own (native paging).
                  if (zoom() > 1.01) return;
                  const { x, y } = e.translation;
                  if (y > 120 && Math.abs(x) < 80) close();
                }}
              >
                <If when={stageReady() && props.stack}>
                  <MediaCarouselTrack width={stage().width} height={stage().height}>
                    <Each of={tiles()}>
                      {(tile) => (
                        <MediaCarouselSlide
                          label={t("assets.viewer.position", { index: numbers.format(tile() + 1), total: numbers.format(count()) })}
                          width={stage().width}
                          height={stage().height}
                        >
                          <Page
                            browse={props.browse}
                            tile={tile()}
                            width={stage().width}
                            height={stage().height}
                            active={tile() === index()}
                            closing={props.closing}
                            onZoom={(value) => zoomed.set({ tile: tile(), zoom: value, build })}
                          />
                        </MediaCarouselSlide>
                      )}
                    </Each>
                  </MediaCarouselTrack>
                </If>
                <If when={stageReady() && !props.stack}>
                  {(() => {
                    // Made again when the stage's width changes (the info
                    // panel, the window), at the photo shown. A List keeps
                    // the size it measured for each page off screen: after a
                    // resize the pages would be of two widths, the photo's
                    // offset would point at another page, and paging would
                    // snap between pages (the browser keeps its offset).
                    const width = stageWidth();
                    untracked(() => {
                      build++;
                      inFlight = null;
                      superseded.length = 0;
                      placed = index();
                    });
                    const made = build;
                    return (
                      <List
                        ref={(node) => {
                          list = node;
                        }}
                        horizontal
                        pagingEnabled
                        disableIntervalMomentum
                        scrollbar={false}
                        each={tiles()}
                        initialScrollIndex={untracked(index)}
                        estimatedItemSize={width}
                        keyExtractor={(i) => {
                          const item = props.browse.item(i);
                          return item ? getBrowseItemAsset(item).asset_id : `tile-${i}`;
                        }}
                        style={{ width, height: stage().height }}
                        onScrollDragStart={() => {
                          inFlight = null;
                          superseded.length = 0;
                        }}
                        onScrollEnd={({ offset }) => rested(offset.x)}
                        onPrefetch={({ first, last }) => {
                          for (let n = first; n <= last; n++) prefetchTile(n);
                        }}
                      >
                        {(tile) => (
                          <Page
                            browse={props.browse}
                            tile={tile()}
                            width={width}
                            height={stage().height}
                            active={tile() === index()}
                            closing={props.closing}
                            onZoom={(value) => zoomed.set({ tile: tile(), zoom: value, build: made })}
                            startMs={tile() === props.tile ? props.startMs : undefined}
                          />
                        )}
                      </List>
                    );
                  })()}
                </If>
                {/* web/'s previous and next: an 80 px zone at each edge shows its
                    large button over a scrim while the pointer is in it or the
                    focus is on it; none on a phone, where the swipe pages. */}
                <If when={index() > 0 && pointerEdges()}>
                  <View class={`absolute inset-y-0 left-0 w-20 justify-center pl-3 opacity-0 ${motion.opacity} hover:opacity-100 focus-within:opacity-100`}>
                    <View class="self-start rounded-md bg-scrim">
                      <IconButton onMedia size="lg" label={t("common.previous")} icon={<Icon name="lucide/chevron-left" />} onPress={() => go(index() - 1)} />
                    </View>
                  </View>
                </If>
                <If when={index() < props.browse.loadedCount - 1 && pointerEdges()}>
                  <View class={`absolute inset-y-0 right-0 w-20 items-end justify-center pr-3 opacity-0 ${motion.opacity} hover:opacity-100 focus-within:opacity-100`}>
                    <View class="rounded-md bg-scrim">
                      <IconButton onMedia size="lg" label={t("common.next")} icon={<Icon name="lucide/chevron-right" />} onPress={() => go(index() + 1)} />
                    </View>
                  </View>
                </If>
                {/* Keyed by the asset: another photo asks again. */}
                {showSimilar() && asset() && props.onSimilar
                  ? [asset()!.asset_id].map((id) => (
                      <View class="absolute bottom-0 left-0 right-0">
                        <SimilarRail assetId={id} onOpen={(hit) => props.onSimilar!(id, hit)} onSeeAll={() => props.onSimilar!(id)} onClose={() => showSimilar.set(false)} />
                      </View>
                    ))
                  : null}
              </View>
            </If>
        </WorkbenchPage>
        </Frame>
        <AgentPanel inViewer />
        {/* web/'s narrow info: a drawer from the bottom over the picture. */}
        <Sheet
          side="bottom"
          widthClass="w-full"
          open={Boolean(showInfo() && asset() && narrow())}
          title={t("assets.viewer.info")}
          closeLabel={t("common.close")}
          onClose={() => showInfo.set(false)}
        >
          <Scroll style={{ maxHeight: Math.round(windowSize().height * 0.75) }}>
            <If when={asset()}>
              <InfoPanel asset={asset()!} navigate={props.navigate} onChange={(next) => props.browse.patch(index(), next)} />
            </If>
          </Scroll>
        </Sheet>

        <If when={moreDialog() === "share" && asset()}>
          <ShareDialog source={{ kind: "asset_snapshot", assetIds: [asset()!.asset_id] }} onClose={() => moreDialog.set(null)} />
        </If>
        <If when={moreDialog() === "album" && asset()}>
          <AlbumPickDialog assetId={asset()!.asset_id} onClose={() => moreDialog.set(null)} />
        </If>
        <If when={moreDialog() === "retry" && asset()}>
          <RetryProcessingDialog assetId={asset()!.asset_id} type={asset()!.type ?? ""} onClose={() => moreDialog.set(null)} />
        </If>
        <If when={Boolean(confirmDelete() && asset())}>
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
        </If>
        <If when={exporting()}>
          {(job) => (
            <ExportDialog
              open
              description={t("photoExport.assetSource")}
              note={() => t("photoExport.serverMetadata")}
              formats={[...PHOTO_EXPORT_FORMATS]}
              settings={() => exporting()?.settings ?? job().settings}
              onChange={(settings) => exporting.set({ asset: job().asset, settings })}
              width={job().asset.width ?? 0}
              height={job().asset.height ?? 0}
              onExport={exportOriginal}
              onClose={() => exporting.set(null)}
            />
          )}
        </If>
      </View>
    </Lightbox>
  );
}
