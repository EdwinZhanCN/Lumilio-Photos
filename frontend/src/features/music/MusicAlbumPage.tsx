// web/'s music album page (first slice): the album's title and artists, Play
// album (a Server playback session of the album), and its tracks by disc and
// number, each playing the album from it. The trail is Music / Albums / title.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Heading, Spinner } from "lumilio-ui";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../lib/problem";
import { getAlbum } from "./api";
import { sortMusicTracks, type MusicAlbum } from "./model";
import { playSource } from "./player";
import { TrackTable } from "./MusicPage";

export function MusicAlbumPage(props: { albumId: string; navigate: (path: string) => void }) {
  const album = signal<MusicAlbum | null>(null);
  const failure = signal("");
  void getAlbum(props.albumId).then((value) => album.set(value), (error) => failure.set(localizeAPIProblem(error, t("music.loadError"))));
  const title = () => album()?.title || t("music.album.untitled");
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.albums"), to: "/music" }, { label: album() ? title() : t("music.album.label") }]);
  const tracks = () => sortMusicTracks(album()?.tracks ?? [], "track");
  const play = (index = 0) => void playSource({ kind: "album", id: props.albumId }, tracks()[index]);
  return (
    <View class="flex-1 gap-4">
      {failure() ? (
        <Alert tone="danger">{failure()}</Alert>
      ) : !album() ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-4">
          <View class="flex-row items-end gap-3">
            <View class="min-w-0 flex-1 gap-0.5">
              <Text class="text-xs text-fg-subtle">{t("music.album.label")}</Text>
              <Heading level={1}>{title()}</Heading>
              <Text class="text-sm text-fg-muted">{(album()!.artists ?? []).map((credit) => credit.display_name).join(", ") || t("music.unknownArtist")}</Text>
            </View>
            <Button variant="primary" leadingIcon="lucide/play" label={t("music.actions.playAlbum")} disabled={tracks().length === 0} onPress={() => play(0)} />
          </View>
          {tracks().length === 0 ? <Text class="text-sm text-fg-muted">{t("music.album.emptyTracks")}</Text> : <TrackTable tracks={tracks()} numbered onPlay={play} onOpen={(track) => props.navigate(`/music/tracks/${track.track_id}`)} />}
        </View>
      )}
    </View>
  );
}
