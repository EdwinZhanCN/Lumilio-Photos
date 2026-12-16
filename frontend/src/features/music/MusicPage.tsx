// web/'s Music library (first slice): Tracks, Albums and Artists. A track
// plays the listed tracks from it; an album or an artist opens its page.
// Not yet here: the overview, playlists, sorting menus, likes and ratings.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Empty, Heading, Icon, IconButton, Spinner } from "lumilio-ui";
import { SegmentedControl } from "lumilio-ui/controls";
import { localizeAPIProblem } from "../../lib/problem";
import { listAlbums, listArtists, listTracks } from "./api";
import { formatMusicDuration, trackAlbum, trackArtist, trackTitle, type MusicAlbum, type MusicArtist, type MusicTrack } from "./model";
import { playTracks } from "./player";

type View_ = "tracks" | "albums" | "artists";

/** Tracks as a table; a title plays from it, and Track details (web/'s row menu item) opens the track. */
export function TrackTable(props: { tracks: MusicTrack[]; onPlay: (index: number) => void; numbered?: boolean; onOpen?: (track: MusicTrack) => void }) {
  return (
    <View role="table" accessibilityLabel={t("music.views.tracks")} class="overflow-hidden rounded-lg border border-border">
      <View role="row" class="flex-row items-center gap-4 bg-bg-sunken px-3.5 py-2">
        {props.numbered ? <View role="columnheader" class="w-8"><Text class="text-xs text-fg-subtle">{t("music.columns.number")}</Text></View> : null}
        <View role="columnheader" class="min-w-0 flex-1"><Text class="text-xs text-fg-subtle">{t("music.columns.track")}</Text></View>
        <View role="columnheader" class="w-48"><Text class="text-xs text-fg-subtle">{t("music.columns.artist")}</Text></View>
        <View role="columnheader" class="w-16 items-end"><Text class="text-xs text-fg-subtle">{t("music.columns.time")}</Text></View>
      </View>
      {props.tracks.map((track, index) => (
        <View role="row" class="flex-row items-center gap-4 border-t border-border px-3.5 py-2">
          {props.numbered ? <View role="cell" class="w-8"><Text class="text-sm text-fg-subtle">{track.track_number ? String(track.track_number) : "—"}</Text></View> : null}
          <View role="cell" class="min-w-0 flex-1">
            <View role="button" accessibilityLabel={t("music.player.playNamed", { title: trackTitle(track) })} onPress={() => props.onPlay(index)}>
              <Text class="text-sm font-medium text-fg">{trackTitle(track)}</Text>
            </View>
            {props.numbered ? null : <Text class="text-xs text-fg-muted">{trackAlbum(track)}</Text>}
          </View>
          <View role="cell" class="w-48"><Text class="text-sm text-fg-muted">{trackArtist(track)}</Text></View>
          <View role="cell" class="w-16 items-end"><Text class="text-sm text-fg-muted">{formatMusicDuration(track.duration)}</Text></View>
          {props.onOpen ? (
            <View role="cell" class="w-8">
              <IconButton label={`${t("music.track.details")}: ${trackTitle(track)}`} icon={<Icon name="lucide/info" />} onPress={() => props.onOpen!(track)} />
            </View>
          ) : null}
        </View>
      ))}
    </View>
  );
}

export function MusicPage(props: { navigate: (path: string) => void }) {
  const view = signal<View_>("tracks");
  const tracks = signal<MusicTrack[] | null>(null);
  const albums = signal<MusicAlbum[] | null>(null);
  const artists = signal<MusicArtist[] | null>(null);
  const failure = signal("");
  const fail = (error: unknown) => failure.set(localizeAPIProblem(error, t("music.loadError")));
  const load = () => {
    failure.set("");
    if (view() === "tracks") void listTracks(0, "track").then((page) => tracks.set(page.items), fail);
    else if (view() === "albums") void listAlbums().then((page) => albums.set(page.items), fail);
    else void listArtists().then((page) => artists.set(page.items), fail);
  };
  load();
  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-3">
        <View class="flex-1">
          <Heading level={1}>{t("music.title")}</Heading>
        </View>
        <SegmentedControl
          label={t("music.title")}
          value={view()}
          onChange={(value) => {
            view.set(value as View_);
            load();
          }}
          options={[
            { value: "tracks", title: t("music.views.tracks") },
            { value: "albums", title: t("music.views.albums") },
            { value: "artists", title: t("music.views.artists") },
          ]}
        />
      </View>
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : view() === "tracks" ? (
        tracks() === null ? (
          <Spinner label={t("common.loading")} />
        ) : tracks()!.length === 0 ? (
          <Empty icon="audio" title={t("music.tracks.emptyTitle")} description={t("music.tracks.emptyDescription")} />
        ) : (
          <TrackTable tracks={tracks()!} onPlay={(index) => playTracks(tracks()!.slice(0, 100), index)} onOpen={(track) => props.navigate(`/music/tracks/${track.track_id}`)} />
        )
      ) : view() === "albums" ? (
        albums() === null ? (
          <Spinner label={t("common.loading")} />
        ) : albums()!.length === 0 ? (
          <Empty icon="audio" title={t("music.albums.emptyTitle")} description={t("music.albums.emptyDescription")} />
        ) : (
          <View accessibilityLabel={t("music.views.albums")} class="flex-row flex-wrap gap-4">
            {albums()!.map((album) => (
              <View role="link" accessibilityLabel={album.title || t("music.album.untitled")} onPress={() => props.navigate(`/music/albums/${album.album_id}`)} class="w-40 gap-1">
                <View class="size-40 items-center justify-center rounded-md bg-bg-sunken">
                  <Text class="text-2xl text-fg-subtle">♪</Text>
                </View>
                <Text class="text-sm font-medium text-fg">{album.title || t("music.album.untitled")}</Text>
                <Text class="text-xs text-fg-muted">{(album.artists ?? []).map((credit) => credit.display_name).join(", ") || t("music.unknownArtist")}</Text>
              </View>
            ))}
          </View>
        )
      ) : artists() === null ? (
        <Spinner label={t("common.loading")} />
      ) : artists()!.length === 0 ? (
        <Empty icon="audio" title={t("music.artists.emptyTitle")} description={t("music.artists.emptyDescription")} />
      ) : (
        <View accessibilityLabel={t("music.views.artists")} class="gap-1">
          {artists()!.map((artist) => (
            <View role="link" accessibilityLabel={artist.display_name} onPress={() => props.navigate(`/music/artists/${artist.artist_id}`)} class="rounded-md px-2 py-1.5">
              <Text class="text-sm text-fg">{artist.display_name}</Text>
            </View>
          ))}
        </View>
      )}
    </View>
  );
}
