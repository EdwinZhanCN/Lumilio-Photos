// The signed-in shell: the sidebar and the routed page. The pages of the
// last few sections stay mounted, hidden, while another shows (nsh's pattern
// for tabs), so going back to one finds it as it was left.
import { computed, cleanup, effect, signal, untracked, View, windowSize } from "nsh";
import { Avatar } from "lumilio-ui/controls";
import { createNavStack, NavPage, NavStack } from "lumilio-ui/layout";
import { Menu, Sheet } from "lumilio-ui/overlays";
import { t } from "nsh/i18n";
import { EmptyState } from "../src/components/collection";
import { PageActive } from "../src/components/page";
import { AssetsPage, ViewerStack } from "../src/features/assets";
import { SharedLinksPage } from "../src/features/share";
import { MusicAlbumPage, MusicArtistPage, MusicPage, MusicTrackPage, MusicPlaylistPage, PlayerDock } from "../src/features/music";
import { AgentPanel, LumilioAgentStrings, PinboardPage, resetAgentSession, setAgentNavigator } from "../src/features/agent";
import { StudioPage } from "../src/features/studio";
import { AlbumPage, AlbumsPage, ClassifierPage, DuplicatesPage, FolderPage, FoldersPage, LikedPage, TagPage, TagsPage, UtilitiesPage, EditedPage, InsightsPage } from "../src/features/collections";
import { EventPage, EventsPage } from "../src/features/events";
import { PeoplePage, PersonPage } from "../src/features/people";
import { MapPage, PlacePage, PlacesPage } from "../src/features/places";
import { ChangePasswordPage, MFAPage, user } from "../src/features/auth";
import { SettingsArea, settingsRedirect, type SettingsSection } from "./shell/SettingsArea";
import type { Route } from "./router/router";
import { attachDesktop } from "./shell/desktop";
import { labels, SideBar } from "./shell/SideBar";
import { TopBar } from "./shell/TopBar";
import { Toaster } from "../src/lib/toast";
import { desktop } from "../src/platform/desktop";
import { dropTarget, listenForDrops, UploadDialog, UploadTray } from "../src/features/upload";
import { backToMap, canSeeSubjects, SubjectPage, SubjectsPage } from "../src/features/subjects";

type Navigate = (path: string, replace?: boolean) => void;

/** How many sections stay mounted: the one shown and the last ones left. */
const KEPT_SECTIONS = 5;

const UNKEPT_KINDS = new Set(["studio", "change-password", "mfa", "redirecting", "other"]);

/** Maps a route kind to its owning sidebar section and optional root kind for drill-down stacks. */
function sectionMeta(kind: string): { section: string; root?: string; keepable: boolean } {
  if (UNKEPT_KINDS.has(kind)) return { section: kind, keepable: false };
  if (kind.startsWith("settings:")) return { section: "settings", keepable: true };
  if (kind === "events" || kind.startsWith("event:")) return { section: "events", root: "events", keepable: true };
  if (kind === "people" || kind.startsWith("person:")) return { section: "people", root: "people", keepable: true };
  if (kind === "subjects" || kind.startsWith("subject:")) return { section: "subjects", root: "subjects", keepable: true };
  if (kind === "places" || kind.startsWith("place:")) return { section: "places", root: "places", keepable: true };
  if (kind === "albums" || kind.startsWith("album:")) return { section: "albums", root: "albums", keepable: true };
  if (kind === "folders" || kind.startsWith("folder:")) return { section: "folders", root: "folders", keepable: true };
  if (kind === "tags" || kind.startsWith("tag:")) return { section: "tags", root: "tags", keepable: true };
  if (kind === "music" || kind.startsWith("music-")) return { section: "music", root: "music", keepable: true };
  if (kind === "utilities" || kind === "duplicates" || kind === "edited" || kind === "insights" || kind === "shared-links" || kind.startsWith("classifier:")) {
    return { section: "utilities", root: "utilities", keepable: true };
  }
  if (kind.startsWith("trash:")) return { section: "trash", keepable: true };
  return { section: kind, keepable: true };
}

/**
 * Where a signed-in visit to a signed-out page goes: home. The Shell runs only
 * once signed in after setup, so the bootstrap screen, registration and the
 * password-change step of signing in have nothing to do here. Null for every
 * other path.
 */
function signedInRedirect(path: string): string | null {
  const pathname = path.split(/[?#]/)[0].replace(/\/+$/, "") || "/";
  return pathname === "/bootstrap" || pathname === "/register" || pathname === "/password-change-required" ? "/" : null;
}

/** The page a route shows; sections land phase by phase, the rest name their route. */
function Page(props: { route: Route | undefined; path: string; navigate: Navigate; narrow: boolean }) {
  // /settings and /storage open a Settings section; the signed-out pages
  // send a signed-in visitor home.
  effect(() => {
    const to = settingsRedirect(props.path, props.narrow) ?? signedInRedirect(props.path);
    if (to) untracked(() => props.navigate(to, true));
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
    if (pattern === "/collections/subjects") return canSeeSubjects() ? "subjects" : "other";
    if (pattern === "/collections/subjects/:subjectId" || pattern === "/collections/subjects/:subjectId/:assetId") return canSeeSubjects() ? `subject:${props.route!.params.subjectId}` : "other";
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
    // On a phone the Settings root stays: it is the list of sections.
    if (pattern === "/settings" && props.narrow && !new URLSearchParams(props.path.split("#")[0].split("?")[1] ?? "").get("tab")) return "settings:";
    if (pattern === "/settings" || pattern === "/storage") return "redirecting";
    return "other";
  });

  // Keep only the section identities here. Each mounted section owns its
  // stack, including the last URL of each page still in that stack.
  const section = computed(() => sectionMeta(kind()).section);
  const kept = new Map<string, { section: string; keep: boolean }>();
  const sections = computed(() => {
    const shown = section();
    const keep = sectionMeta(kind()).keepable && !props.route?.params.assetId;
    kept.delete(shown);
    for (const [key, other] of kept) if (!other.keep) kept.delete(key);
    while (kept.size >= KEPT_SECTIONS) kept.delete(kept.keys().next().value!);
    kept.set(shown, { section: shown, keep });
    return [...kept.values()];
  });

  const renderSection = (name: string) => {
    const active = computed(() => section() === name);
    const key = () => (name === "settings" ? name : kind());
    const snapshot = () => ({ key: key(), kind: kind(), path: props.path, route: props.route });
    type Saved = ReturnType<typeof snapshot>;
    const initial = untracked(snapshot);

    const page = (saved: Saved) => {
      const shown = computed(() => active() && saved.key === key());
      const path = computed(() => (shown() ? (saved.path = props.path) : saved.path));
      const route = computed(() => (shown() ? (saved.route = props.route) : saved.route));
      const pageKind = computed(() => (shown() ? (saved.kind = kind()) : saved.kind));
      return (
        <PageActive.Provider value={shown}>
          <RoutedPage kind={pageKind()} path={path()} route={route()} navigate={props.navigate} narrow={props.narrow} />
        </PageActive.Provider>
      );
    };

    // Transient flows own their whole surface (including Studio's canvas).
    if (!sectionMeta(initial.kind).keepable) return <View class="absolute inset-0">{page(initial)}</View>;

    const stack = createNavStack([initial]);
    effect(() => {
      if (!active()) return;
      const next = key();
      if (untracked(stack.routes).at(-1)?.key === next) return;
      // NavStack writes signals. Apply a URL change after this reactive
      // pass, unless a newer navigation or unmount superseded it.
      let cancelled = false;
      queueMicrotask(() => {
        if (cancelled) return;
        const routes = stack.routes();
        const root = routes[0];
        if (root.key === next) stack.popToRoot();
        else if (root.key === sectionMeta(next).root && routes.length === 1) stack.push(snapshot());
        else stack.replace(snapshot());
      });
      return () => {
        cancelled = true;
      };
    });
    return (
      <View class="absolute inset-0" accessibilityElementsHidden={!active()} style={{ pointerEvents: active() ? "auto" : "none" }}>
        <NavStack
          state={stack}
          class="min-h-0 flex-1"
          onChange={({ routes }) => {
            // URL-driven changes already match. Only a native pop needs
            // to restore the previous page's URL.
            const top = routes.at(-1);
            if (active() && top && top === stack.routes().at(-1) && top.key !== key()) props.navigate(top.path, true);
          }}
        >
          {(saved) => (
            // Hide the page, not its stack. Removing a stack from nsh's
            // history depth replaces its detail URL on section changes.
            // Synchronous pops also let Forward reopen a page immediately.
            <NavPage animation="none" contentBackground={false} class="min-h-0 flex-1 bg-bg" style={{ visibility: active() ? "visible" : "hidden" }}>
              {page(saved)}
            </NavPage>
          )}
        </NavStack>
      </View>
    );
  };
  // Every page owns its grammar (LedgerPage, TablePage, WorkbenchPage or the
  // Entry column): its gutter and its scroll. The Shell adds neither.
  return (
    <View class="min-h-0 flex-1">
      <Each of={sections()} key={(entry) => entry.section}>
        {(entry) => renderSection(entry().section)}
      </Each>
    </View>
  );
}

/** The page of one kind (Page's discriminator, fixed for its life) on its own path and route. */
function RoutedPage(props: { kind: string; route: Route | undefined; path: string; navigate: Navigate; narrow: boolean }) {
  const kind = () => props.kind;
  // The choice stays one returned ternary on kind(), as written: formatted,
  // it would sit on the return line, where gate.mjs's top-level-ternary rule
  // flags it, and choosing inside JSX instead is a behaviour change.
  // oxfmt-ignore
  return (
      kind() === "assets" ? (
        <AssetsPage path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} closeTo={backToMap(props.path)} />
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
      ) : kind() === "subjects" ? (
        <SubjectsPage narrow={props.narrow} path={props.path} navigate={props.navigate} />
      ) : kind().startsWith("subject:") ? (
        <SubjectPage subjectId={kind().slice(8)} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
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
        <MapPage narrow={props.narrow} path={props.path} navigate={props.navigate} />
      ) : kind().startsWith("place:") ? (
        <PlacePage placeKey={decodeURIComponent(kind().slice(6))} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "people" ? (
        <PeoplePage navigate={props.navigate} />
      ) : kind().startsWith("person:") ? (
        <PersonPage personId={Number(kind().slice(7))} path={props.path} assetId={props.route?.params.assetId} navigate={props.navigate} />
      ) : kind() === "albums" ? (
        <AlbumsPage navigate={props.navigate} />
      ) : kind().startsWith("settings:") ? (
        <SettingsArea section={(kind().slice("settings:".length) || null) as SettingsSection | null} navigate={props.navigate} />
      ) : kind() === "change-password" ? (
        <ChangePasswordPage navigate={props.navigate} />
      ) : kind() === "mfa" ? (
        <MFAPage path={props.path} navigate={props.navigate} />
      ) : kind() === "studio" ? (
        <StudioPage assetId={new URLSearchParams(props.path.split("?")[1] ?? "").get("assetId") ?? undefined} navigate={props.navigate} />
      ) : kind() === "music" ? (
        <MusicPage path={props.path} navigate={props.navigate} />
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
        <View class="px-6">
          <EmptyState title={t("notFound.title")} sentence={props.route?.pattern} />
        </View>
      )
  );
}

export function Shell(props: { path: string; route: Route | undefined; navigate: (path: string, replace?: boolean) => void }) {
  // Files dropped anywhere while signed in upload to the Repository used last.
  cleanup(listenForDrops());
  // The Agent opens pages (a saved playlist) through the Shell's navigation.
  setAgentNavigator(props.navigate);
  if (desktop) attachDesktop(props.navigate);
  cleanup(resetAgentSession);
  // A direct visit to /settings must choose the phone index before layout.
  const narrow = computed(() => windowSize().width < 768);
  const menuOpen = signal(false);
  const navigateFromDrawer = (to: string) => {
    menuOpen.set(false);
    props.navigate(to);
  };
  // Pages already assembled on a DESIGN.md Page Grammar (AreaNavLayout,
  // LedgerPage, TablePage, WorkbenchPage) own their own gutter and scroll;
  // pages not yet migrated keep the temporary p-4/p-6 shell wrapper below.
  return (
    <LumilioAgentStrings>
      <ViewerStack>
        <View class="flex-1 flex-row bg-bg text-fg" {...dropTarget}>
          <If when={!narrow()}>
            <SideBar pathname={props.path.split(/[?#]/)[0]} navigate={props.navigate} isAdmin={user()?.role === "admin"} />
          </If>
          <View class="min-w-0 flex-1">
            <TopBar path={props.path} title={(key) => (key ? labels()[key] : "")} navigate={props.navigate} narrow={narrow()} onOpenMenu={() => menuOpen.set(true)} />
            {/* No <main>: web/'s top bar and page headers are <header> banners,
            which a <main> around them would make generic (events spec). */}
            <View class="min-h-0 min-w-0 flex-1">
              <Page route={props.route} path={props.path} navigate={props.navigate} narrow={narrow()} />
            </View>
            {/* Outside the page, so playback survives navigation. */}
            <PlayerDock />
          </View>
          <Sheet open={narrow() && menuOpen()} side="left" title={t("shell.nav.label")} padded={false} hideHeader widthClass="w-56" onClose={() => menuOpen.set(false)}>
            <SideBar pathname={props.path.split(/[?#]/)[0]} navigate={navigateFromDrawer} isAdmin={user()?.role === "admin"} />
          </Sheet>
          <AgentPanel />
          <UploadDialog />
          <UploadTray navigate={props.navigate} />
          {/* Last, so the toasts paint over the page. */}
          <Toaster />
        </View>
      </ViewerStack>
    </LumilioAgentStrings>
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
