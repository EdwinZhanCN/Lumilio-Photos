import { useEffect, useRef } from "react";
import { assetUrls } from "@/lib/assets/assetUrls";
import type { Asset } from "@/lib/assets/types";
import { useI18n } from "@/lib/i18n";

interface ViewerFilmstripProps {
  assets: Asset[];
  activeAssetId?: string;
  onSelect: (index: number) => void;
}

/** The members of a stack as a strip docked under the picture. Shown for stacks only. */
export function ViewerFilmstrip({ assets, activeAssetId, onSelect }: ViewerFilmstripProps) {
  const { t } = useI18n();
  const activeRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    activeRef.current?.scrollIntoView?.({ inline: "center", block: "nearest" });
  }, [activeAssetId]);
  return (
    <nav
      aria-label={t("assets.viewer.filmstrip", "Stack")}
      className="flex gap-1 overflow-x-auto border-t border-on-media-border bg-media-panel px-4 py-2"
    >
      {assets.map((asset, index) => {
        const active = asset.asset_id === activeAssetId;
        return (
          <button
            key={asset.asset_id}
            ref={active ? activeRef : undefined}
            type="button"
            aria-current={active ? "true" : undefined}
            aria-label={asset.original_filename ?? asset.asset_id}
            onClick={() => onSelect(index)}
            className={[
              "size-14 shrink-0 cursor-pointer overflow-hidden rounded-sm bg-on-media-hover",
              "transition-[opacity,transform] duration-fast ease-enter active:scale-[0.97]",
              active ? "opacity-100 ring-2 ring-accent" : "opacity-70 hover:opacity-100",
            ].join(" ")}
          >
            {asset.asset_id ? (
              <img
                src={assetUrls.getThumbnailUrl(asset.asset_id, "small")}
                alt=""
                className="size-full object-cover"
                loading="lazy"
              />
            ) : null}
          </button>
        );
      })}
    </nav>
  );
}
