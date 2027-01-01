// web/'s PublicShareFlow: the share's title with its asset count, the
// owner's note and the expiry on a line each, Download when the owner allowed
// it, and the shared assets in justified rows of square-cornered tiles (the
// Assets wall's tile language, 2 px apart), then the product's mark at the
// foot. Everything goes through plain requests without a session: the token
// in the path is the recipient's only capability. A revoked, expired or
// unknown token answers 404, and the page says the link is no longer
// available. The viewer is web/'s PublicShareLightbox: a black Workbench
// with Close, Download and previous/next at the edges. Downloads follow the
// link's switches (shareDownloads): the originals when it includes them,
// else the web versions the Server made, never an original in their place.
import { computed, Image, keymap, signal, Text, Video, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Lightbox as MediaOverlay } from "lumilio-ui/overlays";
import { Button, Icon, IconButton, isLumi, lumiArt, partClass, Pressable, Skeleton } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import logo from "../../components/logo.png";
import { PageHeader, TablePage, WorkbenchPage } from "../../components/page";
import { CollectionState, EmptyState, TileList, type CollectionStatus, type LoadMoreProps } from "../../components/collection";
import { effectiveLanguage } from "../../lib/preferences";
import { localizeAPIProblem } from "../../lib/problem";
import { downloadFile, downloadLinks } from "../../lib/download";
import { toast, Toaster } from "../../lib/toast";
import { loadPublicAssets, loadPublicShare, shareUrls, type PublicAsset, type PublicShare } from "./api";
import { archiveVersion, shareDownloads, type ShareDownloads } from "./downloads";
import { formatMediaDuration, justifiedRows } from "./justifiedRows";

const PAGE = 60;
const GAP = 2;

/** The colour-fan mark and the product name, small, at the foot of the page (web/'s ShareFooter). */
function ShareFooter() {
  return (
    <View web={{ element: "footer" }} class="flex-row items-center gap-2 py-8">
      <If when={isLumi()} else={<Image src={logo} accessibilityElementsHidden class="size-4" style={{ objectFit: "contain" }} />}>
        <Image src={lumiArt("happy", 2)} accessibilityElementsHidden fadeDuration={0} style={{ width: 28, height: 28 }} />
      </If>
      <Text class="text-xs text-fg-subtle">{t("share.public.footer")}</Text>
    </View>
  );
}

function Lightbox(props: { token: string; assets: PublicAsset[]; start: number; downloads: ShareDownloads; close: () => void }) {
  const index = signal(props.start);
  const asset = () => props.assets[index()];
  const previous = () => index.set(Math.max(0, index() - 1));
  const next = () => index.set(Math.min(props.assets.length - 1, index() + 1));
  keymap.bind({ left: previous, right: next });
  // The Server alone knows the file's name, and Safari would take ours over it.
  const save = () => {
    const { asset_id } = asset();
    const url = shareUrls.media(props.token, asset_id, props.downloads === "web" ? "web-version" : "original");
    return downloadLinks([{ name: "", request: () => ({ url }) }]).catch((error) => toast(localizeAPIProblem(error, t("share.public.header.downloadError")), { tone: "danger" }));
  };
  // web/'s edges show on hover or keyboard focus, and always on a small screen.
  const edge = () => `absolute ${motion.opacity} ${windowSize().width < 640 ? "opacity-100" : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"}`;
  return (
    <MediaOverlay label={t("share.public.lightbox.label")} onClose={props.close}>
      <WorkbenchPage
        surround="black"
        bar={
          <View class="h-12 flex-row items-center justify-between px-2">
            <IconButton onMedia label={t("common.close")} icon={<Icon name="lucide/x" />} onPress={props.close} />
            <If when={props.downloads !== "none"}>
              <IconButton
                onMedia
                icon={<Icon name="lucide/download" />}
                label={props.downloads === "web" ? t("share.public.lightbox.downloadWebVersion") : t("share.public.lightbox.download")}
                onPress={() => void save()}
              />
            </If>
          </View>
        }
      >
        <View class="group relative h-full w-full items-center justify-center p-2">
          <If when={asset().type === "PHOTO"}>
            <Image src={shareUrls.thumbnail(props.token, asset().asset_id, "large")} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "contain" }} />
          </If>
          <If when={asset().type === "VIDEO"}>
            <Video controls paused={false} src={shareUrls.media(props.token, asset().asset_id, "web-video")} class="h-full w-full" />
          </If>
          <If when={asset().type === "AUDIO"}>
            <Video controls paused={false} src={shareUrls.media(props.token, asset().asset_id, "web-audio")} class="h-14 w-full max-w-md" />
          </If>
          <If when={index() > 0}>
            <View class={`${edge()} left-2`}>
              <IconButton onMedia size="lg" label={t("common.previous")} icon={<Icon name="lucide/chevron-left" />} onPress={previous} />
            </View>
          </If>
          <If when={index() + 1 < props.assets.length}>
            <View class={`${edge()} right-2`}>
              <IconButton onMedia size="lg" label={t("common.next")} icon={<Icon name="lucide/chevron-right" />} onPress={next} />
            </View>
          </If>
        </View>
      </WorkbenchPage>
    </MediaOverlay>
  );
}

/**
 * web/'s PublicShareGrid: justified rows that fill the width, a tile per
 * asset, a duration on video and audio. A row to a cell of a `TileList`; the
 * next page loads as the end nears.
 */
function PublicShareGrid(props: { token: string; assets: PublicAsset[]; onOpen: (index: number) => void; hasMore: boolean; moreStatus: LoadMoreProps["status"]; onLoadMore: () => void }) {
  const width = signal(0);
  const target = () => (width() < 640 ? 120 : width() < 1024 ? 170 : 220);
  const rows = computed(() => justifiedRows(props.assets, width(), target(), GAP));
  return (
    <View
      onLayout={(e) => {
        const next = Math.floor(e.bounds.size.width);
        if (next > 0 && next !== width()) width.set(next);
      }}
    >
      <TileList
        rows
        testID="share-grid"
        rowGap={GAP}
        itemHeight={target}
        each={rows()}
        keyOf={(row) => `${row[0]?.index}:${row.length}:${row[0]?.height}`}
        // The rows come from the width: none until it is known, and no page is asked for before.
        hasMore={rows().length > 0 && props.hasMore}
        moreStatus={props.moreStatus}
        onLoadMore={props.onLoadMore}
      >
        {(row) => (
          <View class="flex-row" style={{ gap: GAP }}>
            <Each of={row()} key={(tile) => `${tile.index}:${tile.width}`}>
              {(tile) => {
                const asset = () => props.assets[tile().index]!;
                const duration = () => (asset().type === "PHOTO" ? "" : formatMediaDuration(asset().duration));
                return (
                  <View class="relative shrink-0 overflow-hidden bg-bg-sunken" style={{ width: tile().width, height: tile().height }}>
                    <Pressable label={t("share.public.grid.open", { position: tile().index + 1 })} class="absolute inset-0 cursor-pointer" onPress={() => props.onOpen(tile().index)}>
                      <If
                        when={asset().type === "AUDIO"}
                        else={<Image src={shareUrls.thumbnail(props.token, asset().asset_id, "medium")} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "cover" }} />}
                      >
                        <View class="h-full w-full items-center justify-center text-fg-faint">
                          <Icon name="lucide/music" size={24} />
                        </View>
                      </If>
                      <If when={duration()}>
                        <View class="absolute bottom-1 right-1 flex-row items-center gap-1 bg-scrim px-1">
                          <If when={asset().type === "VIDEO"}>
                            <View class="text-on-media">
                              <Icon name="lucide/play" size={12} />
                            </View>
                          </If>
                          <Text class="tabular-nums text-xs text-on-media">{duration()}</Text>
                        </View>
                      </If>
                    </Pressable>
                  </View>
                );
              }}
            </Each>
          </View>
        )}
      </TileList>
    </View>
  );
}

const downloadLabel = (downloads: ShareDownloads) => (downloads === "web" ? t("share.public.header.downloadWebVersions") : t("share.public.header.downloadAll"));

interface ShareHeaderProps {
  share: PublicShare;
  count: number;
  downloading: boolean;
  onDownload: (downloads: Exclude<ShareDownloads, "none">) => void;
}

const expiryOf = (share: PublicShare) => (share.expires_at ? t("share.public.header.expires", { date: new Intl.DateTimeFormat(effectiveLanguage()).format(new Date(share.expires_at)) }) : "");

function ShareHeader(props: ShareHeaderProps) {
  return (
    <If when={isLumi()} else={<LightTableShareHeader {...props} />}>
      <LumiShareHeader {...props} />
    </If>
  );
}

function LightTableShareHeader(props: ShareHeaderProps) {
  const downloads = () => shareDownloads(props.share);
  return (
    <PageHeader
      named
      title={props.share.title}
      count={props.count}
      facts={
        props.share.description || props.share.expires_at ? (
          <View>
            <If when={props.share.description}>
              <Text class="text-sm text-fg-muted">{props.share.description!}</Text>
            </If>
            <If when={props.share.expires_at}>
              <Text class="text-sm text-fg-muted">{expiryOf(props.share)}</Text>
            </If>
          </View>
        ) : undefined
      }
      actions={
        downloads() !== "none" ? (
          <Button
            variant="primary"
            leadingIcon="lucide/download"
            pending={props.downloading}
            label={downloadLabel(downloads())}
            onPress={() => {
              const wanted = downloads();
              if (wanted !== "none") props.onDownload(wanted);
            }}
          />
        ) : undefined
      }
    />
  );
}

/** Lumi's header: the sharer's words and Download on one tile above the wall. */
function LumiShareHeader(props: ShareHeaderProps) {
  const downloads = () => shareDownloads(props.share);
  return (
    <View testID="share-tile" web={{ element: "header" }} class={`flex-row flex-wrap items-end gap-x-6 gap-y-4 rounded-lg px-6 py-5 ${partClass.assets.ground}`}>
      <View class="min-w-40 flex-1 gap-1">
        <View class="min-w-0 flex-row items-baseline gap-2">
          <Text role="header" accessibilityLevel={1} class={`text-2xl font-semibold ${partClass.assets.ink}`}>
            {props.share.title}
          </Text>
          <Text class={`shrink-0 tabular-nums text-sm ${partClass.assets.ink}`}>{props.count.toLocaleString()}</Text>
        </View>
        <If when={props.share.description}>
          <Text class={`text-sm ${partClass.assets.ink}`}>{props.share.description!}</Text>
        </If>
        <If when={props.share.expires_at}>
          <Text class={`text-sm ${partClass.assets.ink}`}>{expiryOf(props.share)}</Text>
        </If>
      </View>
      <If when={downloads() !== "none"}>
        <Button
          variant="onTile"
          size="lg"
          leadingIcon="lucide/download"
          pending={props.downloading}
          label={downloadLabel(downloads())}
          onPress={() => {
            const wanted = downloads();
            if (wanted !== "none") props.onDownload(wanted);
          }}
        />
      </If>
    </View>
  );
}

export function PublicSharePage(props: { token: string }) {
  const share = signal<PublicShare | null | undefined>(undefined);
  const assets = signal<PublicAsset[]>([]);
  const selected = signal<number | null>(null);
  const total = signal(0);
  const assetsFailed = signal(false);
  const moreFailed = signal(false);
  const loadingMore = signal(false);
  const loaded = signal(false);
  const downloading = signal(false);
  async function more() {
    const offset = assets().length;
    loadingMore.set(true);
    try {
      const page = await loadPublicAssets(props.token, offset, PAGE);
      assets.set([...assets(), ...page.items]);
      total.set(page.total);
      assetsFailed.set(false);
      moreFailed.set(false);
    } catch {
      if (offset === 0) assetsFailed.set(true);
      else moreFailed.set(true);
    } finally {
      loadingMore.set(false);
      loaded.set(true);
    }
  }
  void loadPublicShare(props.token).then(
    (value) => {
      share.set(value);
      if (value) void more();
    },
    () => share.set(null),
  );
  /** Download: the Server answers a POST with one archive of the share's originals, or of its web versions. */
  async function downloadAll(downloads: Exclude<ShareDownloads, "none">) {
    downloading.set(true);
    try {
      await downloadFile({ name: "lumilio-share.zip", request: () => ({ url: shareUrls.download(props.token), body: { version: archiveVersion(downloads) } }) });
    } catch (error) {
      toast(localizeAPIProblem(error, t("share.public.header.downloadError")), { tone: "danger" });
    } finally {
      downloading.set(false);
    }
  }

  const status = (): CollectionStatus => (assetsFailed() ? "error" : !loaded() ? "loading" : assets().length === 0 ? "empty" : "ready");
  return (
    <View class="flex-1 bg-bg">
      <If
        when={share() !== null}
        else={
          <View class="flex-1 px-6 py-16">
            <Text class="text-base font-semibold text-fg">{t("share.public.unavailable.title")}</Text>
            <ShareFooter />
          </View>
        }
      >
        <TablePage
          header={
            <If when={share()} else={<Skeleton width={224} height={32} />}>
              {(current) => <ShareHeader share={current()} count={current().asset_count ?? total()} downloading={downloading()} onDownload={(downloads) => void downloadAll(downloads)} />}
            </If>
          }
        >
          <CollectionState
            status={status()}
            loading={<Skeleton height={256} />}
            empty={<EmptyState title={t("share.public.grid.empty")} />}
            error={{ message: t("share.public.grid.error"), onRetry: () => void more() }}
          >
            <PublicShareGrid
              token={props.token}
              assets={assets()}
              onOpen={(index) => selected.set(index)}
              hasMore={assets().length < total()}
              moreStatus={loadingMore() ? "pending" : moreFailed() ? "error" : "idle"}
              onLoadMore={() => void more()}
            />
          </CollectionState>
          <ShareFooter />
        </TablePage>
        <If when={selected() !== null && share()}>
          <Lightbox token={props.token} assets={assets()} start={selected()!} downloads={share() ? shareDownloads(share()!) : "none"} close={() => selected.set(null)} />
        </If>
      </If>
      {/* The public page is outside the Shell, which mounts the app's toaster. */}
      <Toaster />
    </View>
  );
}
