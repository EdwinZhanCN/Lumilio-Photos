// web/'s MusicPlaylistAction dialog: add a track to one of the playlists
// (each add is idempotent at the playlist's revision), or Create playlist with
// a title and add it there. A playlist created before a failed add is kept, so
// trying again adds to it rather than making another.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Spinner } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import type { MusicPlaylist } from "./model";

export function AddToPlaylistDialog(props: { open: boolean; trackId: string; onClose: () => void }) {
  const playlists = signal<MusicPlaylist[] | null>(null);
  const creating = signal(false);
  const title = signal("");
  const failure = signal("");
  const busy = signal(false);
  let created: MusicPlaylist | null = null;
  const load = () =>
    void api.GET("/api/v1/music/playlists", { params: { query: { limit: 50, offset: 0 } } } as never).then(
      ({ data }) => playlists.set(((data as { items?: MusicPlaylist[] } | undefined)?.items ?? []) as MusicPlaylist[]),
      () => playlists.set([]),
    );
  load();
  async function add(id: string, revision?: number) {
    const { error, response } = await api.POST("/api/v1/music/playlists/{id}/entries", { params: { path: { id } }, body: { track_id: props.trackId, revision, idempotency_key: globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random()}` } } as never);
    if (!response.ok) throw error;
  }
  async function run(work: () => Promise<void>) {
    busy.set(true);
    failure.set("");
    try {
      await work();
      toast(t("settings.section.saved"), { tone: "success" });
      creating.set(false);
      title.set("");
      created = null;
      load();
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, t("music.loadError")));
    } finally {
      busy.set(false);
    }
  }
  const create = () =>
    run(async () => {
      if (!created) {
        const { data, error } = await api.POST("/api/v1/music/playlists", { body: { title: title().trim() } } as never);
        if (!data) throw error;
        created = data as MusicPlaylist;
      }
      await add(created.playlist_id!, (created as { revision?: number }).revision);
    });
  return (
    <Dialog
      open={props.open}
      title={creating() ? t("music.playlists.create") : t("music.playlists.addLabel")}
      onClose={() => (busy() ? undefined : props.onClose())}
      footer={
        creating()
          ? [
              <Button variant="ghost" label={t("common.back")} disabled={busy()} onPress={() => creating.set(false)} />,
              <Button variant="primary" label={t("music.playlists.create")} disabled={busy() || title().trim().length === 0} onPress={() => void create()} />,
            ]
          : [<Button variant="ghost" label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />]
      }
    >
      {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
      {creating() ? (
        <Field label={t("music.fields.playlistTitle")} maxLength={40} value={title()} onChange={title.set} autoFocus />
      ) : (
        <View class="gap-1">
          <Button variant="ghost" leadingIcon="lucide/plus" label={t("music.playlists.create")} onPress={() => creating.set(true)} />
          {playlists() === null ? (
            <Spinner label={t("common.loading")} />
          ) : (
            playlists()!.map((playlist) => (
              <View role="button" accessibilityLabel={playlist.title || t("music.playlists.untitled")} onPress={() => void run(() => add(playlist.playlist_id!, (playlist as { revision?: number }).revision))} class="rounded-md px-3 py-2">
                <Text class="text-sm text-fg">{playlist.title || t("music.playlists.untitled")}</Text>
              </View>
            ))
          )}
        </View>
      )}
    </Dialog>
  );
}
