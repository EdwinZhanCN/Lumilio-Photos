// web/'s MusicLibraryFlow on the Table grammar: Playlists (a table whose
// names are links, with Liked tracks first), Albums (cover tiles with a Play
// action), Artists (a table) and Tracks (the shared TrackTable), as tabs under
// the header, through CollectionState. The tab is the `view` URL parameter
// and the top-bar search arrives as `q`.
import { computed, effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, FilterChips, Icon, IconButton, Link } from "lumilio-ui";
import { PageHeader, TablePage } from "../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList, type CollectionStatus } from "../../components/collection";
import { SegmentedControl, Table, TableBody, TableCell, TableHead, TableHeaderCell, TableRow, Tabs } from "lumilio-ui/controls";
import { Timestamp } from "../../components/ledger";
import { assetUrls } from "../../lib/assets";
import { onLibraryChange } from "../../lib/libraryVersion";
import { AddToPlaylistDialog } from "./AddToPlaylistDialog";
import { PAGE_SIZE, listPlaylists, listAlbums, listArtists, listTracks } from "./api";
import { formatMusicDuration, type MusicPlaylist, type MusicAlbum, type MusicArtist, type MusicTrack } from "./model";
import { MusicPagination } from "./MusicParts";
import { playSource } from "./player";
import { SortMenu, type MusicSortValue } from "./SortMenu";
import { TrackTable } from "./TrackTable";

type LibraryView = "playlists" | "tracks" | "albums" | "artists";

/** A row's name as web/'s link: `fg`, medium weight. */
function NameLink(props: { label: string; onPress: () => void }) {
  return (
    <Link label={props.label} onPress={props.onPress} class="min-w-0 self-start">
      <Text class="truncate text-sm font-medium text-fg">{props.label}</Text>
    </Link>
  );
}

// Liked tracks is no playlist the Server keeps: it has neither a length nor a
// time of last change, and draws dashes, as a playlist does whose tracks do
// not all say how long they are.
function PlaylistRow(props: { title: string; count: number | null; seconds?: number; updatedAt?: string; onOpen: () => void }) {
  return (
    <TableRow>
      <TableCell>
        <NameLink label={props.title} onPress={props.onOpen} />
      </TableCell>
      <TableCell width={96} numeric muted zero={!props.count}>
        {props.count === null ? "—" : props.count.toLocaleString()}
      </TableCell>
      <TableCell width={112} numeric muted zero={!props.seconds}>
        {props.seconds ? formatMusicDuration(props.seconds) : "—"}
      </TableCell>
      <TableCell width={128} numeric muted zero={!props.updatedAt}>
        {props.updatedAt ? <Timestamp value={props.updatedAt} /> : "—"}
      </TableCell>
    </TableRow>
  );
}

export function MusicPage(props: { path: string; navigate: (path: string) => void }) {
  const params = computed(() => new URLSearchParams(props.path.split("?")[1] ?? ""));
  const view = computed<LibraryView>(() => {
    const tab = params().get("view");
    return tab === "albums" || tab === "artists" || tab === "tracks" ? tab : "playlists";
  });
  const query = () => params().get("q")?.trim() ?? "";
  const switchView = (tab: string) => {
    const next = new URLSearchParams({ view: tab });
    if (query()) next.set("q", query());
    props.navigate(`/music?${next}`);
  };
  const offset = () => {
    const raw = Number(params().get("offset"));
    return Number.isSafeInteger(raw) && raw >= 0 ? raw : 0;
  };
  const sort = () => (params().get("sort") || "") as MusicSortValue;
  const filter = () => (view() === "tracks" ? "liked" : "favorites");
  const filtered = () => params().get(filter()) === "1";
  const update = (changes: Record<string, string>) => {
    const next = new URLSearchParams(params().toString());
    next.delete("offset");
    for (const [key, value] of Object.entries(changes)) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    props.navigate(`/music?${next}`);
  };
  // web/'s clearFilters: the search, the liked and favourite filters and the sort.
  const clearFilters = () => update({ q: "", liked: "", favorites: "", sort: "" });
  const source = () => ({ kind: "query" as const, query: query(), liked_only: filtered(), sort: sort() || undefined });
  const creating = signal(false);
  const playlists = signal<MusicPlaylist[]>([]);
  const liked = signal<number | null>(null);
  const tracks = signal<MusicTrack[]>([]);
  const albums = signal<MusicAlbum[]>([]);
  const artists = signal<MusicArtist[]>([]);
  const total = signal<number | undefined>(undefined);
  const failed = signal(false);
  let request = 0;
  /** `again` reads the same page again behind what is shown, which stays after a failure too. */
  async function load(again = false) {
    const mine = ++request;
    const tab = view();
    const search = query();
    if (!again) {
      failed.set(false);
      total.set(undefined);
    }
    try {
      if (tab === "playlists") {
        liked.set(null);
        void listTracks(0, "", "", true, 1).then(
          (page) => {
            if (mine === request) liked.set(page.total);
          },
          () => undefined,
        );
        const page = await listPlaylists(offset());
        if (mine !== request) return;
        playlists.set(page.items.filter((item) => !search || (item.title ?? "").toLowerCase().includes(search.toLowerCase())));
        total.set(page.total);
      } else if (tab === "tracks") {
        const page = await listTracks(offset(), sort(), search, filtered());
        if (mine !== request) return;
        tracks.set(page.items);
        total.set(page.total);
      } else if (tab === "albums") {
        const page = await listAlbums(offset(), search, filtered());
        if (mine !== request) return;
        albums.set(page.items);
        total.set(page.total);
      } else {
        const page = await listArtists(offset(), search, filtered());
        if (mine !== request) return;
        artists.set(page.items);
        total.set(page.total);
      }
    } catch {
      if (mine === request && !again) failed.set(true);
    }
  }
  // The route decides what to load; the load itself (which writes state)
  // runs after the effect, never inside it.
  effect(() => {
    void [view(), query(), offset(), sort(), filtered()];
    queueMicrotask(() => void load());
  });
  onLibraryChange(() => void load(total() !== undefined));
  const shown = () => (view() === "tracks" ? tracks().length : view() === "albums" ? albums().length : artists().length);
  // web/'s statusOf; Playlists is never empty: Liked tracks heads it.
  const status = (): CollectionStatus =>
    failed() ? "error" : total() === undefined ? "loading" : view() === "playlists" || shown() > 0 ? "ready" : query() || filtered() ? "filtered-empty" : "empty";
  const empty = () =>
    view() === "tracks"
      ? { title: t("music.tracks.emptyTitle"), sentence: t("music.tracks.emptyDescription") }
      : view() === "albums"
        ? { title: t("music.albums.emptyTitle"), sentence: t("music.albums.emptyDescription") }
        : { title: t("music.artists.emptyTitle"), sentence: t("music.artists.emptyDescription") };
  const credits = (album: MusicAlbum) => (album.artists ?? []).map((credit) => credit.display_name).join(", ") || t("music.unknownArtist");
  const favouriteFilter = () => (
    <SegmentedControl
      size="sm"
      label={t("music.filter.label")}
      value={filtered() ? "favorites" : "all"}
      options={[
        { value: "all", title: t("music.filter.all") },
        { value: "favorites", title: view() === "tracks" ? t("music.filter.liked") : t("music.filter.favorites") },
      ]}
      onChange={(value) => update({ [filter()]: value === "favorites" ? "1" : "" })}
    />
  );
  return (
    <TablePage
      header={
        <PageHeader
          title={t("music.title")}
          count={view() === "playlists" || failed() ? undefined : total()}
          actions={
            <>
              <If when={view() === "playlists"}>
                <Button variant="primary" size="sm" leadingIcon="lucide/plus" label={t("music.playlists.new")} onPress={() => creating.set(true)} />
              </If>
              <If when={view() === "tracks"}>
                <SortMenu sort={sort()} onSortChange={(value) => update({ sort: value })} />
              </If>
              <If when={view() !== "playlists"}>{favouriteFilter()}</If>
              <If when={view() === "tracks"}>
                <Button variant="primary" leadingIcon="lucide/play" label={t("music.actions.playAll")} disabled={tracks().length === 0} onPress={() => void playSource(source())} />
              </If>
            </>
          }
        />
      }
      toolbar={
        <View class="gap-3">
          <Tabs
            label={t("music.navigation")}
            value={view()}
            onChange={switchView}
            options={[
              { value: "playlists", title: t("music.views.playlists") },
              { value: "albums", title: t("music.views.albums") },
              { value: "artists", title: t("music.views.artists") },
              { value: "tracks", title: t("music.views.tracks") },
            ]}
          />
          <If when={query()}>
            <FilterChips
              chips={[{ key: "q", label: t("music.filter.query", { query: query() }), removeLabel: t("music.filter.removeQuery", { query: query() }), onRemove: () => update({ q: "" }) }]}
            />
          </If>
        </View>
      }
    >
      <If when={creating()}>
        <AddToPlaylistDialog open onCreated={() => void load()} onClose={() => creating.set(false)} />
      </If>
      <CollectionState
        status={status()}
        empty={<EmptyState icon="music" part="music" title={empty().title} sentence={empty().sentence} />}
        filteredEmpty={{ onClear: clearFilters, title: t("music.filtered.title"), sentence: t("music.filtered.sentence") }}
        error={{ message: t("music.loadError"), onRetry: () => void load() }}
      >
        <If when={view() === "playlists"}>
          <View class="gap-3">
            <Table label={t("music.views.playlists")}>
              <TableHead>
                <TableRow header>
                  <TableHeaderCell>{t("music.columns.name")}</TableHeaderCell>
                  <TableHeaderCell align="right" width={96}>
                    {t("music.columns.tracks")}
                  </TableHeaderCell>
                  <TableHeaderCell align="right" width={112}>
                    {t("music.columns.totalTime")}
                  </TableHeaderCell>
                  <TableHeaderCell align="right" width={128}>
                    {t("music.columns.updated")}
                  </TableHeaderCell>
                </TableRow>
              </TableHead>
              <TableBody>
                <If when={!query()}>
                  <PlaylistRow title={t("music.quickStart.liked")} count={liked()} onOpen={() => props.navigate("/music?view=tracks&liked=1")} />
                </If>
                <Each of={playlists()} key={(item) => item.playlist_id}>
                  {(item) => (
                    <PlaylistRow
                      title={item().title || t("music.playlists.untitled")}
                      count={item().entry_count ?? 0}
                      seconds={item().duration_seconds}
                      updatedAt={item().updated_at}
                      onOpen={() => props.navigate(`/music/playlists/${item().playlist_id}`)}
                    />
                  )}
                </Each>
              </TableBody>
            </Table>
            <If when={Boolean(query()) && playlists().length === 0}>
              <View class="flex-row items-center gap-3">
                <Text class="text-sm text-fg-muted">{t("music.filtered.sentence")}</Text>
                <Button size="sm" label={t("collectionState.filteredEmpty.clear")} onPress={clearFilters} />
              </View>
            </If>
            <If when={!query() && playlists().length === 0}>
              <Text class="text-sm text-fg-muted">{t("music.playlists.emptyDescription")}</Text>
            </If>
          </View>
        </If>
        <If when={view() === "tracks"}>
          <TrackTable tracks={tracks()} source={source()} indexOffset={offset()} navigate={props.navigate} onChanged={() => void load()} />
        </If>
        <If when={view() === "albums"}>
          {/* A page of albums (MusicPagination below), in the page's scroll. */}
          <TileList label={t("music.views.albums")} testID="music-albums-grid" each={albums()} keyOf={(album) => album.album_id}>
            {(album) => (
              <CoverTile
                onPress={() => props.navigate(`/music/albums/${album().album_id}`)}
                cover={album().cover_asset_id ? assetUrls.thumbnail(album().cover_asset_id!, "medium") : undefined}
                title={album().title || t("music.album.untitled")}
                caption={credits(album())}
                action={
                  // web/'s Play over the artwork sits on a `scrim` so it reads on any picture.
                  <View class="rounded-md bg-scrim">
                    <IconButton
                      onMedia
                      label={t("music.player.playNamed", { title: album().title || t("music.album.untitled") })}
                      icon={<Icon name="lucide/play" />}
                      onPress={() => void playSource({ kind: "album", id: album().album_id })}
                    />
                  </View>
                }
              />
            )}
          </TileList>
        </If>
        <If when={view() === "artists"}>
          <Table label={t("music.views.artists")}>
            <TableHead>
              <TableRow header>
                <TableHeaderCell>{t("music.columns.artist")}</TableHeaderCell>
                <TableHeaderCell align="right" width={96}>
                  {t("music.columns.albums")}
                </TableHeaderCell>
                <TableHeaderCell align="right" width={96}>
                  {t("music.columns.tracks")}
                </TableHeaderCell>
              </TableRow>
            </TableHead>
            <TableBody>
              <Each of={artists()} key={(artist) => artist.artist_id}>
                {(artist) => (
                  <TableRow>
                    <TableCell>
                      <NameLink label={artist().display_name || t("music.unknownArtist")} onPress={() => props.navigate(`/music/artists/${artist().artist_id}`)} />
                    </TableCell>
                    <TableCell width={96} numeric muted zero={!artist().album_count}>
                      {(artist().album_count ?? 0).toLocaleString()}
                    </TableCell>
                    <TableCell width={96} numeric muted zero={!artist().track_count}>
                      {(artist().track_count ?? 0).toLocaleString()}
                    </TableCell>
                  </TableRow>
                )}
              </Each>
            </TableBody>
          </Table>
        </If>
      </CollectionState>
      <If when={(total() ?? 0) > PAGE_SIZE || offset() > 0}>
        <MusicPagination
          offset={offset()}
          pageSize={PAGE_SIZE}
          total={total() ?? 0}
          busy={total() === undefined}
          onPrevious={() => update({ offset: String(Math.max(0, offset() - PAGE_SIZE)) })}
          onNext={() => update({ offset: String(offset() + PAGE_SIZE) })}
        />
      </If>
    </TablePage>
  );
}
