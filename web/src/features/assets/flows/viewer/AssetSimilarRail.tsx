import { useMemo, type ReactNode } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { IconButton, Skeleton } from "@lumilio/ui";
import { assetUrls } from "@/lib/assets/assetUrls";
import type { Asset } from "@/lib/assets/types";
import { client } from "@/lib/http-commons/client";
import { useCapabilities } from "@/lib/capabilities/useCapabilities";
import { useI18n } from "@/lib/i18n";
import { getViewerTimeZone } from "../../model/assetGroups";
import {
  browseGroupsFromSearchResultsPage,
  flattenBrowseGroupsToAssets,
} from "../../model/browseItems";
import { classifySearchError, throwSearchError } from "../../model/visualSearch";

const PREVIEW_LIMIT = 12;

type AssetSimilarRailProps = {
  open: boolean;
  queryAssetId?: string;
  carouselAssets: Asset[];
  onNavigate: (assetId: string) => void;
  onClose: () => void;
};

export function AssetSimilarRail({
  open,
  queryAssetId,
  carouselAssets,
  onNavigate,
  onClose,
}: AssetSimilarRailProps) {
  const { t } = useI18n();
  const navigate = useNavigate();
  const { capabilities } = useCapabilities();
  const imageEmbed = capabilities?.ml.tasks.clipImageEmbed ?? { enabled: false, available: false };
  const viewerTimeZone = useMemo(() => getViewerTimeZone(), []);
  const query = useQuery({
    queryKey: ["post", "/api/v1/assets/search", { similar: queryAssetId, preview: true }],
    queryFn: async ({ signal }) => {
      const { data, error } = await client.POST("/api/v1/assets/search", {
        body: {
          similar_to_asset_id: queryAssetId,
          pagination: { limit: PREVIEW_LIMIT, offset: 0 },
          top_results_limit: PREVIEW_LIMIT,
          viewer_timezone: viewerTimeZone,
        },
        signal,
      });
      if (error) throwSearchError(error);
      return data;
    },
    enabled: open && Boolean(queryAssetId),
  });

  if (!open || !queryAssetId) return null;

  const hits = flattenBrowseGroupsToAssets(
    browseGroupsFromSearchResultsPage({ resultItems: query.data?.result_items }),
  );
  const errorKind = query.error ? classifySearchError(query.error) : null;
  const seeAllHref = `/assets?similar=${encodeURIComponent(queryAssetId)}`;
  const carouselIds = new Set(carouselAssets.map((asset) => asset.asset_id).filter(Boolean));

  const handleHitClick = (hitId: string) => {
    if (carouselIds.has(hitId)) {
      onNavigate(hitId);
      return;
    }
    onClose();
    void navigate(`/assets/${hitId}?similar=${encodeURIComponent(queryAssetId)}`);
  };

  const sentence = (text: string, settings = false) => (
    <p className="text-body text-on-media-muted">
      {text}
      {settings && (
        <>
          {" "}
          <Link
            to="/settings/processing"
            className="text-on-media underline underline-offset-2"
            onClick={onClose}
          >
            {t("assets.info.openProcessing", "Open Processing")}
          </Link>
        </>
      )}
    </p>
  );

  let body: ReactNode;
  if (query.isLoading) {
    body = (
      <div
        role="status"
        aria-label={t("assets.mediaViewer.similarLoading", "Looking for similar media…")}
        className="flex gap-2"
      >
        {[0, 1, 2, 3, 4, 5].map((item) => (
          <Skeleton key={item} className="size-14 shrink-0 rounded-sm bg-on-media-hover" />
        ))}
      </div>
    );
  } else if (!imageEmbed.enabled && errorKind === "unavailable") {
    body = sentence(
      t("assets.mediaViewer.similarDisabled", "Image Semantic Analysis is off."),
      true,
    );
  } else if (errorKind === "embedding_missing") {
    body = sentence(
      t(
        "assets.mediaViewer.similarMissingEmbedding",
        "This photo has no Image Semantic Analysis embedding yet.",
      ),
    );
  } else if (errorKind === "unavailable") {
    body = sentence(
      t(
        "assets.mediaViewer.similarUnavailable",
        "Image Semantic Analysis is currently unavailable.",
      ),
      true,
    );
  } else if (query.isError) {
    body = sentence(t("assets.mediaViewer.similarError", "Could not load similar media."));
  } else if (hits.length === 0) {
    body = sentence(t("assets.mediaViewer.similarEmpty", "Nothing similar enough"));
  } else {
    body = (
      <div className="flex gap-2 overflow-x-auto pb-1">
        {hits.map((asset) => {
          const hitId = asset.asset_id;
          if (!hitId) return null;
          return (
            <button
              key={hitId}
              type="button"
              className="size-14 shrink-0 cursor-pointer overflow-hidden rounded-sm bg-on-media-hover transition-transform duration-fast ease-enter active:scale-[0.97]"
              onClick={() => handleHitClick(hitId)}
              aria-label={asset.original_filename ?? hitId}
            >
              <img
                src={assetUrls.getThumbnailUrl(hitId, "small")}
                alt=""
                className="size-full object-cover"
                loading="lazy"
              />
            </button>
          );
        })}
      </div>
    );
  }

  return (
    <aside
      aria-label={t("assets.mediaViewer.similar", "Similar")}
      className="flex flex-col gap-2 border-t border-on-media-border bg-media-panel px-4 py-3 text-on-media"
    >
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-label text-on-media-muted">
          {t("assets.mediaViewer.similar", "Similar")}
        </h2>
        <div className="flex items-center gap-2">
          <Link
            to={seeAllHref}
            className="text-body text-on-media underline-offset-2 hover:underline"
            onClick={onClose}
          >
            {t("assets.mediaViewer.similarSeeAll", "See all")}
          </Link>
          <IconButton onMedia size="sm" label={t("common.close")} icon={<X />} onClick={onClose} />
        </div>
      </div>
      {body}
    </aside>
  );
}
