import { Play } from "lucide-react";
import { useSearchParams } from "react-router-dom";
import { TablePage, PageHeader } from "@/components/page";
import { Timestamp } from "@/components/ledger";
import {
  CollectionState,
  CoverTile,
  EmptyState,
  FilterChips,
  TileGrid,
  type CollectionStatus,
} from "@/components/collection";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import {
  Button,
  IconButton,
  SegmentedControl,
  TabPanel,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  Tabs,
} from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import {
  useMusicAlbums,
  useMusicArtists,
  useMusicPlaylists,
  useMusicTracks,
} from "../../api/useMusic";
import { playlistFacts } from "../../api/playlistFacts";
import Link from "../../components/MusicLink";
import MusicArtwork from "../../components/MusicArtwork";
import MusicPagination from "../../components/MusicPagination";
import MusicPlaylistAction from "../../components/MusicPlaylistAction";
import MusicSortMenu, { type MusicSortValue } from "../../components/MusicSortMenu";
import MusicTrackTable from "../../components/MusicTrackTable";
import {
  formatMusicDuration,
  type MusicAlbum,
  type MusicArtist,
  type MusicPlaybackSource,
  type MusicPlaylist,
  type MusicTrack,
  type MusicView,
} from "../../model/music";
import { useMusicPlayer } from "../../state/MusicPlayerProvider";

const PAGE_SIZE = 50;
const views: MusicView[] = ["playlists", "albums", "artists", "tracks"];

function readView(value: string | null): MusicView {
  return views.includes(value as MusicView) ? (value as MusicView) : "playlists";
}

function sourceFor(
  query: string,
  likedOnly: boolean,
  sort: MusicPlaybackSource["sort"],
): MusicPlaybackSource {
  return { kind: "query", query, liked_only: likedOnly, sort };
}

type QueryLike = {
  isPending: boolean;
  isError: boolean;
  refetch: () => unknown;
};

function statusOf(query: QueryLike, count: number, filtered: boolean): CollectionStatus {
  if (query.isPending) return "loading";
  if (query.isError) return "error";
  if (count > 0) return "ready";
  return filtered ? "filtered-empty" : "empty";
}

/**
 * The Music page: Table grammar. Playlists, Albums, Artists, and Tracks are
 * tabs under the header; the active tab is the `view` URL parameter and the
 * top-bar search arrives as `q`.
 */
export default function MusicLibraryFlow() {
  const { t } = useI18n();
  const [searchParams, setSearchParams] = useSearchParams();
  const { playSource } = useMusicPlayer();
  const view = readView(searchParams.get("view"));
  const query = searchParams.get("q") ?? "";
  const sort = (searchParams.get("sort") ?? "") as MusicSortValue;
  const favoritesOnly = searchParams.get("favorites") === "1";
  const likedOnly = searchParams.get("liked") === "1";
  const offsetValue = Number(searchParams.get("offset") ?? 0);
  const offset = Number.isSafeInteger(offsetValue) && offsetValue >= 0 ? offsetValue : 0;
  useBreadcrumbs([{ label: t("sidebar.home", "Home"), to: "/" }, { label: t("music.title") }]);

  const tracksQuery = useMusicTracks({
    query,
    sort,
    likedOnly,
    limit: PAGE_SIZE,
    offset,
    enabled: view === "tracks",
  });
  const likedQuery = useMusicTracks({ limit: 1, likedOnly: true, enabled: view === "playlists" });
  const albumsQuery = useMusicAlbums({
    query,
    favoritesOnly,
    limit: PAGE_SIZE,
    offset,
    enabled: view === "albums",
  });
  const artistsQuery = useMusicArtists({
    query,
    favoritesOnly,
    limit: PAGE_SIZE,
    offset,
    enabled: view === "artists",
  });
  const playlistsQuery = useMusicPlaylists({
    limit: PAGE_SIZE,
    offset,
    enabled: view === "playlists",
  });

  const tracks = tracksQuery.data?.items ?? [];
  const albums = albumsQuery.data?.items ?? [];
  const artists = artistsQuery.data?.items ?? [];
  const needle = query.trim().toLocaleLowerCase();
  const playlists = (playlistsQuery.data?.items ?? []).filter(
    (playlist) => !needle || (playlist.title ?? "").toLocaleLowerCase().includes(needle),
  );

  const updateParams = (changes: Record<string, string | undefined>) => {
    const next = new URLSearchParams(searchParams);
    next.delete("offset");
    for (const [key, value] of Object.entries(changes)) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    setSearchParams(next);
  };
  const changeView = (next: string) => {
    const params = new URLSearchParams();
    params.set("view", next);
    if (query) params.set("q", query);
    setSearchParams(params);
  };
  const clearFilters = () =>
    updateParams({ q: undefined, liked: undefined, favorites: undefined, sort: undefined });

  const activeQuery =
    view === "tracks"
      ? tracksQuery
      : view === "artists"
        ? artistsQuery
        : view === "playlists"
          ? playlistsQuery
          : albumsQuery;
  const total = activeQuery.data?.total ?? 0;
  const hasCount = view !== "playlists" && !activeQuery.isPending && !activeQuery.isError;

  const favouriteFilter = (active: boolean, key: "liked" | "favorites", label: string) => (
    <SegmentedControl
      size="sm"
      aria-label={t("music.filter.label", "Filter music")}
      value={active ? "favorites" : "all"}
      onValueChange={(value) => updateParams({ [key]: value === "favorites" ? "1" : undefined })}
      options={[
        { value: "all", label: t("music.filter.all", "All") },
        { value: "favorites", label },
      ]}
    />
  );

  const actions =
    view === "tracks" ? (
      <>
        <MusicSortMenu
          sort={sort}
          onSortChange={(value) => updateParams({ sort: value || undefined })}
        />
        {favouriteFilter(likedOnly, "liked", t("music.filter.liked", "Liked"))}
        <Button
          variant="ink"
          leadingIcon={<Play />}
          disabled={tracks.length === 0}
          onClick={() => void playSource(sourceFor(query, likedOnly, sort || undefined))}
        >
          {t("music.actions.playAll", "Play all")}
        </Button>
      </>
    ) : view === "albums" || view === "artists" ? (
      favouriteFilter(favoritesOnly, "favorites", t("music.filter.favorites", "Favorites"))
    ) : (
      <MusicPlaylistAction variant="ink" />
    );

  const filtered = Boolean(query) || (view === "tracks" ? likedOnly : favoritesOnly);
  const filteredEmpty = {
    onClear: clearFilters,
    title: t("music.filtered.title", "Nothing matches"),
    sentence: t(
      "music.filtered.sentence",
      "Nothing in this view matches the search or the filter.",
    ),
  };
  const error = (query: QueryLike) => ({
    message: t("music.loadError", "Music could not be loaded."),
    onRetry: () => void query.refetch(),
  });

  return (
    <TablePage
      header={
        <PageHeader
          title={t("music.title")}
          count={hasCount ? total : undefined}
          actions={actions}
        />
      }
      toolbar={
        <div className="flex flex-col gap-3">
          <Tabs
            idPrefix="music"
            aria-label={t("music.navigation", "Music sections")}
            value={view}
            onValueChange={changeView}
            tabs={[
              { value: "playlists", label: t("music.views.playlists", "Playlists") },
              { value: "albums", label: t("music.views.albums", "Albums") },
              { value: "artists", label: t("music.views.artists", "Artists") },
              { value: "tracks", label: t("music.views.tracks", "Tracks") },
            ]}
          />
          <FilterChips
            chips={
              query
                ? [
                    {
                      key: "q",
                      label: t("music.filter.query", "Matching “{{query}}”", { query }),
                      removeLabel: t("music.filter.removeQuery", "Remove filter: {{query}}", {
                        query,
                      }),
                      onRemove: () => updateParams({ q: undefined }),
                    },
                  ]
                : []
            }
          />
        </div>
      }
    >
      <TabPanel idPrefix="music" value="playlists" active={view}>
        <CollectionState
          status={playlistsQuery.isPending ? "loading" : playlistsQuery.isError ? "error" : "ready"}
          empty={null}
          error={error(playlistsQuery)}
        >
          <PlaylistsTable
            playlists={playlists}
            likedTotal={likedQuery.data?.total}
            likedPending={likedQuery.isPending}
            showLiked={!needle}
            filteredOut={Boolean(needle) && playlists.length === 0}
            onClear={clearFilters}
          />
        </CollectionState>
      </TabPanel>

      <TabPanel idPrefix="music" value="albums" active={view}>
        <CollectionState
          status={statusOf(albumsQuery, albums.length, filtered)}
          empty={
            <EmptyState
              icon="music"
              title={t("music.albums.emptyTitle", "No Music Albums yet")}
              sentence={t(
                "music.albums.emptyDescription",
                "Music Albums appear when imported tags provide release information.",
              )}
            />
          }
          filteredEmpty={filteredEmpty}
          error={error(albumsQuery)}
        >
          <AlbumsGrid albums={albums} />
        </CollectionState>
      </TabPanel>

      <TabPanel idPrefix="music" value="artists" active={view}>
        <CollectionState
          status={statusOf(artistsQuery, artists.length, filtered)}
          empty={
            <EmptyState
              icon="music"
              title={t("music.artists.emptyTitle", "No Artists yet")}
              sentence={t(
                "music.artists.emptyDescription",
                "Artist credits are collected from your local audio metadata.",
              )}
            />
          }
          filteredEmpty={filteredEmpty}
          error={error(artistsQuery)}
        >
          <ArtistsTable artists={artists} />
        </CollectionState>
      </TabPanel>

      <TabPanel idPrefix="music" value="tracks" active={view}>
        <CollectionState
          status={statusOf(tracksQuery, tracks.length, filtered)}
          empty={
            <EmptyState
              icon="music"
              title={t("music.tracks.emptyTitle", "No Tracks yet")}
              sentence={t(
                "music.tracks.emptyDescription",
                "Audio Assets you add to a Repository appear here as Tracks.",
              )}
            />
          }
          filteredEmpty={filteredEmpty}
          error={error(tracksQuery)}
        >
          <MusicTrackTable
            tracks={tracks as MusicTrack[]}
            source={sourceFor(query, likedOnly, sort || undefined)}
            indexOffset={offset}
          />
        </CollectionState>
      </TabPanel>

      {total > PAGE_SIZE ? (
        <MusicPagination
          offset={offset}
          pageSize={PAGE_SIZE}
          total={total}
          isFetching={activeQuery.isFetching}
          onPrevious={() => updateParams({ offset: String(Math.max(0, offset - PAGE_SIZE)) })}
          onNext={() => updateParams({ offset: String(offset + PAGE_SIZE) })}
        />
      ) : null}
    </TablePage>
  );
}

function AlbumsGrid({ albums }: { albums: MusicAlbum[] }) {
  const { t } = useI18n();
  const { playSource } = useMusicPlayer();
  return (
    <TileGrid aria-label={t("music.views.albums", "Albums")}>
      {albums.map((album) => {
        const title = album.title || t("music.album.untitled", "Untitled album");
        return (
          <div role="listitem" key={album.album_id}>
            <CoverTile
              to={`/music/albums/${album.album_id}`}
              cover={<MusicArtwork size="cover" assetId={album.cover_asset_id} alt="" />}
              title={title}
              caption={
                album.artists?.map((artist) => artist.display_name).join(", ") ||
                t("music.unknownArtist", "Unknown artist")
              }
              action={
                <IconButton
                  onMedia
                  className="bg-scrim"
                  label={t("music.player.playNamed", "Play {{title}}", { title })}
                  icon={<Play fill="currentColor" />}
                  onClick={() => void playSource({ kind: "album", id: album.album_id })}
                />
              }
            />
          </div>
        );
      })}
    </TileGrid>
  );
}

function ArtistsTable({ artists }: { artists: MusicArtist[] }) {
  const { t } = useI18n();
  return (
    <Table aria-label={t("music.views.artists", "Artists")}>
      <TableHead>
        <TableRow>
          <TableHeaderCell>{t("music.columns.artist", "Artist")}</TableHeaderCell>
          <TableHeaderCell align="right" width={96}>
            {t("music.columns.albums", "Albums")}
          </TableHeaderCell>
          <TableHeaderCell align="right" width={96}>
            {t("music.columns.tracks", "Tracks")}
          </TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {artists.map((artist) => (
          <TableRow key={artist.artist_id}>
            <TableCell className="font-medium">
              <Link className="hover:underline" to={`/music/artists/${artist.artist_id}`}>
                {artist.display_name || t("music.unknownArtist", "Unknown artist")}
              </Link>
            </TableCell>
            <TableCell numeric muted zero={!artist.album_count}>
              {(artist.album_count ?? 0).toLocaleString()}
            </TableCell>
            <TableCell numeric muted zero={!artist.track_count}>
              {(artist.track_count ?? 0).toLocaleString()}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function PlaylistsTable({
  playlists,
  likedTotal,
  likedPending,
  showLiked,
  filteredOut,
  onClear,
}: {
  playlists: MusicPlaylist[];
  likedTotal?: number;
  likedPending: boolean;
  showLiked: boolean;
  filteredOut: boolean;
  onClear: () => void;
}) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col gap-3">
      <Table aria-label={t("music.views.playlists", "Playlists")}>
        <TableHead>
          <TableRow>
            <TableHeaderCell>{t("music.columns.name", "Name")}</TableHeaderCell>
            <TableHeaderCell align="right" width={96}>
              {t("music.columns.tracks", "Tracks")}
            </TableHeaderCell>
            <TableHeaderCell align="right" width={112}>
              {t("music.columns.totalTime", "Total time")}
            </TableHeaderCell>
            <TableHeaderCell align="right" width={128}>
              {t("music.columns.updated", "Updated")}
            </TableHeaderCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {showLiked ? (
            <TableRow>
              <TableCell className="font-medium">
                <Link className="hover:underline" to="/music?view=tracks&liked=1">
                  {t("music.quickStart.liked", "Liked tracks")}
                </Link>
              </TableCell>
              <TableCell numeric muted zero={!likedTotal}>
                {likedPending ? "—" : (likedTotal ?? 0).toLocaleString()}
              </TableCell>
              <TableCell numeric muted zero>
                —
              </TableCell>
              <TableCell numeric muted zero>
                —
              </TableCell>
            </TableRow>
          ) : null}
          {playlists.map((playlist) => {
            const facts = playlistFacts(playlist);
            return (
              <TableRow key={playlist.playlist_id}>
                <TableCell className="font-medium">
                  <Link className="hover:underline" to={`/music/playlists/${playlist.playlist_id}`}>
                    {playlist.title || t("music.playlists.untitled", "Untitled playlist")}
                  </Link>
                </TableCell>
                <TableCell numeric muted zero={facts.trackCount === 0}>
                  {facts.trackCount.toLocaleString()}
                </TableCell>
                <TableCell numeric muted zero={facts.totalSeconds === null}>
                  {facts.totalSeconds === null ? "—" : formatMusicDuration(facts.totalSeconds)}
                </TableCell>
                <TableCell numeric muted>
                  <Timestamp value={facts.updatedAt} />
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
      {filteredOut ? (
        <div className="flex items-center gap-3">
          <p className="text-body text-fg-muted">
            {t("music.filtered.sentence", "Nothing in this view matches the search or the filter.")}
          </p>
          <Button size="sm" onClick={onClear}>
            {t("collectionState.filteredEmpty.clear", "Clear filters")}
          </Button>
        </div>
      ) : null}
      {showLiked && playlists.length === 0 ? (
        <p className="text-body text-fg-muted">
          {t(
            "music.playlists.emptyDescription",
            "Create a playlist to keep a listening order independent from your queue.",
          )}
        </p>
      ) : null}
    </div>
  );
}
