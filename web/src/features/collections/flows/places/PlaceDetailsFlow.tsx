import { useMemo } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import { Map as MapIcon } from "lucide-react";
import { Button } from "@lumilio/ui";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { PageHeader, TablePage } from "@/components/page";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { AssetBrowser, AssetBrowserScope, type AssetBrowseConstraint } from "@/features/assets";
import { useBrowseScope } from "@/features/repositories";
import { useI18n } from "@/lib/i18n.tsx";
import { formatPlaceQualifier, usePlaceSummary } from "../../api/usePlaces";

export default function PlaceDetailsFlow() {
  const { placeKey } = useParams<{ placeKey: string }>();
  const { t } = useI18n();
  const { scopedRepositoryId } = useBrowseScope();
  const { place } = usePlaceSummary(placeKey, scopedRepositoryId);

  const constraint: AssetBrowseConstraint = useMemo(
    () => ({
      place_key: placeKey,
    }),
    [placeKey],
  );

  const name = place?.name ?? t("shell.nav.places", "Places");
  const qualifier = place ? formatPlaceQualifier(place) : "";
  const mapUrl =
    typeof place?.centroid_latitude === "number" && typeof place?.centroid_longitude === "number"
      ? `/collections/map?lat=${place.centroid_latitude}&lng=${place.centroid_longitude}&zoom=12`
      : null;

  useBreadcrumbs(
    placeKey
      ? [{ label: t("shell.nav.places", "Places"), to: "/collections/places" }, { label: name }]
      : [],
  );

  if (!placeKey) {
    return <Navigate to="/collections/places" replace />;
  }

  const basePath = `/collections/places/${placeKey}`;

  return (
    <TablePage
      scroll="content"
      header={
        <PageHeader
          title={name}
          count={place?.asset_count}
          facts={qualifier || undefined}
          actions={
            mapUrl ? (
              <Button variant="ghost" leadingIcon={<MapIcon />} render={<Link to={mapUrl} />}>
                {t("collections.places.showOnMap", "Show on map")}
              </Button>
            ) : undefined
          }
        />
      }
    >
      <AssetBrowserScope scopeId={`collections:places:${placeKey}`} basePath={basePath}>
        <WorkerProvider>
          <AssetBrowser embedded constraint={constraint} viewKey={`place:${placeKey}`} />
        </WorkerProvider>
      </AssetBrowserScope>
    </TablePage>
  );
}
