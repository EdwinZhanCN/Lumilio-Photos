// web/'s PublicShareFlow, first slice: the share's title (h1), its note and
// expiry, Download when the owner allowed it, and the shared assets as
// thumbnails. Everything goes through plain requests without a session: the
// token in the path is the recipient's only capability. A revoked, expired or
// unknown token answers 404, and the page says the link is no longer
// available. Not yet here: the lightbox.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Heading, Spinner } from "lumilio-ui";
import { effectiveLanguage } from "../../lib/preferences";
import { download } from "../../platform/download";
import { formatDateTime } from "../repositories/storage/time";
import { loadPublicAssets, loadPublicShare, shareUrls, type PublicAsset, type PublicShare } from "./api";

const PAGE = 60;

export function PublicSharePage(props: { token: string }) {
  const share = signal<PublicShare | null | undefined>(undefined);
  const assets = signal<PublicAsset[]>([]);
  const total = signal(0);
  const assetsFailed = signal(false);
  const loadingMore = signal(false);
  async function more() {
    loadingMore.set(true);
    try {
      const page = await loadPublicAssets(props.token, assets().length, PAGE);
      assets.set([...assets(), ...page.items]);
      total.set(page.total);
      assetsFailed.set(false);
    } catch {
      assetsFailed.set(true);
    } finally {
      loadingMore.set(false);
    }
  }
  void loadPublicShare(props.token).then(
    (value) => {
      share.set(value);
      if (value) void more();
    },
    () => share.set(null),
  );

  return (
    <View class="flex-1 gap-6 bg-bg px-6 py-10">
      {share() === undefined ? (
        <Spinner label={t("common.loading")} />
      ) : share() === null ? (
        <Text class="text-lg font-semibold text-fg">{t("share.public.unavailable.title")}</Text>
      ) : (
        <View class="gap-6">
          <View class="flex-row items-start gap-4">
            <View class="min-w-0 flex-1 gap-1">
              <Heading level={1}>{share()!.title}</Heading>
              {share()!.description ? <Text class="text-sm text-fg-muted">{share()!.description!}</Text> : null}
              <Text class="text-xs text-fg-subtle">{t("share.public.header.expires", { date: formatDateTime(share()!.expires_at, effectiveLanguage()) })}</Text>
            </View>
            {share()!.allow_download ? (
              <Button size="sm" leadingIcon="lucide/download" label={t("share.public.header.downloadAll")} onPress={() => void download(shareUrls.download(props.token), "lumilio-share.zip")} />
            ) : null}
          </View>
          {assetsFailed() ? (
            <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void more()} />}>{t("share.public.grid.error")}</Alert>
          ) : assets().length === 0 && !loadingMore() ? (
            <Text class="text-sm text-fg-muted">{t("share.public.grid.empty")}</Text>
          ) : (
            <View class="flex-row flex-wrap gap-2">
              {assets().map((asset, index) => (
                <View accessibilityLabel={t("share.public.grid.open", { position: index + 1 })} class="size-40 overflow-hidden rounded-md bg-bg-sunken">
                  <Image src={shareUrls.thumbnail(props.token, asset.asset_id)} accessibilityElementsHidden class="size-40" style={{ objectFit: "cover" }} />
                </View>
              ))}
            </View>
          )}
          {assets().length < total() && !assetsFailed() ? (
            <Button variant="ghost" size="sm" label={t("collectionState.loadMore")} disabled={loadingMore()} onPress={() => void more()} />
          ) : null}
        </View>
      )}
      <Text class="text-xs text-fg-subtle">{t("share.public.footer")}</Text>
    </View>
  );
}
