import { Minus, Plus } from "lucide-react";
import type { Map as LeafletMap } from "leaflet";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { ErrorBoundary } from "react-error-boundary";
import { Alert, Button, IconButton } from "@lumilio/ui";
import { EmptyState } from "@/components/collection";
import { WorkbenchPage } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import {
  MapComponent,
  type MapSelection,
  type MapViewport,
  type PhotoLocation,
  useLocationClusters,
  useMapPhotoAssets,
} from "@/features/assets/map";
import { useBrowseScope } from "@/features/repositories";
import { assetUrls } from "@/lib/assets/assetUrls";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { ScopeSelect } from "../../components/ScopeSelect";
import { PlacesPanel } from "./PlacesPanel";
import { placeNameFor } from "./placeName";
import { useStackedLayout } from "./useStackedLayout";

function parseMapNumber(value: string | null, minimum: number, maximum: number) {
  if (value === null || value.trim() === "") return undefined;
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed >= minimum && parsed <= maximum ? parsed : undefined;
}

function PlacesContent() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const stacked = useStackedLayout();
  useBreadcrumbs([{ label: t("collections.sections.places", "Places") }]);

  const { scopedRepositoryId } = useBrowseScope();
  const requestedLatitude = parseMapNumber(searchParams.get("lat"), -90, 90);
  const requestedLongitude = parseMapNumber(searchParams.get("lng"), -180, 180);
  const requestedZoom = parseMapNumber(searchParams.get("zoom"), 1, 20);
  const requestedCenter = useMemo<[number, number] | undefined>(
    () =>
      requestedLatitude !== undefined && requestedLongitude !== undefined
        ? [requestedLatitude, requestedLongitude]
        : undefined,
    [requestedLatitude, requestedLongitude],
  );
  const focusKey = requestedCenter
    ? `${requestedCenter.join(":")}:${requestedZoom ?? 10}`
    : "repository";
  const [viewport, setViewport] = useState<MapViewport | null>(null);
  const [selection, setSelection] = useState<MapSelection | null>(null);
  const [map, setMap] = useState<LeafletMap | null>(null);
  const handleViewportChange = useCallback((nextViewport: MapViewport) => {
    setViewport((current) => {
      if (
        current?.zoom === nextViewport.zoom &&
        current.bbox.every((value, index) => Math.abs(value - nextViewport.bbox[index]) < 1e-5)
      ) {
        return current;
      }
      return nextViewport;
    });
  }, []);

  const mapPoints = useMapPhotoAssets({
    repositoryId: scopedRepositoryId,
    viewport,
    enabled: viewport !== null,
  });

  const locationClusters = useLocationClusters({
    repositoryId: scopedRepositoryId,
    autoFetchAll: true,
  });
  const { clusters } = locationClusters;
  const initialCenter = useMemo<[number, number] | undefined>(() => {
    if (requestedCenter) return requestedCenter;
    const cluster = clusters[0];
    return typeof cluster?.centroid_latitude === "number" &&
      typeof cluster.centroid_longitude === "number"
      ? [cluster.centroid_latitude, cluster.centroid_longitude]
      : undefined;
  }, [clusters, requestedCenter]);

  useEffect(() => {
    setViewport(null);
    setSelection(null);
  }, [focusKey, scopedRepositoryId]);

  const photoLocations = useMemo(
    () =>
      mapPoints.points
        .map((point): PhotoLocation | null => {
          if (
            !point.asset_id ||
            typeof point.gps_latitude !== "number" ||
            typeof point.gps_longitude !== "number"
          ) {
            return null;
          }
          return {
            id: point.asset_id,
            position: [point.gps_latitude, point.gps_longitude],
            title: point.original_filename ?? "",
            thumbnailUrl: assetUrls.getThumbnailUrl(point.asset_id, "small"),
          };
        })
        .filter((location): location is PhotoLocation => location !== null),
    [mapPoints.points],
  );

  // The count of located assets is the sum over the places the Server has
  // grouped; it is only said once every page of places has arrived.
  const locatedAssets = useMemo(
    () =>
      locationClusters.isSuccess && !locationClusters.hasNextPage
        ? clusters.reduce((sum, cluster) => sum + (cluster.photo_count ?? 0), 0)
        : undefined,
    [clusters, locationClusters.hasNextPage, locationClusters.isSuccess],
  );

  const placeName = useMemo(
    () => (selection ? placeNameFor(selection, clusters) : null),
    [clusters, selection],
  );

  const nothingLocated =
    locationClusters.isSuccess &&
    clusters.length === 0 &&
    mapPoints.isSuccess &&
    mapPoints.points.length === 0;

  const zoomToSelection = useCallback(() => {
    if (!map || !selection) return;
    map.fitBounds(selection.bounds, { padding: [48, 48], maxZoom: 17 });
  }, [map, selection]);

  const bar = (
    <>
      <div className="flex h-12 items-center gap-3 border-b border-border px-4">
        <h1 className="min-w-0 truncate text-page">{t("collections.sections.places", "Places")}</h1>
        {locatedAssets !== undefined && locatedAssets > 0 ? (
          <span className="text-body text-fg-muted tabular-nums">
            {locatedAssets.toLocaleString()}
          </span>
        ) : null}
        <div className="ml-auto flex items-center gap-1.5">
          <ScopeSelect />
          <IconButton
            label={t("collections.places.zoomIn", "Zoom in")}
            icon={<Plus />}
            size="sm"
            disabled={!map}
            onClick={() => map?.zoomIn()}
          />
          <IconButton
            label={t("collections.places.zoomOut", "Zoom out")}
            icon={<Minus />}
            size="sm"
            disabled={!map}
            onClick={() => map?.zoomOut()}
          />
        </div>
      </div>
      {locationClusters.isError ? (
        <div className="border-b border-border px-4 py-2">
          <Alert
            tone="warning"
            action={
              <Button size="sm" onClick={() => void locationClusters.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {t("collections.places.clustersError", "The list of places could not be loaded.")}
          </Alert>
        </div>
      ) : null}
    </>
  );

  if (nothingLocated) {
    return (
      <WorkbenchPage surround="page" bar={bar}>
        <div className="px-6">
          <EmptyState
            icon="places"
            title={t("collections.places.emptyTitle", "No assets have a location yet.")}
            sentence={t(
              "collections.places.emptySentence",
              "Assets with GPS coordinates appear here on the map.",
            )}
          />
        </div>
      </WorkbenchPage>
    );
  }

  const loadingPoints = viewport === null || (mapPoints.isLoading && mapPoints.points.length === 0);
  const panel = (
    <PlacesPanel
      points={mapPoints.points}
      selection={selection}
      placeName={placeName}
      total={mapPoints.totalPhotos}
      status={loadingPoints ? "loading" : mapPoints.isError ? "error" : "ready"}
      error={
        mapPoints.isError
          ? localizeAPIProblem(
              mapPoints.error,
              t,
              t("home.errors.unknown", "An unknown error occurred."),
            )
          : undefined
      }
      onRetry={() => void mapPoints.refetch()}
      loadMore={
        mapPoints.hasNextPage || mapPoints.isFetchNextPageError
          ? {
              status: mapPoints.isFetchingNextPage
                ? "pending"
                : mapPoints.isFetchNextPageError
                  ? "error"
                  : "idle",
              onLoadMore: () => void mapPoints.fetchNextPage(),
            }
          : null
      }
      onClearSelection={() => setSelection(null)}
      onZoomToSelection={zoomToSelection}
      onOpenAsset={(assetId) => navigate(`/assets/${assetId}`)}
      stacked={stacked}
    />
  );

  return (
    <WorkbenchPage
      surround="page"
      bar={bar}
      panel={stacked ? undefined : panel}
      footer={stacked ? panel : undefined}
    >
      <div className="relative h-full min-h-72">
        <MapComponent
          key={`${scopedRepositoryId ?? "all"}:${focusKey}:${initialCenter?.join(",") ?? "default"}`}
          photoLocations={photoLocations}
          height="100%"
          rounded={false}
          center={initialCenter}
          zoom={requestedZoom ?? 10}
          zoomControl={false}
          onViewportChange={handleViewportChange}
          selection={selection}
          onSelect={setSelection}
          onMapReady={setMap}
        />
      </div>
    </WorkbenchPage>
  );
}

export default function MapView() {
  const { t } = useI18n();
  return (
    <ErrorBoundary
      fallbackRender={() => (
        <div className="px-6 py-6">
          <Alert
            tone="danger"
            title={t("assets.errorFallback.something_went_wrong", "Something went wrong")}
          >
            {t(
              "collections.places.crash",
              "The map could not be shown. Reload the page to try again.",
            )}
          </Alert>
        </div>
      )}
    >
      <PlacesContent />
    </ErrorBoundary>
  );
}
