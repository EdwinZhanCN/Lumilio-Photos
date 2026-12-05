import { useI18n } from "@/lib/i18n.tsx";
import type { NavKey } from "./navigation";

/** The localized label of every sidebar destination. */
export function useNavLabels(): Record<NavKey, string> {
  const { t } = useI18n();
  return {
    assets: t("shell.nav.assets", "Assets"),
    events: t("shell.nav.events", "Events"),
    people: t("shell.nav.people", "People"),
    places: t("shell.nav.places", "Places"),
    map: t("shell.nav.map", "Map"),
    albums: t("shell.nav.albums", "Albums"),
    folders: t("shell.nav.folders", "Folders"),
    tags: t("shell.nav.tags", "Tags"),
    favourites: t("shell.nav.favourites", "Favourites"),
    pinboard: t("shell.nav.pinboard", "Pinboard"),
    music: t("shell.nav.music", "Music"),
    lumen: t("shell.nav.lumen", "Lumen Intelligence"),
    utilities: t("shell.nav.utilities", "Utilities"),
    trash: t("shell.nav.trash", "Trash"),
    settings: t("shell.nav.settings", "Settings"),
  };
}
