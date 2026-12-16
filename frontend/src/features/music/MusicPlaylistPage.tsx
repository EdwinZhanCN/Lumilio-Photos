// web/'s playlist page: the playlist's title and description, its entries in
// order (Unavailable when the audio is gone), Play all and Shuffle from the
// playlist's Server queue; Edit playlist (title, description at the
// playlist's revision), Delete playlist (after confirming; the audio files
// are kept), Remove entry, and moving an entry up or down (web/ drags; each
// move is one reorder at the revision).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Heading, Icon, IconButton, Spinner, TextArea } from "lumilio-ui";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";
import { formatMusicDuration, type MusicPlaylist, type MusicPlaylistEntry } from "./model";
import { playSource, shuffle } from "./player";

export function MusicPlaylistPage(props: { playlistId: string; navigate: (path: string) => void }) {
  const playlist = signal<MusicPlaylist | null>(null);
  const entries = signal<MusicPlaylistEntry[]>([]);
  const failure = signal("");
  const actionError = signal("");
  const busy = signal(false);
  const editing = signal(false);
  const deleting = signal(false);
  const title = signal("");
  const description = signal("");
  const fail = (error: unknown) => failure.set(localizeAPIProblem(error, t("music.loadError")));
  const id = props.playlistId;
  const load = () => {
    void api.GET("/api/v1/music/playlists/{id}", { params: { path: { id } } } as never).then(({ data, error }) => (data ? playlist.set(data as MusicPlaylist) : fail(error)), fail);
    void api.GET("/api/v1/music/playlists/{id}/entries", { params: { path: { id }, query: { limit: 500 } } } as never).then(({ data }) => entries.set(((data as { items?: MusicPlaylistEntry[] } | undefined)?.items ?? []) as MusicPlaylistEntry[]), () => null);
  };
  load();
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.playlists"), to: "/music" }, { label: playlist()?.title ?? "" }]);
  const revision = () => (playlist() as { revision?: number } | null)?.revision;
  async function run(work: () => Promise<{ response: Response; error?: unknown }>, after?: () => void) {
    busy.set(true);
    actionError.set("");
    try {
      const { response, error } = await work();
      if (!response.ok) throw error;
      after?.();
      load();
    } catch (error) {
      actionError.set(localizeAPIProblem(error, t("music.loadError")));
    } finally {
      busy.set(false);
    }
  }
  const save = () =>
    run(() => api.PATCH("/api/v1/music/playlists/{id}", { params: { path: { id } }, body: { title: title().trim(), description: description(), revision: revision() } } as never), () => {
      editing.set(false);
      toast(t("settings.section.saved"), { tone: "success" });
    });
  const remove = (entry: MusicPlaylistEntry) => run(() => api.DELETE("/api/v1/music/playlists/{id}/entries/{entryId}", { params: { path: { id, entryId: entry.entry_id }, query: { revision: revision() } } } as never));
  const move = (from: number, to: number) => {
    const list = [...entries()];
    const [moved] = list.splice(from, 1);
    if (!moved) return;
    list.splice(to, 0, moved);
    void run(() => api.PUT("/api/v1/music/playlists/{id}/entries/reorder", { params: { path: { id } }, body: { revision: revision(), entries: list.map((entry, position) => ({ entry_id: entry.entry_id ?? "", position })) } } as never));
  };
  const destroy = () =>
    run(() => api.DELETE("/api/v1/music/playlists/{id}", { params: { path: { id } } } as never), () => {
      toast(t("settings.section.saved"), { tone: "success" });
      props.navigate("/music");
    });
  const entryTitle = (entry: MusicPlaylistEntry) => entry.track?.title || entry.saved_title || "";
  return (
    <View class="flex-1 gap-4">
      {failure() ? (
        <Alert tone="danger">{failure()}</Alert>
      ) : !playlist() ? (
        <Spinner label={t("common.loading")} />
      ) : (
        <View class="gap-4">
          <View class="flex-row flex-wrap items-end gap-3">
            <View class="min-w-0 flex-1 gap-0.5">
              <Text class="text-xs text-fg-subtle">{t("music.playlist.label")}</Text>
              <Heading level={1}>{playlist()!.title}</Heading>
              {playlist()!.description ? <Text class="text-sm text-fg-muted">{playlist()!.description}</Text> : null}
            </View>
            <Button
              variant="ghost"
              label={t("music.playlist.edit")}
              onPress={() => {
                title.set(playlist()!.title ?? "");
                description.set(playlist()!.description ?? "");
                editing.set(true);
              }}
            />
            <Button variant="ghost" label={t("music.playlist.delete")} onPress={() => deleting.set(true)} />
            <Button
              label={t("music.player.shuffle")}
              leadingIcon="lucide/shuffle"
              disabled={entries().length === 0}
              onPress={() => {
                shuffle.set(true);
                void playSource({ kind: "playlist", id });
              }}
            />
            <Button variant="primary" leadingIcon="lucide/play" label={t("music.actions.playAll")} disabled={entries().length === 0} onPress={() => void playSource({ kind: "playlist", id })} />
          </View>
          {actionError() ? <Alert tone="danger">{actionError()}</Alert> : null}
          {entries().length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("music.playlist.empty")}</Text>
          ) : (
            <View web={{ element: "ul" }} accessibilityLabel={t("music.playlist.entryHeading")} class="gap-0">
              {entries().map((entry, index) => (
                <View web={{ element: "li" }} class="flex-row items-center gap-3 border-t border-border py-2">
                  <Text class="w-8 text-sm text-fg-subtle">{String(index + 1)}</Text>
                  <View class="min-w-0 flex-1">
                    <Text class={`text-sm ${entry.available === false ? "text-fg-subtle" : "text-fg"}`}>{entryTitle(entry)}</Text>
                    {entry.available === false ? <Text class="text-xs text-fg-subtle">{t("music.queue.unavailable")}</Text> : null}
                  </View>
                  <Text class="text-sm text-fg-muted">{formatMusicDuration(entry.track?.duration)}</Text>
                  <IconButton label={t("music.agent.moveUp", { title: entryTitle(entry) })} icon={<Icon name="lucide/arrow-up" />} disabled={busy() || index === 0} onPress={() => move(index, index - 1)} />
                  <IconButton label={t("music.agent.moveDown", { title: entryTitle(entry) })} icon={<Icon name="lucide/arrow-down" />} disabled={busy() || index === entries().length - 1} onPress={() => move(index, index + 1)} />
                  <IconButton label={`${t("music.playlist.remove")}: ${entryTitle(entry)}`} icon={<Icon name="lucide/x" />} disabled={busy()} onPress={() => void remove(entry)} />
                </View>
              ))}
            </View>
          )}
        </View>
      )}
      <Dialog
        open={editing()}
        title={t("music.playlist.edit")}
        onClose={() => editing.set(false)}
        footer={[
          <Button variant="ghost" label={t("common.cancel")} disabled={busy()} onPress={() => editing.set(false)} />,
          <Button variant="primary" label={t("music.actions.save")} disabled={busy() || title().trim().length === 0} onPress={() => void save()} />,
        ]}
      >
        <Field label={t("music.fields.playlistTitle")} value={title()} onChange={title.set} />
        <TextArea label={t("music.fields.description")} value={description()} onCommit={description.set} />
      </Dialog>
      <ConfirmDialog
        open={deleting()}
        title={t("music.playlist.deleteTitle")}
        description={t("music.playlist.confirmDelete")}
        confirmLabel={t("music.playlist.delete")}
        cancelLabel={t("common.cancel")}
        destructive
        onConfirm={() => void destroy()}
        onClose={() => deleting.set(false)}
      />
    </View>
  );
}
