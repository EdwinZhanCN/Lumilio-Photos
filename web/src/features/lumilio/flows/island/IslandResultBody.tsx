import { useState } from "react";
import { Link } from "react-router-dom";
import { ArrowUpRight } from "lucide-react";
import { Button, Skeleton } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import type { WidgetBlock } from "../../model/chatTypes";
import { PinButton } from "../../modules/widgets/PinButton";
import { useWidgetAssetsPreview } from "../../modules/widgets/useWidgetAssets";
import { WidgetAssetThumbnail } from "../../modules/widgets/WidgetAssetThumbnail";

const PREVIEW_TILES = 4;

interface IslandResultBodyProps {
  block: WidgetBlock;
  threadId: string;
  onNavigate: () => void;
  onOpenPanel: () => void;
}

/**
 * Compact result preview rendered inside the top-bar island's trace card:
 * shows a four-tile strip of the set's assets, pins directly to Pinboard,
 * and offers a direct jump into the Assets wall once pinned.
 */
export function IslandResultBody({
  block,
  threadId,
  onNavigate,
  onOpenPanel,
}: IslandResultBodyProps) {
  const { t } = useI18n();
  const [pinnedId, setPinnedId] = useState<string | null>(null);
  const isMusic = block.widget === "music_tracks";
  const preview = useWidgetAssetsPreview(
    { kind: "ref", refId: block.refId, threadId },
    isMusic ? 0 : PREVIEW_TILES,
  );

  if (isMusic) {
    return (
      <div className="flex flex-col gap-2">
        <p className="text-body text-fg-muted">
          {block.title || t("lumilio.widgets.untitled", "Untitled")}
        </p>
        <div className="flex items-center justify-end">
          <Button size="sm" variant="outline" onClick={onOpenPanel}>
            {t("lumilio.island.openInPanel", "Open in panel")}
          </Button>
        </div>
      </div>
    );
  }

  const tiles = preview.assets.slice(0, PREVIEW_TILES);
  const extra = Math.max(0, block.count - tiles.length);

  return (
    <div className="flex flex-col gap-2.5">
      {preview.isLoading ? (
        <div className="grid grid-cols-4 gap-0.5">
          {Array.from({ length: PREVIEW_TILES }, (_, idx) => (
            <Skeleton key={idx} className="aspect-square rounded-none" />
          ))}
        </div>
      ) : tiles.length > 0 ? (
        <div className="grid grid-cols-4 gap-0.5">
          {tiles.map((asset) => (
            <div key={asset.asset_id} className="relative aspect-square bg-bg-sunken">
              <WidgetAssetThumbnail
                asset={asset}
                className="absolute inset-0 h-full w-full object-cover"
              />
            </div>
          ))}
        </div>
      ) : (
        <p className="text-caption text-fg-muted">
          {preview.isError
            ? t("lumilio.widgets.state.error", "Could not load this set.")
            : t("lumilio.widgets.state.empty", "No matching assets.")}
        </p>
      )}

      <div className="flex items-center justify-between gap-2">
        {extra > 0 ? (
          <span className="text-caption text-fg-subtle tabular-nums">
            {t("lumilio.widgets.mosaic.more", "{{value}} more", { value: extra })}
          </span>
        ) : (
          <span />
        )}
        <div className="flex items-center gap-1.5">
          {pinnedId ? (
            <Button
              size="sm"
              variant="outline"
              trailingIcon={<ArrowUpRight />}
              render={
                <Link
                  to={`/assets?pin=${pinnedId}`}
                  state={{
                    from: "/collections/pinboard",
                    fromLabel: t("shell.nav.pinboard", "Pinboard"),
                    label: block.title ?? undefined,
                  }}
                  onClick={onNavigate}
                />
              }
            >
              {t("lumilio.island.openAssets", "Open")}
            </Button>
          ) : null}
          <PinButton
            refId={block.refId}
            threadId={threadId}
            widget={block.widget}
            title={block.title}
            onPinned={(id) => {
              if (id) setPinnedId(id);
            }}
            onNavigate={onNavigate}
          />
        </div>
      </div>
    </div>
  );
}
