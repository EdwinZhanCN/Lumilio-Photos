import { assetUrls } from "@/lib/assets/assetUrls";
import type { Asset } from "@/lib/assets/types";

/** A photograph from a widget's asset set, square-cornered and as the person made it. */
export function WidgetAssetThumbnail({ asset, className }: { asset: Asset; className: string }) {
  return (
    <img
      src={assetUrls.getThumbnailUrl(asset.asset_id!, "small")}
      alt=""
      loading="lazy"
      className={className}
    />
  );
}
