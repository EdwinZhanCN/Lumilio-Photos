// Ported unchanged from web/src/app/shell/navigation.ts (icon type from lumilio-ui).
import type { IconName } from "lumilio-ui";

/** Every sidebar destination. */
export type NavKey =
  | "assets"
  | "events"
  | "people"
  | "places"
  | "map"
  | "albums"
  | "folders"
  | "tags"
  | "favourites"
  | "pinboard"
  | "music"
  | "lumen"
  | "utilities"
  | "trash"
  | "settings";

export interface NavTarget {
  key: NavKey;
  to: string;
  icon: IconName;
}

/** Destinations in sidebar order; `to` is where the row links. */
export const navTargets: Record<NavKey, NavTarget> = {
  assets: { key: "assets", to: "/", icon: "assets" },
  events: { key: "events", to: "/collections/events", icon: "events" },
  people: { key: "people", to: "/collections/people", icon: "people" },
  places: { key: "places", to: "/collections/places", icon: "places" },
  map: { key: "map", to: "/collections/map", icon: "map" },
  albums: { key: "albums", to: "/collections/albums", icon: "albums" },
  folders: { key: "folders", to: "/collections/folders", icon: "folders" },
  tags: { key: "tags", to: "/collections/tags", icon: "tags" },
  favourites: { key: "favourites", to: "/collections/liked", icon: "favourites" },
  pinboard: { key: "pinboard", to: "/collections/pinboard", icon: "pinboard" },
  music: { key: "music", to: "/music", icon: "music" },
  lumen: { key: "lumen", to: "/lumen", icon: "lumen" },
  utilities: { key: "utilities", to: "/collections/utilities", icon: "utilities" },
  trash: { key: "trash", to: "/collections/trash", icon: "trash" },
  settings: { key: "settings", to: "/settings", icon: "settings" },
};

/** First `/collections/<segment>` values that name a fixed page rather than an album id. */
const collectionSections: Record<string, NavKey> = {
  events: "events",
  people: "people",
  places: "places",
  map: "map",
  albums: "albums",
  folders: "folders",
  tags: "tags",
  liked: "favourites",
  pinboard: "pinboard",
  utilities: "utilities",
  "shared-links": "utilities",
  trash: "trash",
};

const isUnder = (pathname: string, root: string) =>
  pathname === root || pathname.startsWith(`${root}/`);

/**
 * The sidebar row a path belongs to, or null when no row does (Upload, Studio,
 * the agent page). Nested routes belong to their parent: a person is
 * People, an album id under `/collections` is Albums.
 */
export function activeNavKey(pathname: string): NavKey | null {
  if (pathname === "/" || isUnder(pathname, "/assets")) return "assets";
  if (isUnder(pathname, "/people")) return "people";
  if (isUnder(pathname, "/music")) return "music";
  if (isUnder(pathname, "/lumen")) return "lumen";
  if (isUnder(pathname, "/settings") || isUnder(pathname, "/storage")) return "settings";
  if (isUnder(pathname, "/collections")) {
    const segment = pathname.split("/")[2];
    if (!segment) return "albums";
    return collectionSections[segment] ?? "albums";
  }
  return null;
}
