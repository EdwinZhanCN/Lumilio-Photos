import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Music, Play } from "lucide-react";
import { useI18n } from "@/lib/i18n.tsx";
import { shareUrls } from "../../model/shareUrls";
import { formatMediaDuration, justifiedRows } from "../../model/justifiedRows";
import type { components } from "@/lib/http-commons/schema.d.ts";

type PublicAssetDTO = components["schemas"]["dto.PublicAssetDTO"];

export interface PublicShareGridProps {
  token: string;
  assets: PublicAssetDTO[];
  onOpen: (assetId: string) => void;
}

const GAP = 2;

/**
 * Justified rows of square-cornered tiles with 2 px gaps, the Assets wall's
 * tile language. It does not reuse the Assets gallery: that is built on the
 * authenticated Asset type, selection, and the layout worker, none of which a
 * public share has.
 */
export function PublicShareGrid({ token, assets, onOpen }: PublicShareGridProps): ReactNode {
  const { t } = useI18n();
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);

  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    setWidth(Math.floor(element.clientWidth));
    const observer = new ResizeObserver(([entry]) => {
      setWidth(Math.floor(entry.contentRect.width));
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, []);

  const rows = useMemo(
    () => justifiedRows(assets, width, width < 640 ? 120 : width < 1024 ? 170 : 220, GAP),
    [assets, width],
  );

  return (
    <div ref={ref} role="list" className="flex flex-col" style={{ gap: GAP }}>
      {rows.map((row) => (
        <div key={row[0].index} role="presentation" className="flex" style={{ gap: GAP }}>
          {row.map((tile) => {
            const asset = assets[tile.index];
            const id = asset.asset_id;
            if (!id) return null;
            const video = asset.type === "VIDEO";
            const audio = asset.type === "AUDIO";
            const duration = video || audio ? formatMediaDuration(asset.duration) : "";
            return (
              <div
                key={id}
                role="listitem"
                className="relative shrink-0 overflow-hidden bg-bg-sunken"
                style={{ width: tile.width, height: tile.height }}
              >
                <button
                  type="button"
                  className="absolute inset-0 cursor-pointer outline-offset-[-2px]"
                  aria-label={t("share.public.grid.open", {
                    position: tile.index + 1,
                    defaultValue: "Open asset {{position}}",
                  })}
                  onClick={() => onOpen(id)}
                >
                  {audio ? (
                    <span className="flex h-full w-full items-center justify-center text-fg-faint">
                      <Music className="size-6" aria-hidden />
                    </span>
                  ) : (
                    <img
                      src={shareUrls.getThumbnailUrl(token, id, "medium")}
                      loading="lazy"
                      alt=""
                      className="h-full w-full object-cover"
                    />
                  )}
                  {duration ? (
                    <span className="absolute right-1 bottom-1 inline-flex items-center gap-1 bg-scrim px-1 text-caption tabular-nums text-on-media">
                      {video ? <Play className="size-3 fill-current" aria-hidden /> : null}
                      {duration}
                    </span>
                  ) : null}
                </button>
              </div>
            );
          })}
        </div>
      ))}
    </div>
  );
}

export default PublicShareGrid;
