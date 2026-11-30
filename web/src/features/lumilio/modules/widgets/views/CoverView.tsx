import { Skeleton } from "@lumilio/ui";
import { SpecStrip } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { dateRangeLabel, fmt, typeCount } from "../format";
import type { ViewBodyProps } from "../types";
import { useWidgetAssetsPreview } from "../useWidgetAssets";
import { WidgetAssetThumbnail } from "../WidgetAssetThumbnail";

/** Cover: one representative photograph of the set, with its facts in a spec
 * strip beneath it, never over it. */
export function CoverView({ data, source }: ViewBodyProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const { assets, isLoading } = useWidgetAssetsPreview(source, 1);
  const cover = assets[0];

  const facets = data.facets;
  const videoCount = typeCount(facets?.types, "video");

  return (
    <div className="flex h-full flex-col gap-2">
      <div className="min-h-0 flex-1 bg-bg-sunken">
        {isLoading ? (
          <Skeleton className="h-full w-full rounded-none" />
        ) : cover ? (
          <WidgetAssetThumbnail asset={cover} className="h-full w-full object-cover" />
        ) : null}
      </div>
      <SpecStrip
        className="shrink-0"
        items={[
          {
            label: t("lumilio.widgets.fact.dates", "Dates"),
            value: dateRangeLabel(facets?.date_range) || null,
          },
          { label: t("lumilio.widgets.fact.place", "Place"), value: facets?.top_places?.[0]?.name },
          {
            label: t("lumilio.widgets.fact.liked", "Liked"),
            value: fmt(facets?.liked_count ?? 0, locale),
          },
          { label: t("lumilio.widgets.fact.videos", "Videos"), value: fmt(videoCount, locale) },
        ]}
      />
    </div>
  );
}
