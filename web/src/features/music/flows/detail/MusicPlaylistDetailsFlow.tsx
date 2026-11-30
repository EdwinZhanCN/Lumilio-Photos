import { useEffect, useState, type FormEvent } from "react";
import { MoreHorizontal, Pencil, Play, Shuffle, Trash2 } from "lucide-react";
import { useNavigate, useParams } from "react-router-dom";
import {
  Alert,
  Button,
  ConfirmDialog,
  Dialog,
  Field,
  IconButton,
  Input,
  Menu,
  MenuItem,
  MenuSeparator,
  Table,
  TableBody,
  TableCell,
  TableRow,
  Textarea,
} from "@lumilio/ui";
import { CollectionState, EmptyState } from "@/components/collection";
import { PageHeader, TablePage } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useI18n } from "@/lib/i18n";
import { useMusicPlaylist, useMusicPlaylistEntries, useMusicMutations } from "../../api/useMusic";
import MusicDetailStatus from "../../components/MusicDetailStatus";
import MusicPagination from "../../components/MusicPagination";
import MusicSortMenu, { type MusicSortValue } from "../../components/MusicSortMenu";
import MusicTrackTable from "../../components/MusicTrackTable";
import { trackAlbum, trackArtist, trackTitle } from "../../model/music";
import { useMusicFeedback } from "../../state/useMusicFeedback";
import { useMusicPlayer } from "../../state/MusicPlayerProvider";

const PAGE_SIZE = 50;

/** A Playlist: a typographic header, then its entries as a table that can be reordered. */
export default function MusicPlaylistDetailsFlow() {
  const { t } = useI18n();
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [sort, setSort] = useState<MusicSortValue>("");
  const [offset, setOffset] = useState(0);
  const { run, reset, status, message, pending, feedback } = useMusicFeedback();
  const { playlistId } = useParams<{ playlistId: string }>();
  const playlistQuery = useMusicPlaylist(playlistId);
  const entriesQuery = useMusicPlaylistEntries(playlistId);
  const { playSource, shuffle, toggleShuffle } = useMusicPlayer();
  const navigate = useNavigate();
  const { updatePlaylist, deletePlaylist, removeEntry, reorder, invalidateMusic } =
    useMusicMutations();
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const playlist = playlistQuery.data;
  useBreadcrumbs([
    { label: t("sidebar.home", "Home"), to: "/" },
    { label: t("music.title"), to: "/music" },
    { label: t("music.views.playlists", "Playlists"), to: "/music?view=playlists" },
    { label: playlist?.title || t("music.views.playlists", "Playlists") },
  ]);
  const entries = entriesQuery.data?.items ?? [];
  // Available (resolved) playlist entries. Entries without a track are
  // listed separately as unavailable.
  const renderEntries = entries.filter((entry) => {
    if (!entry.track) return false;
    return true;
  });
  // Sort the *entries* (not just the tracks) so the entry id stays aligned with
  // each row regardless of sort — drag reorder / remove / highlight all index by
  // `orderedEntries`. "" (Playlist order) keeps the manual entry order.
  const orderedEntries =
    sort === ""
      ? renderEntries
      : [...renderEntries].sort((a, b) => {
          const ta = a.track!;
          const tb = b.track!;
          if (sort === "track") {
            const disc = (ta.disc_number ?? 0) - (tb.disc_number ?? 0);
            return disc !== 0 ? disc : (ta.track_number ?? 0) - (tb.track_number ?? 0);
          }
          const keyA =
            sort === "title"
              ? trackTitle(ta)
              : sort === "artist"
                ? trackArtist(ta)
                : trackAlbum(ta);
          const keyB =
            sort === "title"
              ? trackTitle(tb)
              : sort === "artist"
                ? trackArtist(tb)
                : trackAlbum(tb);
          return keyA.localeCompare(keyB);
        });

  const unavailableEntries = entries.filter((entry) => !entry.track);
  useEffect(() => {
    setOffset((previous) =>
      Math.min(previous, Math.max(0, Math.ceil(orderedEntries.length / PAGE_SIZE) - 1) * PAGE_SIZE),
    );
  }, [orderedEntries.length]);
  const pageEntries = orderedEntries.slice(offset, offset + PAGE_SIZE);
  const pageTracks = pageEntries.map((entry) => entry.track!);
  useEffect(() => setOffset(0), [playlist?.playlist_id, sort]);

  useEffect(() => {
    if (!playlist) return;
    setTitle(playlist.title ?? "");
    setDescription(playlist.description ?? "");
  }, [playlist]);

  useEffect(() => {
    if (!playlist) return;
    setTitle(playlist.title ?? "");
    setDescription(playlist.description ?? "");
  }, [playlist]);

  if (
    playlistQuery.isPending ||
    entriesQuery.isPending ||
    playlistQuery.isError ||
    entriesQuery.isError ||
    !playlist
  )
    return (
      <MusicDetailStatus
        title={t("music.playlist.label", "Playlist")}
        status={playlistQuery.isPending || entriesQuery.isPending ? "loading" : "error"}
        onRetry={() => {
          void playlistQuery.refetch();
          void entriesQuery.refetch();
        }}
      />
    );

  const save = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      await updatePlaylist.mutateAsync({
        params: { path: { id: playlist.playlist_id ?? "" } },
        body: { title, description, revision: playlist.revision },
      });
      await invalidateMusic();
      setEditing(false);
    });
  };

  const removeTrack = async (entryId: string) => {
    await removeEntry.mutateAsync({
      params: {
        path: { id: playlist.playlist_id ?? "", entryId },
        query: { revision: playlist.revision },
      },
    });
    await invalidateMusic();
  };

  const handleReorder = async (activeId: string, overId: string) => {
    const from = entries.findIndex((entry) => entry.entry_id === activeId);
    const to = entries.findIndex((entry) => entry.entry_id === overId);
    if (from === -1 || to === -1 || from === to) return;
    const reordered = [...entries];
    const [moved] = reordered.splice(from, 1);
    if (!moved) return;
    reordered.splice(to, 0, moved);
    await reorder.mutateAsync({
      params: { path: { id: playlist.playlist_id ?? "" } },
      body: {
        revision: playlist.revision,
        entries: reordered.map((entry, position) => ({ entry_id: entry.entry_id ?? "", position })),
      },
    });
    await invalidateMusic();
  };

  const removePlaylist = () =>
    void run(async () => {
      if (!playlist.playlist_id) return;
      await deletePlaylist.mutateAsync({ params: { path: { id: playlist.playlist_id } } });
      await invalidateMusic();
      setDeleting(false);
      void navigate("/music?view=playlists", { replace: true });
    });

  const source = { kind: "playlist", id: playlist.playlist_id ?? "" } as const;

  return (
    <TablePage
      header={
        <div className="flex flex-col gap-2">
          <PageHeader
            eyebrow={t("music.playlist.label", "Playlist")}
            title={playlist.title}
            count={entries.length}
            facts={playlist.description || undefined}
            actions={
              <>
                <MusicSortMenu
                  sort={sort}
                  onSortChange={setSort}
                  emptyLabel={t("music.playlist.entryHeading", "Playlist order")}
                />
                <IconButton
                  label={t("music.player.shuffle", "Shuffle")}
                  pressed={shuffle}
                  icon={<Shuffle />}
                  onClick={() => {
                    if (!shuffle) toggleShuffle();
                    void playSource(source);
                  }}
                />
                <Menu
                  align="end"
                  trigger={
                    <IconButton
                      label={t("music.actions.more", "More options")}
                      icon={<MoreHorizontal />}
                    />
                  }
                >
                  <MenuItem
                    icon={<Pencil />}
                    onSelect={() => {
                      reset();
                      setEditing(true);
                    }}
                  >
                    {t("music.playlist.edit", "Edit playlist")}
                  </MenuItem>
                  <MenuSeparator />
                  <MenuItem
                    danger
                    icon={<Trash2 />}
                    onSelect={() => {
                      reset();
                      setDeleting(true);
                    }}
                  >
                    {t("music.playlist.delete", "Delete playlist")}
                  </MenuItem>
                </Menu>
                <Button
                  variant="ink"
                  leadingIcon={<Play fill="currentColor" />}
                  disabled={!entries.length}
                  onClick={() => void playSource(source)}
                >
                  {t("music.player.play", "Play")}
                </Button>
              </>
            }
          />
          {feedback}
        </div>
      }
    >
      <CollectionState
        status={renderEntries.length === 0 && unavailableEntries.length === 0 ? "empty" : "ready"}
        empty={
          <EmptyState
            icon="music"
            title={t("music.playlist.empty", "This playlist has no entries yet.")}
          />
        }
        error={{}}
      >
        {unavailableEntries.length > 0 ? (
          <div className="mb-4">
            <Table aria-label={t("music.queue.unavailable", "Unavailable")}>
              <TableBody>
                {unavailableEntries.map((entry) => (
                  <TableRow key={entry.entry_id}>
                    <TableCell className="text-fg-muted">{entry.saved_title}</TableCell>
                    <TableCell muted className="w-32">
                      {t("music.queue.unavailable", "Unavailable")}
                    </TableCell>
                    <TableCell align="right" className="w-40">
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={removeEntry.isPending}
                        onClick={() => void run(() => removeTrack(entry.entry_id ?? ""))}
                      >
                        {t("music.playlist.remove", "Remove entry")}
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        ) : null}
        {pageTracks.length > 0 ? (
          <MusicTrackTable
            tracks={pageTracks}
            source={source}
            indexOffset={offset}
            getEntryId={(_, i) => pageEntries[i].entry_id}
            onRemove={(i) => void run(() => removeTrack(pageEntries[i].entry_id ?? ""))}
            sortable={
              sort === ""
                ? {
                    getKey: (_, i) => pageEntries[i].entry_id ?? String(i),
                    onReorder: (activeId, overId) =>
                      void run(() => handleReorder(activeId, overId)),
                  }
                : undefined
            }
          />
        ) : null}
        {orderedEntries.length > PAGE_SIZE ? (
          <MusicPagination
            offset={offset}
            pageSize={PAGE_SIZE}
            total={orderedEntries.length}
            onPrevious={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
            onNext={() => setOffset(offset + PAGE_SIZE)}
          />
        ) : null}
      </CollectionState>
      <Dialog
        open={editing}
        onOpenChange={setEditing}
        title={t("music.playlist.edit", "Edit playlist")}
        size="sm"
        dismissible={!pending}
        error={status === "error" ? <Alert tone="danger">{message}</Alert> : undefined}
        primaryAction={{
          label: t("music.actions.save", "Save changes"),
          type: "submit",
          form: "edit-playlist-form",
          pending,
          disabled: !title.trim(),
        }}
      >
        <form id="edit-playlist-form" onSubmit={save} className="flex flex-col gap-4">
          <Field label={t("music.fields.playlistTitle", "Playlist title")} required>
            <Input value={title} onChange={(event) => setTitle(event.target.value)} />
          </Field>
          <Field label={t("music.fields.description", "Description")}>
            <Textarea
              value={description}
              onChange={(event) => setDescription(event.target.value)}
            />
          </Field>
        </form>
      </Dialog>
      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={t("music.playlist.deleteTitle", "Delete this playlist?")}
        description={t("music.playlist.confirmDelete", "The audio files will be kept.")}
        confirmLabel={t("music.playlist.delete", "Delete playlist")}
        tone="danger"
        pending={pending}
        error={status === "error" ? <Alert tone="danger">{message}</Alert> : undefined}
        onConfirm={removePlaylist}
      />
    </TablePage>
  );
}
