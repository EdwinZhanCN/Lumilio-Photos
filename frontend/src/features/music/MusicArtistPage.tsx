// web/'s music artist page: the artist, Play and Shuffle (a Server queue of
// the artist's tracks), their album and track counts, the tracks, each
// playing the artist from it, and Edit artist (a rename at the artist's
// revision). The trail is Music / Artists / name.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Spinner } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { getArtist, listArtistTracks, renameArtist } from "./api";
import type { MusicArtist, MusicPlaybackSource, MusicTrack } from "./model";
import { playSource, shuffle } from "./player";
import { TrackTable } from "./MusicPage";

export function MusicArtistPage(props: { artistId: string; navigate: (path: string) => void }) {
  const artist = signal<MusicArtist | null>(null);
  const tracks = signal<MusicTrack[] | null>(null);
  const failure = signal("");
  const editing = signal(false);
  const name = signal("");
  const saving = signal(false);
  const editError = signal("");
  const fail = (error: unknown) => failure.set(localizeAPIProblem(error, t("music.loadError")));
  const load = () => {
    void getArtist(props.artistId).then((value) => artist.set(value), fail);
    void listArtistTracks(props.artistId).then((page) => tracks.set(page.items), fail);
  };
  load();
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.artists"), to: "/music" }, { label: artist()?.display_name || t("music.views.artists") }]);
  const source: MusicPlaybackSource = { kind: "query", artist_id: props.artistId, query: "" } as MusicPlaybackSource;
  const play = (selected?: MusicTrack) => void playSource(source, selected);
  async function save() {
    saving.set(true);
    editError.set("");
    try {
      await renameArtist(artist()!, name().trim());
      editing.set(false);
      toast(t("settings.section.saved"), { tone: "success" });
      load();
    } catch (error) {
      editError.set(localizeAPIProblem(error, t("music.loadError")));
    } finally {
      saving.set(false);
    }
  }
  return (
    <View class="flex-1 gap-4">
      {failure() ? (
        <Alert tone="danger">{failure()}</Alert>
      ) : !artist() ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-4">
          <View class="flex-row flex-wrap items-end gap-3">
            <View class="min-w-0 flex-1 gap-0.5">
              <Text class="text-xs text-fg-subtle">{t("music.artist.label")}</Text>
              <Heading level={1}>{artist()!.display_name}</Heading>
              <Text class="text-sm text-fg-muted">{`${t("music.columns.albums")} ${artist()!.album_count ?? 0} · ${t("music.columns.tracks")} ${artist()!.track_count ?? 0}`}</Text>
            </View>
            <Button
              variant="ghost"
              label={t("music.actions.editArtist")}
              onPress={() => {
                name.set(artist()!.display_name ?? "");
                editError.set("");
                editing.set(true);
              }}
            />
            <Button
              label={t("music.player.shuffle")}
              leadingIcon="lucide/shuffle"
              disabled={(tracks() ?? []).length === 0}
              onPress={() => {
                shuffle.set(true);
                play();
              }}
            />
            <Button variant="primary" leadingIcon="lucide/play" label={t("music.player.play")} disabled={(tracks() ?? []).length === 0} onPress={() => play()} />
          </View>
          {tracks() === null ? (
            <Spinner label={t("common.loading")} />
          ) : tracks()!.length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("music.artist.emptyTracks")}</Text>
          ) : (
            <TrackTable tracks={tracks()!} onPlay={(index) => play(tracks()![index])} onOpen={(track) => props.navigate(`/music/tracks/${track.track_id}`)} />
          )}
        </View>
      )}
      {/* Always mounted, opened by state: a removed open Dialog stayed on screen (Chromium). */}
      <Dialog
          open={editing()}
          title={t("music.actions.editArtist")}
          onClose={() => editing.set(false)}
          footer={[
            <Button variant="ghost" label={t("common.cancel")} disabled={saving()} onPress={() => editing.set(false)} />,
            <Button variant="primary" label={t("music.actions.save")} disabled={saving() || name().trim().length === 0 || name().trim() === artist()?.display_name} onPress={() => void save()} />,
          ]}
        >
          {editError() ? <Alert tone="danger">{editError()}</Alert> : null}
          <Field label={t("music.columns.artist")} value={name()} onChange={name.set} autoFocus />
        </Dialog>
    </View>
  );
}
