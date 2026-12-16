// web/'s Places: named places as cover tiles, each opening its assets, and
// Open Map.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Empty, Heading, Spinner } from "lumilio-ui";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { listPlaces, placeQualifier, type Place } from "./api";

export function PlacesPage(props: { navigate: (path: string) => void }) {
  const places = signal<Place[] | null>(null);
  const total = signal(0);
  const failure = signal("");
  async function load(offset: number) {
    try {
      const page = await listPlaces(offset);
      places.set(offset === 0 ? page.places : [...(places() ?? []), ...page.places]);
      total.set(page.total);
      failure.set("");
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("collections.places.clustersError")));
    }
  }
  void load(0);
  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-2">
        <View class="flex-1">
          <Heading level={1}>{t("shell.nav.places")}</Heading>
        </View>
        <Button variant="ghost" size="sm" leadingIcon="lucide/map" label={t("collections.places.openMap")} onPress={() => props.navigate("/collections/map")} />
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void load(0)} />}>{failure()}</Alert>
      ) : places() === null ? (
        <Spinner label={t("common.loading")} />
      ) : places()!.length === 0 ? (
        <Empty icon="places" title={t("collections.places.emptyTitle")} />
      ) : (
        <View accessibilityLabel={t("shell.nav.places")} class="flex-row flex-wrap gap-4">
          {places()!.map((place) => (
            <View role="link" accessibilityLabel={place.name || t("collections.untitled")} onPress={() => props.navigate(`/collections/places/${encodeURIComponent(place.place_key)}`)} class="w-44 gap-1">
              <View class="size-44 overflow-hidden rounded-md bg-bg-sunken">
                {place.cover_asset_id ? <Image src={assetUrls.thumbnail(place.cover_asset_id, "medium")} accessibilityElementsHidden class="size-44" style={{ objectFit: "cover" }} /> : null}
              </View>
              <Text class="text-sm font-medium text-fg">{place.name || t("collections.untitled")}</Text>
              {placeQualifier(place) ? <Text class="text-xs text-fg-muted">{placeQualifier(place)}</Text> : null}
              <Text class="text-xs text-fg-muted">{tn("collections.albumTile.assetCount", place.asset_count ?? 0)}</Text>
            </View>
          ))}
        </View>
      )}
      {places() && places()!.length < total() ? <Button variant="ghost" size="sm" label={t("collectionState.loadMore")} onPress={() => void load(places()!.length)} /> : null}
    </View>
  );
}
