import { useEffect, useState, type FormEvent } from "react";
import { MoreHorizontal, Pencil, Play, Shuffle } from "lucide-react";
import { useParams } from "react-router-dom";
import { Alert, Button, Dialog, Field, IconButton, Input, Menu, MenuItem } from "@lumilio/ui";
import { CollectionState, EmptyState } from "@/components/collection";
import { PageHeader, TablePage } from "@/components/page";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useI18n } from "@/lib/i18n";
import { useMusicAlbum, useMusicMutations } from "../../api/useMusic";
import Link from "../../components/MusicLink";
import MusicArtwork from "../../components/MusicArtwork";
import MusicDetailStatus from "../../components/MusicDetailStatus";
import MusicFavoriteButton from "../../components/MusicFavoriteButton";
import MusicPagination from "../../components/MusicPagination";
import MusicSortMenu, { type MusicSortValue } from "../../components/MusicSortMenu";
import MusicTrackTable from "../../components/MusicTrackTable";
import { sortMusicTracks } from "../../model/music";
import { useMusicFeedback } from "../../state/useMusicFeedback";
import { useMusicPlayer } from "../../state/MusicPlayerProvider";

const PAGE_SIZE = 50;

/** A Music Album: the artwork at 200 px beside a typographic header, then its tracks numbered and grouped by disc. */
export default function MusicAlbumDetailsFlow() {
  const { t } = useI18n();
  const { run, reset, status, message, pending } = useMusicFeedback();
  const { albumId } = useParams<{ albumId: string }>();
  const albumQuery = useMusicAlbum(albumId);
  const { playSource, shuffle, toggleShuffle } = useMusicPlayer();
  const { updateAlbum, invalidateMusic } = useMusicMutations();
  const [editing, setEditing] = useState(false);
  const [sort, setSort] = useState<MusicSortValue>("");
  const [offset, setOffset] = useState(0);
  const [title, setTitle] = useState("");
  const album = albumQuery.data;
  useBreadcrumbs([
    { label: t("sidebar.home", "Home"), to: "/" },
    { label: t("music.title"), to: "/music" },
    { label: t("music.views.albums", "Albums"), to: "/music?view=albums" },
    { label: album?.title || t("music.views.albums", "Albums") },
  ]);
  const sortedTracks = sortMusicTracks(album?.tracks ?? [], sort);
  const pageTracks = sortedTracks.slice(offset, offset + PAGE_SIZE);

  useEffect(() => {
    if (album) setTitle(album.title ?? "");
  }, [album]);
  useEffect(() => setOffset(0), [album?.album_id, sort]);

  if (albumQuery.isPending || albumQuery.isError || !album)
    return (
      <MusicDetailStatus
        title={t("music.album.label", "Music Album")}
        status={albumQuery.isPending ? "loading" : "error"}
        onRetry={() => void albumQuery.refetch()}
      />
    );

  const albumTitle = album.title || t("music.album.untitled", "Untitled album");
  const year =
    album.release_precision && album.release_precision !== "unknown"
      ? album.release_date?.slice(0, 4)
      : undefined;
  const source = { kind: "album", id: album.album_id ?? "" } as const;

  const save = (event: FormEvent) => {
    event.preventDefault();
    void run(async () => {
      await updateAlbum.mutateAsync({
        params: { path: { id: album.album_id ?? "" } },
        body: { title, revision: album.revision },
      });
      await invalidateMusic();
      setEditing(false);
    });
  };

  return (
    <TablePage
      header={
        <PageHeader
          leading={<MusicArtwork assetId={album.cover_asset_id} alt={albumTitle} size="album" />}
          eyebrow={t("music.album.label", "Music Album")}
          title={albumTitle}
          count={sortedTracks.length}
          facts={
            <>
              <span className="block">
                {album.artists?.length
                  ? album.artists.map((artist, index) => (
                      <span key={artist.artist_id ?? index}>
                        {index > 0 ? ", " : null}
                        <Link
                          className="hover:text-fg hover:underline"
                          to={`/music/artists/${artist.artist_id}`}
                        >
                          {artist.display_name}
                        </Link>
                      </span>
                    ))
                  : t("music.unknownArtist", "Unknown artist")}
              </span>
              <span className="block text-caption text-fg-subtle">
                {year ?? t("music.album.noDate", "Release date unknown")}
              </span>
            </>
          }
          actions={
            <>
              <MusicSortMenu sort={sort} onSortChange={setSort} />
              <IconButton
                label={t("music.player.shuffle", "Shuffle")}
                pressed={shuffle}
                icon={<Shuffle />}
                onClick={() => {
                  if (!shuffle) toggleShuffle();
                  void playSource(source);
                }}
              />
              <MusicFavoriteButton
                kind="album"
                id={album.album_id}
                favorite={album.favorite}
                revision={album.revision}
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
                  {t("music.actions.editAlbum", "Edit album")}
                </MenuItem>
              </Menu>
              <Button
                variant="ink"
                leadingIcon={<Play fill="currentColor" />}
                disabled={sortedTracks.length === 0}
                onClick={() => void playSource(source)}
              >
                {t("music.actions.playAlbum", "Play album")}
              </Button>
            </>
          }
        />
      }
    >
      <CollectionState
        status={sortedTracks.length === 0 ? "empty" : "ready"}
        empty={
          <EmptyState
            icon="music"
            title={t("music.album.emptyTracks", "No available Tracks in this release.")}
          />
        }
        error={{}}
      >
        <MusicTrackTable
          tracks={pageTracks}
          source={source}
          variant="album"
          groupByDisc={sort === "" || sort === "track"}
          indexOffset={offset}
        />
        {sortedTracks.length > PAGE_SIZE ? (
          <MusicPagination
            offset={offset}
            pageSize={PAGE_SIZE}
            total={sortedTracks.length}
            onPrevious={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
            onNext={() => setOffset(offset + PAGE_SIZE)}
          />
        ) : null}
      </CollectionState>
      <Dialog
        open={editing}
        onOpenChange={setEditing}
        title={t("music.actions.editAlbum", "Edit album")}
        size="sm"
        dismissible={!pending}
        error={status === "error" ? <Alert tone="danger">{message}</Alert> : undefined}
        primaryAction={{
          label: t("music.actions.save", "Save changes"),
          type: "submit",
          form: "edit-album-form",
          pending,
          disabled: !title.trim(),
        }}
      >
        <form id="edit-album-form" onSubmit={save}>
          <Field label={t("music.fields.album", "Album")} required>
            <Input value={title} onChange={(event) => setTitle(event.target.value)} />
          </Field>
        </form>
      </Dialog>
    </TablePage>
  );
}
