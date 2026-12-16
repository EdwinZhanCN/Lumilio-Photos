// The signed-in shell: the sidebar and the routed page. Sections become
// per-section NavStacks as their phases land (S4 design).
import { computed, cleanup, effect, Scroll, Text, untracked, View } from "nsh";
import { Avatar } from "lumilio-ui/controls";
import { Menu } from "lumilio-ui/overlays";
import { t } from "nsh/i18n";
import { Heading } from "lumilio-ui";
import { AssetsPage } from "../src/features/assets";
import { SharedLinksPage } from "../src/features/share";
import { MusicAlbumPage, MusicArtistPage, MusicPage, MusicTrackPage, MusicPlaylistPage, PlayerDock } from "../src/features/music";
import { AgentPanel, PinboardPage, setAgentNavigator } from "../src/features/agent";
import { StudioPage } from "../src/features/studio";
import { AlbumPage, AlbumsPage, ClassifierPage, DuplicatesPage, FolderPage, FoldersPage, LikedPage, TagPage, TagsPage, UtilitiesPage, EditedPage, InsightsPage } from "../src/features/collections";
import { EventPage, EventsPage } from "../src/features/events";
import { PeoplePage, PersonPage } from "../src/features/people";
import { MapPage, PlacePage, PlacesPage } from "../src/features/places";
import { ChangePasswordPage, MFAPage, user } from "../src/features/auth";
import { SettingsArea, settingsRedirect, type SettingsSection } from "./shell/SettingsArea";
import type { Route } from "./router/router";
import { labels, SideBar } from "./shell/SideBar";
import { TopBar } from "./shell/TopBar";
import { Toaster } from "../src/lib/toast";
import { listenForDrops, UploadDialog, UploadTray, uploadDialogOpen } from "../src/features/upload";
import { legacyRedirect } from "./router/legacy";
import { LumenPage } from "../src/features/monitor";

/** The page a route shows; sections land phase by phase, the rest name their route. */
function Page(props: { route: Route | undefined; path: string; navigate: (path: string, replace?: boolean) => void }) {
  // web/'s Settings redirects: /settings, ?tab= and /storage open a section.
  effect(() => {
    const to = settingsRedirect(props.path) ?? legacyRedirect(props.path);
    // web/'s Manage: a visit to the old Upload page opens the upload dialog.
    if (props.path.split("?")[0] === "/upload") untracked(() => uploadDialogOpen.set(true));
    if (to) props.navigate(to, true);
  });
  // The kind of page changes only when the section does, so moving within a
  // section (opening a photo, changing a filter) keeps its page mounted.
  const kind = computed(() => {
    const pattern = props.route?.pattern;
    if (pattern === "/" || pattern === "/assets" || pattern === "/assets/:assetId") return "assets";
    // A different Repository's Trash or another album is another page.
    if (pattern === "/storage/:repositoryId/trash" || pattern === "/storage/:repositoryId/trash/:assetId") return `trash:${props.route!.params.repositoryId}`;
    if (pattern === "/collections/trash" || pattern === "/collections/trash/:assetId") return "trash:";
    if (pattern === "/storage/:repositoryId/missing" || pattern === "/storage/:repositoryId/missing/:assetId") return `missing:${props.route!.params.repositoryId}`;
    if (pattern === "/collections/shared-links") return "shared-links";
    if (pattern === "/collections/pinboard") return "pinboard";
    // web/'s /lumen is admin-only (requiredRole), as its sidebar entry.
    if (pattern === "/lumen") return user()?.role === "admin" ? "lumen" : "other";
    if (pattern === "/studio") return "studio";
    if (pattern === "/change-password") return "change-password";
    if (pattern === "/mfa") return "mfa";
    if (pattern === "/music") return "music";
    if (pattern === "/music/albums/:albumId") return `music-album:${props.route!.params.albumId}`;
    if (pattern === "/music/tracks/:trackId") return `music-track:${props.route!.params.trackId}`;
    if (pattern === "/music/artists/:artistId") return `music-artist:${props.route!.params.artistId}`;
    if (pattern === "/music/playlists/:playlistId") return `music-playlist:${props.route!.params.playlistId}`;
    if (pattern === "/collections/albums") return "albums";
    if (pattern === "/collections/people") return "people";
    if (pattern === "/collections/utilities") return "utilities";
    if (pattern === "/collections/utilities/duplicates") return "duplicates";
    if (pattern === "/collections/utilities/edited") return "edited";
    if (pattern === "/collections/utilities/insights") return "insights";
    if (pattern === "/collections/tags") return "tags";
    if (pattern === "/collections/folders") return "folders";
    if (pattern === "/collections/tags/:tagKey" || pattern === "/collections/tags/:tagKey/:assetId") return `tag:${props.route!.params.tagKey}`;
    if (pattern === "/collections/folders/:folderKey" || pattern === "/collections/folders/:folderKey/:assetId") return `folder:${props.route!.params.folderKey}`;
    if (pattern === "/collections/liked" || pattern === "/collections/liked/:assetId") return "liked";
    if (pattern === "/collections/utilities/:classifierSlug" || pattern === "/collections/utilities/:classifierSlug/:assetId") return `classifier:${props.route!.params.classifierSlug}`;
    if (pattern === "/collections/places") return "places";
    if (pattern === "/collections/map") return "map";
    if (pattern === "/collections/places/:placeKey" || pattern === "/collections/places/:placeKey/:assetId") return `place:${props.route!.params.placeKey}`;
    if ((pattern === "/people/:personId" || pattern === "/people/:personId/:assetId") && /^\d+$/.test(props.route!.params.personId)) return `person:${props.route!.params.personId}`;
    if (pattern === "/collections/events") return "events";
    if (pattern === "/collections/events/:eventId" || pattern === "/collections/events/:eventId/:assetId") return `event:${props.route!.params.eventId}`;
    if ((pattern === "/collections/:albumId" || pattern === "/collections/:albumId/:assetId") && /^\d+$/.test(props.route!.params.albumId)) return `album:${props.route!.params.albumId}`;
    if (pattern?.startsWith("/settings/") && pattern.split("/").length === 3) return `settings:${pattern.slice("/settings/".length)}`;
    if (pattern === "/settings" || pattern === "/storage") return "redirecting";
    return "other";
  });
  // Walls scroll themselves (a virtual list), as do the Studio, the map and
  // Settings (its section column); every other page scrolls here, so a long
  // page reaches its end.
  const scrollsItself = computed(() => {
    const k = kind();
    return ["assets", "liked", "studio", "map", "lumen", "redirecting"].includes(k) || /^(trash|missing|album|event|person|place|tag|folder|classifier|settings):/.test(k);
  });
  const page = () =>
      kind() === "assets" ? (
        <AssetsPage path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind().startsWith("trash:") ? (
        <AssetsPage path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} lifecycle="trashed" repositoryId={kind().slice(6) || undefined} />
      ) : kind().startsWith("missing:") ? (
        <AssetsPage path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} lifecycle="missing" repositoryId={kind().slice(8)} />
      ) : kind().startsWith("album:") ? (
        <AlbumPage path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} albumId={Number(kind().slice(6))} />
      ) : kind() === "events" ? (
        <EventsPage navigate={props.navigate} />
      ) : kind().startsWith("event:") ? (
        <EventPage eventId={kind().slice(6)} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "duplicates" ? (
        <DuplicatesPage />
      ) : kind() === "tags" ? (
        <TagsPage navigate={props.navigate} />
      ) : kind() === "folders" ? (
        <FoldersPage navigate={props.navigate} />
      ) : kind().startsWith("tag:") ? (
        <TagPage tagKey={kind().slice(4)} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind().startsWith("folder:") ? (
        <FolderPage folderKey={kind().slice(7)} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "utilities" ? (
        <UtilitiesPage navigate={props.navigate} />
      ) : kind() === "lumen" ? (
        <LumenPage />
      ) : kind() === "edited" ? (
        <EditedPage navigate={props.navigate} />
      ) : kind() === "insights" ? (
        <InsightsPage />
      ) : kind() === "liked" ? (
        <LikedPage path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind().startsWith("classifier:") ? (
        <ClassifierPage slug={kind().slice(11)} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "places" ? (
        <PlacesPage navigate={props.navigate} />
      ) : kind() === "map" ? (
        <MapPage path={props.path} navigate={props.navigate} />
      ) : kind().startsWith("place:") ? (
        <PlacePage placeKey={decodeURIComponent(kind().slice(6))} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "people" ? (
        <PeoplePage navigate={props.navigate} />
      ) : kind().startsWith("person:") ? (
        <PersonPage personId={Number(kind().slice(7))} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "albums" ? (
        <AlbumsPage navigate={props.navigate} />
      ) : kind().startsWith("settings:") ? (
        <SettingsArea section={kind().slice("settings:".length) as SettingsSection} navigate={props.navigate} />
      ) : kind() === "change-password" ? (
        <ChangePasswordPage navigate={props.navigate} />
      ) : kind() === "mfa" ? (
        <MFAPage path={props.path} navigate={props.navigate} />
      ) : kind() === "studio" ? (
        <StudioPage assetId={new URLSearchParams(props.path.split("?")[1] ?? "").get("assetId") ?? undefined} navigate={props.navigate} />
      ) : kind() === "music" ? (
        <MusicPage navigate={props.navigate} />
      ) : kind().startsWith("music-track:") ? (
        <MusicTrackPage trackId={kind().slice(12)} navigate={props.navigate} />
      ) : kind().startsWith("music-artist:") ? (
        <MusicArtistPage artistId={kind().slice(13)} navigate={props.navigate} />
      ) : kind().startsWith("music-album:") ? (
        <MusicAlbumPage albumId={kind().slice(12)} navigate={props.navigate} />
      ) : kind().startsWith("music-playlist:") ? (
        <MusicPlaylistPage playlistId={kind().slice(15)} navigate={props.navigate} />
      ) : kind() === "pinboard" ? (
        <PinboardPage />
      ) : kind() === "shared-links" ? (
        <SharedLinksPage />
      ) : kind() === "redirecting" ? null : (
        <View class="gap-2">
          <Heading level={1}>{props.route?.pattern ?? t("notFound.title")}</Heading>
          <Text class="text-sm text-fg-muted">{JSON.stringify(props.route?.params ?? {})}</Text>
        </View>
      );
  return <View class="flex-1">{scrollsItself() ? page() : <Scroll class="flex-1"><View class="pb-8">{page()}</View></Scroll>}</View>;
}

export function Shell(props: { path: string; route: Route | undefined; navigate: (path: string, replace?: boolean) => void }) {
  // Files dropped anywhere while signed in upload to the Repository used last.
  cleanup(listenForDrops());
  // The Agent opens pages (a saved playlist) through the Shell's navigation.
  setAgentNavigator(props.navigate);
  return (
    <View class="flex-1 flex-row bg-bg">
      <SideBar pathname={props.path.split(/[?#]/)[0]} navigate={props.navigate} isAdmin={user()?.role === "admin"} />
      <View class="flex-1">
        <TopBar path={props.path} title={(key) => (key ? labels()[key] : "")} navigate={props.navigate} />
        {/* No <main>: web/'s top bar and page headers are <header> banners,
            which a <main> around them would make generic (events spec). */}
        <View class="flex-1 gap-2 p-6">
          <Page route={props.route} path={props.path} navigate={props.navigate} />
        </View>
        {/* Outside the page, so playback survives navigation. */}
        <PlayerDock />
      </View>
      <AgentPanel />
      <UploadDialog />
      <UploadTray />
      {/* Last, so the toasts paint over the page. */}
      <Toaster />
    </View>
  );
}

/**
 * Mounted hidden on the login screen: makes one of each part the shell needs
 * so their side modules load before sign-in (P8 warm-up).
 */
export function Warm() {
  return (
    <View accessibilityElementsHidden style={{ position: "absolute", left: -4000, top: 0, width: 40, height: 40, opacity: 0 }}>
      <Avatar name="w" size={16} />
      <Menu trigger={<View style={{ width: 8, height: 8 }} />} items={[]} onSelect={() => {}} />
    </View>
  );
}
