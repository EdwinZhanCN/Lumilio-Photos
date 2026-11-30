import { Skeleton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { fmt } from "../format";
import type { ViewBodyProps } from "../types";
import { useWidgetAssetsPreview } from "../useWidgetAssets";
import { WidgetAssetThumbnail } from "../WidgetAssetThumbnail";

const CELLS = 9;

/** Mosaic: a 3 by 3 grid of the set's photographs, square, 2 px apart. What the
 * grid does not show is said as a count beneath it. */
export function MosaicView({ data, source }: ViewBodyProps) {
  const { t, i18n } = useI18n();
  const locale = i18n.language;
  const { assets, isLoading } = useWidgetAssetsPreview(source, CELLS);

  const tiles = assets.slice(0, CELLS);
  const extra = Math.max(0, data.count - tiles.length);

  return (
    <div className="flex h-full flex-col gap-1">
      <div className="grid min-h-0 flex-1 grid-cols-3 grid-rows-3 gap-0.5">
        {isLoading
          ? Array.from({ length: CELLS }).map((_, i) => (
              <Skeleton key={i} className="rounded-none" />
            ))
          : Array.from({ length: CELLS }).map((_, i) => {
              const asset = tiles[i];
              return (
                <div key={asset?.asset_id ?? `empty-${i}`} className="relative bg-bg-sunken">
                  {asset && (
                    <WidgetAssetThumbnail
                      asset={asset}
                      className="absolute inset-0 h-full w-full object-cover"
                    />
                  )}
                </div>
              );
            })}
      </div>
      {extra > 0 && (
        <p className="shrink-0 text-caption text-fg-subtle tabular-nums">
          {t("lumilio.widgets.mosaic.more", "{{value}} more", { value: fmt(extra, locale) })}
        </p>
      )}
    </div>
  );
}
