import { useEffect, useRef, useState } from "react";
import { ListMusic, Plus } from "lucide-react";
import { Alert, Button, Dialog, Field, Input, Spinner } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { useMusicMutations, useMusicPlaylists } from "../api/useMusic";
import type { MusicPlaylist } from "../model/music";
import { useMusicFeedback } from "../state/useMusicFeedback";

const PAGE = 20;
const FORM_ID = "music-playlist-form";

/**
 * Create a Playlist, or add one track to a Playlist (creating one on the way).
 * Controlled, so a menu item can open it after the menu has closed.
 */
export function MusicPlaylistDialog({
  open,
  onOpenChange,
  trackId,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  trackId?: string;
}) {
  const { t } = useI18n();
  const [offset, setOffset] = useState(0);
  const [title, setTitle] = useState("");
  const [creating, setCreating] = useState(!trackId);
  const createdPlaylist = useRef<MusicPlaylist | undefined>(undefined);
  const playlists = useMusicPlaylists({ enabled: open && Boolean(trackId), limit: PAGE, offset });
  const { createPlaylist, addEntry, invalidateMusic } = useMusicMutations();
  const { run, reset, status, message, pending } = useMusicFeedback();
  useEffect(() => {
    if (!open) return;
    createdPlaylist.current = undefined;
    setCreating(!trackId);
    setTitle("");
    setOffset(0);
    reset();
  }, [open, trackId]);
  const add = async (id: string, revision?: number) => {
    if (!trackId) return;
    await addEntry.mutateAsync({
      params: { path: { id } },
      body: { track_id: trackId, revision, idempotency_key: crypto.randomUUID() },
    });
    await invalidateMusic();
  };
  const create = () =>
    void run(async () => {
      const playlist =
        createdPlaylist.current ??
        (await createPlaylist.mutateAsync({ body: { title: title.trim() } }));
      createdPlaylist.current = playlist;
      await invalidateMusic();
      if (playlist?.playlist_id && trackId) await add(playlist.playlist_id, playlist.revision);
      setTitle("");
      onOpenChange(false);
    });
  const heading =
    creating || !trackId
      ? t("music.playlists.create", "Create playlist")
      : t("music.playlists.addLabel", "Add to playlist");
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={heading}
      size="sm"
      dismissible={!pending}
      error={status === "error" ? <Alert tone="danger">{message}</Alert> : undefined}
      primaryAction={
        creating
          ? {
              label: t("music.playlists.create", "Create playlist"),
              type: "submit",
              form: FORM_ID,
              pending,
              disabled: !title.trim(),
            }
          : undefined
      }
    >
      {creating ? (
        <form
          id={FORM_ID}
          onSubmit={(event) => {
            event.preventDefault();
            if (title.trim()) create();
          }}
        >
          <Field label={t("music.fields.playlistTitle", "Playlist title")} required>
            <Input
              maxLength={40}
              disabled={pending || Boolean(createdPlaylist.current)}
              value={title}
              onChange={(event) => setTitle(event.target.value)}
            />
          </Field>
        </form>
      ) : (
        <div className="flex flex-col gap-1">
          <Button
            variant="ghost"
            fullWidth
            leadingIcon={<Plus />}
            onClick={() => setCreating(true)}
          >
            {t("music.playlists.create", "Create playlist")}
          </Button>
          {playlists.isPending ? <Spinner /> : null}
          {playlists.isError ? (
            <Button onClick={() => void playlists.refetch()}>{t("common.retry", "Retry")}</Button>
          ) : null}
          {(playlists.data?.items ?? []).map((playlist) => (
            <Button
              key={playlist.playlist_id}
              variant="ghost"
              fullWidth
              disabled={pending}
              onClick={() =>
                void run(async () => {
                  await add(playlist.playlist_id ?? "", playlist.revision);
                  onOpenChange(false);
                })
              }
            >
              <span className="min-w-0 truncate">
                {playlist.title || t("music.playlists.untitled", "Untitled playlist")}
              </span>
              <span className="text-caption font-normal text-fg-muted tabular-nums">
                {playlist.entry_count ?? 0}
              </span>
            </Button>
          ))}
          <div className="flex justify-between pt-2">
            <Button
              size="sm"
              disabled={offset === 0 || pending}
              onClick={() => setOffset(Math.max(0, offset - PAGE))}
            >
              {t("common.previous", "Previous")}
            </Button>
            <Button
              size="sm"
              disabled={pending || (playlists.data?.items?.length ?? 0) < PAGE}
              onClick={() => setOffset(offset + PAGE)}
            >
              {t("common.next", "Next")}
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  );
}

/** A button that opens the playlist dialog: "Create playlist", or "Add to playlist" for one track. */
export default function MusicPlaylistAction({
  trackId,
  variant = "ghost",
}: {
  trackId?: string;
  variant?: "ghost" | "ink";
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const label = trackId
    ? t("music.playlists.addLabel", "Add to playlist")
    : t("music.playlists.new", "New playlist");
  return (
    <>
      <Button
        size="sm"
        variant={variant}
        leadingIcon={trackId ? <ListMusic /> : <Plus />}
        onClick={() => setOpen(true)}
      >
        {label}
      </Button>
      <MusicPlaylistDialog open={open} onOpenChange={setOpen} trackId={trackId} />
    </>
  );
}
