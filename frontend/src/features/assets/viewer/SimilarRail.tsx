// web/'s AssetSimilarRail: under the photo, up to eight visually similar
// photos (the search by this asset), each opening in the viewer with the
// similar query kept; See all opens the similar wall. Loading, empty and
// failed read as sentences; a semantics-off Server answers with an error and
// reads as failed here.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Icon, IconButton } from "lumilio-ui";
import { assetUrls, refreshMediaToken } from "../../../lib/assets";
import { api } from "../../../lib/session";

const PREVIEW_LIMIT = 8;
type Hit = { asset_id: string; original_filename?: string };

export function SimilarRail(props: { assetId: string; onOpen: (hitId: string) => void; onSeeAll: () => void; onClose: () => void }) {
  const hits = signal<Hit[] | null>(null);
  const failed = signal(false);
  void (async () => {
    await refreshMediaToken();
    const { data } = await api
      .POST("/api/v1/assets/search", { body: { pagination: { limit: PREVIEW_LIMIT, offset: 0 }, top_results_limit: PREVIEW_LIMIT, similar_to_asset_id: props.assetId } as never })
      .catch(() => ({ data: undefined }));
    if (!data) return failed.set(true);
    // web/'s rail reads the page's result_items (best matches are not asked for).
    const items = ((data as { result_items?: { media_item?: { primary_asset?: Hit } }[] }).result_items ?? []).map((item) => item.media_item?.primary_asset).filter((hit): hit is Hit => Boolean(hit?.asset_id) && hit!.asset_id !== props.assetId);
    hits.set(items.slice(0, PREVIEW_LIMIT));
  })();
  return (
    <View web={{ element: "aside" }} accessibilityLabel={t("assets.mediaViewer.similar")} class="gap-2 border-t border-on-media-border bg-media-panel px-4 py-3">
      <View class="flex-row items-center gap-3">
        <Text class="flex-1 text-xs font-medium text-on-media-muted">{t("assets.mediaViewer.similar")}</Text>
        <View role="link" accessibilityLabel={t("assets.mediaViewer.similarSeeAll")} onPress={props.onSeeAll}>
          <Text class="text-xs text-on-media">{t("assets.mediaViewer.similarSeeAll")}</Text>
        </View>
        <IconButton size="sm" label={t("common.close")} icon={<Icon name="lucide/x" />} onPress={props.onClose} />
      </View>
      {failed() ? (
        <Text class="text-sm text-on-media-muted">{t("assets.mediaViewer.similarError")}</Text>
      ) : hits() === null ? (
        <Text class="text-sm text-on-media-muted">{t("assets.mediaViewer.similarLoading")}</Text>
      ) : hits()!.length === 0 ? (
        <Text class="text-sm text-on-media-muted">{t("assets.mediaViewer.similarEmpty")}</Text>
      ) : (
        <View class="flex-row gap-2">
          {hits()!.map((hit) => (
            <View role="button" accessibilityLabel={hit.original_filename ?? hit.asset_id} onPress={() => props.onOpen(hit.asset_id)} class="size-14 overflow-hidden rounded-sm">
              <Image src={assetUrls.thumbnail(hit.asset_id, "small")} accessibilityElementsHidden class="size-14" style={{ objectFit: "cover" }} />
            </View>
          ))}
        </View>
      )}
    </View>
  );
}
