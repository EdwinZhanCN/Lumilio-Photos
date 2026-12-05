import { ZoomIn } from "lucide-react";
import { useMemo } from "react";
import { Button, Skeleton } from "@lumilio/ui";
import { CollectionState, EmptyState, FilterChips, LoadMore } from "@/components/collection";
import { DefinitionList } from "@/components/ledger";
import { SidePanel } from "@/components/page";
import { AssetPreviewGrid } from "@/features/assets";
import type { MapPhotoPoint, MapSelection } from "@/features/assets/map";
import type { Asset } from "@/lib/assets/types";
import { useI18n } from "@/lib/i18n.tsx";

export interface PlacesPanelProps {
  points: MapPhotoPoint[];
  selection: MapSelection | null;
  /** A human place name for the selection, when one is known. */
  placeName: string | null;
  /** Assets in the visible area, when the Server reports a total. */
  total?: number;
  status: "loading" | "error" | "ready";
  error?: string;
  onRetry: () => void;
  loadMore: { status: "idle" | "pending" | "error"; onLoadMore: () => void } | null;
  onClearSelection: () => void;
  onZoomToSelection: () => void;
  onOpenAsset: (assetId: string) => void;
  /** Phone width: the panel sits under the map instead of beside it. */
  stacked: boolean;
}

// A map point carries only what the map needs; the preview grid reads the
// identity, name, and times, so the facts a point lacks stay empty.
const toAsset = (point: MapPhotoPoint): Asset => ({
  asset_id: point.asset_id ?? "",
  content_id: "",
  original_filename: point.original_filename ?? "",
  mime_type: "",
  taken_time: point.taken_time,
  upload_time: point.upload_time ?? "",
  gps_latitude: point.gps_latitude,
  gps_longitude: point.gps_longitude,
  type: "PHOTO",
  lifecycle_state: "active",
  status: { state: "completed" },
  owner_id: null,
  width: null,
  height: null,
  duration: null,
  specific_metadata: {},
});

/** The assets of the visible area, or of the selected cluster, docked beside the map. */
export function PlacesPanel({
  points,
  selection,
  placeName,
  total,
  status,
  error,
  onRetry,
  loadMore,
  onClearSelection,
  onZoomToSelection,
  onOpenAsset,
  stacked,
}: PlacesPanelProps) {
  const { t } = useI18n();

  const assets = useMemo(() => {
    const wanted = selection ? new Set(selection.assetIds) : null;
    return points
      .filter((point) => !wanted || (point.asset_id && wanted.has(point.asset_id)))
      .map(toAsset);
  }, [points, selection]);

  const collectionStatus =
    status === "loading"
      ? "loading"
      : status === "error" && assets.length === 0
        ? "error"
        : assets.length === 0
          ? selection
            ? "filtered-empty"
            : "empty"
          : "ready";

  const count = selection ? assets.length : (total ?? assets.length);

  const facts = [
    { label: t("collections.places.panel.assets", "Assets"), value: count.toLocaleString() },
    ...(selection
      ? [
          {
            label: t("collections.places.panel.latitude", "Latitude"),
            value: <span className="font-mono text-mono">{selection.center[0].toFixed(5)}</span>,
          },
          {
            label: t("collections.places.panel.longitude", "Longitude"),
            value: <span className="font-mono text-mono">{selection.center[1].toFixed(5)}</span>,
          },
        ]
      : []),
  ];

  return (
    <SidePanel
      title={
        selection
          ? t("collections.places.panel.selectedTitle", "Selected place")
          : t("collections.places.panel.visibleTitle", "Visible area")
      }
      width={360}
      className={stacked ? "max-h-[45dvh] w-full border-t border-l-0" : undefined}
      actions={
        selection ? (
          <Button variant="ghost" size="sm" leadingIcon={<ZoomIn />} onClick={onZoomToSelection}>
            {t("collections.places.panel.zoomTo", "Zoom to")}
          </Button>
        ) : undefined
      }
    >
      {selection ? (
        <FilterChips
          chips={[
            {
              key: "selection",
              label:
                placeName ?? t("collections.places.panel.selectionChip", "Selected on the map"),
              onRemove: onClearSelection,
              removeLabel: t("collections.places.panel.clearSelection", "Clear the selection"),
            },
          ]}
        />
      ) : null}
      <DefinitionList items={facts} />
      <CollectionState
        status={collectionStatus}
        loading={
          <div className="grid grid-cols-4 gap-0.5">
            {Array.from({ length: 12 }).map((_, index) => (
              <Skeleton key={index} className="aspect-square w-full rounded-none" />
            ))}
          </div>
        }
        empty={
          <EmptyState
            icon="places"
            title={t("collections.places.panel.emptyTitle", "No assets in this area.")}
            sentence={t(
              "collections.places.panel.emptySentence",
              "Move or zoom the map to find assets with a location.",
            )}
          />
        }
        filteredEmpty={{
          onClear: onClearSelection,
          title: t("collections.places.panel.filteredTitle", "Nothing is left in the selection."),
          sentence: t(
            "collections.places.panel.filteredSentence",
            "The map moved away from the selected place.",
          ),
        }}
        error={{ message: error, onRetry }}
      >
        <AssetPreviewGrid
          assets={assets}
          scopeId="places-map"
          onItemClick={(asset) => asset.asset_id && onOpenAsset(asset.asset_id)}
        />
        {loadMore ? <LoadMore status={loadMore.status} onLoadMore={loadMore.onLoadMore} /> : null}
      </CollectionState>
    </SidePanel>
  );
}
