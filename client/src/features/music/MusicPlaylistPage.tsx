// web/'s MusicPlaylistDetailsFlow: a typographic header (the "Playlist"
// eyebrow, the title and its entry count, the description; Sort, Shuffle,
// More with Edit and Delete, and Play) with the quiet result of the last
// change under it, then the entries whose audio is gone (Unavailable, each
// removable), then the rest in the playlist's order (or a sort, which turns
// reordering off), fifty at a time. Delete asks first; the audio is kept.
// web/ reorders by dragging; here each entry's menu moves it up or down (one
// reorder at the playlist's revision each), with the same result.
import { computed, signal, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, Icon, IconButton, TextArea } from "lumilio-ui";
import { Table, TableBody, TableCell, TableRow } from "lumilio-ui/controls";
import { ConfirmDialog, Dialog, Menu } from "lumilio-ui/overlays";
import { CollectionState, EmptyState } from "../../components/collection";
import { PageHeader, TablePage } from "../../components/page";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { api } from "../../lib/session";
import { sortMusicTracks, type MusicPlaylist, type MusicPlaylistEntry } from "./model";
import { FeedbackLine, musicFeedback, MusicDetailStatus, MusicPagination } from "./MusicParts";
import { playSource, shuffle } from "./player";
import { SortMenu, type MusicSortValue } from "./SortMenu";
import { TrackTable } from "./TrackTable";

const PAGE_SIZE = 50;

export function MusicPlaylistPage(props: { playlistId: string; navigate: (path: string) => void }) {
  const playlist = signal<MusicPlaylist | null>(null);
  const entries = signal<MusicPlaylistEntry[] | null>(null);
  const failed = signal(false);
  const editing = signal(false);
  const deleting = signal(false);
  const title = signal("");
  const description = signal("");
  const sort = signal<MusicSortValue>("");
  const offset = signal(0);
  const feedback = musicFeedback();
  // The Shell makes a page per playlist: its id is read once.
  const id = untracked(() => props.playlistId);
  // Writes only when the answers arrive: the first load runs in the body.
  const load = () => {
    void api.GET("/api/v1/music/playlists/{id}", { params: { path: { id } } }).then(
      ({ data }) => (data ? playlist.set(data) : failed.set(true)),
      () => failed.set(true),
    );
    void api.GET("/api/v1/music/playlists/{id}/entries", { params: { path: { id } } }).then(
      ({ data }) => (data ? entries.set(data.items ?? []) : failed.set(true)),
      () => failed.set(true),
    );
  };
  load();
  useBreadcrumbs(() => [{ label: t("music.title"), to: "/music" }, { label: t("music.views.playlists"), to: "/music?view=playlists" }, { label: playlist()?.title || t("music.views.playlists") }]);
  const revision = () => playlist()?.revision;
  /** One change at a time, then the playlist again; the result is the line under the header. */
  const change = (work: () => Promise<{ response: Response; error?: unknown }>) =>
    feedback.run(async () => {
      const { response, error } = await work();
      if (!response.ok) throw error;
      load();
    });
  const save = () => {
    if (!title().trim()) return;
    void change(() => api.PATCH("/api/v1/music/playlists/{id}", { params: { path: { id } }, body: { title: title(), description: description(), revision: revision() } })).then(
      (ok) => ok && editing.set(false),
    );
  };
  const remove = (entry: MusicPlaylistEntry) =>
    void change(() => api.DELETE("/api/v1/music/playlists/{id}/entries/{entryId}", { params: { path: { id, entryId: entry.entry_id ?? "" }, query: { revision: revision() } } }));
  // web/'s handleReorder: the entry moves to where the other one was, in the whole list.
  const reorder = (from: MusicPlaylistEntry, to: MusicPlaylistEntry) => {
    const list = [...(entries() ?? [])];
    const a = list.indexOf(from);
    const b = list.indexOf(to);
    if (a === -1 || b === -1 || a === b) return;
    const [moved] = list.splice(a, 1);
    list.splice(b, 0, moved!);
    void change(() =>
      api.PUT("/api/v1/music/playlists/{id}/entries/reorder", {
        params: { path: { id } },
        body: { revision: revision(), entries: list.map((entry, position) => ({ entry_id: entry.entry_id ?? "", position })) },
      }),
    );
  };
  // Async: the confirmation waits, and stays open with the failure inside.
  const destroy = async () => {
    const ok = await feedback.run(async () => {
      const { response, error } = await api.DELETE("/api/v1/music/playlists/{id}", { params: { path: { id } } });
      if (!response.ok) throw error;
    });
    if (!ok) throw new Error("delete failed");
    props.navigate("/music?view=playlists");
  };
  // Entries whose audio is gone are listed apart; the rest play in the
  // playlist's order, or a sort's (which aligns the entries, not just the tracks).
  const unavailable = () => (entries() ?? []).filter((entry) => !entry.track);
  const ordered = computed(() => {
    const playable = (entries() ?? []).filter((entry) => entry.track);
    if (sort() === "") return playable;
    const sorted = sortMusicTracks(
      playable.map((entry) => entry.track!),
      sort(),
    );
    const rest = [...playable];
    return sorted.map(
      (track) =>
        rest.splice(
          rest.findIndex((entry) => entry.track === track),
          1,
        )[0]!,
    );
  });
  const pageEntries = () => ordered().slice(offset(), offset() + PAGE_SIZE);
  const changeSort = (value: MusicSortValue) => {
    sort.set(value);
    offset.set(0);
  };
  const source = () => ({ kind: "playlist" as const, id });
  return (
    <If
      when={playlist() && entries()}
      else={
        <MusicDetailStatus
          title={t("music.playlist.label")}
          status={failed() ? "error" : "loading"}
          onRetry={() => {
            failed.set(false);
            load();
          }}
        />
      }
    >
      <TablePage
        header={
          <View class="gap-2">
            <PageHeader
              eyebrow={t("music.playlist.label")}
              named
              title={playlist()?.title ?? ""}
              count={(entries() ?? []).length}
              facts={playlist()?.description || undefined}
              actions={
                <>
                  <SortMenu sort={sort()} onSortChange={changeSort} emptyLabel={t("music.playlist.entryHeading")} />
                  <IconButton
                    label={t("music.player.shuffle")}
                    pressed={shuffle()}
                    icon={<Icon name="lucide/shuffle" />}
                    onPress={() => {
                      shuffle.set(true);
                      void playSource(source());
                    }}
                  />
                  <Menu
                    items={[
                      { id: "edit", label: t("music.playlist.edit"), icon: "lucide/pencil" },
                      { id: "delete", label: t("music.playlist.delete"), icon: "lucide/trash-2", destructive: true, separatorBefore: true },
                    ]}
                    onSelect={(choice) => {
                      feedback.reset();
                      if (choice === "delete") return deleting.set(true);
                      title.set(playlist()?.title ?? "");
                      description.set(playlist()?.description ?? "");
                      editing.set(true);
                    }}
                    trigger={<IconButton hasPopup label={t("music.actions.more")} icon={<Icon name="lucide/ellipsis" />} onPress={() => {}} />}
                  />
                  <Button variant="primary" leadingIcon="lucide/play" label={t("music.player.play")} disabled={(entries() ?? []).length === 0} onPress={() => void playSource(source())} />
                </>
              }
            />
            <If when={!editing() && !deleting()}>
              <FeedbackLine feedback={feedback} />
            </If>
          </View>
        }
      >
        <CollectionState status={(entries() ?? []).length === 0 ? "empty" : "ready"} empty={<EmptyState icon="music" part="music" title={t("music.playlist.empty")} />} error={{}}>
          <View class="gap-4">
            <If when={unavailable().length > 0}>
              <Table label={t("music.queue.unavailable")}>
                <TableBody>
                  <Each of={unavailable()} key={(entry) => entry.entry_id ?? entry.saved_title ?? ""}>
                    {(entry) => (
                      <TableRow>
                        <TableCell muted>{entry().saved_title ?? ""}</TableCell>
                        <TableCell width={128} muted>
                          {t("music.queue.unavailable")}
                        </TableCell>
                        <TableCell width={160} align="right">
                          <Button size="sm" variant="ghost" label={t("music.playlist.remove")} disabled={feedback.pending()} onPress={() => remove(entry())} />
                        </TableCell>
                      </TableRow>
                    )}
                  </Each>
                </TableBody>
              </Table>
            </If>
            <TrackTable
              tracks={pageEntries().map((entry) => entry.track!)}
              source={source()}
              indexOffset={offset()}
              navigate={props.navigate}
              entryId={(index) => pageEntries()[index]?.entry_id}
              onRemove={(index) => remove(pageEntries()[index]!)}
              onMove={
                sort() === ""
                  ? (from, to) => {
                      const a = pageEntries()[from];
                      const b = pageEntries()[to];
                      if (a && b) reorder(a, b);
                    }
                  : undefined
              }
              onChanged={load}
              busy={feedback.pending()}
            />
            <If when={ordered().length > PAGE_SIZE}>
              <MusicPagination
                offset={offset()}
                pageSize={PAGE_SIZE}
                total={ordered().length}
                onPrevious={() => offset.set(Math.max(0, offset() - PAGE_SIZE))}
                onNext={() => offset.set(offset() + PAGE_SIZE)}
              />
            </If>
          </View>
        </CollectionState>
        <Dialog
          open={editing()}
          size="sm"
          title={t("music.playlist.edit")}
          dismissible={!feedback.pending()}
          onClose={() => editing.set(false)}
          error={feedback.status() === "error" ? feedback.message() : undefined}
          footer={
            <>
              <Button variant="ghost" label={t("common.cancel")} disabled={feedback.pending()} onPress={() => editing.set(false)} />
              <Button variant="primary" label={t("music.actions.save")} pending={feedback.pending()} disabled={!title().trim()} onPress={save} />
            </>
          }
        >
          <Field label={t("music.fields.playlistTitle")} required value={title()} onChange={(value) => title.set(value)} />
          <TextArea label={t("music.fields.description")} value={description()} onCommit={(value) => description.set(value)} />
        </Dialog>
        <ConfirmDialog
          open={deleting()}
          title={t("music.playlist.deleteTitle")}
          description={t("music.playlist.confirmDelete")}
          confirmLabel={t("music.playlist.delete")}
          cancelLabel={t("common.cancel")}
          destructive
          pending={feedback.pending()}
          error={feedback.status() === "error" ? feedback.message() : undefined}
          onConfirm={destroy}
          onClose={() => deleting.set(false)}
        />
      </TablePage>
    </If>
  );
}
