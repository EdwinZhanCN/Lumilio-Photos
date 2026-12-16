// web/'s place page: the place's assets (the wall with place_key) under its
// name and qualifier, with Show on map.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Heading } from "lumilio-ui";
import { AssetsPage } from "../assets";
import { listPlaces, placeQualifier, type Place } from "./api";

export function PlacePage(props: { placeKey: string; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const place = signal<Place | null>(null);
  void listPlaces(0, 500).then((page) => place.set(page.places.find((p) => p.place_key === props.placeKey) ?? null), () => null);
  return (
    <AssetsPage
      path={props.path}
      assetId={props.assetId}
      navigate={props.navigate}
      placeKey={props.placeKey}
      header={(total) =>
        <View web={{ element: "header" }} class="flex-1 flex-row items-start gap-2">
          <View class="min-w-0 flex-1 gap-0.5">
            <View class="flex-row items-baseline gap-2">
              <Heading level={1}>{place()?.name || t("shell.nav.places")}</Heading>
              {typeof total === "number" ? <Text class="text-sm text-fg-muted">{String(total)}</Text> : null}
            </View>
            {place() && placeQualifier(place()!) ? <Text class="text-sm text-fg-muted">{placeQualifier(place()!)}</Text> : null}
          </View>
          <Button variant="ghost" size="sm" leadingIcon="lucide/map" label={t("collections.places.showOnMap")} onPress={() => props.navigate("/collections/map")} />
        </View>
      }
    />
  );
}
