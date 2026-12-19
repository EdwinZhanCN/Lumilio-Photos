// web/'s MusicPlaylistDialog (MusicPlaylistAction): Create playlist with a
// title, or add one track to one of the playlists, twenty at a time, creating
// one on the way (each add is idempotent at the playlist's revision). A
// playlist created before a failed add is kept, so trying again adds to it
// rather than making another. Mount it for each opening: it starts afresh.
import { resource, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Pressable, Spinner } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Dialog } from "lumilio-ui/overlays";
import { api } from "../../lib/session";
import type { MusicPlaylist } from "./model";
import { musicFeedback } from "./MusicParts";

const PAGE = 20;

export function AddToPlaylistDialog(props: { open: boolean; trackId?: string; onCreated?: () => void; onClose: () => void }) {
  const offset = signal(0);
  const title = signal("");
  // Read once: a dialog opened for no track starts on Create playlist.
  const creating = signal(!untracked(() => props.trackId));
  const feedback = musicFeedback();
  let created: MusicPlaylist | null = null;
  const createdOnce = signal(false);
  const playlists = resource(
    () => (props.open && props.trackId && !creating() ? { from: offset() } : null),
    async ({ from }) => {
      const { data, error } = await api.GET("/api/v1/music/playlists", { params: { query: { limit: PAGE, offset: from } } });
      if (!data) throw error ?? new Error("playlists failed");
      return data.items ?? [];
    },
  );
  async function add(id: string, revision?: number) {
    const { error, response } = await api.POST("/api/v1/music/playlists/{id}/entries", {
      params: { path: { id } },
      body: { track_id: props.trackId ?? "", revision, idempotency_key: globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random()}` },
    });
    if (!response.ok) throw error;
  }
  const create = () => {
    if (!title().trim()) return;
    void feedback
      .run(async () => {
        if (!created) {
          const { data, error } = await api.POST("/api/v1/music/playlists", { body: { title: title().trim() } });
          if (!data) throw error;
          created = data as MusicPlaylist;
          createdOnce.set(true);
          props.onCreated?.();
        }
        if (props.trackId) await add(created.playlist_id, created.revision);
      })
      .then((ok) => ok && props.onClose());
  };
  const choose = (playlist: MusicPlaylist) =>
    void feedback.run(() => add(playlist.playlist_id, playlist.revision)).then((ok) => ok && props.onClose());
  return (
    <Dialog
      open={props.open}
      size="sm"
      title={creating() ? t("music.playlists.create") : t("music.playlists.addLabel")}
      dismissible={!feedback.pending()}
      onClose={props.onClose}
      error={feedback.status() === "error" ? feedback.message() : undefined}
      footer={
        <>
          <Button variant="ghost" label={t("common.cancel")} disabled={feedback.pending()} onPress={props.onClose} />
          <If when={creating()}>
            <Button variant="primary" label={t("music.playlists.create")} pending={feedback.pending()} disabled={!title().trim()} onPress={create} />
          </If>
        </>
      }
    >
      <If
        when={creating()}
        else={
          <View class="gap-1">
            <Button variant="ghost" fullWidth leadingIcon="lucide/plus" label={t("music.playlists.create")} onPress={() => creating.set(true)} />
            <If when={playlists.loading()}>
              <Spinner label={t("common.loading")} />
            </If>
            <If when={Boolean(playlists.error())}>
              <Button label={t("common.retry")} onPress={() => playlists.refetch()} />
            </If>
            <Each of={playlists() ?? []} key={(playlist) => playlist.playlist_id}>
              {(playlist) => (
                <Pressable
                  label={playlist().title || t("music.playlists.untitled")}
                  disabled={feedback.pending()}
                  onPress={() => choose(playlist())}
                  class={`group h-8 w-full flex-row items-center justify-center gap-1.5 rounded-md px-3 ${motion.colors} hover:bg-hover active:bg-active`}
                >
                  <Text class="min-w-0 truncate text-sm font-medium text-fg-muted group-hover:text-fg">{playlist().title || t("music.playlists.untitled")}</Text>
                  <Text class="text-xs tabular-nums text-fg-muted">{String(playlist().entry_count ?? 0)}</Text>
                </Pressable>
              )}
            </Each>
            <View class="flex-row justify-between pt-2">
              <Button size="sm" label={t("common.previous")} disabled={offset() === 0 || feedback.pending()} onPress={() => offset.set(Math.max(0, offset() - PAGE))} />
              <Button size="sm" label={t("common.next")} disabled={feedback.pending() || (playlists() ?? []).length < PAGE} onPress={() => offset.set(offset() + PAGE)} />
            </View>
          </View>
        }
      >
        <Field
          label={t("music.fields.playlistTitle")}
          required
          maxLength={40}
          disabled={feedback.pending() || createdOnce()}
          value={title()}
          autoFocus
          onChange={(value) => title.set(value)}
          onSubmit={create}
        />
      </If>
    </Dialog>
  );
}
