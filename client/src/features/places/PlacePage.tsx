// web/'s place page: the place's assets (the wall with place_key) under its
// name and qualifier, with Show on map.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Heading } from "lumilio-ui";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { AssetsPage } from "../assets";
import { listPlaces, placeQualifier, type Place } from "./api";

export function PlacePage(props: { placeKey: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const place = signal<Place | null>(null);
  void listPlaces(0, 500).then(
    (page) => place.set(page.places.find((p) => p.place_key === props.placeKey) ?? null),
    () => null,
  );
  useBreadcrumbs(() => [{ label: t("shell.nav.places"), to: "/collections/places" }, { label: place()?.name || t("shell.nav.places") }]);
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      placeKey={props.placeKey}
      header={(total) => (
        <View web={{ element: "header" }} class="w-full flex-row items-center justify-between gap-3">
          <View class="min-w-0 flex-1 gap-0.5">
            <View class="flex-row items-center gap-2">
              <Heading level={1} named>
                {place()?.name || t("shell.nav.places")}
              </Heading>
              {typeof total === "number" ? <Text class="tabular-nums text-sm text-fg-muted">{String(total)}</Text> : null}
            </View>
            {place() && placeQualifier(place()!) ? <Text class="text-sm text-fg-muted">{placeQualifier(place()!)}</Text> : null}
          </View>
          <Button
            variant="ghost"
            size="sm"
            leadingIcon="lucide/map"
            label={t("collections.places.showOnMap")}
            onPress={() => {
              const current = place();
              props.navigate(
                current?.centroid_latitude != null && current.centroid_longitude != null
                  ? `/collections/map?lat=${current.centroid_latitude}&lng=${current.centroid_longitude}&zoom=12`
                  : "/collections/map",
              );
            }}
          />
        </View>
      )}
    />
  );
}
